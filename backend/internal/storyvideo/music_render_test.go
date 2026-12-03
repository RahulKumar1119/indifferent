package storyvideo

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rahul/indifferent/backend/internal/audiomix"
)

// Whole story videos rendered with background music (#334), measured on the
// finished MP4. The narration is a 440 Hz tone and the music a 2500 Hz tone, so
// a narrow band-pass reads each one out of the mix on its own.
//
// The test files are made with the FFmpeg on this machine; the video is
// rendered with it too, or with the FFmpeg in AUDIOMIX_FFMPEG_IMAGE when that
// names a Docker image (scripts/ops/music_mix_check.sh), the way
// internal/audiomix's render tests do. Skipped with -short.

const (
	voiceHz = 440
	musicHz = 2500
)

// renderer runs the FFmpeg under test in dir.
func renderer(t *testing.T, dir string, args ...string) {
	t.Helper()
	full := append([]string{"-hide_banner", "-loglevel", "error", "-nostdin", "-y"}, args...)
	var cmd *exec.Cmd
	if img := os.Getenv("AUDIOMIX_FFMPEG_IMAGE"); img != "" {
		docker := []string{"run", "--rm", "--user", fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()),
			"-v", dir + ":" + dir, "-w", dir, "--entrypoint", "ffmpeg", img}
		cmd = exec.Command("docker", append(docker, full...)...)
	} else {
		cmd = exec.Command("ffmpeg", full...)
		cmd.Dir = dir
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("ffmpeg: %v\n%s", err, tail(stderr.String()))
	}
}

// band decodes the video's sound through a narrow band-pass at hz and returns
// it as mono float samples at 48 kHz.
func band(t *testing.T, video string, hz int) []float32 {
	t.Helper()
	raw := run(t, "ffmpeg", "-v", "error", "-i", video, "-map", "0:a:0",
		"-af", fmt.Sprintf("bandpass=f=%d:width_type=q:w=12,bandpass=f=%d:width_type=q:w=12", hz, hz),
		"-ac", "1", "-ar", "48000", "-f", "f32le", "-")
	s := make([]float32, len(raw)/4)
	if err := binary.Read(bytes.NewReader(raw[:len(s)*4]), binary.LittleEndian, s); err != nil {
		t.Fatal(err)
	}
	return s
}

func rms(s []float32, a, b float64) float64 {
	i, j := int(a*48000), int(b*48000)
	if j > len(s) {
		j = len(s)
	}
	if i >= j {
		return -200
	}
	var sum float64
	for _, v := range s[i:j] {
		sum += float64(v) * float64(v)
	}
	return 10 * math.Log10(sum/float64(j-i)+1e-20)
}

type audioInfo struct {
	codec           string
	channels, rate  int
	seconds         float64
	videoStreams, n int
}

func audioOf(t *testing.T, video string) audioInfo {
	t.Helper()
	out := strings.TrimSpace(string(run(t, "ffprobe", "-v", "error", "-show_entries", "stream=codec_type,codec_name,channels,sample_rate", "-show_entries", "format=duration", "-of", "compact=p=0:nk=1", video)))
	var a audioInfo
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(line, "|")
		switch {
		case len(f) >= 4 && f[1] == "audio":
			a.n++
			a.codec = f[0]
			fmt.Sscanf(f[2], "%d", &a.rate)
			fmt.Sscanf(f[3], "%d", &a.channels)
		case len(f) >= 2 && f[1] == "video":
			a.videoStreams++
		case len(f) == 1:
			fmt.Sscanf(f[0], "%g", &a.seconds)
		}
	}
	return a
}

