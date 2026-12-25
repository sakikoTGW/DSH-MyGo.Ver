package genui

import (
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
)

// KaTeX compiles TeX to its official MathML. MyGo then shapes the math glyphs
// and paints fraction bars, roots and accents, without an HTML surface.
// Compilation and shaped geometry are cached independently of theme colors.
type basicsMathNode struct {
	tag      string
	attr     map[string]string
	text     string
	children []*basicsMathNode
}
type basicsMathKey struct {
	source  string
	display bool
}
type basicsMathLayoutKey struct {
	basicsMathKey
	size float32
}
type basicsMathResult struct {
	node *basicsMathNode
	err  error
}
type basicsMathLayoutResult struct {
	box basicsMathBox
	err error
}

var basicsMathCache = struct {
	sync.Mutex
	parsed      map[basicsMathKey]basicsMathResult
	parseOrder  []basicsMathKey
	layouts     map[basicsMathLayoutKey]basicsMathLayoutResult
	layoutOrder []basicsMathLayoutKey
}{parsed: map[basicsMathKey]basicsMathResult{}, layouts: map[basicsMathLayoutKey]basicsMathLayoutResult{}}

func basicsMathParse(source string, display bool) (*basicsMathNode, error) {
	key := basicsMathKey{source, display}
	basicsMathCache.Lock()
	defer basicsMathCache.Unlock()
	if result, ok := basicsMathCache.parsed[key]; ok {
		return result.node, result.err
	}
	var result basicsMathResult
	markup, err := basicsMathMarkup(source, display)
	if err != nil {
		result.err = err
	} else {
		result.node, result.err = basicsMathDecode(markup)
	}
	if len(basicsMathCache.parseOrder) >= 256 {
		delete(basicsMathCache.parsed, basicsMathCache.parseOrder[0])
		basicsMathCache.parseOrder = basicsMathCache.parseOrder[1:]
	}
	basicsMathCache.parsed[key] = result
	basicsMathCache.parseOrder = append(basicsMathCache.parseOrder, key)
	return result.node, result.err
}
func basicsMathDecode(source string) (*basicsMathNode, error) {
	d := xml.NewDecoder(strings.NewReader(source))
	d.Entity = map[string]string{"nbsp": "\u00a0"}
	root := &basicsMathNode{tag: "root"}
	stack := []*basicsMathNode{root}
	for {
		token, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch token := token.(type) {
		case xml.StartElement:
			n := &basicsMathNode{tag: token.Name.Local, attr: map[string]string{}}
			for _, a := range token.Attr {
				n.attr[a.Name.Local] = a.Value
			}
			parent := stack[len(stack)-1]
			parent.children = append(parent.children, n)
			stack = append(stack, n)
		case xml.EndElement:
			if len(stack) > 1 {
				stack = stack[:len(stack)-1]
			}
		case xml.CharData:
			stack[len(stack)-1].text += string(token)
		}
	}
	var find func(*basicsMathNode) *basicsMathNode
	find = func(n *basicsMathNode) *basicsMathNode {
		if n.tag == "math" {
			return n
		}
		for _, child := range n.children {
			if found := find(child); found != nil {
				return found
			}
		}
		return nil
	}
	if n := find(root); n != nil {
		return n, nil
	}
	return nil, fmt.Errorf("KaTeX produced no MathML")
}

type basicsMathOp struct {
	text   *ui.TextLayout
	x, y   float32
	points []ui.Point
	stroke float32
	color  ui.Color
	scaleX float32
	rect   ui.Rect
	radius float32
}
type basicsMathBox struct {
	w, h, d float32
	ops     []basicsMathOp
}

