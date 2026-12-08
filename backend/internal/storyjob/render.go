package storyjob

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/rahul/indifferent/backend/internal/audiomix"
	"github.com/rahul/indifferent/backend/internal/music"
	"github.com/rahul/indifferent/backend/internal/shorts/render"
	"github.com/rahul/indifferent/backend/internal/storyplan"
	"github.com/rahul/indifferent/backend/internal/storyvideo"
)

// FFmpegRunner runs FFmpeg. storyvideo.FFmpeg satisfies it.
type FFmpegRunner interface {
	Run(ctx context.Context, dir string, args []string, total float64, onPercent func(int)) error
}

// Fetcher downloads a stored file to disk. *storage.S3Client satisfies it.
type Fetcher interface {
	DownloadToFile(ctx context.Context, bucket, key, path string) error
}

// VideoRenderer renders a job whose media and narration are prepared.
type VideoRenderer struct {
	Fetch  Fetcher
	Bucket string
	FFmpeg FFmpegRunner
	Prober Prober
	// Loudness measures a music track's level so it is set the same wherever it
	// came from (#334). Nil leaves it uncorrected.
	Loudness Loudness
	Logf     func(format string, args ...any)
}

var _ Renderer = (*VideoRenderer)(nil)

// lengthTolerance is how far the finished video's length may differ from the
// timeline's. The encoder rounds to whole frames and the audio to whole
// packets, so an exact match is not expected.
const lengthTolerance = 0.5

// Render makes the video. It fetches each scene's picture, narration and word
// timings, lays the scenes out from the narration's real length, builds the
// captions and the FFmpeg command (package storyvideo), runs it, and then
// checks the file before it is called done: a picture and a sound stream, the
// right size, and a length that matches the plan. FFmpeg exiting without error
// is not proof of a good video.
//
// The captions file is written into workDir and named relatively, and FFmpeg is
// run in workDir, so no path has to be escaped inside a filter.
func (v *VideoRenderer) Render(ctx context.Context, job *Job, workDir, outPath string, onPercent func(int)) (float64, error) {
	if storyplan.Verbatim(job.Format) {
		return v.renderFormat(ctx, job, workDir, outPath, onPercent)
	}
	n := len(job.Scenes)
	scenes := make([]storyvideo.Scene, n)
	seconds := make([]float64, n)
	words := make([]storyvideo.SceneWords, n)

	for i, s := range job.Scenes {
		num := i + 1
		if s.Media == nil || s.Voice == nil {
			return 0, internalError(num, fmt.Errorf("scene %d is not prepared for rendering", num))
		}
		mediaPath := filepath.Join(workDir, fmt.Sprintf("scene-%02d-media%s", num, filepath.Ext(s.Media.Key)))
		voicePath := filepath.Join(workDir, fmt.Sprintf("scene-%02d-voice.mp3", num))
		for _, f := range []struct{ key, path string }{{s.Media.Key, mediaPath}, {s.Voice.AudioKey, voicePath}} {
			if err := v.Fetch.DownloadToFile(ctx, v.Bucket, f.key, f.path); err != nil {
				return 0, internalError(num, fmt.Errorf("fetching a prepared file: %w", err))
			}
		}
		scenes[i] = storyvideo.Scene{
			Kind: storyvideo.MediaKind(s.Media.Kind), MediaPath: mediaPath,
			Width: s.Media.Width, Height: s.Media.Height, NarrationPath: voicePath,
		}
		seconds[i] = s.Voice.Seconds
		words[i] = v.wordsFor(ctx, job, i, workDir)
	}

	tl, err := storyvideo.BuildTimeline(seconds)
	if err != nil {
		return 0, wrapTimelineError(err)
	}
	placed, err := storyvideo.PlaceWords(words, tl)
	if err != nil {
		return 0, internalError(0, err)
	}

	captions := ""
	if len(placed.Words) > 0 {
		doc, ext := render.BuildCaptions(placed.Words, job.Caption, placed.BreakBefore)
		captions = "captions" + ext
		if err := os.WriteFile(filepath.Join(workDir, captions), []byte(doc), 0o600); err != nil {
			return 0, internalError(0, fmt.Errorf("writing the captions: %w", err))
		}
	}

	music, err := v.musicBed(ctx, job, workDir)
	if err != nil {
		return 0, err
	}
	args, err := storyvideo.BuildArgs(storyvideo.Spec{
		Scenes: scenes, Timeline: tl, CaptionsPath: captions, Caption: job.Caption, Music: music, OutputPath: outPath,
	})
	if err != nil {
		return 0, internalError(0, err)
	}
	if err := v.FFmpeg.Run(ctx, workDir, args, tl.Total, onPercent); err != nil {
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		return 0, internalError(0, fmt.Errorf("rendering: %w", err))
	}
	return v.check(ctx, outPath, tl.Total)
}

