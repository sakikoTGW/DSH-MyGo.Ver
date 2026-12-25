package app

import (
	"math"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// The caption is measured in content coordinates; the native window is
// positioned in desktop DIPs. Monitor scaling is handled by MyGo.
func (a *desktop) measurePocketCaption(c *ui.Context, button ui.Element) {
	r := button.Bounds()
	if r.W == 0 {
		c.Invalidate()
		return
	}
	dip := func(x float32) int { return int(math.Round(float64(x * c.Zoom()))) }
	anchor := mygo.Rectangle{X: dip(r.X), Y: dip(r.Y + r.H + 6), Width: dip(r.W), Height: dip(40)}
	if a.pocketCaption != anchor {
		a.pocketCaption = anchor
		if s := a.shelf; s != nil && s.window != nil && !s.pocket.layout.Detached {
			s.later(s.followPocketCaption)
		}
	}
}

func pocketDrawerRect(main, caption, area mygo.Rectangle, width, height int) mygo.Rectangle {
	if caption.Width == 0 {
		caption = mygo.Rectangle{X: 146, Y: 40}
	}
	r := mygo.Rectangle{X: main.X + caption.X, Y: main.Y + caption.Y, Width: width, Height: height}
	if main.Width >= width+16 {
		r.X = min(r.X, main.X+main.Width-width-8)
	}
	if area.Height > 0 && area.Y+area.Height-r.Y >= shelfMinHeight {
		r.Height = min(r.Height, area.Y+area.Height-r.Y)
	}
	return clampPocket(r, area)
}

func (s *shelfController) drawerRect(width, height int) mygo.Rectangle {
	main := s.app.window.ContentBounds()
	return pocketDrawerRect(main, s.app.pocketCaption, mygo.Screen.DisplayMatching(main).WorkArea, width, height)
}

func (s *shelfController) followPocketCaption() {
	w := s.window
	main := s.app.window
	p := &s.pocket
	if s.closed || w == nil || w.IsDestroyed() || main == nil || main.IsDestroyed() || p.layout.Detached || p.moving || p.fitting || p.fluid.landing || p.motion.kind == "morph" {
		return
	}
	if main.IsMinimized() || !main.IsVisible() {
		if p.trayArea.Width > 0 {
			return
		}
		if w.IsVisible() {
			p.resume = true
			w.Hide()
		}
		return
	}
	if p.trayArea.Width > 0 {
		p.trayArea = mygo.Rectangle{}
		s.syncPocketOwner()
		p.barTop, p.alignRight = true, false
	}
	if !w.IsVisible() && !p.resume {
		return
	}
	next := s.drawerRect(s.pocketWidth(), s.pocketHeight())
	if next != p.last {
		p.fitting = true
		w.SetBounds(next)
		p.last = w.Bounds()
		p.fitting = false
	}
	if p.resume {
		p.resume = false
		w.ShowInactive()
	}
	w.Invalidate()
}

func (s *shelfController) syncPocketOwner() {
	w := s.window
	if w == nil || w.IsDestroyed() {
		return
	}
	detached := s.pocket.layout.Detached || s.pocket.trayArea.Width > 0
	ownPocketWindow(w, s.app.window, !detached)
	if top := detached && s.book.Topmost; top != w.IsAlwaysOnTop() {
		w.SetAlwaysOnTop(top)
	}
}

func (s *shelfController) setPocketDetached(detached bool) {
	w := s.window
	if w == nil || w.IsDestroyed() {
		return
	}
	p := &s.pocket
	p.trayArea = mygo.Rectangle{}
	p.moving, p.resume = false, false
	b := w.Bounds()
	p.saveAfter = time.Time{}
	l := p.layout
	l.Detached = detached
	if detached {
		p.anchor = mygo.Rectangle{X: b.X, Y: b.Y, Width: min(pocketBarWidth, b.Width), Height: shelfBarHeight}
		if !p.barTop {
			p.anchor.Y += b.Height - shelfBarHeight
		}
		if p.alignRight {
			p.anchor.X += b.Width - p.anchor.Width
		}
		if !p.layout.Detached && !p.fluid.tracked {
			// Leave a visible separation when detached through the menu.
			p.anchor.X += 24
			p.anchor.Y += 72
		}
		l.Position = &pocketBarPosition{p.anchor.X, p.anchor.Y}
	} else {
		l.Position = nil
	}
	if !detached && p.fluid.joined && p.fluid.tracked {
		p.fluid.landing = true
		p.fluid.from = p.fluid.offset
	} else if !p.fluid.tracked {
		p.fluid = pocketFluid{}
	}
	p.layout = l
	s.setPocketLayout(l)
	s.syncPocketOwner()
	s.fitPocket()
	if !p.fluid.tracked {
		p.motion.start("land")
	}
	p.fluid.tracked = false
	w.Invalidate()
}

func (a *desktop) dockTarget(width int) mygo.Rectangle {
	cap := a.pocketCaption
	if width >= pocketBarWidth+16 {
		cap.X = min(cap.X, width-pocketBarWidth-8)
	}
	return cap
}

func (a *desktop) installPocketFollow() {
	w := a.window
	follow := func() {
		if s := a.shelf; s != nil {
			s.followPocketCaption()
		}
	}
	w.OnMove(follow)
	w.OnResize(follow)
	w.OnRestore(follow)
	w.OnMaximize(follow)
	w.OnShow(follow)
	w.OnHide(follow)
	w.OnMinimize(follow)
}
