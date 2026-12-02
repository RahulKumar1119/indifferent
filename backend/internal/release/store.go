package release

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	dbtypes "github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

// Statuses of an announcement.
//
//	draft ──approve──▶ approved ──send──▶ sending ──▶ sent
//	  ▲  ▲                │
//	  │  └──── edit ──────┘     (an edit after approval needs a new approval)
//	  └ skip ▶ skipped           (from draft or approved: never emailed)
//
// "sending" means the worker is scheduling one email per opted-in person;
// "sent" means it has scheduled them all. Each email then goes, or not, on
// its own.
const (
	StatusDraft    = "draft"
	StatusApproved = "approved"
	StatusSending  = "sending"
	StatusSent     = "sent"
	StatusSkipped  = "skipped"
)

// Campaign is the campaign name of release emails, in keys, tags and metrics.
const Campaign = "release"

// Step is the campaign step of the email for a release: "r" and the GitHub
// release id, so each release is one step and each person gets it once.
func Step(releaseID string) string { return "r" + releaseID }

// ReleaseIDFromStep is the reverse of Step.
func ReleaseIDFromStep(step string) (string, bool) {
	if len(step) < 2 || step[0] != 'r' {
		return "", false
	}
	if _, err := strconv.ParseInt(step[1:], 10, 64); err != nil {
		return "", false
	}
	return step[1:], true
}

// Delivery counts what happened to an announcement's emails.
type Delivery struct {
	Scheduled int `json:"scheduled"`
	Sent      int `json:"sent"`
	Failed    int `json:"failed"`
	Skipped   int `json:"skipped"`
}

// Announcement is one release, as stored.
type Announcement struct {
	ID          string    `json:"id"`
	Version     string    `json:"version"`
	PublishedAt time.Time `json:"publishedAt"`
	Content     Content   `json:"content"`
	Status      string    `json:"status"`
	// Revision counts edits. Approving names the revision approved, so what is
	// sent is exactly what the admin read.
	Revision   int       `json:"revision"`
	CreatedAt  time.Time `json:"createdAt"`
	EditedBy   string    `json:"editedBy,omitempty"`
	ApprovedBy string    `json:"approvedBy,omitempty"`
	ApprovedAt time.Time `json:"approvedAt,omitzero"`
	SendBy     string    `json:"sendRequestedBy,omitempty"`
	SendAt     time.Time `json:"sendRequestedAt,omitzero"`
	SentAt     time.Time `json:"sentAt,omitzero"`
	Delivery   Delivery  `json:"delivery"`
	// cursor is where scheduling stopped in the users table.
	cursor string
}

// DynamoDBAPI is what the store needs.
type DynamoDBAPI interface {
	GetItem(ctx context.Context, params *dynamodb.GetItemInput, optFns ...func(*dynamodb.Options)) (*dynamodb.GetItemOutput, error)
	PutItem(ctx context.Context, params *dynamodb.PutItemInput, optFns ...func(*dynamodb.Options)) (*dynamodb.PutItemOutput, error)
	UpdateItem(ctx context.Context, params *dynamodb.UpdateItemInput, optFns ...func(*dynamodb.Options)) (*dynamodb.UpdateItemOutput, error)
	Query(ctx context.Context, params *dynamodb.QueryInput, optFns ...func(*dynamodb.Options)) (*dynamodb.QueryOutput, error)
}

// Store keeps announcements in the marketing table, under one partition:
// PK = ANNOUNCEMENT, SK = RELEASE#<GitHub release id>. The key is the release
// id, which is what makes each release announceable once.
type Store struct {
	DB    DynamoDBAPI
	Table string
}

// Errors of the state changes.
var (
	ErrNotFound = errors.New("no such announcement")
	// ErrConflict: the announcement is not in a state that allows the change,
	// or it changed since the caller read it.
	ErrConflict = errors.New("the announcement changed or does not allow this now")
)

const partition = "ANNOUNCEMENT"

func key(id string) map[string]dbtypes.AttributeValue {
	return map[string]dbtypes.AttributeValue{"PK": s(partition), "SK": s("RELEASE#" + id)}
}

// Create stores a new draft. It returns false when the release already has an
// announcement (a redelivered webhook): nothing is changed then.
func (st *Store) Create(ctx context.Context, a Announcement, now time.Time) (bool, error) {
	content, err := json.Marshal(a.Content)
	if err != nil {
		return false, err
	}
	item := key(a.ID)
	item["releaseId"] = s(a.ID)
	item["version"] = s(a.Version)
	item["publishedAt"] = s(a.PublishedAt.UTC().Format(time.RFC3339))
	item["content"] = s(string(content))
	item["status"] = s(StatusDraft)
	item["revision"] = n(1)
	item["createdAt"] = s(now.UTC().Format(time.RFC3339))
	_, err = st.DB.PutItem(ctx, &dynamodb.PutItemInput{
		TableName:           aws.String(st.Table),
		Item:                item,
		ConditionExpression: aws.String("attribute_not_exists(PK)"),
	})
	if isCondition(err) {
		return false, nil
	}
	return err == nil, err
}

