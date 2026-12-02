package campaign

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	dbtypes "github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

// DynamoDBAPI is the part of the DynamoDB client the store uses.
type DynamoDBAPI interface {
	GetItem(ctx context.Context, params *dynamodb.GetItemInput, optFns ...func(*dynamodb.Options)) (*dynamodb.GetItemOutput, error)
	PutItem(ctx context.Context, params *dynamodb.PutItemInput, optFns ...func(*dynamodb.Options)) (*dynamodb.PutItemOutput, error)
	UpdateItem(ctx context.Context, params *dynamodb.UpdateItemInput, optFns ...func(*dynamodb.Options)) (*dynamodb.UpdateItemOutput, error)
	Query(ctx context.Context, params *dynamodb.QueryInput, optFns ...func(*dynamodb.Options)) (*dynamodb.QueryOutput, error)
}

// Store reads and writes message items in the marketing table.
type Store struct {
	DB    DynamoDBAPI
	Table string
}

// Step is one message of a campaign, sent Delay after the campaign's start.
type Step struct {
	Name  string
	Delay time.Duration
}

// Schedule writes one pending message per step, due at start plus the step's
// delay, and returns how many it wrote. A step already scheduled for this
// person (in any state) is left alone, so calling it again is harmless.
func (s *Store) Schedule(ctx context.Context, userID, campaign string, start time.Time, steps []Step) (int, error) {
	if userID == "" {
		return 0, errors.New("userID is required")
	}
	if !validName(campaign) {
		return 0, ErrInvalidName
	}
	for _, st := range steps {
		if !validName(st.Name) {
			return 0, ErrInvalidName
		}
		if st.Delay < 0 {
			return 0, fmt.Errorf("step %s: negative delay", st.Name)
		}
	}
	created := 0
	now := formatTime(time.Now())
	for _, st := range steps {
		sendAt := start.Add(st.Delay)
		_, err := s.DB.PutItem(ctx, &dynamodb.PutItemInput{
			TableName: aws.String(s.Table),
			Item: map[string]dbtypes.AttributeValue{
				attrPK:        str(userPK(userID)),
				attrSK:        str(messageSK(campaign, st.Name)),
				attrUserID:    str(userID),
				attrCampaign:  str(campaign),
				attrStep:      str(st.Name),
				attrStatus:    str(StatusPending),
				attrSendAt:    str(formatTime(sendAt)),
				attrDueShard:  str(dueShard),
				attrDueAt:     str(formatTime(sendAt)),
				attrAttempts:  num(0),
				attrCreatedAt: str(now),
				attrExpiresAt: num(sendAt.Add(retention).Unix()),
			},
			ConditionExpression: aws.String("attribute_not_exists(PK)"),
		})
		if err != nil {
			if isConditionFailed(err) {
				continue
			}
			return created, fmt.Errorf("schedule %s/%s: %w", campaign, st.Name, err)
		}
		created++
	}
	return created, nil
}

// Due returns up to limit messages whose dueAt is at or before now, oldest
// first. The index is eventually consistent, so a message may be returned that
// has just changed; every write after this is conditional and refuses it then.
func (s *Store) Due(ctx context.Context, now time.Time, limit int) ([]Message, error) {
	var out []Message
	var start map[string]dbtypes.AttributeValue
	for len(out) < limit {
		page := int32(min(limit-len(out), 100))
		res, err := s.DB.Query(ctx, &dynamodb.QueryInput{
			TableName:              aws.String(s.Table),
			IndexName:              aws.String(DueIndex),
			KeyConditionExpression: aws.String("dueShard = :shard AND dueAt <= :now"),
			ExpressionAttributeValues: map[string]dbtypes.AttributeValue{
				":shard": str(dueShard),
				":now":   str(formatTime(now)),
			},
			Limit:             aws.Int32(page),
			ExclusiveStartKey: start,
		})
		if err != nil {
			return out, fmt.Errorf("query due messages: %w", err)
		}
		for _, item := range res.Items {
			m, err := decode(item)
			if err != nil {
				return out, err
			}
			out = append(out, m)
		}
		if len(res.LastEvaluatedKey) == 0 {
			break
		}
		start = res.LastEvaluatedKey
	}
	return out, nil
}

