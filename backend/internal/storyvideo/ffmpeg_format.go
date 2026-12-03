package storyvideo

import (
	"fmt"
	"strings"

	"github.com/rahul/indifferent/backend/internal/audiomix"
	"github.com/rahul/indifferent/backend/internal/models"
	"github.com/rahul/indifferent/backend/internal/shorts/render"
)

// BackgroundDim darkens the background of a story format a little, so the card,
// the bubbles and the captions stand out from any clip.
const BackgroundDim = -0.08

// FormatSpec is everything the render command of a story format (#332) needs:
// one background behind the whole video, each line's narration, the overlay
// drawing, and optionally captions and sound cues.
type FormatSpec struct {
	// Background is the picture or clip; its NarrationPath is not used.
	Background Scene
	// Narrations are the lines' audio files, in order.
	Narrations []string
	Timeline   Timeline
	// OverlayPath is the ASS file BuildOverlay makes, and FontsDir the directory
	// the overlay's fonts (FontFiles) were written to. Both are relative to the
	// directory FFmpeg runs in.
	OverlayPath string
	FontsDir    string
	// CaptionsPath and Caption are as in Spec; empty for no captions (a chat
	// shows its text in the bubbles).
	CaptionsPath string
	Caption      models.CaptionStyle
	// CuesPath is a WAV of sound cues (ChatCues) to mix under the narration, or
	// empty for none.
	CuesPath string
	// Music is a background track, or nil for none, as in Spec. It ducks under
	// the narration only: the sound cues are mixed in at their own level and do
	// not lower it.
	Music      *audiomix.Bed
	OutputPath string
}

// BuildFormatArgs returns the arguments for one FFmpeg run that renders a story
// format, in the same output format as BuildArgs. The background is framed and
// moves as a scene's picture does in a story, but plays for the whole video
// without cuts; the overlay is drawn over it, then the captions.
func BuildFormatArgs(spec FormatSpec) ([]string, error) {
	n := len(spec.Narrations)
	switch {
	case n == 0:
		return nil, fmt.Errorf("a video needs at least one line")
	case len(spec.Timeline.Slots) != n:
		return nil, fmt.Errorf("%d lines for a timeline of %d", n, len(spec.Timeline.Slots))
	case spec.OutputPath == "":
		return nil, fmt.Errorf("no output path")
	case spec.Background.MediaPath == "":
		return nil, fmt.Errorf("no background")
	case spec.Background.Width <= 0 || spec.Background.Height <= 0:
		return nil, fmt.Errorf("the background's size is unknown")
	}
	for name, p := range map[string]string{"overlay": spec.OverlayPath, "fonts": spec.FontsDir} {
		if err := safeFilterPath(p); err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
	}
	if spec.CaptionsPath != "" {
		if err := safeFilterPath(spec.CaptionsPath); err != nil {
			return nil, fmt.Errorf("captions: %w", err)
		}
	}

	total := spec.Timeline.Total
	show := fmt.Sprintf("%.3f", total)
	var args []string
	switch spec.Background.Kind {
	case KindPhoto:
		args = append(args, "-loop", "1", "-framerate", fmt.Sprint(FPS), "-t", show, "-i", spec.Background.MediaPath)
	case KindVideo:
		args = append(args, "-stream_loop", "-1", "-t", show, "-i", spec.Background.MediaPath)
	default:
		return nil, fmt.Errorf("unknown background kind %q", spec.Background.Kind)
	}
	for i, p := range spec.Narrations {
		if p == "" {
			return nil, fmt.Errorf("line %d has no narration", i+1)
		}
		args = append(args, "-i", p)
	}
	if spec.CuesPath != "" {
		args = append(args, "-i", spec.CuesPath)
	}
	if spec.Music != nil {
		args = append(args, spec.Music.InputArgs()...)
	}

	graph := []string{
		sceneVideoFilter(0, spec.Background, Slot{Start: 0, Span: total, Show: total}),
		fmt.Sprintf("[v0]eq=brightness=%.2f[bg]", BackgroundDim),
		fmt.Sprintf("[bg]subtitles=filename=%s:fontsdir=%s[ov]", spec.OverlayPath, spec.FontsDir),
	}
	last := "[ov]"
	if spec.CaptionsPath != "" {
		graph = append(graph, fmt.Sprintf("%s%s[vout]", last, render.SubtitlesFilter(spec.CaptionsPath, spec.Caption)))
		last = "[vout]"
	}

	var audio []string
	for i := range spec.Narrations {
		slot := spec.Timeline.Slots[i]
		graph = append(graph, fmt.Sprintf("[%d:a]aresample=48000,apad=whole_dur=%.3f,atrim=0:%.3f,asetpts=PTS-STARTPTS[a%d]",
			1+i, slot.Span, slot.Span, i))
		audio = append(audio, fmt.Sprintf("[a%d]", i))
	}
	voice := "[aout]"
	if spec.CuesPath != "" || spec.Music != nil {
		voice = "[voice]"
	}
	graph = append(graph, fmt.Sprintf("%sconcat=n=%d:v=0:a=1,apad=whole_dur=%.3f%s", strings.Join(audio, ""), n, total, voice))
	var others []string
	if spec.CuesPath != "" {
		graph = append(graph, fmt.Sprintf("[%d:a]aresample=48000,aformat=channel_layouts=mono[cues]", 1+n))
		others = append(others, "[cues]")
	}
	switch {
	case spec.Music != nil:
		music, err := audiomix.Filters(*spec.Music, audiomix.Mix{Input: 1 + n + len(others), Voice: voice, Others: others, Total: total, Out: "[aout]"})
		if err != nil {
			return nil, err
		}
		graph = append(graph, music...)
	case spec.CuesPath != "":
		// The cues stay under the voice: amix without normalising keeps both at
		// their own level instead of halving the narration.
		graph = append(graph, "[voice][cues]amix=inputs=2:duration=first:dropout_transition=0:normalize=0[aout]")
	}

	args = append(args,
		"-filter_complex", strings.Join(graph, ";"),
		"-map", last, "-map", "[aout]",
		"-c:v", "libx264", "-preset", "veryfast", "-crf", "23", "-pix_fmt", "yuv420p", "-r", fmt.Sprint(FPS),
		"-c:a", "aac", "-b:a", "128k", "-ar", "48000",
		"-movflags", "+faststart",
		"-t", fmt.Sprintf("%.3f", total),
		"-y", spec.OutputPath,
	)
	return args, nil
}
