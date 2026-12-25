package primitives

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// StateDotState is the semantic a StateDot shows, from
// ui-primitives/src/StateDot.tsx.
type StateDotState string

// The five states of StateDot.tsx.
const (
	// StateDotDone is green: the tracked subject finished.
	StateDotDone StateDotState = "done"
	// StateDotWarning is amber: the subject wants the user's attention.
	StateDotWarning StateDotState = "warning"
	// StateDotOngoing is the spinner: work is in progress.
	StateDotOngoing StateDotState = "ongoing"
	// StateDotError is red.
	StateDotError StateDotState = "error"
	// StateDotIdle is neutral grey: nothing is in progress.
	StateDotIdle StateDotState = "idle"
)

// StateDotAppearance is `appearance`: the compact dot, or the ringed step mark.
type StateDotAppearance string

// The appearances of StateDot.tsx.
const (
	StateDotCompact StateDotAppearance = "dot"
	StateDotStep    StateDotAppearance = "step"
)

// stateDotSpinPeriod is the 1.5s cycle of the loading arcs
// (StateDot.module.css `dsh-state-dot-spin`).
const stateDotSpinPeriod = 1500 * time.Millisecond

// StateDotProps is the IR attribute subset StateDot reads.
type StateDotProps struct {
	// State is "state": done, warning, ongoing, error or idle.
	State StateDotState
	// Size is "size", the outer diameter; 0 uses 14 for ongoing and 10 for the
	// solid states, as the component defaults.
	Size float32
	// Appearance is "appearance": dot (default) or step.
	Appearance StateDotAppearance
}

// StateDot renders ui-primitives/src/StateDot.tsx.
//
// A solid state paints one round core of 60% of its slot (`inset: 20%`) in the
// state's color; the ongoing state is a quiet full ring behind a breathing arc
// that turns once every 1.5 seconds. Both are decorations: the official
// component is `aria-hidden`, so its meaning comes from the text beside it.
//
// The arc's breathing (`dsh-state-dot-dash`) is not reproduced: the arc turns at
// a constant 20% of the ring. Reduced motion stops the turning, as the
// stylesheet's `prefers-reduced-motion` rule does.
func StateDot(c *ui.Context, pal Palette, p StateDotProps) ui.Element {
	state := p.State
	if state == "" {
		state = StateDotIdle
	}
	appearance := p.Appearance
	if appearance == "" {
		appearance = StateDotCompact
	}
	edge := p.Size
	if edge <= 0 {
		edge = 10
		if state == StateDotOngoing {
			edge = 14
		}
	}
	if state == StateDotOngoing {
		box := ui.Box(c).Size(edge, edge).Shrink(0)
		angle := box.Loop("state-dot-spin", stateDotSpinPeriod, ui.Linear)
		box.Draw(spinnerArc(pal.LabelTertiary, angle))
		return box
	}
	color := stateDotColor(pal, state)
	if appearance == StateDotStep {
		box := ui.Box(c).Size(edge, edge).Shrink(0).Radius(999).Center().
			Border(1.5, color)
		switch state {
		case StateDotDone, StateDotError:
			box = box.Background(color)
		}
		box.Children(func() {
			if state == StateDotDone && edge > 4 {
				checkMark(c, edge-2, pal.LabelPrimaryForeground)
			}
		})
		return box
	}
	core := edge * 0.6
	return ui.Box(c).Size(edge, edge).Shrink(0).Center().Children(func() {
		ui.Box(c).Size(core, core).Radius(999).Background(color)
	})
}

// stateDotColor is the `color` the stylesheet gives each solid state.
func stateDotColor(pal Palette, state StateDotState) ui.Color {
	switch state {
	case StateDotDone:
		return pal.StateSuccessPrimary
	case StateDotWarning:
		return pal.StateWarnPrimary
	case StateDotError:
		return pal.StateErrorPrimary
	}
	return pal.StateIdlePrimary
}

// spinnerArc paints the ongoing state: a ring at 25% and a 20% arc turning
// around it, both `currentColor` as the stylesheet's stroked circles are.
func spinnerArc(color ui.Color, turn float32) func(p *ui.Painter, r ui.Rect) {
	return func(p *ui.Painter, r ui.Rect) {
		side := min(r.W, r.H)
		if side <= 0 {
			return
		}
		// viewBox 0 0 24 24, r 9.5, stroke-width 2.
		scale := side / 24
		radius := 9.5 * scale
		cx, cy := r.X+r.W/2, r.Y+r.H/2
		width := 2 * scale
		ring := ui.Rect{X: cx - radius, Y: cy - radius, W: 2 * radius, H: 2 * radius}
		p.Stroke(ring, color.Alpha(0.25), radius, width)
		arc := &ui.Path{}
		arc.Circle(cx, cy, radius).Cap(ui.RoundCap)
		p.Transform(ui.Rotation(turn*360), cx, cy, func() {
			p.StrokePath(arc.Trim(0, 0.2), width, color)
		})
	}
}
