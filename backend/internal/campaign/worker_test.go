package campaign

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	dbtypes "github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"github.com/rahul/indifferent/backend/internal/marketingprefs"
	"github.com/rahul/indifferent/backend/internal/notifier"
)

var t0 = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

// memStore is an in-memory MessageStore with the same conditions as Store.
// The integration tests check Store itself against DynamoDB Local.
type memStore struct {
	mu   sync.Mutex
	msgs map[string]*Message
	// reasons and messageIDs as recorded by Finish, Retry, Drop and ExpireLease.
	reasons    map[string]string
	messageIDs map[string]string
	dueErr     error
}

func newMemStore() *memStore {
	return &memStore{msgs: map[string]*Message{}, reasons: map[string]string{}, messageIDs: map[string]string{}}
}

func mkey(m Message) string { return m.UserID + "|" + m.Campaign + "|" + m.Step }

func (s *memStore) add(m Message) {
	if m.Status == "" {
		m.Status = StatusPending
	}
	if m.DueAt.IsZero() {
		m.DueAt = m.SendAt
	}
	s.msgs[mkey(m)] = &m
}

func (s *memStore) get(userID, campaign, step string) Message {
	s.mu.Lock()
	defer s.mu.Unlock()
	return *s.msgs[userID+"|"+campaign+"|"+step]
}

func (s *memStore) Due(_ context.Context, now time.Time, limit int) ([]Message, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dueErr != nil {
		return nil, s.dueErr
	}
	var out []Message
	for _, m := range s.msgs {
		if (m.Status == StatusPending || m.Status == StatusSending) && !m.DueAt.After(now) && len(out) < limit {
			out = append(out, *m)
		}
	}
	return out, nil
}

func (s *memStore) Claim(_ context.Context, m Message, now time.Time, lease time.Duration, token string) (Message, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur := s.msgs[mkey(m)]
	if cur == nil || cur.Status != StatusPending || cur.DueAt.After(now) {
		return Message{}, false, nil
	}
	cur.Status, cur.DueAt, cur.ClaimToken = StatusSending, now.Add(lease), token
	cur.Attempts++
	return *cur, true, nil
}

func (s *memStore) Finish(_ context.Context, m Message, status, reason, messageID string, _ time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur := s.msgs[mkey(m)]
	if cur == nil || cur.ClaimToken != m.ClaimToken {
		return errNotApplied
	}
	cur.Status, cur.ClaimToken, cur.DueAt = status, "", time.Time{}
	s.reasons[mkey(m)], s.messageIDs[mkey(m)] = reason, messageID
	return nil
}

func (s *memStore) Retry(_ context.Context, m Message, dueAt time.Time, reason string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur := s.msgs[mkey(m)]
	if cur == nil || cur.ClaimToken != m.ClaimToken {
		return errNotApplied
	}
	cur.Status, cur.ClaimToken, cur.DueAt = StatusPending, "", dueAt
	s.reasons[mkey(m)] = reason
	return nil
}

func (s *memStore) Drop(_ context.Context, m Message, status, reason string, _ time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur := s.msgs[mkey(m)]
	if cur == nil || cur.Status != StatusPending {
		return false, nil
	}
	cur.Status, cur.DueAt = status, time.Time{}
	s.reasons[mkey(m)] = reason
	return true, nil
}

func (s *memStore) ExpireLease(_ context.Context, m Message, now time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur := s.msgs[mkey(m)]
	if cur == nil || cur.Status != StatusSending || cur.DueAt.After(now) {
		return false, nil
	}
	cur.Status, cur.ClaimToken, cur.DueAt = StatusFailed, "", time.Time{}
	s.reasons[mkey(m)] = ReasonUnknownOutcome
	return true, nil
}

// users is a profile table keyed by user id.
type users struct {
	profiles map[string]map[string]dbtypes.AttributeValue
	err      error
}

func (u *users) GetItem(_ context.Context, in *dynamodb.GetItemInput, _ ...func(*dynamodb.Options)) (*dynamodb.GetItemOutput, error) {
	if u.err != nil {
		return nil, u.err
	}
	pk := in.Key["PK"].(*dbtypes.AttributeValueMemberS).Value
	return &dynamodb.GetItemOutput{Item: u.profiles[strings.TrimPrefix(pk, "USER#")]}, nil
}

