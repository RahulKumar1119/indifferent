package api

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-lambda-go/events"
	"github.com/rahul/indifferent/backend/internal/music"
	"github.com/rahul/indifferent/backend/internal/storage"
	"github.com/rahul/indifferent/backend/internal/storyjob"
)

func musicLimitsOf(t *testing.T, body string) *MusicLimits {
	t.Helper()
	var v struct {
		Music *MusicLimits `json:"music"`
	}
	if err := json.Unmarshal([]byte(body), &v); err != nil {
		t.Fatal(err)
	}
	return v.Music
}

func TestMusic_LimitsSayNothingUntilItIsOn(t *testing.T) {
	e := newSVEnv(t)
	resp := e.do("GET", "/story-videos/limits", "", "")
	if resp.StatusCode != 200 || musicLimitsOf(t, resp.Body) != nil {
		t.Fatalf("status %d body %s", resp.StatusCode, resp.Body)
	}
	e.h.StoryMusic = true
	resp = e.do("GET", "/story-videos/limits", "", "")
	m := musicLimitsOf(t, resp.Body)
	if m == nil || !m.Enabled || !m.Upload || m.MaxUploadBytes != 25<<20 || m.DailyUploads != 20 || m.DefaultVolume != 0.25 {
		t.Fatalf("music limits %+v", m)
	}
	if len(m.Formats) != 3 {
		t.Errorf("formats %v", m.Formats)
	}
	// No track data on a public endpoint.
	if strings.Contains(resp.Body, "tracks") || strings.Contains(resp.Body, "pixabay.com") {
		t.Errorf("public limits carry the library: %s", resp.Body)
	}
}

func TestMusic_LibraryIsOnlyWhatTheLicenceAllows(t *testing.T) {
	e := newSVEnv(t)
	e.h.StoryMusic = true
	e.h.MusicLibrary = music.Catalog{Provider: "pixabay", Tracks: []music.Track{
		{ID: "restricted", Title: "Restricted", Key: "library/restricted.mp3", Seconds: 90, SourceURL: "https://pixabay.com/music/x/", License: "Pixabay Content License", Attribution: "X", PlatformUse: false},
		{ID: "ours", Title: "Ours", Key: "library/ours.mp3", Seconds: 90, SourceURL: "https://example.com/ours", License: "ours", Attribution: "Ours", PlatformUse: true},
	}}
	resp := e.do("GET", "/story-videos/music", "", svUUIDUser)
	if resp.StatusCode != 200 {
		t.Fatalf("%d %s", resp.StatusCode, resp.Body)
	}
	if strings.Contains(resp.Body, "restricted") || !strings.Contains(resp.Body, `"id":"ours"`) {
		t.Errorf("ordinary user: %s", resp.Body)
	}
	// An admin sees the restricted track for internal testing, clearly marked.
	e.h.Admins = map[string]bool{svGoogleUser: true}
	resp = e.do("GET", "/story-videos/music", "", svGoogleUser)
	if !strings.Contains(resp.Body, `"id":"restricted"`) || !strings.Contains(resp.Body, music.NotApproved) {
		t.Errorf("admin: %s", resp.Body)
	}
	// It is never confused with a distributable one.
	var listed struct {
		Tracks []musicTrackView `json:"tracks"`
	}
	if err := json.Unmarshal([]byte(resp.Body), &listed); err != nil {
		t.Fatal(err)
	}
	for _, tr := range listed.Tracks {
		if tr.ID == "ours" && tr.Warning != "" {
			t.Errorf("the distributable track has a warning: %q", tr.Warning)
		}
	}
	// Music off: nothing to choose.
	e.h.StoryMusic = false
	resp = e.do("GET", "/story-videos/music", "", svGoogleUser)
	if strings.Contains(resp.Body, "restricted") || strings.Contains(resp.Body, `"id":"ours"`) {
		t.Errorf("music off still lists tracks: %s", resp.Body)
	}
}

