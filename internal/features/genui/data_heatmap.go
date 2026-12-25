package genui

import (
	"fmt"
	"math"

	"github.com/egoist/mygo/ui"
)

func dataDrawHeatmap(p *ui.Painter, r ui.Rect, node Node, m dataChartModel, st *dataChartState) {
	cols, rows := len(m.categories), len(m.yCategories)
	lo, hi := math.Inf(1), math.Inf(-1)
	for _, s := range m.series {
		for _, d := range s.points {
			if d.valid {
				cols = max(cols, int(d.x)+1)
				rows = max(rows, int(d.y)+1)
				lo = min(lo, d.value)
				hi = max(hi, d.value)
			}
		}
	}
	if cols <= 0 || rows <= 0 || math.IsInf(lo, 0) {
		return
	}
	if hi == lo {
		lo = min(0, lo)
		if hi == lo {
			hi = lo + 1
		}
	}
	plot := ui.Rect{X: r.X + 65, Y: r.Y + 12, W: max(1, r.W-80), H: max(1, r.H-45)}
	w, h := plot.W/float32(cols), plot.H/float32(rows)
	for si, s := range m.series {
		if st.hidden[si] {
			continue
		}
		for _, d := range s.points {
			if !d.valid || d.x < 0 || d.y < 0 {
				continue
			}
			box := ui.Rect{X: plot.X + float32(d.x)*w, Y: plot.Y + float32(d.y)*h, W: max(1, w-2), H: max(1, h-2)}
			p.Fill(box, dataPalette(node, si, s.color).Alpha(float32(.12+.88*(d.value-lo)/(hi-lo))), 2)
			if w > 32 && h > 20 {
				p.Text(box.X+4, box.Y+4, dataFmt(d.value), 11, p.Theme().Text)
			}
			dataAddHit(st, r, box, d.label+": "+dataFmt(d.value))
		}
	}
	for i := 0; i < cols; i++ {
		label := fmt.Sprint(i)
		if i < len(m.categories) {
			label = m.categories[i]
		}
		if cols <= 12 || i%((cols+11)/12) == 0 {
			p.Text(plot.X+(float32(i)+.5)*w-10, plot.Y+plot.H+7, label, 10, p.Theme().TextMuted)
		}
	}
	for i := 0; i < rows; i++ {
		label := fmt.Sprint(i)
		if i < len(m.yCategories) {
			label = m.yCategories[i]
		}
		p.Text(r.X+3, plot.Y+(float32(i)+.5)*h-5, label, 10, p.Theme().TextMuted)
	}
}
