package app

import (
	"image"
	"math"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestPocketLyricSceneGlyphSpacing(t *testing.T) {
	for _, size := range []float32{14, 24, 48, 84} {
		for _, tracking := range []float32{.6, size * .035, size * .055, size * .205} {
			for _, offset := range []float32{-12, -2, 0, 1, 12} {
				x, tilt, growth := pocketGlyphSpacing(size, tracking, offset, -11, .64)
				extent := max(-x, x) + (growth+max(-tilt, tilt)*math.Pi/180)*size/2
				if 2*extent > tracking || growth < 0 {
					t.Fatalf("neighbouring glyphs exceed tracking: size=%v tracking=%v extent=%v", size, tracking, extent)
				}
			}
		}
	}
}

func TestPocketLyricSceneLayout(t *testing.T) {
	p := pocketPlayerState{desktopLyrics: pocketLyricsStage, playing: true, duration: 12000}
	p.album.lines = pocketLyrics("[00:01]一\n[00:02]二\n[00:02.30]三\n[00:02.55]四\n[00:05]\n[00:10]五")
	for _, area := range []mygo.Rectangle{
		{X: -1920, Y: -230, Width: 1920, Height: 1080},
		{Width: 1024, Height: 650},
		{Width: 910, Height: 470},
		{Width: 440, Height: 290},
	} {
		for _, style := range []pocketLyricStyle{{}, {Range: -1}, {Size: 145, X: 99, Y: 99}} {
			p.lyricStyles[1] = style
			var old pocketLyricScene
			for _, step := range []struct{ ms, count int }{
				{500, 0}, {1450, 1}, {2100, 2}, {2380, 3}, {2550, 3}, {3100, 3}, {3650, 1}, {5699, 1}, {6400, 0}, {10100, 1},
			} {
				s, wake := p.lyricsAt(step.ms)
				if s.n != step.count || wake <= step.ms {
					t.Fatalf("at %d got %d lines, wake %d", step.ms, s.n, wake)
				}
				s.place(area, false, old)
				for i, r := range s.rects[:s.n] {
					if r != clampPocket(r, area) || r != clampPocket(r, s.bounds) || r.Height <= 0 {
						t.Fatal("escaped display or panel", area, r, s.bounds)
					}
					rect := image.Rect(r.X, r.Y, r.X+r.Width, r.Y+r.Height)
					for _, b := range s.rects[:i] {
						if rect.Overlaps(image.Rect(b.X, b.Y, b.X+b.Width, b.Y+b.Height)) {
							t.Fatal("overlapping lyrics", r, b)
						}
					}
					for j, v := range old.verses[:old.n] {
						if s.verses[i] == v && old.rects[j] != r {
							t.Fatal("existing phrase moved when neighbours changed", old.rects[j], r)
						}
					}
				}
				old = s
			}
		}
	}
	p.playing = false
	if s, wake := p.lyricsAt(2350); s.n != 0 || wake != 0 {
		t.Fatal("paused overlay retained lines or timers")
	}
}

func TestPocketLyricSceneReleaseBoundaries(t *testing.T) {
	p := pocketPlayerState{desktopLyrics: pocketLyricsStage, playing: true, duration: 7000}
	p.album.lines = pocketLyrics("[00:01]一\n[00:02]二\n[00:02.30]三\n[00:02.55]四")
	first := p.verseAt(0)
	if first.end != 2550 || first.end-first.fade < 180 || first.letterEnd != 2000 {
		t.Fatal("fourth line would cut off the oldest release", first)
	}
	p.lyricScene, _ = p.lyricsAt(2500)
	p.lyricDrawnMS = 2551
	if p.steadyLyricTime(2535) != 2551 || p.steadyLyricTime(2410) != 2410 {
		t.Fatal("device jitter resurrected a line or a backward seek was lost")
	}
	p.lyricStyles[1].Offset = -30
	if p.steadyLyricTime(2521) != 2521 {
		t.Fatal("adjusted offset ignored")
	}
}

func TestPocketLyricSceneBreathAndBeat(t *testing.T) {
	p := pocketPlayerState{desktopLyrics: pocketLyricsStage, playing: true, duration: 6000}
	p.album.lines = pocketLyrics("[00:00]夜<00:04>\n[00:05]")
	p.rhythm = pocketRhythm{window: 5000, sections: []pocketRhythmSection{{
		period: 500, levels: [5]uint8{255, 255, 255, 255, 255},
		count: 10, beats: [26]uint16{0, 500, 1000, 1500, 2000, 2500, 3000, 3500, 4000, 4500},
	}}}
	v := p.verseAt(0)
	at := func(ms int) pocketLyricPose {
		return v.pose(ms, 0, p.rhythm.lyricBeat(ms, p.duration), 1)
	}
	peak, quiet := at(2080), v.pose(2080, 0, pocketBeat{}, 1)
	if peak.scale < quiet.scale+.02 || peak.y >= quiet.y-1 || peak != at(2080) {
		t.Fatal("measured beat lost its pulse or changed on replay", peak, quiet)
	}
	if a, b := at(1500), at(2000); a.scale == b.scale || a.angle == b.angle || a.x == b.x {
		t.Fatal("held line has no motion between attacks", a, b)
	}
	if a, b := at(1999), at(2001); math.Abs(float64(a.y-b.y)) > .1 || math.Abs(float64(a.scale-b.scale)) > .001 {
		t.Fatal("discontinuous attack", a, b)
	}
	if at(v.fade) != (pocketLyricPose{scale: 1}) || at(v.end-1) != at(v.fade) {
		t.Fatal("the beat moved a fading line")
	}
}

func TestPocketLyricSceneInk(t *testing.T) {
	p := pocketPlayerState{desktopLyrics: pocketLyricsStage, playing: true, duration: 10000}
	p.album.lines = pocketLyrics("[00:01]落<00:01.45>日<00:02>\n[00:02]风<00:02.17>起<00:02.35>\n[00:02]The wind rises\n[00:02.35]沿<00:02.45>岸<00:02.55>的<00:02.65>灯<00:03.50>\n[00:04]")
	ms := 2670
	s, wake := p.lyricsAt(ms)
	if s.n != 3 || wake != 2700 {
		t.Fatal("lost a release boundary", s.n, wake)
	}
	s.place(mygo.Rectangle{Width: 1200, Height: 920}, false, pocketLyricScene{})
	l := ui.NewTester(func(c *ui.Context) {
		c.Root().Background(ui.Transparent)
		p.paintLyricScene(c, s, ms, false, ui.Rect{})
	}, s.bounds.Width, s.bounds.Height)
	check := func(want int) {
		t.Helper()
		l.Frame()
		pic := l.Image()
		var dots [pocketLyricLayers]int
		for y := 0; y < pic.Bounds().Dy(); y++ {
			for x := 0; x < pic.Bounds().Dx(); x++ {
				if pic.RGBAAt(x, y).A < 50 {
					continue
				}
				covered := false
				for i, r := range s.rects[:s.n] {
					dx, dy := x+s.bounds.X-r.X, y+s.bounds.Y-r.Y
					if dx >= 1 && dx < r.Width-1 && dy >= 1 && dy < r.Height-1 {
						dots[i]++
						covered = true
					}
				}
				if !covered {
					t.Fatalf("ink clipped or leaked between phrases at %d,%d", x, y)
				}
			}
		}
		for i, n := range dots {
			if (i < want && n < 100) || (i >= want && n > 0) {
				t.Fatalf("wrong visible ink at %d, want %d separate lines: %v", ms, want, dots)
			}
		}
	}
	check(3)
	shelfTestImage(t, l, "pocket-three-phrases")
	ms = s.verses[2].end
	check(2)
	ms = s.verses[1].end
	check(1)
	ms = 2670
	check(3)
}
