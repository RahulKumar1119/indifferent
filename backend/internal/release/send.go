package release

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	dbtypes "github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"github.com/rahul/indifferent/backend/internal/campaign"
	"github.com/rahul/indifferent/backend/internal/campaign/emaillayout"
	"github.com/rahul/indifferent/backend/internal/marketingprefs"
)

// EmailFor is the email of an announcement. It is plain text throughout; the
// layout escapes it. No link goes to GitHub: the repository is private.
func EmailFor(a Announcement, base string) emaillayout.Email {
	base = strings.TrimRight(base, "/")
	items := make([]emaillayout.Item, 0, len(a.Content.Highlights))
	for _, h := range a.Content.Highlights {
		items = append(items, emaillayout.Item{Title: h.Title, Text: h.Text})
	}
	e := emaillayout.Email{
		Subject:   "New at Indifferent: " + a.Content.Title,
		Preheader: truncate(a.Content.Summary, 110),
		Heading:   a.Content.Title,
		Items:     items,
		CTALabel:  "Read the release notes",
		CTAURL:    base + "/whats-new/" + url.PathEscape(a.Version),
	}
	if a.Content.Summary != "" {
		e.Intro = []string{a.Content.Summary}
	}
	when := a.PublishedAt.UTC().Format("2 January 2006")
	e.Outro = []string{fmt.Sprintf("Version %s, released %s.", strings.TrimPrefix(a.Version, "v"), when)}
	return e
}

// Render renders an announcement for one person: the email and the admin
// preview are the same.
func Render(a Announcement, r campaign.Recipient, base string) (campaign.Content, error) {
	return emaillayout.Render(EmailFor(a, base), r, base)
}

// Templates gives the worker the template of each release step. Only an
// announcement that is sending or sent has one: its content no longer
// changes, so it is kept once read.
type Templates struct {
	Store *Store
	Base  string

	mu    sync.Mutex
	cache map[string]Announcement
}

// Template implements campaign.TemplateSource.
func (t *Templates) Template(ctx context.Context, campaignName, step string) (campaign.Template, bool, error) {
	if campaignName != Campaign {
		return nil, false, nil
	}
	id, ok := ReleaseIDFromStep(step)
	if !ok {
		return nil, false, nil
	}
	t.mu.Lock()
	a, cached := t.cache[id]
	t.mu.Unlock()
	if !cached {
		got, err := t.Store.Get(ctx, id)
		if errors.Is(err, ErrNotFound) {
			return nil, false, nil
		}
		if err != nil {
			return nil, false, err
		}
		if got.Status != StatusSending && got.Status != StatusSent {
			// Never send what was not approved and sent by an admin.
			return nil, false, nil
		}
		a = got
		t.mu.Lock()
		if t.cache == nil {
			t.cache = map[string]Announcement{}
		}
		t.cache[id] = a
		t.mu.Unlock()
	}
	return func(r campaign.Recipient) (campaign.Content, error) { return Render(a, r, t.Base) }, true, nil
}

// Counter returns the worker's OnDone hook that keeps each announcement's
// delivery counts. A failure to count is logged and changes nothing else.
func Counter(st *Store) func(ctx context.Context, m campaign.Message, status, reason string) {
	return func(ctx context.Context, m campaign.Message, status, _ string) {
		if m.Campaign != Campaign {
			return
		}
		id, ok := ReleaseIDFromStep(m.Step)
		if !ok {
			return
		}
		field := map[string]string{campaign.StatusSent: "sent", campaign.StatusFailed: "failed", campaign.StatusSkipped: "skipped"}[status]
		if field == "" {
			return
		}
		if err := st.Count(ctx, id, field); err != nil {
			log.Printf("release count_failed release=%s field=%s err=%v", id, field, err)
		}
	}
}

// UsersScanAPI reads the users table page by page.
type UsersScanAPI interface {
	Scan(ctx context.Context, params *dynamodb.ScanInput, optFns ...func(*dynamodb.Options)) (*dynamodb.ScanOutput, error)
}

