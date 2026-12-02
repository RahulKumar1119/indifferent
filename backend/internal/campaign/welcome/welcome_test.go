package welcome

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/rahul/indifferent/backend/internal/campaign"
)

const base = "https://indifferent.fun"

var unsub = base + "/unsubscribe?t=u1.dXNlci0x.c2lnbmF0dXJl"

func renderAll(t *testing.T, name string) map[string]campaign.Content {
	t.Helper()
	out := map[string]campaign.Content{}
	for key, tmpl := range Templates(base) {
		c, err := tmpl(campaign.Recipient{UserID: "user-1", Name: name, UnsubscribeURL: unsub})
		if err != nil {
			t.Fatalf("%s: %v", key, err)
		}
		out[key] = c
	}
	return out
}

func TestSteps_FiveEmailsAtTheScheduleTheIssueAsksFor(t *testing.T) {
	want := map[string]time.Duration{"day-0": 0, "day-1": 24 * time.Hour, "day-3": 72 * time.Hour, "day-7": 168 * time.Hour, "day-14": 336 * time.Hour}
	if len(Steps) != len(want) {
		t.Fatalf("%d steps", len(Steps))
	}
	for _, s := range Steps {
		if d, ok := want[s.Name]; !ok || d != s.Delay {
			t.Errorf("step %s at %v", s.Name, s.Delay)
		}
	}
	tmpls := Templates(base)
	for _, s := range Steps {
		if tmpls[campaign.TemplateKey(Campaign, s.Name)] == nil {
			t.Errorf("no template for %s", s.Name)
		}
	}
	if len(tmpls) != len(Steps) {
		t.Errorf("%d templates for %d steps", len(tmpls), len(Steps))
	}
}

func TestTemplates_SubjectsAndTheIssuesTopics(t *testing.T) {
	got := renderAll(t, "Asha")
	for key, want := range map[string][]string{
		"welcome/day-0":  {"Welcome to Indifferent"},
		"welcome/day-1":  {"Short", "story"},
		"welcome/day-3":  {"tools"},
		"welcome/day-7":  {"Short"},
		"welcome/day-14": {"What's new"},
	} {
		for _, w := range want {
			if !strings.Contains(got[key].Subject, w) {
				t.Errorf("%s subject %q lacks %q", key, got[key].Subject, w)
			}
		}
	}
	tips := strings.ToLower(got["welcome/day-7"].Text)
	for _, topic := range []string{"hook", "caption", "thumbnail", "reply"} {
		if !strings.Contains(tips, topic) {
			t.Errorf("the creator tips do not cover %s", topic)
		}
	}
	if !strings.Contains(got["welcome/day-14"].Text, "Reply to this email") {
		t.Error("day-14 does not ask for feedback")
	}
}

func TestTemplates_EveryEmailCarriesTheUnsubscribeLinkInBothParts(t *testing.T) {
	for key, c := range renderAll(t, "Asha") {
		if !strings.Contains(c.Text, unsub) || !strings.Contains(c.HTML, `href="`+unsub+`"`) {
			t.Errorf("%s: the unsubscribe link is missing from a part", key)
		}
		if !strings.Contains(c.Text, base+"/profile/settings") {
			t.Errorf("%s: no settings link", key)
		}
	}
}

func TestTemplates_HTMLIsAMobileFriendlyEmailWithNothingThatTracks(t *testing.T) {
	for key, c := range renderAll(t, "Asha") {
		h := c.HTML
		for _, want := range []string{
			`<meta name="viewport" content="width=device-width, initial-scale=1">`,
			`max-width:600px`,
			`role="presentation"`,
			`@media (max-width: 620px)`,
			`lang="en"`,
		} {
			if !strings.Contains(h, want) {
				t.Errorf("%s: HTML lacks %s", key, want)
			}
		}
		for _, banned := range []string{"<img", "<script", "<link", "<form", "@import", "url(", "utm_"} {
			if strings.Contains(strings.ToLower(h), banned) {
				t.Errorf("%s: HTML contains %s", key, banned)
			}
		}
		if strings.Count(h, "<table") != strings.Count(h, "</table>") || strings.Count(h, "<td") != strings.Count(h, "</td>") {
			t.Errorf("%s: unbalanced tables", key)
		}
		for _, line := range strings.Split(c.Text, "\n") {
			if strings.Contains(line, "<") || strings.Contains(line, "&amp;") {
				t.Errorf("%s: markup in the text part: %q", key, line)
			}
		}
	}
}

