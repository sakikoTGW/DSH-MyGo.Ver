package app

import (
	"math"
	"time"

	"github.com/egoist/mygo/ui"
)

// Position is measured in pairs of covers. Moving the content to the
// right brings in new material at the left. There are no snap points.
type dailyMixMotion struct {
	position, velocity, drift float64
	previous, resume          time.Time
	paused, grabbed, hovering bool
	px, py                    float32
	hasPoint                  bool
	travel                    float32
	// Course advances with the passive current only. A hand moving 30
	// pixels therefore carries its own row exactly 30 pixels, even on a bend.
	course, wake, lift float64
	focusX, focusY     float64
	lower              bool
	dragKey            string
}

func (f *dailyMixMotion) rest() {
	*f = dailyMixMotion{position: f.position, course: f.course, paused: f.paused}
}

func (f *dailyMixMotion) move(by, limit float64) {
	f.position = max(0, min(limit, f.position+by))
	if (f.position == 0 && f.velocity < 0) || (f.position >= limit && f.velocity > 0) {
		f.velocity = 0
	}
}

// Hold the row under the pointer; allow the other to trail, briefly.
// The lag is bounded in columns and disappears at rest.
func (f *dailyMixMotion) push(by, limit float64, still bool) {
	before := f.position
	f.move(by, limit)
	if !still {
		f.wake = max(-.175, min(.175, f.wake+(f.position-before)*.54))
	}
}

func (f *dailyMixMotion) glide(now time.Time, limit float64, auto bool) bool {
	dt := max(0, min(.065, now.Sub(f.previous).Seconds()))
	if f.previous.IsZero() {
		dt = 0
	}
	f.previous = now
	if !auto || f.paused {
		f.lift, f.wake = 0, 0
	} else {
		goal := 0.
		if f.hovering && !f.grabbed && math.Abs(f.velocity) < .04 && !now.Before(f.resume) {
			goal = 1
			if f.lift == 0 {
				f.focusX, f.focusY = float64(f.px), float64(f.py)
			}
			rate := 1 - math.Exp(-dt*26)
			f.focusX += (float64(f.px) - f.focusX) * rate
			f.focusY += (float64(f.py) - f.focusY) * rate
		}
		f.lift += (goal - f.lift) * (1 - math.Exp(-dt*16))
		if math.Abs(f.lift-goal) < .002 {
			f.lift = goal
		}
		f.wake *= math.Exp(-dt * 9)
		if math.Abs(f.wake) < .001 {
			f.wake = 0
		}
	}
	settling := f.wake != 0 || f.lift > 0 && f.lift < 1 ||
		f.lift > 0 && f.hovering && math.Hypot(f.focusX-float64(f.px), f.focusY-float64(f.py)) > .5
	if f.grabbed {
		return settling
	}
	speed := 0.
	if auto && !f.paused && !f.hovering && !now.Before(f.resume) && f.position < limit {
		speed = .213 + .032*math.Sin(f.course*2.05)
	}
	if !auto {
		f.drift = 0
	}
	f.drift += (speed - f.drift) * (1 - math.Exp(-dt*9))
	// Integrate inertia analytically. A slow frame can't increase travel.
	decay := math.Exp(-dt * 6)
	before := f.position
	f.move(f.drift*dt, limit)
	f.course += f.position - before
	f.push(f.velocity*(1-decay)/6, limit, !auto || f.paused)
	f.velocity *= decay
	if math.Abs(f.velocity) < .008 {
		f.velocity = 0
	}
	if f.drift < .001 && speed == 0 {
		f.drift = 0
	}
	return settling || f.velocity != 0 || f.drift != 0 || speed != 0
}

func (f *dailyMixMotion) scroll(ev ui.InputEvent, pitch, limit float64, still bool) bool {
	if ev.Kind != ui.InputScroll || ev.Mods&ui.Ctrl != 0 {
		return false
	}
	delta := ev.DY
	if math.Abs(float64(ev.DX)) > math.Abs(float64(delta)) {
		delta = -ev.DX
	}
	if delta == 0 || f.grabbed {
		return false
	}
	if f.velocity == 0 {
		f.previous = ev.Time
	}
	f.resume = ev.Time.Add(900 * time.Millisecond)
	f.drift = 0
	if ev.Precise || still {
		f.velocity = 0
		f.push(float64(delta)/pitch, limit, still || f.paused)
	} else {
		f.velocity = max(-9, min(9, f.velocity+6*float64(delta)/pitch))
	}
	return true
}

func (f *dailyMixMotion) drag(c *ui.Context, hit ui.Element, key string, pitch, limit float64) bool {
	dx, dy, down := hit.Dragged()
	vx, _, ended := hit.DragEnded()
	if down {
		if !f.grabbed {
			f.travel = 0
			f.dragKey = key
		}
		f.travel += max(dx, -dx, dy, -dy)
		f.grabbed = true
		f.velocity, f.drift = 0, 0
		f.push(float64(dx)/pitch, limit, c.Preferences().ReduceMotion || f.paused)
		if dx != 0 {
			c.Invalidate()
		}
	} else if ended || hit.PressCanceled() || hit.Clicked() {
		click := hit.Clicked() && (!f.grabbed || f.travel < 5)
		f.grabbed = false
		f.dragKey = ""
		f.resume = c.Now().Add(850 * time.Millisecond)
		if ended && !click && f.travel >= 5 && !c.Preferences().ReduceMotion {
			f.velocity = max(-6, min(6, float64(vx)/pitch))
		}
		c.Invalidate()
		return click
	}
	return false
}
