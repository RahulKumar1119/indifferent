package storyvideo

import (
	"bytes"
	"encoding/binary"
	"math"
)

// Sound cues for a chat story (#332): a soft pop when a message lands and light
// clicks while the typing bubble shows. They are synthesised here, sample by
// sample, so no recorded sound and no licence is involved, and the result is
// the same on every run.

// CueRate is the cue track's sample rate, the rate the narration is mixed at.
const CueRate = 48000

const (
	popSeconds    = 0.09
	popGain       = 0.30
	clickSeconds  = 0.006
	clickGain     = 0.10
	clickInterval = 0.11
)

// ChatCues returns a mono 16-bit WAV of total seconds with a pop at the start
// of each message and clicks through each typing stretch.
func ChatCues(states []ChatState, total float64) []byte {
	samples := make([]float64, int(math.Ceil(total*CueRate)))
	for _, st := range states {
		switch {
		case st.Typing > 0:
			seed := uint32(st.Start*1000) + 1
			for t := st.Start + 0.04; t < st.End-0.05; t += clickInterval {
				seed = seed*1664525 + 1013904223
				jitter := (float64(seed>>16)/65535 - 0.5) * 0.03
				addClick(samples, t+jitter)
			}
		default:
			if isFirstOfShown(states, st) {
				addPop(samples, st.Start)
			}
		}
	}
	return wav(samples)
}

// isFirstOfShown reports whether st is where its message first appears, so a
// message that is on screen through several states pops once.
func isFirstOfShown(states []ChatState, st ChatState) bool {
	for _, o := range states {
		if o.Shown == st.Shown && o.Start < st.Start {
			return false
		}
	}
	return true
}

// addPop adds a short falling tone with a quick attack and a fast decay.
func addPop(s []float64, at float64) {
	start := int(at * CueRate)
	n := int(popSeconds * CueRate)
	phase := 0.0
	for i := 0; i < n && start+i < len(s); i++ {
		if start+i < 0 {
			continue
		}
		t := float64(i) / CueRate
		freq := 1100 * math.Pow(650.0/1100.0, t/popSeconds)
		phase += 2 * math.Pi * freq / CueRate
		env := math.Min(1, t/0.004) * math.Exp(-t/0.025)
		s[start+i] += popGain * env * math.Sin(phase)
	}
}

// addClick adds a very short high tick.
func addClick(s []float64, at float64) {
	start := int(at * CueRate)
	n := int(clickSeconds * CueRate)
	for i := 0; i < n && start+i < len(s); i++ {
		if start+i < 0 {
			continue
		}
		t := float64(i) / CueRate
		s[start+i] += clickGain * math.Exp(-t/0.0015) * math.Sin(2*math.Pi*3200*t)
	}
}

// wav encodes samples in [-1, 1] as a mono 16-bit PCM WAV file.
func wav(samples []float64) []byte {
	var b bytes.Buffer
	dataLen := uint32(len(samples) * 2)
	b.WriteString("RIFF")
	_ = binary.Write(&b, binary.LittleEndian, 36+dataLen)
	b.WriteString("WAVEfmt ")
	for _, v := range []any{uint32(16), uint16(1), uint16(1), uint32(CueRate), uint32(CueRate * 2), uint16(2), uint16(16)} {
		_ = binary.Write(&b, binary.LittleEndian, v)
	}
	b.WriteString("data")
	_ = binary.Write(&b, binary.LittleEndian, dataLen)
	for _, v := range samples {
		v = math.Max(-1, math.Min(1, v))
		_ = binary.Write(&b, binary.LittleEndian, int16(math.Round(v*32767)))
	}
	return b.Bytes()
}
