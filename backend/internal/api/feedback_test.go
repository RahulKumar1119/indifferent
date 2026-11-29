package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/aws/aws-lambda-go/events"

	"github.com/rahul/indifferent/backend/internal/notifier"
)

type recordingFeedback struct {
	got []notifier.Feedback
	err error
}

func (r *recordingFeedback) SendFeedback(ctx context.Context, f notifier.Feedback) error {
	if r.err != nil {
		return r.err
	}
	r.got = append(r.got, f)
	return nil
}

func feedbackReq(body any, ip string) events.APIGatewayProxyRequest {
	var raw string
	if s, ok := body.(string); ok {
		raw = s
	} else {
		b, _ := json.Marshal(body)
		raw = string(b)
	}
	req := events.APIGatewayProxyRequest{HTTPMethod: "POST", Path: "/feedback", Body: raw}
	req.RequestContext.Identity.SourceIP = ip
	return req
}

func feedbackHandler() (*APIHandler, *recordingFeedback) {
	h := newTestHandler()
	rec := &recordingFeedback{}
	h.Feedback = rec
	return h, rec
}

func validFeedback() map[string]string {
	return map[string]string{"type": "bug", "message": "The merge tool froze.", "email": "me@example.com", "page": "/tools/merge-video/?token=abc"}
}

func TestFeedbackAcceptsAndSends(t *testing.T) {
	h, rec := feedbackHandler()
	resp, _ := h.HandleRequest(context.Background(), feedbackReq(validFeedback(), "1.2.3.4"))
	if resp.StatusCode != http.StatusOK || !strings.Contains(resp.Body, "sent") {
		t.Fatalf("got %d %s", resp.StatusCode, resp.Body)
	}
	if len(rec.got) != 1 {
		t.Fatalf("sent %d", len(rec.got))
	}
	f := rec.got[0]
	if f.Type != "bug" || f.Message != "The merge tool froze." || f.ReplyEmail != "me@example.com" {
		t.Fatalf("unexpected %+v", f)
	}
	if f.Page != "/tools/merge-video/" {
		t.Fatalf("query was not dropped: %q", f.Page)
	}
}

func TestFeedbackEmailIsOptional(t *testing.T) {
	h, rec := feedbackHandler()
	b := validFeedback()
	delete(b, "email")
	resp, _ := h.HandleRequest(context.Background(), feedbackReq(b, "1.2.3.4"))
	if resp.StatusCode != http.StatusOK || len(rec.got) != 1 || rec.got[0].ReplyEmail != "" {
		t.Fatalf("got %d %+v", resp.StatusCode, rec.got)
	}
}

func TestFeedbackValidation(t *testing.T) {
	long := strings.Repeat("a", 4001)
	cases := map[string]map[string]string{
		"no type":         {"message": "hi"},
		"unknown type":    {"type": "praise", "message": "hi"},
		"blank message":   {"type": "bug", "message": "  \n "},
		"too long":        {"type": "bug", "message": long},
		"control char":    {"type": "bug", "message": "a\x00b"},
		"bad email":       {"type": "bug", "message": "hi", "email": "nope"},
		"email with name": {"type": "bug", "message": "hi", "email": "Bob <b@example.com>"},
		"email two":       {"type": "bug", "message": "hi", "email": "a@example.com,b@example.com"},
		"email newline":   {"type": "bug", "message": "hi", "email": "a@example.com\nBcc: x@example.com"},
		"email no domain": {"type": "bug", "message": "hi", "email": "a@localhost"},
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			h, rec := feedbackHandler()
			resp, _ := h.HandleRequest(context.Background(), feedbackReq(body, "1.2.3.4"))
			if resp.StatusCode != http.StatusBadRequest {
				t.Fatalf("got %d %s", resp.StatusCode, resp.Body)
			}
			if len(rec.got) != 0 {
				t.Fatal("invalid feedback was sent")
			}
		})
	}
}

func TestFeedbackExactLimitAccepted(t *testing.T) {
	h, rec := feedbackHandler()
	resp, _ := h.HandleRequest(context.Background(), feedbackReq(map[string]string{"type": "other", "message": strings.Repeat("é", 4000)}, "1.2.3.4"))
	if resp.StatusCode != http.StatusOK || len(rec.got) != 1 {
		t.Fatalf("4000 characters refused: %d %s", resp.StatusCode, resp.Body)
	}
}