func TestMusic_UploadLinkChecksTypeAndSize(t *testing.T) {
	e := newSVEnv(t)
	e.h.StoryMusic = true
	post := func(body string) events.APIGatewayProxyResponse {
		return e.do("POST", "/story-videos/music-upload", body, svUUIDUser)
	}
	if resp := post(`{"contentType":"audio/mpeg","size":1000}`); resp.StatusCode != 201 {
		t.Fatalf("%d %s", resp.StatusCode, resp.Body)
	} else {
		var out MusicUploadResponse
		if err := json.Unmarshal([]byte(resp.Body), &out); err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(out.UploadKey, music.UploadPrefix+svUUIDUser+"/") || !strings.HasSuffix(out.UploadKey, ".mp3") {
			t.Errorf("key %q", out.UploadKey)
		}
		if strings.Contains(out.UploadKey, "..") || out.ExpiresIn != 900 || !strings.Contains(out.UploadURL, "size=1000") {
			t.Errorf("response %+v", out)
		}
	}
	// A file name is used only for the extension, never in the key.
	if resp := post(`{"contentType":"","fileName":"My Song.wav","size":10}`); resp.StatusCode != 201 || !strings.Contains(resp.Body, `.wav"`) {
		t.Errorf("wav fallback: %d %s", resp.StatusCode, resp.Body)
	}
	for _, tc := range []struct {
		body, code string
		status     int
	}{
		{`{"contentType":"video/mp4","fileName":"x.mp4","size":10}`, "MUSIC_FORMAT", 400},
		{`{"contentType":"audio/mpeg","size":0}`, "VALIDATION_ERROR", 400},
		{`{"contentType":"audio/mpeg","size":` + strconv.FormatInt(music.MaxUploadBytes+1, 10) + `}`, "MUSIC_TOO_LARGE", 413},
		{`{`, "INVALID_BODY", 400},
	} {
		resp := post(tc.body)
		if resp.StatusCode != tc.status || !strings.Contains(resp.Body, `"code":"`+tc.code+`"`) {
			t.Errorf("%s: %d %s, want %d %s", tc.body, resp.StatusCode, resp.Body, tc.status, tc.code)
		}
	}
	// Music off.
	e.h.StoryMusic = false
	if resp := post(`{"contentType":"audio/mpeg","size":10}`); resp.StatusCode != 503 {
		t.Errorf("music off: %d", resp.StatusCode)
	}
}

// A MusicFiles for the quota test, without touching the story video harness.
type quotaMusicFiles struct{ urls int }

func (f *quotaMusicFiles) GenerateSizedUploadURL(context.Context, string, string, string, int64, time.Duration) (string, error) {
	f.urls++
	return "https://upload.example/x", nil
}
func (f *quotaMusicFiles) ObjectMeta(context.Context, string, string) (storage.ObjectMeta, error) {
	return storage.ObjectMeta{}, nil
}
func (f *quotaMusicFiles) CopyObject(context.Context, string, string, string) error { return nil }

func TestMusic_TheDailyUploadLimitIsEnforcedOnTheServer(t *testing.T) {
	if music.DailyUploads != 20 {
		t.Fatalf("the daily limit is %d, the owner set 20", music.DailyUploads)
	}
	fixedQuotaClock(t, time.Date(2026, 11, 6, 10, 0, 0, 0, time.UTC))
	db, _ := quotaDB()
	files := &quotaMusicFiles{}
	h := newTestHandler()
	h.DB = db
	h.QuotaTable = "sessions-table"
	h.StoryMusic = true
	h.MusicFiles = files
	body := `{"contentType":"audio/mpeg","size":1024}`
	req := func() events.APIGatewayProxyRequest {
		return events.APIGatewayProxyRequest{HTTPMethod: "POST", Path: "/story-videos/music-upload",
			Headers: map[string]string{"Authorization": "Bearer " + generateTestToken("user1")}, Body: body}
	}
	for i := 1; i <= 20; i++ {
		resp, err := h.HandleRequest(context.Background(), req())
		if err != nil || resp.StatusCode != 201 {
			t.Fatalf("upload %d: %d %s (%v)", i, resp.StatusCode, resp.Body, err)
		}
	}
	resp, _ := h.HandleRequest(context.Background(), req())
	if resp.StatusCode != 429 || quotaErrCode(t, resp.Body) != "QUOTA_EXCEEDED" {
		t.Fatalf("21st: %d %s", resp.StatusCode, resp.Body)
	}
	if files.urls != 20 {
		t.Errorf("signed %d links; the 21st was refused before signing", files.urls)
	}
}

func TestMusic_AStartWithNoMusicIsUnchanged(t *testing.T) {
	e := newSVEnv(t)
	plan := planWithPictures("en")
	e.seedPlan(svUUIDUser, svPlanA, 1, storyPlanReady, &plan)
	body := fmt.Sprintf(`{"planId":%q,"revision":1}`, svPlanA)
	resp := e.do("POST", "/story-videos", body, svUUIDUser)
	if resp.StatusCode != 202 {
		t.Fatalf("%d %s", resp.StatusCode, resp.Body)
	}
	j := e.stored(svUUIDUser, responseJobID(t, resp.Body))
	if j.Music != nil {
		t.Errorf("a video without music has %+v", j.Music)
	}
	if strings.Contains(resp.Body, `"music"`) {
		t.Errorf("the response has music: %s", resp.Body)
	}
}

