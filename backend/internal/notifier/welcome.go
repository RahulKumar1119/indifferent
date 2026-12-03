package notifier

import (
	"bytes"
	"context"
	"fmt"
	htmltemplate "html/template"
	"strings"
	texttemplate "text/template"
)

// AccountWelcomeMailer sends the one welcome email every new account gets,
// whether or not it asked for product emails. It is an account email, like the
// confirmation email: it says the account is ready and how to make a first
// video, and carries no offers or feature news, so it needs no consent and no
// unsubscribe link. The optional tips that follow it are promotional email
// (internal/campaign/welcome) and need consent.
//
// It satisfies auth.AccountWelcomer without importing that package.
type AccountWelcomeMailer struct {
	Mailer Mailer
	// BaseURL is the site, https://indifferent.fun.
	BaseURL string
}

// SendAccountWelcome mails the welcome to the address.
func (m AccountWelcomeMailer) SendAccountWelcome(ctx context.Context, to, name string) error {
	msg, err := AccountWelcomeMessage(to, name, m.BaseURL)
	if err != nil {
		return err
	}
	_, err = m.Mailer.Send(ctx, msg)
	return err
}

type accountWelcomeData struct {
	Heading string
	Intro   string
	Ways    []welcomeWay
	Button  string
	URL     string
}

type welcomeWay struct {
	Have string
	Get  string
}

// AccountWelcomeMessage builds the welcome email. The name is only used for
// the greeting, and only its first word.
func AccountWelcomeMessage(to, name, baseURL string) (Message, error) {
	base := strings.TrimRight(baseURL, "/")
	if base == "" {
		base = "https://indifferent.fun"
	}
	heading := "Welcome to Indifferent"
	if first := firstName(name); first != "" {
		heading = "Welcome to Indifferent, " + first
	}
	d := accountWelcomeData{
		Heading: heading,
		Intro:   "Your account is ready. To make your first video, open the studio and start from what you already have:",
		Ways: []welcomeWay{
			{Have: "A long video or recording", Get: "AI Shorts finds the best moments and cuts them into vertical clips with captions."},
			{Have: "A story or a few paragraphs", Get: "Story to video plans the scenes and narrates them."},
			{Have: "A TXT file of quiz questions", Get: "Quiz video turns them into a narrated video with answer reveals."},
		},
		Button: "Make your first video",
		URL:    base + "/new",
	}
	var text, html bytes.Buffer
	if err := welcomeText.Execute(&text, d); err != nil {
		return Message{}, fmt.Errorf("render welcome text: %w", err)
	}
	if err := welcomeHTML.Execute(&html, d); err != nil {
		return Message{}, fmt.Errorf("render welcome html: %w", err)
	}
	return Message{To: to, Subject: "Welcome to Indifferent", Text: text.String(), HTML: html.String()}, nil
}

// firstName is the first word of a display name, kept short and free of
// anything that is not a letter, a mark, a digit, a hyphen or an apostrophe.
// An empty or odd name greets nobody by name.
func firstName(name string) string {
	fields := strings.Fields(name)
	if len(fields) == 0 {
		return ""
	}
	first := fields[0]
	if strings.ContainsAny(first, "@<>&\"/\\:") || len([]rune(first)) > 30 {
		return ""
	}
	return first
}

const welcomeFooter = "You are getting this email once, because this address was used to create an Indifferent account. If that was not you, reply to this email and we will remove the account."

var welcomeText = texttemplate.Must(texttemplate.New("text").Parse(
	`{{.Heading}}

{{.Intro}}
{{range .Ways}}
- {{.Have}}: {{.Get}}{{end}}

{{.Button}}:
{{.URL}}

` + welcomeFooter + `
`))

var welcomeHTML = htmltemplate.Must(htmltemplate.New("html").Parse(
	`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Heading}}</title>
</head>
<body style="margin:0;padding:0;background:#FAF7F2;">
<div style="max-width:600px;margin:0 auto;padding:32px 24px;color:#1A1714;font-family:Georgia,'Times New Roman',serif;">
<p style="margin:0 0 24px;font-family:Arial,Helvetica,sans-serif;font-size:14px;letter-spacing:0.04em;color:#6B6560;">Indifferent</p>
<h1 style="margin:0 0 16px;font-size:28px;line-height:1.25;font-weight:normal;color:#1A1714;">{{.Heading}}</h1>
<p style="margin:0 0 16px;font-family:Arial,Helvetica,sans-serif;font-size:16px;line-height:1.5;color:#1A1714;">{{.Intro}}</p>
<ul style="margin:0 0 28px;padding-left:20px;font-family:Arial,Helvetica,sans-serif;font-size:16px;line-height:1.5;color:#1A1714;">
{{range .Ways}}<li style="margin:0 0 8px;"><strong>{{.Have}}.</strong> {{.Get}}</li>
{{end}}</ul>
<p style="margin:0 0 32px;"><a href="{{.URL}}" style="display:inline-block;padding:14px 24px;background:#1A1714;color:#FAF7F2;text-decoration:none;border-radius:999px;font-family:Arial,Helvetica,sans-serif;font-size:16px;font-weight:bold;">{{.Button}}</a></p>
<p style="margin:0;padding-top:16px;border-top:1px solid #DDD6CA;font-family:Arial,Helvetica,sans-serif;font-size:13px;line-height:1.5;color:#6B6560;">` + welcomeFooter + `</p>
</div>
</body>
</html>
`))
