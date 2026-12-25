package genui

import (
	"math"

	"github.com/egoist/mygo/ui"
)

// designSliderInput commits native ui.Slider edits and taps that finish before
// the browser's next frame. It adds observers without replacing other callbacks.
// Callers keep the native slider's look/range/Step and pass its change callback
// here so an otherwise missed tap commits the same derived state and actions.
func designSliderInput(c *ui.Context, slider ui.Element, value *float64, lo, hi, step float64, commit func()) ui.Element {
	return designSliderTrackInput(c, slider, value, lo, hi, step, c.Theme().Space(5)/2, commit)
}

func designSliderBaseInput(c *ui.Context, slider ui.Element, value *float64, lo, hi, step float64, commit func()) ui.Element {
	return designSliderTrackInput(c, slider, value, lo, hi, step, 0, commit)
}

func designSliderTrackInput(c *ui.Context, slider ui.Element, value *float64, lo, hi, step float64, inset float32, commit func()) ui.Element {
	type pointerGesture struct {
		changed, down, pointer bool
		x, width               float32
	}
	gesture := ui.Local(slider, "design:slider-gesture", func() pointerGesture { return pointerGesture{} })
	handle := ui.Local(slider, "design:slider-handle", func() ui.Handle { return ui.Handle{} })
	slider.Bind(handle)
	rtl := c.Direction() == ui.RightToLeft
	notify := func() {
		if commit != nil {
			commit()
		}
	}
	slider.ObserveInput(func(event ui.InputEvent) {
		if event.Kind == ui.InputKeyDown || event.Kind == ui.InputBlur {
			// A keyboard-generated click must never consume a prior release.
			gesture.down, gesture.pointer = false, false
			return
		}
		if event.Button != 0 {
			return
		}
		switch event.Kind {
		case ui.InputPointerDown:
			gesture.changed, gesture.down, gesture.pointer = false, true, false
		case ui.InputPointerUp:
			bounds := handle.Bounds(c)
			gesture.pointer = gesture.down && !event.Canceled && event.X >= 0 && event.X <= bounds.W && event.Y >= 0 && event.Y <= bounds.H
			gesture.down = false
			gesture.x, gesture.width = event.X, bounds.W
		}
	}).OnChange(func() {
		gesture.changed = true
		notify()
	}).OnClick(func() {
		pointer := gesture.pointer
		gesture.pointer = false
		if !pointer || gesture.changed || hi <= lo {
			return
		}
		// Use the completed gesture, not the live pointer: it may already
		// have left the control before the next browser frame is built.
		// Stock sliders include half a thumb at each end; base sliders do not.
		x, width := gesture.x, gesture.width
		if width <= 2*inset {
			return
		}
		fraction := max(0, min(1, (x-inset)/(width-2*inset)))
		if rtl {
			fraction = 1 - fraction
		}
		next := lo + float64(fraction)*(hi-lo)
		if step > 0 {
			next = lo + math.Round((next-lo)/step)*step
			if next > hi {
				next -= step
			}
		}
		next = max(lo, min(hi, next))
		if *value == next {
			return
		}
		*value = next
		notify()
		c.Invalidate()
	})
	return slider
}