// Get reads one announcement.
func (st *Store) Get(ctx context.Context, id string) (Announcement, error) {
	out, err := st.DB.GetItem(ctx, &dynamodb.GetItemInput{
		TableName: aws.String(st.Table), Key: key(id), ConsistentRead: aws.Bool(true),
	})
	if err != nil {
		return Announcement{}, err
	}
	if out.Item == nil {
		return Announcement{}, ErrNotFound
	}
	return decode(out.Item)
}

// List returns every announcement, newest release first.
func (st *Store) List(ctx context.Context) ([]Announcement, error) {
	var all []Announcement
	var start map[string]dbtypes.AttributeValue
	for {
		out, err := st.DB.Query(ctx, &dynamodb.QueryInput{
			TableName:                 aws.String(st.Table),
			KeyConditionExpression:    aws.String("PK = :p"),
			ExpressionAttributeValues: map[string]dbtypes.AttributeValue{":p": s(partition)},
			ConsistentRead:            aws.Bool(true),
			ExclusiveStartKey:         start,
		})
		if err != nil {
			return nil, err
		}
		for _, it := range out.Items {
			a, err := decode(it)
			if err != nil {
				return nil, err
			}
			all = append(all, a)
		}
		if len(out.LastEvaluatedKey) == 0 {
			break
		}
		start = out.LastEvaluatedKey
	}
	sort.Slice(all, func(i, j int) bool { return all[i].PublishedAt.After(all[j].PublishedAt) })
	return all, nil
}

// Edit replaces the content of a draft or an approved announcement, if it is
// still at revision. An approved one goes back to draft: it must be approved
// again as edited.
func (st *Store) Edit(ctx context.Context, id string, c Content, revision int, by string, now time.Time) error {
	content, err := json.Marshal(c)
	if err != nil {
		return err
	}
	return st.update(ctx, id,
		"SET content = :c, #status = :draft, revision = revision + :one, editedBy = :by, updatedAt = :now REMOVE approvedBy, approvedAt",
		"(#status = :draft OR #status = :approved) AND revision = :rev",
		map[string]dbtypes.AttributeValue{
			":c": s(string(content)), ":draft": s(StatusDraft), ":approved": s(StatusApproved),
			":one": n(1), ":rev": n(int64(revision)), ":by": s(by), ":now": s(now.UTC().Format(time.RFC3339)),
		})
}

// Approve marks a draft, as it is at revision, ready to send.
func (st *Store) Approve(ctx context.Context, id string, revision int, by string, now time.Time) error {
	return st.update(ctx, id,
		"SET #status = :approved, approvedBy = :by, approvedAt = :now",
		"#status = :draft AND revision = :rev",
		map[string]dbtypes.AttributeValue{
			":approved": s(StatusApproved), ":draft": s(StatusDraft), ":rev": n(int64(revision)),
			":by": s(by), ":now": s(now.UTC().Format(time.RFC3339)),
		})
}

// RequestSend starts sending an approved announcement, as approved at
// revision. From here its content no longer changes.
func (st *Store) RequestSend(ctx context.Context, id string, revision int, by string, now time.Time) error {
	return st.update(ctx, id,
		"SET #status = :sending, sendRequestedBy = :by, sendRequestedAt = :now",
		"#status = :approved AND revision = :rev",
		map[string]dbtypes.AttributeValue{
			":sending": s(StatusSending), ":approved": s(StatusApproved), ":rev": n(int64(revision)),
			":by": s(by), ":now": s(now.UTC().Format(time.RFC3339)),
		})
}

// Skip decides that a release is not announced by email.
func (st *Store) Skip(ctx context.Context, id string, by string, now time.Time) error {
	return st.update(ctx, id,
		"SET #status = :skipped, editedBy = :by, updatedAt = :now",
		"#status = :draft OR #status = :approved",
		map[string]dbtypes.AttributeValue{
			":skipped": s(StatusSkipped), ":draft": s(StatusDraft), ":approved": s(StatusApproved),
			":by": s(by), ":now": s(now.UTC().Format(time.RFC3339)),
		})
}

// Sending returns the announcements whose emails are being scheduled.
func (st *Store) Sending(ctx context.Context) ([]Announcement, error) {
	all, err := st.List(ctx)
	if err != nil {
		return nil, err
	}
	var out []Announcement
	for _, a := range all {
		if a.Status == StatusSending {
			out = append(out, a)
		}
	}
	return out, nil
}

