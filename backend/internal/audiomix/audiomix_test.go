package audiomix

import (
	"math"
	"regexp"
	"strings"
	"testing"
)

func bed(seconds float64) Bed {
	return Bed{Path: "music.mp3", Seconds: seconds, Volume: DefaultVolume}
}

func mix(total float64) Mix {
	return Mix{Input: 7, Voice: "[voice]", Total: total, Out: "[aout]"}
}

func joined(t *testing.T, b Bed, m Mix) string {
	t.Helper()
	g, err := Filters(b, m)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(g, ";")
}

var labelRe = regexp.MustCompile(`\[[A-Za-z0-9_:]+\]`)

// Every label made is used exactly once, every label used is made once (or is
// the caller's voice, other inputs and the bed's input), and the output is the
// caller's.
func checkWiring(t *testing.T, graph string, m Mix) {
	t.Helper()
	made := map[string]int{}
	used := map[string]int{}
	for _, stmt := range strings.Split(graph, ";") {
		// Labels before the first filter name are inputs; the trailing run is outputs.
		ins := labelRe.FindAllString(regexp.MustCompile(`^(\[[^\]]+\])+`).FindString(stmt), -1)
		outs := labelRe.FindAllString(regexp.MustCompile(`(\[[^\]]+\])+$`).FindString(stmt), -1)
		for _, l := range ins {
			used[l]++
		}
		for _, l := range outs {
			made[l]++
		}
	}
	external := map[string]bool{m.Voice: true, "[7:a]": true}
	for _, o := range m.Others {
		external[o] = true
	}
	for l, n := range used {
		if n != 1 {
			t.Errorf("%s is used %d times", l, n)
		}
		if !external[l] && made[l] != 1 {
			t.Errorf("%s is used but made %d times", l, made[l])
		}
	}
	for l, n := range made {
		if n != 1 {
			t.Errorf("%s is made %d times", l, n)
		}
		if l != m.Out && used[l] != 1 {
			t.Errorf("%s is made but never used", l)
		}
		if l != m.Out && !strings.HasPrefix(l, "[mus") {
			t.Errorf("%s does not start with [mus", l)
		}
	}
	if made[m.Out] != 1 {
		t.Errorf("the output %s is not written", m.Out)
	}
}

func TestFilters_ALongTrackIsCutToTheVideo(t *testing.T) {
	m := mix(42.5)
	g := joined(t, bed(180), m)
	checkWiring(t, g, m)
	if !strings.HasPrefix(g, "[7:a]atrim=0:180.000,asetpts=PTS-STARTPTS,aresample=48000,aformat=channel_layouts=mono,atrim=0:42.500,") {
		t.Errorf("not cut to the video: %s", g)
	}
	if strings.Contains(g, "aloop") {
		t.Error("a long track is looped")
	}
}

func TestFilters_AShortTrackLoopsWithACrossfadeAtEverySeam(t *testing.T) {
	m := mix(60)
	g := joined(t, bed(12.4), m)
	checkWiring(t, g, m)
	for _, want := range []string{
		// Cut at the stream's stated length first, which drops encoder padding.
		"[7:a]atrim=0:12.400,asetpts=PTS-STARTPTS,aresample=48000,aformat=channel_layouts=mono,asplit=4",
		"[mushead]atrim=0:0.500,",
		"[mustail]atrim=11.900:12.400,",
		"[musend][musnext]acrossfade=d=0.500:c1=qsin:c2=qsin[musseam]",
		"[musbody]atrim=0.500:11.900,",
		// The unit is 11.9 s, plus a margin aloop needs only to be big enough.
		"concat=n=2:v=0:a=1,aloop=loop=-1:size=576000[musrepeat]",
		"[musstart][musrepeat]concat=n=2:v=0:a=1,atrim=0:60.000,",
	} {
		if !strings.Contains(g, want) {
			t.Errorf("missing %q in\n%s", want, g)
		}
	}
	if got := int(math.Ceil(11.9*SampleRate)) + loopMarginFrame; got != 576000 {
		t.Fatalf("test arithmetic: %d", got)
	}
}

func TestFilters_AVeryShortTrackUsesAShorterSeam(t *testing.T) {
	g := joined(t, bed(1.2), mix(30))
	if !strings.Contains(g, "acrossfade=d=0.300:") {
		t.Errorf("a 1.2 s track should blend over a quarter of itself: %s", g)
	}
}

func TestFilters_VolumeGainAndFades(t *testing.T) {
	b := bed(90)
	b.GainDB = -6
	g := joined(t, b, mix(40))
	// 25% after -6 dB: 0.25 * 0.501 = 0.125.
	if !strings.Contains(g, "[musfit]volume=0.125,afade=t=in:st=0:d=1.000,afade=t=out:st=38.000:d=2.000[musbed]") {
		t.Errorf("volume or fades: %s", g)
	}
	short := joined(t, bed(90), mix(4))
	if !strings.Contains(short, "afade=t=in:st=0:d=1.000,afade=t=out:st=3.000:d=1.000") {
		t.Errorf("a 4 s video should fade over a quarter of its length: %s", short)
	}
}

