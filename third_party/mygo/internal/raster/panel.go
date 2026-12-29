package raster

import (
	"image"

	"github.com/egoist/mygo/internal/scene"
)

// panelBase holds the pixels immediately after a single frosted panel's
// background. Its contents, including text, are always painted afresh.
// Keep one crop per software window and drop it when the panel goes away.
type panelBase struct {
	box   image.Rectangle
	pix   []byte
	cut   int
	ready bool
}

// prepare allows restoring a crop only if every op up through its fill
// is unchanged and all damage falls inside it. Otherwise the normal damage
// expansion is needed and only a complete repaint can seed the cache.
func (p *panelBase) prepare(s *scene.Scene, diff *scene.Differ, damage []image.Rectangle) bool {
	box, cut := panelBox(s, diff.Bounds())
	if cut == 0 {
		*p = panelBase{}
		return false
	}
	p.ready = p.ready && p.box == box && p.cut == cut && diff.CommonPrefix() >= cut
	p.box, p.cut = box, cut
	if p.ready {
		for _, d := range damage {
			if !d.In(box) {
				p.ready = false
				break
			}
		}
	}
	return p.ready
}

// Only handle a single rectangular blurred effect with a shadow and
// background fill. No shader instances (Split can change the op indices),
// masks, additional effects, or offscreen canvases.
func panelBox(s *scene.Scene, bounds []image.Rectangle) (image.Rectangle, int) {
	if len(s.Effects) != 1 || s.Drawn != (image.Point{}) {
		return image.Rectangle{}, 0
	}
	fx := &s.Effects[0]
	if fx.Effect == nil || !fx.Effect.Backdrop || fx.Effect.Shader != nil ||
		fx.Blur <= 0 || fx.Masked() || len(fx.Instances) != 0 {
		return image.Rectangle{}, 0
	}
	at := -1
	for i := range s.Ops {
		if op := &s.Ops[i]; op.Kind == scene.OpEffect {
			if at >= 0 || op.Start != 0 || op.Transform.Set {
				return image.Rectangle{}, 0
			}
			at = i
		}
	}
	if at < 0 || at+1 >= len(s.Ops) || s.Ops[at+1].Kind != scene.OpShadow {
		return image.Rectangle{}, 0
	}
	i := at + 2
	for i < len(s.Ops) && s.Ops[i].Kind == scene.OpShadow {
		i++
	}
	if i >= len(s.Ops) || s.Ops[i].Kind != scene.OpFill {
		return image.Rectangle{}, 0
	}
	// Keep only the finished pixels the effect paints, including its
	// antialiased edge and enclosing clips. The wider blur input is still
	// sampled in drawPanel, but never needed when restoring these pixels.
	box := bounds[at]
	if box.Empty() || box.Dx()*box.Dy() > 2<<20 { // at most 8 MiB BGRA
		return image.Rectangle{}, 0
	}
	return box, i + 1
}

func (p *panelBase) save(dst *Image) {
	w := p.box.Dx() * 4
	n := w * p.box.Dy()
	if cap(p.pix) < n || cap(p.pix) > 2*n {
		p.pix = make([]byte, n)
	}
	p.pix = p.pix[:n]
	for y := p.box.Min.Y; y < p.box.Max.Y; y++ {
		src := y*dst.Stride + p.box.Min.X*4
		copy(p.pix[(y-p.box.Min.Y)*w:], dst.Pix[src:src+w])
	}
	p.ready = true
}

func (p *panelBase) restore(dst *Image, area image.Rectangle) {
	w := area.Dx() * 4
	for y := area.Min.Y; y < area.Max.Y; y++ {
		src := ((y-p.box.Min.Y)*p.box.Dx() + area.Min.X - p.box.Min.X) * 4
		copy(dst.Pix[y*dst.Stride+area.Min.X*4:], p.pix[src:src+w])
	}
}
