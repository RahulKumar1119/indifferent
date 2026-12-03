// Package audiomix lays a background music bed under a video's voice (#334).
// It knows nothing about stories, Shorts or quiz videos, or about where the
// music came from: it is given a music file and the label of the voice in an
// FFmpeg filter graph, and returns the filters that fit the music to the
// video's length, set its level, fade it in and out, lower it while the voice
// speaks and mix it under the voice.
//
// The voice itself passes through unchanged: it is split once, one copy goes to
// the mix as it is, and the other only drives the ducking. Mixing is a plain
// sum (amix with normalize=0), so the voice keeps its level.
//
// The output is mono at 48 kHz, as the story narration is, so a video with
// music has the same audio format as one without.
package audiomix

import (
	"fmt"
	"math"
	"strings"
)

const (
	// SampleRate is the rate the bed is mixed at: the story narration's rate.
	SampleRate = 48000
	// DefaultVolume is the bed's level when the person has not moved the
	// slider: 25%, an amplitude factor applied after loudness correction.
	DefaultVolume = 0.25
	// FadeInSeconds and FadeOutSeconds shape the start and the end of the bed.
	// A video too short for both gets fades of a quarter of its length each.
	FadeInSeconds  = 1.0
	FadeOutSeconds = 2.0
	// LoopCrossfadeSeconds is how long the end of a short track blends into its
	// start each time it repeats, so the seam has neither a gap nor a jump.
	LoopCrossfadeSeconds = 0.5
	// MinSeconds is the shortest track that can be looped under a video.
	MinSeconds = 1.0
	// TargetLUFS is the integrated loudness a track is corrected to before the
	// volume is applied, so 25% means about the same on every track.
	TargetLUFS = -16.0
	// MaxGainDB bounds the loudness correction either way: a near-silent track
	// is not boosted into noise, and a very loud one is not cut to nothing.
	MaxGainDB = 20.0
)

// Ducking: while the voice speaks, the bed is lowered by about 11 dB (the
// target is 10 to 12 dB), and it comes back up in the pauses. The voice is not
// used as the key directly, because then the dip would depend on how loud the
// voice is. Instead a copy of it is gated (so room noise between words does not
// count), raised by keyBoostDB and limited at keyLimit, which turns any speech
// into a key of about the same level, and the compressor follows the key's
// peaks rather than its average, so the short gaps between words do not let the
// music bob up. With the key at the limit (-6 dBFS) and the threshold at
// -18.1 dBFS, a ratio of 20 takes the bed down 11.4 dB; the 600 ms release lets
// it back up in a pause. Measured with FFmpeg 4.4 and in the production render
// image (scripts/ops/music_mix_check.sh): 10.5 to 10.8 dB under speech at three
// levels 22 dB apart, 11.2 to 11.8 dB in finished story videos.
const (
	keyHighpassHz   = 120
	keyGate         = "agate=threshold=0.003:ratio=9000:attack=1:release=60"
	keyBoostDB      = 50
	keyLimit        = 0.5
	duckThreshold   = 0.125
	duckRatio       = 20
	duckAttackMS    = 15
	duckReleaseMS   = 600
	duckKnee        = 2
	loopMarginFrame = SampleRate / 10
)

// Bed is the music to lay under a video.
type Bed struct {
	// Path is the music file: a name the worker chose in its own work
	// directory, relative to where FFmpeg runs or absolute.
	Path string
	// Seconds is the length of the file's audio stream, as a probe reports it.
	// It decides whether the music is looped or cut, and it is also where the
	// music is cut before looping, which drops the padding some encoders (AAC)
	// leave at the end and would otherwise be heard as a gap at every repeat.
	Seconds float64
	// Volume is the bed's level from 0 (exclusive) to 1: an amplitude factor
	// applied after the loudness correction. DefaultVolume is 25%.
	Volume float64
	// GainDB corrects the track's loudness to TargetLUFS (see GainToTarget).
	// Zero applies no correction.
	GainDB float64
}

