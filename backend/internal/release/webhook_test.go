package release

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

var secret = []byte(strings.Repeat("s", 40))

func sign(key, body []byte) string {
	m := hmac.New(sha256.New, key)
	m.Write(body)
	return "sha256=" + hex.EncodeToString(m.Sum(nil))
}

func TestVerifySignature(t *testing.T) {
	body := []byte(`{"action":"published"}`)
	if !VerifySignature(secret, body, sign(secret, body)) {
		t.Fatal("a correct signature was refused")
	}
	for name, h := range map[string]string{
		"empty":          "",
		"sha1":           "sha1=" + strings.TrimPrefix(sign(secret, body), "sha256="),
		"no prefix":      strings.TrimPrefix(sign(secret, body), "sha256="),
		"other key":      sign([]byte(strings.Repeat("x", 40)), body),
		"other body":     sign(secret, []byte(`{"action":"deleted"}`)),
		"not hex":        "sha256=zz",
		"truncated":      sign(secret, body)[:40],
		"upper-case hex": "sha256=" + strings.ToUpper(strings.TrimPrefix(sign(secret, body), "sha256=")) + "00",
	} {
		if VerifySignature(secret, body, h) {
			t.Errorf("%s: accepted", name)
		}
	}
	if VerifySignature([]byte("short"), body, sign([]byte("short"), body)) {
		t.Error("a short secret was accepted")
	}
}

func event(action string, mutate func(map[string]any)) []byte {
	ev := map[string]any{
		"action": action,
		"release": map[string]any{
			"id": 452767571, "tag_name": "v1.10.0", "name": "v1.10.0 - Caption Studio",
			"body": "Captions fit.\n### Highlights\n- **Captions (#327):** They fit.", "draft": false, "prerelease": false,
			"published_at": "2026-11-20T14:07:04Z",
		},
		"repository": map[string]any{"full_name": "RahulKumar1119/indifferent"},
	}
	if mutate != nil {
		mutate(ev)
	}
	b, _ := json.Marshal(ev)
	return b
}

func rel(ev map[string]any) map[string]any { return ev["release"].(map[string]any) }

func TestParseEvent_APublishedReleaseMakesADraft(t *testing.T) {
	a, err := ParseEvent(event("published", nil), "rahulkumar1119/INDIFFERENT", false)
	if err != nil {
		t.Fatal(err)
	}
	if a.ID != "452767571" || a.Version != "v1.10.0" || a.Status != StatusDraft || a.Content.Title != "Caption Studio" {
		t.Errorf("%+v", a)
	}
	if len(a.Content.Highlights) != 1 || a.Content.Highlights[0].Title != "Captions" || a.Content.Highlights[0].Text != "They fit." {
		t.Errorf("highlights %+v", a.Content.Highlights)
	}
	if a.PublishedAt.Format("2006-01-02") != "2026-11-20" {
		t.Errorf("published %v", a.PublishedAt)
	}
}

func TestParseEvent_SkipsWhatIsNotAPublishedReleaseOfOurRepository(t *testing.T) {
	cases := map[string]struct {
		body []byte
		want error
	}{
		"draft":      {event("published", func(e map[string]any) { rel(e)["draft"] = true }), ErrDraft},
		"prerelease": {event("published", func(e map[string]any) { rel(e)["prerelease"] = true }), ErrPrerelease},
		"created":    {event("created", nil), ErrNotPublished},
		"edited":     {event("edited", nil), ErrNotPublished},
		"deleted":    {event("deleted", nil), ErrNotPublished},
		"other repo": {event("published", func(e map[string]any) { e["repository"] = map[string]any{"full_name": "evil/fork"} }), ErrWrongRepository},
		"no id":      {event("published", func(e map[string]any) { rel(e)["id"] = 0 }), ErrBadRelease},
		"odd tag":    {event("published", func(e map[string]any) { rel(e)["tag_name"] = "<b>v1</b>" }), ErrBadRelease},
		"empty tag":  {event("published", func(e map[string]any) { rel(e)["tag_name"] = "" }), ErrBadRelease},
	}
	for name, tc := range cases {
		if _, err := ParseEvent(tc.body, "RahulKumar1119/indifferent", false); !errors.Is(err, tc.want) {
			t.Errorf("%s: err %v, want %v", name, err, tc.want)
		}
	}
	if _, err := ParseEvent([]byte("not json"), "RahulKumar1119/indifferent", false); err == nil {
		t.Error("garbage accepted")
	}
}

func TestParseEvent_PrereleasesOnlyWhenAllowed(t *testing.T) {
	body := event("published", func(e map[string]any) { rel(e)["prerelease"] = true })
	if _, err := ParseEvent(body, "RahulKumar1119/indifferent", true); err != nil {
		t.Errorf("allowed prerelease refused: %v", err)
	}
}

func TestParseEvent_NoTitleFallsBackToTheVersion(t *testing.T) {
	a, err := ParseEvent(event("published", func(e map[string]any) { rel(e)["name"] = "" }), "RahulKumar1119/indifferent", false)
	if err != nil || a.Content.Title != "What's new in v1.10.0" {
		t.Errorf("%q %v", a.Content.Title, err)
	}
}
