package release

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	dbtypes "github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"github.com/rahul/indifferent/backend/internal/campaign"
	"github.com/rahul/indifferent/backend/internal/marketingprefs"
	"github.com/rahul/indifferent/backend/internal/notifier"
)

// Against DynamoDB Local: the real expressions, scheduling the audience, and
// the worker sending what an admin approved, once per person.
//
//	docker run -d --rm -p 127.0.0.1:8765:8000 amazon/dynamodb-local
//	DYNAMODB_LOCAL_ENDPOINT=http://127.0.0.1:8765 go test ./internal/release

type world struct {
	db       *dynamodb.Client
	releases *Store
	messages *campaign.Store
	users    string
}

func newWorld(t *testing.T) *world {
	t.Helper()
	endpoint := os.Getenv("DYNAMODB_LOCAL_ENDPOINT")
	if endpoint == "" {
		t.Skip("DYNAMODB_LOCAL_ENDPOINT not set")
	}
	db := dynamodb.New(dynamodb.Options{
		Region: "ap-south-1", BaseEndpoint: aws.String(endpoint),
		Credentials: credentials.NewStaticCredentialsProvider("local", "local", ""),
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
			t.Fatal(err)
		}
		name := aws.ToString(in.TableName)
		t.Cleanup(func() {
			_, _ = db.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{TableName: aws.String(name)})
		})
	}
	return &world{db: db, releases: &Store{DB: db, Table: marketing}, messages: &campaign.Store{DB: db, Table: marketing}, users: users}
}

func (w *world) put(t *testing.T, item map[string]dbtypes.AttributeValue) {
	t.Helper()
	if _, err := w.db.PutItem(context.Background(), &dynamodb.PutItemInput{TableName: aws.String(w.users), Item: item}); err != nil {
		t.Fatal(err)
	}
}

// person adds a profile. consent: "yes", "no", "unsubscribed" or "" (legacy).
func (w *world) person(t *testing.T, id string, consent string, verified bool) {
	t.Helper()
	item := map[string]dbtypes.AttributeValue{
		"PK": s("USER#" + id), "SK": s("PROFILE"), "email": s(id + "@example.com"), "name": s("Name " + id),
		"emailVerified": &dbtypes.AttributeValueMemberBOOL{Value: verified},
	}
	switch consent {
	case "yes", "unsubscribed":
		for k, v := range marketingprefs.SignupAttributes(true, marketingprefs.SourceSignupGoogle, time.Now()) {
			item[k] = v
		}
		if consent == "unsubscribed" {
			item[marketingprefs.AttrStatus] = s(marketingprefs.StatusUnsubscribed)
		}
	case "no":
		for k, v := range marketingprefs.SignupAttributes(false, "", time.Now()) {
			item[k] = v
		}
	}
	w.put(t, item)
	// The email index item lives in the same table and must be ignored.
	w.put(t, map[string]dbtypes.AttributeValue{"PK": s("EMAIL#" + id + "@example.com"), "SK": s("PROFILE"), "userId": s(id)})
}

var t0 = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

func draft(id string) Announcement {
	return Announcement{ID: id, Version: "v1.11.0", PublishedAt: t0.Add(-time.Hour), Status: StatusDraft,
		Content: Content{Title: "Release " + id, Summary: "Summary.", Highlights: []Highlight{{Title: "One", Text: "First thing."}}}}
}

func TestIntegration_EachReleaseMakesOneDraft(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	created, err := w.releases.Create(ctx, draft("100"), t0)
	if err != nil || !created {
		t.Fatalf("created=%v err=%v", created, err)
	}
	again := draft("100")
	again.Content.Title = "Changed by a second delivery"
	if created, err := w.releases.Create(ctx, again, t0); err != nil || created {
		t.Fatalf("second create=%v err=%v", created, err)
	}
	a, err := w.releases.Get(ctx, "100")
	if err != nil || a.Content.Title != "Release 100" || a.Revision != 1 || a.Status != StatusDraft {
		t.Errorf("%+v %v", a, err)
	}
	if _, err := w.releases.Get(ctx, "999"); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing: %v", err)
	}
}

