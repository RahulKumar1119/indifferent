package auth

import (
	"context"
	"errors"
	"log"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	dbtypes "github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

// WelcomeScheduler schedules the welcome emails (#370) for a person who opted
// in to promotional email. The campaign package implements it; auth only says
// when. It must be idempotent: scheduling the same person twice sends nothing
// twice.
type WelcomeScheduler interface {
	ScheduleWelcome(ctx context.Context, userID string, start time.Time) error
}

// scheduleWelcome is best effort: the sign-up or confirmation has already
// worked, and the worker checks consent again before every email anyway.
func scheduleWelcome(ctx context.Context, w WelcomeScheduler, userID string, start time.Time) {
	if w == nil {
		return
	}
	if err := w.ScheduleWelcome(ctx, userID, start); err != nil {
		log.Printf("welcome_schedule_failed user=%s err=%v", userID, err)
	}
}

// AccountWelcomer sends the one welcome email every new account gets, with or
// without consent to product emails: it is an account email, like the
// confirmation email. The notifier package implements it (SES).
type AccountWelcomer interface {
	SendAccountWelcome(ctx context.Context, to, name string) error
}

// AttrWelcomeEmailAt on a profile records that its welcome email was claimed
// for sending, so no account ever gets it twice.
const AttrWelcomeEmailAt = "welcomeEmailAt"

// sendAccountWelcome mails the welcome once per account, to an address known
// to be its owner's. It first claims the profile with a conditional write, so
// two sign-in or confirmation requests at once cannot both send it. Best
// effort: a failure is logged and never fails the sign-up; the claim is kept,
// so a failed send is not retried (a late "welcome" reads wrong).
func sendAccountWelcome(ctx context.Context, db DynamoDBClient, usersTable string, w AccountWelcomer, userID, email, name string) {
	if w == nil || db == nil || userID == "" || email == "" {
		return
	}
	_, err := db.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName:           aws.String(usersTable),
		Key:                 userKey(userID),
		UpdateExpression:    aws.String("SET " + AttrWelcomeEmailAt + " = :at"),
		ConditionExpression: aws.String("attribute_exists(PK) AND attribute_not_exists(" + AttrWelcomeEmailAt + ")"),
		ExpressionAttributeValues: map[string]dbtypes.AttributeValue{
			":at": &dbtypes.AttributeValueMemberS{Value: time.Now().UTC().Format(time.RFC3339)},
		},
	})
	if err != nil {
		var cond *dbtypes.ConditionalCheckFailedException
		if !errors.As(err, &cond) {
			log.Printf("account_welcome_claim_failed user=%s err=%v", userID, err)
		}
		return
	}
	if err := w.SendAccountWelcome(ctx, email, name); err != nil {
		log.Printf("account_welcome_send_failed user=%s err=%v", userID, err)
		return
	}
	log.Printf("account_welcome_sent user=%s", userID)
}
