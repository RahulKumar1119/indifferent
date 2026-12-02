package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"

	"github.com/aws/aws-lambda-go/events"
	dbtypes "github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"github.com/rahul/indifferent/backend/internal/release"
)

var webhookSecret = []byte(strings.Repeat("w", 40))

func ghSign(body string) string {
	m := hmac.New(sha256.New, webhookSecret)
	m.Write([]byte(body))
	return "sha256=" + hex.EncodeToString(m.Sum(nil))
}

func releaseEvent(action string, id int, draft, prerelease bool) string {
	b, _ := json.Marshal(map[string]any{
		"action": action,
		"release": map[string]any{
			"id": id, "tag_name": "v1.11.0", "name": "v1.11.0 - What's New Page",
			"body":  "A page of what changed.\n### Highlights\n- **What's New (#370):** See it at https://github.com/RahulKumar1119/indifferent/pull/999.",
			"draft": draft, "prerelease": prerelease, "published_at": "2026-12-01T09:00:00Z",
		},
		"repository": map[string]any{"full_name": "RahulKumar1119/indifferent"},
	})
	return string(b)
}

func hook(event, body, signature string) events.APIGatewayProxyRequest {
	return events.APIGatewayProxyRequest{
		HTTPMethod: "POST", Path: "/webhooks/github", Body: body,
		Headers: map[string]string{"X-GitHub-Event": event, "X-Hub-Signature-256": signature, "X-GitHub-Delivery": "d-1"},
	}
}

func webhookHandler(t *testing.T) *APIHandler {
	h := newTestHandler()
	h.DB = noDB(t)
	h.Releases = &release.Store{DB: h.DB, Table: "marketing"}
	h.GitHubWebhookSecret = webhookSecret
	h.GitHubRepository = "RahulKumar1119/indifferent"
	return h
}

func TestWebhook_OffUntilConfigured(t *testing.T) {
	for name, change := range map[string]func(*APIHandler){
		"no store":      func(h *APIHandler) { h.Releases = nil },
		"no secret":     func(h *APIHandler) { h.GitHubWebhookSecret = nil },
		"short secret":  func(h *APIHandler) { h.GitHubWebhookSecret = []byte("short") },
		"no repository": func(h *APIHandler) { h.GitHubRepository = "" },
	} {
		h := webhookHandler(t)
		change(h)
		body := releaseEvent("published", 1, false, false)
		if resp := callAPI(t, h, hook("release", body, ghSign(body))); resp.StatusCode != 503 {
			t.Errorf("%s: %d", name, resp.StatusCode)
		}
	}
}

func TestWebhook_RefusesUnsignedAndForgedDeliveriesWithoutReadingThem(t *testing.T) {
	h := webhookHandler(t)
	body := releaseEvent("published", 1, false, false)
	other := hmac.New(sha256.New, []byte(strings.Repeat("x", 40)))
	other.Write([]byte(body))
	for name, sig := range map[string]string{
		"none":            "",
		"other secret":    "sha256=" + hex.EncodeToString(other.Sum(nil)),
		"other body":      ghSign(body + " "),
		"sha1 header":     "sha1=" + strings.TrimPrefix(ghSign(body), "sha256="),
		"garbage":         "sha256=nothex",
		"right but short": ghSign(body)[:30],
	} {
		if resp := callAPI(t, h, hook("release", body, sig)); resp.StatusCode != 401 {
			t.Errorf("%s: %d, want 401", name, resp.StatusCode)
		}
	}
}

func TestWebhook_PingAndOtherEventsAreAcknowledged(t *testing.T) {
	h := webhookHandler(t)
	ping := `{"zen":"Keep it logically awesome."}`
	if resp := callAPI(t, h, hook("ping", ping, ghSign(ping))); resp.StatusCode != 200 {
		t.Errorf("ping: %d", resp.StatusCode)
	}
	push := `{"ref":"refs/heads/main"}`
	if resp := callAPI(t, h, hook("push", push, ghSign(push))); resp.StatusCode != 202 {
		t.Errorf("push: %d", resp.StatusCode)
	}
	for name, body := range map[string]string{
		"draft":      releaseEvent("published", 1, true, false),
		"prerelease": releaseEvent("published", 1, false, true),
		"edited":     releaseEvent("edited", 1, false, false),
		"deleted":    releaseEvent("deleted", 1, false, false),
		"other repo": strings.Replace(releaseEvent("published", 1, false, false), `"full_name":"RahulKumar1119/indifferent"`, `"full_name":"someone/else"`, 1),
	} {
		resp := callAPI(t, h, hook("release", body, ghSign(body)))
		if resp.StatusCode != 202 || !strings.Contains(resp.Body, `"skipped"`) {
			t.Errorf("%s: %d %s", name, resp.StatusCode, resp.Body)
		}
	}
	bad := `{"action":"published","release":{"id":0},"repository":{"full_name":"RahulKumar1119/indifferent"}}`
	if resp := callAPI(t, h, hook("release", bad, ghSign(bad))); resp.StatusCode != 400 {
		t.Errorf("bad release: %d", resp.StatusCode)
	}
}

