package auth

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

// The send-once claim against DynamoDB Local, the real condition expression:
//
//	docker run -d --rm -p 127.0.0.1:8765:8000 amazon/dynamodb-local
//	DYNAMODB_LOCAL_ENDPOINT=http://127.0.0.1:8765 go test ./internal/auth -run Integration
func TestIntegration_AccountWelcomeIsSentOnceEvenWhenRequestsRace(t *testing.T) {
	endpoint := os.Getenv("DYNAMODB_LOCAL_ENDPOINT")
	if endpoint == "" {
		t.Skip("DYNAMODB_LOCAL_ENDPOINT not set")
	}
	ctx := context.Background()
	db := dynamodb.New(dynamodb.Options{
		Region:       "ap-south-1",
		BaseEndpoint: aws.String(endpoint),
		Credentials:  credentials.NewStaticCredentialsProvider("local", "local", ""),
	})
	table := fmt.Sprintf("users-%d", time.Now().UnixNano())
	attr := func(n string) dbtypes.AttributeDefinition {
		return dbtypes.AttributeDefinition{AttributeName: aws.String(n), AttributeType: dbtypes.ScalarAttributeTypeS}
	}
	if _, err := db.CreateTable(ctx, &dynamodb.CreateTableInput{
		TableName:            aws.String(table),
		AttributeDefinitions: []dbtypes.AttributeDefinition{attr("PK"), attr("SK")},
		KeySchema: []dbtypes.KeySchemaElement{
			{AttributeName: aws.String("PK"), KeyType: dbtypes.KeyTypeHash},
			{AttributeName: aws.String("SK"), KeyType: dbtypes.KeyTypeRange},
		},
		BillingMode: dbtypes.BillingModePayPerRequest,
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = db.DeleteTable(ctx, &dynamodb.DeleteTableInput{TableName: aws.String(table)}) })
	if _, err := db.PutItem(ctx, &dynamodb.PutItemInput{TableName: aws.String(table), Item: map[string]dbtypes.AttributeValue{
		"PK": &dbtypes.AttributeValueMemberS{Value: "USER#u1"}, "SK": &dbtypes.AttributeValueMemberS{Value: "PROFILE"},
	}}); err != nil {
		t.Fatal(err)
	}

	aw := &recordingAccountWelcome{}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sendAccountWelcome(ctx, db, table, aw, "u1", "u1@example.com", "U")
		}()
	}
	wg.Wait()
	if len(aw.sent) != 1 {
		t.Errorf("sent %d times, want once", len(aw.sent))
	}
	out, err := db.GetItem(ctx, &dynamodb.GetItemInput{TableName: aws.String(table), Key: userKey("u1"), ConsistentRead: aws.Bool(true)})
	if err != nil || extractStringAttr(out.Item, AttrWelcomeEmailAt) == "" {
		t.Errorf("no %s on the profile (%v)", AttrWelcomeEmailAt, err)
	}
	// No profile: the claim fails and nothing is sent, and no item appears.
	sendAccountWelcome(ctx, db, table, aw, "ghost", "g@example.com", "G")
	if len(aw.sent) != 1 {
		t.Errorf("sent for a missing profile")
	}
	if out, _ := db.GetItem(ctx, &dynamodb.GetItemInput{TableName: aws.String(table), Key: userKey("ghost")}); out.Item != nil {
		t.Error("the claim created a profile")
	}
}
