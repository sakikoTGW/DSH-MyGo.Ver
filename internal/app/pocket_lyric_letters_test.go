package app

import (
	"image"
	"math"
	"testing"

	"github.com/egoist/mygo/ui"
)

// A held note should fade where it landed. Sample the real text, outline
// and shadow together, including a drum attack during the release.
func TestPocketLetterSteadyFade(t *testing.T) {
	for _, beat := range []bool{false, true} {
		p := pocketPlayerState{desktopLyrics: pocketLyricsStage, duration: 4000}
		p.album.lines = pocketLyrics("[00:01]夜<00:01.30>\n[00:01.30]")
		if beat {
			p.rhythm = pocketRhythm{window: 5000, sections: []pocketRhythmSection{{
				period: 500, levels: [5]uint8{255, 255, 255, 255, 255},
				count: 6, beats: [26]uint16{80, 580, 1080, 1580, 2080, 2580},
			}}}
		}
		v := p.verseAt(0)
		ms := v.fade - 55
		l := ui.NewTester(func(c *ui.Context) {
			c.Root().Background(ui.Transparent)
			p.paintDesktopVerse(c, v, ms, false, ui.Rect{})
		}, 440, 132)
		var full, prev, centre, jump, drift, flash float64
		for ; ms < v.end+11; ms += 11 {
			l.Frame()
			pic := l.Image()
			var sum, moment float64
			for y := range pic.Bounds().Dy() {
				for x := range pic.Bounds().Dx() {
					a := float64(pic.RGBAAt(x, y).A)
					sum += a
					moment += a * float64(y)
				}
			}
			if full == 0 {
				if sum == 0 {
					t.Fatal("no ink before release")
				}
				full, prev, centre = sum, sum, moment/sum
			}
			if sum > .1*full {
				drift = max(drift, math.Abs(moment/sum-centre))
			}
			jump, flash = max(jump, (prev-sum)/full), max(flash, (sum-prev)/full)
			prev = sum
		}
		t.Logf("beat=%v, drift=%.2f px, largest 11ms drop=%.3f, increase=%.3f", beat, drift, jump, flash)
		if drift > 1 || jump > .20 || flash > .01 || prev != 0 {
			t.Errorf("unsteady release, beat=%v, remaining alpha %.2f", beat, prev)
		}
	}
}

func TestPocketLyricAccent(t *testing.T) {
	p := pocketPlayerState{desktopLyrics: pocketLyricsStage, duration: 6000}
	v := pocketVerse{beat: 500, fade: 4500}
	line := pocketLyrics("[00:00]<00:00.2>灯<00:00.5>火<00:02.3>未<00:02.6>眠<00:03.0>！<00:04.0>")[0]
	letters := v.sing(line)
	if got := p.lyricAccent(v, line.text, letters); got.first != 1 || got.last != 1 || got.until != 2300 {
		t.Fatal("lost held note", got)
	}
	letters[1].until = 1000
	if at := pocketPhraseBreak(line.text, letters, v.beat); at != 2 {
		t.Fatal("missed rest", at)
	}
	line = pocketLyrics("[00:00]<00:00.1>Stay <00:02.0>here<00:02.4>")[0]
	if got := p.lyricAccent(v, line.text, v.sing(line)); got.first != 0 || got.last != 3 || got.until != 2000 {
		t.Fatal("accent split a word", got)
	}
	p.rhythm = pocketRhythm{window: 5000, sections: []pocketRhythmSection{{period: 500, levels: [5]uint8{255, 255}, count: 2, beats: [26]uint16{300, 800}}}}
	line = pocketLyrics("[00:00]<00:00.1>灯<00:00.3>火<00:00.5>未<00:00.7>眠<00:00.9>")[0]
	if got := p.lyricAccent(v, line.text, v.sing(line)); got.first != 1 {
		t.Fatal("ignored measured attack", got)
	}
}

