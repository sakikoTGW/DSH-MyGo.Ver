package app

import (
	"math"
	"testing"

	"github.com/egoist/mygo"
)

func TestPocketVerseHoldsLastWordAcrossNextCue(t *testing.T) {
	p := pocketPlayerState{desktopLyrics: pocketLyricsStage, playing: true, duration: 15000}
	p.current.ID = "hold"
	p.album = pocketAlbum{id: "hold", lines: pocketLyrics("[00:01]长<00:02>音<00:04>\n[00:04]\n[00:06]紧<00:07>接<00:08>\n[00:08.15]下一句歌词没有逐字时间")}
	first := p.verseAt(0)
	if first.fade != 4700 || first.end <= first.fade || first.end >= 6000 {
		t.Fatalf("timed release across a rest: %+v", first)
	}
	for _, at := range []int{4000, 4699, 4700, first.end - 1} {
		if v, _, wake, ok := p.verseAtPosition(at); !ok || v.line != 0 || wake <= at {
			t.Fatalf("lost held phrase at %d: %+v, wake=%d", at, v, wake)
		}
	}
	if _, _, wake, ok := p.verseAtPosition(first.end); ok || wake != 6000 {
		t.Fatalf("rest kept a visible surface or missed the next onset: %d", wake)
	}
	if v, _, wake, ok := p.verseAtPosition(8149); !ok || v.line != 2 || v.fade != 8700 || v.end <= v.fade || wake != 8150 {
		t.Fatalf("short gap clipped the note: %+v", v)
	}
	scene, wake := p.lyricsAt(8150)
	v := scene.verses[0]
	if scene.n != 2 || v.line != 3 || scene.verses[1].line != 2 || wake != 8700 {
		t.Fatalf("new cue lost the previous line: %+v, wake=%d", scene, wake)
	}
	letters := v.sing(p.album.lines[3])
	if len(letters) == 0 || v.fade-letters[len(letters)-1].until < 500 {
		t.Fatal("ordinary LRC faded before the last word could be read")
	}
	p.album.lines = pocketLyrics("[00:01]只有整句时间\n[00:04]\n[00:06]下一句")
	if v, _, _, ok := p.verseAtPosition(4699); !ok || v.line != 0 || v.fade != 4700 || v.end <= v.fade || v.end > 6000 {
		t.Fatalf("ordinary LRC cut the phrase off at a rest: %+v", v)
	}
	p.desktopLyrics = pocketLyricsScroll
	if _, _, _, ok := p.verseAtPosition(4200); ok {
		t.Fatal("standard lyrics inherited immersive hold")
	}
}

func TestPocketVerseFollowsAudio(t *testing.T) {
	p := pocketPlayerState{desktopLyrics: pocketLyricsStage, duration: 26000, playing: true}
	p.current.ID = "song"
	p.album = pocketAlbum{id: "song", lines: pocketLyrics("[00:01]slow\n[00:04.90]short\n[00:05.10]fast\n[00:08]phrase\n[00:20]next")}
	p.rhythm = pocketRhythm{window: 5000, sections: []pocketRhythmSection{
		{period: 850, levels: [5]uint8{30, 30, 30, 30, 30}},
		{period: 320, levels: [5]uint8{220, 220, 220, 220, 220}},
	}}
	slow, short, fast, phrase := p.verseAt(0), p.verseAt(1), p.verseAt(2), p.verseAt(3)
	if fast.enter >= slow.enter || fast.end-fast.fade >= slow.end-slow.fade || fast.size <= slow.size || short.enter > 200/3 || short.fade < 4900+short.enter {
		t.Fatal("beat, energy or time to read ignored", slow, short, fast)
	}
	distance := func(a, b pocketVerse) float64 { return math.Hypot(float64(a.x-b.x), float64(a.y-b.y)) }
	if distance(short, fast) > .15 || distance(fast, phrase) < .8 || p.verseAt(2) != fast {
		t.Fatal("jump across tempo change, stationary passage or nondeterministic seek", short, fast, phrase)
	}
	area := mygo.Rectangle{X: -1800, Y: -600, Width: 1800, Height: 1050}
	for _, v := range []pocketVerse{slow, short, fast, phrase} {
		if b := v.bounds(area, false); b != clampPocket(b, area) || b == pocketLyricBounds(area) || v.bounds(area, true) != pocketLyricBounds(area) {
			t.Fatal("unsafe or moving reduced-motion bounds", b, v)
		}
	}
	p.position = phrase.fade - 1
	if _, _, wake, ok := p.currentVerse(); !ok || wake != phrase.fade {
		t.Fatal("missed release", wake, ok)
	}
	p.position = phrase.fade
	if _, _, wake, ok := p.currentVerse(); !ok || wake != phrase.end {
		t.Fatal("lost exit", wake, ok)
	}
	p.position = phrase.end
	if _, _, wake, ok := p.currentVerse(); ok || wake != 20000 {
		t.Fatal("long solo left a surface or lost next cue", wake, ok)
	}
	p.desktopLyrics = pocketLyricsScroll
	if v, _, wake, ok := p.currentVerse(); !ok || wake != 20000 || v.bounds(area, false) != pocketLyricBounds(area) {
		t.Fatal("normal scroll lost fixed baseline", v, wake, ok)
	}
	p.desktopLyrics = pocketLyricsOff
	if _, _, wake, ok := p.currentVerse(); ok || wake != 0 {
		t.Fatal("off should be idle", wake, ok)
	}
}
