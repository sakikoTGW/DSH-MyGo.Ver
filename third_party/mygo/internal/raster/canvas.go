package raster

import (
	"image"

	"github.com/egoist/mygo/internal/scene"
)

// canvasScratch is shared by every canvas a renderer redraws. EachCanvas
// visits children before parents, so only one draw can be in flight.
// Keep it separate from the last frame and its differ: drawing a canvas
// must not replace the damage history of the window that shows it.
type canvasScratch struct {
	drawer
	target Image
	temp   Image
	diff   scene.Differ
}

// A canvas may read its own previous pixels through images, clip masks
// or effects. Plain text and shapes can use their output as scratch.
func needsCanvasTemp(s *scene.Scene) bool {
	if len(s.Effects) != 0 {
		return true
	}
	for i := range s.Ops {
		if s.Ops[i].Image != nil {
			return true
		}
	}
	return false
}

// drawCanvases draws into their pixels the canvases s draws anew or shows,
// those changed since, each before the canvases and the scene that show
// it.
func (r *Renderer) drawCanvases(s *scene.Scene) {
	s.EachCanvas(func(c *scene.Image) {
		if c.PixVersion == c.Version() && len(c.Pix) == 4*c.W*c.H {
			return
		}
		cs := c.Scene
		cs.Width, cs.Height = c.W, c.H
		if r.canvas == nil {
			r.canvas = &canvasScratch{}
		}
		scratch := r.canvas
		scratch.diff.Reach = 1
		scratch.diff.Diff(cs)
		// Effects and folded ops stay local. Reuse only the band renderers'
		// scratch, dropping their scene and image references after the draw.
		d := &scratch.drawer
		defer func() {
			for i := range d.rs {
				r := &d.rs[i]
				r.s, r.dst, r.blurred = nil, nil, nil
				// Popped clips remain in the backing array and can own masks.
				clear(r.clips[:cap(r.clips)])
				r.clips = r.clips[:0]
			}
			*d = drawer{rs: d.rs}
			scratch.target = Image{}
		}()
		area := image.Rect(0, 0, c.W, c.H)
		if !needsCanvasTemp(cs) {
			scratch.target.Pix = c.Pix
			scratch.target.Resize(c.W, c.H)
			d.draw(&scratch.target, cs, area, scratch.diff.Bounds())
			c.Pix = scratch.target.Pix
			// Convert BGRA to RGBA in place.
			for i := 0; i+3 < len(c.Pix); i += 4 {
				c.Pix[i], c.Pix[i+2] = c.Pix[i+2], c.Pix[i]
			}
		} else {
			scratch.temp.Resize(c.W, c.H)
			d.draw(&scratch.temp, cs, area, scratch.diff.Bounds())
			if len(c.Pix) != 4*c.W*c.H {
				c.Pix = make([]byte, 4*c.W*c.H)
			}
			for i := 0; i+3 < len(scratch.temp.Pix); i += 4 {
				p := scratch.temp.Pix[i : i+4]
				c.Pix[i], c.Pix[i+1], c.Pix[i+2], c.Pix[i+3] = p[2], p[1], p[0], p[3]
			}
		}
		c.PixVersion = c.Version()
	})
}
