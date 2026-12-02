package campaign

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	dbtypes "github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"github.com/rahul/indifferent/backend/internal/marketingprefs"
	"github.com/rahul/indifferent/backend/internal/notifier"
	"github.com/rahul/indifferent/backend/internal/notifyprefs"
)

// Mode says who may receive promotional email.
type Mode string

const (
	// ModeOff sends nothing. Scheduled messages wait, and any that wait past
	// MaxLateness are skipped as too late once sending starts. The default.
	ModeOff Mode = "off"
	// ModeAllowlist sends only to the test recipients; everyone else's message
	// is skipped (not_allowlisted).
	ModeAllowlist Mode = "allowlist"
	// ModeLive sends to everyone who may receive it.
	ModeLive Mode = "live"
)

// ParseMode reads a mode setting. Anything but "allowlist" or "live" is off,
// so a typo can only ever send less.
func ParseMode(s string) Mode {
	switch Mode(strings.ToLower(strings.TrimSpace(s))) {
	case ModeAllowlist:
		return ModeAllowlist
	case ModeLive:
		return ModeLive
	}
	return ModeOff
}

// ParseAllowlist reads a comma-separated list of addresses.
func ParseAllowlist(s string) map[string]bool {
	out := map[string]bool{}
	for _, a := range strings.Split(s, ",") {
		if a = strings.ToLower(strings.TrimSpace(a)); a != "" {
			out[a] = true
		}
	}
	return out
}

// Recipient is what a template may use. It has no address: templates make
// content, and the worker alone decides where it goes.
type Recipient struct {
	UserID string
	Name   string
	// UnsubscribeURL is this person's signed unsubscribe link, made by the
	// worker. The template must show it in both the text and the HTML part;
	// content without it is never sent (no_unsubscribe).
	UnsubscribeURL string
}

// Content is one rendered email.
type Content struct {
	Subject string
	Text    string
	HTML    string
}

// Template renders one step of one campaign for one person.
type Template func(r Recipient) (Content, error)

// Templates holds the template of each step, keyed by TemplateKey.
type Templates map[string]Template

// TemplateKey is the Templates key of a campaign step.
func TemplateKey(campaign, step string) string { return campaign + "/" + step }

// TemplateSource finds the template of a step that is not in Templates: the
// steps of campaigns made at run time, such as one release announcement. ok is
// false when there is none (the message then fails as no_template); an error
// is a failed lookup, retried later.
type TemplateSource interface {
	Template(ctx context.Context, campaign, step string) (t Template, ok bool, err error)
}

