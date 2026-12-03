package notifier

import (
	"context"
	"strings"
	"testing"
)

func TestAccountWelcomeMessage_SaysTheAccountIsReadyAndLinksToTheStudio(t *testing.T) {
	msg, err := AccountWelcomeMessage("asha@example.com", "Asha Rao", "https://indifferent.fun/")
	if err != nil {
		t.Fatal(err)
	}
	if msg.To != "asha@example.com" || msg.Subject != "Welcome to Indifferent" {
		t.Errorf("to %q subject %q", msg.To, msg.Subject)
	}
	for name, body := range map[string]string{"text": msg.Text, "html": msg.HTML} {
		for _, want := range []string{"Welcome to Indifferent, Asha", "Your account is ready", "https://indifferent.fun/new", "AI Shorts", "Story to video", "Quiz video", "used to create an Indifferent account"} {
			if !strings.Contains(body, want) {
				t.Errorf("%s lacks %q", name, want)
			}
		}
		// An account email: no offers, no unsubscribe link, no tracking.
		for _, not := range []string{"unsubscribe", "offer", "?utm", "<img"} {
			if strings.Contains(strings.ToLower(body), not) {
				t.Errorf("%s contains %q", name, not)
			}
		}
		if strings.Contains(body, "—") {
			t.Errorf("%s has an em dash", name)
		}
	}
}

func TestAccountWelcomeMessage_GreetsOnlyByASafeFirstName(t *testing.T) {
	for in, want := range map[string]string{
		"":                      "Welcome to Indifferent\n",
		"   ":                   "Welcome to Indifferent\n",
		"राहुल कुमार":           "Welcome to Indifferent, राहुल\n",
		"<script>x</script>":    "Welcome to Indifferent\n",
		"me@example.com":        "Welcome to Indifferent\n",
		strings.Repeat("a", 40): "Welcome to Indifferent\n",
		"José":                  "Welcome to Indifferent, José\n",
	} {
		msg, err := AccountWelcomeMessage("x@example.com", in, "")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(msg.Text, want) {
			t.Errorf("name %q: text starts %q, want %q", in, strings.SplitN(msg.Text, "\n", 2)[0], strings.TrimSpace(want))
		}
		if strings.Contains(msg.HTML, "<script>") {
			t.Errorf("name %q reached the HTML unescaped", in)
		}
	}
}

func TestAccountWelcomeMailer_SendsThroughTheMailer(t *testing.T) {
	m := &recordingMailer{}
	if err := (AccountWelcomeMailer{Mailer: m, BaseURL: "https://indifferent.fun"}).SendAccountWelcome(context.Background(), "a@example.com", "A"); err != nil {
		t.Fatal(err)
	}
	if len(m.sent) != 1 || m.sent[0].To != "a@example.com" {
		t.Errorf("sent %v", m.sent)
	}
}
