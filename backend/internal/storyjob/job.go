// Package storyjob is the unit of work behind a Story2Shorts video: the job
// record, the steps that prepare its inputs (copy the chosen media into our
// storage, narrate each scene), and the errors those steps report.
//
// Rendering is in package storyvideo. This package sits between the two: it
// takes a confirmed plan and produces everything the renderer needs.
//
// Every step is safe to run again. A render worker on Fargate Spot can be
// interrupted, and Step Functions then starts it again; a step that finds its
// output already in storage does not repeat the download or the Polly call.
package storyjob

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/rahul/indifferent/backend/internal/models"
	"github.com/rahul/indifferent/backend/internal/narrator"
	"github.com/rahul/indifferent/backend/internal/storyplan"
)

// Job statuses, in the order a healthy job moves through them.
const (
	StatusQueued    = "queued"
	StatusPreparing = "preparing" // copying the chosen media
	StatusNarrating = "narrating"
	StatusRendering = "rendering"
	StatusCompleted = "completed"
	StatusFailed    = "failed"
)

// StageProgress is the progress, out of 100, at which each status begins. A
// status moves it forward and never back: the render stage fills 40 to 99 as
// FFmpeg reports.
var StageProgress = map[string]int{
	StatusQueued:    0,
	StatusPreparing: 5,
	StatusNarrating: 25,
	StatusRendering: 40,
	StatusCompleted: 100,
}

// Terminal reports whether a status is final.
func Terminal(status string) bool {
	return status == StatusCompleted || status == StatusFailed
}

// Job is one story video, from the moment the user confirms a plan to the
// finished MP4.
type Job struct {
	UserID string `json:"userId"`
	JobID  string `json:"jobId"`
	// PlanID and PlanRevision name the plan this job was made from. The plan
	// itself is copied into Scenes, so editing it afterwards changes nothing here.
	PlanID       string `json:"planId"`
	PlanRevision int    `json:"planRevision"`
	Status       string `json:"status"`
	// Progress is 0 to 100.
	Progress int `json:"progress"`
	// Language is the plan's ISO 639-1 code; Voice is the Polly voice.
	Language string `json:"language"`
	Voice    string `json:"voice"`
	// Format is the plan's format (storyplan.Formats); empty is a story. Title is
	// a post's title. Voices are the voices of a dialogue's or a chat's two
	// speakers, in speaker order; Voice is then the first of them.
	Format string   `json:"format,omitempty"`
	Title  string   `json:"title,omitempty"`
	Voices []string `json:"voices,omitempty"`
	// Speakers are the two speakers\' names, shown on screen, in speaker order.
	Speakers []string            `json:"speakers,omitempty"`
	Caption  models.CaptionStyle `json:"caption,omitempty"`
	// Music is the background track chosen for the video (#334), with the
	// licence record as it was at the start. Nil means no music, which is the
	// default. Key points at the copy made for this job, never at the user's
	// upload.
	Music  *Music  `json:"music,omitempty"`
	Scenes []Scene `json:"scenes"`
	// TotalSeconds is the video's length, known once every scene is narrated.
	TotalSeconds float64 `json:"totalSeconds,omitempty"`
	// OutputKey is the finished MP4 in the assets bucket.
	OutputKey string `json:"outputKey,omitempty"`
	// Error says in words fit for the user why the job failed. ErrorCode is a
	// stable code for the UI and for retry advice; FailedStage is the status
	// the job was in.
	Error       string `json:"error,omitempty"`
	ErrorCode   string `json:"errorCode,omitempty"`
	FailedStage string `json:"failedStage,omitempty"`
	// DelayedScene is the lowest-numbered scene whose picture the file host is
	// refusing to hand over right now (HTTP 429), from 1, or 0 for none. It is
	// set when the worker starts waiting out the throttle, and cleared when that
	// scene is copied or the job ends, so the page can say why a video is slow
	// and let the person choose another picture (#311).
	DelayedScene int    `json:"delayedScene,omitempty"`
	CreatedAt    string `json:"createdAt"`
	UpdatedAt    string `json:"updatedAt"`
	CompletedAt  string `json:"completedAt,omitempty"`
}

