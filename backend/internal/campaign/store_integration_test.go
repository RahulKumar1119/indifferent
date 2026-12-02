package campaign

import (
	"context"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	dbtypes "github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

// These tests run Store against a real DynamoDB engine, because its update and
// condition expressions are strings only DynamoDB can check (reserved words,
// syntax, condition semantics, the sparse index). The table is made the way
// deploy/setup-campaigns.sh makes it. To run them:
//
//	docker run -d --rm -p 127.0.0.1:8765:8000 amazon/dynamodb-local
//	DYNAMODB_LOCAL_ENDPOINT=http://127.0.0.1:8765 go test ./internal/campaign -run Integration
func integrationStore(t *testing.T) (*Store, *dynamodb.Client) {
	t.Helper()
	endpoint := os.Getenv("DYNAMODB_LOCAL_ENDPOINT")
	if endpoint == "" {
		t.Skip("DYNAMODB_LOCAL_ENDPOINT not set")
	}
	client := dynamodb.New(dynamodb.Options{
		Region:       "ap-south-1",
		BaseEndpoint: aws.String(endpoint),
		Credentials:  credentials.NewStaticCredentialsProvider("local", "local", ""),
	})
	table := fmt.Sprintf("marketing-test-%d", time.Now().UnixNano())
	s := func(name string) dbtypes.AttributeDefinition {
		return dbtypes.AttributeDefinition{AttributeName: aws.String(name), AttributeType: dbtypes.ScalarAttributeTypeS}
	}
	_, err := client.CreateTable(context.Background(), &dynamodb.CreateTableInput{
		TableName: aws.String(table),
		KeySchema: []dbtypes.KeySchemaElement{
			{AttributeName: aws.String("PK"), KeyType: dbtypes.KeyTypeHash},
			{AttributeName: aws.String("SK"), KeyType: dbtypes.KeyTypeRange},
		},
		AttributeDefinitions: []dbtypes.AttributeDefinition{s("PK"), s("SK"), s("dueShard"), s("dueAt")},
		GlobalSecondaryIndexes: []dbtypes.GlobalSecondaryIndex{{
			IndexName: aws.String(DueIndex),
			KeySchema: []dbtypes.KeySchemaElement{
				{AttributeName: aws.String("dueShard"), KeyType: dbtypes.KeyTypeHash},
				{AttributeName: aws.String("dueAt"), KeyType: dbtypes.KeyTypeRange},
			},
			Projection: &dbtypes.Projection{ProjectionType: dbtypes.ProjectionTypeAll},
		}},
		BillingMode: dbtypes.BillingModePayPerRequest,
	})
	if err != nil {
		t.Fatalf("create table: %v", err)
	}
	t.Cleanup(func() {
		_, _ = client.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{TableName: aws.String(table)})
	})
	return &Store{DB: client, Table: table}, client
}

var welcomeSteps = []Step{
	{Name: "day-0", Delay: 0},
	{Name: "day-1", Delay: 24 * time.Hour},
	{Name: "day-3", Delay: 72 * time.Hour},
	{Name: "day-7", Delay: 7 * 24 * time.Hour},
	{Name: "day-14", Delay: 14 * 24 * time.Hour},
}

func mustGet(t *testing.T, s *Store, userID, step string) Message {
	t.Helper()
	m, ok, err := s.Get(context.Background(), userID, "welcome", step)
	if err != nil || !ok {
		t.Fatalf("get %s/%s: ok=%v err=%v", userID, step, ok, err)
	}
	return m
}

func TestIntegration_ScheduleIsIdempotent(t *testing.T) {
	ctx := context.Background()
	s, _ := integrationStore(t)
	n, err := s.Schedule(ctx, "u1", "welcome", t0, welcomeSteps)
	if err != nil || n != 5 {
		t.Fatalf("first schedule n=%d err=%v", n, err)
	}
	if n, err = s.Schedule(ctx, "u1", "welcome", t0.Add(time.Hour), welcomeSteps); err != nil || n != 0 {
		t.Fatalf("second schedule n=%d err=%v, want 0", n, err)
	}
	m := mustGet(t, s, "u1", "day-3")
	if m.Status != StatusPending || !m.SendAt.Equal(t0.Add(72*time.Hour)) || !m.DueAt.Equal(m.SendAt) || m.Attempts != 0 {
		t.Errorf("day-3 = %+v", m)
	}
}

