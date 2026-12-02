package feedback

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	dbtypes "github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"github.com/rahul/indifferent/backend/internal/campaign"
	"github.com/rahul/indifferent/backend/internal/marketingprefs"
)

const topic = "arn:aws:sns:ap-south-1:123456789012:indifferent-fun-marketing-feedback"

var t0 = time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)

func complaint(tags map[string][]string, recipients ...string) events.SNSEventRecord {
	var rs []string
	for _, r := range recipients {
		rs = append(rs, fmt.Sprintf(`{"emailAddress":%q}`, r))
	}
	tagJSON := "{}"
	if tags != nil {
		var parts []string
		for k, v := range tags {
			parts = append(parts, fmt.Sprintf(`%q:[%q]`, k, v[0]))
		}
		tagJSON = "{" + strings.Join(parts, ",") + "}"
	}
	msg := fmt.Sprintf(`{"eventType":"Complaint","mail":{"messageId":"m-1","destination":["x"],"tags":%s},"complaint":{"complaintFeedbackType":"abuse","complainedRecipients":[%s]}}`,
		tagJSON, strings.Join(rs, ","))
	return events.SNSEventRecord{SNS: events.SNSEntity{TopicArn: topic, Message: msg}}
}

type world struct {
	db       *dynamodb.Client
	users    string
	messages *campaign.Store
	metrics  *bytes.Buffer
	h        *Handler
}

func newWorld(t *testing.T) *world {
	t.Helper()
	endpoint := os.Getenv("DYNAMODB_LOCAL_ENDPOINT")
	if endpoint == "" {
		t.Skip("DYNAMODB_LOCAL_ENDPOINT not set")
	}
	db := dynamodb.New(dynamodb.Options{Region: "ap-south-1", BaseEndpoint: aws.String(endpoint),
		Credentials: credentials.NewStaticCredentialsProvider("local", "local", "")})
	attr := func(n string) dbtypes.AttributeDefinition {
		return dbtypes.AttributeDefinition{AttributeName: aws.String(n), AttributeType: dbtypes.ScalarAttributeTypeS}
	}
	keys := []dbtypes.KeySchemaElement{{AttributeName: aws.String("PK"), KeyType: dbtypes.KeyTypeHash}, {AttributeName: aws.String("SK"), KeyType: dbtypes.KeyTypeRange}}
	suffix := time.Now().UnixNano()
	users, marketing := fmt.Sprintf("users-%d", suffix), fmt.Sprintf("marketing-%d", suffix)
	for _, in := range []*dynamodb.CreateTableInput{
		{TableName: aws.String(users), KeySchema: keys, AttributeDefinitions: []dbtypes.AttributeDefinition{attr("PK"), attr("SK")}, BillingMode: dbtypes.BillingModePayPerRequest},
		{TableName: aws.String(marketing), KeySchema: keys, BillingMode: dbtypes.BillingModePayPerRequest,
			AttributeDefinitions: []dbtypes.AttributeDefinition{attr("PK"), attr("SK"), attr("dueShard"), attr("dueAt")},
			GlobalSecondaryIndexes: []dbtypes.GlobalSecondaryIndex{{IndexName: aws.String(campaign.DueIndex),
				KeySchema:  []dbtypes.KeySchemaElement{{AttributeName: aws.String("dueShard"), KeyType: dbtypes.KeyTypeHash}, {AttributeName: aws.String("dueAt"), KeyType: dbtypes.KeyTypeRange}},
				Projection: &dbtypes.Projection{ProjectionType: dbtypes.ProjectionTypeAll}}}},
	} {
		if _, err := db.CreateTable(context.Background(), in); err != nil {
			t.Fatal(err)
		}
		name := aws.ToString(in.TableName)
		t.Cleanup(func() {
			_, _ = db.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{TableName: aws.String(name)})
		})
	}
	w := &world{db: db, users: users, messages: &campaign.Store{DB: db, Table: marketing}, metrics: &bytes.Buffer{}}
	w.h = &Handler{Users: db, UsersTable: users, Messages: w.messages, Metrics: campaign.NewMetrics(w.metrics), TopicARN: topic, Now: func() time.Time { return t0 }}
	return w
}

