package app

import (
	"math"

	"github.com/egoist/mygo/ui"
)

// Driven by measured attack positions, including after a seek. The pulse
// and its velocity go to zero at both ends of each inter-beat interval.
func pocketWavePulse(beat pocketBeat) float32 {
	t := min(1, max(0, beat.phase))
	const normalize = 823543.0 / 12500 // t²(1-t)⁵ peaks at 2/7.
	v := 1 - t
	return beat.power * normalize * t * t * v * v * v * v * v
}

// Convert a uniform cubic B-spline directly to Beziers. Neighbouring
// segments share both derivatives. The three level knots on either end
// let the two reflections meet the glass without a pointed tip.
func pocketWaveEdge(path *ui.Path, r ui.Rect, phase, strength float32, reverse bool) {
	const steps = 12
	var ys [steps + 3]float32
	for i := range ys {
		ys[i] = r.Y + r.H*.5
		if i < 3 || i >= len(ys)-3 {
			continue
		}
		x := float64(i-1) / steps
		fade := math.Sin(math.Pi * x)
		a := math.Sin(2 * math.Pi * (x - float64(phase)))
		if reverse {
			a = .62*math.Sin(2*math.Pi*(2*x+float64(phase))) + .25
		}
		ys[i] += float32(a*fade*fade) * r.H * .5 * strength
	}
	dx := r.W / steps
	if !reverse {
		path.MoveTo(r.X, ys[0])
	}
	for i := range steps {
		j, dir := i, 1
		if reverse {
			j, dir = steps-i, -1
		}
		x, d := r.X+float32(j)*dx, float32(dir)*dx
		a, b, c := ys[j+1], ys[j+1+dir], ys[j+1+2*dir]
		path.CubeTo(x+d/3, (2*a+b)/3, x+2*d/3, (a+2*b)/3, x+d, (a+4*b+c)/6)
	}
}

func paintPocketWave(g *ui.Painter, r ui.Rect, beat pocketBeat, tint ui.Color, mini bool) {
	strength := pocketWavePulse(beat)
	if strength < .01 || r.W <= 2*pocketPlayerRadius {
		return
	}
	height := float32(12)
	if mini {
		height = 8
	}
	band := ui.Rect{X: r.X + pocketPlayerRadius, Y: r.Y + r.H - height - 1, W: r.W - 2*pocketPlayerRadius, H: height}
	var path ui.Path
	pocketWaveEdge(&path, band, beat.phase, strength, false)
	pocketWaveEdge(&path, band, beat.phase, strength, true)
	path.Close()
	g.FillPath(&path, tint.Mix(ui.Hex("#69aff2"), .55).Alpha(.54*strength))
	g.StrokePath(&path, .85, ui.Hex("#deefff").Alpha(.72*strength))
}
