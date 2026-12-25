package app

import (
	"bytes"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestPocketMiniPlayerGlass(t *testing.T) {
	s := shelfDesktopFixture(t)
	s.launchPocket()
	p := &s.pocket
	p.layout.Detached = true
	track := pocketLocalTrack(filepath.Join(s.app.project.Path, "shelter.mp3"))
	p.current, p.path, p.playing = track, track.Path, true
	p.tracks = []pocketTrack{track, pocketLocalTrack(filepath.Join(s.app.project.Path, "next.mp3"))}
	p.album.id = track.ID
	p.album.decodeCover(bytes.NewReader(pocketTestCover(t, 128)))
	p.duration, p.position = 109000, 51000
	for i := range p.peaks {
		p.peaks[i] = min(1, float32(i+3)/8, float32(len(p.peaks)-i+2)/14) * (.82 + .04*float32(i%5))
	}
	s.changePocketFace(facePlayer)
	v := ui.NewTester(s.view, pocketMiniWidth, pocketMiniHeight)
	v.SetScale(1.5)
	var play ui.Rect
	for _, mode := range []string{"light", "dark", "opaque", "contrast"} {
		s.app.settings.theme = "light"
		if mode == "dark" {
			s.app.settings.theme = mode
		}
		v.SetPreferences(ui.Preferences{TextScale: 1, ReduceTransparency: mode == "opaque", HighContrast: mode == "contrast"})
		v.Frame()
		shelfTestImage(t, v, "mini-glass-"+mode)
		r, found := v.Find("暂停")
		if !found || r.W != 37 || r.H != 37 || mode != "light" && r != play {
			t.Fatalf("%s: playback target moved: %+v", mode, r)
		}
		play = r
		img := v.Image()
		w, h := img.Bounds().Dx(), img.Bounds().Dy()
		if img.RGBAAt(0, 0).A != 0 || img.RGBAAt(w-1, h-1).A != 0 {
			t.Fatalf("%s: square window corners", mode)
		}
		body := img.RGBAAt(w/2, h/2).A
		if mode == "light" || mode == "dark" {
			if body < 115 || body > 218 || img.RGBAAt(w/2, 1).A <= body {
				t.Fatalf("%s: glass lost transparency or rim: body=%d rim=%d", mode, body, img.RGBAAt(w/2, 1).A)
			}
		} else if body != 255 {
			t.Fatalf("%s: missing opaque fallback: %d", mode, body)
		}
	}
	for _, reduced := range []bool{false, true} {
		v.SetPreferences(ui.Preferences{TextScale: 1, ReduceMotion: reduced})
		// Stay in the draggable margin, outside the transport's hover area.
		v.Move(90, 6)
		v.Frame()
		before := v.Image().RGBAAt(90, 12)
		v.Move(305, 6)
		v.Frame()
		if after := v.Image().RGBAAt(90, 12); (before == after) != reduced {
			t.Fatalf("reduced motion=%t, reflection %v -> %v", reduced, before, after)
		}
	}
}

func TestPocketMiniGlassMorph(t *testing.T) {
	var p pocketState
	p.motion.kind = "morph"
	for _, other := range []pocketForm{
		{face: faceTools, width: pocketBarWidth, height: shelfBarHeight},
		{face: faceDeck, width: pocketMiniWidth, height: pocketDeckHeight},
	} {
		player := pocketForm{face: facePlayer, width: pocketMiniWidth, height: pocketMiniHeight}
		for _, route := range []pocketShape{{before: player, after: other}, {before: other, after: player}} {
			p.motion.shape = route
			for _, size := range []int{other.height, pocketMiniHeight} {
				p.motion.shape.height = float32(size)
				weight := p.playerGlassWeight()
				if size == pocketMiniHeight && weight != 1 || size == other.height && weight != 0 {
					t.Fatalf("wrong glass weight %f at height %d", weight, size)
				}
			}
		}
	}
}
