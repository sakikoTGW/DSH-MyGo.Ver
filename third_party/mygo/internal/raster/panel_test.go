package raster

import (
	"bytes"
	"image"
	"testing"

	"github.com/egoist/mygo/internal/scene"
)

func panelScene(w, h int, rect scene.Rect) *scene.Scene {
	round := [4]float32{12, 12, 12, 12}
	s := &scene.Scene{Width: w, Height: h, Clear: scene.Color{R: 30, G: 50, B: 255, A: 255},
		Effects: []scene.EffectOp{{Effect: lensEffect, Blur: 16}},
		Ops: []scene.Op{
			{Kind: scene.OpFill, Rect: scene.Rect{W: float32(w / 2), H: float32(h)}, Color: scene.Color{G: 210, A: 255}},
			{Kind: scene.OpPushClip, Rect: scene.Rect{X: 5, Y: 5, W: float32(w - 10), H: float32(h - 10)}, Radii: round},
			{Kind: scene.OpEffect, Rect: rect, Radii: round},
			{Kind: scene.OpShadow, Rect: rect, Cast: rect, Blur: 6, Radii: round, Color: scene.Color{A: 50}},
			{Kind: scene.OpFill, Rect: rect, Radii: round, Paint: scene.PaintLinear, Gradient: [4]float32{0, 0, float32(w), float32(h)}, Color: scene.Color{B: 255, A: 70}, Color2: scene.Color{G: 240, A: 150}},
			{Kind: scene.OpPushClip, Rect: rect, Radii: round},
			{Kind: scene.OpFill, Rect: scene.Rect{X: rect.X, Y: rect.Y, W: 24, H: 12}, Color: scene.Color{R: 250, A: 160}},
			{Kind: scene.OpPopClip},
			{Kind: scene.OpPopClip},
		}}
	return s
}

func TestPanelRedraw(t *testing.T) {
	s := panelScene(348, 260, scene.Rect{X: 94, Y: 81, W: 160, H: 98})
	var r Renderer
	defer r.Release()
	check := func() []image.Rectangle {
		t.Helper()
		d := r.Render(s)
		want := NewImage(s.Width, s.Height)
		Render(want, s)
		if !bytes.Equal(r.Image.Pix, want.Pix) {
			t.Fatalf("differs from full paint, damage %v", d)
		}
		return d
	}
	check()
	if !r.panel.ready {
		t.Fatal("panel not saved")
	}
	s.Ops[6].Color.G++
	if d := check(); len(d) != 1 || area(d) > 500 {
		t.Fatalf("small change expanded to %v", d)
	}
	s.Ops[6].Rect.X += 102
	check()
	s.Ops = append(s.Ops[:7], s.Ops[6:]...)
	s.Ops[7].Rect.Y += 40
	check()
	s.Ops = append(s.Ops[:7], s.Ops[8:]...)
	check()
	s.Ops[0].Color.G = 40
	check()
	img := scene.NewImageRGBA(1, 1, []byte{20, 100, 200, 255})
	s.Ops[0] = scene.Op{Kind: scene.OpImage, Rect: s.Ops[0].Rect, Src: scene.Rect{W: 1, H: 1}, Image: img}
	check()
	img.Pix[0] = 180
	img.Changed()
	check()
	s.Ops[4].Color.R = 210
	check()
	s.Effects[0].Blur = 7
	check()
	s.Effects[0].Params[1] = [4]float32{0, 0, 0, .4}
	check()
	s.Ops[1].Rect.X = 115
	check()
	s.Width++
	check()
	r.Invalidate()
	check()
	s.Ops = append(s.Ops, scene.Op{Kind: scene.OpFill, Rect: scene.Rect{W: 12, H: 12}, Color: scene.Color{R: 10, A: 180}})
	s.Ops[6].Rect.X--
	check()
	s.Ops[6].Rect.X--
	check()
	s.Ops = append(s.Ops, s.Ops[2])
	check()
	if len(r.panel.pix) != 0 {
		t.Fatal("multiple effects must release the crop")
	}
	s.Ops = s.Ops[:1]
	s.Effects = nil
	check()
}

func TestPanelCropAndDamage(t *testing.T) {
	rect := scene.Rect{X: 261, Y: 156, W: 744, H: 500}
	s := panelScene(1266, 812, rect)
	var r Renderer
	defer r.Release()
	want := NewImage(s.Width, s.Height)
	check := func() []image.Rectangle {
		t.Helper()
		damage := r.Render(s)
		Render(want, s)
		if !bytes.Equal(r.Image.Pix, want.Pix) {
			t.Fatalf("differs from full paint, damage %v", damage)
		}
		return damage
	}
	check()
	box := image.Rect(260, 155, 1006, 657)
	size := box.Dx() * box.Dy()
	if !r.panel.ready || r.panel.box != box || cap(r.panel.pix) != size*4 {
		t.Fatalf("unexpected crop %v, %d bytes", r.panel.box, cap(r.panel.pix))
	}
	// Alternate a caret, a result list and a fill reaching the AA fringe.
	for _, change := range []scene.Rect{
		{X: 280, Y: 175, W: 1, H: 20},
		{X: 280, Y: 210, W: 700, H: 360},
		rect,
		{X: 285, Y: 175, W: 1, H: 20},
	} {
		s.Ops[6].Rect = change
		if d := check(); !r.panel.ready || area(d) > size {
			t.Fatalf("repaint expanded outside panel: %v", d)
		}
	}
	// A change within the backdrop's sampling margin but outside the crop
	// must use the normal damage path, never index outside saved pixels.
	s.Ops = append(s.Ops, scene.Op{Kind: scene.OpFill, Rect: scene.Rect{X: 236, Y: 175, W: 12, H: 12}, Color: scene.Color{R: 210, A: 180}})
	check()
	s.Ops[6].Rect.X++
	check()
	s.Ops = s.Ops[:1]
	s.Effects = nil
	check()
	if r.panel.pix != nil {
		t.Fatal("closed panel kept its crop")
	}
}

func BenchmarkPanelRedraw(b *testing.B) {
	for _, cache := range []bool{false, true} {
		name := "recapture"
		if cache {
			name = "reuse"
		}
		b.Run(name, func(b *testing.B) {
			s := panelScene(1266, 812, scene.Rect{X: 261, Y: 156, W: 744, H: 500})
			s.Ops[6].Rect = scene.Rect{X: 280, Y: 210, W: 700, H: 360}
			var r Renderer
			defer r.Release()
			r.Render(s)
			b.ReportAllocs()
			for b.Loop() {
				if !cache {
					r.panel.ready = false
				}
				s.Ops[6].Color.B++
				r.Render(s)
			}
		})
	}
}