func TestPocketLyricExpression(t *testing.T) {
	p := pocketPlayerState{desktopLyrics: pocketLyricsStage, duration: 6000}
	p.album.lines = pocketLyrics("[00:00]<00:00.1>风<00:00.5>停，<00:01.2>灯<00:01.5>火<00:01.8>不<00:02.0>眠<00:04.0>\n[00:05]")
	p.album.tint = ui.Hex("#ae3549")
	p.rhythm = pocketRhythm{window: 5000, sections: []pocketRhythmSection{{period: 500, levels: [5]uint8{110, 180, 230, 228, 140}, count: 9, beats: [26]uint16{0, 500, 1000, 1500, 2000, 2500, 3000, 3500, 4000}}}}
	v := p.verseAt(0)
	if at := pocketPhraseBreak(p.album.lines[0].text, v.sing(p.album.lines[0]), v.beat); at != 3 {
		t.Fatal("missing caesura", at)
	}
	var ms int
	light := false
	l := ui.NewTester(func(c *ui.Context) {
		if light {
			c.Root().Background(ui.Hex("#f8f9fa"))
		} else {
			c.Root().Background(ui.Hex("#18181a"))
		}
		p.paintDesktopVerse(c, v, ms, false, ui.Rect{})
	}, 800, 132)
	for _, frame := range []struct {
		name string
		at   int
	}{
		{"call", 1100}, {"answer", 1850}, {"beat", 2500}, {"held", 3220}, {"exit", v.fade + (v.end-v.fade)*2/3},
	} {
		ms = frame.at
		l.Frame()
		shelfTestImage(t, l, "expression-"+frame.name)
		if frame.name == "held" {
			light = true
			shelfTestImage(t, l, "expression-light")
			light = false
		}
		pic := l.Image()
		for x := 0; x < 800; x++ {
			if pic.RGBAAt(x, 0) != pic.RGBAAt(0, 0) || pic.RGBAAt(x, 131) != pic.RGBAAt(0, 0) {
				t.Fatal("clipped ink", ms)
			}
		}
	}
}

func TestPocketLetterSchedule(t *testing.T) {
	v := pocketVerse{beat: 500, fade: 5000, enter: 180}
	line := pocketLine{text: "花 e\u0301 👩‍🚀", ms: 1000}
	letters := v.sing(line)
	if len(letters) != 3 || line.text[letters[1].at:letters[2].at] != "e\u0301 " || line.text[letters[2].at:] != "👩‍🚀" {
		t.Fatal("a visible character was split or a space consumed a beat", letters)
	}
	line.text = "夜里的风吹过旧站台"
	a := v.sing(line)
	v.beat = 310
	b := v.sing(line)
	if len(a) != 9 || a[0].ms != 1000 || a[8].ms >= v.fade || a[8].ms < 3000 || b[8].ms >= a[8].ms {
		t.Fatal("untimed lyrics should use the phrase length and local pulse", a, b)
	}

	line = pocketLyrics("[00:01]<00:01.24>Go <00:02.10>by <00:03.25>夜<00:04>")[0]
	line.translation = "随夜出发"
	a = v.sing(line)
	if len(a) != 5 || a[0].ms != 1240 || a[1].ms <= 1240 || a[1].ms >= 2100 || a[2].ms != 2100 || a[4].ms != 3250 {
		t.Fatal("word boundaries moved or an English word appeared at once", a)
	}
	sub := v.translate(line, a)
	if len(sub) != 4 || sub[0].ms < a[0].ms || sub[3].ms < a[4].ms || sub[3].ms > v.fade {
		t.Fatal("translation ran ahead", sub)
	}
}

func TestPocketLetterSustainAndRelease(t *testing.T) {
	p := pocketPlayerState{desktopLyrics: pocketLyricsStage, duration: 24000}
	p.album.lines = pocketLyrics("[00:00]回<00:02>音<00:10>\n[00:16]向<00:19.94>前<00:20>\n[00:20]走")
	held, short := p.verseAt(0), p.verseAt(1)
	if held.fade != 10700 || held.end > 11500 || short.fade != 20700 || short.end <= short.fade {
		t.Fatal("cut a held or late syllable, or obscured an instrumental rest", held, short)
	}
}

