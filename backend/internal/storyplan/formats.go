package storyplan

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Story formats (#332). A plan's Format says how the video is built from it.
//
//   - FormatStory: the original. The model rewrites the story into scenes, each
//     with its own picture.
//   - FormatReddit: a post read aloud. Scene 1 is the title, shown on a neutral
//     post card; the other scenes are the body, in order.
//   - FormatDialogue: two speakers, each with their own voice. One scene per line.
//   - FormatChat: a text-message conversation. One scene per message.
//
// The three new formats are verbatim: the user's own words are narrated as they
// wrote them, and the model only checks the text and suggests a background. One
// background picture or clip plays behind the whole video, so their scenes have
// no picture, description or keywords of their own.
const (
	FormatStory    = "story"
	FormatReddit   = "reddit"
	FormatDialogue = "dialogue"
	FormatChat     = "chat"
)

// Formats lists every format, the original first.
func Formats() []string {
	return []string{FormatStory, FormatReddit, FormatDialogue, FormatChat}
}

// IsFormat reports whether f names a format. The empty string is the original
// story format, so plans made before formats existed stay valid.
func IsFormat(f string) bool {
	switch f {
	case "", FormatStory, FormatReddit, FormatDialogue, FormatChat:
		return true
	}
	return false
}

// Verbatim reports whether a format narrates the user's words as written, with
// one background behind every scene.
func Verbatim(f string) bool {
	return f == FormatReddit || f == FormatDialogue || f == FormatChat
}

// Conversational reports whether a format has two speakers.
func Conversational(f string) bool {
	return f == FormatDialogue || f == FormatChat
}

// FormatOf returns the plan's format, FormatStory for a plan that has none.
func (p Plan) FormatOf() string {
	if p.Format == "" {
		return FormatStory
	}
	return p.Format
}

// Limits of the verbatim formats. The story limits (MinStoryRunes,
// MaxStoryRunes, MaxTotalSeconds) apply to them too; only the number of scenes
// differs, because a conversation of ten messages is a short one.
const (
	// MinLines and MaxLines bound the scenes of a verbatim plan: lines of a
	// dialogue, messages of a chat, or parts of a post. Forty two-second lines
	// still fit the 90 second limit.
	MinLines = 2
	MaxLines = 40
	// Speakers is the number of speakers in a dialogue or a chat. Group chats
	// and three-way dialogues are not supported.
	Speakers = 2
	// MaxSpeakerNameRunes bounds a speaker's name, which is shown on screen.
	MaxSpeakerNameRunes = 24
	// MaxSpeakerNameWords keeps "I told her: no" from reading as a speaker
	// called "I told her".
	MaxSpeakerNameWords = 3
	// MaxTitleRunes bounds a post title, which is also its first scene.
	MaxTitleRunes = 300
	// postChunkSeconds is how much speech one scene of a post holds. It sits
	// under MaxSceneSeconds so the caption on screen does not go stale.
	postChunkSeconds = 10.0
)

// Speaker is one of the two people in a dialogue or a chat.
type Speaker struct {
	// Name is shown on screen, as the user wrote it.
	Name string `json:"name"`
}

// Line is one line of a dialogue or one message of a chat.
type Line struct {
	// Speaker is 1 or 2: the speaker's place in the order they first speak.
	Speaker int
	Text    string
}

// FormatInput is what the user sends for a verbatim format. Title is used by
// FormatReddit only.
type FormatInput struct {
	Format string
	Title  string
	Text   string
}

// Prepared is a verbatim input after parsing: the lines that become scenes,
// and what was learned about the text. It is what the model is asked about.
type Prepared struct {
	Format   string
	Title    string
	Speakers []Speaker
	Lines    []Line
	// Text is the whole text the check is run on (title and body for a post).
	Text   string
	Script Script
	// Runes is the length of the text the user sent, in characters.
	Runes int
	// Seconds is the estimated spoken length.
	Seconds float64
}

// PrepareFormat parses and validates a verbatim input without calling the
// model, so a request that cannot be planned costs nothing. The error is an
// ErrInvalidStory whose reason is safe to show to the user.
func PrepareFormat(in FormatInput) (Prepared, error) {
	switch in.Format {
	case FormatReddit:
		return preparePost(in.Title, in.Text)
	case FormatDialogue, FormatChat:
		return prepareConversation(in.Format, in.Text)
	}
	return Prepared{}, invalidStory("that story format is not known")
}

// prepareConversation reads "Name: words" lines. A line that does not start
// with a name continues the line before it, so a long message can be wrapped.
func prepareConversation(format, raw string) (Prepared, error) {
	text, err := NormalizeStory(raw)
	if err != nil {
		return Prepared{}, err
	}
	var speakers []Speaker
	var lines []Line
	for _, row := range strings.Split(text, "\n") {
		row = strings.TrimSpace(row)
		if row == "" {
			continue
		}
		name, words, ok := splitSpeaker(row)
		if !ok {
			if len(lines) == 0 {
				return Prepared{}, invalidStory("start each line with the speaker's name and a colon, for example \"Sam: Are you awake?\"")
			}
			lines[len(lines)-1].Text += " " + row
			continue
		}
		who := 0
		for i, s := range speakers {
			if strings.EqualFold(s.Name, name) {
				who = i + 1
				break
			}
		}
		if who == 0 {
			if len(speakers) == Speakers {
				return Prepared{}, invalidStory("a %s has two speakers, and this one names more than two", formatNoun(format))
			}
			speakers = append(speakers, Speaker{Name: name})
			who = len(speakers)
		}
		lines = append(lines, Line{Speaker: who, Text: words})
	}
	if len(speakers) < Speakers {
		return Prepared{}, invalidStory("a %s needs two speakers: write each line as \"Name: words\" with two different names", formatNoun(format))
	}
	if err := checkLines(lines, "line"); err != nil {
		return Prepared{}, err
	}
	return finishPrepared(Prepared{Format: format, Speakers: speakers, Lines: lines, Text: text, Runes: utf8.RuneCountInString(text)})
}

// splitSpeaker splits "Name: words". It reports false when the line has no
// speaker: no colon, nothing before it, a "name" too long to be one, or a time
// such as "10:30".
func splitSpeaker(row string) (name, words string, ok bool) {
	i := strings.IndexRune(row, ':')
	if i <= 0 {
		return "", "", false
	}
	name = cleanText(row[:i], MaxSpeakerNameRunes+1)
	words = strings.TrimSpace(row[i+1:])
	if name == "" || utf8.RuneCountInString(name) > MaxSpeakerNameRunes || len(strings.Fields(name)) > MaxSpeakerNameWords {
		return "", "", false
	}
	letter := false
	for _, r := range name {
		if unicode.IsLetter(r) {
			letter = true
			break
		}
	}
	if !letter {
		return "", "", false
	}
	return name, words, true
}

// preparePost splits a post body into scenes of about postChunkSeconds of
// speech each, breaking between sentences, after a title scene.
func preparePost(rawTitle, rawBody string) (Prepared, error) {
	title := cleanText(rawTitle, MaxTitleRunes*2)
	switch {
	case title == "":
		return Prepared{}, invalidStory("add a title for the post")
	case utf8.RuneCountInString(title) > MaxTitleRunes:
		return Prepared{}, invalidStory("the title is too long: the limit is %d characters", MaxTitleRunes)
	case estimateSpeech(title) > MaxSceneSeconds:
		return Prepared{}, invalidStory("the title is too long to read in one go: shorten it")
	}
	body, err := NormalizeStory(rawBody)
	if err != nil {
		return Prepared{}, err
	}
	lines := []Line{{Text: title}}
	for _, para := range strings.Split(body, "\n") {
		var chunk []string
		flush := func() {
			if len(chunk) > 0 {
				lines = append(lines, Line{Text: strings.Join(chunk, " ")})
				chunk = nil
			}
		}
		for _, sentence := range sentences(para) {
			for _, piece := range splitLong(sentence) {
				next := strings.Join(append(append([]string(nil), chunk...), piece), " ")
				if len(chunk) > 0 && (estimateSpeech(next) > postChunkSeconds || utf8.RuneCountInString(next) > MaxNarrationRunes) {
					flush()
				}
				chunk = append(chunk, piece)
			}
		}
		flush()
	}
	if err := checkLines(lines, "part"); err != nil {
		return Prepared{}, err
	}
	return finishPrepared(Prepared{
		Format: FormatReddit, Title: title, Lines: lines,
		Text:  title + "\n\n" + body,
		Runes: utf8.RuneCountInString(title) + utf8.RuneCountInString(body),
	})
}

// sentences splits a paragraph after each sentence terminator that is followed
// by a space, keeping the terminator.
func sentences(para string) []string {
	var out []string
	runes := []rune(strings.TrimSpace(para))
	start := 0
	for i, r := range runes {
		if strings.ContainsRune(".!?\u2026\u0964\u0965", r) && (i+1 == len(runes) || unicode.IsSpace(runes[i+1])) {
			if s := strings.TrimSpace(string(runes[start : i+1])); s != "" {
				out = append(out, s)
			}
			start = i + 1
		}
	}
	if s := strings.TrimSpace(string(runes[start:])); s != "" {
		out = append(out, s)
	}
	return out
}

// splitLong cuts a sentence too long for one scene at word boundaries.
func splitLong(sentence string) []string {
	if estimateSpeech(sentence) <= postChunkSeconds && utf8.RuneCountInString(sentence) <= MaxNarrationRunes {
		return []string{sentence}
	}
	words := strings.Fields(sentence)
	per := int(postChunkSeconds * WordsPerSecond)
	var out []string
	for len(words) > 0 {
		n := per
		if n > len(words) {
			n = len(words)
		}
		piece := strings.Join(words[:n], " ")
		for n > 1 && utf8.RuneCountInString(piece) > MaxNarrationRunes {
			n--
			piece = strings.Join(words[:n], " ")
		}
		out = append(out, piece)
		words = words[n:]
	}
	return out
}

// checkLines cleans each line and holds it to the per-scene rules. kind names a
// line in messages ("line 3", "part 3").
func checkLines(lines []Line, kind string) error {
	if len(lines) < MinLines {
		return invalidStory("write at least %d %ss", MinLines, kind)
	}
	if len(lines) > MaxLines {
		return invalidStory("this has %d %ss and the limit is %d: shorten it", len(lines), kind, MaxLines)
	}
	for i := range lines {
		n := i + 1
		text := cleanText(lines[i].Text, MaxNarrationRunes*2)
		switch {
		case text == "":
			return invalidStory("%s %d has no words", kind, n)
		case utf8.RuneCountInString(text) > MaxNarrationRunes:
			return invalidStory("%s %d is too long: split it in two", kind, n)
		case estimateSpeech(text) > MaxSceneSeconds*1.2:
			return invalidStory("%s %d is too long to read in one go: split it in two", kind, n)
		}
		lines[i].Text = text
	}
	return nil
}

// finishPrepared works out the script and the spoken length, and refuses a
// text that would run over the video limit when read aloud. Verbatim text is
// never shortened for the user, so this is checked before the model is asked.
func finishPrepared(p Prepared) (Prepared, error) {
	p.Script = DominantScript(p.Text)
	total := 0.0
	for _, l := range p.Lines {
		d, _ := sceneDuration(nil, estimateSpeech(l.Text))
		total += d
	}
	p.Seconds = round1(total)
	if total > MaxTotalSeconds {
		return Prepared{}, invalidStory("read aloud, this would take about %.0f seconds and the limit is %.0f: shorten it", total, MaxTotalSeconds)
	}
	return p, nil
}

func formatNoun(format string) string {
	if format == FormatChat {
		return "chat story"
	}
	return "dialogue"
}

// buildVerbatimPlan makes the plan of a prepared input: one scene per line, in
// order, with the background the check suggested still to be chosen.
func buildVerbatimPlan(p Prepared, language string, keywords []string, mediaType string) Plan {
	scenes := make([]Scene, len(p.Lines))
	for i, l := range p.Lines {
		d, _ := sceneDuration(nil, estimateSpeech(l.Text))
		scenes[i] = Scene{Narration: l.Text, Speaker: l.Speaker, Duration: d}
	}
	plan := Plan{
		Format:             p.Format,
		Language:           language,
		Hook:               firstSentence(p.Lines[0].Text, MaxHookWords),
		Title:              p.Title,
		Speakers:           p.Speakers,
		Scenes:             scenes,
		BackgroundKeywords: keywords,
		BackgroundType:     mediaType,
	}
	plan.TotalSeconds = round1(sumDurations(scenes))
	return plan
}
