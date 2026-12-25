package genui

import (
	_ "embed"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
)

//go:embed basics_icons.json
var basicsIconJSON []byte

//go:embed basics_icons.LICENSE
var basicsIconLicense string

type basicsIconShape struct {
	Tag   string         `json:"tag"`
	Attrs map[string]any `json:"attrs"`
}
type basicsIconData struct {
	ViewBox string            `json:"viewBox"`
	Attrs   map[string]any    `json:"attrs"`
	Shapes  []basicsIconShape `json:"shapes"`
}

var basicsIconOnce sync.Once
var basicsIconDataByName map[string]basicsIconData
var basicsIconCache sync.Map

func basicsIconSVG(name string) *ui.SVG {
	if cached, ok := basicsIconCache.Load(name); ok {
		return cached.(*ui.SVG)
	}
	basicsIconOnce.Do(func() {
		if err := json.Unmarshal(basicsIconJSON, &basicsIconDataByName); err != nil {
			panic(err)
		}
	})
	data, ok := basicsIconDataByName[name]
	if !ok {
		return nil
	}
	var b strings.Builder
	b.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="`)
	b.WriteString(data.ViewBox)
	b.WriteByte('"')
	writeAttrs := func(attrs map[string]any) {
		keys := make([]string, 0, len(attrs))
		for key := range attrs {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			n := map[string]string{"fillRule": "fill-rule", "clipRule": "clip-rule", "strokeWidth": "stroke-width", "strokeLinecap": "stroke-linecap", "strokeLinejoin": "stroke-linejoin"}[key]
			if n == "" {
				n = key
			}
			b.WriteByte(' ')
			b.WriteString(n)
			b.WriteString(`="`)
			_ = xml.EscapeText(&b, []byte(fmt.Sprint(attrs[key])))
			b.WriteByte('"')
		}
	}
	writeAttrs(data.Attrs)
	b.WriteByte('>')
	for _, shape := range data.Shapes {
		b.WriteByte('<')
		b.WriteString(shape.Tag)
		writeAttrs(shape.Attrs)
		b.WriteString("/>")
	}
	b.WriteString("</svg>")
	icon, err := ui.ParseSVG([]byte(b.String()))
	if err != nil {
		return nil
	}
	actual, _ := basicsIconCache.LoadOrStore(name, icon)
	return actual.(*ui.SVG)
}
func basicsIconSize(node Node) float32 {
	n, ok := node.Number("size")
	if !ok {
		return 20
	}
	best := float64(20)
	for _, candidate := range []float64{16, 20, 24, 32} {
		if abs := candidate - n; abs*abs < (best-n)*(best-n) {
			best = candidate
		}
	}
	return float32(best)
}
func basicsGlyph(c *ui.Context, name string, size float32, color ui.Color) ui.Element {
	icon := basicsIconSVG(name)
	if icon == nil {
		icon = basicsIconSVG("Question")
	}
	if icon == nil {
		icon = basicsIconSVG("InfoCircle")
	}
	return ui.Box(c).Size(size, size).Draw(func(p *ui.Painter, r ui.Rect) {
		if icon != nil {
			p.SVG(icon, r, 0, color)
		}
	})
}
