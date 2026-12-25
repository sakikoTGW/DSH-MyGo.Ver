package app

import (
	"math"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// Bounds from the editor are in zoomed layout units. Round outwards so
// even the first and last device pixel of the input are protected.
func pocketInputRect(r ui.Rect, zoom float32) mygo.Rectangle {
	if r.W <= 0 || r.H <= 0 || zoom <= 0 {
		return mygo.Rectangle{}
	}
	x, y := int(math.Floor(float64(r.X*zoom))), int(math.Floor(float64(r.Y*zoom)))
	return mygo.Rectangle{X: x, Y: y,
		Width:  int(math.Ceil(float64((r.X+r.W)*zoom))) - x,
		Height: int(math.Ceil(float64((r.Y+r.H)*zoom))) - y}
}

func pocketInputOnScreen(input, content mygo.Rectangle) mygo.Rectangle {
	x, y := max(0, input.X), max(0, input.Y)
	right, bottom := min(content.Width, input.X+input.Width), min(content.Height, input.Y+input.Height)
	if x >= right || y >= bottom {
		return mygo.Rectangle{}
	}
	return mygo.Rectangle{X: content.X + x, Y: content.Y + y, Width: right - x, Height: bottom - y}
}

func (s *shelfController) lyricEditor(w *mygo.Window) mygo.Rectangle {
	if a := s.app; a != nil {
		if main := a.window; main != nil && !main.IsDestroyed() && main.IsFocused() {
			return pocketInputOnScreen(a.pocketInput, main.ContentBounds())
		}
		for _, pane := range a.rightbar.windows {
			if pane != nil && pane.host != nil && pane.window != nil && !pane.window.IsDestroyed() && pane.window.IsFocused() {
				return pocketInputOnScreen(pane.host.pocketInput, pane.window.ContentBounds())
			}
		}
	}
	if p := s.window; p != nil && !p.IsDestroyed() && p.IsFocused() {
		return pocketInputOnScreen(s.pocketInput, p.ContentBounds())
	}
	box, _ := pocketFocusedInput(w)
	return box
}

type pocketLyricShield struct {
	next  time.Time
	line  int
	frame mygo.Rectangle
	local ui.Rect
}

// Recheck at the start of a phrase and while holding a note, independently
// of the per-letter clock. No polling when paused or between phrases.
func (s *shelfController) lyricInputRect(c *ui.Context, panel ui.Element, line int) ui.Rect {
	w := s.pocket.lyricWindow
	if w == nil || w.IsDestroyed() {
		return ui.Rect{}
	}
	state := ui.Local(panel, "input bounds", func() pocketLyricShield { return pocketLyricShield{} })
	if !c.Now().Before(state.next) || state.line != line || state.frame != s.pocket.lyricScene.bounds {
		state.next, state.line, state.frame = c.Now().Add(100*time.Millisecond), line, s.pocket.lyricScene.bounds
		r := s.lyricEditor(w)
		state.local = ui.Rect{}
		if r.Width > 0 && r.Height > 0 {
			bounds, z := w.Bounds(), c.Zoom()
			state.local = ui.Rect{X: float32(r.X-bounds.X) / z, Y: float32(r.Y-bounds.Y) / z, W: float32(r.Width) / z, H: float32(r.Height) / z}
		}
	}
	c.After(state.next.Sub(c.Now()))
	return state.local
}

// Feather just outside the editor. The union of the two outside bands
// keeps the rest of the line intact, even when a glyph crosses a corner.
func pocketOutsideBand(lo, hi, size, angle float32) ui.LinearGradient {
	opaque := ui.RGB(0, 0, 0)
	stops := make([]ui.GradientStop, 0, 4)
	if lo > 0 {
		stops = append(stops, ui.GradientStop{Color: opaque, At: max(0, lo-6) / size})
	}
	stops = append(stops, ui.GradientStop{Color: ui.Transparent, At: lo / size}, ui.GradientStop{Color: ui.Transparent, At: hi / size})
	if hi < size {
		stops = append(stops, ui.GradientStop{Color: opaque, At: min(size, hi+6) / size})
	}
	return ui.LinearGradient{Angle: angle, Stops: stops}
}

func pocketShieldLyrics(c *ui.Context, r ui.Rect, draw func(dim bool)) {
	w, h := c.Size()
	x, y := max(0, r.X), max(0, r.Y)
	right, bottom := min(w, r.X+r.W), min(h, r.Y+r.H)
	normal := ui.Box(c).Fill().Center().PassThrough()
	if x >= right || y >= bottom {
		normal.Children(func() { draw(false) })
		return
	}
	if x == 0 && right == w && y == 0 && bottom == h {
		normal.Children(func() { draw(true) })
		return
	}
	switch {
	case x == 0 && right == w:
		normal.MaskLinearGradient(pocketOutsideBand(y, bottom, h, 180))
	case y == 0 && bottom == h:
		normal.MaskLinearGradient(pocketOutsideBand(x, right, w, 90))
	default:
		normal.Masks(ui.Mask{Image: pocketOutsideBand(x, right, w, 90)}, ui.Mask{Image: pocketOutsideBand(y, bottom, h, 180)})
	}
	normal.Children(func() { draw(false) })
	// Keep the second pass at the same origin, size and song time. Clip
	// after transforming the text, including strokes, shadows and subtitles.
	ui.Box(c).Absolute().Left(0).Top(0).Width(w).Height(h).Center().PassThrough().AccessHidden(true).
		ClipInset(y, w-right, h-bottom, x, 0).Children(func() { draw(true) })
}
