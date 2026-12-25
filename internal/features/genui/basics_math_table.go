package genui

import (
	"math"
	"strings"

	"github.com/egoist/mygo/ui"
)

// MathML lists repeat their final entry across remaining row/column gaps.
// KaTeX aligned emits alternating zero/one-em gaps, so reading only the first
// entry visibly joins separate equation groups.
func basicsMathListLength(fields []string, index int, size, fallback float32) float32 {
	if len(fields) == 0 {
		return fallback
	}
	return max(0, basicsMathLength(fields[min(index, len(fields)-1)], size, fallback))
}
func basicsMathListWord(fields []string, index int, fallback string) string {
	if len(fields) == 0 {
		return fallback
	}
	return fields[min(index, len(fields)-1)]
}

func basicsMathRule(b *basicsMathBox, x0, y0, x1, y1 float32, style string, size float32) {
	if style != "solid" && style != "dashed" {
		return
	}
	stroke := max(1, size*.045)
	if style == "solid" {
		b.line([]ui.Point{{X: x0, Y: y0}, {X: x1, Y: y1}}, stroke)
		return
	}
	length := float32(math.Hypot(float64(x1-x0), float64(y1-y0)))
	if length <= 0 {
		return
	}
	dash, gap := max(2, size*.2), max(1, size*.14)
	for at := float32(0); at < length; at += dash + gap {
		end := min(at+dash, length)
		b.line([]ui.Point{{X: x0 + (x1-x0)*at/length, Y: y0 + (y1-y0)*at/length}, {X: x0 + (x1-x0)*end/length, Y: y0 + (y1-y0)*end/length}}, stroke)
	}
}

func basicsMathTableLayout(n *basicsMathNode, st basicsMathStyle, depth int) (basicsMathBox, error) {
	var rows [][]basicsMathBox
	var rowNodes []*basicsMathNode
	var widths, heights, depths []float32
	for _, row := range n.children {
		if row.tag != "mtr" && row.tag != "mlabeledtr" {
			continue
		}
		var cells []basicsMathBox
		for j, cell := range row.children {
			b, err := basicsMathLayout(cell, st, depth+1)
			if err != nil {
				return basicsMathBox{}, err
			}
			cells = append(cells, b)
			if j >= len(widths) {
				widths = append(widths, b.w)
			} else {
				widths[j] = max(widths[j], b.w)
			}
		}
		var h, d float32
		for _, cell := range cells {
			h = max(h, cell.h)
			d = max(d, cell.d)
		}
		rows = append(rows, cells)
		rowNodes = append(rowNodes, row)
		heights = append(heights, h)
		depths = append(depths, d)
	}
	if len(rows) == 0 || len(widths) == 0 {
		return basicsMathBox{}, nil
	}
	xSpacing, ySpacing := strings.Fields(n.attr["columnspacing"]), strings.Fields(n.attr["rowspacing"])
	xGaps, yGaps := make([]float32, len(widths)-1), make([]float32, len(rows)-1)
	var width, total float32
	for i, w := range widths {
		width += w
		if i < len(xGaps) {
			xGaps[i] = basicsMathListLength(xSpacing, i, st.size, st.size*.55)
			width += xGaps[i]
		}
	}
	for i := range rows {
		total += heights[i] + depths[i]
		if i < len(yGaps) {
			yGaps[i] = basicsMathListLength(ySpacing, i, st.size, st.size*.28)
			total += yGaps[i]
		}
	}
	frame := n.attr["frame"]
	padX, padY := float32(0), float32(0)
	if frame == "solid" || frame == "dashed" {
		spacing := strings.Fields(n.attr["framespacing"])
		padX = basicsMathListLength(spacing, 0, st.size, st.size*.4)
		padY = basicsMathListLength(spacing, 1, st.size, st.size*.25)
	}
	b := basicsMathBox{w: width + 2*padX, h: total/2 + st.size*.25 + padY, d: max(0, total/2-st.size*.25) + padY}
	left, top := padX, -b.h+padY
	y := top
	alignments := strings.Fields(n.attr["columnalign"])
	for i, row := range rows {
		y += heights[i]
		x := left
		rowAlign := strings.Fields(rowNodes[i].attr["columnalign"])
		for j, cell := range row {
			align := basicsMathListWord(alignments, j, "center")
			if len(rowAlign) > 0 {
				align = basicsMathListWord(rowAlign, j, align)
			}
			if value := rowNodes[i].children[j].attr["columnalign"]; value != "" {
				align = value
			}
			dx := (widths[j] - cell.w) / 2
			if align == "left" {
				dx = 0
			} else if align == "right" {
				dx = widths[j] - cell.w
			}
			b.add(cell, x+dx, y)
			x += widths[j]
			if j < len(xGaps) {
				x += xGaps[j]
			}
		}
		y += depths[i]
		if i < len(yGaps) {
			y += yGaps[i]
		}
	}
	// Rules sit in the middle of the inter-cell gaps, not over glyphs.
	columnLines, rowLines := strings.Fields(n.attr["columnlines"]), strings.Fields(n.attr["rowlines"])
	x := left
	for j, gap := range xGaps {
		x += widths[j]
		basicsMathRule(&b, x+gap/2, top, x+gap/2, top+total, basicsMathListWord(columnLines, j, "none"), st.size)
		x += gap
	}
	y = top
	for i, gap := range yGaps {
		y += heights[i] + depths[i]
		basicsMathRule(&b, left, y+gap/2, left+width, y+gap/2, basicsMathListWord(rowLines, i, "none"), st.size)
		y += gap
	}
	if frame == "solid" || frame == "dashed" {
		inset := max(1, st.size*.045) / 2
		l, r, t, bt := inset, b.w-inset, -b.h+inset, b.d-inset
		basicsMathRule(&b, l, t, r, t, frame, st.size)
		basicsMathRule(&b, r, t, r, bt, frame, st.size)
		basicsMathRule(&b, r, bt, l, bt, frame, st.size)
		basicsMathRule(&b, l, bt, l, t, frame, st.size)
	}
	return b, nil
}
