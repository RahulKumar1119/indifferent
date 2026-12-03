package api

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/aws/aws-lambda-go/events"

	"github.com/rahul/indifferent/backend/internal/campaign"
	"github.com/rahul/indifferent/backend/internal/marketingprefs"
	"github.com/rahul/indifferent/backend/internal/models"
	"github.com/rahul/indifferent/backend/internal/notifyprefs"
)

// unsubscribePage is the page the link in a promotional email opens. A mail
// client that opens the List-Unsubscribe address instead of POSTing to it is
// sent there too.
const unsubscribePage = "https://indifferent.fun/unsubscribe"

// maxUnsubscribeBody bounds the public endpoint's request body.
const maxUnsubscribeBody = 1024

// MarketingSettings is the response of GET and PUT /settings/marketing.
type MarketingSettings struct {
	// Subscribed is true when promotional email may go to this account.
	Subscribed bool `json:"subscribed"`
	// EmailVerified is false when nothing can be sent to the address yet
	// (see notifyprefs.EmailVerified); the choice is stored either way.
	EmailVerified bool `json:"emailVerified"`
}

// handleUnsubscribe is POST /unsubscribe. It needs no sign-in: the signed
// token names the account. Two callers use it:
//
//   - a mail client's one-click unsubscribe (RFC 8058): the token is in the
//     query (?t=, from the List-Unsubscribe header) and the body is the form
//     "List-Unsubscribe=One-Click";
//   - our /unsubscribe page, after the person presses the button: JSON
//     {"token": "..."}.
//
// It always answers the same way for a valid token, whether or not the
// account was subscribed or still exists.
func (h *APIHandler) handleUnsubscribe(ctx context.Context, req events.APIGatewayProxyRequest) (events.APIGatewayProxyResponse, error) {
	if h.Unsubscribe == nil || h.UsersTable == "" {
		return errorResponse(http.StatusServiceUnavailable, "NOT_CONFIGURED", "Unsubscribing is not available right now. Email support@indifferent.fun and we will do it for you."), nil
	}
	body := req.Body
	if req.IsBase64Encoded {
		raw, err := base64.StdEncoding.DecodeString(body)
		if err != nil {
			return errorResponse(http.StatusBadRequest, "INVALID_BODY", "Invalid request body"), nil
		}
		body = string(raw)
	}
	if len(body) > maxUnsubscribeBody {
		return errorResponse(http.StatusBadRequest, "INVALID_BODY", "Invalid request body"), nil
	}

	token, source := "", campaign.SourceLink
	if t := req.QueryStringParameters["t"]; t != "" {
		// One-click: the body carries no token, only the RFC 8058 marker.
		token, source = t, campaign.SourceOneClick
	} else {
		var in struct {
			Token string `json:"token"`
		}
		if json.Unmarshal([]byte(body), &in) != nil {
			return errorResponse(http.StatusBadRequest, "INVALID_BODY", "Invalid request body"), nil
		}
		token = in.Token
	}
	userID, err := h.Unsubscribe.Verify(strings.TrimSpace(token))
	if err != nil {
		return errorResponse(http.StatusBadRequest, "INVALID_TOKEN", "This unsubscribe link is not valid. Open the whole link from the email, or turn promotional email off on your Settings page."), nil
	}

	if err := h.unsubscribe(ctx, userID, source); err != nil {
		log.Printf("unsubscribe_failed user=%s source=%s err=%v", userID, source, err)
		return errorResponse(http.StatusInternalServerError, "UNSUBSCRIBE_FAILED", "We could not unsubscribe you just now. Please try again in a minute."), nil
	}
	return jsonResponse(http.StatusOK, map[string]bool{"unsubscribed": true}), nil
}

// unsubscribe withdraws consent, then cancels the person's scheduled
// promotional email. The order matters: the worker reads the profile after
// claiming a message, so once the profile says no, a message claimed at any
// later moment is skipped, cancelled here or not. A failed cancel is only
// logged for that reason.
func (h *APIHandler) unsubscribe(ctx context.Context, userID, source string) error {
	now := time.Now()
	changed, err := marketingprefs.Unsubscribe(ctx, h.DB, h.UsersTable, userID, now)
	if errors.Is(err, marketingprefs.ErrNoProfile) {
		// The account is gone; there is nobody left to email.
		log.Printf("unsubscribe user=%s source=%s result=no_profile", userID, source)
		return nil
	}
	if err != nil {
		return err
	}
	if changed {
		h.CampaignMetrics.Unsubscribed(source)
	}
	cancelled := 0
	if h.Campaigns != nil {
		cancelled, err = h.Campaigns.CancelPending(ctx, userID, now)
		if err != nil {
			log.Printf("unsubscribe_cancel_failed user=%s cancelled=%d err=%v", userID, cancelled, err)
		}
		h.CampaignMetrics.Cancelled(cancelled)
	}
	log.Printf("unsubscribe user=%s source=%s changed=%v cancelled=%d", userID, source, changed, cancelled)
	return nil
}

// handleUnsubscribeRedirect is GET /unsubscribe. A mail client that opens the
// List-Unsubscribe address in a browser lands on our page, which asks before
// doing anything. A GET never unsubscribes: link scanners and previews fetch
// links in mail by themselves.
func (h *APIHandler) handleUnsubscribeRedirect(req events.APIGatewayProxyRequest) (events.APIGatewayProxyResponse, error) {
	target := unsubscribePage
	if t := req.QueryStringParameters["t"]; t != "" && len(t) <= maxUnsubscribeBody {
		target += "?t=" + url.QueryEscape(t)
	}
	headers := corsHeaders()
	headers["Location"] = target
	headers["Cache-Control"] = "no-store"
	headers["Referrer-Policy"] = "no-referrer"
	return events.APIGatewayProxyResponse{StatusCode: http.StatusFound, Headers: headers}, nil
}

