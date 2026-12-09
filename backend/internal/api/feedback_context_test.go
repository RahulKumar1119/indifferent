package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	dbtypes "github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)


// signedInFeedback sets up a signed-in sender with a profile and items, and
// counts the reads so a test can see which tables were touched.
func signedInFeedback(t *testing.T, profile map[string]dbtypes.AttributeValue, pages [][]map[string]dbtypes.AttributeValue) (*APIHandler, *recordingFeedback, *int) {
	t.Helper()
	h, rec := feedbackHandler()
	db := h.DB.(*mockDynamoDB)
	queries := 0
	db.getItemFunc = func(ctx context.Context, p *dynamodb.GetItemInput, _ ...func(*dynamodb.Options)) (*dynamodb.GetItemOutput, error) {
		if *p.TableName == "users-table" && p.Key["PK"].(*dbtypes.AttributeValueMemberS).Value == "USER#u-1" {
			return &dynamodb.GetItemOutput{Item: profile}, nil
		}
		return &dynamodb.GetItemOutput{}, nil
	}
	db.queryFunc = func(ctx context.Context, p *dynamodb.QueryInput, _ ...func(*dynamodb.Options)) (*dynamodb.QueryOutput, error) {
		if *p.TableName != "projects-table" {
			t.Fatalf("query on %s", *p.TableName)
		}
		if got := p.ExpressionAttributeValues[":pk"].(*dbtypes.AttributeValueMemberS).Value; got != "USER#u-1" {
			t.Fatalf("query for %s", got)
		}
		if *p.ProjectionExpression != "SK, #s, errorCode, createdAt, updatedAt" {
			t.Fatalf("projection %q", *p.ProjectionExpression)
		}
		i := queries
		queries++
		out := &dynamodb.QueryOutput{}
		if i < len(pages) {
			out.Items = pages[i]
		}
		if i+1 < len(pages) {
			out.LastEvaluatedKey = map[string]dbtypes.AttributeValue{"PK": s("USER#u-1"), "SK": s("next")}
		}
		return out, nil
	}
	return h, rec, &queries
}

func TestFeedbackIncludesTheSignedInAccount(t *testing.T) {
	profile := map[string]dbtypes.AttributeValue{
		"PK": s("USER#u-1"), "SK": s("PROFILE"), "email": s("asha@example.org"), "name": s("Asha"),
		"createdAt": s("2026-11-08T10:00:00Z"), "passwordHash": s("x"), "emailVerified": &dbtypes.AttributeValueMemberBOOL{Value: true},
	}
	items := []map[string]dbtypes.AttributeValue{
		{"SK": s("STORYPLAN#p1"), "status": s("ready"), "createdAt": s("2026-12-08T09:00:00Z")},
		{"SK": s("STORYVIDEO#v1"), "status": s("completed"), "updatedAt": s("2026-12-08T09:05:00Z")},
		{"SK": s("STORYVIDEO#v2"), "status": s("failed"), "errorCode": s("MEDIA_TEMPORARY"), "updatedAt": s("2026-12-09T03:10:00Z")},
		{"SK": s("NOTIFY#x"), "status": s("ignored")},
		{"SK": s("SHORTS#s1"), "status": s("uploaded"), "createdAt": s("2026-12-01T00:00:00Z")},
	}
	h, rec, _ := signedInFeedback(t, profile, [][]map[string]dbtypes.AttributeValue{items})
	req := feedbackReq(validFeedback(), "1.2.3.4")
	req.Headers = map[string]string{"Authorization": "Bearer " + generateTestToken("u-1")}
	resp, _ := h.HandleRequest(context.Background(), req)
	if resp.StatusCode != http.StatusOK || len(rec.got) != 1 {
		t.Fatalf("got %d %s", resp.StatusCode, resp.Body)
	}
	a := rec.got[0].Account
	if a == nil {
		t.Fatalf("no account: %q", rec.got[0].AccountError)
	}
	if a.Email != "asha@example.org" || a.Name != "Asha" || a.SignIn != "email and password" || a.Joined != "2026-11-08" || a.Confirmed != "yes" {
		t.Fatalf("account %+v", a)
	}
	want := []string{"Story plans: 1 (1 ready)", "Story videos: 2 (1 completed, 1 failed)", "AI Shorts: 1 (1 uploaded)"}
	if strings.Join(a.Usage, "|") != strings.Join(want, "|") {
		t.Fatalf("usage %q", a.Usage)
	}
	if len(a.Recent) != 4 || a.Recent[0] != "Story video v2, failed (MEDIA_TEMPORARY), 9 Dec 03:10 UTC" || a.Recent[3] != "Short s1, uploaded, 1 Dec 00:00 UTC" {
		t.Fatalf("recent %q", a.Recent)
	}
}