func TestAdmin_RequiresSignInAndTheAdminList(t *testing.T) {
	h := newTestHandler()
	h.DB = noDB(t)
	h.Releases = &release.Store{DB: h.DB, Table: "marketing"}
	h.Admins = map[string]bool{"admin-1": true}
	paths := []struct{ method, path string }{
		{"GET", "/admin/announcements"}, {"GET", "/admin/announcements/1"}, {"PUT", "/admin/announcements/1"},
		{"POST", "/admin/announcements/1/approve"}, {"POST", "/admin/announcements/1/send"},
		{"POST", "/admin/announcements/1/skip"}, {"GET", "/admin/announcements/1/preview"},
	}
	for _, p := range paths {
		anon := events.APIGatewayProxyRequest{HTTPMethod: p.method, Path: p.path, Body: `{"revision":1}`}
		if resp := callAPI(t, h, anon); resp.StatusCode != 401 {
			t.Errorf("%s %s without sign-in: %d", p.method, p.path, resp.StatusCode)
		}
		user := anon
		user.Headers = map[string]string{"Authorization": "Bearer " + generateTestToken("someone-else")}
		if resp := callAPI(t, h, user); resp.StatusCode != 403 {
			t.Errorf("%s %s as a non-admin: %d", p.method, p.path, resp.StatusCode)
		}
	}
	// No admins configured: nobody gets in.
	h.Admins = nil
	req := events.APIGatewayProxyRequest{HTTPMethod: "GET", Path: "/admin/announcements",
		Headers: map[string]string{"Authorization": "Bearer " + generateTestToken("admin-1")}}
	if resp := callAPI(t, h, req); resp.StatusCode != 403 {
		t.Errorf("with no admin list: %d", resp.StatusCode)
	}
}

// ---------------------------------------------------------------------------
// Against DynamoDB Local.

func adminWorld(t *testing.T) *marketingWorld {
	w := newMarketingWorld(t)
	w.h.Releases = &release.Store{DB: w.db, Table: w.store.Table}
	w.h.GitHubWebhookSecret = webhookSecret
	w.h.GitHubRepository = "RahulKumar1119/indifferent"
	w.h.Admins = map[string]bool{"admin-1": true}
	w.putProfile(t, "admin-1", map[string]dbtypes.AttributeValue{"name": s("Rahul Kumar")})
	return w
}

func adminReq(method, path, body string) events.APIGatewayProxyRequest {
	return events.APIGatewayProxyRequest{HTTPMethod: method, Path: path, Body: body,
		Headers: map[string]string{"Authorization": "Bearer " + generateTestToken("admin-1")}}
}

func announcementOf(t *testing.T, resp events.APIGatewayProxyResponse) release.Announcement {
	t.Helper()
	var a release.Announcement
	if err := json.Unmarshal([]byte(resp.Body), &a); err != nil {
		t.Fatalf("%d %s", resp.StatusCode, resp.Body)
	}
	return a
}

func TestIntegration_WebhookMakesOneDraftPerRelease(t *testing.T) {
	w := adminWorld(t)
	body := releaseEvent("published", 4242, false, false)
	resp := callAPI(t, w.h, hook("release", body, ghSign(body)))
	if resp.StatusCode != 201 {
		t.Fatalf("%d %s", resp.StatusCode, resp.Body)
	}
	// GitHub redelivers: nothing changes.
	req := hook("release", body, ghSign(body))
	req.Headers = map[string]string{"x-github-event": "release", "x-hub-signature-256": ghSign(body)} // header case varies
	req.Body, req.IsBase64Encoded = base64.StdEncoding.EncodeToString([]byte(body)), true
	if resp := callAPI(t, w.h, req); resp.StatusCode != 200 || !strings.Contains(resp.Body, "exists") {
		t.Fatalf("redelivery: %d %s", resp.StatusCode, resp.Body)
	}
	a := announcementOf(t, callAPI(t, w.h, adminReq("GET", "/admin/announcements/4242", "")))
	if a.Status != release.StatusDraft || a.Version != "v1.11.0" || a.Content.Title != "What's New Page" {
		t.Errorf("%+v", a)
	}
	if len(a.Content.Highlights) != 1 || strings.Contains(a.Content.Highlights[0].Text, "github") || strings.Contains(a.Content.Highlights[0].Text, "#") {
		t.Errorf("highlights %+v", a.Content.Highlights)
	}
	var list struct{ Announcements []release.Announcement }
	_ = json.Unmarshal([]byte(callAPI(t, w.h, adminReq("GET", "/admin/announcements", "")).Body), &list)
	if len(list.Announcements) != 1 {
		t.Errorf("list %+v", list)
	}
}

