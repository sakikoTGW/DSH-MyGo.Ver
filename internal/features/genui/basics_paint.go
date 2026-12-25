package genui

import (
	"fmt"
	"github.com/egoist/mygo/ui"
	"math"
	"strings"
)

func basicsClamp(v, lo, hi float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return lo
	}
	return math.Max(lo, math.Min(hi, v))
}
func basicsRing(c *ui.Context, value float64, opts Options) ui.Element {
	s := opts.scale()
	accent, track := c.Theme().Accent, c.Theme().Text.Alpha(.08)
	return ui.Box(c).Size(92*s, 92*s).Shrink(0).Center().Label(fmt.Sprintf("%g%%", value)).Draw(func(p *ui.Painter, r ui.Rect) {
		cx, cy, radius := r.X+r.W/2, r.Y+r.H/2, 34*s
		p.StrokePath(new(ui.Path).Circle(cx, cy, radius), 9*s, track)
		if value <= 0 {
			return
		}
		path := new(ui.Path)
		segments := max(1, int(math.Ceil(value/100*128)))
		var endX, endY float32
		for i := 0; i <= segments; i++ {
			a := -math.Pi/2 + 2*math.Pi*(value/100)*float64(i)/float64(segments)
			endX, endY = cx+radius*float32(math.Cos(a)), cy+radius*float32(math.Sin(a))
			if i == 0 {
				path.MoveTo(endX, endY)
			} else {
				path.LineTo(endX, endY)
			}
		}
		p.StrokePath(path, 9*s, accent)
		p.FillPath(new(ui.Path).Circle(cx, cy-radius, 4.5*s), accent)
		p.FillPath(new(ui.Path).Circle(endX, endY, 4.5*s), accent)
	}).Children(func() {
		ui.Text(c, fmt.Sprintf("%g%%", value)).FontSize(15 * s).FontWeight(700).FontFeatures("tnum").TextColor(c.Theme().Text)
	})
}
func basicsProgressTrack(c *ui.Context, node Node, value float64, opts Options) ui.Element {
	s := opts.scale()
	accent, track, marker := c.Theme().Accent, c.Theme().Text.Alpha(.07), c.Theme().Text
	target, hasTarget := node.Number("target")
	target = basicsClamp(target, 0, 100)
	return ui.Box(c).FillWidth().Height(8 * s).Draw(func(p *ui.Painter, r ui.Rect) {
		p.Fill(r, track, 4*s)
		p.Stroke(r, c.Theme().Border, 4*s, s)
		if value > 0 {
			fill := r
			fill.W *= float32(value / 100)
			p.Clip(r, 4*s, func() {
				p.FillGradient(fill, ui.LinearGradient{From: accent.Mix(ui.RGB(255, 255, 255), .15), To: accent, Angle: 180}, 4*s)
			})
		}
		if hasTarget {
			x := r.X + r.W*float32(target/100)
			p.Line(x, r.Y, x, r.Y+r.H, 2*s, marker)
		}
	})
}
func basicsSpark(c *ui.Context, node Node, color ui.Color, opts Options) {
	var values []float64
	switch raw := node.Any("spark").(type) {
	case []any:
		for _, v := range raw {
			if n, ok := conditionNumber(v); ok && !math.IsNaN(n) && !math.IsInf(n, 0) {
				values = append(values, n)
			}
		}
	case []float64:
		for _, v := range raw {
			if !math.IsNaN(v) && !math.IsInf(v, 0) {
				values = append(values, v)
			}
		}
	case []int:
		for _, v := range raw {
			values = append(values, float64(v))
		}
	}
	if len(values) < 2 {
		return
	}
	if len(values) > 60 {
		values = values[:60]
	}
	lo, hi := values[0], values[0]
	for _, v := range values {
		lo = math.Min(lo, v)
		hi = math.Max(hi, v)
	}
	s := opts.scale()
	spark := ui.Box(c).Height(30 * s).Label("趋势")
	if node.Type == "hero" {
		spark = spark.Width(168 * s).MarginStart(ui.Auto).AlignSelf(ui.Center)
	} else if opts.basics.inCard {
		spark = spark.Margin(6*s, 0, 0)
	} else if node.String("size") == "hero" {
		spark = spark.Margin(8*s, -20*s, -20*s)
	} else {
		spark = spark.Margin(6*s, -16*s, -15*s)
	}
	spark.Draw(func(p *ui.Painter, r ui.Rect) {
		path, area := new(ui.Path), new(ui.Path)
		pad := 2 * s
		var lastX, lastY float32
		area.MoveTo(r.X+pad, r.Y+r.H-pad)
		for i, v := range values {
			y := r.Y + r.H - pad
			if hi > lo {
				y = r.Y + r.H - pad - (r.H-2*pad)*float32((v-lo)/(hi-lo))
			}
			x := r.X + pad + (r.W-2*pad)*float32(i)/float32(len(values)-1)
			if i == 0 {
				path.MoveTo(x, y)
			} else {
				path.LineTo(x, y)
			}
			area.LineTo(x, y)
			lastX, lastY = x, y
		}
		area.LineTo(lastX, r.Y+r.H-pad).Close()
		p.FillPath(area, color.Alpha(.14))
		p.StrokePath(path, 1.5*s, color)
		p.FillPath(new(ui.Path).Circle(lastX, lastY, 2.5*s), color)
	})
}
func arrowView(c *ui.Context, node Node, opts Options) ui.Element {
	s := opts.scale()
	right := node.String("dir") == "right"
	length := float64(26)
	if right {
		length = 32
	}
	if n, ok := node.Number("length"); ok {
		length = basicsClamp(n, 16, 96)
	}
	box := ui.Column(c).AlignItems(ui.Center).Gap(2*s).Padding(2*s, 0)
	if right {
		box = ui.Row(c).AlignItems(ui.Center).Gap(2*s).Padding(0, 2*s)
	}
	box.Children(func() {
		w, h := float32(14)*s, float32(length)*s
		if right {
			w, h = h, w
		}
		color := c.Theme().TextMuted
		ui.Box(c).Size(w, h).Shrink(0).Draw(func(p *ui.Painter, r ui.Rect) {
			path := new(ui.Path)
			if right {
				y := r.Y + r.H/2
				path.MoveTo(r.X+s, y).LineTo(r.X+r.W-7*s, y)
				path.MoveTo(r.X+r.W-8*s, y-4.5*s).LineTo(r.X+r.W-2*s, y).LineTo(r.X+r.W-8*s, y+4.5*s)
			} else {
				x := r.X + r.W/2
				path.MoveTo(x, r.Y+s).LineTo(x, r.Y+r.H-7*s)
				path.MoveTo(x-4.5*s, r.Y+r.H-8*s).LineTo(x, r.Y+r.H-2*s).LineTo(x+4.5*s, r.Y+r.H-8*s)
			}
			p.StrokePath(path, 1.4*s, color)
		})
		if label := node.String("label"); label != "" {
			basicsInline(c, label, 12*s, color, opts)
		}
	})
	return box
}
func spacerView(c *ui.Context, node Node, opts Options) ui.Element {
	e := ui.Box(c).Grow(1)
	if n, ok := node.Number("height"); ok {
		e = e.Height(float32(basicsClamp(n, 0, 1000)) * opts.scale())
	}
	if n, ok := node.Number("width"); ok {
		e = e.Width(float32(basicsClamp(n, 0, 1000)) * opts.scale()).Grow(0)
	}
	return e
}
func basicsHeroWash(p *ui.Painter, r ui.Rect, color ui.Color, tone string, radius float32) {
	if r.W <= 0 || r.H <= 0 {
		return
	}
	radial, linear := float32(.22), float32(.07)
	switch tone {
	case "success", "warning", "warn":
		radial, linear = .20, .06
	case "danger", "error":
		radial, linear = .18, .06
	}
	p.FillGradient(r, ui.LinearGradient{From: color.Alpha(linear), To: ui.Transparent, Angle: 180, End: .7}, radius)
	// CSS's 120% x 140% ellipse is a circle in this scaled coordinate space.
	// Clip outside the transform, so the real card's corners remain circular.
	sy := r.H * 1.4 / (r.W * 1.2)
	p.Clip(r, radius, func() {
		p.Transform(ui.Scaling(1, sy), r.X, r.Y, func() {
			p.FillRadialGradient(ui.Rect{X: r.X, Y: r.Y, W: r.W, H: r.H / sy}, ui.RadialGradient{Center: ui.Point{X: 1}, Radius: r.W * 1.2, Stops: []ui.GradientStop{{Color: color.Alpha(radial), At: 0}, {Color: ui.Transparent, At: .58}}}, 0)
		})
	})
}

func basicsTone(c *ui.Context, tone string) ui.Color {
	if strings.EqualFold(tone, "muted") {
		return c.Theme().TextMuted
	}
	return toneColor(c, tone)
}
