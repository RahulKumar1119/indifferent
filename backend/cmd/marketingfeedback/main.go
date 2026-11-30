// Package main is the Lambda that acts on SES complaints about promotional
// email (#370): the marketing configuration set publishes them to an SNS topic,
// and this unsubscribes the account that complained. See internal/campaign/feedback.
package main

import (
	"context"
	"log"
	"os"

	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"

	"github.com/rahul/indifferent/backend/internal/campaign"
	"github.com/rahul/indifferent/backend/internal/campaign/feedback"
)

func main() {
	usersTable := os.Getenv("USERS_TABLE")
	marketingTable := os.Getenv("MARKETING_TABLE")
	topic := os.Getenv("FEEDBACK_TOPIC_ARN")
	if usersTable == "" || marketingTable == "" || topic == "" {
		log.Fatal("USERS_TABLE, MARKETING_TABLE and FEEDBACK_TOPIC_ARN environment variables are required")
	}
	cfg, err := config.LoadDefaultConfig(context.Background())
	if err != nil {
		log.Fatalf("failed to load AWS config: %v", err)
	}
	db := dynamodb.NewFromConfig(cfg)
	h := &feedback.Handler{
		Users:      db,
		UsersTable: usersTable,
		Messages:   &campaign.Store{DB: db, Table: marketingTable},
		Metrics:    campaign.NewMetrics(os.Stdout),
		TopicARN:   topic,
	}
	lambda.Start(h.Handle)
}