// wordsFor gets the caption words of scene i: from Polly's timings if they are
// stored and usable, otherwise spread evenly across the audio.
func (v *VideoRenderer) wordsFor(ctx context.Context, job *Job, i int, workDir string) storyvideo.SceneWords {
	s := job.Scenes[i]
	sw := storyvideo.SceneWords{AudioSeconds: s.Voice.Seconds}
	if s.Voice.MarksKey != "" {
		path := filepath.Join(workDir, fmt.Sprintf("scene-%02d-marks.jsonl", i+1))
		if err := v.Fetch.DownloadToFile(ctx, v.Bucket, s.Voice.MarksKey, path); err == nil {
			if data, err := os.ReadFile(path); err == nil {
				if w, err := storyvideo.WordsFromMarks(s.Narration, data, s.Voice.Seconds); err == nil {
					sw.Words = w
					return sw
				}
			}
		}
		v.logf("storyjob scene=%d captions=spread_evenly the stored word timings could not be used", i+1)
	}
	sw.Words = storyvideo.EvenWords(s.Narration, s.Voice.Seconds)
	return sw
}

// check proves the file is the video that was asked for and returns its length.
func (v *VideoRenderer) check(ctx context.Context, path string, want float64) (float64, error) {
	info, err := v.Prober.Probe(ctx, path)
	if err != nil {
		return 0, internalError(0, fmt.Errorf("the finished video cannot be read: %w", err))
	}
	var problems []string
	if !info.HasVideo {
		problems = append(problems, "it has no picture")
	}
	if !info.HasAudio {
		problems = append(problems, "it has no sound")
	}
	if info.Width != storyvideo.Width || info.Height != storyvideo.Height {
		problems = append(problems, fmt.Sprintf("it is %dx%d, not %dx%d", info.Width, info.Height, storyvideo.Width, storyvideo.Height))
	}
	if math.Abs(info.Duration-want) > lengthTolerance {
		problems = append(problems, fmt.Sprintf("it runs %.1f s, not the planned %.1f s", info.Duration, want))
	}
	if len(problems) > 0 {
		return 0, internalError(0, fmt.Errorf("the finished video is wrong: %v", problems))
	}
	return info.Duration, nil
}

func (v *VideoRenderer) logf(format string, args ...any) {
	if v.Logf != nil {
		v.Logf(format, args...)
	}
}

func wrapTimelineError(err error) error {
	var tooLong *storyvideo.TooLongError
	if asTooLong(err, &tooLong) {
		return &StepError{Code: CodeNarrationTooLong, Message: tooLong.UserMessage(), Err: err}
	}
	return internalError(0, err)
}

