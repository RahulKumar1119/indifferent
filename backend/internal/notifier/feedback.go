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
	// RequestID is the API request's id, to find its log lines.
	RequestID string
	// Client describes the sender's browser and device. All optional.
	Client FeedbackClient
	// Account summarises a signed-in sender's account; nil when not signed in.
	// AccountError says why it could not be read, when that happened.
	Account      *FeedbackAccount
	AccountError string
}

// FeedbackClient is what the browser said about itself.
type FeedbackClient struct {
	Browser   string // "Chrome 131 on Android", read from the user agent
	UserAgent string // the raw user agent, cut short
	Screen    string // "390x844"
	Viewport  string // "390x700"
	Language  string // "en-IN"
	TimeZone  string // "Asia/Kolkata"
	Theme     string // "light" or "dark"
	Country   string // from the CDN, when it says
}

// FeedbackAccount is a short summary of a signed-in sender's account.
type FeedbackAccount struct {
	Email     string
	Name      string
	SignIn    string // "Google" or "email and password"
	Joined    string // "2026-11-08"
	Confirmed string // "yes", "no" or "not recorded"
	// Usage is one line per tool, in a fixed order, e.g. "Story videos: 3 (2 completed, 1 failed)".
	Usage []string
	// Recent is the newest few items, newest first, e.g.
	// "Story video 01a2... failed (MEDIA_TEMPORARY), 9 Dec 03:10 UTC".
	Recent []string
	// Truncated is true when the account has more items than were read.
	Truncated bool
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
	sections := []feedbackSection{{"", [][2]string{
		{"Type", label}, {"Reply email", replyShown}, {"Page", page}, {"Sender", account}, {"When", when},
	}}}
	if f.UserID != "" {
		sections = append(sections, accountSection(f.Account, f.AccountError))
	}
	sections = append(sections, clientSection(f.Client, f.RequestID))

	var text, htm strings.Builder
	text.WriteString("New feedback from indifferent.fun.\n\nMessage\n" + body + "\n")
	for _, sec := range sections {
		text.WriteString("\n")
		if sec.title != "" {
			fmt.Fprintf(&text, "%s\n", sec.title)
			fmt.Fprintf(&htm, `<h3 style="margin:16px 0 4px;font-size:14px">%s</h3>`, html.EscapeString(sec.title))
		}
		htm.WriteString("<table>")
		for _, r := range sec.rows {
			// Later lines of a multi-line value are indented under the first.
			fmt.Fprintf(&text, "%s: %s\n", r[0], strings.ReplaceAll(r[1], "\n", "\n    "))
			fmt.Fprintf(&htm, `<tr><th align="left" valign="top" style="padding:4px 12px 4px 0">%s</th><td style="padding:4px 0">%s</td></tr>`,
				html.EscapeString(r[0]), strings.ReplaceAll(html.EscapeString(r[1]), "\n", "<br>"))
		}
		htm.WriteString("</table>")
	}
	if reply != "" {
		text.WriteString("\nReply to this email to answer the sender.\n")
	} else {
		text.WriteString("\nThe sender left no email address, so this cannot be answered.\n")
	}
	page2 := `<!doctype html><html><body style="font-family:Arial,sans-serif;color:#1a1a1a">` +
		`<p>New feedback from indifferent.fun.</p>` +
		`<pre style="white-space:pre-wrap;font-family:inherit;font-size:15px;border:1px solid #ddd;border-radius:6px;padding:12px">` + html.EscapeString(body) + `</pre>` +
		htm.String() +
		`</body></html>`
	return Message{To: to, Subject: subject, Text: text.String(), HTML: page2, ReplyTo: reply}
}

type feedbackSection struct {
	title string
	rows  [][2]string
}

// orNone shows a missing value plainly instead of an empty cell.
func orNone(v string) string {
	v = cleanField(v)
	if v == "" {
		return "(not given)"
	}
	return v
}

func accountSection(a *FeedbackAccount, readErr string) feedbackSection {
	sec := feedbackSection{title: "Account"}
	if a == nil {
		why := cleanField(readErr)
		if why == "" {
			why = "could not be read"
		}
		sec.rows = [][2]string{{"Details", why}}
		return sec
	}
	sec.rows = [][2]string{
		{"Email", orNone(a.Email)}, {"Name", orNone(a.Name)}, {"Signs in with", orNone(a.SignIn)},
		{"Joined", orNone(a.Joined)}, {"Email confirmed", orNone(a.Confirmed)},
	}
	usage := "nothing made yet"
	if len(a.Usage) > 0 {
		lines := make([]string, len(a.Usage))
		for i, u := range a.Usage {
			lines[i] = cleanField(u)
		}
		usage = strings.Join(lines, "\n")
	}
	if a.Truncated {
		usage += "\n(more items than were read)"
	}
	sec.rows = append(sec.rows, [2]string{"Usage", usage})
	if len(a.Recent) > 0 {
		lines := make([]string, len(a.Recent))
		for i, r := range a.Recent {
			lines[i] = cleanField(r)
		}
		sec.rows = append(sec.rows, [2]string{"Latest", strings.Join(lines, "\n")})
	}
	return sec
}

func clientSection(c FeedbackClient, requestID string) feedbackSection {
	rows := [][2]string{
		{"Browser", orNone(c.Browser)},
		{"Screen", orNone(c.Screen)},
		{"Window", orNone(c.Viewport)},
		{"Language", orNone(c.Language)},
		{"Time zone", orNone(c.TimeZone)},
		{"Theme", orNone(c.Theme)},
	}
	if v := cleanField(c.Country); v != "" {
		rows = append(rows, [2]string{"Country", v})
	}
	rows = append(rows, [2]string{"User agent", orNone(c.UserAgent)})
	if v := cleanField(requestID); v != "" {
		rows = append(rows, [2]string{"Request id", v})
	}
	return feedbackSection{title: "Browser and device", rows: rows}
}