// Scene is one scene of the job.
type Scene struct {
	// Narration is the text that is spoken, copied from the plan.
	Narration string `json:"narration"`
	// Pick is the stock asset the user chose. It is a reference only; the file
	// is in Media once copied.
	Pick storyplan.MediaRef `json:"pick"`
	// Media is the copy of the asset in our storage, set when it is made.
	Media *Media `json:"media,omitempty"`
	// Voice is the narration audio, set when it is made.
	Voice *Voice `json:"voice,omitempty"`
	// Speaker is who says the scene in a dialogue or a chat, from 1; 0 for a
	// narrated scene.
	Speaker int `json:"speaker,omitempty"`
}

// VoiceOf is the voice that says scene n (from 1): its speaker's, or the job's.
func (j *Job) VoiceOf(n int) string {
	if n >= 1 && n <= len(j.Scenes) {
		if sp := j.Scenes[n-1].Speaker; sp >= 1 && sp <= len(j.Voices) {
			return j.Voices[sp-1]
		}
	}
	return j.Voice
}

// Media is a stock asset copied into our storage.
type Media struct {
	Key    string `json:"key"`
	Kind   string `json:"kind"` // "photo" or "video"
	Format string `json:"format"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	// Credit and PageURL are the provider's attribution for the asset.
	Credit  string `json:"credit,omitempty"`
	PageURL string `json:"pageUrl,omitempty"`
}

// Voice is a scene's narration in our storage.
type Voice struct {
	AudioKey string `json:"audioKey"`
	// MarksKey is Polly's word timings. It is empty when they could not be
	// had, and captions then fall back to an even spread across the audio.
	MarksKey string `json:"marksKey,omitempty"`
	// Seconds is the audio's length, measured from the file.
	Seconds float64 `json:"seconds"`
}

// Storage layout. Working files expire: the stock files are copied for the
// render and are not kept (see stockmedia/TERMS.md), and the narration can be
// made again. Only the finished video is kept.
const (
	// WorkPrefix is the prefix the bucket's lifecycle rule expires after 7 days.
	WorkPrefix = "storyvideo-work/"
	// OutputPrefix holds finished videos.
	OutputPrefix = "storyvideo/"
)

// WorkKey is the key of a working file of a scene. n is the scene's number,
// from 1; name is e.g. "media.mp4" or "voice.mp3".
func WorkKey(userID, jobID string, n int, name string) string {
	return fmt.Sprintf("%s%s/%s/scene-%02d-%s", WorkPrefix, userID, jobID, n, name)
}

// JobPrefixes are the only storage locations one job owns: the finished video
// and the working files. Each ends in '/', so job "ab" never matches job "abc".
// Deleting a job is confined to these, and a test requires every key the
// worker writes (WorkKey, OutputKey) to be under one of them.
func JobPrefixes(userID, jobID string) []string {
	return []string{
		fmt.Sprintf("%s%s/%s/", OutputPrefix, userID, jobID),
		fmt.Sprintf("%s%s/%s/", WorkPrefix, userID, jobID),
	}
}

// OutputKey is the key of the finished video.
func OutputKey(userID, jobID string) string {
	return fmt.Sprintf("%s%s/%s/video.mp4", OutputPrefix, userID, jobID)
}

// MusicKey is the key of the copy of a job's background music. It sits with
// the finished video under OutputPrefix, so it is deleted with the video and
// is never one of the user's temporary uploads.
func MusicKey(userID, jobID, ext string) string {
	return fmt.Sprintf("%s%s/%s/music.%s", OutputPrefix, userID, jobID, ext)
}

// Narration languages. Polly's standard engine has voices for English and
// Hindi among the languages the planner can write in; a story in any other
// language is refused when the job is made rather than narrated badly.
var voicesByLanguage = map[string][]string{
	"en": {"Joanna", "Matthew", "Amy", "Brian", "Aditi"},
	"hi": {"Aditi"},
}

// DefaultVoice is the voice used when the user does not choose one.
func DefaultVoice(language string) string {
	if v := voicesByLanguage[language]; len(v) > 0 {
		return v[0]
	}
	return ""
}

// UnsupportedLanguageError means the story is in a language that cannot be narrated.
type UnsupportedLanguageError struct{ Language string }

func (e *UnsupportedLanguageError) Error() string {
	return fmt.Sprintf("narration is not available in language %q", e.Language)
}

// UserMessage is the explanation shown to the user.
func (e *UnsupportedLanguageError) UserMessage() string {
	return "Narration is available in English and Hindi. This story is in another language."
}

// VoiceFor picks the voice for a story in a language. requested may be empty,
// meaning the default. A voice that cannot read the language (an English voice
// given Devanagari) is refused: Polly would answer without error and the
// narration would be wrong.
func VoiceFor(language, requested string) (string, error) {
	allowed, ok := voicesByLanguage[language]
	if !ok {
		return "", &UnsupportedLanguageError{Language: language}
	}
	if requested == "" {
		return allowed[0], nil
	}
	for _, v := range allowed {
		if v == requested && narrator.IsValidVoice(v) {
			return v, nil
		}
	}
	return "", fmt.Errorf("the voice %q cannot narrate a story in %q: choose %s", requested, language, strings.Join(allowed, ", "))
}

// Languages lists the languages a story can be narrated in, sorted.
func Languages() []string {
	langs := make([]string, 0, len(voicesByLanguage))
	for l := range voicesByLanguage {
		langs = append(langs, l)
	}
	sort.Strings(langs)
	return langs
}

// Voices lists the voices a story in a language can use, default first.
func Voices(language string) []string {
	return append([]string(nil), voicesByLanguage[language]...)
}

// MissingPicturesError means some scenes of the plan have no picture chosen.
type MissingPicturesError struct{ Scenes []int }

func (e *MissingPicturesError) Error() string {
	return fmt.Sprintf("scenes without a picture: %v", e.Scenes)
}

// UserMessage names the scenes.
func (e *MissingPicturesError) UserMessage() string {
	nums := make([]string, len(e.Scenes))
	for i, n := range e.Scenes {
		nums[i] = fmt.Sprint(n)
	}
	if len(nums) == 1 {
		return fmt.Sprintf("Scene %s has no picture. Choose one for it and try again.", nums[0])
	}
	return fmt.Sprintf("Scenes %s have no picture. Choose one for each and try again.", strings.Join(nums, ", "))
}

// NewFromPlan makes a queued job from a plan the user has confirmed. It
// refuses a plan that cannot be rendered: no scenes, a scene without a
// picture, a picture reference that is not well formed, or a story in a
// language that cannot be narrated. These are all things the user can fix, so
// they are found now, before anything is copied or synthesised.
//
// The plan's text and picks are copied, so the job does not change if the plan
// is edited afterwards.
func NewFromPlan(userID, jobID, planID string, revision int, plan storyplan.Plan, voice string, caption models.CaptionStyle, now time.Time) (Job, error) {
	if storyplan.Verbatim(plan.Format) {
		return Job{}, fmt.Errorf("a %s plan is made into a job with NewFormatJob", plan.Format)
	}
	if len(plan.Scenes) == 0 {
		return Job{}, fmt.Errorf("the plan has no scenes")
	}
	v, err := VoiceFor(plan.Language, voice)
	if err != nil {
		return Job{}, err
	}
	if err := caption.Validate(); err != nil {
		return Job{}, err
	}
	var missing []int
	scenes := make([]Scene, len(plan.Scenes))
	for i, s := range plan.Scenes {
		if s.Media == nil {
			missing = append(missing, i+1)
			continue
		}
		if !s.Media.Valid() {
			return Job{}, fmt.Errorf("scene %d: the chosen picture is not valid", i+1)
		}
		scenes[i] = Scene{Narration: s.Narration, Pick: *s.Media}
	}
	if len(missing) > 0 {
		sort.Ints(missing)
		return Job{}, &MissingPicturesError{Scenes: missing}
	}
	ts := now.UTC().Format(time.RFC3339)
	return Job{
		UserID: userID, JobID: jobID, PlanID: planID, PlanRevision: revision,
		Status: StatusQueued, Progress: StageProgress[StatusQueued],
		Language: plan.Language, Voice: v, Caption: caption, Scenes: scenes,
		CreatedAt: ts, UpdatedAt: ts,
	}, nil
}

// MissingBackgroundError means a verbatim plan has no background chosen.
type MissingBackgroundError struct{}

func (e *MissingBackgroundError) Error() string { return "no background chosen" }

// UserMessage says what to do.
func (e *MissingBackgroundError) UserMessage() string {
	return "Choose a background for the video and try again."
}

// NewFormatJob makes a queued job from a confirmed plan in one of the verbatim
// formats (storyplan.Verbatim). Every scene plays the plan's one background.
// voice narrates a post. voices are a dialogue's or a chat's two voices in
// speaker order; empty means the first two voices of the language. Like
// NewFromPlan, it refuses what cannot be rendered before anything is spent.
func NewFormatJob(userID, jobID, planID string, revision int, plan storyplan.Plan, voice string, voices []string, caption models.CaptionStyle, now time.Time) (Job, error) {
	if !storyplan.Verbatim(plan.Format) {
		return Job{}, fmt.Errorf("a story plan is made into a job with NewFromPlan")
	}
	if len(plan.Scenes) == 0 {
		return Job{}, fmt.Errorf("the plan has no scenes")
	}
	if err := caption.Validate(); err != nil {
		return Job{}, err
	}
	if plan.Background == nil {
		return Job{}, &MissingBackgroundError{}
	}
	if !plan.Background.Valid() {
		return Job{}, fmt.Errorf("the chosen background is not valid")
	}

	job := Job{Format: plan.Format, Title: plan.Title}
	if storyplan.Conversational(plan.Format) {
		if len(plan.Speakers) != storyplan.Speakers {
			return Job{}, fmt.Errorf("the plan has %d speakers, not %d", len(plan.Speakers), storyplan.Speakers)
		}
		for _, sp := range plan.Speakers {
			job.Speakers = append(job.Speakers, sp.Name)
		}
		if len(voices) == 0 {
			allowed := Voices(plan.Language)
			if len(allowed) < storyplan.Speakers {
				return Job{}, fmt.Errorf("a %s needs two voices and %q has %d", plan.Format, plan.Language, len(allowed))
			}
			voices = allowed[:storyplan.Speakers]
		}
		if len(voices) != storyplan.Speakers {
			return Job{}, fmt.Errorf("choose a voice for each of the two speakers")
		}
		for i, requested := range voices {
			v, err := VoiceFor(plan.Language, requested)
			if err != nil {
				return Job{}, err
			}
			job.Voices = append(job.Voices, v)
			if i == 0 {
				job.Voice = v
			}
		}
	} else {
		v, err := VoiceFor(plan.Language, voice)
		if err != nil {
			return Job{}, err
		}
		job.Voice = v
	}

	job.Scenes = make([]Scene, len(plan.Scenes))
	for i, s := range plan.Scenes {
		if storyplan.Conversational(plan.Format) && (s.Speaker < 1 || s.Speaker > storyplan.Speakers) {
			return Job{}, fmt.Errorf("line %d has no speaker", i+1)
		}
		job.Scenes[i] = Scene{Narration: s.Narration, Pick: *plan.Background, Speaker: s.Speaker}
	}
	ts := now.UTC().Format(time.RFC3339)
	job.UserID, job.JobID, job.PlanID, job.PlanRevision = userID, jobID, planID, revision
	job.Status, job.Progress = StatusQueued, StageProgress[StatusQueued]
	job.Language, job.Caption = plan.Language, caption
	job.CreatedAt, job.UpdatedAt = ts, ts
	return job, nil
}

// Music is the background track chosen for a video: where it came from, the
// file the job owns, the volume the person picked and the licence record as it
// was when the video was started.
type Music struct {
	Source      string  `json:"source"`
	ID          string  `json:"id,omitempty"`
	Key         string  `json:"key"`
	Format      string  `json:"format"`
	Title       string  `json:"title"`
	Artist      string  `json:"artist,omitempty"`
	Attribution string  `json:"attribution,omitempty"`
	License     string  `json:"license,omitempty"`
	SourceURL   string  `json:"sourceUrl,omitempty"`
	Volume      float64 `json:"volume"`
	// Warning is the label for a track that may not be distributed to users.
	Warning string `json:"warning,omitempty"`
}