// Progress records how far scheduling got: the cursor to resume from (empty
// when done, which marks the announcement sent) and how many emails this
// step scheduled.
func (st *Store) Progress(ctx context.Context, id, cursor string, scheduled int, now time.Time) error {
	vals := map[string]dbtypes.AttributeValue{
		":sending": s(StatusSending), ":n": n(int64(scheduled)), ":zero": n(0),
	}
	expr := "SET scheduled = if_not_exists(scheduled, :zero) + :n"
	if cursor == "" {
		expr += ", #status = :sent, sentAt = :now REMOVE scanCursor"
		vals[":sent"] = s(StatusSent)
		vals[":now"] = s(now.UTC().Format(time.RFC3339))
	} else {
		expr += ", scanCursor = :cursor"
		vals[":cursor"] = s(cursor)
	}
	return st.update(ctx, id, expr, "#status = :sending", vals)
}

// Count adds one to an outcome counter (sent, failed or skipped). Best
// effort: the counts are a summary, not the record of each email.
func (st *Store) Count(ctx context.Context, id, field string) error {
	switch field {
	case "sent", "failed", "skipped":
	default:
		return fmt.Errorf("unknown counter %q", field)
	}
	_, err := st.DB.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName:                 aws.String(st.Table),
		Key:                       key(id),
		UpdateExpression:          aws.String("ADD #f :one"),
		ConditionExpression:       aws.String("attribute_exists(PK)"),
		ExpressionAttributeNames:  map[string]string{"#f": field},
		ExpressionAttributeValues: map[string]dbtypes.AttributeValue{":one": n(1)},
	})
	return err
}

func (st *Store) update(ctx context.Context, id, expr, cond string, vals map[string]dbtypes.AttributeValue) error {
	_, err := st.DB.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName:                 aws.String(st.Table),
		Key:                       key(id),
		UpdateExpression:          aws.String(expr),
		ConditionExpression:       aws.String("attribute_exists(PK) AND (" + cond + ")"),
		ExpressionAttributeNames:  map[string]string{"#status": "status"},
		ExpressionAttributeValues: vals,
	})
	if isCondition(err) {
		if _, gerr := st.Get(ctx, id); errors.Is(gerr, ErrNotFound) {
			return ErrNotFound
		}
		return ErrConflict
	}
	return err
}

func decode(it map[string]dbtypes.AttributeValue) (Announcement, error) {
	a := Announcement{
		ID:         str(it, "releaseId"),
		Version:    str(it, "version"),
		Status:     str(it, "status"),
		Revision:   num(it, "revision"),
		EditedBy:   str(it, "editedBy"),
		ApprovedBy: str(it, "approvedBy"),
		SendBy:     str(it, "sendRequestedBy"),
		cursor:     str(it, "scanCursor"),
		Delivery: Delivery{
			Scheduled: num(it, "scheduled"), Sent: num(it, "sent"), Failed: num(it, "failed"), Skipped: num(it, "skipped"),
		},
	}
	if a.ID == "" {
		return Announcement{}, errors.New("announcement item without a release id")
	}
	if err := json.Unmarshal([]byte(str(it, "content")), &a.Content); err != nil {
		return Announcement{}, fmt.Errorf("announcement %s: bad content: %w", a.ID, err)
	}
	for field, dst := range map[string]*time.Time{
		"publishedAt": &a.PublishedAt, "createdAt": &a.CreatedAt, "approvedAt": &a.ApprovedAt,
		"sendRequestedAt": &a.SendAt, "sentAt": &a.SentAt,
	} {
		if v := str(it, field); v != "" {
			t, err := time.Parse(time.RFC3339, v)
			if err != nil {
				return Announcement{}, fmt.Errorf("announcement %s: bad %s", a.ID, field)
			}
			*dst = t
		}
	}
	return a, nil
}

func s(v string) dbtypes.AttributeValue { return &dbtypes.AttributeValueMemberS{Value: v} }
func n(v int64) dbtypes.AttributeValue {
	return &dbtypes.AttributeValueMemberN{Value: strconv.FormatInt(v, 10)}
}

func str(it map[string]dbtypes.AttributeValue, k string) string {
	if v, ok := it[k].(*dbtypes.AttributeValueMemberS); ok {
		return v.Value
	}
	return ""
}

func num(it map[string]dbtypes.AttributeValue, k string) int {
	if v, ok := it[k].(*dbtypes.AttributeValueMemberN); ok {
		i, _ := strconv.Atoi(v.Value)
		return i
	}
	return 0
}

func isCondition(err error) bool {
	var c *dbtypes.ConditionalCheckFailedException
	return errors.As(err, &c)
}
