package api

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/aws/aws-lambda-go/events"

	"github.com/rahul/indifferent/backend/internal/campaign"
	"github.com/rahul/indifferent/backend/internal/models"
	"github.com/rahul/indifferent/backend/internal/release"
)

// maxWebhookBody bounds a GitHub webhook delivery. Release events are a few
// kilobytes; GitHub caps payloads at 25 MB.
const maxWebhookBody = 1 << 20

// siteBase is where links in emails and previews point.
const siteBase = "https://indifferent.fun"

// header reads a request header whatever its case (API Gateway passes them as
// the client sent them).
func header(req events.APIGatewayProxyRequest, name string) string {
	if v, ok := req.Headers[name]; ok {
		return v
	}
	for k, v := range req.Headers {
		if strings.EqualFold(k, name) {
			return v
		}
	}
	return ""
}

// handleGitHubWebhook is POST /webhooks/github: GitHub calls it when a release
// is published (#370). Only a delivery signed with the webhook secret is read
// at all. A published, non-draft release of our repository becomes a draft
// announcement, once per release; nothing is emailed until an admin approves
// and sends it. Everything else is acknowledged and ignored, so GitHub does
// not retry it.
func (h *APIHandler) handleGitHubWebhook(ctx context.Context, req events.APIGatewayProxyRequest) (events.APIGatewayProxyResponse, error) {
	if h.Releases == nil || len(h.GitHubWebhookSecret) < release.MinSecretBytes || h.GitHubRepository == "" {
		return errorResponse(http.StatusServiceUnavailable, "NOT_CONFIGURED", "Release announcements are not enabled"), nil
	}
	body := []byte(req.Body)
	if req.IsBase64Encoded {
		raw, err := base64.StdEncoding.DecodeString(req.Body)
		if err != nil {
			return errorResponse(http.StatusBadRequest, "INVALID_BODY", "Invalid request body"), nil
		}
		body = raw
	}
	if len(body) > maxWebhookBody {
		return errorResponse(http.StatusRequestEntityTooLarge, "TOO_LARGE", "Payload too large"), nil
	}
	delivery := header(req, "X-GitHub-Delivery")
	if !release.VerifySignature(h.GitHubWebhookSecret, body, header(req, "X-Hub-Signature-256")) {
		log.Printf("github_webhook result=bad_signature delivery=%q", truncateLog(delivery))
		return errorResponse(http.StatusUnauthorized, "BAD_SIGNATURE", "Signature does not match"), nil
	}

	switch event := header(req, "X-GitHub-Event"); event {
	case "ping":
		return jsonResponse(http.StatusOK, map[string]string{"result": "pong"}), nil
	case "release":
	default:
		log.Printf("github_webhook result=ignored event=%q delivery=%s", truncateLog(event), truncateLog(delivery))
		return jsonResponse(http.StatusAccepted, map[string]string{"result": "ignored"}), nil
	}

	a, err := release.ParseEvent(body, h.GitHubRepository, h.AllowPrereleases)
	switch {
	case errors.Is(err, release.ErrWrongRepository), errors.Is(err, release.ErrNotPublished),
		errors.Is(err, release.ErrDraft), errors.Is(err, release.ErrPrerelease):
		log.Printf("github_webhook result=skipped reason=%q delivery=%s", err.Error(), truncateLog(delivery))
		return jsonResponse(http.StatusAccepted, map[string]string{"result": "skipped", "reason": err.Error()}), nil
	case err != nil:
		log.Printf("github_webhook result=invalid delivery=%s err=%v", truncateLog(delivery), err)
		return errorResponse(http.StatusBadRequest, "INVALID_EVENT", "Not a release event we can read"), nil
	}

	created, err := h.Releases.Create(ctx, a, time.Now())
	if err != nil {
		log.Printf("github_webhook result=store_failed release=%s err=%v", a.ID, err)
		// GitHub shows the failure and the delivery can be redelivered.
		return errorResponse(http.StatusInternalServerError, "STORE_FAILED", "Could not store the release"), nil
	}
	log.Printf("github_webhook result=draft release=%s version=%s created=%v", a.ID, a.Version, created)
	if !created {
		return jsonResponse(http.StatusOK, map[string]string{"result": "exists"}), nil
	}
	return jsonResponse(http.StatusCreated, map[string]string{"result": "draft"}), nil
}