func TestIntegration_TheReviewLifecycle(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	if _, err := w.releases.Create(ctx, draft("200"), t0); err != nil {
		t.Fatal(err)
	}
	want := func(err, target error, what string) {
		t.Helper()
		if !errors.Is(err, target) {
			t.Fatalf("%s: err %v, want %v", what, err, target)
		}
	}
	want(w.releases.RequestSend(ctx, "200", 1, "admin", t0), ErrConflict, "send a draft")
	want(w.releases.Approve(ctx, "200", 2, "admin", t0), ErrConflict, "approve a revision that does not exist")
	edited := Content{Title: "Better title", Summary: "Better.", Highlights: nil}
	want(w.releases.Edit(ctx, "200", edited, 1, "admin", t0), nil, "edit")
	want(w.releases.Edit(ctx, "200", edited, 1, "admin", t0), ErrConflict, "edit from a stale revision")
	want(w.releases.Approve(ctx, "200", 1, "admin", t0), ErrConflict, "approve what was not read")
	want(w.releases.Approve(ctx, "200", 2, "admin", t0), nil, "approve")

	// An edit after approval needs a new approval.
	want(w.releases.Edit(ctx, "200", Content{Title: "Last change"}, 2, "admin", t0), nil, "edit an approved one")
	a, _ := w.releases.Get(ctx, "200")
	if a.Status != StatusDraft || a.Revision != 3 || a.ApprovedBy != "" {
		t.Fatalf("after editing an approved one: %+v", a)
	}
	want(w.releases.RequestSend(ctx, "200", 3, "admin", t0), ErrConflict, "send without the new approval")
	want(w.releases.Approve(ctx, "200", 3, "admin", t0), nil, "approve again")
	want(w.releases.RequestSend(ctx, "200", 2, "admin", t0), ErrConflict, "send an older revision")
	want(w.releases.RequestSend(ctx, "200", 3, "admin", t0), nil, "send")
	want(w.releases.RequestSend(ctx, "200", 3, "admin", t0), ErrConflict, "send twice")
	want(w.releases.Edit(ctx, "200", edited, 3, "admin", t0), ErrConflict, "edit while sending")
	want(w.releases.Skip(ctx, "200", "admin", t0), ErrConflict, "skip while sending")
	a, _ = w.releases.Get(ctx, "200")
	if a.Status != StatusSending || a.Content.Title != "Last change" || a.SendBy != "admin" {
		t.Errorf("%+v", a)
	}
	want(w.releases.Approve(ctx, "999", 1, "admin", t0), ErrNotFound, "approve a missing one")

	if _, err := w.releases.Create(ctx, draft("201"), t0); err != nil {
		t.Fatal(err)
	}
	want(w.releases.Skip(ctx, "201", "admin", t0), nil, "skip")
	want(w.releases.Approve(ctx, "201", 1, "admin", t0), ErrConflict, "approve a skipped one")
	list, err := w.releases.List(ctx)
	if err != nil || len(list) != 2 {
		t.Errorf("list %d %v", len(list), err)
	}
}

type mail struct {
	mu   sync.Mutex
	sent []notifier.Message
}

func (m *mail) Send(_ context.Context, msg notifier.Message) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sent = append(m.sent, msg)
	return fmt.Sprintf("ses-%d", len(m.sent)), nil
}

type noSuppression struct{}

func (noSuppression) Suppressed(context.Context, string) (bool, error) { return false, nil }

func (w *world) worker(t *testing.T, m *mail, now *time.Time) *campaign.Worker {
	signer, err := marketingprefs.NewSigner(strings.Repeat("ab", 32))
	if err != nil {
		t.Fatal(err)
	}
	return &campaign.Worker{
		Store: w.messages, Users: w.db, UsersTable: w.users, Mailer: m, Suppression: noSuppression{},
		Templates: campaign.Templates{}, More: &Templates{Store: w.releases, Base: "https://indifferent.fun"},
		OnDone: Counter(w.releases), Mode: campaign.ModeLive, SendInterval: -1,
		Unsubscribe: signer, UnsubscribePage: "https://indifferent.fun/unsubscribe", OneClick: "https://api.indifferent.fun/unsubscribe",
		Now: func() time.Time { return *now },
	}
}

func (w *world) approveAndSend(t *testing.T, id string) {
	t.Helper()
	ctx := context.Background()
	if _, err := w.releases.Create(ctx, draft(id), t0); err != nil {
		t.Fatal(err)
	}
	if err := w.releases.Approve(ctx, id, 1, "admin", t0); err != nil {
		t.Fatal(err)
	}
	if err := w.releases.RequestSend(ctx, id, 1, "admin", t0); err != nil {
		t.Fatal(err)
	}
}