func TestFilters_TheVoiceIsMixedAsItIsAndAlsoDrivesTheDucking(t *testing.T) {
	m := mix(30)
	g := joined(t, bed(90), m)
	for _, want := range []string{
		"[voice]asplit=2[musvoice][muskeyin]",
		"[muskeyin]highpass=f=120,agate=threshold=0.003:ratio=9000:attack=1:release=60,volume=50dB,alimiter=limit=0.500:attack=1:release=50:level=0[muskey]",
		"[musbed][muskey]sidechaincompress=threshold=0.125:ratio=20:attack=15:release=600:knee=2:detection=peak:makeup=1[musducked]",
		// A plain sum: the voice keeps its level, and the output is as long as the voice.
		"[musvoice][musducked]amix=inputs=2:duration=first:dropout_transition=0:normalize=0[aout]",
	} {
		if !strings.Contains(g, want) {
			t.Errorf("missing %q", want)
		}
	}
	// The copy that is heard has no filter on it at all.
	if regexp.MustCompile(`\[musvoice\][a-z]`).MatchString(g) && !strings.Contains(g, "[musvoice][musducked]amix") {
		t.Error("the voice is filtered before the mix")
	}
}

func TestFilters_OtherSoundsAreMixedButDoNotDuckTheMusic(t *testing.T) {
	m := mix(30)
	m.Others = []string{"[cues]"}
	g := joined(t, bed(90), m)
	checkWiring(t, g, m)
	if !strings.Contains(g, "[musvoice][cues][musducked]amix=inputs=3:duration=first:dropout_transition=0:normalize=0[aout]") {
		t.Errorf("the cues are not mixed in: %s", g)
	}
	if strings.Contains(g, "[cues]asplit") || strings.Contains(g, "[cues]highpass") {
		t.Error("the cues drive the ducking")
	}
}

func TestFilters_RefusesWhatWouldMakeABadCommand(t *testing.T) {
	ok := bed(30)
	cases := map[string]func(*Bed, *Mix){
		"no path":           func(b *Bed, _ *Mix) { b.Path = "" },
		"option-like path":  func(b *Bed, _ *Mix) { b.Path = "-i" },
		"parent directory":  func(b *Bed, _ *Mix) { b.Path = "../secret.mp3" },
		"space in path":     func(b *Bed, _ *Mix) { b.Path = "my song.mp3" },
		"quote in path":     func(b *Bed, _ *Mix) { b.Path = "a'b.mp3" },
		"colon in path":     func(b *Bed, _ *Mix) { b.Path = "x:y.mp3" },
		"too short":         func(b *Bed, _ *Mix) { b.Seconds = 0.5 },
		"no length":         func(b *Bed, _ *Mix) { b.Seconds = math.NaN() },
		"silent":            func(b *Bed, _ *Mix) { b.Volume = 0 },
		"too loud":          func(b *Bed, _ *Mix) { b.Volume = 1.5 },
		"volume NaN":        func(b *Bed, _ *Mix) { b.Volume = math.NaN() },
		"huge gain":         func(b *Bed, _ *Mix) { b.GainDB = 40 },
		"gain Inf":          func(b *Bed, _ *Mix) { b.GainDB = math.Inf(1) },
		"negative input":    func(_ *Bed, m *Mix) { m.Input = -1 },
		"no length video":   func(_ *Bed, m *Mix) { m.Total = 0 },
		"NaN length video":  func(_ *Bed, m *Mix) { m.Total = math.NaN() },
		"voice not a label": func(_ *Bed, m *Mix) { m.Voice = "voice" },
		"out not a label":   func(_ *Bed, m *Mix) { m.Out = "[a;b]" },
		"bad other":         func(_ *Bed, m *Mix) { m.Others = []string{"[x];[y"} },
	}
	for name, change := range cases {
		b, m := ok, mix(20)
		change(&b, &m)
		if _, err := Filters(b, m); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := Filters(ok, mix(20)); err != nil {
		t.Fatalf("a good bed was refused: %v", err)
	}
	for _, p := range []string{"music.m4a", "/tmp/storyjob-123/music.wav", "work/music-01.mp3"} {
		b := ok
		b.Path = p
		if err := b.Validate(); err != nil {
			t.Errorf("%s refused: %v", p, err)
		}
	}
}

func TestInputArgs(t *testing.T) {
	if got := strings.Join(bed(30).InputArgs(), " "); got != "-i music.mp3" {
		t.Errorf("got %q", got)
	}
}

func TestLoudness_ParseAndCorrect(t *testing.T) {
	log := `[Parsed_ebur128_0 @ 0x5] Summary:

  Integrated loudness:
    I:         -23.4 LUFS
    Threshold: -33.6 LUFS

  Loudness range:
    LRA:         6.1 LU
`
	v, err := ParseIntegratedLUFS(log)
	if err != nil || v != -23.4 {
		t.Fatalf("got %v %v", v, err)
	}
	for _, bad := range []string{"", "no summary here", "Summary:\n  I: loud LUFS\n"} {
		if _, err := ParseIntegratedLUFS(bad); err == nil {
			t.Errorf("%q parsed", bad)
		}
	}
	for in, want := range map[float64]float64{-23.4: 7.4, -16: 0, -9.5: -6.5, -70: 20, 5: -20} {
		if got := GainToTarget(in); got != want {
			t.Errorf("GainToTarget(%v) = %v, want %v", in, got, want)
		}
	}
	if GainToTarget(math.NaN()) != 0 {
		t.Error("NaN loudness should not be corrected")
	}
	args := strings.Join(MeasureArgs("music.mp3"), " ")
	if args != "-hide_banner -nostats -i music.mp3 -map 0:a:0 -af ebur128=framelog=verbose -f null -" {
		t.Errorf("measure args: %s", args)
	}
}
