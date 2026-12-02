package storyvideo

import (
	"encoding/binary"
	"math"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func timelineOf(t *testing.T, narr ...float64) Timeline {
	t.Helper()
	tl, err := BuildTimeline(narr)
	if err != nil {
		t.Fatal(err)
	}
	return tl
}

func TestWrap_KeepsEveryWordAndFitsTheWidth(t *testing.T) {
	s := "At the station. The last train is late again, and the platform is getting colder every minute."
	lines := wrap(s, chatTextSize, false, chatMaxText)
	if len(lines) < 2 {
		t.Fatalf("lines %q", lines)
	}
	if strings.Join(lines, " ") != s {
		t.Fatalf("words lost or moved: %q", lines)
	}
	for _, l := range lines {
		if w := textWidth(l, chatTextSize, false); w > chatMaxText {
			t.Fatalf("line %q is %.0f wide", l, w)
		}
	}
	long := strings.Repeat("a", 200)
	for _, l := range wrap(long, chatTextSize, false, chatMaxText) {
		if textWidth(l, chatTextSize, false) > chatMaxText {
			t.Fatal("a word too long for a line is not broken")
		}
	}
}

func TestTextWidth_CountsLettersTheFontLacks(t *testing.T) {
	if w := textWidth("नमस्ते", cardTitle, true); w < 3*cardTitle*0.5 {
		t.Fatalf("Devanagari measured at %.0f, too narrow to box safely", w)
	}
	if textWidth("Wide words", 40, true) <= textWidth("Wide words", 40, false)*0.95 {
		t.Fatal("bold should not measure narrower than regular")
	}
}

func TestBuildOverlay_Refusals(t *testing.T) {
	tl := timelineOf(t, 2, 2)
	two := []OverlayLine{{Text: "a", Speaker: 1}, {Text: "b", Speaker: 2}}
	for name, o := range map[string]Overlay{
		"line count":  {Format: "chat", Speakers: []string{"A", "B"}, Lines: two[:1]},
		"no speakers": {Format: "dialogue", Lines: two},
		"story":       {Format: "story", Lines: two},
	} {
		if _, err := BuildOverlay(o, tl); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestBuildOverlay_EscapesTheText(t *testing.T) {
	tl := timelineOf(t, 2, 2)
	o := Overlay{Format: "chat", Speakers: []string{"A{b}", "B"}, Lines: []OverlayLine{{Text: `hi {\an8}there`, Speaker: 1}, {Text: "ok\\Nthen", Speaker: 2}}}
	doc, err := BuildOverlay(o, tl)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(doc, `{\an8}there`) || strings.Contains(doc, `ok\Nthen`) {
		t.Fatalf("user text can inject ASS tags:\n%s", doc)
	}
	if strings.Count(doc, "\nDialogue:") != strings.Count(doc, "Dialogue:") {
		t.Fatal("an event spans lines")
	}
}

func TestChatStates_TypingComesBeforeEachReply(t *testing.T) {
	lines := []OverlayLine{{Speaker: 1}, {Speaker: 2}, {Speaker: 2}}
	tl := timelineOf(t, 2, 2, 2)
	st := ChatStates(lines, tl)
	if len(st) != 5 {
		t.Fatalf("states %+v", st)
	}
	if st[0].Shown != 1 || st[1].Typing != 2 || st[1].End != tl.Slots[1].Start || st[3].Typing != 2 || st[4].Shown != 3 || st[4].End != tl.Total {
		t.Fatalf("states %+v", st)
	}
	if math.Abs(st[1].End-st[1].Start-chatTypingLead) > 1e-9 {
		t.Fatalf("typing shows for %.2f s", st[1].End-st[1].Start)
	}
	for i := 1; i < len(st); i++ {
		if st[i].Start != st[i-1].End {
			t.Fatalf("gap or overlap between states %d and %d", i, i+1)
		}
	}
}

func TestChatScreens_OldMessagesScrollAwayInsteadOfOverlappingTheHeader(t *testing.T) {
	var lines []OverlayLine
	var narr []float64
	for i := 0; i < 20; i++ {
		lines = append(lines, OverlayLine{Text: "A message long enough to take two lines in the bubble on screen.", Speaker: 1 + i%2})
		narr = append(narr, 2)
	}
	doc, err := BuildOverlay(Overlay{Format: "chat", Speakers: []string{"A", "B"}, Lines: lines}, timelineOf(t, narr...))
	if err != nil {
		t.Fatal(err)
	}
	pos := regexp.MustCompile(`\\pos\(([0-9.]+),([0-9.]+)\)`)
	bubbles := 0
	for _, m := range pos.FindAllStringSubmatch(doc, -1) {
		y, _ := strconv.ParseFloat(m[2], 64)
		if y < safeTop || (y > safeTop+chatHeaderH && y < chatTop) {
			t.Fatalf("something is drawn above the chat area at y=%v", y)
		}
		if y >= chatTop {
			bubbles++
		}
	}
	if bubbles == 0 {
		t.Fatal("no bubbles drawn")
	}
}

func TestChatCues_PopsOncePerMessageAndClicksWhileTyping(t *testing.T) {
	lines := []OverlayLine{{Speaker: 1}, {Speaker: 2}}
	tl := timelineOf(t, 2, 2)
	w := ChatCues(ChatStates(lines, tl), tl.Total)
	if string(w[:4]) != "RIFF" || string(w[8:12]) != "WAVE" || binary.LittleEndian.Uint32(w[24:28]) != CueRate {
		t.Fatal("not a 48 kHz WAV")
	}
	samples := len(w[44:]) / 2
	if want := int(math.Ceil(tl.Total * CueRate)); samples != want {
		t.Fatalf("%d samples, want %d", samples, want)
	}
	peak := func(from, to float64) int {
		m := 0
		for i := int(from * CueRate); i < int(to*CueRate) && i < samples; i++ {
			v := int(int16(binary.LittleEndian.Uint16(w[44+2*i:])))
			if v < 0 {
				v = -v
			}
			if v > m {
				m = v
			}
		}
		return m
	}
	if peak(0, 0.1) < 3000 || peak(tl.Slots[1].Start, tl.Slots[1].Start+0.1) < 3000 {
		t.Fatal("no pop when a message lands")
	}
	if p := peak(tl.Slots[1].Start-chatTypingLead+0.05, tl.Slots[1].Start-0.06); p < 500 || p > 6000 {
		t.Fatalf("typing clicks peak %d, want quiet but there", p)
	}
	if peak(0.5, 1.5) != 0 {
		t.Fatal("sound between cues")
	}
}
