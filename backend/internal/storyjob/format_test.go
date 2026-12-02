package storyjob

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/rahul/indifferent/backend/internal/models"
	"github.com/rahul/indifferent/backend/internal/storyplan"
)

var bgRef = storyplan.MediaRef{Provider: "pexels", Type: "video", ID: "777"}

func dialoguePlan() storyplan.Plan {
	bg := bgRef
	return storyplan.Plan{
		Format:     storyplan.FormatDialogue,
		Language:   "en",
		Speakers:   []storyplan.Speaker{{Name: "Sam"}, {Name: "Riya"}},
		Background: &bg,
		Scenes: []storyplan.Scene{
			{Narration: "Are you awake?", Speaker: 1, Duration: 2},
			{Narration: "It is three in the morning.", Speaker: 2, Duration: 2},
			{Narration: "The light turned on by itself.", Speaker: 1, Duration: 2},
		},
	}
}

var jobTime = time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)

func TestNewFormatJob_DialogueGetsAVoicePerSpeakerAndTheBackgroundOnEveryScene(t *testing.T) {
	job, err := NewFormatJob("u1", "j1", "p1", 2, dialoguePlan(), "", []string{"Matthew", "Amy"}, models.CaptionStyle{}, jobTime)
	if err != nil {
		t.Fatal(err)
	}
	if job.Format != storyplan.FormatDialogue || strings.Join(job.Voices, ",") != "Matthew,Amy" || job.Voice != "Matthew" {
		t.Fatalf("job %+v", job)
	}
	for i, s := range job.Scenes {
		if s.Pick != bgRef {
			t.Fatalf("scene %d plays %+v, not the background", i+1, s.Pick)
		}
	}
	if job.VoiceOf(1) != "Matthew" || job.VoiceOf(2) != "Amy" || job.VoiceOf(3) != "Matthew" || job.VoiceOf(99) != "Matthew" {
		t.Fatalf("voices %s %s %s", job.VoiceOf(1), job.VoiceOf(2), job.VoiceOf(3))
	}
	if job.Status != StatusQueued || job.PlanRevision != 2 || job.CreatedAt != "2026-11-29T12:00:00Z" {
		t.Fatalf("job %+v", job)
	}
}

func TestNewFormatJob_DefaultVoicesAreTwoDifferentOnes(t *testing.T) {
	job, err := NewFormatJob("u1", "j1", "p1", 1, dialoguePlan(), "", nil, models.CaptionStyle{}, jobTime)
	if err != nil {
		t.Fatal(err)
	}
	if len(job.Voices) != 2 || job.Voices[0] == job.Voices[1] {
		t.Fatalf("voices %v", job.Voices)
	}
}

func TestNewFormatJob_PostUsesOneVoice(t *testing.T) {
	plan := dialoguePlan()
	plan.Format, plan.Title, plan.Speakers = storyplan.FormatReddit, "A title", nil
	for i := range plan.Scenes {
		plan.Scenes[i].Speaker = 0
	}
	job, err := NewFormatJob("u1", "j1", "p1", 1, plan, "Brian", nil, models.CaptionStyle{}, jobTime)
	if err != nil {
		t.Fatal(err)
	}
	if job.Voice != "Brian" || len(job.Voices) != 0 || job.Title != "A title" || job.VoiceOf(2) != "Brian" {
		t.Fatalf("job %+v", job)
	}
}

func TestNewFormatJob_Refusals(t *testing.T) {
	noBg := dialoguePlan()
	noBg.Background = nil
	_, err := NewFormatJob("u1", "j1", "p1", 1, noBg, "", nil, models.CaptionStyle{}, jobTime)
	var missing *MissingBackgroundError
	if !errors.As(err, &missing) || missing.UserMessage() == "" {
		t.Fatalf("no background: %v", err)
	}

	for name, voices := range map[string][]string{"one voice": {"Joanna"}, "unknown voice": {"Joanna", "Hal"}} {
		if _, err := NewFormatJob("u1", "j1", "p1", 1, dialoguePlan(), "", voices, models.CaptionStyle{}, jobTime); err == nil {
			t.Fatalf("%s was accepted", name)
		}
	}

	hindi := dialoguePlan()
	hindi.Language = "hi"
	if _, err := NewFormatJob("u1", "j1", "p1", 1, hindi, "", nil, models.CaptionStyle{}, jobTime); err == nil {
		t.Fatal("a Hindi dialogue got two voices from a language with one")
	}

	noSpeaker := dialoguePlan()
	noSpeaker.Scenes[1].Speaker = 0
	if _, err := NewFormatJob("u1", "j1", "p1", 1, noSpeaker, "", nil, models.CaptionStyle{}, jobTime); err == nil {
		t.Fatal("a line without a speaker was accepted")
	}

	if _, err := NewFormatJob("u1", "j1", "p1", 1, storyplan.Plan{Language: "en", Scenes: dialoguePlan().Scenes}, "", nil, models.CaptionStyle{}, jobTime); err == nil {
		t.Fatal("a story plan was made with NewFormatJob")
	}
	if _, err := NewFromPlan("u1", "j1", "p1", 1, dialoguePlan(), "", models.CaptionStyle{}, jobTime); err == nil {
		t.Fatal("a dialogue plan was made with NewFromPlan")
	}
}