func TestFeedbackAccountGoogleAndUnconfirmed(t *testing.T) {
	cases := map[string]struct {
		profile   map[string]dbtypes.AttributeValue
		signIn    string
		confirmed string
	}{
		"google, old":             {map[string]dbtypes.AttributeValue{"email": s("g@example.org")}, "Google", "not recorded"},
		"password, not confirmed": {map[string]dbtypes.AttributeValue{"email": s("p@example.org"), "passwordHash": s("x"), "emailVerified": &dbtypes.AttributeValueMemberBOOL{Value: false}}, "email and password", "no"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			h, rec, _ := signedInFeedback(t, c.profile, nil)
			req := feedbackReq(validFeedback(), "1.2.3.4")
			req.Headers = map[string]string{"Authorization": "Bearer " + generateTestToken("u-1")}
			h.HandleRequest(context.Background(), req)
			a := rec.got[0].Account
			if a.SignIn != c.signIn || a.Confirmed != c.confirmed || len(a.Usage) != 0 || a.Joined != "" {
				t.Fatalf("%+v", a)
			}
		})
	}
}

func TestFeedbackReadsAtMostTwoPagesOfItems(t *testing.T) {
	page := func(prefix string) []map[string]dbtypes.AttributeValue {
		out := make([]map[string]dbtypes.AttributeValue, feedbackMaxItems/2)
		for i := range out {
			out[i] = map[string]dbtypes.AttributeValue{"SK": s(prefix + string(rune('a'+i%26))), "status": s("ready")}
		}
		return out
	}
	pages := [][]map[string]dbtypes.AttributeValue{page("STORYPLAN#"), page("STORYPLAN#"), page("STORYPLAN#")}
	h, rec, queries := signedInFeedback(t, map[string]dbtypes.AttributeValue{"email": s("a@example.org")}, pages)
	req := feedbackReq(validFeedback(), "1.2.3.4")
	req.Headers = map[string]string{"Authorization": "Bearer " + generateTestToken("u-1")}
	h.HandleRequest(context.Background(), req)
	a := rec.got[0].Account
	if *queries != 2 || !a.Truncated || a.Usage[0] != "Story plans: 400 (400 ready)" {
		t.Fatalf("queries %d %+v", *queries, a)
	}
}

func TestFeedbackIsSentWhenTheAccountCannotBeRead(t *testing.T) {
	h, rec := feedbackHandler()
	h.DB.(*mockDynamoDB).getItemFunc = func(ctx context.Context, p *dynamodb.GetItemInput, _ ...func(*dynamodb.Options)) (*dynamodb.GetItemOutput, error) {
		if *p.TableName == "users-table" {
			return nil, errors.New("throttled")
		}
		return &dynamodb.GetItemOutput{}, nil
	}
	req := feedbackReq(validFeedback(), "1.2.3.4")
	req.Headers = map[string]string{"Authorization": "Bearer " + generateTestToken("u-1")}
	resp, _ := h.HandleRequest(context.Background(), req)
	if resp.StatusCode != http.StatusOK || len(rec.got) != 1 || rec.got[0].Account != nil || rec.got[0].AccountError != "could not be read" {
		t.Fatalf("%d %+v", resp.StatusCode, rec.got)
	}
}

func TestFeedbackReadsNoAccountWhenSignedOut(t *testing.T) {
	h, rec := feedbackHandler()
	h.DB.(*mockDynamoDB).queryFunc = func(ctx context.Context, p *dynamodb.QueryInput, _ ...func(*dynamodb.Options)) (*dynamodb.QueryOutput, error) {
		t.Fatal("no items may be read for a signed-out sender")
		return nil, nil
	}
	h.HandleRequest(context.Background(), feedbackReq(validFeedback(), "1.2.3.4"))
	if rec.got[0].Account != nil || rec.got[0].AccountError != "" {
		t.Fatalf("%+v", rec.got[0])
	}
}

