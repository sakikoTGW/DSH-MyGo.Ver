package genui

import (
	"bytes"
	"github.com/egoist/mygo/ui"
	"strings"
	"testing"
)

func basicsPaintMath(b basicsMathBox) *ui.Tester {
	return ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Size(400, 160).Draw(func(p *ui.Painter, r ui.Rect) { b.draw(p, r, ui.RGB(20, 30, 40)) })
	}, 400, 160)
}
func TestBasicsMathWideAccentsAndDisplayOperatorsPaintGeometry(t *testing.T) {
	const size = float32(28)
	base, err := basicsMathGeometry(`abcdefgh`, size, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, source := range []string{`\overline{abcdefgh}`, `\widehat{abcdefgh}`, `\widetilde{abcdefgh}`, `\overrightarrow{abcdefgh}`} {
		b, err := basicsMathGeometry(source, size, false)
		if err != nil {
			t.Fatalf("%s: %v", source, err)
		}
		wide := false
		for _, op := range b.ops {
			if len(op.points) > 1 {
				lo, hi := op.points[0].X, op.points[0].X
				for _, p := range op.points {
					lo = min(lo, p.X)
					hi = max(hi, p.X)
				}
				if hi-lo >= base.w*.95 {
					wide = true
				}
			}
		}
		if !wide || b.h <= base.h {
			t.Fatalf("%s did not stretch its accent across the base: width=%g base=%g", source, b.w, base.w)
		}
		actual, flat := basicsPaintMath(b), basicsPaintMath(base)
		if bytes.Equal(actual.Image().Pix, flat.Image().Pix) || basicsInkRows(actual.Image(), 0, int(b.w), 0, int(b.h-base.h)+2) < 15 {
			t.Fatalf("%s accent has no actual ink above base", source)
		}
	}
	inline, err := basicsMathGeometry(`\sum`, size, false)
	if err != nil {
		t.Fatal(err)
	}
	display, err := basicsMathGeometry(`\sum`, size, true)
	if err != nil {
		t.Fatal(err)
	}
	if display.h+display.d < 1.25*(inline.h+inline.d) || bytes.Equal(basicsPaintMath(inline).Image().Pix, basicsPaintMath(display).Image().Pix) {
		t.Fatalf("display sum did not grow: inline=%g display=%g", inline.h+inline.d, display.h+display.d)
	}
	wide, err := basicsMathGeometry(`\xrightarrow{long label}`, size, false)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, op := range wide.ops {
		if len(op.points) == 2 && op.points[1].X-op.points[0].X > size*2 {
			found = true
		}
	}
	if !found {
		t.Fatal("labeled arrow did not stretch to annotation width")
	}
}
func TestBasicsMathNestedColorsBackgroundVariantsAndMultiscripts(t *testing.T) {
	const size = float32(28)
	b, err := basicsMathGeometry(`\color{red}{a+\color{blue}{b}}`, size, false)
	if err != nil {
		t.Fatal(err)
	}
	red, blue := 0, 0
	for _, op := range b.ops {
		if op.color.R > 200 && op.color.G < 50 {
			red++
		}
		if op.color.B > 200 && op.color.R < 50 {
			blue++
		}
	}
	if red < 2 || blue < 1 {
		t.Fatalf("parent color overwrote child: red=%d blue=%d", red, blue)
	}
	img := basicsPaintMath(b).Image()
	rpx, bpx := 0, 0
	for y := 0; y < 100; y++ {
		for x := 0; x < 200; x++ {
			p := img.RGBAAt(x, y)
			if p.R > 180 && p.G < 70 && p.B < 70 {
				rpx++
			}
			if p.B > 180 && p.R < 70 && p.G < 70 {
				bpx++
			}
		}
	}
	if rpx < 15 || bpx < 10 {
		t.Fatalf("nested colors did not paint red/blue glyphs: %d/%d", rpx, bpx)
	}
	bb, err := basicsMathGeometry(`\mathbb{R}`, size, false)
	if err != nil {
		t.Fatal(err)
	}
	normal, err := basicsMathGeometry(`R`, size, false)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(basicsPaintMath(bb).Image().Pix, basicsPaintMath(normal).Image().Pix) {
		t.Fatal("blackboard variant paints ordinary R")
	}
	node := &basicsMathNode{tag: "math", attr: map[string]string{"mathbackground": "hsl(120 100% 50% / .5)"}, children: []*basicsMathNode{{tag: "mi", text: "x"}}}
	bg, err := basicsMathLayout(node, basicsMathStyle{size: size}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(bg.ops) < 2 || bg.ops[0].rect.W <= 0 || bg.ops[0].color.G != 255 {
		t.Fatal("MathML background missing")
	}
	multi := &basicsMathNode{tag: "mmultiscripts", children: []*basicsMathNode{{tag: "mi", text: "T"}, {tag: "mi", text: "i"}, {tag: "none"}, {tag: "mprescripts"}, {tag: "none"}, {tag: "mn", text: "2"}}}
	scripts, err := basicsMathLayout(multi, basicsMathStyle{size: size}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(scripts.ops) != 3 || scripts.ops[0].x >= scripts.ops[1].x || scripts.ops[2].x <= scripts.ops[1].x {
		t.Fatalf("pre/post scripts misplaced: %+v", scripts)
	}
	if bytes.Equal(basicsPaintMath(scripts).Image().Pix, basicsPaintMath(normal).Image().Pix) {
		t.Fatal("multiscripts did not paint")
	}
	rounded := &basicsMathNode{tag: "menclose", attr: map[string]string{"notation": "roundedbox"}, children: []*basicsMathNode{{tag: "mi", text: "x"}}}
	enclosure, err := basicsMathLayout(rounded, basicsMathStyle{size: size}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if enclosure.ops[len(enclosure.ops)-1].radius <= 0 {
		t.Fatal("rounded enclosure remains square")
	}
	for source, want := range map[string]ui.Color{"rgb(18,52,86)": ui.RGB(18, 52, 86), "rgba(100% 0% 0% / 50%)": ui.RGBA(255, 0, 0, .5), "hsl(120deg 100% 50%)": ui.RGB(0, 255, 0)} {
		if got := basicsColor(source, ui.Color{}); got != want {
			t.Fatalf("CSS color %s=%+v expected %+v", source, got, want)
		}
	}
	if _, err := basicsMathGeometry(`\unsupportedMath{a}`, size, false); err == nil || !strings.Contains(err.Error(), "Undefined control") {
		t.Fatal("malformed TeX lost explicit error")
	}
}
