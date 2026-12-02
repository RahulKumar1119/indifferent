package storyjob

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rahul/indifferent/backend/internal/models"
	"github.com/rahul/indifferent/backend/internal/storyplan"
)

// preparedFormatJob makes a job in the given format with its background
// copied and every line narrated.
func (e *env) preparedFormatJob(t *testing.T, format string) *Job {
	t.Helper()
	e.assets.add("pexels", "video", "777")
	plan := dialoguePlan()
	plan.Format = format
	if format == storyplan.FormatReddit {
		plan.Title, plan.Speakers = "My neighbour keeps leaving notes", nil
		plan.Scenes[0].Narration = plan.Title
		for i := range plan.Scenes {
			plan.Scenes[i].Speaker = 0
		}
	}
	job, err := NewFormatJob("u1", "j1", "p1", 1, plan, "", nil, models.CaptionStyle{Preset: "bold"}, jobTime)
	if err != nil {
		t.Fatal(err)
	}
	if err := CopyMedia(context.Background(), e.deps, &job, nil); err != nil {
		t.Fatal(err)
	}
	if err := NarrateScenes(context.Background(), e.deps, &job, nil); err != nil {
		t.Fatal(err)
	}
	return &job
}

func renderFormatJob(t *testing.T, e *env, job *Job) (*capturingFFmpeg, string) {
	t.Helper()
	ff := &capturingFFmpeg{}
	work := t.TempDir()
	if _, err := e.renderer(ff, goodOutput(job.TotalSeconds)).Render(context.Background(), job, work, filepath.Join(work, "o.mp4"), func(int) {}); err != nil {
		t.Fatal(err)
	}
	return ff, work
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestVideoRenderer_AChatHasBubblesAndCuesButNoCaptions(t *testing.T) {
	e := newEnv(t)
	job := e.preparedFormatJob(t, storyplan.FormatChat)
	ff, work := renderFormatJob(t, e, job)
	if ff.capFile != "" {
		t.Fatalf("a chat got captions: %s", ff.capFile)
	}
	overlay := read(t, filepath.Join(work, "overlay.ass"))
	for _, want := range []string{"Are you awake?", "It is three in the morning.", "Sam"} {
		if !strings.Contains(overlay, want) {
			t.Errorf("the overlay has no %q", want)
		}
	}
	if !strings.HasPrefix(read(t, filepath.Join(work, "cues.wav")), "RIFF") {
		t.Error("no sound cues")
	}
	for _, f := range []string{"go-regular.ttf", "go-bold.ttf"} {
		if _, err := os.Stat(filepath.Join(work, "fonts", f)); err != nil {
			t.Errorf("font %s not written: %v", f, err)
		}
	}
	args := strings.Join(ff.args, " ")
	if !strings.Contains(args, "subtitles=filename=overlay.ass:fontsdir=fonts") || !strings.Contains(args, "cues.wav") {
		t.Fatalf("args %s", args)
	}
	if strings.Count(args, "background.") != 1 || strings.Contains(args, "scene-01-media") {
		t.Fatalf("the background must be one input: %s", args)
	}
	if ff.dir != work {
		t.Fatalf("ffmpeg ran in %q, not the work dir", ff.dir)
	}
}

func TestVideoRenderer_APostHasItsCardAndNoCaptionsUnderIt(t *testing.T) {
	e := newEnv(t)
	job := e.preparedFormatJob(t, storyplan.FormatReddit)
	ff, work := renderFormatJob(t, e, job)
	overlay := read(t, filepath.Join(work, "overlay.ass"))
	if !strings.Contains(overlay, "Anonymous") || !strings.Contains(overlay, "My neighbour keeps") {
		t.Fatal("no post card")
	}
	if ff.capFile == "" || strings.Contains(ff.captions, "neighbour") || !strings.Contains(ff.captions, "three") {
		t.Fatalf("the title must be on the card and the body in captions:\n%s", ff.captions)
	}
	if strings.Contains(strings.Join(ff.args, " "), "cues.wav") {
		t.Fatal("a post got chat sounds")
	}
}

func TestVideoRenderer_ADialogueNamesEachSpeaker(t *testing.T) {
	e := newEnv(t)
	job := e.preparedFormatJob(t, storyplan.FormatDialogue)
	ff, work := renderFormatJob(t, e, job)
	overlay := read(t, filepath.Join(work, "overlay.ass"))
	if strings.Count(overlay, "}Sam") != 2 || strings.Count(overlay, "}Riya") != 1 {
		t.Fatalf("speaker tags:\n%s", overlay)
	}
	if ff.capFile == "" || !strings.Contains(ff.captions, "awake") {
		t.Fatalf("a dialogue has captions:\n%s", ff.captions)
	}
}

func TestVideoRenderer_AFormatJobWithoutItsBackgroundIsOurFault(t *testing.T) {
	e := newEnv(t)
	job := e.preparedFormatJob(t, storyplan.FormatChat)
	delete(e.files.files, "bucket/"+job.Scenes[0].Media.Key)
	work := t.TempDir()
	_, err := e.renderer(&capturingFFmpeg{}, goodOutput(job.TotalSeconds)).Render(context.Background(), job, work, filepath.Join(work, "o.mp4"), func(int) {})
	if se := stepErr(t, err); !se.Retryable {
		t.Fatalf("got %+v, want a retryable internal error", se)
	}
}
