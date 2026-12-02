package storyvideo

import (
	"fmt"
	"math"
	"strings"
	"sync"
	"unicode"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"

	"github.com/rahul/indifferent/backend/internal/shorts/render"
)

// The story formats (#332) draw on top of the background: a post card, a
// speaker's name, or a chat screen. All of it is one ASS file burned in by
// libass, the same library that draws the captions, so text is shaped the same
// way (Hindi conjuncts included) and no image is made per frame. Shapes are ASS
// drawings; text sits inside them at positions worked out here.
//
// Boxes are sized from the text, so the text has to be measured. The overlay
// uses the Go fonts, which ship inside this binary: the worker writes them to a
// fonts directory and libass is pointed at it (FontsDir), so the font measured
// is the font drawn. A letter the Go fonts lack (Devanagari, in a Hindi post
// title) falls back to a system font in libass and is measured here at a
// conservative estimate.

// OverlayFont is the family the overlay's styles name.
const OverlayFont = "Go"

// FontFiles are the font files to write into the fonts directory, by name.
func FontFiles() map[string][]byte {
	return map[string][]byte{"go-regular.ttf": goregular.TTF, "go-bold.ttf": gobold.TTF}
}

// Overlay is one story format's drawing, for BuildOverlay.
type Overlay struct {
	// Format is storyplan.FormatReddit, FormatDialogue or FormatChat.
	Format string
	// Title is a post's title.
	Title string
	// Speakers are a dialogue's or a chat's two names, in speaker order.
	Speakers []string
	// Lines are the scenes' text and speaker (from 1), in order.
	Lines []OverlayLine
	// CaptionPosition is where captions sit (top, middle or bottom), so a
	// speaker's name goes just above them.
	CaptionPosition string
}

// OverlayLine is one scene.
type OverlayLine struct {
	Text    string
	Speaker int
}

// Layout, in pixels of the 1080x1920 frame.
const (
	// safeTop and safeBottom keep drawings clear of what Shorts, Reels and
	// TikTok draw over a video: the top bar, and the caption and buttons below.
	safeTop    = 150
	safeBottom = 1560

	chatTextSize   = 46
	chatPadX       = 30
	chatPadY       = 20
	chatMaxText    = 720
	chatGap        = 16
	chatRadius     = 34
	chatSide       = 60
	chatHeaderH    = 120
	chatTop        = safeTop + chatHeaderH + 30
	chatTypingW    = 150
	chatTypingH    = 86
	chatTypingLead = 0.7 // how long the typing bubble shows before a message

	cardX       = 70
	cardW       = 940
	cardPad     = 44
	cardAvatar  = 68
	cardTitle   = 58
	cardNameSz  = 36
	cardMetaSz  = 30
	cardRadius  = 28
	tagTextSize = 40
	tagH        = 76
	tagPadX     = 30
)

// Colours, as "RRGGBB". The overlay is neutral on purpose: no app's colours,
// logo or layout is copied.
const (
	colWhite     = "FFFFFF"
	colInk       = "141414"
	colMuted     = "6B6B6B"
	colLeft      = "E9E9EB"
	colRight     = "2F6FED"
	colAvatar    = "B9B9BE"
	colSpeaker1  = "FFB020"
	colSpeaker2  = "4FC3F7"
	colTypingDot = "8E8E93"
)

// BuildOverlay returns the ASS document that draws the format over the
// timeline. Lines must match the timeline's slots one for one.
func BuildOverlay(o Overlay, tl Timeline) (string, error) {
	if len(o.Lines) != len(tl.Slots) {
		return "", fmt.Errorf("%d lines for a timeline of %d", len(o.Lines), len(tl.Slots))
	}
	var ev []string
	switch o.Format {
	case "reddit":
		ev = postCard(o.Title, tl.Slots[0])
	case "dialogue":
		if len(o.Speakers) != 2 {
			return "", fmt.Errorf("a dialogue has two speakers, not %d", len(o.Speakers))
		}
		ev = speakerTags(o, tl)
	case "chat":
		if len(o.Speakers) != 2 {
			return "", fmt.Errorf("a chat has two speakers, not %d", len(o.Speakers))
		}
		ev = chatScreens(o, tl)
	default:
		return "", fmt.Errorf("no overlay for format %q", o.Format)
	}
	var b strings.Builder
	b.WriteString("[Script Info]\nScriptType: v4.00+\nPlayResX: 1080\nPlayResY: 1920\nWrapStyle: 2\nScaledBorderAndShadow: yes\n\n")
	b.WriteString("[V4+ Styles]\nFormat: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, Encoding\n")
	b.WriteString("Style: O," + OverlayFont + ",40,&H00FFFFFF,&H00FFFFFF,&H00000000,&H00000000,0,0,0,0,100,100,0,0,1,0,0,7,0,0,0,1\n\n")
	b.WriteString("[Events]\nFormat: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\n")
	for _, e := range ev {
		b.WriteString(e)
		b.WriteByte('\n')
	}
	return b.String(), nil
}