func TestIntegration_OnlyOptedInPeopleGetTheAnnouncementOnce(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	w.person(t, "yes1", "yes", true)
	w.person(t, "yes2", "yes", true)
	w.person(t, "yes-unverified", "yes", false)
	w.person(t, "no", "no", true)
	w.person(t, "unsub", "unsubscribed", true)
	w.person(t, "legacy", "", true)
	w.approveAndSend(t, "300")

	// One user per page and a tiny budget: scheduling takes several runs, and
	// each resumes where the last stopped.
	ex := &Expander{Releases: w.releases, Messages: w.messages, Users: w.db, UsersTable: w.users, PageSize: 1,
		Budget: time.Nanosecond, Now: func() time.Time { return t0 }}
	for i := 0; i < 40; i++ {
		if err := ex.Run(ctx); err != nil {
			t.Fatal(err)
		}
		if a, _ := w.releases.Get(ctx, "300"); a.Status == StatusSent {
			break
		}
	}
	a, _ := w.releases.Get(ctx, "300")
	if a.Status != StatusSent || a.Delivery.Scheduled != 3 {
		t.Fatalf("after scheduling: status %s scheduled %d, want sent and 3", a.Status, a.Delivery.Scheduled)
	}
	// Running again schedules nobody twice.
	ex.Budget = time.Minute
	if err := ex.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if n, _ := w.messages.Schedule(ctx, "yes1", Campaign, t0, []campaign.Step{{Name: Step("300")}}); n != 0 {
		t.Error("yes1 could be scheduled again")
	}

	m := &mail{}
	now := t0.Add(time.Minute)
	wk := w.worker(t, m, &now)
	for i := 0; i < 3; i++ {
		if _, err := wk.Run(ctx); err != nil {
			t.Fatal(err)
		}
		now = now.Add(5 * time.Minute)
	}
	got := map[string]int{}
	for _, msg := range m.sent {
		got[msg.To]++
		if msg.Subject != "New at Indifferent: Release 300" || msg.Tags["campaign"] != Campaign || msg.Tags["step"] != "r300" {
			t.Errorf("message %q tags %v", msg.Subject, msg.Tags)
		}
	}
	if len(got) != 2 || got["yes1@example.com"] != 1 || got["yes2@example.com"] != 1 {
		t.Errorf("recipients %v, want yes1 and yes2 once each", got)
	}
	a, _ = w.releases.Get(ctx, "300")
	if a.Delivery != (Delivery{Scheduled: 3, Sent: 2, Skipped: 1}) {
		t.Errorf("delivery %+v, want 3 scheduled, 2 sent, 1 skipped (unconfirmed address)", a.Delivery)
	}
}

func TestIntegration_AnUnapprovedReleaseIsNeverSent(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	w.person(t, "yes1", "yes", true)
	if _, err := w.releases.Create(ctx, draft("400"), t0); err != nil {
		t.Fatal(err)
	}
	// Someone (or a bug) schedules a message for the draft directly.
	if _, err := w.messages.Schedule(ctx, "yes1", Campaign, t0, []campaign.Step{{Name: Step("400")}}); err != nil {
		t.Fatal(err)
	}
	// The expander does not touch drafts either.
	ex := &Expander{Releases: w.releases, Messages: w.messages, Users: w.db, UsersTable: w.users}
	if err := ex.Run(ctx); err != nil {
		t.Fatal(err)
	}
	m := &mail{}
	now := t0.Add(time.Minute)
	if _, err := w.worker(t, m, &now).Run(ctx); err != nil {
		t.Fatal(err)
	}
	if len(m.sent) != 0 {
		t.Fatalf("sent %d emails for a draft", len(m.sent))
	}
	msg, _, _ := w.messages.Get(ctx, "yes1", Campaign, Step("400"))
	if msg.Status != campaign.StatusFailed {
		t.Errorf("message %s, want failed (no template)", msg.Status)
	}
	if a, _ := w.releases.Get(ctx, "400"); a.Status != StatusDraft || a.Delivery.Scheduled != 0 {
		t.Errorf("%+v", a)
	}
}

func TestIntegration_AnEmptyAudienceFinishes(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	w.person(t, "no", "no", true)
	w.approveAndSend(t, "500")
	ex := &Expander{Releases: w.releases, Messages: w.messages, Users: w.db, UsersTable: w.users}
	if err := ex.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if a, _ := w.releases.Get(ctx, "500"); a.Status != StatusSent || a.Delivery.Scheduled != 0 {
		t.Errorf("%+v", a)
	}
}