func (w *world) optedIn(t *testing.T, userID, email string) {
	t.Helper()
	item := map[string]dbtypes.AttributeValue{
		"PK": &dbtypes.AttributeValueMemberS{Value: "USER#" + userID}, "SK": &dbtypes.AttributeValueMemberS{Value: "PROFILE"},
		"email": &dbtypes.AttributeValueMemberS{Value: email}, "notifyCompleted": &dbtypes.AttributeValueMemberBOOL{Value: true},
	}
	for k, v := range marketingprefs.SignupAttributes(true, marketingprefs.SourceSignupGoogle, t0.Add(-time.Hour)) {
		item[k] = v
	}
	for _, it := range []map[string]dbtypes.AttributeValue{item, {
		"PK": &dbtypes.AttributeValueMemberS{Value: "EMAIL#" + email}, "SK": &dbtypes.AttributeValueMemberS{Value: "PROFILE"},
		"userId": &dbtypes.AttributeValueMemberS{Value: userID},
	}} {
		if _, err := w.db.PutItem(context.Background(), &dynamodb.PutItemInput{TableName: aws.String(w.users), Item: it}); err != nil {
			t.Fatal(err)
		}
	}
	steps := []campaign.Step{{Name: "day-0"}, {Name: "day-1", Delay: 24 * time.Hour}, {Name: "day-3", Delay: 72 * time.Hour}}
	if _, err := w.messages.Schedule(context.Background(), userID, "welcome", t0.Add(-time.Minute), steps); err != nil {
		t.Fatal(err)
	}
}

func (w *world) profile(t *testing.T, userID string) map[string]dbtypes.AttributeValue {
	out, err := w.db.GetItem(context.Background(), &dynamodb.GetItemInput{TableName: aws.String(w.users),
		Key: map[string]dbtypes.AttributeValue{"PK": &dbtypes.AttributeValueMemberS{Value: "USER#" + userID}, "SK": &dbtypes.AttributeValueMemberS{Value: "PROFILE"}}})
	if err != nil {
		t.Fatal(err)
	}
	return out.Item
}

func (w *world) pending(t *testing.T, userID string) int {
	n := 0
	for _, step := range []string{"day-0", "day-1", "day-3"} {
		if m, ok, _ := w.messages.Get(context.Background(), userID, "welcome", step); ok && m.Status == campaign.StatusPending {
			n++
		}
	}
	return n
}

func TestIntegration_AComplaintUnsubscribesTheAccountAndCancelsWhatIsLeft(t *testing.T) {
	w := newWorld(t)
	w.optedIn(t, "u1", "asha@example.com")
	w.optedIn(t, "u2", "ravi@example.com")
	res, err := w.h.Handle(context.Background(), events.SNSEvent{Records: []events.SNSEventRecord{
		complaint(map[string][]string{"campaign": {"welcome"}, "user": {"u1"}}, "asha@example.com"),
	}})
	if err != nil || res.Unsubscribed != 1 {
		t.Fatalf("%+v %v", res, err)
	}
	p := w.profile(t, "u1")
	if marketingprefs.MaySend(p) || p[marketingprefs.AttrStatus].(*dbtypes.AttributeValueMemberS).Value != marketingprefs.StatusUnsubscribed {
		t.Errorf("u1 still subscribed: %v", p[marketingprefs.AttrStatus])
	}
	if v := p["notifyCompleted"].(*dbtypes.AttributeValueMemberBOOL); !v.Value {
		t.Error("job notifications were turned off")
	}
	if n := w.pending(t, "u1"); n != 0 {
		t.Errorf("u1 has %d pending emails", n)
	}
	if !marketingprefs.MaySend(w.profile(t, "u2")) || w.pending(t, "u2") != 3 {
		t.Error("another person was touched")
	}
	if !strings.Contains(w.metrics.String(), `"Source":"complaint"`) || !strings.Contains(w.metrics.String(), `"Cancelled":3`) {
		t.Errorf("metrics %s", w.metrics.String())
	}
	if strings.Contains(w.metrics.String(), "asha@") {
		t.Error("an address reached the metrics")
	}
	// SNS may deliver it again: harmless, and counted once.
	if _, err := w.h.Handle(context.Background(), events.SNSEvent{Records: []events.SNSEventRecord{
		complaint(map[string][]string{"user": {"u1"}}, "asha@example.com"),
	}}); err != nil {
		t.Fatal(err)
	}
	if strings.Count(w.metrics.String(), `"Unsubscribed":1`) != 1 {
		t.Errorf("counted twice: %s", w.metrics.String())
	}
}