func TestIntegration_ScheduleRefusesBadNames(t *testing.T) {
	s, _ := integrationStore(t)
	for _, c := range []string{"", "Welcome", "a#b", "with space"} {
		if _, err := s.Schedule(context.Background(), "u1", c, t0, welcomeSteps); err == nil {
			t.Errorf("campaign %q accepted", c)
		}
	}
	if _, err := s.Schedule(context.Background(), "u1", "welcome", t0, []Step{{Name: "MSG#x"}}); err == nil {
		t.Error("step with # accepted")
	}
}

func TestIntegration_DueReturnsOnlyWhatIsDueInTimeOrder(t *testing.T) {
	ctx := context.Background()
	s, _ := integrationStore(t)
	if _, err := s.Schedule(ctx, "u1", "welcome", t0, welcomeSteps); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Schedule(ctx, "u2", "welcome", t0.Add(-time.Hour), welcomeSteps[:1]); err != nil {
		t.Fatal(err)
	}
	due, err := s.Due(ctx, t0.Add(25*time.Hour), 10)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, m := range due {
		got = append(got, m.UserID+"/"+m.Step)
	}
	if fmt.Sprint(got) != "[u2/day-0 u1/day-0 u1/day-1]" {
		t.Errorf("due = %v", got)
	}
	if due, _ := s.Due(ctx, t0.Add(25*time.Hour), 2); len(due) != 2 {
		t.Errorf("limit 2 returned %d", len(due))
	}
}

func TestIntegration_ClaimLifecycle(t *testing.T) {
	ctx := context.Background()
	s, _ := integrationStore(t)
	if _, err := s.Schedule(ctx, "u1", "welcome", t0, welcomeSteps[:2]); err != nil {
		t.Fatal(err)
	}
	day0 := mustGet(t, s, "u1", "day-0")

	// Not due yet: refused.
	if _, ok, err := s.Claim(ctx, day0, t0.Add(-time.Second), time.Minute, "early"); err != nil || ok {
		t.Fatalf("early claim ok=%v err=%v", ok, err)
	}
	claimed, ok, err := s.Claim(ctx, day0, t0, 10*time.Minute, "run-a")
	if err != nil || !ok {
		t.Fatalf("claim ok=%v err=%v", ok, err)
	}
	if claimed.Status != StatusSending || claimed.Attempts != 1 || claimed.ClaimToken != "run-a" || !claimed.DueAt.Equal(t0.Add(10*time.Minute)) {
		t.Errorf("claimed = %+v", claimed)
	}
	// A second run cannot take it.
	if _, ok, err := s.Claim(ctx, day0, t0, 10*time.Minute, "run-b"); err != nil || ok {
		t.Fatalf("second claim ok=%v err=%v", ok, err)
	}
	// Nor finish it with the wrong token.
	stranger := claimed
	stranger.ClaimToken = "run-b"
	if err := s.Finish(ctx, stranger, StatusSent, "", "x", t0); err == nil {
		t.Fatal("finish with another run's token succeeded")
	}

	// Throttled: back to pending, due later, still in the index.
	if err := s.Retry(ctx, claimed, t0.Add(2*time.Minute), ReasonThrottled); err != nil {
		t.Fatalf("retry: %v", err)
	}
	m := mustGet(t, s, "u1", "day-0")
	if m.Status != StatusPending || m.ClaimToken != "" || !m.DueAt.Equal(t0.Add(2*time.Minute)) {
		t.Errorf("after retry %+v", m)
	}
	if due, _ := s.Due(ctx, t0.Add(time.Minute), 10); len(due) != 0 {
		t.Errorf("due during backoff: %v", due)
	}

	again, ok, err := s.Claim(ctx, m, t0.Add(2*time.Minute), 10*time.Minute, "run-c")
	if err != nil || !ok || again.Attempts != 2 {
		t.Fatalf("reclaim ok=%v err=%v %+v", ok, err, again)
	}
	if err := s.Finish(ctx, again, StatusSent, "", "ses-1", t0.Add(3*time.Minute)); err != nil {
		t.Fatalf("finish: %v", err)
	}
	if m := mustGet(t, s, "u1", "day-0"); m.Status != StatusSent || !m.DueAt.IsZero() {
		t.Errorf("after finish %+v", m)
	}
	// Out of the index for good; only day-1 remains due later.
	due, _ := s.Due(ctx, t0.Add(48*time.Hour), 10)
	if len(due) != 1 || due[0].Step != "day-1" {
		t.Errorf("due after sending = %+v", due)
	}
	// Finished messages cannot be claimed or dropped.
	if _, ok, _ := s.Claim(ctx, again, t0.Add(time.Hour), time.Minute, "late"); ok {
		t.Error("a sent message was claimed")
	}
	if ok, _ := s.Drop(ctx, again, StatusSkipped, ReasonTooLate, t0); ok {
		t.Error("a sent message was dropped")
	}
}

