package app

import "github.com/egoist/mygo/ui"

type pocketSurface struct {
	base, rim, light ui.Color
	dark             bool
}

func (s pocketSurface) fill() ui.LinearGradient {
	light := float32(.045)
	if !s.dark {
		light = .12
	}
	return ui.LinearGradient{Angle: 180, From: s.base, To: s.base.Mix(s.light, light)}
}

// The contact peels toward the direction of travel. Its two edges meet
// along ONE curve before release. A vertical pull favours the free end.
// u runs from the fixed title button (0) to the moving glass (1).
func pocketContact(w, dx, d, u float32) (left, right, height float32) {
	peel := unitPocket(d / pocketJoin)
	// A rational quadratic with weight > 1 traces a hyperbolic arc.
	// It leaves the upper surface horizontally and turns into the bar.
	v := 1 - u
	corner := 2 * 1.65 * u * v
	arc := (corner + u*u) / (v*v + corner + u*u)
	side := 1 - 2*unitPocket(-dx/14)
	head := w * (.5 + .09*side)
	end := w*(.5+.34*side) + dx*.7
	axis := head + (end-head)*arc
	// The middle thins first. Both footprints then recede into the
	// same filament. Keep them clear of the rounding corners.
	depth := 4 * u * v
	fold := peel + (1-peel)*peel*depth
	a := (5*v+18*u)*peel + dx*u
	b := w + 7*u + (dx*u+10*u-5*v)*peel
	return a + (axis-a)*fold, b + (axis-b)*fold, u * u / (v*v + corner + u*u)
}

func (s pocketSurface) contact(p *ui.Painter, x, y, w, gap, dx, d, field float32) {
	if field < .01 || gap <= 0 {
		return
	}
	const steps = 24
	var body, edge ui.Path
	point := func(i int) (left, right, height float32) {
		u := float32(i) / steps * field
		left, right, height = pocketContact(w, dx, d, u)
		return x + left, x + right, y + gap*height
	}
	for i := 0; i <= steps; i++ {
		l, _, h := point(i)
		if i == 0 {
			body.MoveTo(l, h)
			edge.MoveTo(l, h)
		} else {
			body.LineTo(l, h)
			edge.LineTo(l, h)
		}
	}
	// When the profiles coincide, paint just one fine reflection. Shorten
	// it along the same arc on release, without leaving two pointed ends.
	if d < pocketJoin {
		for i := steps; i >= 0; i-- {
			_, r, h := point(i)
			body.LineTo(r, h)
			if i == steps {
				edge.MoveTo(r, h)
			} else {
				edge.LineTo(r, h)
			}
		}
		body.Close()
		p.FillPathGradient(&body, s.fill())
	}
	strength := unitPocket(d/10) * field
	p.StrokePath(&edge, 1.1, s.rim.Alpha(.33*strength))
}