func optedIn(email string) map[string]dbtypes.AttributeValue {
	p := map[string]dbtypes.AttributeValue{
		"email":         str(email),
		"name":          str("Asha"),
		"emailVerified": &dbtypes.AttributeValueMemberBOOL{Value: true},
	}
	for k, v := range marketingprefs.SignupAttributes(true, marketingprefs.SourceSignupEmail, t0) {
		p[k] = v
	}
	return p
}

type mailer struct {
	mu   sync.Mutex
	sent []notifier.Message
	errs []error // returned in turn; nil when exhausted
}

func (m *mailer) Send(_ context.Context, msg notifier.Message) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.errs) > 0 {
		err := m.errs[0]
		m.errs = m.errs[1:]
		if err != nil && !errors.Is(err, notifier.ErrThrottled) && !errors.Is(err, notifier.ErrRejected) {
			// An unknown outcome: SES may well have sent it.
			m.sent = append(m.sent, msg)
		}
		if err != nil {
			return "", err
		}
	}
	m.sent = append(m.sent, msg)
	return fmt.Sprintf("ses-%d", len(m.sent)), nil
}

type suppression struct {
	list map[string]bool
	err  error
}

func (s suppression) Suppressed(_ context.Context, email string) (bool, error) {
	return s.list[email], s.err
}

func welcomeTemplate(r Recipient) (Content, error) {
	return Content{
		Subject: "Welcome",
		Text:    "Hi " + r.Name + "\n\nUnsubscribe: " + r.UnsubscribeURL,
		HTML:    `<p>Hi</p><p><a href="` + r.UnsubscribeURL + `">Unsubscribe</a></p>`,
	}, nil
}

const testKey = "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"

func testSigner() *marketingprefs.Signer {
	s, err := marketingprefs.NewSigner(testKey)
	if err != nil {
		panic(err)
	}
	return s
}

type fixture struct {
	store   *memStore
	users   *users
	mail    *mailer
	metrics *bytes.Buffer
	w       *Worker
	now     time.Time
}

func newFixture(mode Mode) *fixture {
	f := &fixture{
		store:   newMemStore(),
		users:   &users{profiles: map[string]map[string]dbtypes.AttributeValue{}},
		mail:    &mailer{},
		metrics: &bytes.Buffer{},
		now:     t0,
	}
	f.w = &Worker{
		Store:           f.store,
		Users:           f.users,
		UsersTable:      "users",
		Mailer:          f.mail,
		Suppression:     suppression{},
		Templates:       Templates{TemplateKey("welcome", "day-0"): welcomeTemplate},
		Metrics:         NewMetrics(f.metrics, "welcome"),
		Mode:            mode,
		Unsubscribe:     testSigner(),
		UnsubscribePage: "https://indifferent.fun/unsubscribe",
		OneClick:        "https://api.indifferent.fun/unsubscribe",
		Now:             func() time.Time { return f.now },
		Sleep:           func(context.Context, time.Duration) {},
	}
	var n atomic.Int64
	f.w.NewToken = func() string { return fmt.Sprintf("tok-%d", n.Add(1)) }
	return f
}

func (f *fixture) schedule(userID string) {
	f.store.add(Message{UserID: userID, Campaign: "welcome", Step: "day-0", SendAt: t0})
}

func (f *fixture) run(t *testing.T) Summary {
	t.Helper()
	sum, err := f.w.Run(context.Background())
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	return sum
}

func (f *fixture) wantState(t *testing.T, userID, status, reason string) {
	t.Helper()
	m := f.store.get(userID, "welcome", "day-0")
	if m.Status != status {
		t.Errorf("%s: status %q, want %q", userID, m.Status, status)
	}
	if got := f.store.reasons[mkey(m)]; got != reason {
		t.Errorf("%s: reason %q, want %q", userID, got, reason)
	}
}

