// Package main is the Lambda that sends promotional email (#370). An
// EventBridge rule invokes it every few minutes; each run sends the messages
// that are due (see internal/campaign). It has no API: nothing outside AWS can
// call it.
//
// Sending is off unless CAMPAIGNS_MODE says otherwise:
//
//	off        (default, and any unknown value) sends nothing
//	allowlist  sends only to CAMPAIGN_TEST_RECIPIENTS (comma-separated)
//	live       sends to everyone who opted in
//
// Every email carries a signed unsubscribe link (UNSUBSCRIBE_SIGNING_KEY, the
// same key the API checks links with). Outside mode off the worker refuses to
// start without a valid key, so a missing setting shows as a Lambda error and
// leaves the scheduled messages untouched.
package main

import (
	"context"
	"log"
	"os"
	"strconv"
	"time"

	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/sesv2"

	"github.com/rahul/indifferent/backend/internal/campaign"
	"github.com/rahul/indifferent/backend/internal/campaign/welcome"
	"github.com/rahul/indifferent/backend/internal/marketingprefs"
	"github.com/rahul/indifferent/backend/internal/notifier"
	"github.com/rahul/indifferent/backend/internal/release"
)

const (
	defaultFrom    = "Indifferent <hello@indifferent.fun>"
	defaultReplyTo = "support@indifferent.fun"
	defaultBaseURL = "https://indifferent.fun"
	// The page the link in the email opens, and the API address mail clients
	// POST to for one-click unsubscribe.
	defaultUnsubscribePage = "https://indifferent.fun/unsubscribe"
	defaultOneClick        = "https://api.indifferent.fun/unsubscribe"
)

func main() {
	ctx := context.Background()

	// The campaign steps this build can send. A due message without a template
	// fails as no_template and is not sent.
	baseURL := envOr("APP_BASE_URL", defaultBaseURL)
	templates := welcome.Templates(baseURL)

	marketingTable := os.Getenv("MARKETING_TABLE")
	usersTable := os.Getenv("USERS_TABLE")
	configSet := os.Getenv("SES_CONFIG_SET")
	if marketingTable == "" || usersTable == "" || configSet == "" {
		log.Fatal("MARKETING_TABLE, USERS_TABLE and SES_CONFIG_SET environment variables are required")
	}

	mode := campaign.ParseMode(os.Getenv("CAMPAIGNS_MODE"))
	allow := campaign.ParseAllowlist(os.Getenv("CAMPAIGN_TEST_RECIPIENTS"))
	if mode == campaign.ModeAllowlist && len(allow) == 0 {
		log.Printf("campaign mode=allowlist with no CAMPAIGN_TEST_RECIPIENTS: every message will be skipped")
	}
	signer, err := marketingprefs.NewSigner(os.Getenv("UNSUBSCRIBE_SIGNING_KEY"))
	if err != nil {
		if mode != campaign.ModeOff {
			log.Fatalf("campaign mode=%s needs UNSUBSCRIBE_SIGNING_KEY: %v", mode, err)
		}
		signer = nil
	}
	// Only counts are logged, never the addresses.
	log.Printf("campaign config mode=%s test_recipients=%d templates=%d", mode, len(allow), len(templates))

	cfg, err := config.LoadDefaultConfig(ctx)
	if err != nil {
		log.Fatalf("failed to load AWS config: %v", err)
	}
	db := dynamodb.NewFromConfig(cfg)
	ses := sesv2.NewFromConfig(cfg)

	messages := &campaign.Store{DB: db, Table: marketingTable}
	releases := &release.Store{DB: db, Table: marketingTable}
	metrics := campaign.NewMetrics(os.Stdout, append(templates.Campaigns(), release.Campaign)...)
	w := &campaign.Worker{
		Store:      messages,
		Users:      db,
		UsersTable: usersTable,
		Mailer: &notifier.SESMailer{
			Client:    ses,
			From:      envOr("FROM_ADDRESS", defaultFrom),
			ReplyTo:   envOr("REPLY_TO", defaultReplyTo),
			ConfigSet: configSet,
		},
		Suppression: campaign.SESSuppression{Client: ses},
		Templates:   templates,
		// Release announcements an admin sent: their content is read from the table.
		More:         &release.Templates{Store: releases, Base: baseURL},
		OnDone:       release.Counter(releases),
		Metrics:      metrics,
		Mode:         mode,
		Allowlist:    allow,
		SendInterval: sendInterval(os.Getenv("SEND_RATE_PER_SECOND")),

		Unsubscribe:     signer,
		UnsubscribePage: envOr("UNSUBSCRIBE_PAGE_URL", defaultUnsubscribePage),
		OneClick:        envOr("UNSUBSCRIBE_ONE_CLICK_URL", defaultOneClick),
	}
	// Each run first schedules the emails of release announcements an admin
	// sent, then sends what is due. Scheduling waits for live mode: in allowlist
	// mode every other recipient would be skipped for good, and the release
	// could not be sent to them later.
	expander := &release.Expander{
		Releases: releases, Messages: messages, Users: db, UsersTable: usersTable, Metrics: metrics,
	}
	lambda.Start(func(ctx context.Context) (campaign.Summary, error) {
		if mode == campaign.ModeLive {
			if err := expander.Run(ctx); err != nil {
				// What was scheduled stays scheduled; the next run resumes.
				log.Printf("release scheduling_failed err=%v", err)
			}
		}
		return w.Run(ctx)
	})
}

// sendInterval turns a sends-per-second setting into the pause between sends.
// It must stay under the account's SES MaxSendRate, shared with job
// notifications; the default of 5 per second leaves room under 14.
func sendInterval(rate string) time.Duration {
	r, err := strconv.ParseFloat(rate, 64)
	if err != nil || r <= 0 || r > 50 {
		return campaign.DefaultSendInterval
	}
	return time.Duration(float64(time.Second) / r)
}

func envOr(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return fallback
}
