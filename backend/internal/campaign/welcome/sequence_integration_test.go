package welcome

import (
	"context"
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

// The whole sequence against DynamoDB Local, with the real worker and the real
// templates: five emails, each at its time, each once.
//
//	docker run -d --rm -p 127.0.0.1:8765:8000 amazon/dynamodb-local
//	DYNAMODB_LOCAL_ENDPOINT=http://127.0.0.1:8765 go test ./internal/campaign/welcome

func sequenceTables(t *testing.T) (*dynamodb.Client, *campaign.Store, string) {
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
	return db, &campaign.Store{DB: db, Table: marketing}, users
}

type sentMail struct {
	mu   sync.Mutex
	sent []notifier.Message
}

func (m *sentMail) Send(_ context.Context, msg notifier.Message) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sent = append(m.sent, msg)
	return fmt.Sprintf("ses-%d", len(m.sent)), nil
}

type noSuppression struct{}

func (noSuppression) Suppressed(context.Context, string) (bool, error) { return false, nil }

func putOptedIn(t *testing.T, db *dynamodb.Client, users, userID, email string) {
	t.Helper()
	item := map[string]dbtypes.AttributeValue{
		"PK": &dbtypes.AttributeValueMemberS{Value: "USER#" + userID}, "SK": &dbtypes.AttributeValueMemberS{Value: "PROFILE"},
		"email": &dbtypes.AttributeValueMemberS{Value: email}, "name": &dbtypes.AttributeValueMemberS{Value: "Asha Rao"},
		"emailVerified": &dbtypes.AttributeValueMemberBOOL{Value: true},
	}
	for k, v := range marketingprefs.SignupAttributes(true, marketingprefs.SourceSignupGoogle, time.Now()) {
		item[k] = v
	}
	if _, err := db.PutItem(context.Background(), &dynamodb.PutItemInput{TableName: aws.String(users), Item: item}); err != nil {
		t.Fatal(err)
	}
}

func worker(t *testing.T, db *dynamodb.Client, store *campaign.Store, users string, mail *sentMail, now *time.Time) *campaign.Worker {
	signer, err := marketingprefs.NewSigner(strings.Repeat("ab", 32))
	if err != nil {
		t.Fatal(err)
	}
	return &campaign.Worker{
		Store: store, Users: db, UsersTable: users, Mailer: mail, Suppression: noSuppression{},
		Templates: Templates(base), Mode: campaign.ModeLive, SendInterval: -1,
		Unsubscribe: signer, UnsubscribePage: base + "/unsubscribe", OneClick: "https://api.indifferent.fun/unsubscribe",
		Now: func() time.Time { return *now },
	}
}

func TestIntegration_TheWelcomeSequenceSendsFiveEmailsEachAtItsTime(t *testing.T) {
	ctx := context.Background()
	db, store, users := sequenceTables(t)
	putOptedIn(t, db, users, "u1", "asha@example.com")
	start := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	sched := Scheduler{Store: store}
	if err := sched.ScheduleWelcome(ctx, "u1", start); err != nil {
		t.Fatal(err)
	}
	// A second sign-up event (a retried confirmation link, say) adds nothing.
	if err := sched.ScheduleWelcome(ctx, "u1", start.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}

	mail := &sentMail{}
	now := start
	w := worker(t, db, store, users, mail, &now)
	runAt := func(at time.Time) {
		now = at
		if _, err := w.Run(ctx); err != nil {
			t.Fatal(err)
		}
	}
	expect := []struct {
		at      time.Duration
		subject string
	}{
		{0, "Welcome to Indifferent"},
		{24 * time.Hour, "Make your first Short or story video"},
		{72 * time.Hour, "More tools in your Indifferent account"},
		{7 * 24 * time.Hour, "Four things that make a Short worth watching"},
		{14 * 24 * time.Hour, "What's new at Indifferent, and a question for you"},
	}
	for i, e := range expect {
		runAt(start.Add(e.at - time.Minute)) // a run just before: nothing new
		if len(mail.sent) != i {
			t.Fatalf("before %s: %d sent, want %d", e.subject, len(mail.sent), i)
		}
		runAt(start.Add(e.at + 2*time.Minute)) // the next run after it is due
		runAt(start.Add(e.at + 7*time.Minute)) // and another: still once
		if len(mail.sent) != i+1 {
			t.Fatalf("after %s: %d sent, want %d", e.subject, len(mail.sent), i+1)
		}
		got := mail.sent[i]
		if got.Subject != e.subject || got.To != "asha@example.com" {
			t.Errorf("email %d: %q to %s", i, got.Subject, got.To)
		}
		if got.Tags["campaign"] != Campaign || !strings.HasPrefix(got.Headers[0].Value, "<https://api.indifferent.fun/unsubscribe?t=") {
			t.Errorf("email %d: tags %v headers %v", i, got.Tags, got.Headers)
		}
		if !strings.Contains(got.Text, "Hi Asha,") {
			t.Errorf("email %d greeting: %q", i, firstLines(got.Text))
		}
	}
	runAt(start.Add(30 * 24 * time.Hour))
	if len(mail.sent) != 5 {
		t.Errorf("%d emails in all, want 5", len(mail.sent))
	}
}

func TestIntegration_AnUnsubscribeStopsTheRestOfTheSequence(t *testing.T) {
	ctx := context.Background()
	db, store, users := sequenceTables(t)
	putOptedIn(t, db, users, "u1", "asha@example.com")
	start := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	if err := (Scheduler{Store: store}).ScheduleWelcome(ctx, "u1", start); err != nil {
		t.Fatal(err)
	}
	mail := &sentMail{}
	now := start.Add(time.Minute)
	w := worker(t, db, store, users, mail, &now)
	if _, err := w.Run(ctx); err != nil {
		t.Fatal(err)
	}
	// After day-1 they unsubscribe, as the API does it.
	now = start.Add(25 * time.Hour)
	if _, err := w.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := marketingprefs.Unsubscribe(ctx, db, users, "u1", now); err != nil {
		t.Fatal(err)
	}
	if n, err := store.CancelPending(ctx, "u1", now); err != nil || n != 3 {
		t.Fatalf("cancelled %d (%v), want 3", n, err)
	}
	for _, d := range []time.Duration{72, 168, 336, 400} {
		now = start.Add(d * time.Hour)
		if _, err := w.Run(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if len(mail.sent) != 2 {
		t.Errorf("%d sent, want only day-0 and day-1", len(mail.sent))
	}
}

func TestIntegration_SomeoneWhoDidNotOptInGetsNothing(t *testing.T) {
	ctx := context.Background()
	db, store, users := sequenceTables(t)
	putOptedIn(t, db, users, "u1", "asha@example.com")
	// Consent withdrawn before anything went: as good as never given.
	if _, err := marketingprefs.Unsubscribe(ctx, db, users, "u1", time.Now()); err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	if err := (Scheduler{Store: store}).ScheduleWelcome(ctx, "u1", start); err != nil {
		t.Fatal(err)
	}
	mail := &sentMail{}
	now := start
	w := worker(t, db, store, users, mail, &now)
	for _, d := range []time.Duration{1, 25, 73, 169, 337} {
		now = start.Add(d * time.Hour)
		if _, err := w.Run(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if len(mail.sent) != 0 {
		t.Errorf("sent %d", len(mail.sent))
	}
}
