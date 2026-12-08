package api

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/aws/aws-lambda-go/events"
	"github.com/rahul/indifferent/backend/internal/music"
	"github.com/rahul/indifferent/backend/internal/storage"
	"github.com/rahul/indifferent/backend/internal/storyjob"
)

// Background music for story videos (#334), off until STORY_MUSIC_ENABLED.
//
//	GET  /story-videos/music       tracks this user may choose (signed in)
//	POST /story-videos/music-upload  a short-lived, size-bound PUT for their own
//	                               audio, under storyvideo-music/<user>/...
//
// A choice goes in POST /story-videos as "music":
//
//	{"music": {"source": "upload", "key": "storyvideo-music/<user>/<id>.mp3", "volume": 0.25}}
//	{"music": {"source": "library", "id": "calm-piano", "volume": 0.25}}
//
// The API makes a copy under the job's own prefix before the job starts, so
// the render uses a file the job owns and deleting the video deletes the music.
// The temporary upload is never read by the worker.

const (
	// musicUploadMaxBody bounds a request: a content type, a size and, at most,
	// a file name used only to tell MP3 from WAV when the browser gives no type.
	musicUploadMaxBody = 2 << 10
	// musicUploadURLTTL is how long the PUT link works.
	musicUploadURLTTL = 15 * time.Minute
)

// MusicFiles is the storage a music upload and its attachment need. The S3
// client satisfies it; nil turns uploads off (the library can still be on).
type MusicFiles interface {
	GenerateSizedUploadURL(ctx context.Context, bucket, key, contentType string, size int64, expiration time.Duration) (string, error)
	ObjectMeta(ctx context.Context, bucket, key string) (storage.ObjectMeta, error)
	CopyObject(ctx context.Context, bucket, srcKey, dstKey string) error
}

// MusicLimits tells the page what it may offer. It is present only when music
// is on, and holds no track data: the library itself is signed-in.
type MusicLimits struct {
	Enabled        bool     `json:"enabled"`
	Upload         bool     `json:"upload"`
	Formats        []string `json:"formats"`
	MaxUploadBytes int64    `json:"maxUploadBytes"`
	DailyUploads   int64    `json:"dailyUploads"`
	DefaultVolume  float64  `json:"defaultVolume"`
	Library        string   `json:"library,omitempty"`
}

// MusicUploadRequest asks for a PUT link.
type MusicUploadRequest struct {
	ContentType string `json:"contentType"`
	Size        int64  `json:"size"`
	FileName    string `json:"fileName,omitempty"`
}

// MusicUploadResponse is the short-lived PUT and the key the start request
// must name. The key is all the client needs: the file name is not kept.
type MusicUploadResponse struct {
	UploadKey string `json:"uploadKey"`
	UploadURL string `json:"uploadUrl"`
	// ContentType must be sent on the PUT exactly as given: it is signed.
	ContentType string `json:"contentType"`
	ExpiresIn   int    `json:"expiresIn"`
}

// MusicChoice is the music in a start request.
type MusicChoice struct {
	Source string   `json:"source"`
	Key    string   `json:"key,omitempty"`
	ID     string   `json:"id,omitempty"`
	Volume *float64 `json:"volume,omitempty"`
}

// MusicView is the music a video was made with, as the API returns it. The
// storage key stays server-side.
type MusicView struct {
	Source      string  `json:"source"`
	Title       string  `json:"title"`
	Artist      string  `json:"artist,omitempty"`
	Attribution string  `json:"attribution,omitempty"`
	License     string  `json:"license,omitempty"`
	SourceURL   string  `json:"sourceUrl,omitempty"`
	Volume      float64 `json:"volume"`
	Warning     string  `json:"warning,omitempty"`
}

// musicTrackView is a library track as the page sees it.
type musicTrackView struct {
	ID          string  `json:"id"`
	Title       string  `json:"title"`
	Artist      string  `json:"artist,omitempty"`
	Mood        string  `json:"mood,omitempty"`
	Seconds     float64 `json:"seconds"`
	Attribution string  `json:"attribution"`
	License     string  `json:"license"`
	SourceURL   string  `json:"sourceUrl"`
	Warning     string  `json:"warning,omitempty"`
}

func (h *APIHandler) storyMusicEnabled() bool {
	return h.StoryMusic && h.MusicFiles != nil
}