func TestFeedbackBadBody(t *testing.T) {
	h, _ := feedbackHandler()
	for _, body := range []string{"", "{", "[]", strings.Repeat("x", feedbackMaxBody+1)} {
		resp, _ := h.HandleRequest(context.Background(), feedbackReq(body, "1.2.3.4"))
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("body %.10q: got %d", body, resp.StatusCode)
		}
	}
}

func TestFeedbackHoneypotSendsNothing(t *testing.T) {
	h, rec := feedbackHandler()
	b := validFeedback()
	b["website"] = "http://spam.example"
	resp, _ := h.HandleRequest(context.Background(), feedbackReq(b, "1.2.3.4"))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("got %d", resp.StatusCode)
	}
	if len(rec.got) != 0 {
		t.Fatal("honeypot message was sent")
	}
}

func TestFeedbackBurstLimitPerAddress(t *testing.T) {
	h, rec := feedbackHandler()
	for i := 0; i < feedbackBurstLimit; i++ {
		resp, _ := h.HandleRequest(context.Background(), feedbackReq(validFeedback(), "9.9.9.9"))
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("request %d: %d", i, resp.StatusCode)
		}
	}
	resp, _ := h.HandleRequest(context.Background(), feedbackReq(validFeedback(), "9.9.9.9"))
	if resp.StatusCode != http.StatusTooManyRequests || resp.Headers["Retry-After"] == "" {
		t.Fatalf("got %d %v", resp.StatusCode, resp.Headers)
	}
	// Another address is not affected.
	resp, _ = h.HandleRequest(context.Background(), feedbackReq(validFeedback(), "8.8.8.8"))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("other address: %d", resp.StatusCode)
	}
	if len(rec.got) != feedbackBurstLimit+1 {
		t.Fatalf("sent %d", len(rec.got))
	}
}

func TestFeedbackSendFailureIsReportedAndRetryable(t *testing.T) {
	h, rec := feedbackHandler()
	rec.err = fmt.Errorf("%w: boom for secret@example.com", notifier.ErrThrottled)
	var logs bytes.Buffer
	log.SetOutput(&logs)
	defer log.SetOutput(os.Stderr)

	resp, _ := h.HandleRequest(context.Background(), feedbackReq(validFeedback(), "1.2.3.4"))
	if resp.StatusCode != http.StatusBadGateway || strings.Contains(resp.Body, "sent") {
		t.Fatalf("got %d %s", resp.StatusCode, resp.Body)
	}
	// Neither the message, the sender's address nor the provider's error text is logged.
	for _, secret := range []string{"merge tool froze", "me@example.com", "secret@example.com"} {
		if strings.Contains(logs.String(), secret) {
			t.Fatalf("log leaks %q: %s", secret, logs.String())
		}
	}

	// A retry works once the provider recovers, and the failed try did not use up the burst allowance...
	rec.err = nil
	resp, _ = h.HandleRequest(context.Background(), feedbackReq(validFeedback(), "1.2.3.4"))
	if resp.StatusCode != http.StatusOK || len(rec.got) != 1 {
		t.Fatalf("retry: %d %s", resp.StatusCode, resp.Body)
	}
}

func TestFeedbackNotConfigured(t *testing.T) {
	h := newTestHandler()
	h.Feedback = nil
	resp, _ := h.HandleRequest(context.Background(), feedbackReq(validFeedback(), "1.2.3.4"))
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("got %d", resp.StatusCode)
	}
}

func TestFeedbackDoesNotNeedSignIn(t *testing.T) {
	h, rec := feedbackHandler()
	req := feedbackReq(validFeedback(), "1.2.3.4")
	req.Headers = map[string]string{"Authorization": "Bearer not-a-token"}
	resp, _ := h.HandleRequest(context.Background(), req)
	if resp.StatusCode != http.StatusOK || len(rec.got) != 1 || rec.got[0].UserID != "" {
		t.Fatalf("got %d %+v", resp.StatusCode, rec.got)
	}
}

func TestSourceKeyDoesNotContainAddress(t *testing.T) {
	if k := sourceKey("203.0.113.7"); strings.Contains(k, "203") || !strings.HasPrefix(k, "ip-") {
		t.Fatalf("key %q", k)
	}
	_ = errors.New
}