func TestIntegration_WithoutTheUserTagTheAddressFindsTheAccount(t *testing.T) {
	w := newWorld(t)
	w.optedIn(t, "u1", "asha@example.com")
	res, err := w.h.Handle(context.Background(), events.SNSEvent{Records: []events.SNSEventRecord{complaint(nil, " Asha@Example.com ")}})
	if err != nil || res.Unsubscribed != 1 || marketingprefs.MaySend(w.profile(t, "u1")) {
		t.Errorf("%+v %v", res, err)
	}
}

func TestIntegration_WhatIsNotOurComplaintChangesNothing(t *testing.T) {
	w := newWorld(t)
	w.optedIn(t, "u1", "asha@example.com")
	other := complaint(map[string][]string{"user": {"u1"}})
	other.SNS.TopicArn = "arn:aws:sns:ap-south-1:999999999999:someone-elses"
	bounce := complaint(map[string][]string{"user": {"u1"}})
	bounce.SNS.Message = strings.Replace(bounce.SNS.Message, `"eventType":"Complaint"`, `"eventType":"Bounce"`, 1)
	garbage := events.SNSEventRecord{SNS: events.SNSEntity{TopicArn: topic, Message: "not json"}}
	unknown := complaint(nil, "nobody@example.com")
	res, err := w.h.Handle(context.Background(), events.SNSEvent{Records: []events.SNSEventRecord{other, bounce, garbage, unknown}})
	if err != nil || res.Unsubscribed != 0 || res.Ignored != 3 || res.Complaints != 1 {
		t.Errorf("%+v %v", res, err)
	}
	if !marketingprefs.MaySend(w.profile(t, "u1")) || w.pending(t, "u1") != 3 {
		t.Error("u1 was unsubscribed by a message that was not a complaint about them")
	}
}

func TestIntegration_AComplaintForADeletedAccountIsDone(t *testing.T) {
	w := newWorld(t)
	res, err := w.h.Handle(context.Background(), events.SNSEvent{Records: []events.SNSEventRecord{complaint(map[string][]string{"user": {"gone"}})}})
	if err != nil || res.Unsubscribed != 1 {
		t.Errorf("%+v %v", res, err)
	}
	if w.profile(t, "gone") != nil {
		t.Error("a profile was created")
	}
}

type failingUsers struct{ UsersAPI }

func (failingUsers) GetItem(context.Context, *dynamodb.GetItemInput, ...func(*dynamodb.Options)) (*dynamodb.GetItemOutput, error) {
	return nil, errors.New("throttled")
}

func (failingUsers) UpdateItem(context.Context, *dynamodb.UpdateItemInput, ...func(*dynamodb.Options)) (*dynamodb.UpdateItemOutput, error) {
	return nil, errors.New("throttled")
}

// A failure a retry can fix is returned, so SNS delivers the message again.
func TestHandle_ReturnsAnErrorSNSWillRetry(t *testing.T) {
	h := &Handler{Users: failingUsers{}, UsersTable: "users", TopicARN: topic}
	for name, rec := range map[string]events.SNSEventRecord{
		"lookup":      complaint(nil, "a@example.com"),
		"unsubscribe": complaint(map[string][]string{"user": {"u1"}}),
	} {
		if _, err := h.Handle(context.Background(), events.SNSEvent{Records: []events.SNSEventRecord{rec}}); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	h.TopicARN = ""
	if res, err := h.Handle(context.Background(), events.SNSEvent{Records: []events.SNSEventRecord{complaint(map[string][]string{"user": {"u1"}})}}); err != nil || res.Ignored != 1 {
		t.Errorf("with no topic configured: %+v %v", res, err)
	}
}