func (h *APIHandler) storyMusicLimits() *MusicLimits {
	if !h.storyMusicEnabled() {
		return nil
	}
	return &MusicLimits{
		Enabled:        true,
		Upload:         true,
		Formats:        music.ContentTypes,
		MaxUploadBytes: music.MaxUploadBytes,
		DailyUploads:   music.DailyUploads,
		DefaultVolume:  music.DefaultVolume,
		Library:        h.MusicLibrary.Provider,
	}
}

// handleStoryMusicLibrary answers GET /story-videos/music. A track the
// provider does not allow through a platform is shown only to an admin, with a
// warning, and never to anyone else.
func (h *APIHandler) handleStoryMusicLibrary(ctx context.Context, claimsUserID string) (events.APIGatewayProxyResponse, error) {
	admin := h.Admins[claimsUserID]
	tracks := []music.Track{}
	if h.storyMusicEnabled() {
		tracks = h.MusicLibrary.For(admin)
	}
	out := make([]musicTrackView, 0, len(tracks))
	for _, t := range tracks {
		out = append(out, musicTrackView{
			ID: t.ID, Title: t.Title, Artist: t.Artist, Mood: t.Mood, Seconds: t.Seconds,
			Attribution: t.Attribution, License: t.License, SourceURL: t.SourceURL, Warning: t.Warning(),
		})
	}
	return jsonResponse(http.StatusOK, map[string]any{
		"enabled":  h.storyMusicEnabled(),
		"provider": h.MusicLibrary.Provider,
		"tracks":   out,
	}), nil
}

// handleCreateMusicUpload answers POST /story-videos/music-upload. The size is
// signed into the PUT, so S3 itself refuses a body of any other length, and
// the daily allowance is spent here, on the server.
func (h *APIHandler) handleCreateMusicUpload(ctx context.Context, req events.APIGatewayProxyRequest, userID string) (events.APIGatewayProxyResponse, error) {
	if !h.storyMusicEnabled() || h.MusicFiles == nil {
		return errorResponse(http.StatusServiceUnavailable, "UNAVAILABLE", "Music is not available yet"), nil
	}
	if len(req.Body) > musicUploadMaxBody {
		return errorResponse(http.StatusBadRequest, "VALIDATION_ERROR", "The request is too large"), nil
	}
	var body MusicUploadRequest
	if err := json.Unmarshal([]byte(req.Body), &body); err != nil {
		return errorResponse(http.StatusBadRequest, "INVALID_BODY", "Invalid request body"), nil
	}
	ext, ok := music.ExtensionFor(body.ContentType, body.FileName)
	if !ok {
		return errorResponse(http.StatusBadRequest, "MUSIC_FORMAT", "The music must be an MP3, M4A or WAV file"), nil
	}
	if body.Size <= 0 {
		return errorResponse(http.StatusBadRequest, "VALIDATION_ERROR", "The music file's size is needed"), nil
	}
	if body.Size > music.MaxUploadBytes {
		return errorResponse(http.StatusRequestEntityTooLarge, "MUSIC_TOO_LARGE", "The music file is larger than 25 MB. Choose a smaller file."), nil
	}
	if resp := h.checkQuota(ctx, userID, quotaMusicUpload); resp != nil {
		return *resp, nil
	}
	id, err := newStoryPlanID(h.storyVideoNow().UTC())
	if err != nil {
		return errorResponse(http.StatusInternalServerError, "INTERNAL_ERROR", "Could not start the upload. Please try again."), nil
	}
	key := music.UploadKey(userID, id, ext)
	url, err := h.MusicFiles.GenerateSizedUploadURL(ctx, h.Bucket, key, music.ContentTypeFor(ext), body.Size, musicUploadURLTTL)
	if err != nil {
		log.Printf("music_upload_url_failed user=%s err=%v", userID, err)
		return errorResponse(http.StatusInternalServerError, "STORAGE_ERROR", "Could not start the upload. Please try again."), nil
	}
	// Only the key and the link are logged: never the file name.
	log.Printf("music_upload_url user=%s ext=%s bytes=%d", userID, ext, body.Size)
	return jsonResponse(http.StatusCreated, MusicUploadResponse{UploadKey: key, UploadURL: url, ContentType: music.ContentTypeFor(ext), ExpiresIn: int(musicUploadURLTTL.Seconds())}), nil
}

// musicPlan is the chosen music, checked, waiting for the job id to copy it
// under. The key is the source in our bucket; ext is its format.
type musicPlan struct {
	music *storyjob.Music
	src   string
	ext   string
}