func TestFormatJob_SurvivesTheDatabase(t *testing.T) {
	job, err := NewFormatJob("u1", "j1", "p1", 1, dialoguePlan(), "", []string{"Matthew", "Amy"}, models.CaptionStyle{}, jobTime)
	if err != nil {
		t.Fatal(err)
	}
	item, err := ToItem(job)
	if err != nil {
		t.Fatal(err)
	}
	back, err := FromItem(item)
	if err != nil {
		t.Fatal(err)
	}
	if back.Format != job.Format || strings.Join(back.Voices, ",") != "Matthew,Amy" || back.Scenes[1].Speaker != 2 {
		t.Fatalf("read back %+v", back)
	}
	story := Job{UserID: "u1", JobID: "j2", Status: StatusQueued, Voice: "Joanna"}
	item, _ = ToItem(story)
	if _, ok := item["voices"]; ok {
		t.Fatal("a story job stores voices")
	}
	if _, ok := item["format"]; ok {
		t.Fatal("a story job stores a format")
	}
}

func TestCopyMedia_ASharedPictureIsCopiedOnce(t *testing.T) {
	e := newEnv(t)
	e.assets.add("pexels", "video", "777")
	job, err := NewFormatJob("u1", "j1", "p1", 1, dialoguePlan(), "", nil, models.CaptionStyle{}, jobTime)
	if err != nil {
		t.Fatal(err)
	}
	var seen []string
	if err := CopyMedia(context.Background(), e.deps, &job, func(done, total int) { seen = append(seen, fmt.Sprintf("%d/%d", done, total)) }); err != nil {
		t.Fatal(err)
	}
	if len(e.assets.downloads) != 1 {
		t.Fatalf("downloads %v, want the background once", e.assets.downloads)
	}
	key := job.Scenes[0].Media.Key
	for i, s := range job.Scenes {
		if s.Media == nil || s.Media.Key != key {
			t.Fatalf("scene %d media %+v, want the shared copy %s", i+1, s.Media, key)
		}
	}
	if job.Scenes[1].Media == job.Scenes[0].Media {
		t.Fatal("scenes share one Media value; a later change to one would change all")
	}
	if seen[len(seen)-1] != "3/3" {
		t.Fatalf("progress %v", seen)
	}

	// Started again: nothing is downloaded a second time.
	if err := CopyMedia(context.Background(), e.deps, &job, nil); err != nil {
		t.Fatal(err)
	}
	if len(e.assets.downloads) != 1 {
		t.Fatalf("a restart downloaded again: %v", e.assets.downloads)
	}
}

func TestNarrateScenes_EachLineInItsSpeakersVoice(t *testing.T) {
	e := newEnv(t)
	job, err := NewFormatJob("u1", "j1", "p1", 1, dialoguePlan(), "", []string{"Matthew", "Amy"}, models.CaptionStyle{}, jobTime)
	if err != nil {
		t.Fatal(err)
	}
	if err := NarrateScenes(context.Background(), e.deps, &job, nil); err != nil {
		t.Fatal(err)
	}
	calls := strings.Join(e.narrator.calls, "\n")
	for _, want := range []string{
		"audio:Matthew:Are you awake?", "marks:Matthew:Are you awake?",
		"audio:Amy:It is three in the morning.", "marks:Amy:It is three in the morning.",
		"audio:Matthew:The light turned on by itself.",
	} {
		if !strings.Contains(calls, want) {
			t.Fatalf("no %q in\n%s", want, calls)
		}
	}
	if strings.Contains(calls, "Amy:Are you awake?") {
		t.Fatal("a line was said in the other speaker's voice")
	}
}