func truncateLog(s string) string {
	if len(s) > 64 {
		return s[:64]
	}
	return s
}

// isAdminAnnouncementsPath matches /admin/announcements and anything under it.
func isAdminAnnouncementsPath(p string) bool {
	return p == "/admin/announcements" || strings.HasPrefix(p, "/admin/announcements/")
}

// handleAdminAnnouncements routes the admin endpoints. The caller must be
// signed in and listed in ADMIN_USER_IDS; anyone else gets 403 and learns
// nothing about what exists.
func (h *APIHandler) handleAdminAnnouncements(ctx context.Context, req events.APIGatewayProxyRequest) (events.APIGatewayProxyResponse, error) {
	return h.handleWithAuth(ctx, req, func(ctx context.Context, req events.APIGatewayProxyRequest, claims *models.JWTClaims) (events.APIGatewayProxyResponse, error) {
		if !h.Admins[claims.UserID] {
			log.Printf("admin_denied user=%s path=%s", claims.UserID, req.Path)
			return errorResponse(http.StatusForbidden, "FORBIDDEN", "You do not have access to this page"), nil
		}
		if h.Releases == nil {
			return errorResponse(http.StatusServiceUnavailable, "NOT_CONFIGURED", "Release announcements are not enabled"), nil
		}
		parts := strings.Split(strings.Trim(strings.TrimPrefix(req.Path, "/admin/announcements"), "/"), "/")
		id, action := "", ""
		if parts[0] != "" {
			id = parts[0]
		}
		if len(parts) > 1 {
			action = parts[1]
		}
		if len(parts) > 2 || (id != "" && !validReleaseID(id)) {
			return errorResponse(http.StatusNotFound, "NOT_FOUND", "Not found"), nil
		}
		switch {
		case id == "" && req.HTTPMethod == http.MethodGet:
			list, err := h.Releases.List(ctx)
			if err != nil {
				return errorResponse(http.StatusInternalServerError, "DB_ERROR", "Could not load announcements"), nil
			}
			if list == nil {
				list = []release.Announcement{}
			}
			return jsonResponse(http.StatusOK, map[string]any{"announcements": list}), nil
		case id != "" && action == "" && req.HTTPMethod == http.MethodGet:
			return h.announcementResponse(ctx, id, http.StatusOK)
		case id != "" && action == "" && req.HTTPMethod == http.MethodPut:
			return h.editAnnouncement(ctx, req, id, claims.UserID)
		case id != "" && action == "preview" && req.HTTPMethod == http.MethodGet:
			return h.previewAnnouncement(ctx, id, claims.UserID)
		case id != "" && req.HTTPMethod == http.MethodPost && (action == "approve" || action == "send" || action == "skip"):
			return h.changeAnnouncement(ctx, req, id, action, claims.UserID)
		}
		return errorResponse(http.StatusNotFound, "NOT_FOUND", "Not found"), nil
	})
}

