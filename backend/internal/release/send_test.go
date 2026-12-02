package release

import (
	"strings"
	"testing"
	"time"

	"github.com/rahul/indifferent/backend/internal/campaign"
)

func TestRender_TheAnnouncementEmail(t *testing.T) {
	a := Announcement{
		ID: "1", Version: "v1.11.0", PublishedAt: time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC),
		Content: Content{
			Title:   "Caption <Studio>",
			Summary: "Captions fit now & look good.",
			Highlights: []Highlight{
				{Title: "Captions that fit", Text: "Every line is measured."},
				{Text: "A highlight without a title."},
			},
		},
	}
	unsub := "https://indifferent.fun/unsubscribe?t=u1.abc.def"
	c, err := Render(a, campaign.Recipient{UserID: "u1", Name: "Asha", UnsubscribeURL: unsub}, "https://indifferent.fun")
	if err != nil {
		t.Fatal(err)
	}
	if c.Subject != "New at Indifferent: Caption <Studio>" {
		t.Errorf("subject %q", c.Subject)
	}
	for _, want := range []string{"Caption &lt;Studio&gt;", "Captions fit now &amp; look good.", "Every line is measured.",
		"A highlight without a title.", `href="` + unsub + `"`, "Version 1.11.0, released 3 December 2026.",
		`href="https://indifferent.fun/whats-new/v1.11.0"`} {
		if !strings.Contains(c.HTML, want) {
			t.Errorf("HTML lacks %q", want)
		}
	}
	if strings.Contains(c.HTML, "<Studio>") || strings.Contains(strings.ToLower(c.HTML), "github") {
		t.Error("unescaped text or a GitHub link in the HTML")
	}
	for _, want := range []string{"Caption <Studio>", "Captions that fit\nEvery line is measured.", "Unsubscribe: " + unsub, "Hi Asha,"} {
		if !strings.Contains(c.Text, want) {
			t.Errorf("text lacks %q:\n%s", want, c.Text)
		}
	}
	if strings.Contains(c.Text, ": \n") || strings.Contains(c.Text, "\n: ") {
		t.Errorf("an empty link line in the text:\n%s", c.Text)
	}
}

func TestStep(t *testing.T) {
	if Step("452767571") != "r452767571" {
		t.Fatal(Step("452767571"))
	}
	for in, ok := range map[string]bool{"r452767571": true, "r": false, "x1": false, "rabc": false, "": false} {
		if _, got := ReleaseIDFromStep(in); got != ok {
			t.Errorf("%q: %v", in, got)
		}
	}
}
