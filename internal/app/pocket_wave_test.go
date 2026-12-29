package app

import (
	"bytes"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestPocketWaveKeepsControlsStill(t *testing.T) {
	s := shelfDesktopFixture(t)
	s.launchPocket()
	p := &s.pocket
	p.layout.Detached = true
	track := pocketLocalTrack(filepath.Join(s.app.project.Path, "湖畔.mp3"))
	p.current, p.path, p.playing = track, track.Path, true
	p.tracks = []pocketTrack{track}
	p.album.id = track.ID
	p.duration, p.position = 5000, 625
	p.rhythm = pocketRhythm{window: 5000, sections: []pocketRhythmSection{{
		period: 500, levels: [5]uint8{255}, count: 2, beats: [26]uint16{500, 1000},
	}}}
	for i := range p.peaks {
		p.peaks[i] = .28 + .09*float32(i%7)
	}
	s.changePocketFace(facePlayer)
	v := ui.NewTester(s.view, pocketMiniWidth, pocketMiniHeight)
	v.SetPreferences(ui.Preferences{TextScale: 1})
	v.Frame()
	button, ok := v.Find("暂停")
	if !ok {
		t.Fatal(v.Texts())
	}
	shelfTestImage(t, v, "native-wave")
	wave := bytes.Clone(v.Image().Pix)
	v.SetPreferences(ui.Preferences{TextScale: 1, ReduceMotion: true})
	v.Frame()
	if next, found := v.Find("暂停"); !found || next != button {
		t.Fatal("transport moved")
	}
	still := v.Image()
	if bytes.Equal(wave, still.Pix) {
		t.Fatal("no visible beat in the mini player")
	}
	if edge := (still.Bounds().Dy() - 10) * still.Stride; !bytes.Equal(wave[:edge], still.Pix[:edge]) {
		t.Fatal("wave crossed the controls")
	}
}

func TestPocketWavePlayback(t *testing.T) {
	now := time.Unix(100, 0)
	p := pocketPlayerState{playing: true, duration: 5000, position: 500, sampledAt: now}
	p.rhythm = pocketRhythm{window: 5000, sections: []pocketRhythmSection{{
		period: 500, levels: [5]uint8{255}, count: 2, beats: [26]uint16{500, 1000},
	}}}
	at := now.Add(125 * time.Millisecond)
	b := p.playbackBeat(at)
	if b.phase != .25 || b.power != 1 || pocketWavePulse(b) < .95 || p.liveBeat(at).power != 0 {
		t.Fatalf("ordinary playback should pulse without enabling stage lyrics: %+v", b)
	}
	p.desktopLyrics = pocketLyricsStage
	if p.liveBeat(at) != b {
		t.Fatal("wave and lyrics use different clocks")
	}
	p.position = 625
	p.sampledAt = at
	if p.playbackBeat(at) != b {
		t.Fatal("seeking changed phase")
	}
	p.scrub.active = true
	if p.playbackBeat(at).power != 0 {
		t.Fatal("scrubbing")
	}
	p.scrub.active = false
	p.switching = true
	if p.playbackBeat(at).power != 0 {
		t.Fatal("switching tracks")
	}
	p.switching, p.playing = false, false
	if p.playbackBeat(at).power != 0 {
		t.Fatal("paused")
	}
	p.playing = true
	p.position = 2000
	if p.playbackBeat(at).power != 0 {
		t.Fatal("silent interval")
	}
}

func TestPocketWaveStaysInsideMargin(t *testing.T) {
	r := ui.Rect{X: 24, Y: 59, W: 290, H: 8}
	for i := 0; i <= 100; i++ {
		phase := float32(i) / 100
		pulse := pocketWavePulse(pocketBeat{power: 1, phase: phase})
		if pulse < 0 || pulse > 1.00001 || ((i == 0 || i == 100) && pulse != 0) {
			t.Fatalf("bad envelope at phase %v: %v", phase, pulse)
		}
		var path ui.Path
		pocketWaveEdge(&path, r, phase, pulse, false)
		pocketWaveEdge(&path, r, phase, pulse, true)
		b := path.Bounds()
		if b.X < r.X-.001 || b.X+b.W > r.X+r.W+.001 || b.Y < r.Y || b.Y+b.H > r.Y+r.H || b.W < r.W-.001 {
			t.Fatalf("wave outside band at phase %v: %+v", phase, b)
		}
	}
}