// renderFormat makes the video of a story format (#332): the one background
// for the whole video, each line's narration, the overlay (post card, speaker
// names or chat screen) and, except for a chat, word-timed captions. A post's
// title is on its card, so its first scene has no captions; a chat's text is in
// its bubbles, so it has none, and gets sound cues instead.
func (v *VideoRenderer) renderFormat(ctx context.Context, job *Job, workDir, outPath string, onPercent func(int)) (float64, error) {
	n := len(job.Scenes)
	if n == 0 || job.Scenes[0].Media == nil {
		return 0, internalError(0, fmt.Errorf("the background is not prepared for rendering"))
	}
	bg := job.Scenes[0].Media
	bgPath := filepath.Join(workDir, "background"+filepath.Ext(bg.Key))
	if err := v.Fetch.DownloadToFile(ctx, v.Bucket, bg.Key, bgPath); err != nil {
		return 0, internalError(0, fmt.Errorf("fetching the background: %w", err))
	}

	chat := job.Format == storyplan.FormatChat
	narrations := make([]string, n)
	seconds := make([]float64, n)
	words := make([]storyvideo.SceneWords, n)
	lines := make([]storyvideo.OverlayLine, n)
	for i, s := range job.Scenes {
		num := i + 1
		if s.Voice == nil {
			return 0, internalError(num, fmt.Errorf("line %d is not narrated", num))
		}
		narrations[i] = filepath.Join(workDir, fmt.Sprintf("scene-%02d-voice.mp3", num))
		if err := v.Fetch.DownloadToFile(ctx, v.Bucket, s.Voice.AudioKey, narrations[i]); err != nil {
			return 0, internalError(num, fmt.Errorf("fetching a prepared file: %w", err))
		}
		seconds[i] = s.Voice.Seconds
		lines[i] = storyvideo.OverlayLine{Text: s.Narration, Speaker: s.Speaker}
		words[i] = storyvideo.SceneWords{AudioSeconds: s.Voice.Seconds}
		if !chat && !(job.Format == storyplan.FormatReddit && i == 0) {
			words[i] = v.wordsFor(ctx, job, i, workDir)
		}
	}

	tl, err := storyvideo.BuildTimeline(seconds)
	if err != nil {
		return 0, wrapTimelineError(err)
	}
	spec := storyvideo.FormatSpec{
		Background: storyvideo.Scene{Kind: storyvideo.MediaKind(bg.Kind), MediaPath: bgPath, Width: bg.Width, Height: bg.Height},
		Narrations: narrations, Timeline: tl, OverlayPath: "overlay.ass", FontsDir: "fonts", OutputPath: outPath,
	}

	if !chat {
		placed, err := storyvideo.PlaceWords(words, tl)
		if err != nil {
			return 0, internalError(0, err)
		}
		if len(placed.Words) > 0 {
			doc, ext := render.BuildCaptions(placed.Words, job.Caption, placed.BreakBefore)
			spec.CaptionsPath, spec.Caption = "captions"+ext, job.Caption
			if err := os.WriteFile(filepath.Join(workDir, spec.CaptionsPath), []byte(doc), 0o600); err != nil {
				return 0, internalError(0, fmt.Errorf("writing the captions: %w", err))
			}
		}
	}

	position := job.Caption.Position
	if position == "" {
		position = "bottom"
	}
	overlay, err := storyvideo.BuildOverlay(storyvideo.Overlay{
		Format: job.Format, Title: job.Title, Speakers: job.Speakers, Lines: lines, CaptionPosition: position,
	}, tl)
	if err != nil {
		return 0, internalError(0, err)
	}
	if err := os.WriteFile(filepath.Join(workDir, spec.OverlayPath), []byte(overlay), 0o600); err != nil {
		return 0, internalError(0, fmt.Errorf("writing the overlay: %w", err))
	}
	fonts := filepath.Join(workDir, spec.FontsDir)
	if err := os.MkdirAll(fonts, 0o700); err != nil {
		return 0, internalError(0, fmt.Errorf("making the fonts directory: %w", err))
	}
	for name, data := range storyvideo.FontFiles() {
		if err := os.WriteFile(filepath.Join(fonts, name), data, 0o600); err != nil {
			return 0, internalError(0, fmt.Errorf("writing a font: %w", err))
		}
	}
	if chat {
		spec.CuesPath = "cues.wav"
		cues := storyvideo.ChatCues(storyvideo.ChatStates(lines, tl), tl.Total)
		if err := os.WriteFile(filepath.Join(workDir, spec.CuesPath), cues, 0o600); err != nil {
			return 0, internalError(0, fmt.Errorf("writing the sound cues: %w", err))
		}
	}

	spec.Music, err = v.musicBed(ctx, job, workDir)
	if err != nil {
		return 0, err
	}
	args, err := storyvideo.BuildFormatArgs(spec)
	if err != nil {
		return 0, internalError(0, err)
	}
	if err := v.FFmpeg.Run(ctx, workDir, args, tl.Total, onPercent); err != nil {
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		return 0, internalError(0, fmt.Errorf("rendering: %w", err))
	}
	return v.check(ctx, outPath, tl.Total)
}

