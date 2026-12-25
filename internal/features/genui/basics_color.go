package genui

import (
	"math"
	"strconv"
	"strings"

	"dsh-mygo/internal/plugins/shared/primitives"
	"github.com/egoist/mygo/ui"
)

func basicsThemeColor(c *ui.Context, source string, fallback ui.Color) ui.Color {
	return basicsResolveColor(source, c.Theme().Dark, fallback, 0)
}
func basicsResolveColor(source string, dark bool, fallback ui.Color, depth int) ui.Color {
	if depth > 12 {
		return fallback
	}
	source = strings.TrimSpace(source)
	if strings.HasPrefix(source, "var(") && strings.HasSuffix(source, ")") {
		name, rest, _ := strings.Cut(source[4:len(source)-1], ",")
		if value, ok := primitives.DesignTokenValue(strings.TrimSpace(name), dark); ok {
			return basicsResolveColor(value, dark, fallback, depth+1)
		}
		if rest != "" {
			return basicsResolveColor(rest, dark, fallback, depth+1)
		}
		return fallback
	}
	if strings.HasPrefix(source, "color-mix(") && strings.HasSuffix(source, ")") {
		parts, start, level := []string{}, 10, 0
		for i := start; i < len(source)-1; i++ {
			switch source[i] {
			case '(':
				level++
			case ')':
				level--
			case ',':
				if level == 0 {
					parts = append(parts, strings.TrimSpace(source[start:i]))
					start = i + 1
				}
			}
		}
		parts = append(parts, strings.TrimSpace(source[start:len(source)-1]))
		if len(parts) != 3 || parts[0] != "in srgb" {
			return fallback
		}
		parse := func(part string) (ui.Color, float64) {
			weight := float64(-1)
			if i := strings.LastIndexByte(part, ' '); i > 0 && strings.HasSuffix(part, "%") {
				if n, err := strconv.ParseFloat(part[i+1:len(part)-1], 64); err == nil && n >= 0 && n <= 100 {
					weight, part = n/100, strings.TrimSpace(part[:i])
				}
			}
			return basicsResolveColor(part, dark, fallback, depth+1), weight
		}
		a, x := parse(parts[1])
		b, y := parse(parts[2])
		if x < 0 && y < 0 {
			x, y = .5, .5
		} else if x < 0 {
			x = 1 - y
		} else if y < 0 {
			y = 1 - x
		}
		sum := x + y
		if sum <= 0 {
			return fallback
		}
		x, y = x/sum, y/sum
		aa, ba := float64(a.A)/255*x, float64(b.A)/255*y
		alpha := aa + ba
		if alpha <= 0 {
			return ui.Transparent
		}
		mix := func(v, w uint8) uint8 { return uint8(math.Round((float64(v)*aa + float64(w)*ba) / alpha)) }
		return ui.RGBA(mix(a.R, b.R), mix(a.G, b.G), mix(a.B, b.B), float32(alpha*math.Min(1, sum)))
	}
	return basicsColor(source, fallback)
}

// CSS literal RGB/HSL (legacy commas and modern space/slash syntax).
func basicsCSSColor(source string) (ui.Color, bool) {
	name, args, ok := strings.Cut(strings.ToLower(strings.TrimSpace(source)), "(")
	if !ok || !strings.HasSuffix(args, ")") {
		return ui.Color{}, false
	}
	args = strings.TrimSuffix(args, ")")
	parts := strings.Fields(strings.NewReplacer(",", " ", "/", " ").Replace(args))
	if len(parts) != 3 && len(parts) != 4 {
		return ui.Color{}, false
	}
	number := func(s string, percentScale float64) (float64, bool) {
		percent := strings.HasSuffix(s, "%")
		if percent {
			s = strings.TrimSuffix(s, "%")
		}
		n, e := strconv.ParseFloat(s, 64)
		if e != nil || math.IsNaN(n) || math.IsInf(n, 0) {
			return 0, false
		}
		if percent {
			n *= percentScale / 100
		}
		return n, true
	}
	alpha := float64(1)
	if len(parts) == 4 {
		var valid bool
		alpha, valid = number(parts[3], 1)
		if !valid {
			return ui.Color{}, false
		}
	}
	var rgb [3]float64
	switch name {
	case "rgb", "rgba":
		for i := range rgb {
			n, valid := number(parts[i], 255)
			if !valid {
				return ui.Color{}, false
			}
			rgb[i] = basicsClamp(n, 0, 255)
		}
	case "hsl", "hsla":
		hue := parts[0]
		factor := float64(1)
		switch {
		case strings.HasSuffix(hue, "turn"):
			factor = 360
			hue = strings.TrimSuffix(hue, "turn")
		case strings.HasSuffix(hue, "grad"):
			factor = .9
			hue = strings.TrimSuffix(hue, "grad")
		case strings.HasSuffix(hue, "rad"):
			factor = 180 / math.Pi
			hue = strings.TrimSuffix(hue, "rad")
		default:
			hue = strings.TrimSuffix(hue, "deg")
		}
		h, valid := number(hue, 1)
		if !valid || !strings.HasSuffix(parts[1], "%") || !strings.HasSuffix(parts[2], "%") {
			return ui.Color{}, false
		}
		sat, v1 := number(parts[1], 1)
		light, v2 := number(parts[2], 1)
		if !v1 || !v2 {
			return ui.Color{}, false
		}
		h = math.Mod(math.Mod(h*factor, 360)+360, 360) / 60
		sat = basicsClamp(sat, 0, 1)
		light = basicsClamp(light, 0, 1)
		chroma := (1 - math.Abs(2*light-1)) * sat
		x := chroma * (1 - math.Abs(math.Mod(h, 2)-1))
		m := light - chroma/2
		switch {
		case h < 1:
			rgb = [3]float64{chroma, x, 0}
		case h < 2:
			rgb = [3]float64{x, chroma, 0}
		case h < 3:
			rgb = [3]float64{0, chroma, x}
		case h < 4:
			rgb = [3]float64{0, x, chroma}
		case h < 5:
			rgb = [3]float64{x, 0, chroma}
		default:
			rgb = [3]float64{chroma, 0, x}
		}
		for i := range rgb {
			rgb[i] = (rgb[i] + m) * 255
		}
	default:
		return ui.Color{}, false
	}
	return ui.RGBA(uint8(math.Round(rgb[0])), uint8(math.Round(rgb[1])), uint8(math.Round(rgb[2])), float32(basicsClamp(alpha, 0, 1))), true
}
