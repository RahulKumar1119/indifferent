// Package release turns GitHub releases into product announcements (#370):
// a signed webhook creates a draft, an admin edits and approves it, and the
// campaign worker emails it once to everyone who opted in.
//
// The repository is private and its release notes are written for the team:
// they link to pull requests, name issues and security tickets, and record
// deployment details. None of that may reach users. So a draft keeps only
// plain text from two places, the first paragraph and the "Highlights"
// bullets, with references and links removed, and nothing is sent before a
// person has read and approved it.
package release

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Limits on what an announcement holds. The same limits apply to an admin's
// edits.
const (
	MaxTitle      = 120
	MaxSummary    = 600
	MaxHighlights = 10
	MaxHLTitle    = 80
	MaxHLText     = 400
)

// Highlight is one item of an announcement.
type Highlight struct {
	Title string `json:"title"`
	Text  string `json:"text"`
}

// Content is the user-facing part of an announcement: plain text only.
type Content struct {
	Title      string      `json:"title"`
	Summary    string      `json:"summary"`
	Highlights []Highlight `json:"highlights"`
}

var (
	// "v1.10.0 - Caption Studio" or "v1.8.0 — Introducing ...": the version
	// prefix of a release name.
	versionPrefix = regexp.MustCompile(`^\s*v?\.?\d+(\.\d+){0,3}(-[0-9A-Za-z.]+)?\s*[-–—:]\s*`)
	heading       = regexp.MustCompile(`^\s{0,3}#{1,6}\s*(.*?)\s*#*\s*$`)
	bullet        = regexp.MustCompile(`^\s{0,3}[-*+]\s+(.*)$`)
	// [text](url) and ![alt](url).
	mdLink = regexp.MustCompile(`!?\[([^\]]*)\]\([^)]*\)`)
	// Bare and angle-bracketed URLs.
	bareURL = regexp.MustCompile(`<?https?://[^\s>)]+>?`)
	// Parenthesised references such as (#327, #353), (SEC-01, 02, 04, #340 to #345)
	// or (part of #321): anything in brackets that holds an issue or ticket number.
	refGroup = regexp.MustCompile(`\s*\((?:[^()]*?)(?:#\d+|\b[A-Z]{2,}-\d+)(?:[^()]*?)\)`)
	// Loose references left in running text.
	looseRef = regexp.MustCompile(`(?:\s|^)(?:#\d+|\b[A-Z]{2,}-\d+)\b`)
	mention  = regexp.MustCompile(`(?:^|\s)@[A-Za-z0-9-]+`)
	codeSpan = regexp.MustCompile("`+([^`]*)`+")
	emphasis = regexp.MustCompile(`(\*\*|__|\*|_)([^*_]+?)(\*\*|__|\*|_)`)
	spaces   = regexp.MustCompile(`\s+`)
	// "Title: text" inside a bullet, once the bold markers are gone.
	titled = regexp.MustCompile(`^\*\*(.+?)\*\*\s*[:.]?\s*(.*)$`)
)

// Parse makes draft content from a release's name and body.
func Parse(name, body string) Content {
	c := Content{Title: CleanText(versionPrefix.ReplaceAllString(name, ""), MaxTitle)}
	lines := strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n")

	// The summary: the first paragraph before any heading or list.
	var para []string
	for _, l := range lines {
		t := strings.TrimSpace(l)
		if t == "" {
			if len(para) > 0 {
				break
			}
			continue
		}
		if heading.MatchString(l) || bullet.MatchString(l) {
			break
		}
		para = append(para, t)
	}
	c.Summary = CleanText(strings.Join(para, " "), MaxSummary)

	// The highlights: the bullets of the first "Highlights" section. Without
	// one, there are none: the admin writes them. Guessing from another section
	// risks the internal ones ("Upgrading", "Known issue", "What's Changed").
	in := false
	for _, l := range lines {
		if m := heading.FindStringSubmatch(l); m != nil {
			if in {
				break
			}
			in = strings.EqualFold(strings.TrimSpace(m[1]), "highlights")
			continue
		}
		if !in {
			continue
		}
		m := bullet.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		if h, ok := parseHighlight(m[1]); ok {
			c.Highlights = append(c.Highlights, h)
			if len(c.Highlights) == MaxHighlights {
				break
			}
		}
	}
	return c
}

func parseHighlight(s string) (Highlight, bool) {
	s = strings.TrimSpace(s)
	var h Highlight
	if m := titled.FindStringSubmatch(s); m != nil {
		h.Title = CleanText(strings.TrimRight(m[1], ":. "), MaxHLTitle)
		h.Text = CleanText(m[2], MaxHLText)
	} else {
		h.Text = CleanText(s, MaxHLText)
	}
	if h.Title == "" && h.Text == "" {
		return Highlight{}, false
	}
	return h, true
}

// CleanText reduces markdown or typed text to plain text a user may see: no
// links, URLs, issue or ticket references, mentions, markup or control
// characters, single spaces, at most max characters (cut at a word, with an
// ellipsis).
func CleanText(s string, max int) string {
	s = mdLink.ReplaceAllString(s, "$1")
	s = bareURL.ReplaceAllString(s, "")
	s = codeSpan.ReplaceAllString(s, "$1")
	for i := 0; i < 3; i++ {
		s = emphasis.ReplaceAllString(s, "$2")
	}
	s = refGroup.ReplaceAllString(s, "")
	s = looseRef.ReplaceAllString(s, "")
	s = mention.ReplaceAllString(s, "")
	s = strings.Map(func(r rune) rune {
		switch {
		case r == '\t' || r == '\n' || r == '\r':
			return ' '
		case unicode.IsControl(r), r == '<', r == '>':
			return -1
		}
		return r
	}, s)
	s = strings.TrimSpace(spaces.ReplaceAllString(s, " "))
	// Tidy what removing a reference leaves: " ,", " .", "()".
	s = strings.NewReplacer(" ,", ",", " .", ".", " :", ":", " )", ")", "( ", "(", "()", "").Replace(s)
	s = strings.TrimSpace(strings.TrimLeft(s, ":,;- "))
	return truncate(s, max)
}

func truncate(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	r := []rune(s)[:max-1]
	cut := string(r)
	if i := strings.LastIndexByte(cut, ' '); i > max/2 {
		cut = cut[:i]
	}
	return strings.TrimRight(cut, " ,;:.") + "…"
}
