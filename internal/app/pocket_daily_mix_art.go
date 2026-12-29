package app

import (
	"github.com/egoist/mygo/ui"
	"math"
)

// Model only the jacket. Text and the hit rectangle keep their own
// upright, predictable geometry, including while the hand lifts a cover.
func (t *dailyMixTile) pose(f *dailyMixMotion, wave, inset float64) {
	depth := max(0., min(1., inset/float64(t.edge)))
	depth = depth * depth * (3 - 2*depth)
	x := (float64(t.x) - f.focusX) / float64(t.edge)
	y := (float64(t.y) - 19 - f.focusY) / float64(t.edge)
	dist := x*x + y*y
	focus := f.lift * math.Exp(-3.5*dist)
	t.focus = float32(focus)
	t.nudge = float32(13 * f.lift * x * math.Exp(-.71*dist) * (1 - focus))
	t.raise = float32(3.5*focus - 2*(1-depth))
	t.zoom = float32(.105*(depth-1) + .021*math.Sin(wave-.65) + .076*focus)
	t.angle = float32((3.65*math.Cos(wave+.6) - 12*f.wake) * (1 - focus))
}

func (t dailyMixTile) jacket(c *ui.Context, p *pocketPlayerState, img *ui.Bitmap, tint ui.Color, kind string, playing, pending, pressed bool) {
	edge := t.edge
	song := kind == "song"
	white, black := ui.Hex("#ffffff"), ui.Hex("#0a1222")
	still := c.Preferences().ReduceMotion || c.Preferences().HighContrast
	zoom := 1 + t.zoom
	if pressed && !still {
		zoom *= .95
	}
	group := ui.Box(c).Size(edge, edge).Shrink(0).PassThrough().Translate(t.nudge, -t.raise).Scale(zoom, zoom)
	group.Children(func() {
		// Diffuse colour uses the cache's jacket swatch. The light is
		// drawn analytically without an extra blur or offscreen bitmap.
		if !c.Preferences().HighContrast {
			glow := float32(.29) + .26*t.focus
			if c.Theme().Dark {
				glow += .10
			}
			ui.Box(c).Absolute().Top(-edge*.38).Left(-edge*.48).Size(1.96*edge, 1.96*edge).PassThrough().RadialGradient(ui.RadialGradient{
				Center: ui.Point{X: .5, Y: .5}, Radius: .98 * edge,
				Stops: []ui.GradientStop{{At: 0, Color: tint.Alpha(glow)}, {At: .45, Color: tint.Alpha(glow * .69)}, {At: 1, Color: tint.Alpha(0)}},
			})
		}
		angle := t.angle
		if song {
			angle = 0
		}
		ui.Box(c).Absolute().Top(0).Left(0).Size(edge, edge).Rotate(angle).PassThrough().Children(func() {
			side, radius, dx, dy := edge, edge*.12, float32(0), float32(0)
			switch kind {
			case "song":
				radius = edge / 2
			case "radio", "podcast":
				radius = edge * .235
			case "album":
				// Use the same record as Pocket's full player. It slips
				// farther out of its sleeve as the hand approaches.
				side = edge * .88
				dx, dy = -edge*(.026+.032*t.focus), (edge-side)/2
				ui.Box(c).Absolute().Left(edge*(.21+.064*t.focus)).Top(dy+2).Size(side-4, side-4).PassThrough().Draw(func(g *ui.Painter, r ui.Rect) {
					pocketRecord(g, r, tint, angle*4)
				})
			case "playlist":
				side = edge * .91
				dx, dy = (edge-side)/2, edge-side
				for i := 2; i >= 1; i-- {
					k := float32(i)
					scale := side - (6+2*t.focus)*k
					ui.Box(c).Absolute().Top(dy-(4.6+t.focus*1.7)*k).Left((edge-scale)/2).Size(scale, scale).Radius(radius).
						Rotate((1.5+3.5*t.focus)*k).Background(tint.Mix(white, .22*k)).Border(.8, white.Alpha(.38)).PassThrough()
				}
			}
			ui.Image(c, img).Absolute().Top(dy).Left(dx).Size(side, side).Fit(ui.Cover).Radius(radius).PassThrough().
				Border(1, white.Alpha(.23)).Shadow(0, 3+2*t.focus, 7+3*t.focus, 0, black.Alpha(.17))
			if !song && kind != "podcast" {
				return
			}
			button := float32(29) + 4*t.focus
			if song && playing && !still && p.mixOnAir() && len(p.rhythm.sections) > 0 {
				ui.Box(c).Absolute().Top(0).Left(0).Size(edge, edge).PassThrough().Draw(func(g *ui.Painter, r ui.Rect) {
					beat := p.playbackBeat(g.Now())
					if beat.power <= 0 {
						return
					}
					if g.Accelerated() {
						g.AnimationFrameRate(24)
					}
					k := pocketWavePulse(beat)
					light := tint.Mix(white, .65)
					g.Stroke(r, light.Alpha(.36+.58*k), edge*.5, 1.4+2.8*k)
					g.Fill(r, light.Alpha(.095*k), edge*.5)
				})
			}
			offset := (edge - button) * .5
			if kind == "podcast" {
				offset = edge - button - 6
			}
			ui.Box(c).Absolute().Center().Left(offset).Top(offset).Size(button, button).Radius(button*.5).
				Border(.8, white.Alpha(.36)).Background(black.Alpha(.62)).PassThrough().Children(func() {
				if pending {
					ui.Box(c).Size(9, 9).Radius(2).Background(white)
				} else {
					pocketPlaySymbol(c, playing, white).Scale(.70, .70)
				}
			})
		})
	})
}
