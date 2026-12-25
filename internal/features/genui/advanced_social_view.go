package genui

import (
	"math"
	"time"

	"github.com/egoist/mygo/ui"
)

func advancedXCounterRing(c *ui.Context, status advancedXStatus, color ui.Color, o Options) {
	meter := ui.Box(c).Size(20*o.scale(), 20*o.scale()).Label("X 加权字数圆环")
	fraction := float64(meter.Animate("x:count", float32(min(1, max(0, float64(status.Permillage)/1000))), 160*time.Millisecond))
	meter.Draw(func(p *ui.Painter, r ui.Rect) {
		x, y, radius := r.X+r.W/2, r.Y+r.H/2, r.W/2-2*o.scale()
		track := &ui.Path{}
		track.Circle(x, y, radius)
		p.StrokePath(track, 2*o.scale(), c.Theme().Border.Alpha(.65))
		if fraction == 0 {
			return
		}
		path := &ui.Path{}
		path.MoveTo(x, y-radius)
		steps := max(1, int(math.Ceil(fraction*64)))
		for i := 1; i <= steps; i++ {
			angle := -math.Pi/2 + fraction*2*math.Pi*float64(i)/float64(steps)
			path.LineTo(x+float32(math.Cos(angle))*radius, y+float32(math.Sin(angle))*radius)
		}
		p.StrokePath(path, 2*o.scale(), color)
	})
}
