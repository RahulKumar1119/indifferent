package release

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"
)

// MinSecretBytes is the shortest webhook secret accepted.
const MinSecretBytes = 32

// VerifySignature checks GitHub's X-Hub-Signature-256 header ("sha256=<hex>")
// against the raw request body, in constant time.
func VerifySignature(secret []byte, body []byte, header string) bool {
	if len(secret) < MinSecretBytes {
		return false
	}
	hexSig, ok := strings.CutPrefix(strings.TrimSpace(header), "sha256=")
	if !ok {
		return false
	}
	got, err := hex.DecodeString(hexSig)
	if err != nil || len(got) != sha256.Size {
		return false
	}
	m := hmac.New(sha256.New, secret)
	m.Write(body)
	return hmac.Equal(got, m.Sum(nil))
}

// Event is the part of a GitHub "release" webhook that matters here.
type Event struct {
	Action  string `json:"action"`
	Release struct {
		ID          int64     `json:"id"`
		TagName     string    `json:"tag_name"`
		Name        string    `json:"name"`
		Body        string    `json:"body"`
		Draft       bool      `json:"draft"`
		Prerelease  bool      `json:"prerelease"`
		PublishedAt time.Time `json:"published_at"`
	} `json:"release"`
	Repository struct {
		FullName string `json:"full_name"`
	} `json:"repository"`
}

// Why an event made no draft.
var (
	ErrWrongRepository = errors.New("event from another repository")
	ErrNotPublished    = errors.New("not a published release")
	ErrDraft           = errors.New("draft release")
	ErrPrerelease      = errors.New("prerelease")
	ErrBadRelease      = errors.New("release without an id or a tag")
)

// versionPattern is what a tag may look like to be shown to users.
var versionPattern = func(s string) bool {
	if s == "" || len(s) > 40 {
		return false
	}
	for _, r := range s {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r == '.' || r == '-' || r == '+') {
			return false
		}
	}
	return true
}

// ParseEvent reads a release event and returns the draft it should make, or
// why it makes none. repository is the expected "owner/name". Prereleases are
// skipped unless allowPrerelease.
func ParseEvent(body []byte, repository string, allowPrerelease bool) (Announcement, error) {
	var ev Event
	if err := json.Unmarshal(body, &ev); err != nil {
		return Announcement{}, err
	}
	if !strings.EqualFold(ev.Repository.FullName, repository) {
		return Announcement{}, ErrWrongRepository
	}
	if ev.Action != "published" {
		return Announcement{}, ErrNotPublished
	}
	r := ev.Release
	if r.Draft {
		return Announcement{}, ErrDraft
	}
	if r.Prerelease && !allowPrerelease {
		return Announcement{}, ErrPrerelease
	}
	if r.ID <= 0 || !versionPattern(r.TagName) {
		return Announcement{}, ErrBadRelease
	}
	a := Announcement{
		ID:          strconv.FormatInt(r.ID, 10),
		Version:     r.TagName,
		PublishedAt: r.PublishedAt.UTC(),
		Content:     Parse(r.Name, r.Body),
		Status:      StatusDraft,
	}
	if a.Content.Title == "" {
		a.Content.Title = "What's new in " + r.TagName
	}
	if a.PublishedAt.IsZero() {
		a.PublishedAt = time.Now().UTC()
	}
	return a, nil
}