func TestWorker_OffSendsNothingAndReadsNothing(t *testing.T) {
	for _, mode := range []Mode{ModeOff, "", "LIVE!"} {
		f := newFixture(ParseMode(string(mode)))
		f.store.dueErr = errors.New("must not be read")
		f.users.profiles["u1"] = optedIn("a@example.com")
		f.schedule("u1")
		if sum := f.run(t); sum.Mode != ModeOff || sum.Sent != 0 {
			t.Errorf("mode %q: %+v", mode, sum)
		}
		if len(f.mail.sent) != 0 {
			t.Errorf("mode %q sent %d emails", mode, len(f.mail.sent))
		}
	}
}

func TestParseMode(t *testing.T) {
	for in, want := range map[string]Mode{"live": ModeLive, " Live ": ModeLive, "allowlist": ModeAllowlist, "off": ModeOff, "": ModeOff, "on": ModeOff} {
		if got := ParseMode(in); got != want {
			t.Errorf("ParseMode(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestWorker_SendsAnOptedInMessageWithUnsubscribeHeadersAndTags(t *testing.T) {
	f := newFixture(ModeLive)
	f.users.profiles["u1"] = optedIn("a@example.com")
	f.schedule("u1")
	if sum := f.run(t); sum.Sent != 1 || sum.Due != 1 {
		t.Fatalf("summary %+v", sum)
	}
	f.wantState(t, "u1", StatusSent, "")
	if len(f.mail.sent) != 1 {
		t.Fatalf("sent %d", len(f.mail.sent))
	}
	msg := f.mail.sent[0]
	token := testSigner().Token("u1")
	if msg.To != "a@example.com" || msg.Subject != "Welcome" || !strings.HasPrefix(msg.Text, "Hi Asha") {
		t.Errorf("message %+v", msg)
	}
	if !strings.Contains(msg.Text, "https://indifferent.fun/unsubscribe?t="+token) {
		t.Errorf("the body has no signed unsubscribe link: %q", msg.Text)
	}
	if id, err := testSigner().Verify(token); err != nil || id != "u1" {
		t.Errorf("token names %q (%v)", id, err)
	}
	wantHeaders := []notifier.Header{
		{Name: "List-Unsubscribe", Value: "<https://api.indifferent.fun/unsubscribe?t=" + token + ">"},
		{Name: "List-Unsubscribe-Post", Value: "List-Unsubscribe=One-Click"},
	}
	if fmt.Sprint(msg.Headers) != fmt.Sprint(wantHeaders) {
		t.Errorf("headers %v, want %v", msg.Headers, wantHeaders)
	}
	if msg.Tags["campaign"] != "welcome" || msg.Tags["step"] != "day-0" || msg.Tags["user"] != "u1" {
		t.Errorf("tags %v", msg.Tags)
	}
	if got := f.store.messageIDs["u1|welcome|day-0"]; got != "ses-1" {
		t.Errorf("message id %q", got)
	}
	if !strings.Contains(f.metrics.String(), `"Sent":1`) || !strings.Contains(f.metrics.String(), `"Campaign":"welcome"`) {
		t.Errorf("metrics: %s", f.metrics.String())
	}
	if strings.Contains(f.metrics.String(), "a@example.com") {
		t.Error("an address reached the metrics")
	}
}

func TestWorker_RunningAgainSendsNothingMore(t *testing.T) {
	f := newFixture(ModeLive)
	f.users.profiles["u1"] = optedIn("a@example.com")
	f.schedule("u1")
	f.run(t)
	f.now = t0.Add(time.Hour)
	if sum := f.run(t); sum.Due != 0 || sum.Sent != 0 {
		t.Errorf("second run %+v", sum)
	}
	if len(f.mail.sent) != 1 {
		t.Errorf("sent %d, want 1", len(f.mail.sent))
	}
}

func TestWorker_ChecksConsentAtSendTime(t *testing.T) {
	f := newFixture(ModeLive)
	legacy := map[string]dbtypes.AttributeValue{"email": str("old@example.com"), "emailVerified": &dbtypes.AttributeValueMemberBOOL{Value: true}}
	unsubscribed := optedIn("gone@example.com")
	unsubscribed[marketingprefs.AttrStatus] = str(marketingprefs.StatusUnsubscribed)
	notVerified := optedIn("new@example.com")
	notVerified["emailVerified"] = &dbtypes.AttributeValueMemberBOOL{Value: false}
	f.users.profiles = map[string]map[string]dbtypes.AttributeValue{
		"legacy":       legacy,
		"unsubscribed": unsubscribed,
		"unverified":   notVerified,
		"noemail":      {"name": str("N")},
	}
	for _, u := range []string{"legacy", "unsubscribed", "unverified", "noemail", "deleted"} {
		f.schedule(u)
	}
	if sum := f.run(t); sum.Skipped != 5 || sum.Sent != 0 {
		t.Errorf("summary %+v", sum)
	}
	if len(f.mail.sent) != 0 {
		t.Errorf("sent %d emails", len(f.mail.sent))
	}
	f.wantState(t, "legacy", StatusSkipped, ReasonNoConsent)
	f.wantState(t, "unsubscribed", StatusSkipped, ReasonNoConsent)
	f.wantState(t, "unverified", StatusSkipped, ReasonEmailNotVerified)
	f.wantState(t, "noemail", StatusSkipped, ReasonNoEmail)
	f.wantState(t, "deleted", StatusSkipped, ReasonNoProfile)
}

func TestWorker_AllowlistSendsOnlyToTestRecipients(t *testing.T) {
	f := newFixture(ModeAllowlist)
	f.w.Allowlist = ParseAllowlist(" Tester@Example.com ,")
	f.users.profiles["tester"] = optedIn("tester@example.com")
	f.users.profiles["real"] = optedIn("real@example.com")
	f.schedule("tester")
	f.schedule("real")
	f.run(t)
	if len(f.mail.sent) != 1 || f.mail.sent[0].To != "tester@example.com" {
		t.Errorf("sent %+v", f.mail.sent)
	}
	f.wantState(t, "tester", StatusSent, "")
	f.wantState(t, "real", StatusSkipped, ReasonNotAllowlisted)
}

func TestWorker_AllowlistStillNeedsConsent(t *testing.T) {
	f := newFixture(ModeAllowlist)
	f.w.Allowlist = ParseAllowlist("tester@example.com")
	p := optedIn("tester@example.com")
	p[marketingprefs.AttrConsent] = &dbtypes.AttributeValueMemberBOOL{Value: false}
	f.users.profiles["tester"] = p
	f.schedule("tester")
	f.run(t)
	if len(f.mail.sent) != 0 {
		t.Error("an allowlisted address without consent got email")
	}
	f.wantState(t, "tester", StatusSkipped, ReasonNoConsent)
}

func TestWorker_SkipsSuppressedAddresses(t *testing.T) {
	f := newFixture(ModeLive)
	f.w.Suppression = suppression{list: map[string]bool{"bounced@example.com": true}}
	f.users.profiles["u1"] = optedIn("bounced@example.com")
	f.schedule("u1")
	f.run(t)
	if len(f.mail.sent) != 0 {
		t.Error("sent to a suppressed address")
	}
	f.wantState(t, "u1", StatusSkipped, ReasonSuppressed)
}

func TestWorker_RefusesToSendWithoutAnUnsubscribeLink(t *testing.T) {
	cases := map[string]func(w *Worker){
		"no signer":       func(w *Worker) { w.Unsubscribe = nil },
		"no page":         func(w *Worker) { w.UnsubscribePage = "" },
		"plain http page": func(w *Worker) { w.UnsubscribePage = "http://indifferent.fun/unsubscribe" },
		"one-click header break": func(w *Worker) {
			w.OneClick = "https://api.indifferent.fun/u\r\nBcc: x@example.com"
		},
		"one-click with a query": func(w *Worker) { w.OneClick = "https://api.indifferent.fun/u?x=1" },
		"template leaves it out of the text": func(w *Worker) {
			w.Templates[TemplateKey("welcome", "day-0")] = func(r Recipient) (Content, error) {
				return Content{Subject: "S", Text: "no link", HTML: `<a href="` + r.UnsubscribeURL + `">u</a>`}, nil
			}
		},
		"template leaves it out of the HTML": func(w *Worker) {
			w.Templates[TemplateKey("welcome", "day-0")] = func(r Recipient) (Content, error) {
				return Content{Subject: "S", Text: r.UnsubscribeURL, HTML: "<p>no link</p>"}, nil
			}
		},
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFixture(ModeLive)
			change(f.w)
			f.users.profiles["u1"] = optedIn("a@example.com")
			f.schedule("u1")
			f.run(t)
			if len(f.mail.sent) != 0 {
				t.Error("sent without a valid unsubscribe link")
			}
			f.wantState(t, "u1", StatusFailed, ReasonNoUnsubscribe)
		})
	}
}

func TestWorker_FailsAStepWithNoTemplate(t *testing.T) {
	f := newFixture(ModeLive)
	f.w.Templates = Templates{}
	f.users.profiles["u1"] = optedIn("a@example.com")
	f.schedule("u1")
	f.run(t)
	f.wantState(t, "u1", StatusFailed, ReasonNoTemplate)
	if len(f.mail.sent) != 0 {
		t.Error("sent with no template")
	}
}

func TestWorker_FailsWhenTheTemplateFails(t *testing.T) {
	f := newFixture(ModeLive)
	f.w.Templates[TemplateKey("welcome", "day-0")] = func(Recipient) (Content, error) { return Content{}, errors.New("bad") }
	f.users.profiles["u1"] = optedIn("a@example.com")
	f.schedule("u1")
	f.run(t)
	f.wantState(t, "u1", StatusFailed, ReasonRenderFailed)
}

func TestWorker_RetriesAThrottleWithBackoffThenSends(t *testing.T) {
	f := newFixture(ModeLive)
	f.mail.errs = []error{fmt.Errorf("%w: slow down", notifier.ErrThrottled)}
	f.users.profiles["u1"] = optedIn("a@example.com")
	f.schedule("u1")

	if sum := f.run(t); sum.Retried != 1 || sum.Sent != 0 {
		t.Fatalf("first run %+v", sum)
	}
	m := f.store.get("u1", "welcome", "day-0")
	if m.Status != StatusPending || !m.DueAt.Equal(t0.Add(2*time.Minute)) || m.Attempts != 1 {
		t.Fatalf("after a throttle: %+v", m)
	}

	f.now = t0.Add(time.Minute) // not due yet
	if sum := f.run(t); sum.Due != 0 {
		t.Errorf("retried before the backoff: %+v", sum)
	}
	f.now = t0.Add(2 * time.Minute)
	if sum := f.run(t); sum.Sent != 1 {
		t.Errorf("retry run %+v", sum)
	}
	if len(f.mail.sent) != 1 {
		t.Errorf("sent %d, want 1", len(f.mail.sent))
	}
}

func TestWorker_GivesUpAfterMaxAttempts(t *testing.T) {
	f := newFixture(ModeLive)
	f.w.MaxAttempts = 3
	throttled := fmt.Errorf("%w: slow down", notifier.ErrThrottled)
	f.mail.errs = []error{throttled, throttled, throttled, throttled}
	f.users.profiles["u1"] = optedIn("a@example.com")
	f.schedule("u1")
	for i := 0; i < 5; i++ {
		f.run(t)
		f.now = f.now.Add(time.Hour)
	}
	f.wantState(t, "u1", StatusFailed, ReasonOutOfAttempts)
	if m := f.store.get("u1", "welcome", "day-0"); m.Attempts != 3 {
		t.Errorf("attempts %d, want 3", m.Attempts)
	}
	if len(f.mail.errs) != 1 {
		t.Errorf("SES called %d times, want 3", 4-len(f.mail.errs))
	}
}

func TestWorker_DoesNotRetryAPermanentRejection(t *testing.T) {
	f := newFixture(ModeLive)
	f.mail.errs = []error{fmt.Errorf("%w: bad address", notifier.ErrRejected)}
	f.users.profiles["u1"] = optedIn("a@example.com")
	f.schedule("u1")
	f.run(t)
	f.now = t0.Add(time.Hour)
	f.run(t)
	f.wantState(t, "u1", StatusFailed, ReasonRejected)
	if len(f.mail.errs) != 0 || len(f.mail.sent) != 0 {
		t.Errorf("errs left %d sent %d", len(f.mail.errs), len(f.mail.sent))
	}
}

func TestWorker_NeverResendsAnUnknownOutcome(t *testing.T) {
	f := newFixture(ModeLive)
	f.mail.errs = []error{errors.New("connection reset")}
	f.users.profiles["u1"] = optedIn("a@example.com")
	f.schedule("u1")
	f.run(t)
	f.now = t0.Add(time.Hour)
	f.run(t)
	f.wantState(t, "u1", StatusFailed, ReasonUnknownOutcome)
	if len(f.mail.sent) != 1 {
		t.Errorf("SES saw %d sends, want 1", len(f.mail.sent))
	}
}

func TestWorker_RetriesWhenALookupFails(t *testing.T) {
	f := newFixture(ModeLive)
	f.users.profiles["u1"] = optedIn("a@example.com")
	f.users.err = errors.New("throttled read")
	f.schedule("u1")
	if sum := f.run(t); sum.Retried != 1 {
		t.Fatalf("profile failure: %+v", sum)
	}
	f.users.err = nil
	f.w.Suppression = suppression{err: errors.New("ses down")}
	f.now = t0.Add(2 * time.Minute)
	if sum := f.run(t); sum.Retried != 1 {
		t.Fatalf("suppression failure: %+v", sum)
	}
	f.w.Suppression = suppression{}
	f.now = t0.Add(10 * time.Minute)
	if sum := f.run(t); sum.Sent != 1 {
		t.Fatalf("recovery: %+v", sum)
	}
}

func TestWorker_SkipsAMessageThatWaitedTooLong(t *testing.T) {
	f := newFixture(ModeLive)
	f.users.profiles["u1"] = optedIn("a@example.com")
	f.schedule("u1")
	f.now = t0.Add(DefaultMaxLateness + time.Minute)
	f.run(t)
	f.wantState(t, "u1", StatusSkipped, ReasonTooLate)
	if len(f.mail.sent) != 0 {
		t.Error("sent a stale message")
	}
}

func TestWorker_FailsAClaimWhoseRunDied(t *testing.T) {
	f := newFixture(ModeLive)
	f.users.profiles["u1"] = optedIn("a@example.com")
	f.store.add(Message{UserID: "u1", Campaign: "welcome", Step: "day-0", SendAt: t0, Status: StatusSending,
		DueAt: t0.Add(DefaultLease), ClaimToken: "dead-run", Attempts: 1})

	f.now = t0.Add(time.Minute) // lease still running
	if sum := f.run(t); sum.Due != 0 {
		t.Fatalf("touched a live claim: %+v", sum)
	}
	f.now = t0.Add(DefaultLease)
	if sum := f.run(t); sum.Failed != 1 {
		t.Fatalf("summary %+v", sum)
	}
	f.wantState(t, "u1", StatusFailed, ReasonUnknownOutcome)
	if len(f.mail.sent) != 0 {
		t.Error("resent a message whose outcome is unknown")
	}
}

func TestWorker_StopsBeforeTheDeadline(t *testing.T) {
	f := newFixture(ModeLive)
	f.users.profiles["u1"] = optedIn("a@example.com")
	f.schedule("u1")
	ctx, cancel := context.WithTimeout(context.Background(), stopBefore/2)
	defer cancel()
	sum, err := f.w.Run(ctx)
	if err != nil || !sum.Stopped || sum.Sent != 0 {
		t.Errorf("summary %+v err %v", sum, err)
	}
	if m := f.store.get("u1", "welcome", "day-0"); m.Status != StatusPending {
		t.Errorf("status %q, want it left pending", m.Status)
	}
}

func TestWorker_ReportsAnUnreadableQueue(t *testing.T) {
	f := newFixture(ModeLive)
	f.store.dueErr = errors.New("index unavailable")
	if _, err := f.w.Run(context.Background()); err == nil {
		t.Error("want an error, so the Lambda's Errors alarm sees it")
	}
}

func TestWorker_TwoConcurrentRunsSendEachMessageOnce(t *testing.T) {
	f := newFixture(ModeLive)
	for i := 0; i < 40; i++ {
		u := fmt.Sprintf("u%d", i)
		f.users.profiles[u] = optedIn(u + "@example.com")
		f.schedule(u)
	}
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := f.w.Run(context.Background()); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	seen := map[string]int{}
	for _, m := range f.mail.sent {
		seen[m.To]++
	}
	if len(seen) != 40 {
		t.Errorf("%d distinct recipients, want 40", len(seen))
	}
	for to, n := range seen {
		if n != 1 {
			t.Errorf("%s got %d copies", to, n)
		}
	}
}

func TestBackoff(t *testing.T) {
	want := []time.Duration{2 * time.Minute, 2 * time.Minute, 4 * time.Minute, 8 * time.Minute, 16 * time.Minute, 32 * time.Minute, time.Hour, time.Hour}
	for n, w := range want {
		if got := Backoff(n); got != w {
			t.Errorf("Backoff(%d) = %v, want %v", n, got, w)
		}
	}
}

func TestMetrics_UnknownValuesBecomeOther(t *testing.T) {
	var buf bytes.Buffer
	m := NewMetrics(&buf, "welcome")
	m.Sent("made-up")
	m.Failed("some new reason")
	if strings.Count(buf.String(), `"other"`) != 2 {
		t.Errorf("metrics: %s", buf.String())
	}
	var none *Metrics
	none.Sent("welcome") // a nil Metrics records nothing and does not panic
}

type moreTemplates struct {
	t   Template
	ok  bool
	err error
}

func (m moreTemplates) Template(context.Context, string, string) (Template, bool, error) {
	return m.t, m.ok, m.err
}

func TestWorker_AsksMoreForAStepWithoutATemplate(t *testing.T) {
	f := newFixture(ModeLive)
	f.w.Templates = Templates{}
	f.w.More = moreTemplates{t: welcomeTemplate, ok: true}
	f.users.profiles["u1"] = optedIn("a@example.com")
	f.schedule("u1")
	if sum := f.run(t); sum.Sent != 1 {
		t.Errorf("summary %+v", sum)
	}
}

func TestWorker_RetriesWhenMoreCannotBeRead(t *testing.T) {
	f := newFixture(ModeLive)
	f.w.Templates = Templates{}
	f.w.More = moreTemplates{err: errors.New("table busy")}
	f.users.profiles["u1"] = optedIn("a@example.com")
	f.schedule("u1")
	if sum := f.run(t); sum.Retried != 1 || len(f.mail.sent) != 0 {
		t.Errorf("summary %+v", sum)
	}
	f.w.More = moreTemplates{ok: false}
	f.now = t0.Add(5 * time.Minute)
	f.run(t)
	f.wantState(t, "u1", StatusFailed, ReasonNoTemplate)
}

func TestWorker_TellsOnDoneEveryFinalOutcome(t *testing.T) {
	f := newFixture(ModeLive)
	var mu sync.Mutex
	got := map[string]string{}
	f.w.OnDone = func(_ context.Context, m Message, status, reason string) {
		mu.Lock()
		defer mu.Unlock()
		got[m.UserID] = status + "/" + reason
	}
	f.users.profiles["sent"] = optedIn("s@example.com")
	f.users.profiles["skipped"] = map[string]dbtypes.AttributeValue{"email": str("k@example.com")}
	f.schedule("sent")
	f.schedule("skipped")
	f.store.add(Message{UserID: "late", Campaign: "welcome", Step: "day-0", SendAt: t0.Add(-3 * 24 * time.Hour)})
	f.store.add(Message{UserID: "dead", Campaign: "welcome", Step: "day-0", SendAt: t0, Status: StatusSending,
		DueAt: t0.Add(-time.Minute), ClaimToken: "x", Attempts: 1})
	f.run(t)
	want := map[string]string{
		"sent": "sent/", "skipped": "skipped/" + ReasonNoConsent,
		"late": "skipped/" + ReasonTooLate, "dead": "failed/" + ReasonUnknownOutcome,
	}
	for u, w := range want {
		if got[u] != w {
			t.Errorf("%s: %q, want %q", u, got[u], w)
		}
	}
}

func TestMessageTags_LeaveOutAUserIDSESWouldRefuse(t *testing.T) {
	if got := messageTags(Message{UserID: "0f8fad5b-d9cb-469f", Campaign: "welcome", Step: "day-0"}); got["user"] != "0f8fad5b-d9cb-469f" {
		t.Errorf("%v", got)
	}
	if got := messageTags(Message{UserID: "a b/c", Campaign: "welcome", Step: "day-0"}); len(got) != 2 {
		t.Errorf("%v", got)
	}
}