// Mix says where the bed goes in a filter graph.
type Mix struct {
	// Input is the bed's input index in the FFmpeg command (the position of
	// the "-i" InputArgs returns).
	Input int
	// Voice is the label of the voice, for example "[voice]". It is consumed:
	// the mix uses it both as the key for the ducking and as the first input of
	// the mix, whose length the output takes.
	Voice string
	// Others are labels mixed in at their own level that do not duck the music,
	// such as a chat's sound cues.
	Others []string
	// Total is the video's length in seconds.
	Total float64
	// Out is the label the mixed audio is written to, for example "[aout]".
	Out string
}

// InputArgs are the bed's input arguments, to append where Mix.Input says.
func (b Bed) InputArgs() []string {
	return []string{"-i", b.Path}
}

// Validate refuses a bed that would make an invalid or unsafe command.
func (b Bed) Validate() error {
	if err := safePath(b.Path); err != nil {
		return fmt.Errorf("music: %w", err)
	}
	if !finite(b.Seconds) || b.Seconds < MinSeconds {
		return fmt.Errorf("music: a track must be at least %.0f second long (got %v)", MinSeconds, b.Seconds)
	}
	if !finite(b.Volume) || b.Volume <= 0 || b.Volume > 1 {
		return fmt.Errorf("music: volume must be above 0 and at most 1 (got %v)", b.Volume)
	}
	if !finite(b.GainDB) || math.Abs(b.GainDB) > MaxGainDB {
		return fmt.Errorf("music: loudness correction must be within %.0f dB (got %v)", MaxGainDB, b.GainDB)
	}
	return nil
}

// Filters returns the filter graph statements that lay b under m.Voice and
// write the result to m.Out. Every label they create starts with "mus", so
// they cannot clash with the caller's.
func Filters(b Bed, m Mix) ([]string, error) {
	if err := b.Validate(); err != nil {
		return nil, err
	}
	switch {
	case m.Input < 0:
		return nil, fmt.Errorf("music: input index %d", m.Input)
	case !finite(m.Total) || m.Total <= 0:
		return nil, fmt.Errorf("music: the video's length must be positive (got %v)", m.Total)
	case !isLabel(m.Voice) || !isLabel(m.Out):
		return nil, fmt.Errorf("music: voice %q and out %q must be [labels]", m.Voice, m.Out)
	}
	for _, o := range m.Others {
		if !isLabel(o) {
			return nil, fmt.Errorf("music: %q is not a [label]", o)
		}
	}
	total := num(m.Total)
	src := fmt.Sprintf("[%d:a]atrim=0:%s,asetpts=PTS-STARTPTS,aresample=%d,aformat=channel_layouts=mono", m.Input, num(b.Seconds), SampleRate)
	var graph []string
	if b.Seconds >= m.Total {
		graph = append(graph, src+",atrim=0:"+total+",asetpts=PTS-STARTPTS[musfit]")
	} else {
		graph = append(graph, loop(src, b.Seconds, m.Total)...)
	}
	fadeIn := math.Min(FadeInSeconds, m.Total/4)
	fadeOut := math.Min(FadeOutSeconds, m.Total/4)
	graph = append(graph,
		fmt.Sprintf("[musfit]volume=%s,afade=t=in:st=0:d=%s,afade=t=out:st=%s:d=%s[musbed]",
			num(b.Volume*math.Pow(10, b.GainDB/20)), num(fadeIn), num(m.Total-fadeOut), num(fadeOut)),
		fmt.Sprintf("%sasplit=2[musvoice][muskeyin]", m.Voice),
		fmt.Sprintf("[muskeyin]highpass=f=%d,%s,volume=%ddB,alimiter=limit=%s:attack=1:release=50:level=0[muskey]",
			keyHighpassHz, keyGate, keyBoostDB, num(keyLimit)),
		fmt.Sprintf("[musbed][muskey]sidechaincompress=threshold=%s:ratio=%d:attack=%d:release=%d:knee=%d:detection=peak:makeup=1[musducked]",
			num(duckThreshold), duckRatio, duckAttackMS, duckReleaseMS, duckKnee),
		fmt.Sprintf("[musvoice]%s[musducked]amix=inputs=%d:duration=first:dropout_transition=0:normalize=0%s",
			strings.Join(m.Others, ""), 2+len(m.Others), m.Out),
	)
	return graph, nil
}

