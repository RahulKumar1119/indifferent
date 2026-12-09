package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/mail"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/aws/aws-lambda-go/events"

	"github.com/rahul/indifferent/backend/internal/notifier"
)

// The feedback form is public: anyone can post to /feedback without signing in,
// and every accepted message becomes an email from our shared domain. So the
// handler trusts nothing in the request, bounds everything, and limits each
// source address twice: a short burst limit in memory and a daily count in
// DynamoDB.
const (
	feedbackMaxRunes   = 4000
	feedbackMaxBody    = 32 << 10
	feedbackMaxEmail   = 254
	feedbackMaxPage    = 200
	feedbackBurstLimit = 3
	feedbackBurstSpan  = 10 * time.Minute
)

// quotaFeedback is the daily allowance per source address.
var quotaFeedback = quota{name: "feedback", limit: 10, what: "sending feedback"}

// FeedbackSender delivers one validated feedback message to the site owner.
// Nil on the APIHandler switches the endpoint off (503).
type FeedbackSender interface {
	SendFeedback(ctx context.Context, f notifier.Feedback) error
}

func (h *APIHandler) feedbackBurstLimiter() *PreviewLimiter {
	h.feedbackLimiterOnce.Do(func() {
		if h.FeedbackLimiter == nil {
			h.FeedbackLimiter = &PreviewLimiter{Limit: feedbackBurstLimit, Period: feedbackBurstSpan}
		}
	})
	return h.FeedbackLimiter
}

// sourceKey names a caller by a hash of its address, so the address itself is
// never stored in the quota table or logged.
func sourceKey(ip string) string {
	sum := sha256.Sum256([]byte("feedback|" + ip))
	return "ip-" + hex.EncodeToString(sum[:8])
}

// cleanFeedbackText reports whether s is acceptable feedback text: valid UTF-8,
// no control characters other than line breaks and tabs, not blank.
func cleanFeedbackText(s string) (string, bool) {
	if !utf8.ValidString(s) {
		return "", false
	}
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
	for _, r := range s {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return "", false
		}
	}
	s = strings.TrimSpace(s)
	return s, s != ""
}

// parseReplyEmail accepts one bare address. A display name, a list, a comment
// or a line break is refused rather than cleaned up.
func parseReplyEmail(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", true
	}
	if len(s) > feedbackMaxEmail || strings.ContainsAny(s, "\r\n\t ,;<>()\"") {
		return "", false
	}
	a, err := mail.ParseAddress(s)
	if err != nil || a.Address != s || a.Name != "" {
		return "", false
	}
	at := strings.LastIndex(s, "@")
	if at < 1 || !strings.Contains(s[at+1:], ".") {
		return "", false
	}
	return s, true
}

// cleanPage keeps a site path only: it must start with "/", has no control
// characters, and drops the query and fragment, which can carry tokens.
func cleanPage(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexAny(s, "?#"); i >= 0 {
		s = s[:i]
	}
	if !strings.HasPrefix(s, "/") || len(s) > feedbackMaxPage || !utf8.ValidString(s) {
		return ""
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return ""
		}
	}
	return s
}

// handleFeedback accepts one feedback message and emails it to the owner. It
// answers 200 only after the mail provider accepted the message. Nothing from
// the message or the sender's address is logged.
func (h *APIHandler) handleFeedback(ctx context.Context, req events.APIGatewayProxyRequest) (events.APIGatewayProxyResponse, error) {
	if h.Feedback == nil {
		return errorResponse(http.StatusServiceUnavailable, "NOT_CONFIGURED", "Feedback is not available right now"), nil
	}
	if len(req.Body) == 0 || len(req.Body) > feedbackMaxBody {
		return errorResponse(http.StatusBadRequest, "INVALID_BODY", "Invalid request body"), nil
	}
	var in struct {
		Type    string `json:"type"`
		Message string `json:"message"`
		Email   string `json:"email"`
		Page    string `json:"page"`
		// Website is the honeypot. The form hides it; a person leaves it empty
		// and a form-filling script does not.
		Website string `json:"website"`
		// Client is what the browser says about itself. It is read leniently:
		// a wrong shape drops the details, it never refuses the message.
		Client json.RawMessage `json:"client"`
	}
	if err := json.Unmarshal([]byte(req.Body), &in); err != nil {
		return errorResponse(http.StatusBadRequest, "INVALID_BODY", "Invalid request body"), nil
	}
	if in.Website != "" {
		// Look accepted so the script learns nothing, and send nothing.
		return feedbackOK(), nil
	}
	if _, ok := notifier.FeedbackTypeLabel(in.Type); !ok {
		return errorResponse(http.StatusBadRequest, "INVALID_TYPE", "Choose what kind of feedback this is"), nil
	}
	message, ok := cleanFeedbackText(in.Message)
	if !ok {
		return errorResponse(http.StatusBadRequest, "INVALID_MESSAGE", "Please write your message"), nil
	}
	if utf8.RuneCountInString(message) > feedbackMaxRunes {
		return errorResponse(http.StatusBadRequest, "MESSAGE_TOO_LONG", "Your message is longer than 4,000 characters"), nil
	}
	replyEmail, ok := parseReplyEmail(in.Email)
	if !ok {
		return errorResponse(http.StatusBadRequest, "INVALID_EMAIL", "That email address does not look right"), nil
	}

	// The sender may be signed in. A missing or bad token is not an error: the
	// form is open to everyone. The user id is used to add a short summary of
	// the account to the email; the reply address is whatever the form carries.
	userID := ""
	if claims, err := h.extractAndValidateToken(req); err == nil && claims != nil {
		userID = claims.UserID
	}

	key := sourceKey(req.RequestContext.Identity.SourceIP)
	if ok, wait := h.feedbackBurstLimiter().allow(key); !ok {
		return tooManyRequests("RATE_LIMITED", "You are sending feedback too fast. Please wait a few minutes and try again.", int(wait.Seconds())+1), nil
	}
	if retryAfter, ok := h.spendQuota(ctx, key, quotaFeedback); !ok {
		return quotaExceeded(quotaFeedback, retryAfter), nil
	}

	var clientIn feedbackClientIn
	if len(in.Client) > 0 {
		_ = json.Unmarshal(in.Client, &clientIn)
	}
	fb := notifier.Feedback{
		Type:       in.Type,
		Message:    message,
		ReplyEmail: replyEmail,
		Page:       cleanPage(in.Page),
		UserID:     userID,
		At:         time.Now(),
		RequestID:  req.RequestContext.RequestID,
		Client:     feedbackClient(req, clientIn),
	}
	if userID != "" {
		fb.Account, fb.AccountError = h.feedbackAccount(ctx, userID)
	}
	err := h.Feedback.SendFeedback(ctx, fb)
	if err != nil {
		// A failed send must not use up the sender's allowance. Log what kind of
		// failure it was and nothing else: the error text can contain addresses.
		h.refundQuota(ctx, key, quotaFeedback)
		kind := "unknown"
		switch {
		case errors.Is(err, notifier.ErrThrottled):
			kind = "throttled"
		case errors.Is(err, notifier.ErrRejected):
			kind = "rejected"
		}
		log.Printf("feedback_send_failed kind=%s", kind)
		return errorResponse(http.StatusBadGateway, "SEND_FAILED", "We could not send your feedback. Please try again."), nil
	}
	return feedbackOK(), nil
}

func feedbackOK() events.APIGatewayProxyResponse {
	return events.APIGatewayProxyResponse{StatusCode: http.StatusOK, Headers: corsHeaders(), Body: `{"status":"sent"}`}
}
