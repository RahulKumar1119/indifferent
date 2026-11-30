package release

import (
	"context"
	"time"
)

// Public is an announcement as anyone may see it on What's New (#370): what an
// admin approved, and nothing about GitHub (no release id, no link, no names).
type Public struct {
	Version     string      `json:"version"`
	Title       string      `json:"title"`
	Summary     string      `json:"summary"`
	PublishedAt time.Time   `json:"publishedAt"`
	Highlights  []Highlight `json:"highlights"`
}

// Visible reports whether an announcement is shown on What's New: once an
// admin approved its words, whether or not it was emailed. Drafts are not
// shown (nobody has read them), nor skipped releases (an admin decided not to
// announce them). An approved announcement that is edited goes back to draft
// and disappears until it is approved again.
func Visible(a Announcement) bool {
	switch a.Status {
	case StatusApproved, StatusSending, StatusSent:
		return true
	}
	return false
}

// Published returns the visible announcements, newest release first.
func (st *Store) Published(ctx context.Context) ([]Public, error) {
	all, err := st.List(ctx)
	if err != nil {
		return nil, err
	}
	out := []Public{}
	for _, a := range all {
		if !Visible(a) {
			continue
		}
		hs := a.Content.Highlights
		if hs == nil {
			hs = []Highlight{}
		}
		out = append(out, Public{
			Version: a.Version, Title: a.Content.Title, Summary: a.Content.Summary,
			PublishedAt: a.PublishedAt, Highlights: hs,
		})
	}
	return out, nil
}
