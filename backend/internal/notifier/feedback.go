package notifier

import (
	"context"
	"fmt"
	"html"
	"strings"
	"time"
	"unicode"
)

// Feedback is one message from the site's feedback form. Every field is
// already validated by the API; the builders below still treat the text as
// untrusted when they put it in a subject line or an HTML body.
type Feedback struct {
	Type       string // bug, feature, tool or other
	Message    string
	ReplyEmail string // optional, a bare address
	Page       string // optional, a path on the site
	UserID     string // optional, set when the sender was signed in
	At         time.Time
}

var feedbackTypeLabels = map[string]string{
	"bug":     "Bug report",
	"feature": "Feature suggestion",
	"tool":    "New tool request",
	"other":   "Other",
}

// FeedbackTypeLabel returns the label for a type, and false for an unknown one.
func FeedbackTypeLabel(t string) (string, bool) {
	l, ok := feedbackTypeLabels[t]
	return l, ok
}

// FeedbackMailer sends each feedback message to the site owner.
type FeedbackMailer struct {
	Mailer Mailer
	To     string // for example support@indifferent.fun
}

// SendFeedback mails the feedback to the owner. A Mailer error is returned
// unchanged so the caller can tell a throttle from a rejection.
func (m FeedbackMailer) SendFeedback(ctx context.Context, f Feedback) error {
	if m.Mailer == nil || m.To == "" {
		return fmt.Errorf("feedback mailer is not configured")
	}
	_, err := m.Mailer.Send(ctx, FeedbackMessage(m.To, f))
	return err
}

// keepText removes control characters but keeps line breaks and tabs, so a
// multi-line report stays readable.
func keepText(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return r
		}
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
}

// FeedbackMessage builds the owner's email. The subject has the type and the
// start of the message on one line with control characters removed. A reply
// address, when given, becomes Reply-To so answering the email reaches the
// sender; the From address stays the site's own.
func FeedbackMessage(to string, f Feedback) Message {
	label, ok := FeedbackTypeLabel(f.Type)
	if !ok {
		label = "Other"
	}
	body := keepText(f.Message)
	preview := cleanField(f.Message)
	if r := []rune(preview); len(r) > 60 {
		preview = string(r[:60]) + "..."
	}
	subject := "Feedback: " + label
	if preview != "" {
		subject += ": " + preview
	}

	reply := cleanField(f.ReplyEmail)
	replyShown := reply
	if replyShown == "" {
		replyShown = "(none given)"
	}
	page := cleanField(f.Page)
	if page == "" {
		page = "(unknown)"
	}
	account := "not signed in"
	if f.UserID != "" {
		account = "signed in, user " + cleanField(f.UserID)
	}
	when := f.At.UTC().Format("2 Jan 2006, 15:04 UTC")

	rows := [][2]string{{"Type", label}, {"Reply email", replyShown}, {"Page", page}, {"Sender", account}, {"When", when}}

	var text, table strings.Builder
	text.WriteString("New feedback from indifferent.fun.\n\n")
	for _, r := range rows {
		fmt.Fprintf(&text, "%s: %s\n", r[0], r[1])
		fmt.Fprintf(&table, `<tr><th align="left" style="padding:4px 12px 4px 0">%s</th><td style="padding:4px 0">%s</td></tr>`,
			html.EscapeString(r[0]), html.EscapeString(r[1]))
	}
	text.WriteString("\n" + body + "\n")
	if reply != "" {
		text.WriteString("\nReply to this email to answer the sender.\n")
	} else {
		text.WriteString("\nThe sender left no email address, so this cannot be answered.\n")
	}
	page2 := `<!doctype html><html><body style="font-family:Arial,sans-serif;color:#1a1a1a">` +
		`<p>New feedback from indifferent.fun.</p><table>` + table.String() + `</table>` +
		`<pre style="white-space:pre-wrap;font-family:inherit;border-top:1px solid #ddd;padding-top:12px">` + html.EscapeString(body) + `</pre>` +
		`</body></html>`
	return Message{To: to, Subject: subject, Text: text.String(), HTML: page2, ReplyTo: reply}
}