func (b *basicsMathBox) add(child basicsMathBox, x, y float32) {
	b.w = max(b.w, x+child.w)
	b.h = max(b.h, child.h-y)
	b.d = max(b.d, child.d+y)
	for _, op := range child.ops {
		op.x += x
		op.y += y
		b.ops = append(b.ops, op)
	}
}
func (b *basicsMathBox) line(points []ui.Point, stroke float32) {
	b.ops = append(b.ops, basicsMathOp{points: points, stroke: stroke})
}
func (b basicsMathBox) draw(p *ui.Painter, r ui.Rect, color ui.Color) {
	for _, op := range b.ops {
		ink := color
		if op.color.A > 0 {
			ink = op.color
		}
		x, y := r.X+op.x, r.Y+b.h+op.y
		if op.rect.W > 0 {
			rr := op.rect
			rr.X += x
			rr.Y += y
			if op.stroke > 0 {
				p.Stroke(rr, ink, op.radius, op.stroke)
			} else {
				p.Fill(rr, ink, op.radius)
			}
			continue
		}
		if op.text != nil {
			if op.scaleX > 0 && op.scaleX != 1 {
				p.Transform(ui.Scaling(op.scaleX, 1), x, y, func() { p.TextLayout(op.text, x, y, ink) })
			} else {
				p.TextLayout(op.text, x, y, ink)
			}
			continue
		}
		path := new(ui.Path)
		for i, point := range op.points {
			if i == 0 {
				path.MoveTo(x+point.X, y+point.Y)
			} else {
				path.LineTo(x+point.X, y+point.Y)
			}
		}
		p.StrokePath(path, op.stroke, ink)
	}
}

type basicsMathStyle struct {
	size    float32
	variant string
	display bool
	color   ui.Color
}

func basicsMathGlyph(text, tag string, st basicsMathStyle) basicsMathBox {
	text = basicsMathVariant(text, st.variant)
	span := ui.Span{Text: text, Font: "Cambria Math", Size: st.size}
	variant := st.variant
	if strings.Contains(variant, "bold") {
		span.Weight = 700
	}
	span.Italic = strings.Contains(variant, "italic") || (tag == "mi" && variant == "" && len([]rune(text)) == 1)
	if variant == "monospace" {
		span.Font = "Consolas"
	}
	if strings.Contains(variant, "sans-serif") {
		span.Font = "Segoe UI"
	}
	layout := ui.ShapeRichText([]ui.Span{span}, ui.Font{Family: span.Font, Size: st.size}, 0)
	w, h := layout.Size()
	baseline := st.size * .8
	if lines := layout.Lines(); len(lines) > 0 {
		baseline = lines[0].Baseline
	}
	return basicsMathBox{w: w, h: baseline, d: max(0, h-baseline), ops: []basicsMathOp{{text: layout, y: -baseline}}}
}
func basicsMathLength(value string, size, fallback float32) float32 {
	value = strings.TrimSpace(value)
	if value == "" {
		return fallback
	}
	factor := float32(1)
	switch {
	case strings.HasSuffix(value, "em"):
		factor = size
		value = strings.TrimSuffix(value, "em")
	case strings.HasSuffix(value, "ex"):
		factor = size * .5
		value = strings.TrimSuffix(value, "ex")
	case strings.HasSuffix(value, "px"):
		value = strings.TrimSuffix(value, "px")
	case strings.HasSuffix(value, "pt"):
		factor = 96.0 / 72
		value = strings.TrimSuffix(value, "pt")
	case strings.HasSuffix(value, "%"):
		factor = size / 100
		value = strings.TrimSuffix(value, "%")
	}
	v, err := strconv.ParseFloat(value, 32)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return fallback
	}
	return float32(v) * factor
}
func basicsMathGeometry(source string, size float32, display bool) (basicsMathBox, error) {
	key := basicsMathLayoutKey{basicsMathKey{source, display}, size}
	basicsMathCache.Lock()
	cached, ok := basicsMathCache.layouts[key]
	basicsMathCache.Unlock()
	if ok {
		return cached.box, cached.err
	}
	n, err := basicsMathParse(source, display)
	var b basicsMathBox
	if err == nil {
		b, err = basicsMathLayout(n, basicsMathStyle{size: size, display: display}, 0)
	}
	basicsMathCache.Lock()
	defer basicsMathCache.Unlock()
	if len(basicsMathCache.layoutOrder) >= 512 {
		delete(basicsMathCache.layouts, basicsMathCache.layoutOrder[0])
		basicsMathCache.layoutOrder = basicsMathCache.layoutOrder[1:]
	}
	basicsMathCache.layouts[key] = basicsMathLayoutResult{b, err}
	basicsMathCache.layoutOrder = append(basicsMathCache.layoutOrder, key)
	return b, err
}