// Claim takes a pending, due message for one send attempt. It counts the
// attempt and moves dueAt to the end of the lease. It returns false when the
// message is no longer pending or no longer due (another run took it, or it
// was cancelled).
func (s *Store) Claim(ctx context.Context, m Message, now time.Time, lease time.Duration, token string) (Message, bool, error) {
	res, err := s.DB.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName:           aws.String(s.Table),
		Key:                 s.key(m),
		UpdateExpression:    aws.String("SET #status = :sending, dueAt = :lease, claimToken = :token, attempts = if_not_exists(attempts, :zero) + :one"),
		ConditionExpression: aws.String("#status = :pending AND dueAt <= :now"),
		ExpressionAttributeNames: map[string]string{
			"#status": attrStatus,
		},
		ExpressionAttributeValues: map[string]dbtypes.AttributeValue{
			":sending": str(StatusSending),
			":pending": str(StatusPending),
			":lease":   str(formatTime(now.Add(lease))),
			":now":     str(formatTime(now)),
			":token":   str(token),
			":zero":    num(0),
			":one":     num(1),
		},
		ReturnValues: dbtypes.ReturnValueAllNew,
	})
	if err != nil {
		if isConditionFailed(err) {
			return Message{}, false, nil
		}
		return Message{}, false, fmt.Errorf("claim %s: %w", m, err)
	}
	claimed, err := decode(res.Attributes)
	if err != nil {
		return Message{}, false, err
	}
	return claimed, true, nil
}

// Finish ends a claimed message as sent, failed or skipped and takes it out of
// the due index. It only applies while the caller still holds the claim.
func (s *Store) Finish(ctx context.Context, m Message, status, reason, messageID string, now time.Time) error {
	switch status {
	case StatusSent, StatusFailed, StatusSkipped:
	default:
		return fmt.Errorf("finish: %q is not a final status", status)
	}
	set := "SET #status = :status, finishedAt = :now"
	values := map[string]dbtypes.AttributeValue{
		":status": str(status),
		":now":    str(formatTime(now)),
		":token":  str(m.ClaimToken),
	}
	if reason != "" {
		set += ", reason = :reason"
		values[":reason"] = str(reason)
	}
	if messageID != "" {
		set += ", messageId = :mid"
		values[":mid"] = str(messageID)
	}
	return s.update(ctx, m, set+" REMOVE dueShard, dueAt, claimToken", "claimToken = :token", values)
}

// Retry hands a claimed message back as pending, due again at dueAt. It is used
// only when nothing was sent.
func (s *Store) Retry(ctx context.Context, m Message, dueAt time.Time, reason string) error {
	return s.update(ctx, m,
		"SET #status = :pending, dueAt = :due, reason = :reason REMOVE claimToken",
		"claimToken = :token",
		map[string]dbtypes.AttributeValue{
			":pending": str(StatusPending),
			":due":     str(formatTime(dueAt)),
			":reason":  str(reason),
			":token":   str(m.ClaimToken),
		})
}

// Drop ends a pending message without sending it (too late, out of attempts).
// It returns false when the message was no longer pending.
func (s *Store) Drop(ctx context.Context, m Message, status, reason string, now time.Time) (bool, error) {
	err := s.update(ctx, m,
		"SET #status = :status, reason = :reason, finishedAt = :now REMOVE dueShard, dueAt",
		"#status = :pending",
		map[string]dbtypes.AttributeValue{
			":status":  str(status),
			":reason":  str(reason),
			":now":     str(formatTime(now)),
			":pending": str(StatusPending),
		})
	if errors.Is(err, errNotApplied) {
		return false, nil
	}
	return err == nil, err
}

// ExpireLease fails a message whose claim outlived its lease: the run that
// claimed it stopped before recording a result. SES may have accepted the
// email, so it is never sent again. It returns false when the message has moved
// on (the run finished after all).
func (s *Store) ExpireLease(ctx context.Context, m Message, now time.Time) (bool, error) {
	err := s.update(ctx, m,
		"SET #status = :failed, reason = :reason, finishedAt = :now REMOVE dueShard, dueAt, claimToken",
		"#status = :sending AND dueAt <= :now",
		map[string]dbtypes.AttributeValue{
			":failed":  str(StatusFailed),
			":reason":  str(ReasonUnknownOutcome),
			":now":     str(formatTime(now)),
			":sending": str(StatusSending),
		})
	if errors.Is(err, errNotApplied) {
		return false, nil
	}
	return err == nil, err
}

