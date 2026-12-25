package genui

import "github.com/egoist/mygo/ui"

// A native inline object is indivisible, matching CSS white-space:nowrap.
// The paragraph keeps the original code string as its accessible name.
func basicsInlineCode(c *ui.Context, source string, size float32, opts Options, strong bool) basicsMathBox {
	s := opts.scale()
	weight := opts.basics.inlineWeight
	if weight == 0 {
		weight = 400
	}
	if strong {
		weight = 680
	}
	layout := ui.ShapeText(source, ui.Font{Family: "Consolas", Size: size * .92, Weight: weight}, 0)
	w, h := layout.Size()
	baseline := size * .8
	if lines := layout.Lines(); len(lines) > 0 {
		baseline = lines[0].Baseline
	}
	b := basicsMathBox{w: w + 12*s, h: baseline + 2*s, d: max(0, h-baseline) + 2*s}
	rect := ui.Rect{Y: -b.h, W: b.w, H: b.h + b.d}
	b.ops = []basicsMathOp{{rect: rect, color: basicsSurfaceColor(c), radius: 5 * s}, {rect: rect, color: c.Theme().Text.Alpha(.12), radius: 5 * s, stroke: s}, {text: layout, x: 6 * s, y: -baseline}}
	if strong {
		b.ops[2].color = c.Theme().Text
	}
	return b
}
