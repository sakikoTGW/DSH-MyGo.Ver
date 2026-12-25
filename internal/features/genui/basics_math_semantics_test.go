package genui

import (
	"bytes"
	"math"
	"strings"
	"testing"
)

func basicsMathFind(n *basicsMathNode, tag string) *basicsMathNode {
	if n.tag == tag {
		return n
	}
	for _, child := range n.children {
		if found := basicsMathFind(child, tag); found != nil {
			return found
		}
	}
	return nil
}
func basicsMathClone(n *basicsMathNode) *basicsMathNode {
	copy := &basicsMathNode{tag: n.tag, text: n.text, attr: map[string]string{}}
	for key, value := range n.attr {
		copy.attr[key] = value
	}
	for _, child := range n.children {
		copy.children = append(copy.children, basicsMathClone(child))
	}
	return copy
}
func basicsMathFixture(t *testing.T, source, tag string) *basicsMathNode {
	t.Helper()
	n, err := basicsMathParse(source, false)
	if err != nil {
		t.Fatal(err)
	}
	found := basicsMathFind(n, tag)
	if found == nil {
		t.Fatalf("KaTeX %q did not emit %s", source, tag)
	}
	return found
}
func basicsMathLayoutFixture(t *testing.T, n *basicsMathNode, size float32) basicsMathBox {
	t.Helper()
	b, err := basicsMathLayout(n, basicsMathStyle{size: size}, 0)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestBasicsMathKaTeXAlignedPreservesAlternatingColumnGaps(t *testing.T) {
	const size = float32(28)
	table := basicsMathFixture(t, `\begin{aligned}a&=b & c&=d & e&=f\\g&=h & i&=j & k&=l\end{aligned}`, "mtable")
	if table.attr["columnspacing"] != "0em 1em 0em 1em 0em" {
		t.Fatalf("upstream spacing changed: %q", table.attr["columnspacing"])
	}
	actual := basicsMathLayoutFixture(t, table, size)
	negative := basicsMathClone(table)
	negative.attr["columnspacing"] = "0em"
	flat := basicsMathLayoutFixture(t, negative, size)
	if math.Abs(float64(actual.w-flat.w-2*size)) > .01 {
		t.Fatalf("equation group gaps ignored: actual=%g no-group-gap=%g", actual.w, flat.w)
	}
	if bytes.Equal(basicsPaintMath(actual).Image().Pix, basicsPaintMath(flat).Image().Pix) {
		t.Fatal("column gap list did not move native glyph pixels")
	}
}

func TestBasicsMathKaTeXArrayPaintsSolidAndDashedRules(t *testing.T) {
	const size = float32(28)
	source := `\begin{array}{|c:c||r|}\hline a&b&c\\\hdashline d&e&f\\\hline\end{array}`
	table := basicsMathFixture(t, source, "mtable")
	if table.attr["columnlines"] != "dashed solid" || table.attr["rowlines"] != "dashed" {
		t.Fatalf("upstream rule evidence changed: %+v", table.attr)
	}
	actual := basicsMathLayoutFixture(t, table, size)
	negative := basicsMathClone(table)
	delete(negative.attr, "columnlines")
	delete(negative.attr, "rowlines")
	clear := basicsMathLayoutFixture(t, negative, size)
	paint, none := basicsPaintMath(actual).Image(), basicsPaintMath(clear).Image()
	if bytes.Equal(paint.Pix, none.Pix) {
		t.Fatal("MathML table rules have no native pixels")
	}
	solid, dashed, rows := false, false, false
	for _, op := range actual.ops {
		if len(op.points) != 2 {
			continue
		}
		a, b := op.points[0], op.points[1]
		if a.X == b.X {
			x := int(math.Round(float64(op.x + a.X)))
			y0, y1 := int(actual.h+op.y+a.Y), int(actual.h+op.y+b.Y)
			if y1-y0 > int(size) {
				if basicsInkRows(paint, x-1, x+2, max(1, y0), y1) >= (y1-y0)*4/5 {
					solid = true
				}
			} else if y1 > y0 && basicsInkRows(paint, x-1, x+2, y0, y1) > 0 {
				dashed = true
			}
		} else if a.Y == b.Y && b.X > a.X {
			y := int(math.Round(float64(actual.h + op.y + a.Y)))
			if basicsInkRows(paint, int(op.x+a.X), int(op.x+b.X)+1, y-1, y+2) > 0 {
				rows = true
			}
		}
	}
	if !solid || !dashed || !rows {
		t.Fatalf("missing solid column / dashed column / row rule pixels: %v/%v/%v", solid, dashed, rows)
	}
	// The surrounding frame is emitted as menclose by KaTeX, not mtable.frame.
	frame := basicsMathFixture(t, source, "menclose")
	if frame.attr["notation"] != "top bottom left right" {
		t.Fatalf("upstream array frame changed: %+v", frame.attr)
	}
	framed := basicsMathLayoutFixture(t, frame, size)
	image := basicsPaintMath(framed).Image()
	if basicsInkRows(image, 2, int(framed.w)-2, 0, 2) < int(framed.w)*3/4 || basicsInkRows(image, 2, int(framed.w)-2, int(framed.h+framed.d)-2, int(framed.h+framed.d)+1) < int(framed.w)*3/4 {
		t.Fatal("array exterior frame missing native top/bottom ink")
	}
}

func TestBasicsMathTableRowGapListsAndFrameAttributes(t *testing.T) {
	const size = float32(28)
	// Use a real KaTeX table shape, then exercise the supported MathML list
	// contract directly: this KaTeX version emits only one rowspacing token.
	table := basicsMathClone(basicsMathFixture(t, `\begin{matrix}a&b\\c&d\\e&f\end{matrix}`, "mtable"))
	table.attr["rowspacing"] = "0.1em 0.8em"
	actual := basicsMathLayoutFixture(t, table, size)
	flatNode := basicsMathClone(table)
	flatNode.attr["rowspacing"] = "0.1em"
	flat := basicsMathLayoutFixture(t, flatNode, size)
	if math.Abs(float64(actual.h+actual.d-flat.h-flat.d-.7*size)) > .01 {
		t.Fatal("row gap list repeated the first token")
	}
	if bytes.Equal(basicsPaintMath(actual).Image().Pix, basicsPaintMath(flat).Image().Pix) {
		t.Fatal("row gap list did not move native glyph pixels")
	}
	for _, style := range []string{"solid", "dashed"} {
		frameNode := basicsMathClone(table)
		frameNode.attr["frame"] = style
		frameNode.attr["framespacing"] = "0.4em 0.25em"
		framed := basicsMathLayoutFixture(t, frameNode, size)
		if math.Abs(float64(framed.w-actual.w-.8*size)) > .01 || math.Abs(float64(framed.h+framed.d-actual.h-actual.d-.5*size)) > .01 {
			t.Fatalf("%s frame spacing ignored", style)
		}
		if bytes.Equal(basicsPaintMath(framed).Image().Pix, basicsPaintMath(actual).Image().Pix) {
			t.Fatalf("%s frame did not paint", style)
		}
	}
}

func TestBasicsMathKaTeXPhaseAndActuarialPaintEnclosures(t *testing.T) {
	const size = float32(28)
	for _, tc := range []struct{ source, notation string }{{`\phase{x+y}`, "phasorangle"}, {`\angl{x+y}`, "actuarial"}} {
		n := basicsMathFixture(t, tc.source, "menclose")
		if n.attr["notation"] != tc.notation {
			t.Fatalf("KaTeX notation changed: %+v", n.attr)
		}
		actual := basicsMathLayoutFixture(t, n, size)
		paint := basicsPaintMath(actual).Image()
		plain := basicsMathClone(n)
		plain.attr["notation"] = ""
		if bytes.Equal(paint.Pix, basicsPaintMath(basicsMathLayoutFixture(t, plain, size)).Image().Pix) {
			t.Fatalf("%s enclosure absent", tc.notation)
		}
		line := actual.ops[len(actual.ops)-1]
		if len(line.points) != 3 {
			t.Fatalf("%s has no cornered native path", tc.notation)
		}
		if tc.notation == "phasorangle" {
			if basicsInkRows(paint, 0, int(math.Ceil(float64(size*.45))), 1, int(actual.h+actual.d)) < 15 {
				t.Fatal("phasor left wedge missing")
			}
		} else {
			if basicsInkRows(paint, 2, int(actual.w)-2, 0, 2) < int(actual.w)*3/4 || basicsInkRows(paint, int(actual.w)-2, int(actual.w)+1, 1, int(actual.h+actual.d)) < int(actual.h+actual.d)/2 {
				t.Fatal("actuarial top/right enclosure missing")
			}
		}
	}
}

func TestBasicsMathFencedMatchesKaTeXSeparatorsAndEmptyFences(t *testing.T) {
	const size = float32(28)
	row := basicsMathFixture(t, `\left(\frac{a}{b},\frac{c}{d};e\right)`, "mrow")
	if len(row.children) != 7 {
		t.Fatalf("KaTeX fence fixture changed: %d children", len(row.children))
	}
	compact := &basicsMathNode{tag: "mfenced", attr: map[string]string{"separators": ", ;"}, children: []*basicsMathNode{row.children[1], row.children[3], row.children[5]}}
	actual, expanded := basicsMathLayoutFixture(t, compact, size), basicsMathLayoutFixture(t, row, size)
	if !bytes.Equal(basicsPaintMath(actual).Image().Pix, basicsPaintMath(expanded).Image().Pix) {
		t.Fatal("mfenced omitted separators or failed to stretch like actual KaTeX mrow")
	}
	// An explicit empty value removes fences/separators; absence selects defaults.
	empty := &basicsMathNode{tag: "mfenced", attr: map[string]string{"open": "", "close": "", "separators": ""}, children: compact.children}
	plain := &basicsMathNode{tag: "mrow", children: compact.children}
	if !bytes.Equal(basicsPaintMath(basicsMathLayoutFixture(t, empty, size)).Image().Pix, basicsPaintMath(basicsMathLayoutFixture(t, plain, size)).Image().Pix) {
		t.Fatal("explicit empty mfenced attributes became default punctuation")
	}
}

func TestBasicsMathKaTeXFencesKeepExplicitSeparators(t *testing.T) {
	const size = float32(28)
	n, err := basicsMathParse(`\left(\frac{a}{b},\frac{c}{d};e\right)`, false)
	if err != nil {
		t.Fatal(err)
	}
	negative := basicsMathClone(n)
	separators := 0
	var remove func(*basicsMathNode)
	remove = func(node *basicsMathNode) {
		var keep []*basicsMathNode
		for _, child := range node.children {
			if child.tag == "mo" && child.attr["separator"] == "true" {
				separators++
				continue
			}
			remove(child)
			keep = append(keep, child)
		}
		node.children = keep
	}
	remove(negative)
	if separators != 2 || basicsMathFind(n, "mfenced") != nil {
		t.Fatalf("KaTeX fence representation changed; separators=%d", separators)
	}
	actual, flat := basicsMathLayoutFixture(t, n, size), basicsMathLayoutFixture(t, negative, size)
	if actual.w <= flat.w || bytes.Equal(basicsPaintMath(actual).Image().Pix, basicsPaintMath(flat).Image().Pix) {
		t.Fatal("explicit comma/semicolon separators missing native geometry")
	}
	// Unsupported TeX never masquerades as successful MathML support.
	if _, err := basicsMathParse(`\enclose{longdiv}{x}`, false); err == nil || !strings.Contains(err.Error(), "Undefined control") {
		t.Fatal("unrecognized enclosure TeX silently accepted")
	}
}
