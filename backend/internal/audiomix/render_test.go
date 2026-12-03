package audiomix

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// These tests run the real mix and measure the sound, which the argument tests
// cannot: how far the music dips under speech, that a looped track has no gap
// at its seams, that the fades and the volume land where they should, and that
// the voice comes out sample for sample as it went in.
//
// The test files are made with the FFmpeg on this machine (it needs flite for
// the speech). The mix itself runs with that FFmpeg, or, when
// AUDIOMIX_FFMPEG_IMAGE names a Docker image, with the FFmpeg inside it: that is
// how scripts/ops/music_mix_check.sh checks the story render image production
// runs. Skipped with -short, or where FFmpeg or flite is missing.

func needTools(t *testing.T) {
	t.Helper()
	if testing.Short() {
		t.Skip("renders audio; skipped with -short")
	}
	for _, bin := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skipf("%s is not installed", bin)
		}
	}
	out, _ := exec.Command("ffmpeg", "-hide_banner", "-filters").Output()
	if !bytes.Contains(out, []byte(" flite ")) {
		t.Skip("this FFmpeg has no flite, which makes the test speech")
	}
	if img := os.Getenv("AUDIOMIX_FFMPEG_IMAGE"); img != "" {
		if _, err := exec.LookPath("docker"); err != nil {
			t.Fatalf("AUDIOMIX_FFMPEG_IMAGE is set but docker is not installed")
		}
	}
}

// local runs the machine's FFmpeg in dir, for making test files.
func local(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("ffmpeg", append([]string{"-hide_banner", "-loglevel", "error", "-nostdin", "-y"}, args...)...)
	cmd.Dir = dir
	runCmd(t, cmd)
}

// mixer runs the FFmpeg under test in dir: the machine's, or the image's.
func mixer(t *testing.T, dir string, args ...string) string {
	t.Helper()
	full := append([]string{"-hide_banner", "-nostdin", "-y"}, args...)
	var cmd *exec.Cmd
	if img := os.Getenv("AUDIOMIX_FFMPEG_IMAGE"); img != "" {
		docker := []string{"run", "--rm", "--user", fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()),
			"-v", dir + ":" + dir, "-w", dir, "--entrypoint", "ffmpeg", img}
		cmd = exec.Command("docker", append(docker, full...)...)
	} else {
		cmd = exec.Command("ffmpeg", full...)
		cmd.Dir = dir
	}
	return runCmd(t, cmd)
}

func runCmd(t *testing.T, cmd *exec.Cmd) string {
	t.Helper()
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		s := stderr.String()
		if len(s) > 2000 {
			s = s[len(s)-2000:]
		}
		t.Fatalf("%s: %v\n%s", strings.Join(cmd.Args, " "), err, s)
	}
	return stderr.String()
}

func probeSeconds(t *testing.T, path string) float64 {
	t.Helper()
	out, err := exec.Command("ffprobe", "-v", "error", "-select_streams", "a:0", "-show_entries", "stream=duration", "-of", "csv=p=0", path).Output()
	if err != nil {
		t.Fatalf("ffprobe %s: %v", path, err)
	}
	var v float64
	if _, err := fmt.Sscanf(strings.TrimSpace(string(out)), "%g", &v); err != nil {
		t.Fatalf("ffprobe %s: %q", path, out)
	}
	return v
}

// readF32 reads a mono 32-bit float WAV that FFmpeg wrote.
func readF32(t *testing.T, path string) []float32 {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	i := bytes.Index(data, []byte("data"))
	if i < 0 {
		t.Fatalf("%s: no data chunk", path)
	}
	body := data[i+8:]
	s := make([]float32, len(body)/4)
	if err := binary.Read(bytes.NewReader(body[:len(s)*4]), binary.LittleEndian, s); err != nil {
		t.Fatal(err)
	}
	return s
}

// level is the RMS level in dBFS of s between a and b seconds.
func level(s []float32, a, b float64) float64 {
	i, j := int(a*SampleRate), int(b*SampleRate)
	if j > len(s) {
		j = len(s)
	}
	var sum float64
	for _, v := range s[i:j] {
		sum += float64(v) * float64(v)
	}
	return 10 * math.Log10(sum/float64(j-i)+1e-20)
}