func validReleaseID(id string) bool {
	if id == "" || len(id) > 20 {
		return false
	}
	for _, r := range id {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func (h *APIHandler) announcementResponse(ctx context.Context, id string, status int) (events.APIGatewayProxyResponse, error) {
	a, err := h.Releases.Get(ctx, id)
	if errors.Is(err, release.ErrNotFound) {
		return errorResponse(http.StatusNotFound, "NOT_FOUND", "No such announcement"), nil
	}
	if err != nil {
		return errorResponse(http.StatusInternalServerError, "DB_ERROR", "Could not load the announcement"), nil
	}
	return jsonResponse(status, a), nil
}

func storeError(err error, what string) events.APIGatewayProxyResponse {
	switch {
	case errors.Is(err, release.ErrNotFound):
		return errorResponse(http.StatusNotFound, "NOT_FOUND", "No such announcement")
	case errors.Is(err, release.ErrConflict):
		return errorResponse(http.StatusConflict, "CONFLICT", "The announcement changed, or it cannot be "+what+" now. Reload it and try again.")
	}
	return errorResponse(http.StatusInternalServerError, "DB_ERROR", "Could not save the change")
}

// editAnnouncement is PUT /admin/announcements/{id}: the whole content and the
// revision it was edited from. The text is cleaned the same way as the
// release notes: plain text, no links or references.
func (h *APIHandler) editAnnouncement(ctx context.Context, req events.APIGatewayProxyRequest, id, by string) (events.APIGatewayProxyResponse, error) {
	var body struct {
		Revision   int                 `json:"revision"`
		Title      string              `json:"title"`
		Summary    string              `json:"summary"`
		Highlights []release.Highlight `json:"highlights"`
	}
	dec := json.NewDecoder(bytes.NewReader([]byte(req.Body)))
	dec.DisallowUnknownFields()
	if len(req.Body) > 64*1024 || dec.Decode(&body) != nil || dec.More() || body.Revision < 1 {
		return errorResponse(http.StatusBadRequest, "INVALID_BODY", "Body must be {revision, title, summary, highlights}"), nil
	}
	c, problem := cleanContent(body.Title, body.Summary, body.Highlights)
	if problem != "" {
		return errorResponse(http.StatusBadRequest, "VALIDATION_ERROR", problem), nil
	}
	if err := h.Releases.Edit(ctx, id, c, body.Revision, by, time.Now()); err != nil {
		return storeError(err, "edited"), nil
	}
	log.Printf("admin_announcement action=edit release=%s user=%s from_revision=%d", id, by, body.Revision)
	return h.announcementResponse(ctx, id, http.StatusOK)
}

func cleanContent(title, summary string, hs []release.Highlight) (release.Content, string) {
	c := release.Content{
		Title:   release.CleanText(title, release.MaxTitle),
		Summary: release.CleanText(summary, release.MaxSummary),
	}
	if c.Title == "" {
		return c, "A title is required."
	}
	if len(hs) > release.MaxHighlights {
		return c, "At most 10 highlights."
	}
	for _, h := range hs {
		clean := release.Highlight{Title: release.CleanText(h.Title, release.MaxHLTitle), Text: release.CleanText(h.Text, release.MaxHLText)}
		if clean.Text == "" {
			return c, "Every highlight needs text."
		}
		c.Highlights = append(c.Highlights, clean)
	}
	return c, ""
}

// changeAnnouncement is POST .../approve, .../send and .../skip. approve and
// send name the revision the admin is looking at, so that what is approved,
// and what is sent, is what they read.
func (h *APIHandler) changeAnnouncement(ctx context.Context, req events.APIGatewayProxyRequest, id, action, by string) (events.APIGatewayProxyResponse, error) {
	var body struct {
		Revision int `json:"revision"`
	}
	if action != "skip" {
		dec := json.NewDecoder(bytes.NewReader([]byte(req.Body)))
		dec.DisallowUnknownFields()
		if dec.Decode(&body) != nil || body.Revision < 1 {
			return errorResponse(http.StatusBadRequest, "INVALID_BODY", "Body must be {revision}"), nil
		}
	}
	now := time.Now()
	var err error
	switch action {
	case "approve":
		err = h.Releases.Approve(ctx, id, body.Revision, by, now)
	case "send":
		err = h.Releases.RequestSend(ctx, id, body.Revision, by, now)
	case "skip":
		err = h.Releases.Skip(ctx, id, by, now)
	}
	if err != nil {
		return storeError(err, map[string]string{"approve": "approved", "send": "sent", "skip": "skipped"}[action]), nil
	}
	log.Printf("admin_announcement action=%s release=%s user=%s revision=%d", action, id, by, body.Revision)
	return h.announcementResponse(ctx, id, http.StatusOK)
}

// previewAnnouncement is GET .../preview: the email as it will look, for the
// admin's own name, with a link that unsubscribes nobody.
func (h *APIHandler) previewAnnouncement(ctx context.Context, id, userID string) (events.APIGatewayProxyResponse, error) {
	a, err := h.Releases.Get(ctx, id)
	if err != nil {
		return storeError(err, "previewed"), nil
	}
	name := ""
	if p, err := h.loadProfile(ctx, userID); err == nil && p != nil {
		name = stringAttr(p, "name")
	}
	c, err := release.Render(a, campaign.Recipient{UserID: userID, Name: name, UnsubscribeURL: siteBase + "/unsubscribe?t=preview"}, siteBase)
	if err != nil {
		return errorResponse(http.StatusInternalServerError, "RENDER_FAILED", "Could not render the email"), nil
	}
	return jsonResponse(http.StatusOK, map[string]string{"subject": c.Subject, "html": c.HTML, "text": c.Text}), nil
}
