package genui

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"golang.org/x/image/colornames"
)

type basicsScope struct {
	surface      ui.Element
	inCard       bool
	inRow        bool
	rowNarrow    bool
	inlineWeight int
}

// The query container is the GenUI surface, not the window or each nested card.
// Bounds is available after the first layout; one invalidation settles a new
// surface (including one inside a narrow pane of a wide window).
func basicsSurfaceWidth(c *ui.Context, opts Options) float32 {
	if opts.basics.surface != (ui.Element{}) {
		width := ui.Local(opts.basics.surface, "basics:query-width", func() float32 { return 0 })
		opts.basics.surface.DrawOver(func(_ *ui.Painter, r ui.Rect) {
			if math.Abs(float64(*width-r.W)) > .1 {
				*width = r.W
				c.Invalidate()
			}
		})
		if *width > 0 {
			return *width
		}
	}
	w, _ := c.Size()
	return w
}
func basicsNarrow(c *ui.Context, opts Options) bool {
	return basicsSurfaceWidth(c, opts) <= 560*opts.scale()
}

func basicsTint(c *ui.Context) float32 {
	if c.Theme().Dark {
		return .18
	}
	return .12
}
func basicsSurfaceColor(c *ui.Context) ui.Color {
	color := c.Theme().Surface
	if c.Theme().Dark {
		color = color.Mix(c.Theme().Text, .04)
	}
	if c.Preferences().ReduceTransparency || c.Preferences().HighContrast {
		color = color.Over(c.Theme().Background)
	}
	return color
}
func basicsShadow(p *ui.Painter, r ui.Rect, radius, s float32) {
	first, second, blur := float32(.10), float32(.06), float32(3)
	if p.Theme().Dark {
		first, second, blur = .24, .18, 2
	}
	p.Shadow(r, radius, 0, s, blur*s, 0, ui.RGBA(0, 0, 0, first))
	p.Shadow(r, radius, 0, 8*s, 24*s, 0, ui.RGBA(0, 0, 0, second))
}
func basicsSurface(c *ui.Context, e ui.Element, opts Options) ui.Element {
	s := opts.scale()
	return designSurface(c, e.Background(basicsSurfaceColor(c)).Border(0, ui.Transparent).Radius(14*s), s)
}

func basicsAlignment(value string) (ui.Align, bool) {
	switch value {
	case "left", "top", "start":
		return ui.Start, true
	case "center", "middle":
		return ui.Center, true
	case "right", "bottom", "end":
		return ui.End, true
	case "stretch":
		return ui.Stretch, true
	case "between", "space-between":
		return ui.SpaceBetween, true
	case "around", "space-around":
		return ui.SpaceAround, true
	case "evenly", "space-evenly":
		return ui.SpaceEvenly, true
	}
	return ui.Start, false
}

// Accept the common layout hints without replacing native grid/flex sizing.
func basicsLayout(e ui.Element, node Node, opts Options) ui.Element {
	s := opts.scale()
	if n, ok := node.Number("gap"); ok {
		e = e.Gap(float32(basicsClamp(n, 0, 256)) * s)
	}
	if n, ok := node.Number("padding"); ok {
		e = e.Padding(float32(basicsClamp(n, 0, 256)) * s)
	} else if raw, ok := node.Any("padding").([]any); ok && len(raw) > 0 && len(raw) <= 4 {
		values := make([]float32, len(raw))
		valid := true
		for i, v := range raw {
			n, ok := conditionNumber(v)
			if !ok {
				valid = false
				break
			}
			values[i] = float32(basicsClamp(n, 0, 256)) * s
		}
		if valid {
			e = e.Padding(values...)
		}
	}
	if align, ok := basicsAlignment(node.String("align")); ok {
		e = e.AlignItems(align)
	}
	if align, ok := basicsAlignment(node.String("justify")); ok {
		e = e.Justify(align)
	}
	return e
}
func basicsColor(value string, fallback ui.Color) ui.Color {
	hex := strings.TrimPrefix(strings.TrimSpace(value), "#")
	if !strings.HasPrefix(strings.TrimSpace(value), "#") {
		name := strings.ToLower(strings.TrimSpace(value))
		if name == "transparent" {
			return ui.Color{}
		}
		if c, ok := colornames.Map[name]; ok {
			return ui.RGBA(c.R, c.G, c.B, float32(c.A)/255)
		}
		if c, ok := basicsCSSColor(name); ok {
			return c
		}
		if strings.HasPrefix(name, "var(") {
			if _, rest, ok := strings.Cut(name, ","); ok {
				return basicsColor(strings.TrimSuffix(strings.TrimSpace(rest), ")"), fallback)
			}
		}
		return fallback
	}
	if len(hex) == 3 || len(hex) == 4 {
		var b strings.Builder
		for _, r := range hex {
			b.WriteRune(r)
			b.WriteRune(r)
		}
		hex = b.String()
	}
	if len(hex) != 6 && len(hex) != 8 {
		return fallback
	}
	v, err := strconv.ParseUint(hex, 16, 32)
	if err != nil {
		return fallback
	}
	if len(hex) == 6 {
		return ui.RGB(uint8(v>>16), uint8(v>>8), uint8(v))
	}
	return ui.RGBA(uint8(v>>24), uint8(v>>16), uint8(v>>8), float32(uint8(v))/255)
}
func basicsReadableInk(fill, fallback ui.Color) ui.Color {
	if fill.A != 255 {
		return fallback
	}
	channel := func(value uint8) float64 {
		v := float64(value) / 255
		if v <= .04045 {
			return v / 12.92
		}
		return math.Pow((v+.055)/1.055, 2.4)
	}
	luminance := .2126*channel(fill.R) + .7152*channel(fill.G) + .0722*channel(fill.B)
	if luminance > .179 {
		return ui.RGB(13, 13, 13)
	}
	return ui.RGB(255, 255, 255)
}

func basicsNode(raw any) (Node, bool) {
	switch v := raw.(type) {
	case Node:
		return v, true
	case map[string]any:
		data, err := json.Marshal(v)
		if err != nil {
			return Node{}, false
		}
		var n Node
		if json.Unmarshal(data, &n) != nil {
			return Node{}, false
		}
		return n, true
	}
	return Node{}, false
}
func basicsArray(raw any) []any {
	switch v := raw.(type) {
	case []any:
		return v
	case []string:
		out := make([]any, len(v))
		for i, x := range v {
			out[i] = x
		}
		return out
	case []Node:
		out := make([]any, len(v))
		for i, x := range v {
			out[i] = x
		}
		return out
	}
	return nil
}