func TestIntegration_AdminReviewsApprovesAndSends(t *testing.T) {
	w := adminWorld(t)
	body := releaseEvent("published", 77, false, false)
	callAPI(t, w.h, hook("release", body, ghSign(body)))

	edit := `{"revision":1,"title":"A page of what is new [docs](https://x.example)","summary":"See (#370) what changed.","highlights":[{"title":"What's New","text":"Every release, in the app."}]}`
	a := announcementOf(t, callAPI(t, w.h, adminReq("PUT", "/admin/announcements/77", edit)))
	if a.Revision != 2 || a.Content.Title != "A page of what is new docs" || a.Content.Summary != "See what changed." || a.EditedBy != "admin-1" {
		t.Errorf("after edit %+v", a)
	}
	if resp := callAPI(t, w.h, adminReq("PUT", "/admin/announcements/77", edit)); resp.StatusCode != 409 {
		t.Errorf("stale edit: %d", resp.StatusCode)
	}
	if resp := callAPI(t, w.h, adminReq("POST", "/admin/announcements/77/send", `{"revision":2}`)); resp.StatusCode != 409 {
		t.Errorf("send before approval: %d", resp.StatusCode)
	}
	if resp := callAPI(t, w.h, adminReq("POST", "/admin/announcements/77/approve", `{"revision":1}`)); resp.StatusCode != 409 {
		t.Errorf("approve an old revision: %d", resp.StatusCode)
	}

	p := callAPI(t, w.h, adminReq("GET", "/admin/announcements/77/preview", ""))
	var preview struct{ Subject, HTML, Text string }
	_ = json.Unmarshal([]byte(p.Body), &preview)
	if p.StatusCode != 200 || preview.Subject != "New at Indifferent: A page of what is new docs" || !strings.Contains(preview.Text, "Hi Rahul,") ||
		!strings.Contains(preview.HTML, "Every release, in the app.") {
		t.Errorf("preview %d %+v", p.StatusCode, preview)
	}

	a = announcementOf(t, callAPI(t, w.h, adminReq("POST", "/admin/announcements/77/approve", `{"revision":2}`)))
	if a.Status != release.StatusApproved || a.ApprovedBy != "admin-1" {
		t.Errorf("after approve %+v", a)
	}
	a = announcementOf(t, callAPI(t, w.h, adminReq("POST", "/admin/announcements/77/send", `{"revision":2}`)))
	if a.Status != release.StatusSending || a.SendBy != "admin-1" {
		t.Errorf("after send %+v", a)
	}
	if resp := callAPI(t, w.h, adminReq("POST", "/admin/announcements/77/send", `{"revision":2}`)); resp.StatusCode != 409 {
		t.Errorf("send twice: %d", resp.StatusCode)
	}
	if resp := callAPI(t, w.h, adminReq("POST", "/admin/announcements/77/skip", "")); resp.StatusCode != 409 {
		t.Errorf("skip while sending: %d", resp.StatusCode)
	}
}

func TestIntegration_AdminInputIsChecked(t *testing.T) {
	w := adminWorld(t)
	body := releaseEvent("published", 88, false, false)
	callAPI(t, w.h, hook("release", body, ghSign(body)))
	many := make([]string, 11)
	for i := range many {
		many[i] = `{"title":"t","text":"x"}`
	}
	for name, b := range map[string]string{
		"no title":        `{"revision":1,"title":"  ","summary":"","highlights":[]}`,
		"title only link": `{"revision":1,"title":"https://evil.example","summary":"","highlights":[]}`,
		"empty highlight": `{"revision":1,"title":"T","summary":"","highlights":[{"title":"x","text":""}]}`,
		"11 highlights":   `{"revision":1,"title":"T","summary":"","highlights":[` + strings.Join(many, ",") + `]}`,
		"unknown field":   `{"revision":1,"title":"T","html":"<b>x</b>"}`,
		"no revision":     `{"title":"T"}`,
		"not JSON":        `title=T`,
	} {
		resp := callAPI(t, w.h, adminReq("PUT", "/admin/announcements/88", b))
		if resp.StatusCode != 400 {
			t.Errorf("%s: %d %s", name, resp.StatusCode, resp.Body)
		}
	}
	for _, path := range []string{"/admin/announcements/abc", "/admin/announcements/88/delete", "/admin/announcements/88/approve/x", "/admin/announcements/1234567890123456789012"} {
		if resp := callAPI(t, w.h, adminReq("POST", path, `{"revision":1}`)); resp.StatusCode != 404 {
			t.Errorf("%s: %d", path, resp.StatusCode)
		}
	}
	if resp := callAPI(t, w.h, adminReq("GET", "/admin/announcements/99999", "")); resp.StatusCode != 404 {
		t.Errorf("missing: %d", resp.StatusCode)
	}
	a := announcementOf(t, callAPI(t, w.h, adminReq("POST", "/admin/announcements/88/skip", "")))
	if a.Status != release.StatusSkipped {
		t.Errorf("skip %+v", a)
	}
}
