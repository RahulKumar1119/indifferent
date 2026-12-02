package marketingprefs

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	dbtypes "github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

// SourceSettings is the consent source for a person who turned promotional
// email on from the Settings page.
const SourceSettings = "settings"

// ErrNoProfile is returned when the account has no profile item.
var ErrNoProfile = errors.New("no profile")

// UpdateAPI is the DynamoDB call the updates below need.
type UpdateAPI interface {
	UpdateItem(ctx context.Context, params *dynamodb.UpdateItemInput, optFns ...func(*dynamodb.Options)) (*dynamodb.UpdateItemOutput, error)
}

// Unsubscribe withdraws consent: marketingConsent becomes false, the status
// unsubscribed, and marketingUnsubscribedAt the first time it happened. The
// record of when and where consent was given stays, as history. It returns
// changed=false when the account was already not subscribed, so that repeated
// clicks are counted once. Nothing else on the profile changes: notification
// email about the person's own jobs carries on as before.
func Unsubscribe(ctx context.Context, db UpdateAPI, usersTable, userID string, now time.Time) (changed bool, err error) {
	out, err := db.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName: aws.String(usersTable),
		Key:       profileKey(userID),
		UpdateExpression: aws.String("SET #consent = :no, #status = :unsub, " +
			"#unsubAt = if_not_exists(#unsubAt, :now)"),
		ConditionExpression: aws.String("attribute_exists(PK)"),
		ExpressionAttributeNames: map[string]string{
			"#consent": AttrConsent,
			"#status":  AttrStatus,
			"#unsubAt": AttrUnsubscribedAt,
		},
		ExpressionAttributeValues: map[string]dbtypes.AttributeValue{
			":no":    &dbtypes.AttributeValueMemberBOOL{Value: false},
			":unsub": &dbtypes.AttributeValueMemberS{Value: StatusUnsubscribed},
			":now":   &dbtypes.AttributeValueMemberS{Value: now.UTC().Format(time.RFC3339)},
		},
		ReturnValues: dbtypes.ReturnValueUpdatedOld,
	})
	if err != nil {
		if isConditionFailed(err) {
			return false, ErrNoProfile
		}
		return false, fmt.Errorf("unsubscribe: %w", err)
	}
	// Changed when the old values allowed sending.
	return MaySend(out.Attributes), nil
}

// Subscribe records consent given now from source (SourceSettings): the
// person turned promotional email on. It clears the unsubscribe time, so a
// later unsubscribe records its own.
func Subscribe(ctx context.Context, db UpdateAPI, usersTable, userID, source string, now time.Time) error {
	_, err := db.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName: aws.String(usersTable),
		Key:       profileKey(userID),
		UpdateExpression: aws.String("SET #consent = :yes, #at = :now, #source = :source, #status = :sub " +
			"REMOVE #unsubAt"),
		ConditionExpression: aws.String("attribute_exists(PK)"),
		ExpressionAttributeNames: map[string]string{
			"#consent": AttrConsent,
			"#at":      AttrConsentAt,
			"#source":  AttrConsentSource,
			"#status":  AttrStatus,
			"#unsubAt": AttrUnsubscribedAt,
		},
		ExpressionAttributeValues: map[string]dbtypes.AttributeValue{
			":yes":    &dbtypes.AttributeValueMemberBOOL{Value: true},
			":now":    &dbtypes.AttributeValueMemberS{Value: now.UTC().Format(time.RFC3339)},
			":source": &dbtypes.AttributeValueMemberS{Value: source},
			":sub":    &dbtypes.AttributeValueMemberS{Value: StatusSubscribed},
		},
	})
	if err != nil {
		if isConditionFailed(err) {
			return ErrNoProfile
		}
		return fmt.Errorf("subscribe: %w", err)
	}
	return nil
}

func profileKey(userID string) map[string]dbtypes.AttributeValue {
	return map[string]dbtypes.AttributeValue{
		"PK": &dbtypes.AttributeValueMemberS{Value: "USER#" + userID},
		"SK": &dbtypes.AttributeValueMemberS{Value: "PROFILE"},
	}
}

func isConditionFailed(err error) bool {
	var cond *dbtypes.ConditionalCheckFailedException
	return errors.As(err, &cond)
}