// render mixes bed under the voice file and writes a mono float WAV.
func render(t *testing.T, dir, voice string, b Bed, total float64) []float32 {
	t.Helper()
	g, err := Filters(b, Mix{Input: 1, Voice: "[voice]", Total: total, Out: "[aout]"})
	if err != nil {
		t.Fatal(err)
	}
	graph := "[0:a]anull[voice];" + strings.Join(g, ";")
	args := append([]string{"-i", voice}, b.InputArgs()...)
	args = append(args, "-filter_complex", graph, "-map", "[aout]", "-c:a", "pcm_f32le", "-ar", fmt.Sprint(SampleRate), "out.wav")
	mixer(t, dir, args...)
	return readF32(t, filepath.Join(dir, "out.wav"))
}

// speechTrack writes a voice of total seconds: silence, a sentence, silence,
// the sentence again, silence. It returns where each sentence starts and ends.
func speechTrack(t *testing.T, dir string, gainDB float64) (string, [][2]float64, float64) {
	t.Helper()
	sentence := filepath.Join(dir, "sentence.wav")
	if _, err := os.Stat(sentence); err != nil {
		local(t, dir, "-f", "lavfi", "-i", "flite=text='The lighthouse keeper climbed the stairs every night. He never missed a single evening, until the light went out.':voice=slt",
			"-ar", fmt.Sprint(SampleRate), "-ac", "1", "-c:a", "pcm_f32le", sentence)
	}
	sd := probeSeconds(t, sentence)
	name := fmt.Sprintf("voice%+.0f.wav", gainDB)
	local(t, dir, "-f", "lavfi", "-i", fmt.Sprintf("anullsrc=r=%d:cl=mono", SampleRate), "-i", sentence, "-filter_complex",
		fmt.Sprintf("[0]atrim=0:2,asetpts=PTS-STARTPTS[s1];[0]atrim=0:2.5,asetpts=PTS-STARTPTS[s2];[0]atrim=0:2.5,asetpts=PTS-STARTPTS[s3];"+
			"[1]volume=%gdB,asplit[a][b];[s1][a][s2][b][s3]concat=n=5:v=0:a=1", gainDB),
		"-c:a", "pcm_f32le", filepath.Join(dir, name))
	spans := [][2]float64{{2, 2 + sd}, {4.5 + sd, 4.5 + 2*sd}}
	return name, spans, 7 + 2*sd
}

// music writes seconds of steady pink noise and a low tone: a bed whose level
// does not move by itself, so any change is the mixer's.
func music(t *testing.T, dir, name string, seconds float64, extra ...string) {
	t.Helper()
	args := []string{"-f", "lavfi", "-i", fmt.Sprintf("anoisesrc=d=%g:c=pink:a=0.15:s=7", seconds), "-f", "lavfi", "-i", fmt.Sprintf("sine=f=196:d=%g", seconds),
		"-filter_complex", "[0][1]amix=inputs=2:normalize=0"}
	local(t, dir, append(append(args, extra...), filepath.Join(dir, name))...)
}

func TestRender_TheMusicDips10To12DBWhileTheVoiceSpeaksAtAnyLevel(t *testing.T) {
	needTools(t)
	dir := t.TempDir()
	music(t, dir, "music.wav", 60, "-ac", "2", "-ar", "44100")
	for _, gain := range []float64{-12, 0, 10} {
		voice, spans, total := speechTrack(t, dir, gain)
		out := render(t, dir, voice, Bed{Path: "music.wav", Seconds: 60, Volume: DefaultVolume}, total)
		v := readF32(t, filepath.Join(dir, voice))
		if len(out) < len(v) {
			t.Fatalf("output %d samples, voice %d", len(out), len(v))
		}
		// The mix is a plain sum, so the music alone is the output less the voice.
		bedOnly := make([]float32, len(v))
		for i := range v {
			bedOnly[i] = out[i] - v[i]
		}
		speech, gaps := duckLevels(v, bedOnly, spans)
		dip := gaps - speech
		t.Logf("voice %+.0f dB (%.1f dBFS): music %.1f dBFS in pauses, %.1f dBFS while the voice sounds: dip %.1f dB",
			gain, level(v, spans[0][0], spans[0][1]), gaps, speech, dip)
		if dip < 10 || dip > 12 {
			t.Errorf("voice %+.0f dB: the music dips %.1f dB under speech, want 10 to 12", gain, dip)
		}
	}
}