func (h *APIHandler) marketingSettings(ctx context.Context, userID string) (MarketingSettings, bool, error) {
	item, err := h.loadProfile(ctx, userID)
	if err != nil || item == nil {
		return MarketingSettings{}, item != nil, err
	}
	return MarketingSettings{Subscribed: marketingprefs.MaySend(item), EmailVerified: notifyprefs.EmailVerified(item)}, true, nil
}

// handleGetMarketingSettings is GET /settings/marketing.
func (h *APIHandler) handleGetMarketingSettings(ctx context.Context, req events.APIGatewayProxyRequest, claims *models.JWTClaims) (events.APIGatewayProxyResponse, error) {
	if h.UsersTable == "" {
		return errorResponse(http.StatusInternalServerError, "NOT_CONFIGURED", "User profiles are not enabled"), nil
	}
	s, found, err := h.marketingSettings(ctx, claims.UserID)
	if err != nil {
		return errorResponse(http.StatusInternalServerError, "DB_ERROR", "Failed to load your email settings"), nil
	}
	if !found {
		return errorResponse(http.StatusNotFound, "USER_NOT_FOUND", "User profile not found"), nil
	}
	return jsonResponse(http.StatusOK, s), nil
}

// handleUpdateMarketingSettings is PUT /settings/marketing with
// {"subscribed": true|false}. Turning it on is consent given now, from the
// Settings page; turning it off is an unsubscribe like any other.
func (h *APIHandler) handleUpdateMarketingSettings(ctx context.Context, req events.APIGatewayProxyRequest, claims *models.JWTClaims) (events.APIGatewayProxyResponse, error) {
	if h.UsersTable == "" {
		return errorResponse(http.StatusInternalServerError, "NOT_CONFIGURED", "User profiles are not enabled"), nil
	}
	var body struct {
		Subscribed *bool `json:"subscribed"`
	}
	dec := json.NewDecoder(bytes.NewReader([]byte(req.Body)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil || dec.More() || body.Subscribed == nil {
		return errorResponse(http.StatusBadRequest, "INVALID_BODY", "Body must be a JSON object with a boolean subscribed"), nil
	}

	var err error
	if *body.Subscribed {
		err = marketingprefs.Subscribe(ctx, h.DB, h.UsersTable, claims.UserID, marketingprefs.SourceSettings, time.Now())
		if err == nil {
			log.Printf("marketing_subscribe user=%s source=settings", claims.UserID)
			h.startTipsForNewAccount(ctx, claims.UserID)
		}
	} else {
		err = h.unsubscribe(ctx, claims.UserID, campaign.SourceSettings)
	}
	if errors.Is(err, marketingprefs.ErrNoProfile) {
		return errorResponse(http.StatusNotFound, "USER_NOT_FOUND", "User profile not found"), nil
	}
	if err != nil {
		log.Printf("marketing_settings_failed user=%s err=%v", claims.UserID, err)
		return errorResponse(http.StatusInternalServerError, "DB_ERROR", "Failed to save your email settings"), nil
	}

	s, found, err := h.marketingSettings(ctx, claims.UserID)
	if err != nil {
		return errorResponse(http.StatusInternalServerError, "DB_ERROR", "Saved, but failed to read the settings back"), nil
	}
	if !found {
		return errorResponse(http.StatusNotFound, "USER_NOT_FOUND", "User profile not found"), nil
	}
	return jsonResponse(http.StatusOK, s), nil
}

// WelcomeTipsScheduler schedules the welcome tips for one person. It must be
// idempotent; welcome.Scheduler implements it.
type WelcomeTipsScheduler interface {
	ScheduleWelcome(ctx context.Context, userID string, start time.Time) error
}

// newAccountTipsWindow is how long after sign-up turning the Settings switch
// on still starts the welcome tips. Someone who has used the product for
// longer is not new, and gets only the occasional product emails.
const newAccountTipsWindow = 14 * 24 * time.Hour

// startTipsForNewAccount schedules the welcome tips, starting now, when the
// account is new and its address confirmed. Scheduling is idempotent, so an
// account that had them (sent or cancelled) gets nothing again. Best effort:
// the switch has already been saved.
func (h *APIHandler) startTipsForNewAccount(ctx context.Context, userID string) {
	if h.WelcomeTips == nil {
		return
	}
	item, err := h.loadProfile(ctx, userID)
	if err != nil || item == nil {
		log.Printf("welcome_tips_profile_failed user=%s err=%v", userID, err)
		return
	}
	if !notifyprefs.EmailVerified(item) {
		return
	}
	created, err := time.Parse(time.RFC3339, stringAttr(item, "createdAt"))
	if err != nil || time.Since(created) > newAccountTipsWindow {
		return
	}
	if err := h.WelcomeTips.ScheduleWelcome(ctx, userID, time.Now()); err != nil {
		log.Printf("welcome_tips_schedule_failed user=%s err=%v", userID, err)
		return
	}
	log.Printf("welcome_tips_scheduled user=%s source=settings", userID)
}