// event is one Dialogue line. Shapes go on layer 0 and text on layer 1, so
// text is always drawn over its box.
func event(layer int, start, end float64, text string) string {
	return fmt.Sprintf("Dialogue: %d,%s,%s,O,,0,0,0,,%s", layer, render.ASSTime(start), render.ASSTime(end), text)
}

// assColour is an ASS colour tag value for "RRGGBB": &HBBGGRR&.
func assColour(rgb string) string {
	return "&H" + rgb[4:6] + rgb[2:4] + rgb[0:2] + "&"
}

// shape draws a rounded rectangle w by h with its top-left corner at (x, y).
// alpha is 0 (opaque) to 255 (invisible).
func shape(layer int, start, end float64, x, y, w, h, r float64, rgb string, alpha int) string {
	r = math.Min(r, math.Min(w, h)/2)
	k := r * 0.4477 // bezier control offset for a quarter circle
	p := fmt.Sprintf("m %s 0 l %s 0 b %s 0 %s %s %s %s l %s %s b %s %s %s %s %s %s l %s %s b %s %s 0 %s 0 %s l 0 %s b 0 %s %s 0 %s 0",
		n(r), n(w-r),
		n(w-k), n(w), n(k), n(w), n(r),
		n(w), n(h-r),
		n(w), n(h-k), n(w-k), n(h), n(w-r), n(h),
		n(r), n(h),
		n(k), n(h), n(h-k), n(h-r),
		n(r),
		n(k), n(k), n(r))
	return event(layer, start, end, fmt.Sprintf(`{\an7\pos(%s,%s)\p1\bord0\shad0\1c%s\1a&H%02X&}%s{\p0}`, n(x), n(y), assColour(rgb), alpha, p))
}

// text draws lines (already wrapped) at (x, y) with the given alignment
// (\an7 top-left, \an4 middle-left, \an5 centre).
func text(start, end float64, an int, x, y float64, size int, bold bool, rgb string, lines []string) string {
	esc := make([]string, len(lines))
	for i, l := range lines {
		esc[i] = render.EscapeASS(l)
	}
	b := 0
	if bold {
		b = 1
	}
	return event(1, start, end, fmt.Sprintf(`{\an%d\pos(%s,%s)\fn%s\fs%d\b%d\bord0\shad0\q2\1c%s}%s`,
		an, n(x), n(y), OverlayFont, size, b, assColour(rgb), strings.Join(esc, `\N`)))
}

// n writes a coordinate with at most one decimal.
func n(v float64) string {
	return strings.TrimSuffix(strings.TrimSuffix(fmt.Sprintf("%.1f", v), "0"), ".")
}

// ---------------------------------------------------------------------------
// Measuring

var (
	fontsOnce sync.Once
	fontReg   *opentype.Font
	fontBold  *opentype.Font
	facesMu   sync.Mutex
	faces     = map[[2]int]font.Face{}
)

func loadFonts() {
	fontsOnce.Do(func() {
		var err error
		if fontReg, err = opentype.Parse(goregular.TTF); err != nil {
			panic(err)
		}
		if fontBold, err = opentype.Parse(gobold.TTF); err != nil {
			panic(err)
		}
	})
}

// face is the Go font at an ASS size. libass sizes a font so that its ascent
// and descent together are the ASS size, not its em, so the face is scaled the
// same way.
func face(size int, bold bool) font.Face {
	loadFonts()
	b := 0
	if bold {
		b = 1
	}
	facesMu.Lock()
	defer facesMu.Unlock()
	if f, ok := faces[[2]int{size, b}]; ok {
		return f
	}
	fnt := fontReg
	if bold {
		fnt = fontBold
	}
	probe, _ := opentype.NewFace(fnt, &opentype.FaceOptions{Size: 100, DPI: 72})
	m := probe.Metrics()
	cell := float64(m.Ascent+m.Descent) / 64 / 100
	f, _ := opentype.NewFace(fnt, &opentype.FaceOptions{Size: float64(size) / cell, DPI: 72})
	faces[[2]int{size, b}] = f
	return f
}