// CancelPending cancels every pending message of one person (they
// unsubscribed) and returns how many it cancelled. A message already claimed
// by a run is left to that run, which reads the profile after claiming and so
// sees the unsubscribe; a message claimed between the read here and the write
// is refused by the write's condition and handled the same way.
func (s *Store) CancelPending(ctx context.Context, userID string, now time.Time) (int, error) {
	if userID == "" {
		return 0, errors.New("userID is required")
	}
	cancelled := 0
	var start map[string]dbtypes.AttributeValue
	for {
		res, err := s.DB.Query(ctx, &dynamodb.QueryInput{
			TableName:              aws.String(s.Table),
			KeyConditionExpression: aws.String("PK = :pk AND begins_with(SK, :msg)"),
			FilterExpression:       aws.String("#status = :pending"),
			ExpressionAttributeNames: map[string]string{
				"#status": attrStatus,
			},
			ExpressionAttributeValues: map[string]dbtypes.AttributeValue{
				":pk":      str(userPK(userID)),
				":msg":     str("MSG#"),
				":pending": str(StatusPending),
			},
			ConsistentRead:    aws.Bool(true),
			ExclusiveStartKey: start,
		})
		if err != nil {
			return cancelled, fmt.Errorf("list pending messages: %w", err)
		}
		for _, item := range res.Items {
			m, err := decode(item)
			if err != nil {
				return cancelled, err
			}
			ok, err := s.Drop(ctx, m, StatusCancelled, ReasonUnsubscribed, now)
			if err != nil {
				return cancelled, err
			}
			if ok {
				cancelled++
			}
		}
		if len(res.LastEvaluatedKey) == 0 {
			return cancelled, nil
		}
		start = res.LastEvaluatedKey
	}
}

// Get reads one message (consistent read). It returns false when there is none.
func (s *Store) Get(ctx context.Context, userID, campaign, step string) (Message, bool, error) {
	res, err := s.DB.GetItem(ctx, &dynamodb.GetItemInput{
		TableName:      aws.String(s.Table),
		Key:            map[string]dbtypes.AttributeValue{attrPK: str(userPK(userID)), attrSK: str(messageSK(campaign, step))},
		ConsistentRead: aws.Bool(true),
	})
	if err != nil {
		return Message{}, false, err
	}
	if res.Item == nil {
		return Message{}, false, nil
	}
	m, err := decode(res.Item)
	return m, err == nil, err
}

// errNotApplied is returned by update when its condition did not hold.
var errNotApplied = errors.New("condition not met")

func (s *Store) update(ctx context.Context, m Message, expr, cond string, values map[string]dbtypes.AttributeValue) error {
	_, err := s.DB.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName:                 aws.String(s.Table),
		Key:                       s.key(m),
		UpdateExpression:          aws.String(expr),
		ConditionExpression:       aws.String(cond),
		ExpressionAttributeNames:  map[string]string{"#status": attrStatus},
		ExpressionAttributeValues: values,
	})
	if err != nil {
		if isConditionFailed(err) {
			return errNotApplied
		}
		return fmt.Errorf("update %s: %w", m, err)
	}
	return nil
}

func (s *Store) key(m Message) map[string]dbtypes.AttributeValue {
	return map[string]dbtypes.AttributeValue{
		attrPK: str(userPK(m.UserID)),
		attrSK: str(messageSK(m.Campaign, m.Step)),
	}
}

func decode(item map[string]dbtypes.AttributeValue) (Message, error) {
	m := Message{
		UserID:     strAttr(item, attrUserID),
		Campaign:   strAttr(item, attrCampaign),
		Step:       strAttr(item, attrStep),
		Status:     strAttr(item, attrStatus),
		ClaimToken: strAttr(item, attrClaimToken),
	}
	if m.UserID == "" || m.Campaign == "" || m.Step == "" {
		return Message{}, fmt.Errorf("message item %s/%s is missing its user, campaign or step", strAttr(item, attrPK), strAttr(item, attrSK))
	}
	var err error
	if m.SendAt, err = parseTime(strAttr(item, attrSendAt)); err != nil {
		return Message{}, fmt.Errorf("%s: bad sendAt: %w", m, err)
	}
	if due := strAttr(item, attrDueAt); due != "" {
		if m.DueAt, err = parseTime(due); err != nil {
			return Message{}, fmt.Errorf("%s: bad dueAt: %w", m, err)
		}
	}
	if v, ok := item[attrAttempts].(*dbtypes.AttributeValueMemberN); ok {
		m.Attempts, _ = strconv.Atoi(v.Value)
	}
	return m, nil
}

func str(v string) dbtypes.AttributeValue { return &dbtypes.AttributeValueMemberS{Value: v} }

func num(v int64) dbtypes.AttributeValue {
	return &dbtypes.AttributeValueMemberN{Value: strconv.FormatInt(v, 10)}
}

func strAttr(item map[string]dbtypes.AttributeValue, name string) string {
	if v, ok := item[name].(*dbtypes.AttributeValueMemberS); ok {
		return v.Value
	}
	return ""
}

func isConditionFailed(err error) bool {
	var cond *dbtypes.ConditionalCheckFailedException
	return errors.As(err, &cond)
}
