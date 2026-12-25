package app

import (
	"math"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// All offsets are relative to the seated toolbar, in screen DIPs. Pulling
// apart a wet contact takes more travel than bringing two free edges together.
const (
	pocketJoin   = 16
	pocketBreak  = 22
	pocketReach  = 36
	pocketRecoil = 74 * time.Millisecond
	pocketSettle = 126 * time.Millisecond
)

type pocketFluid struct {
	offset, from             ui.Point
	joined, tracked, landing bool
	released, start          time.Time
}

func pocketSeparation(d ui.Point) float32 {
	// Sliding along the common edge preserves more contact than pulling down.
	x, y := d.X*.72, d.Y
	// When the grip overlaps the caption itself it is in contact.
	if y < 0 {
		y *= .34
	}
	return float32(math.Sqrt(float64(x*x + y*y)))
}

func (f *pocketFluid) move(d ui.Point, now time.Time) {
	f.offset, f.tracked = d, true
	distance := pocketSeparation(d)
	switch {
	case f.joined && distance >= pocketBreak:
		f.joined, f.released = false, now
	case !f.joined && distance <= pocketJoin:
		f.joined, f.released = true, time.Time{}
	}
}

// Follow WM_MOVE's actual window rectangle, not the cursor. The grab point
// can be anywhere in the bar. MyGo converts native pixels on each monitor.
func (s *shelfController) trackPocketGlass(b mygo.Rectangle) {
	main := s.app.window
	p := &s.pocket
	if main == nil || main.IsDestroyed() || !main.IsVisible() || main.IsMinimized() || s.app.pocketCaption.Width <= 0 {
		p.fluid = pocketFluid{tracked: true}
		return
	}
	host := main.ContentBounds()
	target := s.app.dockTarget(host.Width)
	if !p.barTop && !p.mini && !p.deck {
		b.Y += b.Height - shelfBarHeight
	}
	delta := ui.Point{X: float32(b.X - host.X - target.X), Y: float32(b.Y - host.Y - target.Y)}
	previous := p.fluid
	p.fluid.move(delta, time.Now())
	if previous != p.fluid && (pocketSeparation(previous.offset) <= pocketReach || pocketSeparation(delta) <= pocketReach) {
		main.Invalidate()
		s.window.Invalidate()
	}
}

// Move only the native window, without scaling text or rebuilding a swap
// chain at every intermediate size. The main window paints the same offset.
func (s *shelfController) settlePocketGlass(c *ui.Context) {
	p := &s.pocket
	f := &p.fluid
	if !f.landing || s.window == nil {
		return
	}
	if f.start.IsZero() {
		f.start = c.Now()
	}
	t := float32(c.Now().Sub(f.start)) / float32(pocketSettle)
	if c.Preferences().ReduceMotion {
		t = 1
	}
	if t < 1 {
		c.AnimationFrame()
	}
	k := 1 - pocketLift.at(t)
	next := ui.Point{X: float32(math.Round(float64(k * f.from.X))), Y: float32(math.Round(float64(k * f.from.Y)))}
	if t < 1 && next == f.offset {
		return
	}
	start := f.start
	s.later(func() {
		if !f.landing || f.start != start || p.moving || p.layout.Detached {
			return
		}
		f.offset = next
		f.landing = t < 1
		p.fitting = true
		r := s.pocketRect()
		s.window.SetPosition(r.X, r.Y)
		p.last = r
		p.fitting = false
		s.app.window.Invalidate()
		s.window.Invalidate()
	})
}

func unitPocket(v float32) float32 {
	v = max(float32(0), min(1, v))
	return v * v * (3 - 2*v)
}

func (f pocketFluid) recoil(now time.Time) float32 {
	if f.released.IsZero() {
		return 0
	}
	return 1 - unitPocket(float32(now.Sub(f.released))/float32(pocketRecoil))
}

// Draw only the space between the button and the real tool window. The
// overlay has no hit targets, text or independent drop-zone background.
func (s *shelfController) pocketGlassJoint(c *ui.Context, button ui.Element) {
	p := &s.pocket
	r := button.Bounds()
	if r.W <= 0 || p.motion.kind == "hide" || p.motion.kind == "close" || p.motion.kind == "show" {
		return
	}
	f := p.fluid
	if !p.moving && !f.landing && !p.layout.Detached {
		f = pocketFluid{joined: true}
	}
	d := pocketSeparation(f.offset)
	recoil := f.recoil(c.Now())
	if c.Preferences().ReduceMotion || c.Preferences().HighContrast {
		if p.moving || p.layout.Detached {
			return
		}
		f, d, recoil = pocketFluid{joined: true}, 0, 0
	}
	if !f.joined && recoil <= 0 && (!p.moving || d >= pocketReach) {
		return
	}
	if recoil > 0 {
		c.AnimationFrame()
	}
	// Use an opaque base at the seam so the main window's text can't
	// show through the narrowest portion. Only the edges catch the light.
	base := c.Theme().Surface
	base.A = 255
	shine := ui.Hex("#ffffff")
	rim := shine.Alpha(.56)
	if !c.Theme().Dark {
		rim = ui.Hex("#4c5861").Alpha(.44)
	}
	if c.Preferences().HighContrast || c.Preferences().ReduceTransparency {
		rim = ui.Transparent
	}
	weight := unitPocket(d / 9)
	if !f.joined {
		weight = 1
	}
	if f.joined {
		button.Background(base).Radius(6, 6, 6*weight, 6*weight)
	}
	zoom := c.Zoom()
	width, _ := c.Size()
	target := s.app.dockTarget(int(math.Round(float64(width * zoom))))
	gap := (float32(target.Y)+f.offset.Y)/zoom - r.Y - r.H
	if gap < .25 {
		return
	}
	// Collapse the contact before the toolbar leaves the capture region.
	x := f.offset.X / zoom
	field := float32(1)
	if !f.joined {
		field = 1 - unitPocket((d-pocketJoin)/(pocketBreak-pocketJoin))
		if !f.released.IsZero() {
			field = max(field, recoil*(1-unitPocket((d-pocketBreak)/(pocketReach-pocketBreak))))
		}
	}
	if d >= pocketReach {
		return
	}
	style := pocketSurface{base: base, rim: rim, light: shine, dark: c.Theme().Dark}
	top := r.Y + r.H
	ui.Overlay(c, func() {
		if s.hasPocketBackdrop() && pocketGlassEnabled(c) {
			s.drawPocketBackdrop(c, zoom)
		}
		ui.Box(c).Absolute().Left(r.X - 36).Top(top - .5).Width(r.W + 98).Height(gap + 3).PassThrough().
			Draw(func(paint *ui.Painter, box ui.Rect) {
				left := box.X + 36
				y := box.Y
				if f.joined && d < 1 {
					var seam ui.Path
					seam.MoveTo(left, y).LineTo(left+r.W, y).QuadTo(left+r.W, y+gap, left+r.W+7, y+gap+.5).
						LineTo(left+r.W+7, y+gap+1).LineTo(left, y+gap+1).Close()
					paint.FillPathGradient(&seam, style.fill())
					return
				}
				style.contact(paint, left, y, r.W, gap+1, x, d, field)
			})
	})
}