// musicBed fetches the job's background music and checks that it really is
// usable audio before it reaches FFmpeg. Nil means no music, which is how every
// video before #334 was made. A bad file fails the job with a message the user
// can act on, rather than a video made silently without the music they chose.
func (v *VideoRenderer) musicBed(ctx context.Context, job *Job, workDir string) (*audiomix.Bed, error) {
	m := job.Music
	if m == nil {
		return nil, nil
	}
	ext := extensionOf(m.Key)
	switch ext {
	case "mp3", "m4a", "wav":
	default:
		return nil, &StepError{Code: CodeMusicInvalid, Err: fmt.Errorf("key %q", m.Key),
			Message: "The music file isn't an MP3, M4A or WAV. Choose another file."}
	}
	name := "music." + ext
	path := filepath.Join(workDir, name)
	if err := v.Fetch.DownloadToFile(ctx, v.Bucket, m.Key, path); err != nil {
		return nil, &StepError{Code: CodeMusicUnavailable, Err: err,
			Message: "The music file is no longer available. Upload it or choose a track again."}
	}
	fi, err := os.Stat(path)
	if err != nil {
		return nil, v.internalMusic(err)
	}
	if fi.Size() > music.MaxUploadBytes {
		return nil, &StepError{Code: CodeMusicInvalid, Err: fmt.Errorf("%d bytes", fi.Size()),
			Message: "The music file is larger than 25 MB. Choose a smaller file."}
	}
	info, err := v.Prober.Probe(ctx, path)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, &StepError{Code: CodeMusicInvalid, Err: err,
			Message: "The music file couldn't be read. Choose an MP3, M4A or WAV file."}
	}
	problem := ""
	switch {
	case info.HasVideo:
		problem = "The music file is a video, not just sound."
	case !info.HasAudio:
		problem = "The music file has no sound."
	case !music.CodecAllowed(ext, info.AudioCodec):
		problem = "The music file isn't in the format its name says."
	case info.Duration < music.MinSeconds:
		problem = "The music is shorter than 1 second, so it cannot sit under the video."
	}
	if problem != "" {
		return nil, &StepError{Code: CodeMusicInvalid, Err: fmt.Errorf("%s: %+v", m.Key, info),
			Message: "The music file can't be used: " + problem + " Choose another."}
	}
	bed := &audiomix.Bed{Path: name, Seconds: info.Duration, Volume: m.Volume}
	if bed.Volume <= 0 || bed.Volume > 1 {
		// A stored value that is wrong is ours, not the user's; the API refuses it.
		return nil, v.internalMusic(fmt.Errorf("volume %v", m.Volume))
	}
	if v.Loudness != nil {
		lufs, err := v.Loudness.IntegratedLUFS(ctx, workDir, name)
		switch {
		case err == nil:
			bed.GainDB = audiomix.GainToTarget(lufs)
			v.logf("storyjob job=%s music=%s loudness=%.1f LUFS gain=%+.1f dB", job.JobID, m.Key, lufs, bed.GainDB)
		case ctx.Err() != nil:
			return nil, ctx.Err()
		default:
			// The level is a nicety; a failed measurement leaves the file at its
			// own level rather than stopping a video the user asked for.
			v.logf("storyjob job=%s music loudness measurement failed: %v", job.JobID, err)
		}
	}
	return bed, nil
}

// extensionOf is the lower-case extension of a key, for the music file name.
func extensionOf(path string) string {
	if i := strings.LastIndex(path, "."); i >= 0 {
		return strings.ToLower(path[i+1:])
	}
	return ""
}

func (v *VideoRenderer) internalMusic(err error) error {
	return internalError(0, fmt.Errorf("music: %w", err))
}
