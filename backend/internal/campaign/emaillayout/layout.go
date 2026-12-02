// Package emaillayout renders promotional email (#370): one responsive HTML
// layout and a plain-text one, shared by every campaign so that each email
// carries the same unsubscribe footer.
package emaillayout

import (
	"bytes"
	htmltemplate "html/template"
	"strings"
	texttemplate "text/template"
	"unicode"

	"github.com/rahul/indifferent/backend/internal/campaign"
)

// Item is one block of an email: a title, a sentence or two and, optionally,
// a link.
type Item struct {
	Title string
	Text  string
	URL   string
	Link  string
}

// Email is the words of one email. Everything is plain text; the layouts
// escape it.
type Email struct {
	Subject   string
	Preheader string
	Heading   string
	Intro     []string
	Items     []Item
	Outro     []string
	CTALabel  string
	CTAURL    string
}

// view is what both layouts see.
type view struct {
	Email
	Greeting       string
	UnsubscribeURL string
	SettingsURL    string
	BaseURL        string
}

// maxNameRunes bounds the name in the greeting.
const maxNameRunes = 40

// GreetingName makes a stored display name safe to put in a greeting: no
// control characters (no line breaks to fake a paragraph in the text part), no
// characters that would read as a link or markup, at most 40 characters, and
// only the first word. html/template escapes the HTML part on top of this.
func GreetingName(name string) string {
	fields := strings.Fields(name)
	if len(fields) == 0 {
		return ""
	}
	var b strings.Builder
	n := 0
	for _, r := range fields[0] {
		if unicode.IsControl(r) || strings.ContainsRune("<>[]()/\\:@&\"'`", r) {
			continue
		}
		b.WriteRune(r)
		if n++; n == maxNameRunes {
			break
		}
	}
	return b.String()
}

// Render makes the email for one person, with links under base
// (https://indifferent.fun) and the person's unsubscribe link in the footer.
func Render(e Email, r campaign.Recipient, base string) (campaign.Content, error) {
	base = strings.TrimRight(base, "/")
	v := view{
		Email:          e,
		Greeting:       "Hi there,",
		UnsubscribeURL: r.UnsubscribeURL,
		SettingsURL:    base + "/profile/settings",
		BaseURL:        base,
	}
	if n := GreetingName(r.Name); n != "" {
		v.Greeting = "Hi " + n + ","
	}
	var html, text bytes.Buffer
	if err := htmlLayout.Execute(&html, v); err != nil {
		return campaign.Content{}, err
	}
	if err := textLayout.Execute(&text, v); err != nil {
		return campaign.Content{}, err
	}
	return campaign.Content{Subject: e.Subject, HTML: html.String(), Text: text.String()}, nil
}

// The HTML part: one 600px column of tables with inline styles, which is what
// mail clients render reliably (Gmail, Outlook and Apple Mail drop or ignore
// much of a <style> block). The one media query only tightens the padding on
// phones. No images, web fonts, tracking pixels or scripts.
var htmlLayout = htmltemplate.Must(htmltemplate.New("html").Parse(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="color-scheme" content="light">
<meta name="supported-color-schemes" content="light">
<title>{{.Subject}}</title>
<style>
@media (max-width: 620px) {
  .card { padding: 28px 20px !important; }
  .h1 { font-size: 26px !important; }
}
</style>
</head>
<body style="margin:0;padding:0;background-color:#FAF7F2;">
<div style="display:none;max-height:0;overflow:hidden;opacity:0;color:#FAF7F2;">{{.Preheader}}</div>
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0" style="background-color:#FAF7F2;">
<tr><td align="center" style="padding:24px 12px;">
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0" style="max-width:600px;">
<tr><td style="padding:0 4px 16px 4px;font-family:Outfit,Inter,-apple-system,'Segoe UI',Roboto,Arial,sans-serif;font-size:18px;font-weight:600;color:#1A1714;">
<a href="{{.BaseURL}}/" style="color:#1A1714;text-decoration:none;">Indifferent<span style="color:#A8481F;">.</span></a>
</td></tr>
<tr><td class="card" style="background-color:#FFFFFF;border:1px solid #E6E1D8;border-radius:12px;padding:40px 40px;font-family:Outfit,Inter,-apple-system,'Segoe UI',Roboto,Arial,sans-serif;color:#3E3A33;font-size:16px;line-height:1.6;">
<h1 class="h1" style="margin:0 0 20px 0;font-family:'Cormorant Garamond',Georgia,'Times New Roman',serif;font-weight:500;font-size:32px;line-height:1.15;color:#1A1714;">{{.Heading}}</h1>
<p style="margin:0 0 16px 0;">{{.Greeting}}</p>
{{- range .Intro}}
<p style="margin:0 0 16px 0;">{{.}}</p>
{{- end}}
{{- range .Items}}
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0" style="margin:0 0 12px 0;">
<tr><td style="padding:16px 18px;background-color:#F4EFE6;border-radius:8px;">
{{- if .Title}}
<p style="margin:0 0 4px 0;font-weight:600;color:#1A1714;">{{.Title}}</p>
{{- end}}
<p style="margin:0;font-size:15px;">{{.Text}}</p>
{{- if .URL}}
<p style="margin:8px 0 0 0;"><a href="{{.URL}}" style="font-size:15px;font-weight:600;color:#A8481F;text-decoration:underline;">{{.Link}}</a></p>
{{- end}}
</td></tr>
</table>
{{- end}}
{{- if .CTAURL}}
<table role="presentation" cellpadding="0" cellspacing="0" border="0" style="margin:24px 0 8px 0;">
<tr><td style="border-radius:999px;background-color:#BC5227;">
<a href="{{.CTAURL}}" style="display:inline-block;padding:14px 28px;font-weight:600;font-size:16px;color:#FFFBF6;text-decoration:none;border-radius:999px;">{{.CTALabel}}</a>
</td></tr>
</table>
{{- end}}
{{- range .Outro}}
<p style="margin:16px 0 0 0;">{{.}}</p>
{{- end}}
<p style="margin:24px 0 0 0;">The Indifferent team</p>
</td></tr>
<tr><td style="padding:20px 4px 0 4px;font-family:Outfit,Inter,-apple-system,'Segoe UI',Roboto,Arial,sans-serif;font-size:13px;line-height:1.6;color:#6B6560;">
You get this email because you asked Indifferent for product tips and updates. Emails about your own videos are separate.<br>
<a href="{{.UnsubscribeURL}}" style="color:#6B6560;text-decoration:underline;">Unsubscribe</a> &middot; <a href="{{.SettingsURL}}" style="color:#6B6560;text-decoration:underline;">Email settings</a> &middot; <a href="{{.BaseURL}}/privacy/" style="color:#6B6560;text-decoration:underline;">Privacy</a>
</td></tr>
</table>
</td></tr>
</table>
</body>
</html>
`))

// The plain-text part, for clients that show no HTML and for spam filters,
// which expect one.
var textLayout = texttemplate.Must(texttemplate.New("text").Parse(`{{.Heading}}

{{.Greeting}}
{{range .Intro}}
{{.}}
{{end}}{{range .Items}}
{{if .Title}}{{.Title}}
{{end}}{{.Text}}
{{if .URL}}{{.Link}}: {{.URL}}
{{end}}{{end}}{{if .CTAURL}}
{{.CTALabel}}: {{.CTAURL}}
{{end}}{{range .Outro}}
{{.}}
{{end}}
The Indifferent team

--
You get this email because you asked Indifferent for product tips and updates. Emails about your own videos are separate.
Unsubscribe: {{.UnsubscribeURL}}
Email settings: {{.SettingsURL}}
`))