func basicsMathLayout(n *basicsMathNode, st basicsMathStyle, depth int) (basicsMathBox, error) {
	if depth > 64 {
		return basicsMathBox{}, fmt.Errorf("MathML nesting exceeds 64")
	}
	if color := n.attr["mathcolor"]; color != "" {
		st.color = basicsColor(color, st.color)
	}
	if variant := n.attr["mathvariant"]; variant != "" {
		st.variant = variant
	}
	if size := n.attr["mathsize"]; size != "" {
		st.size = basicsMathLength(size, st.size, st.size)
	}
	if level, err := strconv.Atoi(n.attr["scriptlevel"]); err == nil && level > 0 {
		st.size *= float32(math.Pow(.72, float64(min(level, 4))))
	}
	if display := n.attr["displaystyle"]; display != "" {
		st.display = display == "true"
	}
	s := st.size
	child := func(index int, style basicsMathStyle) (basicsMathBox, error) {
		if index >= len(n.children) {
			return basicsMathBox{}, nil
		}
		return basicsMathLayout(n.children[index], style, depth+1)
	}
	row := func() (basicsMathBox, error) {
		var b basicsMathBox
		boxes := make([]basicsMathBox, 0, len(n.children))
		var height, descent float32
		for _, n := range n.children {
			c, err := basicsMathLayout(n, st, depth+1)
			if err != nil {
				return b, err
			}
			boxes = append(boxes, c)
			height = max(height, c.h)
			descent = max(descent, c.d)
		}
		for i, c := range boxes {
			child := n.children[i]
			if child.tag == "mo" && child.attr["stretchy"] != "false" && height+descent > s*1.4 {
				if stretched, ok := basicsMathDelimiter(child.text, height, descent, s); ok {
					c = stretched
				}
			}
			b.add(c, b.w, 0)
		}
		return b, nil
	}
	script := st
	script.size = max(5, s*.72)
	script.display = false
	var b basicsMathBox
	switch n.tag {
	case "math", "mrow", "semantics", "mstyle", "mtd", "mtr":
		var err error
		b, err = row()
		if err != nil {
			return b, err
		}
	case "annotation", "annotation-xml", "maligngroup", "malignmark", "none", "mprescripts":
		return b, nil
	case "mi", "mn", "mo", "mtext", "ms":
		text := n.text
		if n.tag == "ms" {
			text = "“" + text + "”"
		}
		glyphStyle := st
		if n.tag == "mo" {
			large := n.attr["largeop"] == "true" || (n.attr["largeop"] != "false" && strings.ContainsAny(text, "∑∏∐∫∮∬∭⋂⋃⋀⋁⨀⨁⨂"))
			if large && st.display {
				glyphStyle.size *= 1.45
			}
			minSize := basicsMathLength(n.attr["minsize"], s, 0)
			maxSize := basicsMathLength(n.attr["maxsize"], s, 0)
			if minSize > 0 {
				glyphStyle.size = max(glyphStyle.size, minSize)
			}
			if maxSize > 0 {
				glyphStyle.size = min(glyphStyle.size, maxSize)
			}
		}
		b = basicsMathGlyph(text, n.tag, glyphStyle)
		if n.tag == "mo" && text != "" {
			gap := float32(0)
			if strings.ContainsAny(text, "=+−×÷≠≤≥∈∉≈≡→↔∝±∓") {
				gap = s * .14
			}
			if gap > 0 {
				c := b
				b = basicsMathBox{}
				b.add(c, gap, 0)
				b.w += gap
			}
		}
	case "mspace":
		b.w = basicsMathLength(n.attr["width"], s, 0)
		b.h = basicsMathLength(n.attr["height"], s, 0)
		b.d = basicsMathLength(n.attr["depth"], s, 0)
	case "mfrac":
		frac := st
		if !st.display {
			frac.size *= .84
		}
		frac.display = false
		num, err := child(0, frac)
		if err != nil {
			return b, err
		}
		den, err := child(1, frac)
		if err != nil {
			return b, err
		}
		b.w = max(num.w, den.w) + .3*s
		axis := -.25 * s
		gap := .12 * s
		b.add(num, (b.w-num.w)/2, axis-gap-num.d)
		b.add(den, (b.w-den.w)/2, axis+gap+den.h)
		thickness := basicsMathLength(n.attr["linethickness"], s, max(1, s*.05))
		if thickness > 0 {
			b.line([]ui.Point{{X: 0, Y: axis}, {X: b.w, Y: axis}}, thickness)
		}
	case "msup", "msub", "msubsup":
		base, err := child(0, st)
		if err != nil {
			return b, err
		}
		b.add(base, 0, 0)
		var sub, sup basicsMathBox
		if n.tag == "msup" {
			sup, err = child(1, script)
		} else {
			sub, err = child(1, script)
		}
		if err != nil {
			return b, err
		}
		if n.tag == "msubsup" {
			sup, err = child(2, script)
			if err != nil {
				return b, err
			}
		}
		x := base.w + .04*s
		if sup.w > 0 {
			b.add(sup, x, -max(s*.52, base.h*.6))
		}
		if sub.w > 0 {
			b.add(sub, x, max(s*.28, base.d*.8+sub.h*.3))
		}
	case "msqrt", "mroot":
		var body, root basicsMathBox
		var err error
		if n.tag == "msqrt" {
			body, err = row()
		} else {
			body, err = child(0, st)
			root, _ = child(1, script)
		}
		if err != nil {
			return b, err
		}
		left := s * .62
		top := -body.h - .08*s
		b.add(body, left+.08*s, 0)
		b.h = max(b.h, -top+.04*s)
		b.line([]ui.Point{{X: .04 * s, Y: -.14 * s}, {X: .18 * s, Y: -.26 * s}, {X: .32 * s, Y: body.d * .75}, {X: .56 * s, Y: top}, {X: b.w + .04*s, Y: top}}, max(1, s*.055))
		b.w += .06 * s
		if root.w > 0 {
			b.add(root, 0, top+s*.15)
		}
	case "mover", "munder", "munderover":
		base, err := child(0, st)
		if err != nil {
			return b, err
		}
		var under, over basicsMathBox
		accent := n.attr["accent"] == "true" || n.attr["accentunder"] == "true"
		style := script
		if accent {
			style = st
		}
		if n.tag == "mover" {
			over, err = child(1, style)
		} else {
			under, err = child(1, style)
		}
		if err != nil {
			return b, err
		}
		if n.tag == "munderover" {
			over, err = child(2, style)
			if err != nil {
				return b, err
			}
		}
		if len(n.children) > 1 {
			if n.tag == "mover" {
				over = basicsMathAccent(n.children[1], over, max(base.w, over.w), s)
			} else {
				under = basicsMathAccent(n.children[1], under, max(base.w, under.w), s)
			}
		}
		if n.tag == "munderover" && len(n.children) > 2 {
			over = basicsMathAccent(n.children[2], over, max(base.w, over.w), s)
		}
		if len(n.children) > 0 && n.children[0].tag == "mo" && n.children[0].attr["stretchy"] == "true" {
			base = basicsMathAccent(n.children[0], base, max(base.w, max(under.w, over.w)+.3*s), s)
		}
		b.w = max(base.w, max(under.w, over.w))
		b.add(base, (b.w-base.w)/2, 0)
		if over.w > 0 {
			b.add(over, (b.w-over.w)/2, -base.h-.08*s-over.d)
		}
		if under.w > 0 {
			b.add(under, (b.w-under.w)/2, base.d+.08*s+under.h)
		}
	case "mmultiscripts":
		var err error
		b, err = basicsMathMultiscripts(n, st, depth)
		if err != nil {
			return b, err
		}
	case "mtable":
		var err error
		b, err = basicsMathTable(n, st, depth)
		if err != nil {
			return b, err
		}
	case "mfenced":
		var err error
		b, err = basicsMathFenced(n, st, depth)
		if err != nil {
			return b, err
		}
	case "mpadded", "mphantom", "menclose":
		var err error
		b, err = row()
		if err != nil {
			return b, err
		}
		if n.tag == "mphantom" {
			b.ops = nil
		}
		if n.tag == "mpadded" {
			x := basicsMathLength(n.attr["lspace"], s, 0)
			y := -basicsMathLength(n.attr["voffset"], s, 0)
			if x != 0 || y != 0 {
				base := b
				b = basicsMathBox{}
				b.add(base, x, y)
			}
			if value := n.attr["width"]; value != "" {
				b.w = basicsMathLength(value, s, b.w)
			}
			if value := n.attr["height"]; value != "" {
				b.h = basicsMathLength(value, s, b.h)
			}
			if value := n.attr["depth"]; value != "" {
				b.d = basicsMathLength(value, s, b.d)
			}
		}
		if n.tag == "menclose" {
			pad := .12 * s
			leftPad := pad
			for _, notation := range strings.Fields(n.attr["notation"]) {
				if notation == "phasorangle" {
					leftPad += .45 * s
				}
			}
			base := b
			b = basicsMathBox{}
			b.add(base, leftPad, 0)
			b.w += pad
			b.h += pad
			b.d += pad
			for _, notation := range strings.Fields(n.attr["notation"]) {
				switch notation {
				case "phasorangle":
					b.line([]ui.Point{{X: leftPad * .85, Y: -b.h}, {X: 0, Y: b.d}, {X: b.w, Y: b.d}}, max(1, s*.05))
				case "actuarial":
					b.line([]ui.Point{{Y: -b.h}, {X: b.w, Y: -b.h}, {X: b.w, Y: b.d}}, max(1, s*.05))
				case "updiagonalstrike":
					b.line([]ui.Point{{X: 0, Y: b.d}, {X: b.w, Y: -b.h}}, max(1, s*.05))
				case "downdiagonalstrike":
					b.line([]ui.Point{{X: 0, Y: -b.h}, {X: b.w, Y: b.d}}, max(1, s*.05))
				case "box", "roundedbox":
					radius := float32(0)
					if notation == "roundedbox" {
						radius = .16 * s
					}
					b.ops = append(b.ops, basicsMathOp{rect: ui.Rect{Y: -b.h, W: b.w, H: b.h + b.d}, radius: radius, stroke: max(1, s*.05)})
				case "circle":
					points := make([]ui.Point, 65)
					for i := range points {
						a := 2 * math.Pi * float64(i) / 64
						points[i] = ui.Point{X: b.w/2 + b.w/2*float32(math.Cos(a)), Y: (b.d-b.h)/2 + (b.h+b.d)/2*float32(math.Sin(a))}
					}
					b.line(points, max(1, s*.05))
				case "horizontalstrike":
					b.line([]ui.Point{{Y: (b.d - b.h) / 2}, {X: b.w, Y: (b.d - b.h) / 2}}, max(1, s*.05))
				case "verticalstrike":
					b.line([]ui.Point{{X: b.w / 2, Y: -b.h}, {X: b.w / 2, Y: b.d}}, max(1, s*.05))
				case "left":
					b.line([]ui.Point{{Y: -b.h}, {Y: b.d}}, max(1, s*.05))
				case "right":
					b.line([]ui.Point{{X: b.w, Y: -b.h}, {X: b.w, Y: b.d}}, max(1, s*.05))
				case "top":
					b.line([]ui.Point{{X: 0, Y: -b.h}, {X: b.w, Y: -b.h}}, max(1, s*.05))
				case "bottom":
					b.line([]ui.Point{{X: 0, Y: b.d}, {X: b.w, Y: b.d}}, max(1, s*.05))
				}
			}
		}
	default:
		return b, fmt.Errorf("unsupported MathML element %s", n.tag)
	}
	if st.color.A > 0 {
		for i := range b.ops {
			if b.ops[i].color.A == 0 {
				b.ops[i].color = st.color
			}
		}
	}
	if color := n.attr["mathbackground"]; color != "" {
		ink := basicsColor(color, ui.Color{})
		if ink.A > 0 {
			bg := basicsMathOp{rect: ui.Rect{Y: -b.h, W: b.w, H: b.h + b.d}, color: ink}
			b.ops = append([]basicsMathOp{bg}, b.ops...)
		}
	}
	return b, nil
}
func basicsMathDelimiter(text string, h, d, size float32) (basicsMathBox, bool) {
	if !strings.Contains("()[]{}|‖⌊⌋⌈⌉⟨⟩", text) || text == "" {
		return basicsMathBox{}, false
	}
	w := size * .32
	b := basicsMathBox{w: w + .1*size, h: h, d: d}
	stroke := max(1, size*.045)
	left, right := w*.1, w*.9
	var points []ui.Point
	switch text {
	case "(", ")":
		for i := 0; i <= 24; i++ {
			t := float32(i) / 24
			x := left + (right-left)*(1-float32(math.Sin(math.Pi*float64(t))))
			if text == ")" {
				x = w - x
			}
			points = append(points, ui.Point{X: x, Y: -h + (h+d)*t})
		}
	case "[", "⌊", "⌈":
		if text != "⌊" {
			points = append(points, ui.Point{X: right, Y: -h})
		}
		points = append(points, ui.Point{X: left, Y: -h}, ui.Point{X: left, Y: d})
		if text != "⌈" {
			points = append(points, ui.Point{X: right, Y: d})
		}
	case "]", "⌋", "⌉":
		if text != "⌋" {
			points = append(points, ui.Point{X: left, Y: -h})
		}
		points = append(points, ui.Point{X: right, Y: -h}, ui.Point{X: right, Y: d})
		if text != "⌉" {
			points = append(points, ui.Point{X: left, Y: d})
		}
	case "{", "}":
		middle := (d - h) / 2
		points = []ui.Point{{X: right, Y: -h}, {X: w * .4, Y: -h + (h+d)*.05}, {X: w * .4, Y: middle - (h+d)*.1}, {X: left, Y: middle}, {X: w * .4, Y: middle + (h+d)*.1}, {X: w * .4, Y: d - (h+d)*.05}, {X: right, Y: d}}
		if text == "}" {
			for i := range points {
				points[i].X = w - points[i].X
			}
		}
	case "|", "‖":
		b.line([]ui.Point{{X: w * .4, Y: -h}, {X: w * .4, Y: d}}, stroke)
		if text == "‖" {
			b.line([]ui.Point{{X: w * .8, Y: -h}, {X: w * .8, Y: d}}, stroke)
		}
		return b, true
	case "⟨":
		points = []ui.Point{{X: right, Y: -h}, {X: left, Y: (d - h) / 2}, {X: right, Y: d}}
	case "⟩":
		points = []ui.Point{{X: left, Y: -h}, {X: right, Y: (d - h) / 2}, {X: left, Y: d}}
	default:
		return basicsMathBox{}, false
	}
	b.line(points, stroke)
	return b, true
}

func basicsMathTable(n *basicsMathNode, st basicsMathStyle, depth int) (basicsMathBox, error) {
	return basicsMathTableLayout(n, st, depth)
}
