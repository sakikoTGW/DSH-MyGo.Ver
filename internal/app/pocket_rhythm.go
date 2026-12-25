package app

import "math"

// The audio worker publishes this immutable summary once per track. Only
// short-window measurements are kept. A zero period means no reliable pulse.
type pocketRhythm struct {
	window   int
	sections []pocketRhythmSection
}

type pocketRhythmSection struct {
	period uint16
	levels [5]uint8
	// Measured attack offsets in the first five seconds of this section.
	// A 250 ms pulse can be quantized up to 48 ms early.
	count uint8
	beats [1 + pocketRhythmWindow/200]uint16
}

func (r *pocketRhythm) phrase(ms, duration int) (beatMS int, strength float32) {
	if r == nil || r.window <= 0 || ms < 0 || ms >= duration || ms/r.window >= len(r.sections) {
		return 0, 0
	}
	s := &r.sections[ms/r.window]
	within, observed := ms%r.window, min(pocketRhythmWindow, r.window)
	// A long WAV only samples the beginning of each waveform bar.
	if within >= observed {
		return 0, 0
	}
	level := s.levels[within*len(s.levels)/observed]
	if level == 0 {
		return 0, 0
	}
	return int(s.period), float32(level) / 255
}

// pulseAt is a stateless lookup against the playback clock. Keep the local
// period stable despite frame rounding, but interpolate phase between the
// actual attacks so every measured beat starts at zero, including after seek.
func (r pocketRhythm) pulseAt(ms, duration int) (period int, phase, strength float32) {
	period, strength = r.phrase(ms, duration)
	if period == 0 {
		return 0, 0, 0
	}
	index, at := ms/r.window, ms%r.window
	s := &r.sections[index]
	if s.count == 0 {
		return 0, 0, 0
	}
	i := 0
	for i < int(s.count) && int(s.beats[i]) <= at {
		i++
	}
	// A continuous section can straddle the end of an analysis window.
	// Never bridge the unmeasured parts of a sparse WAV.
	previous, next := 0, -1
	if i > 0 {
		previous = int(s.beats[i-1])
	} else {
		if index == 0 || r.window > pocketRhythmWindow {
			return 0, 0, 0
		}
		before := &r.sections[index-1]
		if before.count == 0 {
			return 0, 0, 0
		}
		previous = int(before.beats[before.count-1]) - r.window
	}
	if i < int(s.count) {
		next = int(s.beats[i])
	} else if index+1 < len(r.sections) && r.window <= pocketRhythmWindow {
		after := &r.sections[index+1]
		if after.count > 0 {
			next = r.window + int(after.beats[0])
		}
	}
	span := period
	if gap := next - previous; next >= 0 && pocketBeatGap(gap, period) {
		span = gap
	} else if i == 0 {
		return 0, 0, 0
	}
	if at-previous >= span {
		return 0, 0, 0
	}
	return period, float32(at-previous) / float32(span), strength
}

func pocketBeatGap(gap, period int) bool {
	tolerance := max(48, period/12)
	return gap >= period-tolerance && gap <= period+tolerance
}

const pocketRhythmWindow = 5000

// Only the current analysis window needs individual attacks. Merge rises
// from the same transient within 100 ms, keeping the strongest one.
type pocketAttack struct {
	ms   int
	rise float32
}

type pocketRhythmMeter struct {
	events         [pocketRhythmWindow / 100]pocketAttack
	count, samples int
	previous       float32
	// Preserve shorter rests within the longer beat-analysis window.
	energy [5]struct {
		sum float64
		n   int
	}
}

func (m *pocketRhythmMeter) sample(r *pocketRhythm, ms int, level float32) {
	if r.window == 0 {
		r.window = pocketRhythmWindow
	}
	if ms >= (len(r.sections)+1)*r.window {
		m.finish(r)
	}
	ms %= r.window
	observed := min(r.window, pocketRhythmWindow)
	if ms >= observed {
		return
	}
	rise := level - m.previous
	m.previous = level
	part := &m.energy[ms*len(m.energy)/observed]
	part.sum += float64(level * level)
	part.n++
	m.samples++
	// Adjacent windows share the previous sample. Across a gap the first
	// observation has no preceding level to compare.
	if m.samples == 1 && (len(r.sections) == 0 || r.window > pocketRhythmWindow) || rise < .012 {
		return
	}
	if m.count > 0 {
		last := &m.events[m.count-1]
		if ms-last.ms < 100 {
			if rise > last.rise {
				*last = pocketAttack{ms, rise}
			}
			return
		}
	}
	if m.count < len(m.events) {
		m.events[m.count] = pocketAttack{ms, rise}
		m.count++
	}
}

func (m *pocketRhythmMeter) finish(r *pocketRhythm) {
	if m.samples == 0 {
		return
	}
	var section pocketRhythmSection
	for i, part := range m.energy {
		if part.n > 0 {
			section.levels[i] = uint8(math.Sqrt(part.sum/float64(part.n))*255 + .5)
		}
	}
	if m.count >= 4 {
		section.track(m.events[:m.count])
	}
	r.sections = append(r.sections, section)
	m.count, m.samples = 0, 0
	clear(m.energy[:])
}

// Require three repeated intervals and agreement from at least two thirds
// of the observed gaps. Tolerance accounts for frame quantization.
func (s *pocketRhythmSection) track(events []pocketAttack) {
	var strongest float32
	for _, e := range events {
		strongest = max(strongest, e.rise)
	}
	strong := events[:0]
	for _, e := range events {
		if e.rise >= .4*strongest {
			strong = append(strong, e)
		}
	}
	if len(strong) < 4 {
		return
	}
	best, period := 0, 0
	for i := 1; i < len(strong); i++ {
		d := strong[i].ms - strong[i-1].ms
		if d < 250 || d > 1100 {
			continue
		}
		sum, votes := 0, 0
		for j := 1; j < len(strong); j++ {
			gap := strong[j].ms - strong[j-1].ms
			if pocketBeatGap(gap, d) {
				sum += gap
				votes++
			}
		}
		if votes > best && votes >= 3 && votes*3 >= (len(strong)-1)*2 {
			best, period = votes, (sum+votes/2)/votes
		}
	}
	if period == 0 {
		return
	}
	// An isolated accent off the grid must not reset the phase. Keep
	// endpoints of supported intervals only, without retaining raw audio.
	for i, e := range strong {
		if i > 0 && pocketBeatGap(e.ms-strong[i-1].ms, period) ||
			i+1 < len(strong) && pocketBeatGap(strong[i+1].ms-e.ms, period) {
			if int(s.count) == len(s.beats) {
				return
			}
			s.beats[s.count] = uint16(e.ms)
			s.count++
		}
	}
	if s.count >= 4 {
		s.period = uint16(period)
	}
}
