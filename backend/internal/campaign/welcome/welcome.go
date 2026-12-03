// Package welcome is the welcome sequence (#370): four emails of tips for a
// new account that asked for product emails, sent relative to the moment its
// address is known to be its owner's (sign-up for Google, the confirmation
// link for email and password), or to the moment a new account turns the
// Settings switch on.
//
//	day-1   +1 day    Getting started: a first Short or story video
//	day-3   +3 days   More tools
//	day-7   +7 days   Creator tips: hooks, captions, thumbnails, engagement
//	day-14  +14 days  What's new, and a question
//
// The welcome email itself is not part of it: every new account gets that one,
// consent or not, as an account email (notifier.AccountWelcomeMessage).
//
// The worker (internal/campaign) sends them and checks consent again before
// each one, so an unsubscribe stops the rest.
package welcome

import (
	"context"
	"strings"
	"time"

	"github.com/rahul/indifferent/backend/internal/campaign"
	"github.com/rahul/indifferent/backend/internal/campaign/emaillayout"
)

// Campaign is the campaign name: in keys, tags and metrics.
const Campaign = "welcome"

// Steps are the four emails and when each goes, after the start.
var Steps = []campaign.Step{
	{Name: "day-1", Delay: 24 * time.Hour},
	{Name: "day-3", Delay: 3 * 24 * time.Hour},
	{Name: "day-7", Delay: 7 * 24 * time.Hour},
	{Name: "day-14", Delay: 14 * 24 * time.Hour},
}

// Scheduler schedules the sequence for one person. It implements
// auth.WelcomeScheduler.
type Scheduler struct {
	Store   *campaign.Store
	Metrics *campaign.Metrics
}

// ScheduleWelcome writes the four messages. Scheduling the same person again
// writes nothing.
func (s Scheduler) ScheduleWelcome(ctx context.Context, userID string, start time.Time) error {
	n, err := s.Store.Schedule(ctx, userID, Campaign, start, Steps)
	s.Metrics.Scheduled(Campaign, n)
	return err
}

// Templates returns the four templates, with links under baseURL
// (https://indifferent.fun).
func Templates(baseURL string) campaign.Templates {
	base := strings.TrimRight(baseURL, "/")
	out := campaign.Templates{}
	for _, e := range emails(base) {
		e := e
		out[campaign.TemplateKey(Campaign, e.step)] = func(r campaign.Recipient) (campaign.Content, error) {
			return emaillayout.Render(emaillayout.Email{
				Subject: e.Subject, Preheader: e.Preheader, Heading: e.Heading,
				Intro: e.Intro, Items: e.Items, Outro: e.Outro, CTALabel: e.CTALabel, CTAURL: e.CTAURL,
			}, r, base)
		}
	}
	return out
}