// oneSceneStory renders a one-scene story whose narration speaks from 0 to 2 s,
// is quiet until 4.5 s, and speaks again until 6.5 s; with music when bed is set.
func oneSceneStory(t *testing.T, dir string, bed *audiomix.Bed) (string, Timeline) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(dir, "narration.mp3")); err != nil {
		run(t, "ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=c=0x336699:s=1080x1920", "-frames:v", "1", "-y", filepath.Join(dir, "scene.jpg"))
		run(t, "ffmpeg", "-v", "error",
			"-f", "lavfi", "-i", fmt.Sprintf("sine=f=%d:d=2", voiceHz), "-f", "lavfi", "-i", "anullsrc=r=44100:cl=mono", "-f", "lavfi", "-i", fmt.Sprintf("sine=f=%d:d=2", voiceHz),
			"-filter_complex", "[0]volume=0.5[a];[1]atrim=0:2.5[q];[2]volume=0.5[b];[a][q][b]concat=n=3:v=0:a=1",
			"-ar", "24000", "-ac", "1", "-c:a", "libmp3lame", "-y", filepath.Join(dir, "narration.mp3"))
		// Three seconds of music under a video of 6.85 s: it loops.
		run(t, "ffmpeg", "-v", "error", "-f", "lavfi", "-i", fmt.Sprintf("sine=f=%d:d=3", musicHz), "-af", "volume=0.6",
			"-ac", "2", "-ar", "44100", "-y", filepath.Join(dir, "music.wav"))
	}
	tl, err := BuildTimeline([]float64{6.5})
	if err != nil {
		t.Fatal(err)
	}
	name := "plain.mp4"
	if bed != nil {
		name = "music.mp4"
	}
	args, err := BuildArgs(Spec{
		Scenes:   []Scene{{Kind: KindPhoto, MediaPath: "scene.jpg", Width: 1080, Height: 1920, NarrationPath: "narration.mp3"}},
		Timeline: tl, Music: bed, OutputPath: name,
	})
	if err != nil {
		t.Fatal(err)
	}
	renderer(t, dir, args...)
	return filepath.Join(dir, name), tl
}

func TestRenderMusic_AStoryWithMusicDucksItUnderTheNarrationAndKeepsTheNarration(t *testing.T) {
	needFFmpeg(t)
	if testing.Short() {
		t.Skip("renders real video; skipped with -short")
	}
	dir := t.TempDir()
	plain, tl := oneSceneStory(t, dir, nil)
	withMusic, _ := oneSceneStory(t, dir, &audiomix.Bed{Path: "music.wav", Seconds: 3, Volume: audiomix.DefaultVolume})

	a := audioOf(t, withMusic)
	if a.n != 1 || a.codec != "aac" || a.channels != 1 || a.rate != 48000 || a.videoStreams != 1 {
		t.Errorf("streams: %+v, want one mono 48 kHz AAC track and one video", a)
	}
	if p := audioOf(t, plain); p.channels != a.channels || p.rate != a.rate {
		t.Errorf("music changed the audio format: %+v vs %+v", p, a)
	}
	if math.Abs(a.seconds-tl.Total) > 0.1 {
		t.Errorf("%.3f s long, want %.3f", a.seconds, tl.Total)
	}

	music := band(t, withMusic, musicHz)
	under := (rms(music, 0.6, 1.8) + rms(music, 4.9, 6.2)) / 2
	pause := rms(music, 3.0, 4.4)
	t.Logf("music: %.1f dB in the pause, %.1f dB under the narration: dip %.1f dB", pause, under, pause-under)
	if d := pause - under; d < 10 || d > 12 {
		t.Errorf("the music dips %.1f dB under the narration, want 10 to 12", d)
	}
	if plainMusic := rms(band(t, plain, musicHz), 3.0, 4.4); pause-plainMusic < 30 {
		t.Errorf("the music is not heard in the pause: %.1f dB with, %.1f without", pause, plainMusic)
	}
	// The narration is as loud with music as without it.
	vPlain, vMusic := band(t, plain, voiceHz), band(t, withMusic, voiceHz)
	for _, w := range [][2]float64{{0.3, 1.8}, {4.8, 6.3}} {
		d := rms(vMusic, w[0], w[1]) - rms(vPlain, w[0], w[1])
		t.Logf("narration %.1f to %.1f s: %+.2f dB with music", w[0], w[1], d)
		if math.Abs(d) > 0.5 {
			t.Errorf("the narration from %.1f to %.1f s changed by %+.2f dB", w[0], w[1], d)
		}
	}
	// Fades: quiet at the very start and the very end.
	if l := rms(music, 0, 0.08); l > pause-15 {
		t.Errorf("no fade in: %.1f dB in the first 80 ms", l)
	}
	if l := rms(music, tl.Total-0.12, tl.Total-0.04); l > pause-15 {
		t.Errorf("no fade out: %.1f dB at the end", l)
	}
}

