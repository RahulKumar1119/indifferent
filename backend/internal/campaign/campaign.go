// Package campaign schedules and sends promotional email (#370): the welcome
// sequence and release announcements. Promotional email is opt-in only; see
// marketingprefs for the consent rule, which is checked again just before each
// send so that an unsubscribe always wins over a message already scheduled.
//
// # Storage
//
// One item per message to send, in the marketing table:
//
//	PK = USER#<userId>   SK = MSG#<campaign>#<step>
//
// The key is the idempotency key: scheduling the same step of the same
// campaign for the same person twice writes nothing the second time.
//
// Messages that still need work (pending, or claimed by a run that has not
// finished) also carry dueShard and dueAt, which put them in the sparse
// due-index. The worker reads that index to find what is due; finished
// messages drop out of it.
//
// # Lifecycle
//
//	pending ──claim──▶ sending ──▶ sent | failed | skipped
//	   ▲  │               │
//	   │  └──▶ cancelled  │       (the person unsubscribed)
//	   └──── retry ───────┘       (throttled or a lookup failed; nothing was sent)
//
// A claim is a conditional write, so two runs can never send the same message.
// A claim carries a lease: if the run dies after claiming, the next run finds
// the message still "sending" after the lease and marks it failed with
// unknown_outcome. It is not sent again, because SES may already have
// accepted it. An email is sent at most once.
package campaign

import (
	"errors"
	"fmt"
	"regexp"
	"time"
)

// Statuses of a message.
const (
	StatusPending = "pending"
	StatusSending = "sending"
	StatusSent    = "sent"
	StatusFailed  = "failed"
	StatusSkipped = "skipped"
	// StatusCancelled: the person unsubscribed before the message went.
	StatusCancelled = "cancelled"
)

// Attribute names on a message item.
const (
	attrPK         = "PK"
	attrSK         = "SK"
	attrUserID     = "userId"
	attrCampaign   = "campaign"
	attrStep       = "step"
	attrStatus     = "status"
	attrSendAt     = "sendAt"
	attrDueShard   = "dueShard"
	attrDueAt      = "dueAt"
	attrAttempts   = "attempts"
	attrClaimToken = "claimToken"
	attrCreatedAt  = "createdAt"
	attrFinishedAt = "finishedAt"
	attrReason     = "reason"
	attrMessageID  = "messageId"
	attrExpiresAt  = "expiresAt"
)

// DueIndex is the name of the sparse index of messages that need work.
const DueIndex = "due-index"

// dueShard is the one partition of the due index. Volume is a few messages per
// sign-up and per release, far under what one index partition serves.
const dueShard = "DUE"

// retention is how long a message item is kept after it is scheduled, for
// delivery summaries and support questions. DynamoDB's TTL then deletes it.
// The Privacy page says "about 400 days"; change both together.
const retention = 400 * 24 * time.Hour

// timeLayout is the stored time format. Fixed width UTC, so string order is
// time order, which the due index relies on.
const timeLayout = "2006-01-02T15:04:05Z"

func formatTime(t time.Time) string { return t.UTC().Format(timeLayout) }

func parseTime(s string) (time.Time, error) { return time.Parse(timeLayout, s) }

// namePattern bounds campaign and step names. They are part of a key and a
// metric dimension, so they must be short and predictable.
var namePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)

// ErrInvalidName is returned for a campaign or step name outside namePattern.
var ErrInvalidName = errors.New("campaign and step names must be 1-40 characters of a-z, 0-9 and -")

func validName(s string) bool { return namePattern.MatchString(s) }

// Message is one scheduled email, as stored.
type Message struct {
	UserID   string
	Campaign string
	Step     string
	Status   string
	// SendAt is when the message was meant to go. It does not move on retry.
	SendAt time.Time
	// DueAt is when the worker should next look at the message: SendAt at
	// first, a backoff after a retry, the lease end while it is claimed.
	DueAt    time.Time
	Attempts int
	// ClaimToken identifies the run holding the claim, while sending.
	ClaimToken string
}

// String names the message for logs: no address, no content.
func (m Message) String() string {
	return fmt.Sprintf("campaign=%s step=%s user=%s", m.Campaign, m.Step, m.UserID)
}

func userPK(userID string) string { return "USER#" + userID }

func messageSK(campaign, step string) string { return "MSG#" + campaign + "#" + step }