func TestTemplates_TheNameIsSafeInBothParts(t *testing.T) {
	evil := "<script>alert(1)</script>\r\nBcc: x@example.com https://evil.example/"
	for key, c := range renderAll(t, evil) {
		if strings.Contains(c.HTML, "<script") || strings.Contains(c.HTML, "evil.example") {
			t.Errorf("%s: the name reached the HTML unsafely", key)
		}
		if strings.Contains(c.Text, "Bcc:") || strings.Contains(c.Text, "evil.example") || strings.Contains(c.Text, "<script") {
			t.Errorf("%s: the name reached the text unsafely", key)
		}
	}
	for in, want := range map[string]string{
		"Asha Rao":                 "Hi Asha,",
		"":                         "Hi there,",
		"   ":                      "Hi there,",
		"<>":                       "Hi there,",
		strings.Repeat("a", 80):    "Hi " + strings.Repeat("a", 40) + ",",
		"José":                     "Hi José,",
		"राहुल":                    "Hi राहुल,",
		"name\u0000with\u0007ctrl": "Hi namewithctrl,",
	} {
		c, _ := Templates(base)["welcome/day-0"](campaign.Recipient{Name: in, UnsubscribeURL: unsub})
		if !strings.Contains(c.Text, "\n"+want+"\n") {
			t.Errorf("name %q: greeting not %q in %q", in, want, firstLines(c.Text))
		}
	}
}

func firstLines(s string) string {
	lines := strings.SplitN(s, "\n", 4)
	return strings.Join(lines[:min(3, len(lines))], " | ")
}

// Every link must go to a page the frontend has: a route, a feature page or a
// blog article. A link that 404s in a welcome email is a bad first impression.
func TestTemplates_EveryLinkGoesToAPageThatExists(t *testing.T) {
	front := filepath.Join("..", "..", "..", "..", "frontend")
	routesSrc, err := os.ReadFile(filepath.Join(front, "src", "app", "app.routes.ts"))
	if err != nil {
		t.Skipf("frontend not found: %v", err)
	}
	routes := map[string]bool{}
	for _, m := range regexp.MustCompile(`path: '([^']*)'`).FindAllStringSubmatch(string(routesSrc), -1) {
		routes["/"+m[1]] = true
	}
	profileSrc, _ := os.ReadFile(filepath.Join(front, "src", "app", "pages", "profile", "profile.routes.ts"))
	for _, m := range regexp.MustCompile(`path: '([^']+)'`).FindAllStringSubmatch(string(profileSrc), -1) {
		routes["/profile/"+m[1]] = true
	}
	var articles []struct{ Slug string }
	raw, _ := os.ReadFile(filepath.Join(front, "src", "app", "pages", "blog", "articles", "articles.json"))
	if err := json.Unmarshal(raw, &articles); err != nil {
		t.Fatalf("articles.json: %v", err)
	}
	slugs := map[string]bool{}
	for _, a := range articles {
		slugs["/blog/"+a.Slug] = true
	}
	featureSrc, _ := os.ReadFile(filepath.Join(front, "src", "app", "pages", "features", "feature-page.component.ts"))
	for _, m := range regexp.MustCompile(`slug: '([a-z0-9-]+)'`).FindAllStringSubmatch(string(featureSrc), -1) {
		slugs["/features/"+m[1]] = true
	}

	exists := func(path string) bool {
		p := strings.TrimSuffix(path, "/")
		if p == "" {
			return routes["/"]
		}
		return routes[p] || slugs[p]
	}
	href := regexp.MustCompile(`href="([^"]+)"`)
	checked := 0
	for key, c := range renderAll(t, "Asha") {
		for _, m := range href.FindAllStringSubmatch(c.HTML, -1) {
			u, err := url.Parse(m[1])
			if err != nil || u.Scheme != "https" || u.Host != "indifferent.fun" {
				t.Errorf("%s: link %q is not on https://indifferent.fun", key, m[1])
				continue
			}
			if !exists(u.Path) {
				t.Errorf("%s: link %q goes to a page the frontend does not have", key, m[1])
			}
			checked++
		}
	}
	if checked < 20 {
		t.Errorf("only %d links checked", checked)
	}
}

// Writes each email to $WELCOME_PREVIEW_DIR for a look in a browser.
func TestWritePreviews(t *testing.T) {
	dir := os.Getenv("WELCOME_PREVIEW_DIR")
	if dir == "" {
		t.Skip("WELCOME_PREVIEW_DIR not set")
	}
	for key, c := range renderAll(t, "Asha") {
		name := strings.ReplaceAll(key, "/", "-")
		if err := os.WriteFile(filepath.Join(dir, name+".html"), []byte(c.HTML), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name+".txt"), []byte(fmt.Sprintf("Subject: %s\n\n%s", c.Subject, c.Text)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
