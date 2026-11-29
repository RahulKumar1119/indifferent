package notifier

import (
	"context"
	"strings"
	"testing"
	"time"
)

type feedbackCapture struct{ got []Message }

func (c *feedbackCapture) Send(ctx context.Context, m Message) (string, error) {
	c.got = append(c.got, m)
	return "id", nil
}

func TestFeedbackMessageIsSafe(t *testing.T) {
	m := FeedbackMessage("support@indifferent.fun", Feedback{
		Type:       "bug",
		Message:    "Line one\r\nBcc: evil@example.com\n<script>alert(1)</script>",
		ReplyEmail: "me@example.com",
		Page:       "/tools/",
		At:         time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC),
	})
	if strings.ContainsAny(m.Subject, "\r\n") {
		t.Fatalf("subject has a line break: %q", m.Subject)
	}
	if !strings.HasPrefix(m.Subject, "Feedback: Bug report: Line one") {
		t.Fatalf("subject %q", m.Subject)
	}
	if strings.Contains(m.HTML, "<script>") || !strings.Contains(m.HTML, "&lt;script&gt;") {
		t.Fatalf("html is not escaped: %s", m.HTML)
	}
	if m.ReplyTo != "me@example.com" || m.To != "support@indifferent.fun" {
		t.Fatalf("addresses %+v", m)
	}
	if !strings.Contains(m.Text, "Line one\nBcc: evil@example.com") {
		t.Fatalf("text lost its line breaks: %q", m.Text)
	}
}

func TestFeedbackMessageWithoutReplyEmail(t *testing.T) {
	m := FeedbackMessage("support@indifferent.fun", Feedback{Type: "weird", Message: "hi"})
	if m.ReplyTo != "" || !strings.Contains(m.Subject, "Other") {
		t.Fatalf("%+v", m)
	}
	if !strings.Contains(m.Text, "cannot be answered") {
		t.Fatal("text should say there is no reply address")
	}
}

func TestFeedbackMailerNeedsConfig(t *testing.T) {
	if err := (FeedbackMailer{}).SendFeedback(context.Background(), Feedback{Type: "bug", Message: "x"}); err == nil {
		t.Fatal("want an error")
	}
	c := &feedbackCapture{}
	if err := (FeedbackMailer{Mailer: c, To: "support@indifferent.fun"}).SendFeedback(context.Background(), Feedback{Type: "bug", Message: "x"}); err != nil || len(c.got) != 1 {
		t.Fatalf("%v %d", err, len(c.got))
	}
}
