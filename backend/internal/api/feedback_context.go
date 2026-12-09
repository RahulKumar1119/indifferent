package api

import (
	"context"
	"fmt"
	"log"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	dbtypes "github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/rahul/indifferent/backend/internal/notifier"
)

// What a feedback email says about where it came from, so a bug report can be
// acted on without a round of questions: the sender's browser and device and,
// when they are signed in, a short summary of their account and its newest
// items. Nothing here is required: a value the browser does not send, or an
// account that cannot be read in time, is shown as missing and the message is
// still sent.

const (
	// feedbackAccountTimeout bounds the account reads; the email goes out without them after that.
	feedbackAccountTimeout = 2 * time.Second
	// feedbackMaxItems is how many of a sender's items are read (two pages of the projects table at most).
	feedbackMaxItems = 400
	// feedbackRecent is how many of the newest items are listed.
	feedbackRecent = 5
)

// feedbackClientIn is what the form sends about the browser.
type feedbackClientIn struct {
	Screen   string `json:"screen"`
	Viewport string `json:"viewport"`
	Language string `json:"language"`
	TimeZone string `json:"timeZone"`
	Theme    string `json:"theme"`
}

var (
	sizeRe     = regexp.MustCompile(`^[0-9]{1,5}x[0-9]{1,5}$`)
	languageRe = regexp.MustCompile(`^[A-Za-z]{2,3}(-[A-Za-z0-9]{1,8}){0,3}$`)
	timeZoneRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_+\-/]{0,63}$`)
	countryRe  = regexp.MustCompile(`^[A-Z]{2}$`)
)

// keepIf returns s when it matches re, and "" otherwise: a value the page did
// not write is dropped rather than shown.
func keepIf(re *regexp.Regexp, s string) string {
	s = strings.TrimSpace(s)
	if re.MatchString(s) {
		return s
	}
	return ""
}

// feedbackClient builds the browser details from the form and the request.
func feedbackClient(req events.APIGatewayProxyRequest, in feedbackClientIn) notifier.FeedbackClient {
	ua := strings.TrimSpace(header(req, "User-Agent"))
	theme := ""
	if in.Theme == "light" || in.Theme == "dark" {
		theme = in.Theme
	}
	return notifier.FeedbackClient{
		Browser:   browserName(ua),
		UserAgent: ua,
		Screen:    keepIf(sizeRe, in.Screen),
		Viewport:  keepIf(sizeRe, in.Viewport),
		Language:  keepIf(languageRe, in.Language),
		TimeZone:  keepIf(timeZoneRe, in.TimeZone),
		Theme:     theme,
		Country:   keepIf(countryRe, header(req, "CloudFront-Viewer-Country")),
	}
}

var (
	uaVersion = func(name string) *regexp.Regexp { return regexp.MustCompile(name + `/([0-9]+)`) }
	uaEdge    = uaVersion(`Edg(?:e|A|iOS)?`)
	uaOpera   = uaVersion(`(?:OPR|Opera)`)
	uaSamsung = uaVersion(`SamsungBrowser`)
	uaFirefox = uaVersion(`(?:Firefox|FxiOS)`)
	uaChrome  = uaVersion(`(?:Chrome|CriOS)`)
	uaSafari  = uaVersion(`Version`)
	uaAndroid = regexp.MustCompile(`Android ([0-9]+)`)
	uaIOS     = regexp.MustCompile(`(?:iPhone|CPU) OS ([0-9]+)`)
)

// browserName turns a user agent into "Chrome 131 on Android 14". It knows the
// common browsers; anything else is "" and the raw user agent still goes in
// the email.
func browserName(ua string) string {
	if ua == "" {
		return ""
	}
	pick := func(re *regexp.Regexp, name string) string {
		if m := re.FindStringSubmatch(ua); m != nil {
			return name + " " + m[1]
		}
		return ""
	}
	browser := ""
	for _, try := range []func() string{
		func() string { return pick(uaEdge, "Edge") },
		func() string { return pick(uaOpera, "Opera") },
		func() string { return pick(uaSamsung, "Samsung Internet") },
		func() string { return pick(uaFirefox, "Firefox") },
		func() string { return pick(uaChrome, "Chrome") },
		func() string {
			if strings.Contains(ua, "Safari/") {
				return pick(uaSafari, "Safari")
			}
			return ""
		},
	} {
		if browser = try(); browser != "" {
			break
		}
	}
	os := ""
	switch {
	case uaAndroid.MatchString(ua):
		os = "Android " + uaAndroid.FindStringSubmatch(ua)[1]
	case strings.Contains(ua, "iPad"):
		os = "iPadOS"
		if m := uaIOS.FindStringSubmatch(ua); m != nil {
			os += " " + m[1]
		}
	case strings.Contains(ua, "iPhone"):
		os = "iOS"
		if m := uaIOS.FindStringSubmatch(ua); m != nil {
			os += " " + m[1]
		}
	case strings.Contains(ua, "Windows"):
		os = "Windows"
	case strings.Contains(ua, "Mac OS X"):
		os = "macOS"
	case strings.Contains(ua, "CrOS"):
		os = "ChromeOS"
	case strings.Contains(ua, "Linux"):
		os = "Linux"
	}
	switch {
	case browser != "" && os != "":
		return browser + " on " + os
	case browser != "":
		return browser
	default:
		return os
	}
}

// feedbackKinds names each kind of item in the projects table, in the order the
// email lists them.
var feedbackKinds = []struct{ prefix, plural, one string }{
	{"STORYPLAN#", "Story plans", "Story plan"},
	{"STORYVIDEO#", "Story videos", "Story video"},
	{"SHORTS#", "AI Shorts", "Short"},
	{"PROJECT#", "Quiz projects", "Quiz project"},
	{"THUMBS#", "Thumbnail sets", "Thumbnail set"},
}

// feedbackAccount reads a signed-in sender's profile and items. The second
// value is a reason to show instead, when it could not.
func (h *APIHandler) feedbackAccount(ctx context.Context, userID string) (*notifier.FeedbackAccount, string) {
	if h.DB == nil || h.UsersTable == "" {
		return nil, "account details are not available here"
	}
	ctx, cancel := context.WithTimeout(ctx, feedbackAccountTimeout)
	defer cancel()
	profile, err := h.loadProfile(ctx, userID)
	if err != nil {
		log.Printf("feedback_account_read_failed part=profile err=%v", err)
		return nil, "could not be read"
	}
	if len(profile) == 0 {
		return nil, "no profile found for this user"
	}
	a := &notifier.FeedbackAccount{
		Email:     stringAttr(profile, "email"),
		Name:      stringAttr(profile, "name"),
		SignIn:    "Google",
		Joined:    dateOnly(stringAttr(profile, "createdAt")),
		Confirmed: "not recorded",
	}
	if _, ok := profile["passwordHash"]; ok {
		a.SignIn = "email and password"
	}
	if v, ok := profile["emailVerified"].(*dbtypes.AttributeValueMemberBOOL); ok {
		a.Confirmed = map[bool]string{true: "yes", false: "no"}[v.Value]
	}
	if h.TableName == "" {
		return a, ""
	}
	items, truncated, err := h.feedbackItems(ctx, userID)
	if err != nil {
		log.Printf("feedback_account_read_failed part=items err=%v", err)
		a.Usage = []string{"(the items could not be read)"}
		return a, ""
	}
	a.Truncated = truncated
	a.Usage, a.Recent = summariseItems(items)
	return a, ""
}

type feedbackItem struct {
	kind, id, status, code, at string
}

func (h *APIHandler) feedbackItems(ctx context.Context, userID string) ([]feedbackItem, bool, error) {
	var out []feedbackItem
	var start map[string]dbtypes.AttributeValue
	for {
		res, err := h.DB.Query(ctx, &dynamodb.QueryInput{
			TableName:                 aws.String(h.TableName),
			KeyConditionExpression:    aws.String("PK = :pk"),
			ExpressionAttributeValues: map[string]dbtypes.AttributeValue{":pk": &dbtypes.AttributeValueMemberS{Value: "USER#" + userID}},
			ProjectionExpression:      aws.String("SK, #s, errorCode, createdAt, updatedAt"),
			ExpressionAttributeNames:  map[string]string{"#s": "status"},
			ExclusiveStartKey:         start,
			Limit:                     aws.Int32(feedbackMaxItems / 2),
		})
		if err != nil {
			return nil, false, err
		}
		for _, it := range res.Items {
			sk := stringAttr(it, "SK")
			for _, k := range feedbackKinds {
				if strings.HasPrefix(sk, k.prefix) {
					at := stringAttr(it, "updatedAt")
					if at == "" {
						at = stringAttr(it, "createdAt")
					}
					out = append(out, feedbackItem{kind: k.prefix, id: strings.TrimPrefix(sk, k.prefix), status: stringAttr(it, "status"), code: stringAttr(it, "errorCode"), at: at})
					break
				}
			}
		}
		start = res.LastEvaluatedKey
		if len(start) == 0 {
			return out, false, nil
		}
		if len(out) >= feedbackMaxItems {
			return out, true, nil
		}
	}
}

// summariseItems gives one usage line per kind that has items, and the newest few.
func summariseItems(items []feedbackItem) (usage, recent []string) {
	for _, k := range feedbackKinds {
		byStatus := map[string]int{}
		n := 0
		for _, it := range items {
			if it.kind == k.prefix {
				n++
				s := it.status
				if s == "" {
					s = "unknown"
				}
				byStatus[s]++
			}
		}
		if n == 0 {
			continue
		}
		statuses := make([]string, 0, len(byStatus))
		for s := range byStatus {
			statuses = append(statuses, s)
		}
		sort.Slice(statuses, func(i, j int) bool {
			if byStatus[statuses[i]] != byStatus[statuses[j]] {
				return byStatus[statuses[i]] > byStatus[statuses[j]]
			}
			return statuses[i] < statuses[j]
		})
		parts := make([]string, len(statuses))
		for i, s := range statuses {
			parts[i] = fmt.Sprintf("%d %s", byStatus[s], s)
		}
		usage = append(usage, fmt.Sprintf("%s: %d (%s)", k.plural, n, strings.Join(parts, ", ")))
	}
	sorted := append([]feedbackItem(nil), items...)
	// RFC 3339 times in UTC sort as text; an item without one goes last.
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].at > sorted[j].at })
	for i := 0; i < len(sorted) && i < feedbackRecent; i++ {
		it := sorted[i]
		name := it.kind
		for _, k := range feedbackKinds {
			if k.prefix == it.kind {
				name = k.one
			}
		}
		line := name + " " + it.id
		if it.status != "" {
			line += ", " + it.status
		}
		if it.code != "" {
			line += " (" + it.code + ")"
		}
		if t, err := time.Parse(time.RFC3339Nano, it.at); err == nil {
			line += ", " + t.UTC().Format("2 Jan 15:04 UTC")
		}
		recent = append(recent, line)
	}
	return usage, recent
}

func dateOnly(s string) string {
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t.UTC().Format("2006-01-02")
	}
	return ""
}
