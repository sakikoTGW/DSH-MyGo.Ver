package app

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

// Official brand artwork rendered from ui-primitives' FishLogo and BrandWordmark
// components (src/FishLogo.tsx, src/BrandWordmark.tsx):
// assets/official/fish-logo.svg (viewBox 0 0 23.16 17.04),
// assets/official/brand-wordmark.svg (the mark plus the name) and
// assets/official/brand-wordmark-name.svg (name only, 156x24).
//
// The embedded artwork references a CSS property defined outside the SVG.
// Resolve the complete var() expression for the HARNESS letters in one pass:
// replacing just the property name would leave an invalid var(#...) fill.
const (
	fishLogoAspect    = 17.04 / 23.16
	brandWordmarkWide = 182.0 / 24.0
	brandBadgeFill    = "var(--dsw-alias-label-primary-inverted)"
)

// Inverted primary label in dark and light themes (design-platform.css).
var brandBadgeInk = [2]string{"#353638", "#ffffff"}

var brandVariants = map[string][2]*ui.SVG{}

// fishLogo draws the official whale mark at the requested width.
func fishLogo(c *ui.Context, width float32) ui.Element {
	return brandArtwork(c, "fish-logo", width, width*fishLogoAspect)
}

// brandWordmarkDraw draws the official wordmark (mark + deepseek + HARNESS badge)
// at the requested height.
func brandWordmarkDraw(c *ui.Context, height float32) ui.Element {
	return brandArtwork(c, "brand-wordmark", height*brandWordmarkWide, height)
}

// brandWordmarkNameDraw draws the wordmark without its own mark, the official
// sidebar identity's name half (BrandWordmark includeMark={false}, 156x24).
func brandWordmarkNameDraw(c *ui.Context, height float32) ui.Element {
	return brandArtwork(c, "brand-wordmark-name", height*156.0/24.0, height)
}

// brandArtwork draws one embedded brand SVG at an exact box, per theme.
func brandArtwork(c *ui.Context, name string, width, height float32) ui.Element {
	index := 1
	if c.Theme().Dark {
		index = 0
	}
	if svg := brandVariant(name, index); svg != nil {
		return ui.Image(c, svg).Fit(ui.Contain).Size(width, height).Shrink(0).TextColor(c.Theme().Text)
	}
	if svg := officialIcon(name); svg != nil {
		return ui.Image(c, svg).Fit(ui.Contain).Size(width, height).Shrink(0).TextColor(c.Theme().Text)
	}
	return ui.Box(c).Size(width, height).Shrink(0)
}

// brandVariant loads (once) one brand file materialized for a theme.
func brandVariant(name string, index int) *ui.SVG {
	if variants, ok := brandVariants[name]; ok {
		return variants[index]
	}
	var variants [2]*ui.SVG
	data, err := officialArtwork.ReadFile("official/" + name + ".svg")
	if err == nil {
		text := string(data)
		for theme, ink := range brandBadgeInk {
			themed := strings.ReplaceAll(text, brandBadgeFill, ink)
			if svg, parseErr := ui.ParseSVG([]byte(themed)); parseErr == nil {
				variants[theme] = svg
			}
		}
	}
	brandVariants[name] = variants
	return variants[index]
}