// textWidth measures s as libass will draw it, in pixels. A letter the Go font
// lacks is counted at 0.7 of the size, more than a Devanagari letter needs.
func textWidth(s string, size int, bold bool) float64 {
	f := face(size, bold)
	var w fixed.Int26_6
	prev := rune(-1)
	for _, r := range s {
		adv, ok := f.GlyphAdvance(r)
		if !ok || (adv == 0 && !unicode.IsMark(r)) {
			w += fixed.I(int(float64(size)*0.7 + 0.5))
			prev = -1
			continue
		}
		if prev >= 0 {
			w += f.Kern(prev, r)
		}
		w += adv
		prev = r
	}
	return float64(w) / 64 * 1.03 // a little slack for hinting differences
}

// wrap breaks s into lines no wider than max, between words, and inside a word
// only when the word alone is too wide.
func wrap(s string, size int, bold bool, max float64) []string {
	var lines []string
	line := ""
	for _, word := range strings.Fields(s) {
		next := word
		if line != "" {
			next = line + " " + word
		}
		if textWidth(next, size, bold) <= max {
			line = next
			continue
		}
		if line != "" {
			lines = append(lines, line)
			line = ""
		}
		for textWidth(word, size, bold) > max {
			cut := 1
			runes := []rune(word)
			for cut < len(runes) && textWidth(string(runes[:cut+1]), size, bold) <= max {
				cut++
			}
			lines = append(lines, string(runes[:cut]))
			word = string(runes[cut:])
		}
		line = word
	}
	if line != "" {
		lines = append(lines, line)
	}
	if len(lines) == 0 {
		lines = []string{""}
	}
	return lines
}

// widest is the width of the widest line.
func widest(lines []string, size int, bold bool) float64 {
	w := 0.0
	for _, l := range lines {
		w = math.Max(w, textWidth(l, size, bold))
	}
	return w
}

// ---------------------------------------------------------------------------
// Post card

// postCard draws a neutral card with the title while the title is read: an
// avatar circle, "Anonymous" and "Story", then the title. No site's name, logo,
// icons or colours are used.
func postCard(title string, slot Slot) []string {
	start, end := slot.Start, slot.Start+slot.Show
	lines := wrap(title, cardTitle, true, cardW-2*cardPad)
	titleH := float64(len(lines)) * cardTitle
	h := cardPad + cardAvatar + 28 + titleH + cardPad
	y := math.Round((Height-h)/2 - 80)
	ax := float64(cardX + cardPad)
	ay := y + cardPad
	return []string{
		shape(0, start, end, cardX, y, cardW, h, cardRadius, colWhite, 0),
		shape(0, start, end, ax, ay, cardAvatar, cardAvatar, cardAvatar/2, colAvatar, 0),
		text(start, end, 7, ax+cardAvatar+20, ay+2, cardNameSz, true, colInk, []string{"Anonymous"}),
		text(start, end, 7, ax+cardAvatar+20, ay+2+cardNameSz, cardMetaSz, false, colMuted, []string{"Story"}),
		text(start, end, 7, ax, ay+cardAvatar+28, cardTitle, true, colInk, lines),
	}
}

// ---------------------------------------------------------------------------
// Dialogue: the speaker's name above the captions

// tagY is the top of the name tag for a caption position.
func tagY(position string) float64 {
	switch position {
	case "top":
		return 560
	case "middle":
		return 740
	}
	return 1500
}

func speakerTags(o Overlay, tl Timeline) []string {
	var ev []string
	y := tagY(o.CaptionPosition)
	for i, l := range o.Lines {
		if l.Speaker < 1 || l.Speaker > 2 {
			continue
		}
		name := o.Speakers[l.Speaker-1]
		col := colSpeaker1
		if l.Speaker == 2 {
			col = colSpeaker2
		}
		slot := tl.Slots[i]
		start, end := slot.Start, slot.Start+slot.Span
		w := textWidth(name, tagTextSize, true) + 2*tagPadX
		ev = append(ev,
			shape(0, start, end, math.Round(Width/2-w/2), y, w, tagH, tagH/2, col, 0),
			text(start, end, 5, Width/2, y+tagH/2, tagTextSize, true, colInk, []string{name}),
		)
	}
	return ev
}

// ---------------------------------------------------------------------------
// Chat: a conversation that fills up message by message

