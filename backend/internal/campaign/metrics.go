package campaign

import (
	"encoding/json"
	"io"
	"sync"
	"time"
)

// Metrics are written as CloudWatch embedded metric format lines on stdout, as
// storymetrics does: no CloudWatch client, no permission, and a failure to
// record one cannot fail a send.
//
// Bounces and complaints are not counted here. SES reports them after the
// send, through the marketing configuration set's CloudWatch event
// destination (deploy/setup-campaigns.sh), in the AWS/SES namespace with a
// "campaign" dimension taken from the message tag the sender sets.

// MetricsNamespace is the CloudWatch namespace of the metrics below.
const MetricsNamespace = "Indifferent/Campaigns"

// Metric names.
const (
	MetricScheduled = "Scheduled"
	MetricSent      = "Sent"
	MetricFailed    = "Failed"
	MetricSkipped   = "Skipped"
	MetricRetried   = "Retried"
	// MetricUnsubscribed counts people who withdrew consent, by Source.
	MetricUnsubscribed = "Unsubscribed"
	// MetricCancelled counts scheduled messages cancelled by an unsubscribe.
	MetricCancelled = "Cancelled"
)

// Dimensions.
const (
	DimCampaign = "Campaign"
	DimReason   = "Reason"
	DimSource   = "Source"
)

// Where an unsubscribe came from (the Source dimension).
const (
	// SourceOneClick: the mail client's unsubscribe button (RFC 8058).
	SourceOneClick = "one_click"
	// SourceLink: the link in the email, then the button on our page.
	SourceLink = "link"
	// SourceSettings: the switch on the Settings page.
	SourceSettings = "settings"
	// SourceComplaint: the person marked one of our emails as spam.
	SourceComplaint = "complaint"
)

var knownSources = map[string]bool{SourceOneClick: true, SourceLink: true, SourceSettings: true, SourceComplaint: true}

// Reasons a message did not go, or went back to wait. They are stored on the
// message and used as a metric dimension, so the list is fixed.
const (
	// Skipped: nothing is wrong, this person must not get this email.
	ReasonNoProfile        = "no_profile"
	ReasonNoEmail          = "no_email"
	ReasonEmailNotVerified = "email_not_verified"
	ReasonNoConsent        = "no_consent"
	ReasonSuppressed       = "suppressed"
	ReasonNotAllowlisted   = "not_allowlisted"
	ReasonTooLate          = "too_late"

	// Failed: the email should have gone and did not.
	ReasonNoTemplate     = "no_template"
	ReasonNoUnsubscribe  = "no_unsubscribe"
	ReasonRenderFailed   = "render_failed"
	ReasonRejected       = "rejected"
	ReasonUnknownOutcome = "unknown_outcome"
	ReasonOutOfAttempts  = "out_of_attempts"

	// Retried: nothing was sent and a later attempt may work.
	ReasonThrottled    = "throttled"
	ReasonLookupFailed = "lookup_failed"

	// Cancelled: the person unsubscribed.
	ReasonUnsubscribed = "unsubscribed"

	reasonOther = "other"
)

var knownReasons = map[string]bool{
	ReasonNoProfile: true, ReasonNoEmail: true, ReasonEmailNotVerified: true, ReasonNoConsent: true,
	ReasonSuppressed: true, ReasonNotAllowlisted: true, ReasonTooLate: true,
	ReasonNoTemplate: true, ReasonNoUnsubscribe: true, ReasonRenderFailed: true, ReasonRejected: true,
	ReasonUnknownOutcome: true, ReasonOutOfAttempts: true,
	ReasonThrottled: true, ReasonLookupFailed: true, ReasonUnsubscribed: true,
}

func safeReason(r string) string {
	if knownReasons[r] {
		return r
	}
	return reasonOther
}

// Metrics writes campaign metrics. A nil *Metrics records nothing.
type Metrics struct {
	mu  sync.Mutex
	w   io.Writer
	now func() time.Time
	// campaigns bounds the Campaign dimension: any other value is "other".
	campaigns map[string]bool
}

// NewMetrics returns Metrics writing to w (os.Stdout in a Lambda). campaigns
// lists the campaign names that get their own dimension value.
func NewMetrics(w io.Writer, campaigns ...string) *Metrics {
	known := make(map[string]bool, len(campaigns))
	for _, c := range campaigns {
		known[c] = true
	}
	return &Metrics{w: w, now: time.Now, campaigns: known}
}

func (m *Metrics) campaign(c string) string {
	if m.campaigns[c] {
		return c
	}
	return reasonOther
}

// Scheduled counts messages written by Schedule.
func (m *Metrics) Scheduled(campaign string, n int) {
	if m == nil || n <= 0 {
		return
	}
	m.emit(MetricScheduled, float64(n), DimCampaign, m.campaign(campaign))
}

// Sent counts one email SES accepted.
func (m *Metrics) Sent(campaign string) {
	if m == nil {
		return
	}
	m.emit(MetricSent, 1, DimCampaign, m.campaign(campaign))
}

// Failed counts one email that should have gone and did not.
func (m *Metrics) Failed(reason string) {
	if m == nil {
		return
	}
	m.emit(MetricFailed, 1, DimReason, safeReason(reason))
}

// Skipped counts one message not sent because the person must not get it.
func (m *Metrics) Skipped(reason string) {
	if m == nil {
		return
	}
	m.emit(MetricSkipped, 1, DimReason, safeReason(reason))
}

// Retried counts one message handed back to wait for another attempt.
func (m *Metrics) Retried(reason string) {
	if m == nil {
		return
	}
	m.emit(MetricRetried, 1, DimReason, safeReason(reason))
}

// Unsubscribed counts one person who withdrew consent, by where they did it.
func (m *Metrics) Unsubscribed(source string) {
	if m == nil {
		return
	}
	if !knownSources[source] {
		source = reasonOther
	}
	m.emit(MetricUnsubscribed, 1, DimSource, source)
}

// Cancelled counts scheduled messages cancelled because the person
// unsubscribed.
func (m *Metrics) Cancelled(n int) {
	if m == nil || n <= 0 {
		return
	}
	m.emit(MetricCancelled, float64(n), DimReason, ReasonUnsubscribed)
}

// emit writes one metric, published both as a total and by its dimension.
func (m *Metrics) emit(name string, value float64, dim, dimValue string) {
	if m.w == nil {
		return
	}
	line, err := json.Marshal(map[string]any{
		name: value,
		dim:  dimValue,
		"_aws": map[string]any{
			"Timestamp": m.now().UnixMilli(),
			"CloudWatchMetrics": []any{map[string]any{
				"Namespace":  MetricsNamespace,
				"Dimensions": [][]string{{}, {dim}},
				"Metrics":    []map[string]string{{"Name": name, "Unit": "Count"}},
			}},
		},
	})
	if err != nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	_, _ = m.w.Write(append(line, '\n'))
}