// loop repeats a track shorter than the video. The video starts with the
// track's own beginning; from then on a unit is repeated gaplessly (aloop on
// decoded samples) that is the body of the track followed by its last
// LoopCrossfadeSeconds blended into its first. So the track plays as written,
// and every time it comes round, its end fades into its start instead of
// jumping there:
//
//	head | body | tail x head | body | tail x head | body ...
func loop(src string, seconds, total float64) []string {
	xf := math.Min(LoopCrossfadeSeconds, seconds/4)
	unit := seconds - xf
	size := int(math.Ceil(unit*SampleRate)) + loopMarginFrame
	return []string{
		src + ",asplit=4[mushead][musxhead][mustail][musbody]",
		fmt.Sprintf("[mushead]atrim=0:%s,asetpts=PTS-STARTPTS[musstart]", num(xf)),
		fmt.Sprintf("[mustail]atrim=%s:%s,asetpts=PTS-STARTPTS[musend]", num(seconds-xf), num(seconds)),
		fmt.Sprintf("[musxhead]atrim=0:%s,asetpts=PTS-STARTPTS[musnext]", num(xf)),
		fmt.Sprintf("[musend][musnext]acrossfade=d=%s:c1=qsin:c2=qsin[musseam]", num(xf)),
		fmt.Sprintf("[musbody]atrim=%s:%s,asetpts=PTS-STARTPTS[musmid]", num(xf), num(seconds-xf)),
		// aloop keeps at most size samples; at the end of its input it loops
		// what it has, so the margin only has to be large enough, not exact.
		fmt.Sprintf("[musmid][musseam]concat=n=2:v=0:a=1,aloop=loop=-1:size=%d[musrepeat]", size),
		fmt.Sprintf("[musstart][musrepeat]concat=n=2:v=0:a=1,atrim=0:%s,asetpts=PTS-STARTPTS[musfit]", num(total)),
	}
}

// MeasureArgs are the arguments for an FFmpeg run that measures a file's
// integrated loudness; ParseIntegratedLUFS reads the result from its log.
func MeasureArgs(path string) []string {
	return []string{"-hide_banner", "-nostats", "-i", path, "-map", "0:a:0", "-af", "ebur128=framelog=verbose", "-f", "null", "-"}
}

// ParseIntegratedLUFS reads the integrated loudness from the summary that the
// ebur128 filter prints at the end of a MeasureArgs run.
func ParseIntegratedLUFS(log string) (float64, error) {
	i := strings.LastIndex(log, "Summary:")
	if i < 0 {
		return 0, fmt.Errorf("no loudness summary in the log")
	}
	for _, line := range strings.Split(log[i:], "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 3 && fields[0] == "I:" && fields[2] == "LUFS" {
			var v float64
			if _, err := fmt.Sscanf(fields[1], "%g", &v); err != nil || !finite(v) {
				return 0, fmt.Errorf("unreadable integrated loudness %q", fields[1])
			}
			return v, nil
		}
	}
	return 0, fmt.Errorf("no integrated loudness in the summary")
}

// GainToTarget is the correction in dB that brings a track measured at lufs to
// TargetLUFS, within MaxGainDB either way. A track too quiet to measure
// (ebur128 reports -70 LUFS for silence) gets the most boost allowed.
func GainToTarget(lufs float64) float64 {
	if !finite(lufs) {
		return 0
	}
	g := TargetLUFS - lufs
	return math.Round(math.Max(-MaxGainDB, math.Min(MaxGainDB, g))*100) / 100
}

func num(v float64) string {
	return fmt.Sprintf("%.3f", v)
}

func finite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func isLabel(s string) bool {
	if len(s) < 3 || s[0] != '[' || s[len(s)-1] != ']' {
		return false
	}
	for _, r := range s[1 : len(s)-1] {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_') {
			return false
		}
	}
	return true
}

// safePath admits only characters that mean nothing to FFmpeg's option and
// filter parsing. The worker names the file itself in its own work directory,
// so anything else is a bug, never a user's file name.
func safePath(p string) error {
	if p == "" {
		return fmt.Errorf("empty path")
	}
	if strings.HasPrefix(p, "-") || strings.Contains(p, "..") {
		return fmt.Errorf("path %q starts with a dash or has a parent directory in it", p)
	}
	for _, r := range p {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("._-/", r)) {
			return fmt.Errorf("path %q has a character other than letters, digits and ._-/", p)
		}
	}
	return nil
}