// bubble is one message on screen, measured.
type bubble struct {
	speaker int // 1 is on the left, 2 on the right; 0 is the typing bubble
	side    int // the typing bubble's side
	lines   []string
	w, h    float64
}

func measureBubble(l OverlayLine) bubble {
	lines := wrap(l.Text, chatTextSize, false, chatMaxText)
	return bubble{
		speaker: l.Speaker,
		lines:   lines,
		w:       widest(lines, chatTextSize, false) + 2*chatPadX,
		h:       float64(len(lines))*chatTextSize + 2*chatPadY,
	}
}

// ChatState is one stretch of time with the same messages on screen, exported
// for tests and for the sound cues.
type ChatState struct {
	Start, End float64
	// Shown is how many messages are on screen (the first Shown lines).
	Shown int
	// Typing is the speaker typing the next message, or 0.
	Typing int
}

// ChatStates lays the chat out in time: message k appears when its narration
// starts, and the next speaker's typing bubble shows for chatTypingLead
// seconds before their message, or less when the messages are close together.
func ChatStates(lines []OverlayLine, tl Timeline) []ChatState {
	var out []ChatState
	for k := range lines {
		start := tl.Slots[k].Start
		end := tl.Total
		if k+1 < len(lines) {
			next := tl.Slots[k+1].Start
			typing := math.Max(start+0.3, next-chatTypingLead)
			if typing < next {
				out = append(out, ChatState{Start: start, End: typing, Shown: k + 1})
				out = append(out, ChatState{Start: typing, End: next, Shown: k + 1, Typing: lines[k+1].Speaker})
				continue
			}
			end = next
		}
		out = append(out, ChatState{Start: start, End: end, Shown: k + 1})
	}
	return out
}

func chatScreens(o Overlay, tl Timeline) []string {
	bubbles := make([]bubble, len(o.Lines))
	for i, l := range o.Lines {
		bubbles[i] = measureBubble(l)
	}
	// The header shows the person on the left, as a messaging app shows the
	// other side of the conversation. It stays for the whole video.
	other := o.Speakers[0]
	ev := []string{
		shape(0, 0, tl.Total, chatSide, safeTop, Width-2*chatSide, chatHeaderH, chatRadius, colWhite, 20),
		shape(0, 0, tl.Total, chatSide+30, safeTop+(chatHeaderH-76)/2, 76, 76, 38, colAvatar, 0),
		text(0, tl.Total, 5, chatSide+30+38, safeTop+chatHeaderH/2, 38, true, colWhite, []string{initial(other)}),
		text(0, tl.Total, 4, chatSide+30+76+24, safeTop+chatHeaderH/2, 42, true, colInk, []string{other}),
	}
	for _, st := range ChatStates(o.Lines, tl) {
		items := append([]bubble(nil), bubbles[:st.Shown]...)
		if st.Typing > 0 {
			items = append(items, bubble{side: st.Typing, w: chatTypingW, h: chatTypingH})
		}
		// Newest at the bottom; older ones move up, and those that no longer
		// fit under the header are not drawn.
		y := float64(safeBottom)
		for i := len(items) - 1; i >= 0; i-- {
			it := items[i]
			y -= it.h
			if y < chatTop {
				break
			}
			ev = append(ev, drawBubble(st.Start, st.End, it, y)...)
			y -= chatGap
		}
	}
	return ev
}

func drawBubble(start, end float64, b bubble, y float64) []string {
	side := b.speaker
	if side == 0 {
		side = b.side
	}
	x := float64(chatSide)
	bg, fg := colLeft, colInk
	if side == 2 {
		x = Width - chatSide - b.w
		bg, fg = colRight, colWhite
	}
	ev := []string{shape(0, start, end, x, y, b.w, b.h, chatRadius, bg, 0)}
	if b.speaker == 0 {
		dot, alpha := colTypingDot, 0
		if side == 2 {
			dot, alpha = colWhite, 70
		}
		for i := 0; i < 3; i++ {
			ev = append(ev, shape(0, start, end, x+38+float64(i)*28, y+b.h/2-9, 18, 18, 9, dot, alpha))
		}
		return ev
	}
	return append(ev, text(start, end, 7, x+chatPadX, y+chatPadY, chatTextSize, false, fg, b.lines))
}

// initial is the first letter of a name, upper case.
func initial(name string) string {
	for _, r := range name {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return strings.ToUpper(string(r))
		}
	}
	return "?"
}