func TestRender_TheVoiceComesOutSampleForSampleAsItWentIn(t *testing.T) {
	needTools(t)
	dir := t.TempDir()
	voice, _, total := speechTrack(t, dir, 0)
	// A silent "track": everything that comes out is the voice.
	local(t, dir, "-f", "lavfi", "-i", "anullsrc=r=44100:cl=stereo", "-t", "60", "silence.wav")
	out := render(t, dir, voice, Bed{Path: "silence.wav", Seconds: 60, Volume: 1}, total)
	v := readF32(t, filepath.Join(dir, voice))
	if math.Abs(float64(len(out)-len(v))) > 1 {
		t.Fatalf("output %d samples, voice %d", len(out), len(v))
	}
	var worst float64
	for i := range v {
		if i < len(out) {
			worst = math.Max(worst, math.Abs(float64(out[i]-v[i])))
		}
	}
	if worst > 1e-6 {
		t.Errorf("the voice changed by up to %g", worst)
	}
}

func TestRender_AShortTrackLoopsWithoutAGapInEveryFormat(t *testing.T) {
	needTools(t)
	dir := t.TempDir()
	local(t, dir, "-f", "lavfi", "-i", fmt.Sprintf("anullsrc=r=%d:cl=mono", SampleRate), "-t", "20", "-c:a", "pcm_f32le", "quiet.wav")
	formats := map[string][]string{
		"loop.wav": {"-ac", "1", "-ar", "22050"},
		"loop.mp3": {"-ac", "2", "-ar", "44100", "-c:a", "libmp3lame", "-b:a", "192k"},
		"loop.m4a": {"-ac", "2", "-ar", "48000", "-c:a", "aac", "-b:a", "160k"},
		// testdata/padded-aac.m4a: 3.0 s of AAC from the production image's encoder,
		// which decodes to 3.0186 s, the last 16 ms of it silent padding. Looping the
		// decoded file as it is puts that gap at every repeat.
		"padded-aac.m4a": nil,
	}
	for name, enc := range formats {
		if enc == nil {
			data, err := os.ReadFile(filepath.Join("testdata", name))
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
				t.Fatal(err)
			}
		} else {
			music(t, dir, name, 3.2, enc...)
		}
		secs := probeSeconds(t, filepath.Join(dir, name))
		out := render(t, dir, "quiet.wav", Bed{Path: name, Seconds: secs, Volume: 1}, 20)
		if got := float64(len(out)) / SampleRate; math.Abs(got-20) > 0.01 {
			t.Errorf("%s: %.3f s out, want 20", name, got)
		}
		// Between the fades the bed never stops: the longest run of samples below
		// -60 dBFS must be under 2 ms. Encoder padding at a seam is a run of about
		// 20 ms; the noise and the tone never stay that quiet that long.
		run, longest := 0, 0
		for _, v := range out[int(1.2*SampleRate):int(17.9*SampleRate)] {
			if math.Abs(float64(v)) < 1e-3 {
				run++
				longest = max(longest, run)
			} else {
				run = 0
			}
		}
		var windows []float64
		for a := 1.2; a < 17.9; a += 0.05 {
			windows = append(windows, level(out, a, a+0.05))
		}
		med := median(windows)
		t.Logf("%s (%.3f s): bed %.1f dBFS, longest quiet run %.2f ms", name, secs, med, float64(longest)*1000/SampleRate)
		if longest >= SampleRate/500 {
			t.Errorf("%s: %.1f ms of silence inside the bed: a gap at a seam", name, float64(longest)*1000/SampleRate)
		}
		// Seams fall at the track's length, then every length less the crossfade;
		// each 0.25 s around one must be within 1.5 dB of the bed.
		for seam := secs; seam < 17.5; seam += secs - LoopCrossfadeSeconds {
			if l := level(out, seam-0.125, seam+0.125); math.Abs(l-med) > 1.5 {
				t.Errorf("%s: %.1f dBFS around the seam at %.2f s, bed %.1f", name, l, seam, med)
			}
		}
	}
}

func TestRender_FadesAndVolumeLandWhereTheySay(t *testing.T) {
	needTools(t)
	dir := t.TempDir()
	local(t, dir, "-f", "lavfi", "-i", fmt.Sprintf("anullsrc=r=%d:cl=mono", SampleRate), "-t", "12", "-c:a", "pcm_f32le", "quiet.wav")
	music(t, dir, "music.wav", 30, "-ac", "1", "-ar", "48000", "-c:a", "pcm_f32le")
	full := render(t, dir, "quiet.wav", Bed{Path: "music.wav", Seconds: 30, Volume: 1}, 12)
	quarter := render(t, dir, "quiet.wav", Bed{Path: "music.wav", Seconds: 30, Volume: DefaultVolume}, 12)
	mid := level(full, 4, 8)
	// 25% amplitude is 12 dB down.
	if d := mid - level(quarter, 4, 8); math.Abs(d-12.04) > 0.1 {
		t.Errorf("25%% volume is %.2f dB down, want 12.04", d)
	}
	// One second in, two seconds out.
	if l := level(full, 0, 0.1); l > mid-15 {
		t.Errorf("the first 0.1 s is %.1f dBFS, the middle %.1f: no fade in", l, mid)
	}
	if l := level(full, 1.1, 1.6); math.Abs(l-mid) > 1 {
		t.Errorf("after the fade in: %.1f dBFS, middle %.1f", l, mid)
	}
	// Halfway through the fade out the level is half: about 6 dB down.
	if l := level(full, 10.9, 11.1); l > mid-4 || l < mid-9 {
		t.Errorf("halfway through the fade out: %.1f dBFS, middle %.1f", l, mid)
	}
	if l := level(full, 11.9, 12); l > mid-20 {
		t.Errorf("the last 0.1 s is %.1f dBFS: no fade out", l)
	}
}

