package release

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"
)

// The fixtures are real release notes of this (private) repository.
func fixture(t *testing.T, tag string) (string, string) {
	t.Helper()
	var r struct{ Name, Body string }
	raw, err := os.ReadFile(filepath.Join("testdata", tag+".json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &r); err != nil {
		t.Fatal(err)
	}
	return r.Name, r.Body
}

var leaks = regexp.MustCompile(`#\d|\b[A-Z]{2,}-\d|https?:|github|@[A-Za-z]|\]\(|\*\*|<|>|` + "`")

func allText(c Content) string {
	parts := []string{c.Title, c.Summary}
	for _, h := range c.Highlights {
		parts = append(parts, h.Title, h.Text)
	}
	return strings.Join(parts, "\n")
}

func TestParse_RealReleaseNotesKeepOnlyWhatUsersMaySee(t *testing.T) {
	for _, tag := range []string{"v1.10.0", "v1.9.0", "v1.8.0", "v.1.5.0"} {
		name, body := fixture(t, tag)
		c := Parse(name, body)
		text := allText(c)
		if m := leaks.FindString(text); m != "" {
			t.Errorf("%s: %q leaked into the draft:\n%s", tag, m, text)
		}
		for _, internal := range []string{"task revision", "go test", "What's Changed", "Full Changelog", "pull/", "RahulKumar1119"} {
			if strings.Contains(text, internal) {
				t.Errorf("%s: internal detail %q in the draft", tag, internal)
			}
		}
		if strings.HasPrefix(c.Title, "v") || c.Title == "" {
			t.Errorf("%s: title %q", tag, c.Title)
		}
		if utf8.RuneCountInString(c.Summary) > MaxSummary || len(c.Highlights) > MaxHighlights {
			t.Errorf("%s: over the limits", tag)
		}
		for _, h := range c.Highlights {
			if utf8.RuneCountInString(h.Title) > MaxHLTitle || utf8.RuneCountInString(h.Text) > MaxHLText {
				t.Errorf("%s: highlight over the limits: %q", tag, h.Title)
			}
		}
	}
}

func TestParse_V1_10_0(t *testing.T) {
	c := Parse(fixture(t, "v1.10.0"))
	if c.Title != "Caption Studio, Shorts Titles & Description, Story Scene Editor" {
		t.Errorf("title %q", c.Title)
	}
	if !strings.HasPrefix(c.Summary, "This release makes captions fit") {
		t.Errorf("summary %q", c.Summary)
	}
	if len(c.Highlights) != 7 {
		t.Fatalf("%d highlights, want the 7 under Highlights", len(c.Highlights))
	}
	if c.Highlights[0].Title != "Captions that fit" || c.Highlights[1].Title != "Caption studio" {
		t.Errorf("first highlights %+v", c.Highlights[:2])
	}
	// "Upgrading" and "Known issue" are under "Good to know", not Highlights.
	for _, h := range c.Highlights {
		if h.Title == "Upgrading" || h.Title == "Known issue" {
			t.Errorf("internal section taken as a highlight: %q", h.Title)
		}
	}
}

func TestParse_WithoutAHighlightsSectionThereAreNone(t *testing.T) {
	c := Parse(fixture(t, "v1.8.0"))
	if len(c.Highlights) != 0 {
		t.Errorf("%d highlights guessed from other sections", len(c.Highlights))
	}
	if c.Title != "Introducing Story2Shorts AI & Cinematic Video Effects" || c.Summary == "" {
		t.Errorf("%+v", c)
	}
}

func TestParse_VersionPrefixes(t *testing.T) {
	for in, want := range map[string]string{
		"v1.10.0 - Caption Studio":  "Caption Studio",
		"v1.8.0 — Introducing It":   "Introducing It",
		"v.1.5.0 -  Complete":       "Complete",
		"1.2: Watermarks":           "Watermarks",
		"Big release":               "Big release",
		"v2.0.0-beta.1 – New Thing": "New Thing",
	} {
		if got := Parse(in, "").Title; got != want {
			t.Errorf("Parse(%q) title %q, want %q", in, got, want)
		}
	}
}

func TestCleanText(t *testing.T) {
	for in, want := range map[string]string{
		"See [the docs](https://x.example/y) now":      "See the docs now",
		"Fixed (#12, #13) the bug":                     "Fixed the bug",
		"Security (SEC-01, 02, #340 to #345): done":    "Security: done",
		"Thanks @someone for this":                     "Thanks for this",
		"Run `go test` first":                          "Run go test first",
		"**Bold** and _it_":                            "Bold and it",
		"<script>alert(1)</script> hi":                 "scriptalert(1)/script hi",
		"Visit https://github.com/o/r/pull/1 for more": "Visit for more",
		"Line\none\ttab\u0000nul":                      "Line one tabnul",
		"   ":                                          "",
		"Story to video (part of #193) is here":        "Story to video is here",
		"Merged in #344.":                              "Merged in.",
		"Plain words with (brackets) stay":             "Plain words with (brackets) stay",
		"![logo](https://x/y.png) Shiny":               "logo Shiny",
		"Café — naïve résumé":                          "Café — naïve résumé",
		"<https://example.com> angle":                  "angle",
		"Text (see https://example.com) end":           "Text (see) end",
	} {
		if got := CleanText(in, 200); got != want {
			t.Errorf("CleanText(%q) = %q, want %q", in, got, want)
		}
	}
	long := strings.Repeat("word ", 100)
	got := CleanText(long, 50)
	if utf8.RuneCountInString(got) > 50 || !strings.HasSuffix(got, "…") || strings.HasSuffix(got, " …") {
		t.Errorf("truncation %q", got)
	}
}
