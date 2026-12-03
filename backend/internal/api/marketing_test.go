package api

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	dbtypes "github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"github.com/rahul/indifferent/backend/internal/campaign"
	"github.com/rahul/indifferent/backend/internal/marketingprefs"
)

const unsubKey = "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"

func unsubSigner(t *testing.T) *marketingprefs.Signer {
	t.Helper()
	s, err := marketingprefs.NewSigner(unsubKey)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func callAPI(t *testing.T, h *APIHandler, req events.APIGatewayProxyRequest) events.APIGatewayProxyResponse {
	t.Helper()
	resp, err := h.HandleRequest(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func oneClick(token string) events.APIGatewayProxyRequest {
	return events.APIGatewayProxyRequest{
		HTTPMethod:            "POST",
		Path:                  "/unsubscribe",
		QueryStringParameters: map[string]string{"t": token},
		Headers:               map[string]string{"Content-Type": "application/x-www-form-urlencoded"},
		Body:                  "List-Unsubscribe=One-Click",
	}
}

func fromPage(token string) events.APIGatewayProxyRequest {
	body, _ := json.Marshal(map[string]string{"token": token})
	return events.APIGatewayProxyRequest{HTTPMethod: "POST", Path: "/unsubscribe", Body: string(body)}
}

func marketingReq(method, body, userID string) events.APIGatewayProxyRequest {
	return events.APIGatewayProxyRequest{
		HTTPMethod: method,
		Path:       "/settings/marketing",
		Headers:    map[string]string{"Authorization": "Bearer " + generateTestToken(userID)},
		Body:       body,
	}
}

// noDB fails the test on any DynamoDB call.
func noDB(t *testing.T) *mockDynamoDB {
	fail := func() { t.Helper(); t.Error("unexpected DynamoDB call") }
	return &mockDynamoDB{
		getItemFunc: func(context.Context, *dynamodb.GetItemInput, ...func(*dynamodb.Options)) (*dynamodb.GetItemOutput, error) {
			fail()
			return &dynamodb.GetItemOutput{}, nil
		},
		putItemFunc: func(context.Context, *dynamodb.PutItemInput, ...func(*dynamodb.Options)) (*dynamodb.PutItemOutput, error) {
			fail()
			return &dynamodb.PutItemOutput{}, nil
		},
		updateItemFunc: func(context.Context, *dynamodb.UpdateItemInput, ...func(*dynamodb.Options)) (*dynamodb.UpdateItemOutput, error) {
			fail()
			return &dynamodb.UpdateItemOutput{}, nil
		},
		queryFunc: func(context.Context, *dynamodb.QueryInput, ...func(*dynamodb.Options)) (*dynamodb.QueryOutput, error) {
			fail()
			return &dynamodb.QueryOutput{}, nil
		},
	}
}

func TestUnsubscribe_OffWithoutASigningKey(t *testing.T) {
	h := newTestHandler()
	h.DB = noDB(t)
	if resp := callAPI(t, h, oneClick("u1.x.y")); resp.StatusCode != 503 {
		t.Errorf("status %d, want 503", resp.StatusCode)
	}
}

func TestUnsubscribe_RefusesBadTokensAndBodiesWithoutTouchingTheDatabase(t *testing.T) {
	h := newTestHandler()
	h.DB = noDB(t)
	h.Unsubscribe = unsubSigner(t)
	other, _ := marketingprefs.NewSigner(strings.Repeat("ab", 32))
	for name, req := range map[string]events.APIGatewayProxyRequest{
		"forged one-click":   oneClick(other.Token("victim")),
		"forged page":        fromPage(other.Token("victim")),
		"garbage token":      oneClick("not-a-token"),
		"no token":           fromPage(""),
		"not JSON":           {HTTPMethod: "POST", Path: "/unsubscribe", Body: "token=abc"},
		"too large":          {HTTPMethod: "POST", Path: "/unsubscribe", Body: `{"token":"` + strings.Repeat("a", 2000) + `"}`},
		"bad base64 wrapper": {HTTPMethod: "POST", Path: "/unsubscribe", Body: "%%%", IsBase64Encoded: true},
	} {
		if resp := callAPI(t, h, req); resp.StatusCode != 400 {
			t.Errorf("%s: status %d, want 400 (%s)", name, resp.StatusCode, resp.Body)
		}
	}
}

func TestUnsubscribe_GetRedirectsToThePageAndChangesNothing(t *testing.T) {
	h := newTestHandler()
	h.DB = noDB(t)
	h.Unsubscribe = unsubSigner(t)
	tok := unsubSigner(t).Token("user-1")
	resp := callAPI(t, h, events.APIGatewayProxyRequest{HTTPMethod: "GET", Path: "/unsubscribe", QueryStringParameters: map[string]string{"t": tok}})
	if resp.StatusCode != 302 || resp.Headers["Location"] != "https://indifferent.fun/unsubscribe?t="+tok {
		t.Errorf("status %d location %q", resp.StatusCode, resp.Headers["Location"])
	}
	if resp.Headers["Cache-Control"] != "no-store" {
		t.Errorf("cache-control %q", resp.Headers["Cache-Control"])
	}
	resp = callAPI(t, h, events.APIGatewayProxyRequest{HTTPMethod: "GET", Path: "/unsubscribe",
		QueryStringParameters: map[string]string{"t": "a&b=c\r\nX: y"}})
	if loc := resp.Headers["Location"]; strings.ContainsAny(loc, "\r\n&") || !strings.HasPrefix(loc, "https://indifferent.fun/unsubscribe?t=") {
		t.Errorf("location not escaped: %q", loc)
	}
}

func TestMarketingSettings_RequireSignIn(t *testing.T) {
	h := newTestHandler()
	h.DB = noDB(t)
	for _, m := range []string{"GET", "PUT"} {
		resp := callAPI(t, h, events.APIGatewayProxyRequest{HTTPMethod: m, Path: "/settings/marketing", Body: `{"subscribed":true}`})
		if resp.StatusCode != 401 {
			t.Errorf("%s: status %d, want 401", m, resp.StatusCode)
		}
	}
}

func TestMarketingSettings_RefusesABadBody(t *testing.T) {
	h := newTestHandler()
	h.DB = noDB(t)
	for _, body := range []string{"", "{}", `{"subscribed":"yes"}`, `{"subscribed":true,"extra":1}`, `{"subscribed":true}{}`} {
		if resp := callAPI(t, h, marketingReq("PUT", body, "user-1")); resp.StatusCode != 400 {
			t.Errorf("body %q: status %d, want 400", body, resp.StatusCode)
		}
	}
}

// ---------------------------------------------------------------------------
// Against DynamoDB Local: the real update expressions, the cancel, and what a
// whole unsubscribe leaves behind.
//
//	docker run -d --rm -p 127.0.0.1:8765:8000 amazon/dynamodb-local
//	DYNAMODB_LOCAL_ENDPOINT=http://127.0.0.1:8765 go test ./internal/api -run Integration

type marketingWorld struct {
	h       *APIHandler
	db      *dynamodb.Client
	users   string
	store   *campaign.Store
	metrics *bytes.Buffer
}

func newMarketingWorld(t *testing.T) *marketingWorld {
	t.Helper()
	endpoint := os.Getenv("DYNAMODB_LOCAL_ENDPOINT")
	if endpoint == "" {
		t.Skip("DYNAMODB_LOCAL_ENDPOINT not set")
	}
	db := dynamodb.New(dynamodb.Options{
		Region:       "ap-south-1",
		BaseEndpoint: aws.String(endpoint),
		Credentials:  credentials.NewStaticCredentialsProvider("local", "local", ""),
	})
	attr := func(n string) dbtypes.AttributeDefinition {
		return dbtypes.AttributeDefinition{AttributeName: aws.String(n), AttributeType: dbtypes.ScalarAttributeTypeS}
	}
	keys := []dbtypes.KeySchemaElement{
		{AttributeName: aws.String("PK"), KeyType: dbtypes.KeyTypeHash},
		{AttributeName: aws.String("SK"), KeyType: dbtypes.KeyTypeRange},
	}
	suffix := time.Now().UnixNano()
	users, marketing := fmt.Sprintf("users-%d", suffix), fmt.Sprintf("marketing-%d", suffix)
	for _, in := range []*dynamodb.CreateTableInput{
		{TableName: aws.String(users), KeySchema: keys, AttributeDefinitions: []dbtypes.AttributeDefinition{attr("PK"), attr("SK")}, BillingMode: dbtypes.BillingModePayPerRequest},
		{TableName: aws.String(marketing), KeySchema: keys, BillingMode: dbtypes.BillingModePayPerRequest,
			AttributeDefinitions: []dbtypes.AttributeDefinition{attr("PK"), attr("SK"), attr("dueShard"), attr("dueAt")},
			GlobalSecondaryIndexes: []dbtypes.GlobalSecondaryIndex{{
				IndexName: aws.String(campaign.DueIndex),
				KeySchema: []dbtypes.KeySchemaElement{
					{AttributeName: aws.String("dueShard"), KeyType: dbtypes.KeyTypeHash},
					{AttributeName: aws.String("dueAt"), KeyType: dbtypes.KeyTypeRange},
				},
				Projection: &dbtypes.Projection{ProjectionType: dbtypes.ProjectionTypeAll},
			}}},
	} {
		if _, err := db.CreateTable(context.Background(), in); err != nil {
			t.Fatalf("create %s: %v", aws.ToString(in.TableName), err)
		}
		name := aws.ToString(in.TableName)
		t.Cleanup(func() {
			_, _ = db.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{TableName: aws.String(name)})
		})
	}
	w := &marketingWorld{db: db, users: users, store: &campaign.Store{DB: db, Table: marketing}, metrics: &bytes.Buffer{}}
	w.h = newTestHandler()
	w.h.DB = db
	w.h.UsersTable = users
	w.h.Unsubscribe = unsubSigner(t)
	w.h.Campaigns = w.store
	w.h.CampaignMetrics = campaign.NewMetrics(w.metrics)
	return w
}

func (w *marketingWorld) putProfile(t *testing.T, userID string, attrs map[string]dbtypes.AttributeValue) {
	t.Helper()
	item := map[string]dbtypes.AttributeValue{
		"PK": s("USER#" + userID), "SK": s("PROFILE"), "email": s(userID + "@example.com"),
		"emailVerified": b(true), "notifyCompleted": b(true),
	}
	for k, v := range attrs {
		item[k] = v
	}
	if _, err := w.db.PutItem(context.Background(), &dynamodb.PutItemInput{TableName: aws.String(w.users), Item: item}); err != nil {
		t.Fatal(err)
	}
}

func (w *marketingWorld) optIn(t *testing.T, userID string) {
	t.Helper()
	w.putProfile(t, userID, marketingprefs.SignupAttributes(true, marketingprefs.SourceSignupEmail, time.Now().Add(-time.Hour)))
}

func (w *marketingWorld) profile(t *testing.T, userID string) map[string]dbtypes.AttributeValue {
	t.Helper()
	out, err := w.db.GetItem(context.Background(), &dynamodb.GetItemInput{TableName: aws.String(w.users),
		Key: map[string]dbtypes.AttributeValue{"PK": s("USER#" + userID), "SK": s("PROFILE")}, ConsistentRead: aws.Bool(true)})
	if err != nil {
		t.Fatal(err)
	}
	return out.Item
}

func (w *marketingWorld) schedule(t *testing.T, userID string) {
	t.Helper()
	steps := []campaign.Step{{Name: "day-0"}, {Name: "day-1", Delay: 24 * time.Hour}, {Name: "day-3", Delay: 72 * time.Hour}}
	if _, err := w.store.Schedule(context.Background(), userID, "welcome", time.Now(), steps); err != nil {
		t.Fatal(err)
	}
}

func (w *marketingWorld) statuses(t *testing.T, userID string) []string {
	t.Helper()
	var out []string
	for _, step := range []string{"day-0", "day-1", "day-3"} {
		m, ok, err := w.store.Get(context.Background(), userID, "welcome", step)
		if err != nil || !ok {
			t.Fatalf("get %s: %v %v", step, ok, err)
		}
		out = append(out, m.Status)
	}
	return out
}

func wantUnsubscribed(t *testing.T, p map[string]dbtypes.AttributeValue) {
	t.Helper()
	if marketingprefs.MaySend(p) {
		t.Error("still sendable")
	}
	if v, ok := p[marketingprefs.AttrConsent].(*dbtypes.AttributeValueMemberBOOL); !ok || v.Value {
		t.Errorf("consent %v", p[marketingprefs.AttrConsent])
	}
	if got := p[marketingprefs.AttrStatus].(*dbtypes.AttributeValueMemberS).Value; got != marketingprefs.StatusUnsubscribed {
		t.Errorf("status %q", got)
	}
	if _, ok := p[marketingprefs.AttrUnsubscribedAt]; !ok {
		t.Error("no unsubscribe time")
	}
}

func TestIntegration_OneClickUnsubscribesAndCancelsWhatWasScheduled(t *testing.T) {
	w := newMarketingWorld(t)
	w.optIn(t, "u1")
	w.optIn(t, "u2")
	w.schedule(t, "u1")
	w.schedule(t, "u2")

	resp := callAPI(t, w.h, oneClick(w.h.Unsubscribe.Token("u1")))
	if resp.StatusCode != 200 || !strings.Contains(resp.Body, `"unsubscribed":true`) {
		t.Fatalf("status %d body %s", resp.StatusCode, resp.Body)
	}
	p := w.profile(t, "u1")
	wantUnsubscribed(t, p)
	// The consent record stays as history, and job notifications are untouched.
	if _, ok := p[marketingprefs.AttrConsentAt]; !ok {
		t.Error("the consent time was removed")
	}
	if v := p["notifyCompleted"].(*dbtypes.AttributeValueMemberBOOL); !v.Value {
		t.Error("job notifications were turned off")
	}
	if got := w.statuses(t, "u1"); fmt.Sprint(got) != "[cancelled cancelled cancelled]" {
		t.Errorf("u1 messages %v", got)
	}
	if got := w.statuses(t, "u2"); fmt.Sprint(got) != "[pending pending pending]" {
		t.Errorf("u2 messages %v", got)
	}
	if !marketingprefs.MaySend(w.profile(t, "u2")) {
		t.Error("another person was unsubscribed")
	}
	m := w.metrics.String()
	if !strings.Contains(m, `"Unsubscribed":1`) || !strings.Contains(m, `"Source":"one_click"`) || !strings.Contains(m, `"Cancelled":3`) {
		t.Errorf("metrics: %s", m)
	}
}

func TestIntegration_ThePageUnsubscribesAndRepeatsAreHarmless(t *testing.T) {
	w := newMarketingWorld(t)
	w.optIn(t, "u1")
	tok := w.h.Unsubscribe.Token("u1")
	for i := 0; i < 3; i++ {
		if resp := callAPI(t, w.h, fromPage(tok)); resp.StatusCode != 200 {
			t.Fatalf("attempt %d: status %d %s", i, resp.StatusCode, resp.Body)
		}
	}
	p := w.profile(t, "u1")
	wantUnsubscribed(t, p)
	if n := strings.Count(w.metrics.String(), `"Unsubscribed":1`); n != 1 {
		t.Errorf("counted %d unsubscribes, want 1", n)
	}
	if !strings.Contains(w.metrics.String(), `"Source":"link"`) {
		t.Errorf("metrics: %s", w.metrics.String())
	}
}

func TestIntegration_UnsubscribeWorksForLegacyAndDeletedAccounts(t *testing.T) {
	w := newMarketingWorld(t)
	w.putProfile(t, "legacy", nil)
	if resp := callAPI(t, w.h, oneClick(w.h.Unsubscribe.Token("legacy"))); resp.StatusCode != 200 {
		t.Fatalf("legacy: %d %s", resp.StatusCode, resp.Body)
	}
	wantUnsubscribed(t, w.profile(t, "legacy"))
	if strings.Contains(w.metrics.String(), "Unsubscribed") {
		t.Error("an account that never consented was counted as an unsubscribe")
	}

	if resp := callAPI(t, w.h, oneClick(w.h.Unsubscribe.Token("gone"))); resp.StatusCode != 200 {
		t.Errorf("deleted account: %d %s", resp.StatusCode, resp.Body)
	}
	if w.profile(t, "gone") != nil {
		t.Error("an unsubscribe created a profile")
	}
}

func TestIntegration_OneClickBodyMayArriveBase64Encoded(t *testing.T) {
	w := newMarketingWorld(t)
	w.optIn(t, "u1")
	req := oneClick(w.h.Unsubscribe.Token("u1"))
	req.Body, req.IsBase64Encoded = base64.StdEncoding.EncodeToString([]byte(req.Body)), true
	if resp := callAPI(t, w.h, req); resp.StatusCode != 200 {
		t.Fatalf("status %d %s", resp.StatusCode, resp.Body)
	}
	wantUnsubscribed(t, w.profile(t, "u1"))
}

func decodeMarketing(t *testing.T, resp events.APIGatewayProxyResponse) MarketingSettings {
	t.Helper()
	if resp.StatusCode != 200 {
		t.Fatalf("status %d %s", resp.StatusCode, resp.Body)
	}
	var out MarketingSettings
	if err := json.Unmarshal([]byte(resp.Body), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestIntegration_SettingsSwitch(t *testing.T) {
	w := newMarketingWorld(t)
	w.putProfile(t, "user-1", nil) // signed up before consent existed

	if got := decodeMarketing(t, callAPI(t, w.h, marketingReq("GET", "", "user-1"))); got.Subscribed || !got.EmailVerified {
		t.Errorf("legacy account %+v", got)
	}
	// On: consent given now, from Settings.
	if got := decodeMarketing(t, callAPI(t, w.h, marketingReq("PUT", `{"subscribed":true}`, "user-1"))); !got.Subscribed {
		t.Errorf("after on %+v", got)
	}
	p := w.profile(t, "user-1")
	if src := p[marketingprefs.AttrConsentSource].(*dbtypes.AttributeValueMemberS).Value; src != marketingprefs.SourceSettings {
		t.Errorf("source %q", src)
	}
	w.schedule(t, "user-1")

	// Off: an unsubscribe like the link, scheduled email cancelled.
	if got := decodeMarketing(t, callAPI(t, w.h, marketingReq("PUT", `{"subscribed":false}`, "user-1"))); got.Subscribed {
		t.Errorf("after off %+v", got)
	}
	p = w.profile(t, "user-1")
	wantUnsubscribed(t, p)
	firstOff := p[marketingprefs.AttrUnsubscribedAt].(*dbtypes.AttributeValueMemberS).Value
	if got := w.statuses(t, "user-1"); fmt.Sprint(got) != "[cancelled cancelled cancelled]" {
		t.Errorf("messages %v", got)
	}
	if !strings.Contains(w.metrics.String(), `"Source":"settings"`) {
		t.Errorf("metrics: %s", w.metrics.String())
	}

	// On again clears the old unsubscribe time.
	decodeMarketing(t, callAPI(t, w.h, marketingReq("PUT", `{"subscribed":true}`, "user-1")))
	if _, ok := w.profile(t, "user-1")[marketingprefs.AttrUnsubscribedAt]; ok {
		t.Error("resubscribing kept the old unsubscribe time")
	}
	if firstOff == "" {
		t.Error("no first unsubscribe time")
	}
}

func TestIntegration_SettingsForAMissingProfile(t *testing.T) {
	w := newMarketingWorld(t)
	for _, req := range []events.APIGatewayProxyRequest{
		marketingReq("GET", "", "nobody"),
		marketingReq("PUT", `{"subscribed":true}`, "nobody"),
		marketingReq("PUT", `{"subscribed":false}`, "nobody"),
	} {
		if resp := callAPI(t, w.h, req); resp.StatusCode != 404 {
			t.Errorf("%s %s: status %d", req.HTTPMethod, req.Body, resp.StatusCode)
		}
	}
	if w.profile(t, "nobody") != nil {
		t.Error("a profile was created")
	}
}

type recordingTips struct{ users []string }

func (r *recordingTips) ScheduleWelcome(_ context.Context, userID string, _ time.Time) error {
	r.users = append(r.users, userID)
	return nil
}

// Turning the switch on starts the welcome tips only for a new account with a
// confirmed address; turning it off, or an older account, starts nothing.
func TestIntegration_SettingsSwitchStartsTheTipsForANewAccount(t *testing.T) {
	w := newMarketingWorld(t)
	tips := &recordingTips{}
	w.h.WelcomeTips = tips
	ago := func(d time.Duration) dbtypes.AttributeValue { return s(time.Now().Add(-d).UTC().Format(time.RFC3339)) }
	w.putProfile(t, "new", map[string]dbtypes.AttributeValue{"createdAt": ago(5 * time.Minute)})
	w.putProfile(t, "old", map[string]dbtypes.AttributeValue{"createdAt": ago(15 * 24 * time.Hour)})
	w.putProfile(t, "unconfirmed", map[string]dbtypes.AttributeValue{"createdAt": ago(time.Hour), "emailVerified": b(false)})
	w.putProfile(t, "no-date", nil)
	for _, u := range []string{"new", "old", "unconfirmed", "no-date"} {
		callAPI(t, w.h, marketingReq("PUT", `{"subscribed":true}`, u))
	}
	callAPI(t, w.h, marketingReq("PUT", `{"subscribed":false}`, "new"))
	if fmt.Sprint(tips.users) != "[new]" {
		t.Errorf("tips started for %v, want [new]", tips.users)
	}
}
