package storyvideo

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rahul/indifferent/backend/internal/models"
	"github.com/rahul/indifferent/backend/internal/shorts/render"
)

// formatFixture renders one story format over a grey background clip, with
// tones for narration, and returns the video and its timeline.
func renderFormat(t *testing.T, o Overlay, narr []float64, captions bool, cues bool) (string, Timeline) {
	t.Helper()
	needFFmpeg(t)
	if testing.Short() {
		t.Skip("renders real video; skipped with -short")
	}
	dir := t.TempDir()
	bg := filepath.Join(dir, "bg.mp4")
	run(t, "ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=c=0x404040:s=1080x1920:r=30:d=3", "-c:v", "libx264", "-pix_fmt", "yuv420p", "-y", bg)
	var narrations []string
	for i, d := range narr {
		p := filepath.Join(dir, fmt.Sprintf("n%d.mp3", i+1))
		run(t, "ffmpeg", "-v", "error", "-f", "lavfi", "-i", fmt.Sprintf("sine=frequency=300:duration=%.2f", d), "-c:a", "libmp3lame", "-y", p)
		narrations = append(narrations, "n"+fmt.Sprint(i+1)+".mp3")
	}
	tl, err := BuildTimeline(narr)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := BuildOverlay(o, tl)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "overlay.ass"), []byte(doc), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "fonts"), 0o700); err != nil {
		t.Fatal(err)
	}
	for name, data := range FontFiles() {
		if err := os.WriteFile(filepath.Join(dir, "fonts", name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	spec := FormatSpec{
		Background: Scene{Kind: KindVideo, MediaPath: "bg.mp4", Width: 1080, Height: 1920},
		Narrations: narrations, Timeline: tl, OverlayPath: "overlay.ass", FontsDir: "fonts", OutputPath: "out.mp4",
	}
	if captions {
		var words []SceneWords
		for i, l := range o.Lines {
			sw := SceneWords{AudioSeconds: narr[i]}
			if !(o.Format == "reddit" && i == 0) {
				sw.Words = EvenWords(l.Text, narr[i])
			}
			words = append(words, sw)
		}
		placed, err := PlaceWords(words, tl)
		if err != nil {
			t.Fatal(err)
		}
		style := models.CaptionStyle{Preset: "bold", Position: o.CaptionPosition}
		capDoc, ext := render.BuildCaptions(placed.Words, style, placed.BreakBefore)
		if err := os.WriteFile(filepath.Join(dir, "captions"+ext), []byte(capDoc), 0o600); err != nil {
			t.Fatal(err)
		}
		spec.CaptionsPath, spec.Caption = "captions"+ext, style
	}
	if cues {
		if err := os.WriteFile(filepath.Join(dir, "cues.wav"), ChatCues(ChatStates(o.Lines, tl), tl.Total), 0o600); err != nil {
			t.Fatal(err)
		}
		spec.CuesPath = "cues.wav"
	}
	args, err := BuildFormatArgs(spec)
	if err != nil {
		t.Fatal(err)
	}
	cmd := append([]string{"-v", "error", "-nostdin"}, args...)
	runIn(t, dir, "ffmpeg", cmd...)
	out := filepath.Join(dir, "out.mp4")
	if keep := os.Getenv("STORYVIDEO_KEEP"); keep != "" {
		data, _ := os.ReadFile(out)
		_ = os.WriteFile(filepath.Join(keep, o.Format+".mp4"), data, 0o644)
	}
	return out, tl
}

func runIn(t *testing.T, dir, name string, args ...string) {
	t.Helper()
	wd, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(wd)
	run(t, name, args...)
}

var chatOverlay = Overlay{
	Format:   "chat",
	Speakers: []string{"Mum", "Me"},
	Lines: []OverlayLine{
		{Text: "Where are you? It is almost midnight.", Speaker: 1},
		{Text: "At the station. The last train is late again.", Speaker: 2},
		{Text: "Call me when you get in, please.", Speaker: 1},
	},
}

func TestRenderFormat_ChatDrawsTheHeaderBubblesAndTyping(t *testing.T) {
	out, tl := renderFormat(t, chatOverlay, []float64{2.0, 2.2, 1.8}, false, true)
	p := probe(t, out)
	if len(p.Streams) != 2 || p.Streams[0].Width != Width || p.Streams[0].Height != Height {
		t.Fatalf("streams %+v", p.Streams)
	}
	grey := [3]int{59, 59, 59} // the 0x404040 background, dimmed

	// The header is drawn for the whole video.
	if px := pixel(t, out, 0.5, 300, safeTop+10); near(px, grey, 20) {
		t.Errorf("no header at the top: %v", px)
	}
	// The first message is on the left, light grey, at the bottom.
	if px := pixel(t, out, tl.Slots[0].Start+0.5, chatSide+12, safeBottom-40); !near(px, [3]int{0xE9, 0xE9, 0xEB}, 12) {
		t.Errorf("message 1 bubble %v", px)
	}
	// Before message 2, the right side shows the typing bubble.
	typing := tl.Slots[1].Start - 0.2
	if px := pixel(t, out, typing, Width-chatSide-20, safeBottom-chatTypingH/2); !near(px, [3]int{0x2F, 0x6F, 0xED}, 25) {
		t.Errorf("no typing bubble on the right before message 2: %v", px)
	}
	// Once message 2 is in, it is on the right, blue, and message 1 moved up.
	if px := pixel(t, out, tl.Slots[1].Start+0.5, Width-chatSide-12, safeBottom-40); !near(px, [3]int{0x2F, 0x6F, 0xED}, 25) {
		t.Errorf("message 2 bubble %v", px)
	}
	if px := pixel(t, out, tl.Slots[1].Start+0.5, chatSide+12, safeBottom-40); !near(px, grey, 20) {
		t.Errorf("message 1 did not move up: %v", px)
	}
}

func TestRenderFormat_PostShowsTheCardOnlyWhileTheTitleIsRead(t *testing.T) {
	o := Overlay{Format: "reddit", Title: "My neighbour keeps leaving notes on my car", CaptionPosition: "bottom",
		Lines: []OverlayLine{{Text: "My neighbour keeps leaving notes on my car"}, {Text: "It started a month ago, one note every morning."}}}
	out, tl := renderFormat(t, o, []float64{2.5, 3.0}, true, false)
	white := [3]int{255, 255, 255}
	if px := pixel(t, out, 1.0, cardX+20, Height/2-80); !near(px, white, 10) {
		t.Errorf("no card during the title: %v", px)
	}
	if px := pixel(t, out, tl.Slots[1].Start+1.0, cardX+20, Height/2-80); near(px, white, 40) {
		t.Errorf("the card stayed after the title: %v", px)
	}
}

func TestRenderFormat_DialogueTagsEachLineWithItsSpeaker(t *testing.T) {
	o := Overlay{Format: "dialogue", Speakers: []string{"Sam", "Riya"}, CaptionPosition: "bottom",
		Lines: []OverlayLine{{Text: "Are you awake?", Speaker: 1}, {Text: "It is three in the morning.", Speaker: 2}}}
	out, tl := renderFormat(t, o, []float64{2.0, 2.4}, true, false)
	y := int(tagY("bottom")) + tagH/2
	x := Width/2 - int(textWidth("Riya", tagTextSize, true)/2) - 8
	if px := pixel(t, out, tl.Slots[0].Start+0.5, x, y); !near(px, [3]int{0xFF, 0xB0, 0x20}, 25) {
		t.Errorf("Sam's tag %v", px)
	}
	if px := pixel(t, out, tl.Slots[1].Start+0.5, x, y); !near(px, [3]int{0x4F, 0xC3, 0xF7}, 25) {
		t.Errorf("Riya's tag %v", px)
	}
}

func TestRenderFormat_TheOverlayUsesTheBundledFont(t *testing.T) {
	needFFmpeg(t)
	doc, err := BuildOverlay(chatOverlay, Timeline{Slots: []Slot{{0, 2, 2.4}, {2, 2, 2.4}, {4, 2, 2.4}}, Total: 6.4})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(doc, `\fnGo`) || !strings.Contains(doc, "Style: O,Go,") {
		t.Fatal("the overlay must name the font it was measured with")
	}
}
