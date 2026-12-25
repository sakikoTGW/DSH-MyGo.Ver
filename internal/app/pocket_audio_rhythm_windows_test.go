//go:build windows

package app

import (
	"bufio"
	"encoding/binary"
	"math"
	"os"
	"testing"
)

// A synthetic PCM click track changes tempo and loudness, then goes silent.
// These probes only index temporary files and never open an audio device.
func TestPocketAudioWAVRhythm(t *testing.T) {
	const rate = 8000
	const frames = 15 * rate
	data := make([]byte, 44+2*frames)
	copy(data, "RIFF")
	copy(data[8:], "WAVEfmt ")
	copy(data[36:], "data")
	for at, v := range map[int]uint32{4: 36 + 2*frames, 16: 16, 24: rate, 28: rate * 2, 40: 2 * frames} {
		binary.LittleEndian.PutUint32(data[at:], v)
	}
	data[20], data[22], data[32], data[34] = 1, 1, 2, 16
	for i := range 10 * rate {
		ms := i * 1000 / rate
		interval, amplitude := 500, 26000
		if ms >= 5000 {
			interval, amplitude = 375, 8000
		}
		if at := ms%5000 - 100; at >= 0 && at%interval < 65 {
			sample := int16(float64(amplitude) * math.Sin(2*math.Pi*160*float64(i)/rate))
			binary.LittleEndian.PutUint16(data[44+2*i:], uint16(sample))
		}
	}
	f, err := os.CreateTemp(t.TempDir(), "pulse-*.wav")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.Write(data); err != nil {
		t.Fatal(err)
	}
	var tr pocketAudioTrack
	if err := tr.load(f, bufio.NewReader(f)); err != nil {
		t.Fatal(err)
	}
	a, loud := tr.rhythm.phrase(2600, tr.duration)
	b, soft := tr.rhythm.phrase(8500, tr.duration)
	if a < 485 || a > 515 || b < 360 || b > 390 || !(loud > soft && soft > 0 && loud <= 1) {
		t.Fatalf("local PCM pulse %d/%f then %d/%f", a, loud, b, soft)
	}
	// The first click is 100 ms late relative to an imaginary beat at zero.
	// Allow one PCM analysis hop on either side of the measured onset.
	for at, want := range map[int]int{2600: a, 8100: b} {
		beat, phase, level := tr.rhythm.pulseAt(at, tr.duration)
		if beat != want || min(phase, 1-phase) > .07 || level <= 0 {
			t.Fatalf("PCM onset at %d: %d/%f/%f", at, beat, phase, level)
		}
	}
	for _, ms := range []int{-1, 11000, tr.duration} {
		if beat, level := tr.rhythm.phrase(ms, tr.duration); beat != 0 || level != 0 {
			t.Fatalf("unexpected pulse at %d: %d/%f", ms, beat, level)
		}
	}
	for i, peak := range tr.peaks {
		var want float32
		start := frames * i / len(tr.peaks)
		for j := start; j < min(start+1024, frames); j++ {
			sample := int16(binary.LittleEndian.Uint16(data[44+2*j:]))
			want = max(want, float32(math.Abs(float64(sample)/32768)))
		}
		if peak != want {
			t.Fatalf("PCM waveform changed at %d: %f want %f", i, peak, want)
		}
	}
}

func TestPocketAudioMP3Rhythm(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "pulse-*.mp3")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	out := bufio.NewWriter(f)
	// MPEG-1 at 48 kHz advances 24 ms per frame independent of bitrate.
	// A 480 ms gain pulse is followed by constant gain, then silence.
	for i := range 625 {
		var frame [384]byte
		copy(frame[:], []byte{0xff, 0xfb, 0x94, 0x64})
		n := 384
		if i >= 200 {
			frame[2], n = 0x74, 288
		}
		if i*24 < 10000 {
			gain := 142
			if i*24 < 5000 && i%20 < 3 {
				gain = 192
			}
			pocketSetMP3Field(frame[4:], 20, 12, 64)
			pocketSetMP3Field(frame[4:], 41, 8, gain)
		}
		out.Write(frame[:n])
	}
	if err := out.Flush(); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	var tr pocketAudioTrack
	if err := tr.load(f, bufio.NewReader(f)); err != nil {
		t.Fatal(err)
	}
	if beat, level := tr.rhythm.phrase(2700, tr.duration); beat != 480 || !(level > 0 && level <= 1) {
		t.Fatalf("VBR pulse %d/%f", beat, level)
	}
	if beat, phase, level := tr.rhythm.pulseAt(2400, tr.duration); beat != 480 || phase != 0 || level <= 0 {
		t.Fatalf("VBR onset %d/%f/%f", beat, phase, level)
	}
	if beat, level := tr.rhythm.phrase(7500, tr.duration); beat != 0 || level <= 0 {
		t.Fatalf("steady level %d/%f", beat, level)
	}
	if beat, level := tr.rhythm.phrase(12000, tr.duration); beat != 0 || level != 0 {
		t.Fatalf("silent section %d/%f", beat, level)
	}
	for _, ms := range []int{7500, 12000} {
		if beat, phase, level := tr.rhythm.pulseAt(ms, tr.duration); beat != 0 || phase != 0 || level != 0 {
			t.Fatalf("invented beat at %d: %d/%f/%f", ms, beat, phase, level)
		}
	}
}