func TestRenderMusic_AChatKeepsItsCuesAndDucksTheMusicUnderTheVoiceOnly(t *testing.T) {
	needFFmpeg(t)
	if testing.Short() {
		t.Skip("renders real video; skipped with -short")
	}
	dir := t.TempDir()
	narr := []float64{1.5, 1.2, 1.8}
	tl, err := BuildTimeline(narr)
	if err != nil {
		t.Fatal(err)
	}
	run(t, "ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=c=0x404040:s=1080x1920", "-frames:v", "1", "-y", filepath.Join(dir, "bg.jpg"))
	var narrations []string
	for i, d := range narr {
		name := fmt.Sprintf("n%d.mp3", i+1)
		run(t, "ffmpeg", "-v", "error", "-f", "lavfi", "-i", fmt.Sprintf("sine=frequency=%d:duration=%.2f", voiceHz, d), "-af", "volume=0.5", "-c:a", "libmp3lame", "-y", filepath.Join(dir, name))
		narrations = append(narrations, name)
	}
	run(t, "ffmpeg", "-v", "error", "-f", "lavfi", "-i", fmt.Sprintf("sine=f=%d:d=30", musicHz), "-af", "volume=0.6", "-c:a", "aac", "-b:a", "128k", "-y", filepath.Join(dir, "music.m4a"))
	doc, err := BuildOverlay(chatOverlay, tl)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "overlay.ass"), []byte(doc), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "fonts"), 0o700); err != nil {
		t.Fatal(err)
	}
	for name, data := range FontFiles() {
		if err := os.WriteFile(filepath.Join(dir, "fonts", name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "cues.wav"), ChatCues(ChatStates(chatOverlay.Lines, tl), tl.Total), 0o600); err != nil {
		t.Fatal(err)
	}
	spec := FormatSpec{
		Background: Scene{Kind: KindPhoto, MediaPath: "bg.jpg", Width: 1080, Height: 1920},
		Narrations: narrations, Timeline: tl, OverlayPath: "overlay.ass", FontsDir: "fonts", CuesPath: "cues.wav",
	}
	plainSpec, musicSpec := spec, spec
	plainSpec.OutputPath = "plain.mp4"
	musicSpec.OutputPath = "music.mp4"
	musicSpec.Music = &audiomix.Bed{Path: "music.m4a", Seconds: 30, Volume: audiomix.DefaultVolume}
	for _, s := range []FormatSpec{plainSpec, musicSpec} {
		args, err := BuildFormatArgs(s)
		if err != nil {
			t.Fatal(err)
		}
		renderer(t, dir, args...)
	}
	plain, withMusic := filepath.Join(dir, "plain.mp4"), filepath.Join(dir, "music.mp4")
	if a := audioOf(t, withMusic); a.n != 1 || a.channels != 1 || math.Abs(a.seconds-tl.Total) > 0.1 {
		t.Errorf("streams: %+v, want one mono track of %.2f s", a, tl.Total)
	}
	// The narration is unchanged, and so are the cues (a broad band away from both tones).
	vPlain, vMusic := band(t, plain, voiceHz), band(t, withMusic, voiceHz)
	if d := rms(vMusic, 0.2, tl.Total-0.5) - rms(vPlain, 0.2, tl.Total-0.5); math.Abs(d) > 0.5 {
		t.Errorf("the narration changed by %+.2f dB", d)
	}
	cuesPlain, cuesMusic := band(t, plain, 6000), band(t, withMusic, 6000)
	if d := rms(cuesMusic, 0, tl.Total) - rms(cuesPlain, 0, tl.Total); math.Abs(d) > 1 {
		t.Errorf("the cues changed by %+.2f dB", d)
	}
	// The music is there, and lower while a line is spoken than in the pause after it.
	music := band(t, withMusic, musicHz)
	s := tl.Slots[1]
	speaking := rms(music, s.Start+0.3, s.Start+narr[1]-0.2)
	t.Logf("chat: music %.1f dB while line 2 is read", speaking)
	if speaking < -70 {
		t.Error("the music is missing")
	}
}

