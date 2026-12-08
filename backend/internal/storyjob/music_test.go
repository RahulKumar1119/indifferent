package storyjob

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

type musicFiles struct {
	data map[string][]byte
	err  error
}

func (f *musicFiles) DownloadToFile(_ context.Context, _, key, path string) error {
	if f.err != nil {
		return f.err
	}
	data, ok := f.data[key]
	if !ok {
		return errors.New("no such key: " + key)
	}
	return os.WriteFile(path, data, 0o600)
}

type fixedProber struct {
	info  MediaInfo
	err   error
	paths []string
}

func (f *fixedProber) Probe(_ context.Context, path string) (MediaInfo, error) {
	f.paths = append(f.paths, path)
	return f.info, f.err
}

type fakeLoudness struct {
	lufs float64
	err  error
	seen []string
}

func (f *fakeLoudness) IntegratedLUFS(_ context.Context, _, path string) (float64, error) {
	f.seen = append(f.seen, path)
	return f.lufs, f.err
}

func musicJob() *Job {
	return &Job{
		UserID: "u1", JobID: "j1",
		Music: &Music{Source: "upload", Key: "storyvideo-music/u1/abc.mp3", Format: "mp3", Title: "My track", Volume: 0.25},
	}
}

func validAudio() MediaInfo {
	return MediaInfo{Duration: 12.5, HasAudio: true, AudioCodec: "mp3", AudioChannels: 2, AudioSampleRate: 44100}
}

func TestMusicBed_NilMeansNoMusic(t *testing.T) {
	v := &VideoRenderer{Fetch: &musicFiles{}, Prober: &fixedProber{}}
	j := musicJob()
	j.Music = nil
	bed, err := v.musicBed(context.Background(), j, t.TempDir())
	if err != nil || bed != nil {
		t.Fatalf("bed %v, %v", bed, err)
	}
}