func TestPocketAudioRhythmPulseAt(t *testing.T) {
	var r pocketRhythm
	var meter pocketRhythmMeter
	const duration = 15000
	for ms := 0; ms < duration; ms += 20 {
		first, period := 180, 500
		if ms >= 10000 {
			first, period = 10140, 380
		}
		level := float32(0)
		// A weak precursor and a stronger kick belong to the same attack.
		switch (ms - first) % period {
		case -20, period - 20:
			level = .1
		case 0:
			level = .9
		}
		meter.sample(&r, ms, level)
	}
	meter.finish(&r)
	// Include a backwards seek, a beat that spans the segment boundary,
	// and a tempo change with its own onset offset.
	for _, c := range []struct {
		ms, period int
		phase      float32
	}{
		{180, 500, 0}, {430, 500, .5}, {4999, 500, .638}, {5000, 500, .64},
		{5180, 500, 0}, {10140, 380, 0}, {11090, 380, .5}, {2180, 500, 0},
	} {
		beat, phase, level := r.pulseAt(c.ms, duration)
		if beat != c.period || math.Abs(float64(phase-c.phase)) > 1e-5 || level <= 0 || level > 1 {
			t.Errorf("at %d: %d/%f/%f, want %d/%f", c.ms, beat, phase, level, c.period, c.phase)
		}
	}
	for _, ms := range []int{-1, 0, 120, duration} {
		if beat, phase, level := r.pulseAt(ms, duration); beat != 0 || phase != 0 || level != 0 {
			t.Fatalf("pulse without evidence at %d: %d/%f/%f", ms, beat, phase, level)
		}
	}
}

func TestPocketAudioRhythmMeasuredPhase(t *testing.T) {
	var r pocketRhythm
	var meter pocketRhythmMeter
	// Alternating 520 and 480 ms gaps should give a stable local BPM,
	// with each actual hit (not the nearest 500 ms grid line) at phase 0.
	for ms := 0; ms < 5000; ms += 20 {
		level := float32(0)
		if ms%1000 == 180 || ms%1000 == 700 {
			level = .8
		}
		meter.sample(&r, ms, level)
	}
	meter.finish(&r)
	for ms, want := range map[int]float32{180: 0, 440: .5, 700: 0, 940: .5, 3700: 0, 4700: 0} {
		beat, phase, level := r.pulseAt(ms, 5000)
		if beat < 495 || beat > 505 || phase != want || level <= 0 {
			t.Errorf("at %d: %d/%f/%f", ms, beat, phase, level)
		}
	}
}

func TestPocketAudioRhythmSparsePulse(t *testing.T) {
	r := pocketRhythm{window: 12000}
	var meter pocketRhythmMeter
	for bar, period := range []int{500, 400} {
		for ms := 0; ms < pocketRhythmWindow; ms += 20 {
			level := float32(0)
			if ms%period == 220 {
				level = .8
			}
			meter.sample(&r, bar*r.window+ms, level)
		}
	}
	meter.finish(&r)
	for ms, want := range map[int]int{2220: 500, 12620: 400, 5000: 0, 11999: 0, 12020: 0, 17100: 0} {
		beat, phase, level := r.pulseAt(ms, 24000)
		if beat != want || phase != 0 || (level == 0) != (want == 0) {
			t.Errorf("sparse WAV at %d: %d/%f/%f", ms, beat, phase, level)
		}
	}
}

func TestPocketAudioRhythmRejectsUncertainPulse(t *testing.T) {
	var r pocketRhythm
	if beat, level := r.phrase(100, 12000); beat != 0 || level != 0 {
		t.Fatal("unknown source reported a rhythm")
	}
	var meter pocketRhythmMeter
	for ms := 0; ms < 5000; ms += 20 {
		level := float32(0)
		switch ms {
		case 100, 420, 1000, 1900, 2600, 3000:
			level = .8
		}
		meter.sample(&r, ms, level)
	}
	meter.finish(&r)
	if beat, level := r.phrase(2000, 5000); beat != 0 || level <= 0 {
		t.Fatalf("irregular onset confidence %d/%f", beat, level)
	}
	if beat, level := r.phrase(4500, 5000); beat != 0 || level != 0 {
		t.Fatal("a rest inherited the preceding energy")
	}
}