// Inspect actual pixels. An inline letter reserves space and remains part
// of the accessible label even when it is completely invisible.
func TestPocketLetterRevealAndSeek(t *testing.T) {
	s := shelfDesktopFixture(t)
	p := &s.pocket
	p.current.ID = "letters"
	p.album = pocketAlbum{id: p.current.ID, lines: pocketLyrics("[00:01]<00:01.2>灯<00:02.0>火<00:02.5>未<00:03.5>眠<00:04.2>\n[00:05]")}
	p.desktopLyrics, p.playing, p.duration, p.position = pocketLyricsStage, true, 6000, 1100
	p.lyricStyles[1].Range = -1
	l := ui.NewTester(s.desktopLyricView, 800, 132)
	ink := func(ms int) image.Rectangle {
		t.Helper()
		p.position = ms
		l.Frame()
		pic := l.Image()
		r := image.Rectangle{}
		for y := 0; y < pic.Bounds().Dy(); y++ {
			for x := 0; x < pic.Bounds().Dx(); x++ {
				if pic.RGBAAt(x, y).A > 12 {
					r = r.Union(image.Rect(x, y, x+1, y+1))
				}
			}
		}
		return r
	}
	if r := ink(1100); !r.Empty() {
		t.Fatal("pre-echo before first timed word", r)
	}
	first := ink(1700)
	shelfTestImage(t, l, "letters-first")
	pair := ink(2350)
	mid := ink(2590)
	shelfTestImage(t, l, "letters-rise")
	full := ink(4000)
	shelfTestImage(t, l, "letters-full")
	if first.Empty() || pair.Dx() <= first.Dx()+12 || mid.Dx() <= pair.Dx()+12 || full.Dx() <= mid.Dx()+12 || first.Min.X != full.Min.X {
		t.Fatal("expected progressively longer ink without shifting earlier letters", first, pair, mid, full)
	}
	v := p.verseAt(0)
	tail := ink((v.fade + v.end) / 2)
	shelfTestImage(t, l, "letters-tail")
	if tail.Min.X <= full.Min.X || tail.Empty() || !ink(v.end).Empty() || ink(1700) != first {
		t.Fatal("exit order, rest or backward seek", tail, full)
	}
	l.SetPreferences(ui.Preferences{ReduceMotion: true})
	if ink(1700).Dx() < full.Dx()-10 {
		t.Fatal("reduced motion hid unsung characters")
	}
}

func TestPocketLetterWrappedBilingual(t *testing.T) {
	s := shelfDesktopFixture(t)
	p := &s.pocket
	p.current.ID = "wrapped"
	p.album = pocketAlbum{id: p.current.ID, lines: pocketLyrics("[00:01]Let the lanterns find their way across the darkened harbour\n[00:01]让那些灯火越过昏暗的海港，找到回来的路\n[00:07]")}
	p.desktopLyrics, p.playing, p.duration, p.position = pocketLyricsStage, true, 8000, 1600
	l := ui.NewTester(s.desktopLyricView, 410, 132)
	coverage := func(ms int, name string) int {
		p.position = ms
		l.Frame()
		shelfTestImage(t, l, name)
		pic := l.Image()
		n := 0
		for y := 0; y < pic.Bounds().Dy(); y++ {
			for x := 0; x < pic.Bounds().Dx(); x++ {
				if pic.RGBAAt(x, y).A > 80 {
					n++
					if y == 0 || x == 0 || x == pic.Bounds().Dx()-1 || y == pic.Bounds().Dy()-1 {
						t.Fatal("clipped line")
					}
				}
			}
		}
		return n
	}
	a, b, c := coverage(1600, "letters-wrap-start"), coverage(3550, "letters-wrap-mid"), coverage(6200, "letters-wrap-final")
	if a == 0 || b < 2*a || c <= b {
		t.Fatal("wrapped text jumped to full paragraph", a, b, c)
	}
}
