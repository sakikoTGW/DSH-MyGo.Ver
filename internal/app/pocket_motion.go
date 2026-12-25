package app

import (
	"math"
	"slices"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type pocketCurve [25]float32

func (curve *pocketCurve) at(t float32) float32 {
	x := max(float32(0), min(1, t)) * float32(len(curve)-1)
	i := min(int(x), len(curve)-2)
	return curve[i] + (curve[i+1]-curve[i])*(x-float32(i))
}

type pocketMotion struct {
	shape              pocketShape
	drawer, from       float32
	bar                ui.Rect
	kind               string
	startAt            time.Time
	drag, nextDrag     pocketDrag
	target, nextTarget string
	landed             string
	landAt             time.Time
}

func (m *pocketMotion) start(kind string) {
	m.bar = ui.Rect{}
	if kind == "fold" || kind == "expand" {
		if m.kind != "expand" && m.kind != "fold" {
			m.drawer = 0
			if kind == "fold" {
				m.drawer = 1
			}
		}
		m.from = m.drawer
	}
	m.kind = kind
	m.startAt = time.Time{}
}

func (s *shelfController) dismissPocket(closeWindow bool) {
	if s.pocket.keepMusic() {
		closeWindow = false
	}
	if b := s.pocket.browser; b != nil {
		b.stop()
	}
	w := s.window
	if w == nil {
		return
	}
	kind := "hide"
	if closeWindow {
		kind = "close"
	}
	if !w.IsVisible() || w.IsMinimized() {
		s.finishPocketMotion(kind)
		return
	}
	s.pocket.motion.start(kind)
	if s.app.window != nil {
		s.app.window.Invalidate()
	}
	w.Invalidate()
}

func (s *shelfController) finishPocketMotion(kind string) {
	switch kind {
	case "morph":
		s.later(func() {
			s.fitPocket()
			s.followPocketCaption()
		})
		s.refresh()
	case "show", "land", "expand", "switch":
		s.refresh()
	case "fold":
		s.selectPocketPage("home")
		s.later(func() {
			if s.pocket.page == "home" {
				s.fitPocket()
			}
		})
		s.refresh()
	case "close", "hide":
		s.later(func() {
			if s.pocket.motion.kind != "" {
				return
			}
			s.flushPocketPosition()
			if kind == "close" {
				s.window.Close()
			} else {
				s.window.Hide()
				s.app.window.Invalidate()
			}
		})
	}
}

// Move a clipped layer instead of resizing a Windows swap chain every frame.
// The bar stays fixed while the body slides out from under its lower edge.
func (s *shelfController) drawPocket(c *ui.Context) {
	p := &s.pocket
	s.settlePocketGlass(c)
	m := &p.motion
	m.nextDrag, m.nextTarget = pocketDrag{}, ""
	w, h := c.Size()
	if m.kind == "morph" {
		s.drawPocketShape(c)
		return
	}
	if m.kind == "expand" || m.kind == "fold" {
		s.drawPocketDrawer(c, w, h)
		return
	}
	layer := ui.Box(c).Fill()
	if m.kind != "" {
		if m.startAt.IsZero() {
			m.startAt = c.Now()
		}
		dur := 240 * time.Millisecond
		switch m.kind {
		case "hide", "close":
			dur = 145 * time.Millisecond
		case "switch":
			dur = 160 * time.Millisecond
		}
		t := float32(c.Now().Sub(m.startAt)) / float32(dur)
		if c.Preferences().ReduceMotion {
			t = 1
		}
		if t >= 1 {
			kind := m.kind
			m.kind = ""
			s.finishPocketMotion(kind)
			if kind == "hide" || kind == "close" {
				return
			}
		} else {
			c.AnimationFrame()
			v := pocketReveal.at(t)
			switch m.kind {
			case "show", "hide", "close":
				if m.kind != "show" {
					v = 1 - pocketRetract.at(t)
					layer.IgnoreInput(true)
				}
				if p.layout.Detached {
					k := .94 + .06*v
					layer.Scale(k, k).Translate(0, (1-v)*6)
				} else {
					layer.Translate(0, -(1-v)*min(h, float32(46)))
				}
				layer.Opacity(v)
			case "land":
				k := .965 + .035*pocketLand.at(t)
				layer.Scale(k, k)
			case "switch":
				layer.Opacity(.83 + .17*v)
			}
		}
	}
	layer.Children(func() {
		panel := ui.Column(c).Width(w).Height(h).Shrink(0)
		if p.page == "home" && (w > float32(s.pocketWidth())+1 || h > shelfBarHeight+1) {
			// Windows can paint again before SetBounds takes effect.
			r := s.drawerBarRect(w, h)
			panel.Absolute().Left(r.X).Top(r.Y).Size(r.W, r.H)
		} else {
			m.bar = ui.Rect{}
		}
		panel.Children(func() { s.drawPocketContent(c) })
	})
	if m.drag != m.nextDrag || m.target != m.nextTarget {
		if m.drag.key != "" && m.nextDrag.key == "" {
			m.landed, m.landAt = m.drag.key, c.Now()
		}
		m.drag, m.target = m.nextDrag, m.nextTarget
		c.Invalidate()
	}
}

// The launcher may have been clamped to a different corner of the work
// area than the larger editor. Keep its real screen position through the
// final frame, even before the system applies the smaller native bounds.
func (s *shelfController) drawerBarRect(w, h float32) ui.Rect {
	p := &s.pocket
	if r := p.motion.bar; r.W > 0 && r.X+r.W <= w+1 && r.Y+r.H <= h+1 {
		return r
	}
	width := s.pocketBarWidth(p.layout.Folded)
	r := ui.Rect{W: min(float32(width), w), H: min(float32(shelfBarHeight), h)}
	if !p.barTop {
		r.Y = h - r.H
	}
	if p.alignRight {
		r.X = w - r.W
	}
	if win := s.window; win != nil && !win.IsDestroyed() {
		current := win.Bounds()
		var x, y int
		if p.layout.Detached {
			target, _, _ := pocketPlacement(p.anchor, mygo.Screen.DisplayMatching(p.anchor).WorkArea, width, shelfBarHeight)
			x, y = target.X, target.Y
		} else if p.trayArea.Width > 0 {
			target := pocketTrayRect(p.trayArea, width, shelfBarHeight)
			x, y = target.X, target.Y
		} else {
			target := s.drawerRect(width, shelfBarHeight)
			x, y = target.X, target.Y
		}
		r.X = max(0, min(w-r.W, float32(x-current.X)))
		r.Y = max(0, min(h-r.H, float32(y-current.Y)))
	}
	return r
}

func (s *shelfController) drawPocketDrawer(c *ui.Context, w, h float32) {
	p, m := &s.pocket, &s.pocket.motion
	fold := m.kind == "fold"
	if !fold && h <= shelfBarHeight+1 && !c.Preferences().ReduceMotion {
		s.pocketFrame(c).Children(func() { s.pocketBarFace(c, false, p.layout.Folded) })
		return
	}
	if m.startAt.IsZero() {
		m.startAt = c.Now()
		m.bar = s.drawerBarRect(w, h)
	}
	to := float32(1)
	if fold {
		to = 0
	}
	distance := float32(math.Abs(float64(to - m.from)))
	t := float32(c.Now().Sub(m.startAt)) / (float32(220*time.Millisecond) * max(.3, distance))
	if c.Preferences().ReduceMotion || distance == 0 {
		t = 1
	}
	m.drawer = m.from + (to-m.from)*pocketShift.at(t)
	v := m.drawer
	// On the way out the body retracts first and the controls gather into
	// their normal spacing. The frame follows the glass in both dimensions.
	x, y := v*(2-v), v*v*(2-v)
	r := m.bar
	panel := ui.Column(c).Absolute().Left(r.X*(1-x)).Top(r.Y*(1-y)).
		Size(r.W+(w-r.W)*x, r.H+(h-r.H)*y).Clip().IgnoreInput(fold && t < 1)
	if t >= 1 {
		kind := m.kind
		m.kind = ""
		s.finishPocketMotion(kind)
		panel.Children(func() { s.drawPocketContent(c) })
		if !fold {
			m.bar = ui.Rect{}
		}
		return
	}
	c.AnimationFrame()
	panel.Children(func() {
		s.pocketFrame(c).Children(func() {
			// The list keeps its full layout, including scroll and editor state.
			// Only the aperture and the opacity change.
			if v > .28 {
				mask := ui.Box(c).Absolute().Left(0).Right(0).Clip().Opacity(unitPocket((v - .28) / .58))
				if p.barTop {
					mask.Top(shelfBarHeight).Bottom(0)
				} else {
					mask.Top(0).Bottom(shelfBarHeight)
				}
				mask.Children(func() {
					body := ui.Column(c).Absolute().Size(w, h-shelfBarHeight)
					if p.alignRight {
						body.Right(0)
					} else {
						body.Left(0)
					}
					if p.barTop {
						body.Top(-16 * (1 - v))
					} else {
						body.Bottom(-16 * (1 - v))
					}
					body.Children(func() { s.shelfBody(c) })
				})
			}
			bar := ui.Box(c).Absolute().Left(0).Right(0).Height(shelfBarHeight)
			if p.barTop {
				bar.Top(0)
			} else {
				bar.Bottom(0)
			}
			bar.Children(func() {
				dock := p.layout.Folded && v < .36
				s.pocketBarFace(c, v > .12 && !dock, dock)
			})
		})
	})
}

// Each slot retains its hit rectangle. Only its contents step back and
// move aside, so crossing a neighbour cannot change the drop target twice.
func (m *pocketMotion) shortcut(c *ui.Context, b ui.Element, order []string, key string, dock bool, width float32) {
	dragging := b.Dragging()
	if dragging {
		m.nextDrag = pocketDrag{key, dock}
	}
	if c.Preferences().ReduceMotion {
		return
	}
	if m.drag.key == "" && !dragging && (m.landed == "" || c.Now().Sub(m.landAt) > 260*time.Millisecond) {
		return
	}
	if m.drag.key == "" && dragging {
		b.Jump("lift", 0)
	}
	i, j, k := slices.Index(order, m.drag.key), slices.Index(order, m.target), slices.Index(order, key)
	var x, back float32
	if i >= 0 && j >= 0 && m.drag.dock == dock {
		if i < k && k <= j {
			x, back = -width, 1
		}
		if j <= k && k < i {
			x, back = width, 1
		}
	}
	if dragging {
		b.Opacity(.14).Background(c.Theme().Surface).Border(1, c.Theme().Border)
		lift := b.AnimateTo("lift", 1, ui.Animation{Duration: 165 * time.Millisecond, Ease: pocketLift.at})
		b.Scale(1+.08*lift, 1+.08*lift).Rotate(-2*lift).Translate(0, -3*lift)
		return
	}
	b.Jump("lift", 0)
	// On commit the layout has already moved each displaced neighbour.
	if i < 0 || m.drag.key == "" {
		b.Jump("aside", 0)
	}
	slide := b.AnimateTo("aside", x, ui.Animation{Duration: 200 * time.Millisecond, Ease: pocketShift.at})
	depth := b.Animate("back", back, 120*time.Millisecond)
	scale := 1 - .10*depth
	if m.landed == key {
		t := float32(c.Now().Sub(m.landAt)) / float32(240*time.Millisecond)
		if t < 1 {
			scale += .08 * (1 - pocketLand.at(t))
			b.Translate(0, -4*(1-pocketLand.at(t)))
			c.AnimationFrame()
		}
	}
	b.Translate(slide, 2*depth+float32(math.Sin(float64(depth)*math.Pi))).Scale(scale, scale)
}