func TestMusicBed_FetchesTheJobsCopyAndChecksTheRealFile(t *testing.T) {
	fetch := &musicFiles{data: map[string][]byte{"storyvideo/u1/j1/music.mp3": []byte("audio")}}
	j := musicJob()
	j.Music.Key = "storyvideo/u1/j1/music.mp3"
	probe := &fixedProber{info: validAudio()}
	loud := &fakeLoudness{lufs: -20}
	v := &VideoRenderer{Fetch: fetch, Bucket: "assets", Prober: probe, Loudness: loud}
	bed, err := v.musicBed(context.Background(), j, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if bed.Path != "music.mp3" || bed.Seconds != 12.5 || bed.Volume != 0.25 {
		t.Errorf("bed %+v", bed)
	}
	if bed.GainDB != 4 {
		t.Errorf("gain %v, want +4 to reach -16 LUFS", bed.GainDB)
	}
	if len(probe.paths) != 1 || probe.paths[0] == "" || len(loud.seen) != 1 || loud.seen[0] != "music.mp3" {
		t.Errorf("probe %v loudness %v", probe.paths, loud.seen)
	}
}

func TestMusicBed_LoudnessFailureKeepsTheTracksOwnLevel(t *testing.T) {
	fetch := &musicFiles{data: map[string][]byte{"storyvideo/u1/j1/music.mp3": []byte("audio")}}
	j := musicJob()
	j.Music.Key = "storyvideo/u1/j1/music.mp3"
	v := &VideoRenderer{Fetch: fetch, Bucket: "assets", Prober: &fixedProber{info: validAudio()}, Loudness: &fakeLoudness{err: errors.New("no ebur128")}, Logf: func(string, ...any) {}}
	bed, err := v.musicBed(context.Background(), j, t.TempDir())
	if err != nil || bed.GainDB != 0 {
		t.Fatalf("bed %+v, %v", bed, err)
	}
}

func TestMusicBed_RefusesWhatIsNotUsableMusic(t *testing.T) {
	for name, change := range map[string]func(*MediaInfo){
		"no sound":       func(m *MediaInfo) { m.HasAudio = false },
		"a video":        func(m *MediaInfo) { m.HasVideo = true; m.Width, m.Height = 1280, 720 },
		"wrong codec":    func(m *MediaInfo) { m.AudioCodec = "aac" },
		"under a second": func(m *MediaInfo) { m.Duration = 0.8 },
		"no duration":    func(m *MediaInfo) { m.Duration = 0 },
		"probe fails":    func(m *MediaInfo) { m.HasAudio = false },
	} {
		t.Run(name, func(t *testing.T) {
			fetch := &musicFiles{data: map[string][]byte{"storyvideo/u1/j1/music.mp3": []byte("audio")}}
			j := musicJob()
			j.Music.Key = "storyvideo/u1/j1/music.mp3"
			probe := &fixedProber{info: validAudio()}
			if name == "probe fails" {
				probe.err = errors.New("unreadable")
			} else {
				change(&probe.info)
			}
			v := &VideoRenderer{Fetch: fetch, Bucket: "assets", Prober: probe, Logf: func(string, ...any) {}}
			_, err := v.musicBed(context.Background(), j, t.TempDir())
			se := stepError(t, err)
			if se.Code != CodeMusicInvalid || se.Retryable {
				t.Errorf("code %s retryable %v: %v", se.Code, se.Retryable, err)
			}
			if se.Message == "" {
				t.Error("no message for the user")
			}
		})
	}
}

func TestMusicBed_MissingOrOversizedFiles(t *testing.T) {
	// A file that is not there any more: the upload's lifecycle may have removed it.
	j := musicJob()
	v := &VideoRenderer{Fetch: &musicFiles{data: map[string][]byte{}}, Bucket: "assets", Prober: &fixedProber{info: validAudio()}}
	_, err := v.musicBed(context.Background(), j, t.TempDir())
	if se := stepError(t, err); se.Code != CodeMusicUnavailable || se.Retryable {
		t.Errorf("code %s retryable %v", se.Code, se.Retryable)
	}

	// A file over 25 MB, as a fetched file on disk.
	fetch := &musicFiles{data: map[string][]byte{"storyvideo/u1/j1/music.mp3": make([]byte, musicMaxBytesForTest+1)}}
	j.Music.Key = "storyvideo/u1/j1/music.mp3"
	v = &VideoRenderer{Fetch: fetch, Bucket: "assets", Prober: &fixedProber{info: validAudio()}}
	_, err = v.musicBed(context.Background(), j, t.TempDir())
	if se := stepError(t, err); se.Code != CodeMusicInvalid {
		t.Errorf("code %s", se.Code)
	}
}

const musicMaxBytesForTest = 25 << 20

func TestMusicBed_AnUnexpectedVolumeIsOurError(t *testing.T) {
	fetch := &musicFiles{data: map[string][]byte{"storyvideo/u1/j1/music.mp3": []byte("audio")}}
	j := musicJob()
	j.Music.Key = "storyvideo/u1/j1/music.mp3"
	j.Music.Volume = 0
	v := &VideoRenderer{Fetch: fetch, Bucket: "assets", Prober: &fixedProber{info: validAudio()}}
	if _, err := v.musicBed(context.Background(), j, t.TempDir()); err == nil || !IsRetryable(err) {
		t.Errorf("err = %v", err)
	}
}

func stepError(t *testing.T, err error) *StepError {
	t.Helper()
	var se *StepError
	if !errors.As(err, &se) {
		t.Fatalf("not a step error: %v", err)
	}
	return se
}

// Real FFmpeg on a real M4A, through FFprobe and FFLoudness, so the worker's
// checks are proved on the formats people actually upload.
func TestMusicBed_RealFilesAreReadAndMeasured(t *testing.T) {
	if testing.Short() {
		t.Skip("runs ffmpeg; skipped with -short")
	}
	need := func() {
		t.Helper()
		for _, bin := range []string{"ffmpeg", "ffprobe"} {
			if _, err := lookPath(bin); err != nil {
				t.Skip(bin + " is not installed")
			}
		}
	}
	need()
	dir := t.TempDir()
	if err := runFF(dir, "-f", "lavfi", "-i", "sine=f=330:d=3", "-ac", "2", "-c:a", "aac", "-b:a", "128k", "tone.m4a"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "tone.m4a"))
	if err != nil {
		t.Fatal(err)
	}
	j := musicJob()
	j.Music = &Music{Source: "upload", Key: "storyvideo/u1/j1/music.m4a", Format: "m4a", Volume: 1}
	v := &VideoRenderer{
		Fetch: &musicFiles{data: map[string][]byte{j.Music.Key: data}}, Bucket: "assets",
		Prober: FFprobe{}, Loudness: FFLoudness{}, Logf: func(string, ...any) {},
	}
	bed, err := v.musicBed(context.Background(), j, dir)
	if err != nil {
		t.Fatal(err)
	}
	if bed.Path != "music.m4a" || bed.Seconds < 2.9 || bed.Seconds > 3.1 || bed.GainDB == 0 {
		t.Errorf("bed %+v", bed)
	}
}

var (
	lookPath = func(bin string) (string, error) { return execLookPath(bin) }
	runFF    = func(dir string, args ...string) error { return execFF(dir, args...) }
)

func execLookPath(bin string) (string, error) {
	return exec.LookPath(bin)
}

func execFF(dir string, args ...string) error {
	cmd := exec.Command("ffmpeg", append([]string{"-hide_banner", "-loglevel", "error", "-nostdin", "-y"}, args...)...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return errors.New(string(out))
	}
	return nil
}