func TestIntegration_DropAndExpireLease(t *testing.T) {
	ctx := context.Background()
	s, _ := integrationStore(t)
	if _, err := s.Schedule(ctx, "u1", "welcome", t0, welcomeSteps[:2]); err != nil {
		t.Fatal(err)
	}
	day0, day1 := mustGet(t, s, "u1", "day-0"), mustGet(t, s, "u1", "day-1")

	if ok, err := s.Drop(ctx, day1, StatusSkipped, ReasonTooLate, t0); err != nil || !ok {
		t.Fatalf("drop ok=%v err=%v", ok, err)
	}
	if m := mustGet(t, s, "u1", "day-1"); m.Status != StatusSkipped {
		t.Errorf("day-1 %+v", m)
	}

	claimed, _, err := s.Claim(ctx, day0, t0, 10*time.Minute, "dead-run")
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := s.ExpireLease(ctx, claimed, t0.Add(5*time.Minute)); err != nil || ok {
		t.Fatalf("expired a live lease ok=%v err=%v", ok, err)
	}
	if ok, err := s.ExpireLease(ctx, claimed, t0.Add(10*time.Minute)); err != nil || !ok {
		t.Fatalf("expire ok=%v err=%v", ok, err)
	}
	if m := mustGet(t, s, "u1", "day-0"); m.Status != StatusFailed {
		t.Errorf("day-0 %+v", m)
	}
	// The dead run waking up cannot overwrite the result.
	if err := s.Finish(ctx, claimed, StatusSent, "", "late", t0.Add(11*time.Minute)); err == nil {
		t.Error("the dead run's finish was accepted")
	}
	if due, _ := s.Due(ctx, t0.Add(30*24*time.Hour), 10); len(due) != 0 {
		t.Errorf("still due: %+v", due)
	}
}