func TestMusic_AnUploadIsCopiedUnderTheJobAndTheJobKeepsIt(t *testing.T) {
	e := newSVEnv(t)
	e.h.StoryMusic = true
	plan := planWithPictures("en")
	e.seedPlan(svUUIDUser, svPlanA, 1, storyPlanReady, &plan)
	key := music.UploadKey(svUUIDUser, "01939f6c-8a40-7e21-b2c4-aa11bb22cc66", "mp3")
	e.s3.objects[key] = storage.ObjectMeta{Found: true, Size: 12345, ContentType: "audio/mpeg"}
	body := fmt.Sprintf(`{"planId":%q,"revision":1,"music":{"source":"upload","key":%q,"volume":0.4}}`, svPlanA, key)
	resp := e.do("POST", "/story-videos", body, svUUIDUser)
	if resp.StatusCode != 202 {
		t.Fatalf("%d %s", resp.StatusCode, resp.Body)
	}
	jobID := responseJobID(t, resp.Body)
	j := e.stored(svUUIDUser, jobID)
	if j == nil || j.Music == nil {
		t.Fatalf("job %+v", j)
	}
	wantKey := storyjob.MusicKey(svUUIDUser, jobID, "mp3")
	want := []string{key + " -> " + wantKey}
	if fmt.Sprint(e.s3.copies) != fmt.Sprint(want) {
		t.Errorf("copies %v, want %v", e.s3.copies, want)
	}
	if j.Music.Source != music.SourceUpload || j.Music.Key != wantKey || j.Music.Title != "Your music" || j.Music.Volume != 0.4 {
		t.Errorf("job music %+v", j.Music)
	}
	if !strings.Contains(resp.Body, `"title":"Your music"`) || !strings.Contains(resp.Body, `"volume":0.4`) {
		t.Errorf("response %s", resp.Body)
	}
	// The file name never appears in the log of storage calls.
	for _, c := range e.s3.copies {
		if strings.Contains(c, "My Song") {
			t.Errorf("file name reached storage: %s", c)
		}
	}
}

func TestMusic_AStartRefusesMusicItCannotUse(t *testing.T) {
	for name, tc := range map[string]struct {
		music, key string
		found      bool
		size       int64
		copyErr    error
		status     int
		code       string
	}{
		"another user's upload": {`{"source":"upload","key":%q}`, music.UploadKey("someone-else", "abc", "mp3"), true, 100, nil, 400, "INVALID_MUSIC"},
		"not uploaded":          {`{"source":"upload","key":%q}`, music.UploadKey(svUUIDUser, "abc", "mp3"), false, 0, nil, 400, "MUSIC_NOT_FOUND"},
		"too large":             {`{"source":"upload","key":%q}`, music.UploadKey(svUUIDUser, "abc", "mp3"), true, music.MaxUploadBytes + 1, nil, 413, "MUSIC_TOO_LARGE"},
		"unknown source":        {`{"source":"spotify","id":"x"}`, "", false, 0, nil, 400, "INVALID_MUSIC"},
		"missing library":       {`{"source":"library","id":"nope"}`, "", false, 0, nil, 400, "MUSIC_NOT_FOUND"},
		"copy fails":            {`{"source":"upload","key":%q}`, music.UploadKey(svUUIDUser, "abc", "mp3"), true, 100, errCopy, 500, "STORAGE_ERROR"},
	} {
		t.Run(name, func(t *testing.T) {
			e := newSVEnv(t)
			e.h.StoryMusic = true
			e.s3.objects[tc.key] = storage.ObjectMeta{Found: tc.found, Size: tc.size, ContentType: "audio/mpeg"}
			e.s3.copyErr = tc.copyErr
			plan := planWithPictures("en")
			e.seedPlan(svUUIDUser, svPlanA, 1, storyPlanReady, &plan)
			m := tc.music
			if strings.Contains(m, "%q") {
				m = fmt.Sprintf(m, tc.key)
			}
			body := fmt.Sprintf(`{"planId":%q,"revision":1,"music":%s}`, svPlanA, m)
			resp := e.do("POST", "/story-videos", body, svUUIDUser)
			if resp.StatusCode != tc.status || !strings.Contains(resp.Body, `"code":"`+tc.code+`"`) {
				t.Fatalf("%d %s, want %d %s", resp.StatusCode, resp.Body, tc.status, tc.code)
			}
			if e.puts != 0 || len(e.starts) != 0 {
				t.Errorf("a job was written or started: puts=%d starts=%d", e.puts, len(e.starts))
			}
			if tc.code != "STORAGE_ERROR" && len(e.s3.copies) != 0 {
				t.Errorf("a copy was made: %v", e.s3.copies)
			}
		})
	}
}

