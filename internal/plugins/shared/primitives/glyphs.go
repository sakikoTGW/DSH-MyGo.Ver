package primitives

import "github.com/egoist/mygo/ui"

// glyph is one stroked outline from the official icon artwork, in its own
// viewBox coordinates.
//
// The primitives that draw a mark inside themselves (the check of a check box,
// a menu item's or a select's chevron, a disclosure row's arrow) paint it as a
// path instead of loading the SVG sprite: the geometry is a few numbers, it
// needs no file at runtime, and it scales to any control size without a second
// rasterized copy. The path data is copied verbatim from
// `packages/client/ui-primitives/src/icons/artwork.ts`, named in each entry's
// comment, so it cannot drift from the sprite that Icon renders.
type glyph struct {
	// min is the viewBox origin: the artwork of a 14px glyph is authored in
	// a `viewBox="1 1 14 14"` box, so its coordinates start at 1.
	min float32
	// box is the viewBox side, which the painted box is scaled from.
	box  float32
	path *ui.Path
}

// strokeWidth is the SVG stroke width the artwork uses at 1:1
// (ICON_REGULAR_STROKE). Geometry with `vector-effect="non-scaling-stroke"`
// always paints this width, whatever the glyph is scaled to.
const strokeWidth float32 = 1

var (
	// 'check-outline' (16px box); Checkbox and MenuRow draw it at 12 and 14.
	glyphCheck = newGlyph(0, 16,
		"M2.25 8.5L5.49732 11.7473C5.90519 12.1552 6.57263 12.1344 6.95426 11.7018L13.75 4")
	// 'chevron-down-outline' (14px box, viewBox 1 1 14 14).
	glyphChevronDown = newGlyph(1, 14,
		"M4 6L7.29289 9.29289C7.68342 9.68342 8.31658 9.68342 8.70711 9.29289L12 6")
	// 'chevron-up-outline'.
	glyphChevronUp = newGlyph(1, 14,
		"M12 10L8.70711 6.70711C8.31658 6.31658 7.68342 6.31658 7.29289 6.70711L4 10")
	// 'chevron-right-outline'.
	glyphChevronRight = newGlyph(1, 14,
		"M6 12L9.29289 8.70711C9.68342 8.31658 9.68342 7.68342 9.29289 7.29289L6 4")
	// 'close-outline' (16px box); Modal's close button draws it at 16.
	glyphClose = newGlyph(0, 16,
		"M2.5 2.5L13.5 13.5M13.5 2.5L2.5 13.5")
)

// newGlyph parses one artwork path with the round caps and joins the official
// sheet sets on its stroked geometry.
func newGlyph(min, box float32, d string) glyph {
	p, err := ui.ParsePath(d)
	if err != nil {
		// The path data is a compile-time constant of this package.
		panic("primitives: glyph path: " + err.Error())
	}
	p.Cap(ui.RoundCap).Join(ui.RoundJoin)
	return glyph{min: min, box: box, path: p}
}

// drawGlyph paints g inside e, scaled to fit the element's box, in color.
//
// The stroke keeps the artwork's 1 DIP width at any size, as the sprite's
// `vector-effect="non-scaling-stroke"` does, so a 12 DIP check reads as
// strongly as a 16 DIP one.
func drawGlyph(g glyph, color ui.Color) func(p *ui.Painter, r ui.Rect) {
	return func(p *ui.Painter, r ui.Rect) {
		side := min(r.W, r.H)
		if side <= 0 {
			return
		}
		scale := side / g.box
		p.Transform(ui.Scaling(scale, scale), r.X-g.min*scale, r.Y-g.min*scale, func() {
			p.StrokePath(g.path, strokeWidth/scale, color)
		})
	}
}

// glyphBox returns a box of the given side that draws g centered.
func glyphBox(c *ui.Context, g glyph, side float32, color ui.Color) ui.Element {
	return ui.Box(c).Size(side, side).Shrink(0).Draw(drawGlyph(g, color))
}

// checkMark draws the official check glyph at the given side and color.
func checkMark(c *ui.Context, side float32, color ui.Color) ui.Element {
	return glyphBox(c, glyphCheck, side, color)
}
