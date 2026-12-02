package api

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/aws/aws-lambda-go/events"
)

// whatsNewTTL is how long one Lambda container reuses the What's New list
// before reading the table again. The page is public, so every visit must not
// cost a database read; an approval shows up within a minute.
const whatsNewTTL = time.Minute

// whatsNewCache holds the last answer of GET /whats-new.
type whatsNewCache struct {
	mu   sync.Mutex
	at   time.Time
	body string
}

// handleWhatsNew is GET /whats-new (#370): the release announcements an admin
// approved, newest first, for everyone, signed in or not. Nothing in it comes
// from GitHub unreviewed.
func (h *APIHandler) handleWhatsNew(ctx context.Context) (events.APIGatewayProxyResponse, error) {
	headers := corsHeaders()
	headers["Cache-Control"] = "public, max-age=60"
	if h.Releases == nil {
		// Not set up yet: an empty list, so the page simply says there is nothing new.
		return events.APIGatewayProxyResponse{StatusCode: http.StatusOK, Headers: headers, Body: `{"announcements":[]}`}, nil
	}
	c := &h.whatsNew
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.body != "" && time.Since(c.at) < whatsNewTTL {
		return events.APIGatewayProxyResponse{StatusCode: http.StatusOK, Headers: headers, Body: c.body}, nil
	}
	list, err := h.Releases.Published(ctx)
	if err != nil {
		log.Printf("whats_new_failed err=%v", err)
		if c.body != "" {
			// A stale list beats an error page.
			return events.APIGatewayProxyResponse{StatusCode: http.StatusOK, Headers: headers, Body: c.body}, nil
		}
		return errorResponse(http.StatusServiceUnavailable, "UNAVAILABLE", "What's New is not available right now"), nil
	}
	raw, _ := json.Marshal(map[string]any{"announcements": list})
	c.body, c.at = string(raw), time.Now()
	return events.APIGatewayProxyResponse{StatusCode: http.StatusOK, Headers: headers, Body: c.body}, nil
}