func TestRender_LoudnessCorrectionBringsATrackToTheTarget(t *testing.T) {
	needTools(t)
	dir := t.TempDir()
	local(t, dir, "-f", "lavfi", "-i", fmt.Sprintf("anullsrc=r=%d:cl=mono", SampleRate), "-t", "40", "-c:a", "pcm_f32le", "quiet.wav")
	for _, src := range []struct {
		name   string
		gainDB float64
	}{{"soft.wav", -12}, {"loud.wav", 6}, {"whisper.wav", -26}} {
		music(t, dir, "raw-"+src.name, 45, "-ac", "1")
		local(t, dir, "-i", filepath.Join(dir, "raw-"+src.name), "-af", fmt.Sprintf("volume=%gdB", src.gainDB), filepath.Join(dir, src.name))
		lufs, err := ParseIntegratedLUFS(mixer(t, dir, MeasureArgs(src.name)...))
		if err != nil {
			t.Fatal(err)
		}
		gain := GainToTarget(lufs)
		out := render(t, dir, "quiet.wav", Bed{Path: src.name, Seconds: 45, Volume: 1, GainDB: gain}, 40)
		writeF32(t, filepath.Join(dir, "corrected.wav"), out)
		after, err := ParseIntegratedLUFS(mixer(t, dir, MeasureArgs("corrected.wav")...))
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("%s: %.1f LUFS, corrected by %+.1f dB to %.1f LUFS", src.name, lufs, gain, after)
		want := TargetLUFS
		if TargetLUFS-lufs > MaxGainDB {
			// Too quiet to reach the target: it gets the most boost allowed, no more.
			want = lufs + MaxGainDB
		}
		if math.Abs(after-want) > 1 {
			t.Errorf("%s: %.1f LUFS after correction, want %.1f", src.name, after, want)
		}
	}
}

func writeF32(t *testing.T, path string, s []float32) {
	t.Helper()
	var b bytes.Buffer
	n := uint32(len(s) * 4)
	b.WriteString("RIFF")
	binary.Write(&b, binary.LittleEndian, 36+n)
	b.WriteString("WAVEfmt ")
	for _, v := range []any{uint32(16), uint16(3), uint16(1), uint32(SampleRate), uint32(SampleRate * 4), uint16(4), uint16(32)} {
		binary.Write(&b, binary.LittleEndian, v)
	}
	b.WriteString("data")
	binary.Write(&b, binary.LittleEndian, n)
	binary.Write(&b, binary.LittleEndian, s)
	if err := os.WriteFile(path, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func mean(v []float64) float64 {
	var s float64
	for _, x := range v {
		s += x
	}
	return s / float64(len(v))
}

func median(v []float64) float64 {
	c := append([]float64(nil), v...)
	sort.Float64s(c)
	return c[len(c)/2]
}

// duckLevels measures the bed in 50 ms windows: under the voice, in the windows
// of each line where the voice itself sounds (above -40 dBFS, so the short gaps
// between words do not count), and in the pause between two lines, from 1 s
// after the first ends (once the release has brought the music back) to 0.2 s
// before the next starts. The pause after the last line is not used: the music
// is fading out there. It returns the mean level in dB of each set.
func duckLevels(voice, bed []float32, spans [][2]float64) (under, pause float64) {
	const win = 0.05
	var u, p []float64
	for k, s := range spans {
		for a := s[0]; a+win <= s[1]; a += win {
			if level(voice, a, a+win) > -40 {
				u = append(u, level(bed, a, a+win))
			}
		}
		if k+1 < len(spans) {
			for a := s[1] + 1.0; a+win <= spans[k+1][0]-0.2; a += win {
				p = append(p, level(bed, a, a+win))
			}
		}
	}
	return mean(u), mean(p)
}
