package genui

import (
	"github.com/egoist/mygo/ui"
	"math"
	"strings"
)

func basicsMathVariant(text, variant string) string {
	var upper, lower, digit rune
	exceptions := map[rune]rune{}
	switch variant {
	case "double-struck":
		upper, lower, digit = 0x1D538, 0x1D552, 0x1D7D8
		exceptions = map[rune]rune{'C': 'ℂ', 'H': 'ℍ', 'N': 'ℕ', 'P': 'ℙ', 'Q': 'ℚ', 'R': 'ℝ', 'Z': 'ℤ'}
	case "script":
		upper, lower = 0x1D49C, 0x1D4B6
		exceptions = map[rune]rune{'B': 'ℬ', 'E': 'ℰ', 'F': 'ℱ', 'H': 'ℋ', 'I': 'ℐ', 'L': 'ℒ', 'M': 'ℳ', 'R': 'ℛ', 'e': 'ℯ', 'g': 'ℊ', 'o': 'ℴ'}
	case "fraktur":
		upper, lower = 0x1D504, 0x1D51E
		exceptions = map[rune]rune{'C': 'ℭ', 'H': 'ℌ', 'I': 'ℑ', 'R': 'ℜ', 'Z': 'ℨ'}
	case "bold-script":
		upper, lower = 0x1D4D0, 0x1D4EA
	case "bold-fraktur":
		upper, lower = 0x1D56C, 0x1D586
	default:
		return text
	}
	return strings.Map(func(r rune) rune {
		if x, ok := exceptions[r]; ok {
			return x
		}
		if r >= 'A' && r <= 'Z' && upper != 0 {
			return upper + r - 'A'
		}
		if r >= 'a' && r <= 'z' && lower != 0 {
			return lower + r - 'a'
		}
		if r >= '0' && r <= '9' && digit != 0 {
			return digit + r - '0'
		}
		return r
	}, text)
}
func basicsMathHorizontal(text string, width, size float32) (basicsMathBox, bool) {
	b := basicsMathBox{w: width}
	stroke := max(1, size*.045)
	add := func(points ...ui.Point) { b.line(points, stroke) }
	switch text {
	case "¯", "‾", "_", "⎯":
		b.h = stroke
		add(ui.Point{}, ui.Point{X: width})
	case "^", "ˆ", "⌢":
		b.h = size * .22
		add(ui.Point{}, ui.Point{X: width / 2, Y: -b.h}, ui.Point{X: width})
	case "ˇ", "∨":
		b.h = size * .22
		add(ui.Point{Y: -b.h}, ui.Point{X: width / 2}, ui.Point{X: width, Y: -b.h})
	case "~", "˜", "∼":
		b.h, b.d = size*.12, size*.05
		points := make([]ui.Point, 25)
		for i := range points {
			t := float32(i) / 24
			points[i] = ui.Point{X: width * t, Y: -size*.04 - size*.08*float32(math.Sin(2*math.Pi*float64(t)))}
		}
		add(points...)
	case "→", "⟶", "←", "⟵", "↔", "⟷", "⇒", "⟹", "⇐", "⟸", "⇔", "⟺":
		b.h, b.d = size*.22, size*.1
		tip := min(size*.22, width*.25)
		double := strings.ContainsAny(text, "⇒⟹⇐⟸⇔⟺")
		if double {
			add(ui.Point{Y: -size * .04}, ui.Point{X: width, Y: -size * .04})
			add(ui.Point{Y: size * .04}, ui.Point{X: width, Y: size * .04})
		} else {
			add(ui.Point{}, ui.Point{X: width})
		}
		if strings.ContainsAny(text, "→⟶↔⟷⇒⟹⇔⟺") {
			add(ui.Point{X: width - tip, Y: -size * .16}, ui.Point{X: width}, ui.Point{X: width - tip, Y: size * .16})
		}
		if strings.ContainsAny(text, "←⟵↔⟷⇐⟸⇔⟺") {
			add(ui.Point{X: tip, Y: -size * .16}, ui.Point{}, ui.Point{X: tip, Y: size * .16})
		}
	default:
		return b, false
	}
	return b, true
}
func basicsMathStretch(box basicsMathBox, width float32) basicsMathBox {
	if box.w <= 0 {
		return box
	}
	scale := width / box.w
	box.w = width
	for i := range box.ops {
		op := &box.ops[i]
		op.x *= scale
		if op.text != nil {
			if op.scaleX == 0 {
				op.scaleX = 1
			}
			op.scaleX *= scale
		}
		if len(op.points) > 0 {
			points := append([]ui.Point(nil), op.points...)
			for j := range points {
				points[j].X *= scale
			}
			op.points = points
		}
	}
	return box
}
func basicsMathAccent(n *basicsMathNode, box basicsMathBox, width, size float32) basicsMathBox {
	if n.tag != "mo" || n.attr["stretchy"] == "false" {
		return box
	}
	if b, ok := basicsMathHorizontal(n.text, width, size); ok {
		return b
	}
	if n.attr["stretchy"] == "true" {
		return basicsMathStretch(box, width)
	}
	return box
}
func basicsMathMultiscripts(n *basicsMathNode, st basicsMathStyle, depth int) (basicsMathBox, error) {
	if len(n.children) == 0 {
		return basicsMathBox{}, nil
	}
	base, err := basicsMathLayout(n.children[0], st, depth+1)
	if err != nil {
		return base, err
	}
	script := st
	script.size *= .72
	script.display = false
	type pair struct{ sub, sup basicsMathBox }
	var pre, post []pair
	before := false
	for i := 1; i < len(n.children); {
		if n.children[i].tag == "mprescripts" {
			before = true
			i++
			continue
		}
		p := pair{}
		p.sub, err = basicsMathLayout(n.children[i], script, depth+1)
		if err != nil {
			return base, err
		}
		i++
		if i < len(n.children) && n.children[i].tag != "mprescripts" {
			p.sup, err = basicsMathLayout(n.children[i], script, depth+1)
			if err != nil {
				return base, err
			}
			i++
		}
		if before {
			pre = append(pre, p)
		} else {
			post = append(post, p)
		}
	}
	b := basicsMathBox{}
	add := func(p pair) {
		w := max(p.sub.w, p.sup.w)
		x := b.w
		if p.sup.w > 0 {
			b.add(p.sup, x, -max(st.size*.52, base.h*.6))
		}
		if p.sub.w > 0 {
			b.add(p.sub, x, max(st.size*.28, base.d*.8+p.sub.h*.3))
		}
		b.w = max(b.w, x+w+st.size*.04)
	}
	for _, p := range pre {
		add(p)
	}
	b.add(base, b.w, 0)
	for _, p := range post {
		add(p)
	}
	return b, nil
}