func TestRenderMusic_UnderSpeechTheMusicDips10To12DBInTheFinishedVideo(t *testing.T) {
	needFFmpeg(t)
	if testing.Short() {
		t.Skip("renders real video; skipped with -short")
	}
	out, _ := exec.Command("ffmpeg", "-hide_banner", "-filters").Output()
	if !bytes.Contains(out, []byte(" flite ")) {
		t.Skip("this FFmpeg has no flite, which makes the test speech")
	}
	dir := t.TempDir()
	// Speech, a 2.5 s pause, the speech again. The music is a 60 Hz tone, below
	// the voice, so a band-pass reads it alone even under speech.
	run(t, "ffmpeg", "-v", "error", "-f", "lavfi", "-i", "flite=text='The lighthouse keeper climbed the stairs every night, and he never missed a single evening.':voice=slt",
		"-ar", "24000", "-ac", "1", "-y", filepath.Join(dir, "sentence.wav"))
	sd := probeSeconds(t, filepath.Join(dir, "sentence.wav"))
	run(t, "ffmpeg", "-v", "error", "-i", filepath.Join(dir, "sentence.wav"), "-f", "lavfi", "-i", "anullsrc=r=24000:cl=mono",
		"-filter_complex", "[0]asplit[a][b];[1]atrim=0:2.5[q];[a][q][b]concat=n=3:v=0:a=1", "-c:a", "libmp3lame", "-y", filepath.Join(dir, "narration.mp3"))
	run(t, "ffmpeg", "-v", "error", "-f", "lavfi", "-i", "sine=f=60:d=40", "-af", "volume=0.8", "-ac", "2", "-y", filepath.Join(dir, "music.wav"))
	run(t, "ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=c=0x336699:s=1080x1920", "-frames:v", "1", "-y", filepath.Join(dir, "scene.jpg"))
	narr := probeSeconds(t, filepath.Join(dir, "narration.mp3"))
	tl, err := BuildTimeline([]float64{narr})
	if err != nil {
		t.Fatal(err)
	}
	args, err := BuildArgs(Spec{
		Scenes:   []Scene{{Kind: KindPhoto, MediaPath: "scene.jpg", Width: 1080, Height: 1920, NarrationPath: "narration.mp3"}},
		Timeline: tl, Music: &audiomix.Bed{Path: "music.wav", Seconds: 40, Volume: audiomix.DefaultVolume}, OutputPath: "out.mp4",
	})
	if err != nil {
		t.Fatal(err)
	}
	renderer(t, dir, args...)
	music := band(t, filepath.Join(dir, "out.mp4"), 60)
	// The voice alone, at the video's rate: the narration starts at 0.
	raw := run(t, "ffmpeg", "-v", "error", "-i", filepath.Join(dir, "narration.mp3"), "-ac", "1", "-ar", "48000", "-f", "f32le", "-")
	voice := make([]float32, len(raw)/4)
	if err := binary.Read(bytes.NewReader(raw[:len(voice)*4]), binary.LittleEndian, voice); err != nil {
		t.Fatal(err)
	}
	// In 50 ms windows: under the voice where it sounds, and in the pause once
	// the music has come back up.
	var u, p []float64
	for a := 0.0; a+0.05 <= narr; a += 0.05 {
		inSpeech := a < sd || a >= sd+2.5
		if inSpeech && rms(voice, a, a+0.05) > -40 {
			u = append(u, rms(music, a, a+0.05))
		}
		if a >= sd+1.0 && a+0.05 <= sd+2.3 {
			p = append(p, rms(music, a, a+0.05))
		}
	}
	under, pause := meanOf(u), meanOf(p)
	t.Logf("music: %.1f dB in the pause, %.1f dB while the voice sounds: dip %.1f dB", pause, under, pause-under)
	if d := pause - under; d < 10 || d > 12 {
		t.Errorf("the music dips %.1f dB under speech, want 10 to 12", d)
	}
}

func probeSeconds(t *testing.T, path string) float64 {
	t.Helper()
	var v float64
	out := strings.TrimSpace(string(run(t, "ffprobe", "-v", "error", "-select_streams", "a:0", "-show_entries", "stream=duration", "-of", "csv=p=0", path)))
	if _, err := fmt.Sscanf(out, "%g", &v); err != nil {
		t.Fatalf("ffprobe %s: %q", path, out)
	}
	return v
}

func meanOf(v []float64) float64 {
	var s float64
	for _, x := range v {
		s += x
	}
	return s / float64(len(v))
}
