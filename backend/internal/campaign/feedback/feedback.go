// Package feedback acts on what SES reports after a promotional email was
// sent (#370). One thing for now: someone who marks one of our emails as spam
// is unsubscribed from promotional email, and what was scheduled for them is
// cancelled.
//
// SES already stops mail to an address that complained (the marketing
// configuration set suppresses complaints), so this is about the account: its
// Settings switch reads off, and nothing more is scheduled for it. Job
// notifications go through another configuration set, which does not report
// here, and are not affected.
package feedback

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	dbtypes "github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"github.com/rahul/indifferent/backend/internal/campaign"
	"github.com/rahul/indifferent/backend/internal/marketingprefs"
)

// sesEvent is the part of an SES event (event publishing, "eventType", or a
// classic notification, "notificationType") that matters here.
type sesEvent struct {
	EventType        string `json:"eventType"`
	NotificationType string `json:"notificationType"`
	Mail             struct {
		Tags map[string][]string `json:"tags"`
	} `json:"mail"`
	Complaint struct {
		ComplainedRecipients []struct {
			EmailAddress string `json:"emailAddress"`
		} `json:"complainedRecipients"`
	} `json:"complaint"`
}

// UsersAPI is what the handler needs of the users table.
type UsersAPI interface {
	GetItem(ctx context.Context, params *dynamodb.GetItemInput, optFns ...func(*dynamodb.Options)) (*dynamodb.GetItemOutput, error)
	UpdateItem(ctx context.Context, params *dynamodb.UpdateItemInput, optFns ...func(*dynamodb.Options)) (*dynamodb.UpdateItemOutput, error)
}

// Handler handles the SNS topic the marketing configuration set publishes
// complaints to.
type Handler struct {
	Users      UsersAPI
	UsersTable string
	Messages   *campaign.Store
	Metrics    *campaign.Metrics
	// TopicARN is the only topic whose messages are read.
	TopicARN string
	Now      func() time.Time
}

// Result counts what one invocation did.
type Result struct {
	Complaints   int `json:"complaints"`
	Unsubscribed int `json:"unsubscribed"`
	Ignored      int `json:"ignored"`
}

// Handle processes one SNS delivery. It returns an error only for a failure a
// retry may fix (a DynamoDB error): SNS then delivers the message again, and
// unsubscribing twice is harmless.
func (h *Handler) Handle(ctx context.Context, ev events.SNSEvent) (Result, error) {
	var res Result
	var errs []error
	for _, rec := range ev.Records {
		if h.TopicARN == "" || rec.SNS.TopicArn != h.TopicARN {
			log.Printf("feedback result=ignored reason=other_topic")
			res.Ignored++
			continue
		}
		var se sesEvent
		if err := json.Unmarshal([]byte(rec.SNS.Message), &se); err != nil {
			log.Printf("feedback result=ignored reason=unreadable")
			res.Ignored++
			continue
		}
		if kind := se.EventType + se.NotificationType; kind != "Complaint" {
			res.Ignored++
			continue
		}
		res.Complaints++
		userID, err := h.account(ctx, se)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if userID == "" {
			log.Printf("feedback result=no_account campaign=%s", first(se.Mail.Tags["campaign"]))
			continue
		}
		if err := h.unsubscribe(ctx, userID, first(se.Mail.Tags["campaign"])); err != nil {
			errs = append(errs, err)
			continue
		}
		res.Unsubscribed++
	}
	return res, errors.Join(errs...)
}

// account finds the account an email went to: from the user tag the worker
// sets, or else from the complained address through the email index.
func (h *Handler) account(ctx context.Context, se sesEvent) (string, error) {
	if u := first(se.Mail.Tags["user"]); u != "" {
		return u, nil
	}
	for _, r := range se.Complaint.ComplainedRecipients {
		email := strings.ToLower(strings.TrimSpace(r.EmailAddress))
		if email == "" {
			continue
		}
		out, err := h.Users.GetItem(ctx, &dynamodb.GetItemInput{
			TableName: aws.String(h.UsersTable),
			Key: map[string]dbtypes.AttributeValue{
				"PK": &dbtypes.AttributeValueMemberS{Value: "EMAIL#" + email},
				"SK": &dbtypes.AttributeValueMemberS{Value: "PROFILE"},
			},
			ConsistentRead: aws.Bool(true),
		})
		if err != nil {
			return "", fmt.Errorf("look up the complained address: %w", err)
		}
		if v, ok := out.Item["userId"].(*dbtypes.AttributeValueMemberS); ok && v.Value != "" {
			return v.Value, nil
		}
	}
	return "", nil
}

func (h *Handler) unsubscribe(ctx context.Context, userID, campaignName string) error {
	now := h.now()
	changed, err := marketingprefs.Unsubscribe(ctx, h.Users, h.UsersTable, userID, now)
	if errors.Is(err, marketingprefs.ErrNoProfile) {
		log.Printf("feedback result=no_profile user=%s", userID)
		return nil
	}
	if err != nil {
		return fmt.Errorf("unsubscribe %s: %w", userID, err)
	}
	if changed {
		h.Metrics.Unsubscribed(campaign.SourceComplaint)
	}
	cancelled := 0
	if h.Messages != nil {
		cancelled, err = h.Messages.CancelPending(ctx, userID, now)
		if err != nil {
			// The profile already says no: the worker skips whatever is left.
			log.Printf("feedback cancel_failed user=%s err=%v", userID, err)
		}
		h.Metrics.Cancelled(cancelled)
	}
	// Who complained is not logged by address, only by account.
	log.Printf("feedback result=unsubscribed user=%s campaign=%s changed=%v cancelled=%d", userID, campaignName, changed, cancelled)
	return nil
}

func first(v []string) string {
	if len(v) == 0 {
		return ""
	}
	return v[0]
}

func (h *Handler) now() time.Time {
	if h.Now != nil {
		return h.Now()
	}
	return time.Now()
}
