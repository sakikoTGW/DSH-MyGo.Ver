package app

import "github.com/egoist/mygo"

const pocketLyricLayers = 3
const pocketLyricGap = 8

// Rectangles are in desktop coordinates. The panel can shrink when a
// trailing line disappears without moving the text that is still singing.
type pocketLyricScene struct {
	verses  [pocketLyricLayers]pocketVerse // newest first
	rects   [pocketLyricLayers]mygo.Rectangle
	n       int
	bounds  mygo.Rectangle
	area    mygo.Rectangle
	still   bool
	overlap bool
}

func (p *pocketPlayerState) lyricsAt(ms int) (scene pocketLyricScene, wake int) {
	if !p.playing || p.desktopLyrics == pocketLyricsOff || p.current.ID != p.album.id || p.switching {
		return
	}
	lines := p.album.lines
	i := p.album.currentLine(ms)
	if i+1 < len(lines) {
		wake = lines[i+1].ms
	}
	// A blank timestamp is a rest, not a line. Count started phrases, even
	// expired ones, so a fourth phrase cannot resurrect an evicted first one.
	for seen := 0; i >= 0 && seen < pocketLyricLayers; i-- {
		if lines[i].text != "" {
			seen++
			v := p.verseAt(i)
			if ms < v.end {
				scene.verses[scene.n] = v
				scene.n++
				if p.desktopLyrics == pocketLyricsStage && i+1 < len(lines) && lines[i+1].ms < v.end {
					scene.overlap = true
				}
				next := v.end
				if !p.lyricStill && v.fade > ms {
					next = v.fade
				}
				if wake == 0 || next < wake {
					wake = next
				}
			}
		}
		if p.desktopLyrics == pocketLyricsScroll {
			break
		}
	}
	return
}

// Keep the original rhythmic position unless the full animated paragraph
// (including its translation) would intersect another one. Prefer the nearest
// available edge, retaining a small gap even at the extremes of the motion.
func pocketFreeLyricRect(want, area mygo.Rectangle, occupied []mygo.Rectangle) (mygo.Rectangle, bool) {
	const gap = pocketLyricGap
	xs, ys := [5]int{want.X}, [5]int{want.Y}
	for i, r := range occupied {
		xs[1+2*i], xs[2+2*i] = r.X-want.Width-gap, r.X+r.Width+gap
		ys[1+2*i], ys[2+2*i] = r.Y-want.Height-gap, r.Y+r.Height+gap
	}
	best, distance := want, -1
	for _, x := range xs[:1+2*len(occupied)] {
	candidate:
		for _, y := range ys[:1+2*len(occupied)] {
			r := want
			r.X, r.Y = x, y
			r = clampPocket(r, area)
			for _, other := range occupied {
				if r.X < other.X+other.Width+gap && r.X+r.Width+gap > other.X &&
					r.Y < other.Y+other.Height+gap && r.Y+r.Height+gap > other.Y {
					continue candidate
				}
			}
			dx, dy := r.X-want.X, r.Y-want.Y
			d := dx*dx + dy*dy
			if d == 0 {
				return r, true
			}
			if distance < 0 || d < distance {
				best, distance = r, d
			}
		}
	}
	return best, distance >= 0
}

// On short displays two arbitrary baselines can split the remaining space
// into three gaps too small for the next phrase. Start on the nearest of
// three compatible baselines so a new cue never has to move a singing one.
func pocketLyricBand(r, area mygo.Rectangle) mygo.Rectangle {
	if area.Height >= 5*r.Height+4*pocketLyricGap {
		return r
	}
	gap := min(pocketLyricGap, area.Height/(4*pocketLyricLayers))
	h := max(1, min(r.Height, (area.Height-(pocketLyricLayers-1)*gap)/pocketLyricLayers))
	step := h + gap
	top := area.Y + (area.Height-h-(pocketLyricLayers-1)*step)/2
	lane := max(0, min(pocketLyricLayers-1, (r.Y+(r.Height-h)/2-top+step/2)/step))
	r.Y, r.Height = top+lane*step, h
	return r
}

func (s *pocketLyricScene) place(area mygo.Rectangle, still bool, previous pocketLyricScene) {
	s.area, s.still = area, still
	for i := s.n - 1; i >= 0; i-- {
		v := s.verses[i]
		want := v.bounds(area, still)
		if s.overlap {
			want = pocketLyricBand(want, area)
		}
		if previous.area == area && previous.still == still {
			for j, old := range previous.verses[:previous.n] {
				if old == v {
					want = previous.rects[j]
					break
				}
			}
		}
		r, ok := pocketFreeLyricRect(want, area, s.rects[i+1:s.n])
		if !ok {
			// Small work areas and maximum font sizes can leave no free
			// gap. Pack into separate bands rather than hiding the new line.
			gap := min(pocketLyricGap, area.Height/(s.n*4))
			h := min(want.Height, (area.Height-(s.n-1)*gap)/s.n)
			for j, cue := range s.verses[:s.n] {
				b := cue.bounds(area, still)
				b.Height = h
				b.Y = area.Y + (area.Height-s.n*h-(s.n-1)*gap)/2 + (s.n-1-j)*(h+gap)
				s.rects[j] = b
			}
			break
		}
		s.rects[i] = r
	}
	if s.n == 0 {
		return
	}
	b := s.rects[0]
	for _, r := range s.rects[1:s.n] {
		x, y := min(b.X, r.X), min(b.Y, r.Y)
		b.Width, b.Height = max(b.X+b.Width, r.X+r.Width)-x, max(b.Y+b.Height, r.Y+r.Height)-y
		b.X, b.Y = x, y
	}
	// During a release Windows can move the previous frame before the next
	// layered-window paint. Leave the panel and its local origin untouched
	// while neighbours disappear. Fit it afresh at the next phrase.
	if previous.n >= s.n && previous.area == area && previous.still == still &&
		s.verses[0] == previous.verses[0] && clampPocket(b, previous.bounds) == b {
		b = previous.bounds
	}
	s.bounds = b
}