// Expander schedules one email per opted-in person for each announcement an
// admin asked to send. It reads the users table a page at a time and records
// where it stopped, so a large audience takes several runs and a crash
// resumes where it was. A person scheduled twice (a page read again after a
// crash) still gets one email: the message key is per person and release.
type Expander struct {
	Releases   *Store
	Messages   *campaign.Store
	Users      UsersScanAPI
	UsersTable string
	Metrics    *campaign.Metrics
	// Budget is how long one run may spend; zero means a minute.
	Budget time.Duration
	// PageSize is the users read per page; zero means 200.
	PageSize int
	Now      func() time.Time
}

// Run works on every announcement being sent, within the budget.
func (e *Expander) Run(ctx context.Context) error {
	sending, err := e.Releases.Sending(ctx)
	if err != nil {
		return err
	}
	budget := e.Budget
	if budget == 0 {
		budget = time.Minute
	}
	stop := time.Now().Add(budget)
	for _, a := range sending {
		if err := e.expand(ctx, a, stop); err != nil {
			return fmt.Errorf("release %s: %w", a.ID, err)
		}
	}
	return nil
}

func (e *Expander) expand(ctx context.Context, a Announcement, stop time.Time) error {
	cursor := a.cursor
	for {
		// At least one page per run, so that a short budget still moves on.
		ids, next, err := e.page(ctx, cursor)
		if err != nil {
			return err
		}
		now := e.now()
		scheduled := 0
		for _, id := range ids {
			n, err := e.Messages.Schedule(ctx, id, Campaign, now, []campaign.Step{{Name: Step(a.ID)}})
			if err != nil {
				return err
			}
			scheduled += n
		}
		if err := e.Releases.Progress(ctx, a.ID, next, scheduled, now); err != nil {
			return err
		}
		e.Metrics.Scheduled(Campaign, scheduled)
		log.Printf("release scheduling release=%s page=%d scheduled=%d done=%v", a.ID, len(ids), scheduled, next == "")
		if next == "" {
			return nil
		}
		cursor = next
		if time.Now().After(stop) || ctx.Err() != nil {
			return nil
		}
	}
}

// page reads one page of profiles that may receive promotional email and
// returns their user ids and the cursor of the next page ("" at the end).
// Only the key is read: no address or other personal data leaves the table
// here. The worker checks the whole profile again before each send.
func (e *Expander) page(ctx context.Context, cursor string) ([]string, string, error) {
	in := &dynamodb.ScanInput{
		TableName:            aws.String(e.UsersTable),
		FilterExpression:     aws.String("SK = :profile AND #consent = :yes AND #status = :sub"),
		ProjectionExpression: aws.String("PK"),
		ExpressionAttributeNames: map[string]string{
			"#consent": marketingprefs.AttrConsent, "#status": marketingprefs.AttrStatus,
		},
		ExpressionAttributeValues: map[string]dbtypes.AttributeValue{
			":profile": s("PROFILE"),
			":yes":     &dbtypes.AttributeValueMemberBOOL{Value: true},
			":sub":     s(marketingprefs.StatusSubscribed),
		},
		Limit: aws.Int32(int32(max(e.PageSize, 0))),
	}
	if e.PageSize == 0 {
		in.Limit = aws.Int32(200)
	}
	if cursor != "" {
		var k map[string]string
		if err := json.Unmarshal([]byte(cursor), &k); err != nil {
			return nil, "", fmt.Errorf("bad cursor: %w", err)
		}
		in.ExclusiveStartKey = map[string]dbtypes.AttributeValue{}
		for name, v := range k {
			in.ExclusiveStartKey[name] = s(v)
		}
	}
	out, err := e.Users.Scan(ctx, in)
	if err != nil {
		return nil, "", err
	}
	var ids []string
	for _, it := range out.Items {
		if pk := str(it, "PK"); strings.HasPrefix(pk, "USER#") && len(pk) > len("USER#") {
			ids = append(ids, strings.TrimPrefix(pk, "USER#"))
		}
	}
	next := ""
	if len(out.LastEvaluatedKey) > 0 {
		k := map[string]string{}
		for name, v := range out.LastEvaluatedKey {
			k[name] = str(out.LastEvaluatedKey, name)
			_ = v
		}
		raw, _ := json.Marshal(k)
		next = string(raw)
	}
	return ids, next, nil
}

func (e *Expander) now() time.Time {
	if e.Now != nil {
		return e.Now()
	}
	return time.Now()
}