// Campaigns lists the campaign names that have at least one template.
func (t Templates) Campaigns() []string {
	seen := map[string]bool{}
	var out []string
	for k := range t {
		c, _, _ := strings.Cut(k, "/")
		if !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	return out
}

// SuppressionChecker reports whether an address is on the SES suppression list
// (it bounced hard or someone complained).
type SuppressionChecker interface {
	Suppressed(ctx context.Context, email string) (bool, error)
}

// MessageStore is what the worker needs from the message store. *Store is the
// DynamoDB implementation; the methods are documented there.
type MessageStore interface {
	Due(ctx context.Context, now time.Time, limit int) ([]Message, error)
	Claim(ctx context.Context, m Message, now time.Time, lease time.Duration, token string) (Message, bool, error)
	Finish(ctx context.Context, m Message, status, reason, messageID string, now time.Time) error
	Retry(ctx context.Context, m Message, dueAt time.Time, reason string) error
	Drop(ctx context.Context, m Message, status, reason string, now time.Time) (bool, error)
	ExpireLease(ctx context.Context, m Message, now time.Time) (bool, error)
}

// UsersAPI reads user profiles.
type UsersAPI interface {
	GetItem(ctx context.Context, params *dynamodb.GetItemInput, optFns ...func(*dynamodb.Options)) (*dynamodb.GetItemOutput, error)
}

// Defaults for the Worker's limits.
const (
	DefaultBatch        = 200
	DefaultLease        = 10 * time.Minute
	DefaultMaxAttempts  = 5
	DefaultMaxLateness  = 48 * time.Hour
	DefaultSendInterval = 200 * time.Millisecond
	// firstBackoff doubles per attempt: 2, 4, 8, 16 minutes, never over maxBackoff.
	firstBackoff = 2 * time.Minute
	maxBackoff   = time.Hour
	// stopBefore is how long before the Lambda deadline the worker stops
	// starting sends, so that it can record the last one.
	stopBefore = 30 * time.Second
)

// Worker sends the messages that are due. One run is one Lambda invocation on
// a schedule; see the package comment for the guarantees.
type Worker struct {
	Store       MessageStore
	Users       UsersAPI
	UsersTable  string
	Mailer      notifier.Mailer
	Suppression SuppressionChecker
	Templates   Templates
	// More is asked for a template Templates does not have. Nil: none.
	More    TemplateSource
	Metrics *Metrics
	// OnDone is told each message's final outcome (sent, failed, skipped), for
	// summaries such as a release's delivery counts. Nil: nobody is told.
	OnDone func(ctx context.Context, m Message, status, reason string)

	Mode      Mode
	Allowlist map[string]bool

	// Unsubscribe signs the links. UnsubscribePage is the page the link in the
	// email opens (https://indifferent.fun/unsubscribe); OneClick is the API
	// address mail clients POST to (RFC 8058), sent as List-Unsubscribe. Without
	// all three nothing is sent (no_unsubscribe).
	Unsubscribe     *marketingprefs.Signer
	UnsubscribePage string
	OneClick        string

	// Zero values mean the defaults above.
	Batch        int
	Lease        time.Duration
	MaxAttempts  int
	MaxLateness  time.Duration
	SendInterval time.Duration

	// For tests.
	Now      func() time.Time
	NewToken func() string
	Sleep    func(ctx context.Context, d time.Duration)
}

// Summary counts what one run did.
type Summary struct {
	Mode    Mode `json:"mode"`
	Due     int  `json:"due"`
	Sent    int  `json:"sent"`
	Failed  int  `json:"failed"`
	Skipped int  `json:"skipped"`
	Retried int  `json:"retried"`
	// Stopped is true when the run ended early to stay inside its deadline.
	Stopped bool `json:"stopped,omitempty"`
}

// Run sends what is due. It returns an error only when it could not read what
// is due; a problem with one message is recorded on that message.
func (w *Worker) Run(ctx context.Context) (Summary, error) {
	sum := Summary{Mode: w.Mode}
	if w.Mode != ModeAllowlist && w.Mode != ModeLive {
		log.Printf("campaign run mode=off: nothing sent")
		sum.Mode = ModeOff
		return sum, nil
	}
	due, err := w.Store.Due(ctx, w.now(), w.batch())
	if err != nil {
		return sum, err
	}
	sum.Due = len(due)
	for _, m := range due {
		if w.outOfTime(ctx) {
			sum.Stopped = true
			break
		}
		w.process(ctx, m, &sum)
	}
	log.Printf("campaign run mode=%s due=%d sent=%d failed=%d skipped=%d retried=%d stopped=%v",
		sum.Mode, sum.Due, sum.Sent, sum.Failed, sum.Skipped, sum.Retried, sum.Stopped)
	return sum, nil
}

func (w *Worker) process(ctx context.Context, m Message, sum *Summary) {
	now := w.now()
	switch m.Status {
	case StatusSending:
		// Claimed by a run that never recorded a result.
		ok, err := w.Store.ExpireLease(ctx, m, now)
		if err != nil {
			log.Printf("campaign expire_failed %s err=%v", m, err)
			return
		}
		if ok {
			w.failed(m, ReasonUnknownOutcome, sum)
			w.done(ctx, m, StatusFailed, ReasonUnknownOutcome)
		}
		return
	case StatusPending:
	default:
		return // the index lags; the message has finished
	}

	if now.Sub(m.SendAt) > w.maxLateness() {
		// A welcome email two days late reads wrong; drop it.
		w.drop(ctx, m, StatusSkipped, ReasonTooLate, now, sum)
		return
	}
	if m.Attempts >= w.maxAttempts() {
		w.drop(ctx, m, StatusFailed, ReasonOutOfAttempts, now, sum)
		return
	}
	claimed, ok, err := w.Store.Claim(ctx, m, now, w.lease(), w.newToken())
	if err != nil {
		log.Printf("campaign claim_failed %s err=%v", m, err)
		return
	}
	if !ok {
		return // another run has it, or it changed
	}
	w.deliver(ctx, claimed, sum)
}

func (w *Worker) deliver(ctx context.Context, m Message, sum *Summary) {
	profile, err := w.profile(ctx, m.UserID)
	if err != nil {
		log.Printf("campaign profile_lookup_failed %s err=%v", m, err)
		w.retry(ctx, m, ReasonLookupFailed, sum)
		return
	}
	if profile == nil {
		w.finish(ctx, m, StatusSkipped, ReasonNoProfile, "", sum)
		return
	}
	email := strings.TrimSpace(notifyprefs.Email(profile))
	switch {
	case email == "":
		w.finish(ctx, m, StatusSkipped, ReasonNoEmail, "", sum)
		return
	case !marketingprefs.MaySend(profile):
		// Checked here, at send time, so an unsubscribe after scheduling wins.
		w.finish(ctx, m, StatusSkipped, ReasonNoConsent, "", sum)
		return
	case !notifyprefs.EmailVerified(profile):
		w.finish(ctx, m, StatusSkipped, ReasonEmailNotVerified, "", sum)
		return
	case w.Mode != ModeLive && !w.Allowlist[strings.ToLower(email)]:
		w.finish(ctx, m, StatusSkipped, ReasonNotAllowlisted, "", sum)
		return
	}
	suppressed, err := w.Suppression.Suppressed(ctx, email)
	if err != nil {
		log.Printf("campaign suppression_lookup_failed %s err=%v", m, err)
		w.retry(ctx, m, ReasonLookupFailed, sum)
		return
	}
	if suppressed {
		w.finish(ctx, m, StatusSkipped, ReasonSuppressed, "", sum)
		return
	}

	tmpl := w.Templates[TemplateKey(m.Campaign, m.Step)]
	if tmpl == nil && w.More != nil {
		t, found, err := w.More.Template(ctx, m.Campaign, m.Step)
		if err != nil {
			log.Printf("campaign template_lookup_failed %s err=%v", m, err)
			w.retry(ctx, m, ReasonLookupFailed, sum)
			return
		}
		if found {
			tmpl = t
		}
	}
	if tmpl == nil {
		w.finish(ctx, m, StatusFailed, ReasonNoTemplate, "", sum)
		return
	}
	pageURL, oneClickURL, ok := w.unsubscribeLinks(m.UserID)
	if !ok {
		w.finish(ctx, m, StatusFailed, ReasonNoUnsubscribe, "", sum)
		return
	}
	content, err := tmpl(Recipient{UserID: m.UserID, Name: strAttr(profile, "name"), UnsubscribeURL: pageURL})
	if err != nil {
		log.Printf("campaign render_failed %s err=%v", m, err)
		w.finish(ctx, m, StatusFailed, ReasonRenderFailed, "", sum)
		return
	}
	if !strings.Contains(content.Text, pageURL) || !strings.Contains(content.HTML, pageURL) {
		// Every promotional email shows how to stop them, in both parts.
		w.finish(ctx, m, StatusFailed, ReasonNoUnsubscribe, "", sum)
		return
	}

	messageID, err := w.Mailer.Send(ctx, notifier.Message{
		To:      email,
		Subject: content.Subject,
		Text:    content.Text,
		HTML:    content.HTML,
		Headers: []notifier.Header{
			{Name: "List-Unsubscribe", Value: "<" + oneClickURL + ">"},
			// RFC 8058 one-click unsubscribe, which Gmail and Yahoo require of bulk senders.
			{Name: "List-Unsubscribe-Post", Value: "List-Unsubscribe=One-Click"},
		},
		Tags: messageTags(m),
	})
	w.pace(ctx)
	switch {
	case err == nil:
		w.finish(ctx, m, StatusSent, "", messageID, sum)
	case errors.Is(err, notifier.ErrThrottled):
		log.Printf("campaign result=throttled %s attempt=%d err=%v", m, m.Attempts, err)
		w.retry(ctx, m, ReasonThrottled, sum)
	case errors.Is(err, notifier.ErrRejected):
		// Permanent: retrying will not help.
		log.Printf("campaign result=rejected %s err=%v", m, err)
		w.finish(ctx, m, StatusFailed, ReasonRejected, "", sum)
	default:
		// SES may have accepted it (a timeout, a dropped connection). Never
		// risk a second copy.
		log.Printf("campaign result=unknown %s err=%v", m, err)
		w.finish(ctx, m, StatusFailed, ReasonUnknownOutcome, "", sum)
	}
}

// retry hands a claimed message back to wait, or fails it when it has used
// every attempt. Only for cases where nothing was sent.
func (w *Worker) retry(ctx context.Context, m Message, reason string, sum *Summary) {
	if m.Attempts >= w.maxAttempts() {
		log.Printf("campaign out_of_attempts %s last=%s", m, reason)
		w.finish(ctx, m, StatusFailed, ReasonOutOfAttempts, "", sum)
		return
	}
	if err := w.Store.Retry(ctx, m, w.now().Add(Backoff(m.Attempts)), reason); err != nil {
		// The lease runs out and the next run fails it as unknown_outcome:
		// safe, since nothing was sent, if not ideal.
		log.Printf("campaign retry_record_failed %s err=%v", m, err)
		return
	}
	sum.Retried++
	w.Metrics.Retried(reason)
}

func (w *Worker) finish(ctx context.Context, m Message, status, reason, messageID string, sum *Summary) {
	if err := w.Store.Finish(ctx, m, status, reason, messageID, w.now()); err != nil {
		// For a sent email, the lease runs out and the next run marks it
		// unknown_outcome. It is not sent again.
		log.Printf("campaign record_failed %s status=%s reason=%s messageId=%s err=%v", m, status, reason, messageID, err)
	}
	w.done(ctx, m, status, reason)
	switch status {
	case StatusSent:
		sum.Sent++
		w.Metrics.Sent(m.Campaign)
		log.Printf("campaign result=sent %s messageId=%s", m, messageID)
	case StatusFailed:
		w.failed(m, reason, sum)
	case StatusSkipped:
		sum.Skipped++
		w.Metrics.Skipped(reason)
		log.Printf("campaign result=skipped %s reason=%s", m, reason)
	}
}

func (w *Worker) failed(m Message, reason string, sum *Summary) {
	sum.Failed++
	w.Metrics.Failed(reason)
	log.Printf("campaign result=failed %s reason=%s", m, reason)
}

func (w *Worker) drop(ctx context.Context, m Message, status, reason string, now time.Time, sum *Summary) {
	ok, err := w.Store.Drop(ctx, m, status, reason, now)
	if err != nil {
		log.Printf("campaign drop_failed %s err=%v", m, err)
		return
	}
	if !ok {
		return
	}
	w.done(ctx, m, status, reason)
	if status == StatusFailed {
		w.failed(m, reason, sum)
		return
	}
	sum.Skipped++
	w.Metrics.Skipped(reason)
	log.Printf("campaign result=skipped %s reason=%s", m, reason)
}

func (w *Worker) done(ctx context.Context, m Message, status, reason string) {
	if w.OnDone != nil {
		w.OnDone(ctx, m, status, reason)
	}
}

func (w *Worker) profile(ctx context.Context, userID string) (map[string]dbtypes.AttributeValue, error) {
	res, err := w.Users.GetItem(ctx, &dynamodb.GetItemInput{
		TableName: aws.String(w.UsersTable),
		Key: map[string]dbtypes.AttributeValue{
			"PK": str("USER#" + userID),
			"SK": str("PROFILE"),
		},
		ConsistentRead: aws.Bool(true),
	})
	if err != nil {
		return nil, err
	}
	return res.Item, nil
}

// Backoff is the wait before attempt n+1, after n attempts: 2, 4, 8, 16
// minutes, at most an hour.
func Backoff(attempts int) time.Duration {
	d := firstBackoff
	for i := 1; i < attempts && d < maxBackoff; i++ {
		d *= 2
	}
	return min(d, maxBackoff)
}

// tagValue is what SES allows in a message tag value.
var tagValue = regexp.MustCompile(`^[A-Za-z0-9_-]{1,256}$`)

// messageTags are the SES tags of a promotional email. They come back with
// SES events: campaign counts bounces and complaints by campaign in
// CloudWatch, and user lets a complaint unsubscribe the right account without
// looking the address up (see the feedback package). A user id that is not a
// valid tag value is left out; the address lookup covers that case.
func messageTags(m Message) map[string]string {
	tags := map[string]string{"campaign": m.Campaign, "step": m.Step}
	if tagValue.MatchString(m.UserID) {
		tags["user"] = m.UserID
	}
	return tags
}

// unsubscribeLinks returns the page link for the email body and the one-click
// address for the List-Unsubscribe header, both carrying the person's signed
// token, or false when the worker cannot make them.
func (w *Worker) unsubscribeLinks(userID string) (page, oneClick string, ok bool) {
	if w.Unsubscribe == nil || !validBaseURL(w.UnsubscribePage) || !validBaseURL(w.OneClick) {
		return "", "", false
	}
	q := "?t=" + url.QueryEscape(w.Unsubscribe.Token(userID))
	return w.UnsubscribePage + q, w.OneClick + q, true
}

// validBaseURL accepts an https URL with no query, fragment or characters that
// could break out of a header.
func validBaseURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && u.Scheme == "https" && u.Host != "" && u.RawQuery == "" && u.Fragment == "" &&
		!strings.ContainsAny(s, "<> \r\n\t\"")
}