// Duplicate worker invocations must not send duplicate emails (#370), against
// the real conditional writes.
func TestIntegration_ConcurrentWorkersSendEachMessageOnce(t *testing.T) {
	ctx := context.Background()
	s, _ := integrationStore(t)
	u := &users{profiles: map[string]map[string]dbtypes.AttributeValue{}}
	for i := 0; i < 25; i++ {
		id := fmt.Sprintf("u%d", i)
		u.profiles[id] = optedIn(id + "@example.com")
		if _, err := s.Schedule(ctx, id, "welcome", t0, welcomeSteps[:1]); err != nil {
			t.Fatal(err)
		}
	}
	mail := &mailer{}
	var wg sync.WaitGroup
	for i := 0; i < 3; i++ {
		w := &Worker{
			Store: s, Users: u, UsersTable: "users", Mailer: mail, Suppression: suppression{},
			Templates: Templates{TemplateKey("welcome", "day-0"): welcomeTemplate},
			Mode:      ModeLive, Now: func() time.Time { return t0 }, SendInterval: -1,
			Unsubscribe: testSigner(), UnsubscribePage: "https://indifferent.fun/unsubscribe",
			OneClick: "https://api.indifferent.fun/unsubscribe",
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := w.Run(ctx); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	seen := map[string]int{}
	for _, m := range mail.sent {
		seen[m.To]++
	}
	if len(seen) != 25 {
		t.Errorf("%d recipients, want 25", len(seen))
	}
	for to, n := range seen {
		if n != 1 {
			t.Errorf("%s got %d copies", to, n)
		}
	}
	for i := 0; i < 25; i++ {
		if m := mustGet(t, s, fmt.Sprintf("u%d", i), "day-0"); m.Status != StatusSent {
			t.Errorf("u%d: %s", i, m.Status)
		}
	}
}

func TestIntegration_CancelPendingCancelsOnlyWhatHasNotGone(t *testing.T) {
	ctx := context.Background()
	s, _ := integrationStore(t)
	if _, err := s.Schedule(ctx, "u1", "welcome", t0, welcomeSteps); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Schedule(ctx, "u2", "welcome", t0, welcomeSteps); err != nil {
		t.Fatal(err)
	}
	// day-0 went already; day-1 is being sent right now.
	day0, _, _ := s.Claim(ctx, mustGet(t, s, "u1", "day-0"), t0, time.Minute, "a")
	if err := s.Finish(ctx, day0, StatusSent, "", "ses-1", t0); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := s.Claim(ctx, mustGet(t, s, "u1", "day-1"), t0.Add(24*time.Hour), time.Minute, "b"); err != nil || !ok {
		t.Fatalf("claim day-1 ok=%v err=%v", ok, err)
	}

	n, err := s.CancelPending(ctx, "u1", t0.Add(25*time.Hour))
	if err != nil || n != 3 {
		t.Fatalf("cancelled %d err=%v, want 3 (day-3, day-7, day-14)", n, err)
	}
	want := map[string]string{"day-0": StatusSent, "day-1": StatusSending, "day-3": StatusCancelled, "day-7": StatusCancelled, "day-14": StatusCancelled}
	for step, status := range want {
		if m := mustGet(t, s, "u1", step); m.Status != status {
			t.Errorf("u1 %s: %s, want %s", step, m.Status, status)
		}
	}
	if m := mustGet(t, s, "u2", "day-3"); m.Status != StatusPending {
		t.Errorf("another person's message was touched: %+v", m)
	}
	// Cancelled messages leave the index, and cancelling again does nothing.
	due, _ := s.Due(ctx, t0.Add(30*24*time.Hour), 50)
	for _, m := range due {
		if m.UserID == "u1" && m.Status == StatusPending {
			t.Errorf("still due: %+v", m)
		}
	}
	if n, err := s.CancelPending(ctx, "u1", t0.Add(26*time.Hour)); err != nil || n != 0 {
		t.Errorf("second cancel %d %v", n, err)
	}
}

// unsubscribingUsers is a profile table that unsubscribes the person at a
// chosen moment: just as the worker reads their profile.
type unsubscribingUsers struct {
	*users
	store  *Store
	userID string
	once   sync.Once
}

func (u *unsubscribingUsers) GetItem(ctx context.Context, in *dynamodb.GetItemInput, o ...func(*dynamodb.Options)) (*dynamodb.GetItemOutput, error) {
	u.once.Do(func() {
		// The person unsubscribes after the worker claimed the message and
		// before it reads the profile: profile first, then the cancel, as the
		// API does it.
		u.profiles[u.userID]["marketingStatus"] = str("unsubscribed")
		u.profiles[u.userID]["marketingConsent"] = &dbtypes.AttributeValueMemberBOOL{Value: false}
		if _, err := u.store.CancelPending(ctx, u.userID, t0); err != nil {
			panic(err)
		}
	})
	return u.users.GetItem(ctx, in, o...)
}

func raceWorker(s *Store, u UsersAPI, mail *mailer) *Worker {
	return &Worker{
		Store: s, Users: u, UsersTable: "users", Mailer: mail, Suppression: suppression{},
		Templates: Templates{TemplateKey("welcome", "day-0"): welcomeTemplate},
		Mode:      ModeLive, Now: func() time.Time { return t0 }, SendInterval: -1,
		Unsubscribe: testSigner(), UnsubscribePage: "https://indifferent.fun/unsubscribe",
		OneClick: "https://api.indifferent.fun/unsubscribe",
	}
}

func TestIntegration_UnsubscribeAfterTheClaimStillStopsTheEmail(t *testing.T) {
	ctx := context.Background()
	s, _ := integrationStore(t)
	base := &users{profiles: map[string]map[string]dbtypes.AttributeValue{"u1": optedIn("a@example.com")}}
	if _, err := s.Schedule(ctx, "u1", "welcome", t0, welcomeSteps); err != nil {
		t.Fatal(err)
	}
	mail := &mailer{}
	sum, err := raceWorker(s, &unsubscribingUsers{users: base, store: s, userID: "u1"}, mail).Run(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(mail.sent) != 0 {
		t.Fatalf("sent %d emails after the unsubscribe", len(mail.sent))
	}
	if sum.Skipped != 1 {
		t.Errorf("summary %+v", sum)
	}
	if m := mustGet(t, s, "u1", "day-0"); m.Status != StatusSkipped {
		t.Errorf("day-0 (claimed when they unsubscribed) is %s, want skipped", m.Status)
	}
	for _, step := range []string{"day-1", "day-3", "day-7", "day-14"} {
		if m := mustGet(t, s, "u1", step); m.Status != StatusCancelled {
			t.Errorf("%s is %s, want cancelled", step, m.Status)
		}
	}
}

func TestIntegration_UnsubscribeBeforeTheRunSendsNothingEvenIfTheCancelFailed(t *testing.T) {
	ctx := context.Background()
	s, _ := integrationStore(t)
	p := optedIn("a@example.com")
	p["marketingStatus"] = str("unsubscribed")
	base := &users{profiles: map[string]map[string]dbtypes.AttributeValue{"u1": p}}
	if _, err := s.Schedule(ctx, "u1", "welcome", t0, welcomeSteps[:1]); err != nil {
		t.Fatal(err)
	}
	// No CancelPending: the profile alone must be enough.
	mail := &mailer{}
	if _, err := raceWorker(s, base, mail).Run(ctx); err != nil {
		t.Fatal(err)
	}
	if len(mail.sent) != 0 {
		t.Error("sent to someone who had unsubscribed")
	}
}

func TestIntegration_CancelAndWorkerRacingNeverSendAfterCancel(t *testing.T) {
	ctx := context.Background()
	for round := 0; round < 20; round++ {
		s, _ := integrationStore(t)
		base := &users{profiles: map[string]map[string]dbtypes.AttributeValue{"u1": optedIn("a@example.com")}}
		if _, err := s.Schedule(ctx, "u1", "welcome", t0, welcomeSteps[:1]); err != nil {
			t.Fatal(err)
		}
		mail := &mailer{}
		var wg sync.WaitGroup
		var cancelled int
		wg.Add(2)
		go func() { defer wg.Done(); _, _ = raceWorker(s, base, mail).Run(ctx) }()
		go func() { defer wg.Done(); cancelled, _ = s.CancelPending(ctx, "u1", t0) }()
		wg.Wait()
		m := mustGet(t, s, "u1", "day-0")
		// Exactly one of them won the message.
		switch {
		case cancelled == 1 && (len(mail.sent) != 0 || m.Status != StatusCancelled):
			t.Fatalf("round %d: cancelled but sent=%d status=%s", round, len(mail.sent), m.Status)
		case cancelled == 0 && (len(mail.sent) != 1 || m.Status != StatusSent):
			t.Fatalf("round %d: not cancelled but sent=%d status=%s", round, len(mail.sent), m.Status)
		}
	}
}