// resolveMusic checks a start request's music: the source, the volume, the
// upload key and (for a library track) the licence record, before any quota is
// spent. It also sees the file exists, so a missing upload is a clear refusal.
func (h *APIHandler) resolveMusic(ctx context.Context, userID string, choice *MusicChoice) (*musicPlan, *events.APIGatewayProxyResponse) {
	bad := func(status int, code, message string) (*musicPlan, *events.APIGatewayProxyResponse) {
		resp := errorResponse(status, code, message)
		return nil, &resp
	}
	if choice == nil {
		return nil, nil
	}
	if !h.storyMusicEnabled() {
		return bad(http.StatusServiceUnavailable, "UNAVAILABLE", "Music is not available yet")
	}
	volume := music.DefaultVolume
	if choice.Volume != nil {
		volume = *choice.Volume
	}
	if !music.ValidVolume(volume) {
		return bad(http.StatusBadRequest, "VALIDATION_ERROR", "Music volume must be above 0 and at most 1")
	}
	switch choice.Source {
	case music.SourceUpload:
		if h.MusicFiles == nil {
			return bad(http.StatusServiceUnavailable, "UNAVAILABLE", "Music uploads are not available yet")
		}
		if !music.KeyBelongsTo(userID, choice.Key) {
			return bad(http.StatusBadRequest, "INVALID_MUSIC", "Choose the music file again")
		}
		ext := strings.ToLower(choice.Key[strings.LastIndex(choice.Key, ".")+1:])
		meta, err := h.MusicFiles.ObjectMeta(ctx, h.Bucket, choice.Key)
		if err != nil {
			log.Printf("music_head_failed user=%s err=%v", userID, err)
			return bad(http.StatusInternalServerError, "STORAGE_ERROR", "Could not check the music file. Please try again.")
		}
		if !meta.Found {
			return bad(http.StatusBadRequest, "MUSIC_NOT_FOUND", "The music file could not be found. Upload it again.")
		}
		if meta.Size <= 0 {
			return bad(http.StatusBadRequest, "MUSIC_INVALID", "The music file is empty. Choose another.")
		}
		if meta.Size > music.MaxUploadBytes {
			return bad(http.StatusRequestEntityTooLarge, "MUSIC_TOO_LARGE", "The music file is larger than 25 MB. Choose a smaller file.")
		}
		return &musicPlan{src: choice.Key, ext: ext, music: &storyjob.Music{
			Source: music.SourceUpload, Key: choice.Key, Format: ext, Title: "Your music", Volume: volume,
		}}, nil
	case music.SourceLibrary:
		track, ok := h.MusicLibrary.Find(choice.ID, h.Admins[userID])
		if !ok {
			return bad(http.StatusBadRequest, "MUSIC_NOT_FOUND", "That music is not available. Choose another.")
		}
		ext := strings.ToLower(track.Key[strings.LastIndex(track.Key, ".")+1:])
		return &musicPlan{src: track.Key, ext: ext, music: &storyjob.Music{
			Source: music.SourceLibrary, ID: track.ID, Key: track.Key, Format: ext,
			Title: track.Title, Artist: track.Artist, Attribution: track.Attribution,
			License: track.License, SourceURL: track.SourceURL, Volume: volume, Warning: track.Warning(),
		}}, nil
	}
	return bad(http.StatusBadRequest, "INVALID_MUSIC", "Choose music from your files or the library")
}

// attach copies the chosen music under the job's prefix and returns the job's
// record of it. A copy means the render reads a file the job owns, and deleting
// the video (or its lifecycle) can never take the source away mid-render.
func (h *APIHandler) attachMusic(ctx context.Context, plan *musicPlan, userID, jobID string) (*storyjob.Music, *events.APIGatewayProxyResponse) {
	if plan == nil {
		return nil, nil
	}
	if h.MusicFiles == nil {
		resp := errorResponse(http.StatusServiceUnavailable, "UNAVAILABLE", "Music is not available yet")
		return nil, &resp
	}
	dst := storyjob.MusicKey(userID, jobID, plan.ext)
	if err := h.MusicFiles.CopyObject(ctx, h.Bucket, plan.src, dst); err != nil {
		log.Printf("music_attach_failed user=%s job=%s err=%v", userID, jobID, err)
		resp := errorResponse(http.StatusInternalServerError, "STORAGE_ERROR", "Could not prepare the music. Please try again.")
		return nil, &resp
	}
	m := *plan.music
	m.Key = dst
	return &m, nil
}