func (w *Worker) outOfTime(ctx context.Context) bool {
	if ctx.Err() != nil {
		return true
	}
	deadline, ok := ctx.Deadline()
	return ok && time.Until(deadline) < stopBefore
}

func (w *Worker) pace(ctx context.Context) {
	d := w.SendInterval
	if d == 0 {
		d = DefaultSendInterval
	}
	if d < 0 {
		return
	}
	if w.Sleep != nil {
		w.Sleep(ctx, d)
		return
	}
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

func (w *Worker) now() time.Time {
	if w.Now != nil {
		return w.Now()
	}
	return time.Now()
}

func (w *Worker) newToken() string {
	if w.NewToken != nil {
		return w.NewToken()
	}
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		// crypto/rand does not fail on Linux; a clock value still identifies the run.
		return fmt.Sprintf("t%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

func (w *Worker) batch() int {
	if w.Batch > 0 {
		return w.Batch
	}
	return DefaultBatch
}

func (w *Worker) lease() time.Duration {
	if w.Lease > 0 {
		return w.Lease
	}
	return DefaultLease
}

func (w *Worker) maxAttempts() int {
	if w.MaxAttempts > 0 {
		return w.MaxAttempts
	}
	return DefaultMaxAttempts
}

func (w *Worker) maxLateness() time.Duration {
	if w.MaxLateness > 0 {
		return w.MaxLateness
	}
	return DefaultMaxLateness
}
