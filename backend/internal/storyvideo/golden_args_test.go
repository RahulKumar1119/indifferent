package storyvideo

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/rahul/indifferent/backend/internal/models"
)

// A video without music must be rendered by exactly the command it was rendered
// with before background music existed (#334). testdata/golden_args.json was
// written by the code on main before the music change, and every case here must
// still produce it byte for byte.
//
// Regenerate it only for a deliberate change to the render command:
//
//	UPDATE_GOLDEN=1 go test -run TestGoldenArgs ./internal/storyvideo
func goldenCases(t *testing.T) map[string][]string {
	t.Helper()
	tl, err := BuildTimeline([]float64{3.2, 2.5, 4.1})
	if err != nil {
		t.Fatal(err)
	}
	scenes := []Scene{
		{Kind: KindPhoto, MediaPath: "scene-01-media.jpg", Width: 1280, Height: 1920, NarrationPath: "scene-01-voice.mp3"},
		{Kind: KindVideo, MediaPath: "scene-02-media.mp4", Width: 1920, Height: 1080, NarrationPath: "scene-02-voice.mp3"},
		{Kind: KindPhoto, MediaPath: "scene-03-media.jpg", Width: 1920, Height: 1280, NarrationPath: "scene-03-voice.mp3"},
	}
	style := models.CaptionStyle{Preset: "bold", Position: "bottom"}
	out := map[string][]string{}
	add := func(name string) func([]string, error) {
		return func(args []string, err error) {
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			out[name] = args
		}
	}
	add("story")(BuildArgs(Spec{Scenes: scenes, Timeline: tl, OutputPath: "out.mp4"}))
	add("story-captions")(BuildArgs(Spec{Scenes: scenes, Timeline: tl, CaptionsPath: "captions.ass", Caption: style, OutputPath: "out.mp4"}))
	add("story-one-scene")(BuildArgs(Spec{Scenes: scenes[:1], Timeline: mustTimeline(t, 3.2), OutputPath: "out.mp4"}))
	format := FormatSpec{
		Background: Scene{Kind: KindVideo, MediaPath: "background.mp4", Width: 1080, Height: 1920},
		Narrations: []string{"line-01.mp3", "line-02.mp3", "line-03.mp3"},
		Timeline:   tl, OverlayPath: "overlay.ass", FontsDir: "fonts", OutputPath: "out.mp4",
	}
	add("post")(BuildFormatArgs(format))
	captioned := format
	captioned.CaptionsPath, captioned.Caption = "captions.ass", style
	add("post-captions")(BuildFormatArgs(captioned))
	chat := format
	chat.Background.Kind, chat.Background.MediaPath = KindPhoto, "background.jpg"
	chat.CuesPath = "cues.wav"
	add("chat-cues")(BuildFormatArgs(chat))
	return out
}

func mustTimeline(t *testing.T, seconds ...float64) Timeline {
	t.Helper()
	tl, err := BuildTimeline(seconds)
	if err != nil {
		t.Fatal(err)
	}
	return tl
}

func TestGoldenArgs_AVideoWithoutMusicIsRenderedExactlyAsBefore(t *testing.T) {
	path := filepath.Join("testdata", "golden_args.json")
	got := goldenCases(t)
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		data, err := json.MarshalIndent(got, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, append(data, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Logf("wrote %s", path)
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var want map[string][]string
	if err := json.Unmarshal(data, &want); err != nil {
		t.Fatal(err)
	}
	if len(got) != len(want) {
		t.Fatalf("%d cases, the golden file has %d", len(got), len(want))
	}
	for name, args := range want {
		if !reflect.DeepEqual(got[name], args) {
			t.Errorf("%s: the command changed\n got: %q\nwant: %q", name, got[name], args)
		}
	}
}
