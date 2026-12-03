package storyvideo

import (
	"strings"
	"testing"

	"github.com/rahul/indifferent/backend/internal/audiomix"
)

// Background music (#334) changes only the end of the audio chain: the inputs
// gain one file, and the narration that used to be the output is mixed under
// the music instead. Everything else in the command stays as it was.

func musicBed() *audiomix.Bed {
	return &audiomix.Bed{Path: "music.mp3", Seconds: 95, Volume: audiomix.DefaultVolume}
}

func TestBuildArgs_MusicIsTheLastInputAndOnlyTheAudioEndChanges(t *testing.T) {
	scenes := []Scene{scene(KindPhoto, 1280, 1920, "1"), scene(KindVideo, 1920, 1080, "2"), scene(KindPhoto, 1920, 1280, "3")}
	plain := specOf(t, scenes, []float64{3, 2.5, 4})
	withMusic := plain
	withMusic.Music = musicBed()
	before, err := BuildArgs(plain)
	if err != nil {
		t.Fatal(err)
	}
	after, err := BuildArgs(withMusic)
	if err != nil {
		t.Fatal(err)
	}
	// Six inputs before (three pictures, three narrations), then the music.
	if got := inputs(after); len(got) != 7 || got[6] != "music.mp3" {
		t.Fatalf("inputs %v", got)
	}
	old, now := graphOf(t, before), graphOf(t, after)
	stmts := strings.Split(old, ";")
	last := stmts[len(stmts)-1]
	if !strings.HasSuffix(last, "[aout]") {
		t.Fatalf("the old graph should end with the narration: %s", last)
	}
	// Every statement but the last is unchanged and in the same place.
	if !strings.HasPrefix(now, strings.Join(stmts[:len(stmts)-1], ";")+";") {
		t.Error("music changed the picture or the narration chain")
	}
	if !strings.Contains(now, strings.TrimSuffix(last, "[aout]")+"[voice];") {
		t.Error("the narration is not handed to the music mix")
	}
	if !strings.Contains(now, "[6:a]atrim=0:95.000,") || !strings.HasSuffix(now, "normalize=0[aout]") {
		t.Errorf("the music mix: %s", now)
	}
	// The rest of the command, from the maps on, is identical.
	if strings.Join(outputOptions(after), " ") != strings.Join(outputOptions(before), " ") {
		t.Errorf("output options changed:\n%v\n%v", outputOptions(before), outputOptions(after))
	}
}

func TestBuildFormatArgs_MusicGoesAfterTheCuesAndTheCuesDoNotDuckIt(t *testing.T) {
	tl := mustTimeline(t, 3, 2, 2.5)
	spec := FormatSpec{
		Background: Scene{Kind: KindPhoto, MediaPath: "bg.jpg", Width: 1080, Height: 1920},
		Narrations: []string{"l1.mp3", "l2.mp3", "l3.mp3"}, Timeline: tl,
		OverlayPath: "overlay.ass", FontsDir: "fonts", OutputPath: "out.mp4", CuesPath: "cues.wav", Music: musicBed(),
	}
	args, err := BuildFormatArgs(spec)
	if err != nil {
		t.Fatal(err)
	}
	if got := inputs(args); strings.Join(got, ",") != "bg.jpg,l1.mp3,l2.mp3,l3.mp3,cues.wav,music.mp3" {
		t.Fatalf("inputs %v", got)
	}
	g := graphOf(t, args)
	for _, want := range []string{
		"[4:a]aresample=48000,aformat=channel_layouts=mono[cues]",
		"[5:a]atrim=0:95.000,",
		"[musvoice][cues][musducked]amix=inputs=3:duration=first:dropout_transition=0:normalize=0[aout]",
	} {
		if !strings.Contains(g, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(g, "[voice][cues]amix") {
		t.Error("the cues are mixed twice")
	}
	// Without cues the music is input 4 and nothing else is mixed in.
	spec.CuesPath = ""
	args, err = BuildFormatArgs(spec)
	if err != nil {
		t.Fatal(err)
	}
	g = graphOf(t, args)
	if !strings.Contains(g, "[4:a]atrim=0:95.000,") || !strings.Contains(g, "[musvoice][musducked]amix=inputs=2:") || strings.Contains(g, "[cues]") {
		t.Errorf("music without cues: %s", g)
	}
}

func TestBuildArgs_ABadMusicBedIsRefused(t *testing.T) {
	spec := specOf(t, []Scene{scene(KindPhoto, 1280, 1920, "1")}, []float64{3})
	spec.Music = &audiomix.Bed{Path: "my song.mp3", Seconds: 30, Volume: 0.25}
	if _, err := BuildArgs(spec); err == nil {
		t.Error("a path with a space was accepted")
	}
	f := FormatSpec{
		Background: Scene{Kind: KindPhoto, MediaPath: "bg.jpg", Width: 1080, Height: 1920},
		Narrations: []string{"l1.mp3"}, Timeline: mustTimeline(t, 3), OverlayPath: "overlay.ass", FontsDir: "fonts", OutputPath: "out.mp4",
		Music: &audiomix.Bed{Path: "music.mp3", Seconds: 30, Volume: 0},
	}
	if _, err := BuildFormatArgs(f); err == nil {
		t.Error("a silent bed was accepted")
	}
}

// inputs lists the files after each -i, in order.
func inputs(args []string) []string {
	var out []string
	for i, a := range args {
		if a == "-i" && i+1 < len(args) {
			out = append(out, args[i+1])
		}
	}
	return out
}

// outputOptions is the command from the first -map on.
func outputOptions(args []string) []string {
	for i, a := range args {
		if a == "-map" {
			return args[i:]
		}
	}
	return nil
}