func TestFeedbackClientDetails(t *testing.T) {
	h, rec := feedbackHandler()
	body := map[string]any{"type": "bug", "message": "It froze.", "page": "/story/",
		"client": map[string]string{"screen": "390x844", "viewport": "390x700", "language": "en-IN", "timeZone": "Asia/Kolkata", "theme": "dark"}}
	req := feedbackReq(body, "1.2.3.4")
	req.Headers = map[string]string{
		"user-agent":                "Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Mobile Safari/537.36",
		"CloudFront-Viewer-Country": "IN",
	}
	req.RequestContext.RequestID = "req-123"
	resp, _ := h.HandleRequest(context.Background(), req)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("%d %s", resp.StatusCode, resp.Body)
	}
	c := rec.got[0].Client
	if c.Browser != "Chrome 131 on Android 14" || c.Screen != "390x844" || c.Viewport != "390x700" || c.Language != "en-IN" ||
		c.TimeZone != "Asia/Kolkata" || c.Theme != "dark" || c.Country != "IN" || !strings.HasPrefix(c.UserAgent, "Mozilla/5.0") {
		t.Fatalf("%+v", c)
	}
	if rec.got[0].RequestID != "req-123" {
		t.Fatalf("request id %q", rec.got[0].RequestID)
	}
}

func TestFeedbackDropsClientValuesThePageDidNotWrite(t *testing.T) {
	h, rec := feedbackHandler()
	body := map[string]any{"type": "bug", "message": "x", "client": map[string]string{
		"screen": "<b>big</b>", "viewport": "1x1\nBcc: a@b.c", "language": "english please", "timeZone": "../../etc", "theme": "neon"}}
	req := feedbackReq(body, "1.2.3.4")
	req.Headers = map[string]string{"CloudFront-Viewer-Country": "India"}
	h.HandleRequest(context.Background(), req)
	c := rec.got[0].Client
	if c.Screen != "" || c.Viewport != "" || c.Language != "" || c.TimeZone != "" || c.Theme != "" || c.Country != "" {
		t.Fatalf("%+v", c)
	}
}

func TestFeedbackWithAMisshapenClientIsStillSent(t *testing.T) {
	for _, raw := range []string{
		`{"type":"bug","message":"x","client":"chrome"}`,
		`{"type":"bug","message":"x","client":{"screen":5}}`,
		`{"type":"bug","message":"x","client":null}`,
	} {
		h, rec := feedbackHandler()
		resp, _ := h.HandleRequest(context.Background(), feedbackReq(raw, "1.2.3.4"))
		if resp.StatusCode != http.StatusOK || len(rec.got) != 1 {
			t.Fatalf("%s: %d %s", raw, resp.StatusCode, resp.Body)
		}
	}
}

func TestBrowserName(t *testing.T) {
	cases := map[string]string{
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36":                                "Chrome 131 on Windows",
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36 Edg/131.0.2903.86":              "Edge 131 on Windows",
		"Mozilla/5.0 (iPhone; CPU iPhone OS 17_6 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.6 Mobile/15E148 Safari/604.1":        "Safari 17 on iOS 17",
		"Mozilla/5.0 (iPhone; CPU iPhone OS 17_6 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) CriOS/131.0.6778.73 Mobile/15E148 Safari/604.1": "Chrome 131 on iOS 17",
		"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.1 Safari/605.1.15":                          "Safari 18 on macOS",
		"Mozilla/5.0 (X11; Linux x86_64; rv:133.0) Gecko/20100101 Firefox/133.0":                                                                         "Firefox 133 on Linux",
		"Mozilla/5.0 (Linux; Android 13; SM-A515F) AppleWebKit/537.36 (KHTML, like Gecko) SamsungBrowser/26.0 Chrome/122.0.0.0 Mobile Safari/537.36":     "Samsung Internet 26 on Android 13",
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36 OPR/115.0.0.0":                  "Opera 115 on Windows",
		"curl/8.5.0": "",
		"":           "",
	}
	for ua, want := range cases {
		if got := browserName(ua); got != want {
			t.Errorf("%q: got %q, want %q", ua, got, want)
		}
	}
}