func TestMusic_VolumeMustBeUsable(t *testing.T) {
	for _, volume := range []string{`0`, `-0.5`, `1.5`} {
		e := newSVEnv(t)
		e.h.StoryMusic = true
		plan := planWithPictures("en")
		e.seedPlan(svUUIDUser, svPlanA, 1, storyPlanReady, &plan)
		key := music.UploadKey(svUUIDUser, "abc", "mp3")
		e.s3.objects[key] = storage.ObjectMeta{Found: true, Size: 10}
		body := fmt.Sprintf(`{"planId":%q,"revision":1,"music":{"source":"upload","key":%q,"volume":%s}}`, svPlanA, key, volume)
		resp := e.do("POST", "/story-videos", body, svUUIDUser)
		if resp.StatusCode != 400 || !strings.Contains(resp.Body, "VALIDATION_ERROR") {
			t.Errorf("volume %s: %d %s", volume, resp.StatusCode, resp.Body)
		}
	}
}

func TestMusic_TheLibraryCopyKeepsTheLicenceRecord(t *testing.T) {
	e := newSVEnv(t)
	e.h.StoryMusic = true
	e.h.Admins = map[string]bool{svGoogleUser: true}
	e.h.MusicLibrary = music.Catalog{Provider: "pixabay", Tracks: []music.Track{
		{ID: "restricted", Title: "Gentle Piano", Artist: "A", Key: "library/pixabay/gentle.mp3", Seconds: 90, SourceURL: "https://pixabay.com/music/x/", License: "Pixabay Content License", Attribution: "Gentle Piano by A", PlatformUse: false},
	}}
	plan := planWithPictures("en")
	e.seedPlan(svGoogleUser, svPlanA, 1, storyPlanReady, &plan)
	body := fmt.Sprintf(`{"planId":%q,"revision":1,"music":{"source":"library","id":"restricted"}}`, svPlanA)
	resp := e.do("POST", "/story-videos", body, svGoogleUser)
	if resp.StatusCode != 202 {
		t.Fatalf("%d %s", resp.StatusCode, resp.Body)
	}
	j := e.stored(svGoogleUser, responseJobID(t, resp.Body))
	if j.Music.Title != "Gentle Piano" || j.Music.License != "Pixabay Content License" || j.Music.SourceURL == "" || j.Music.Volume != music.DefaultVolume {
		t.Errorf("music record %+v", j.Music)
	}
	if j.Music.Warning != music.NotApproved || !strings.Contains(resp.Body, music.NotApproved) {
		t.Errorf("the admin test copy is not marked: %s", resp.Body)
	}
	if len(e.s3.copies) != 1 || !strings.HasPrefix(e.s3.copies[0], "library/pixabay/gentle.mp3 -> storyvideo/") {
		t.Errorf("copies %v", e.s3.copies)
	}
	// An ordinary user cannot name it, even knowing the id.
	e2 := newSVEnv(t)
	e2.h.StoryMusic = true
	e2.h.MusicLibrary = e.h.MusicLibrary
	e2.seedPlan(svUUIDUser, svPlanA, 1, storyPlanReady, &plan)
	resp = e2.do("POST", "/story-videos", fmt.Sprintf(`{"planId":%q,"revision":1,"music":{"source":"library","id":"restricted"}}`, svPlanA), svUUIDUser)
	if resp.StatusCode != 400 || !strings.Contains(resp.Body, "MUSIC_NOT_FOUND") {
		t.Errorf("ordinary user: %d %s", resp.StatusCode, resp.Body)
	}
}

var errCopy = &copyError{}

type copyError struct{}

func (*copyError) Error() string { return "copy failed" }

func responseJobID(t *testing.T, body string) string {
	t.Helper()
	var v struct {
		JobID string `json:"jobId"`
	}
	if err := json.Unmarshal([]byte(body), &v); err != nil || v.JobID == "" {
		t.Fatalf("no job id in %s", body)
	}
	return v.JobID
}
