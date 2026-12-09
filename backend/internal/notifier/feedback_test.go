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

func fullFeedback() Feedback {
	return Feedback{
		Type: "bug", Message: "The video stopped at Preparing.\nScene 3 never loads.", ReplyEmail: "asha@example.org", Page: "/story/p1/",
		UserID: "u-1", At: time.Date(2026, 12, 9, 3, 24, 0, 0, time.UTC), RequestID: "req-123",
		Client: FeedbackClient{Browser: "Chrome 131 on Android 14", UserAgent: "Mozilla/5.0 (Linux; Android 14)", Screen: "390x844", Viewport: "390x700",
			Language: "en-IN", TimeZone: "Asia/Kolkata", Theme: "dark", Country: "IN"},
		Account: &FeedbackAccount{Email: "asha@example.org", Name: "Asha <b>", SignIn: "Google", Joined: "2026-11-08", Confirmed: "yes",
			Usage:  []string{"Story plans: 2 (2 ready)", "Story videos: 1 (1 failed)"},
			Recent: []string{"Story video v2, failed (MEDIA_TEMPORARY), 9 Dec 03:10 UTC"}},
	}
}

func TestFeedbackMessageHasTheAccountAndTheBrowser(t *testing.T) {
	m := FeedbackMessage("support@indifferent.fun", fullFeedback())
	for _, want := range []string{
		"Sender: signed in, user u-1", "\nAccount\n", "Email: asha@example.org", "Signs in with: Google", "Joined: 2026-11-08", "Email confirmed: yes",
		"Usage: Story plans: 2 (2 ready)\n    Story videos: 1 (1 failed)", "Latest: Story video v2, failed (MEDIA_TEMPORARY), 9 Dec 03:10 UTC",
		"\nBrowser and device\n", "Browser: Chrome 131 on Android 14", "Screen: 390x844", "Window: 390x700", "Language: en-IN",
		"Time zone: Asia/Kolkata", "Theme: dark", "Country: IN", "User agent: Mozilla/5.0 (Linux; Android 14)", "Request id: req-123",
		"New feedback from indifferent.fun.\n\nMessage\nThe video stopped at Preparing.\nScene 3 never loads.\n\nType: Bug report",
	} {
		if !strings.Contains(m.Text, want) {
			t.Errorf("text lacks %q:\n%s", want, m.Text)
		}
	}
	if strings.Contains(m.HTML, "Asha <b>") || !strings.Contains(m.HTML, "Asha &lt;b&gt;") {
		t.Fatal("account values are not escaped in the html")
	}
	if !strings.Contains(m.HTML, "Story plans: 2 (2 ready)<br>Story videos: 1 (1 failed)") {
		t.Fatalf("usage lines are not separate in the html: %s", m.HTML)
	}
	// The message comes first in the html, before the details.
	if strings.Index(m.HTML, "Scene 3 never loads") > strings.Index(m.HTML, "Browser and device") {
		t.Fatal("the message should be above the details")
	}
}

func TestFeedbackMessageSignedOutHasNoAccountSection(t *testing.T) {
	f := fullFeedback()
	f.UserID, f.Account = "", nil
	f.Client = FeedbackClient{}
	m := FeedbackMessage("support@indifferent.fun", f)
	if strings.Contains(m.Text, "\nAccount\n") {
		t.Fatal("no account section for a signed-out sender")
	}
	if !strings.Contains(m.Text, "Browser: (not given)") || strings.Contains(m.Text, "Country:") {
		t.Fatalf("missing client values: %s", m.Text)
	}
}

func TestFeedbackMessageSaysWhyTheAccountIsMissing(t *testing.T) {
	f := fullFeedback()
	f.Account, f.AccountError = nil, "could not be read"
	m := FeedbackMessage("support@indifferent.fun", f)
	if !strings.Contains(m.Text, "\nAccount\nDetails: could not be read\n") {
		t.Fatal(m.Text)
	}
	f.Account = &FeedbackAccount{Email: "a@example.org", Truncated: true}
	m = FeedbackMessage("support@indifferent.fun", f)
	if !strings.Contains(m.Text, "Usage: nothing made yet\n    (more items than were read)") || !strings.Contains(m.Text, "Name: (not given)") {
		t.Fatal(m.Text)
	}
}

func TestPrintFeedbackSample(t *testing.T) {
	if testing.Short() {
		t.Skip()
	}
	m := FeedbackMessage("support@indifferent.fun", fullFeedback())
	t.Logf("SUBJECT %s\n%s", m.Subject, m.Text)
}
