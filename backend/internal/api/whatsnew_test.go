package api

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-lambda-go/events"

	"github.com/rahul/indifferent/backend/internal/release"
)

func whatsNewReq() events.APIGatewayProxyRequest {
	return events.APIGatewayProxyRequest{HTTPMethod: "GET", Path: "/whats-new"}
}

func TestWhatsNew_EmptyUntilConfigured(t *testing.T) {
	h := newTestHandler()
	h.DB = noDB(t)
	resp := callAPI(t, h, whatsNewReq())
	if resp.StatusCode != 200 || resp.Body != `{"announcements":[]}` {
		t.Errorf("%d %s", resp.StatusCode, resp.Body)
	}
}

func TestIntegration_WhatsNewShowsOnlyApprovedNotesToEveryone(t *testing.T) {
	ctx := context.Background()
	w := adminWorld(t)
	st := w.h.Releases
	mk := func(id, version string, published time.Time) {
		t.Helper()
		a := release.Announcement{ID: id, Version: version, PublishedAt: published, Status: release.StatusDraft,
			Content: release.Content{Title: "Title " + version, Summary: "Summary " + version,
				Highlights: []release.Highlight{{Title: "H", Text: "Text " + version}}}}
		if _, err := st.Create(ctx, a, published); err != nil {
			t.Fatal(err)
		}
	}
	base := time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC)
	mk("1", "v1.0.0", base)                   // stays a draft
	mk("2", "v1.1.0", base.Add(24*time.Hour)) // approved
	mk("3", "v1.2.0", base.Add(48*time.Hour)) // sent
	mk("4", "v1.3.0", base.Add(72*time.Hour)) // skipped
	mk("5", "v1.4.0", base.Add(96*time.Hour)) // approved, then edited: a draft again
	for _, id := range []string{"2", "3", "5"} {
		if err := st.Approve(ctx, id, 1, "admin-1", base); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.RequestSend(ctx, "3", 1, "admin-1", base); err != nil {
		t.Fatal(err)
	}
	if err := st.Progress(ctx, "3", "", 0, base); err != nil {
		t.Fatal(err)
	}
	if err := st.Skip(ctx, "4", "admin-1", base); err != nil {
		t.Fatal(err)
	}
	if err := st.Edit(ctx, "5", release.Content{Title: "Unreviewed words"}, 1, "admin-1", base); err != nil {
		t.Fatal(err)
	}

	// No sign-in.
	resp := callAPI(t, w.h, whatsNewReq())
	if resp.StatusCode != 200 || resp.Headers["Cache-Control"] != "public, max-age=60" {
		t.Fatalf("%d %v %s", resp.StatusCode, resp.Headers, resp.Body)
	}
	var out struct{ Announcements []map[string]any }
	if err := json.Unmarshal([]byte(resp.Body), &out); err != nil {
		t.Fatal(err)
	}
	var versions []string
	for _, a := range out.Announcements {
		versions = append(versions, a["version"].(string))
		for k := range a {
			switch k {
			case "version", "title", "summary", "publishedAt", "highlights":
			default:
				t.Errorf("field %q is public", k)
			}
		}
	}
	if strings.Join(versions, ",") != "v1.2.0,v1.1.0" {
		t.Errorf("versions %v, want the sent and the approved one, newest first", versions)
	}
	for _, hidden := range []string{"Unreviewed words", "v1.0.0", "v1.3.0", "admin-1", `"id"`, "452767571"} {
		if strings.Contains(resp.Body, hidden) {
			t.Errorf("%q is visible", hidden)
		}
	}

	// Within the minute the answer comes from memory, even if the table changes.
	if err := st.Approve(ctx, "1", 1, "admin-1", base); err != nil {
		t.Fatal(err)
	}
	if again := callAPI(t, w.h, whatsNewReq()); again.Body != resp.Body {
		t.Error("the cached answer was not used")
	}
	w.h.whatsNew.at = time.Now().Add(-2 * time.Minute)
	if fresh := callAPI(t, w.h, whatsNewReq()); !strings.Contains(fresh.Body, "v1.0.0") {
		t.Error("the list was not read again after the minute")
	}
}
