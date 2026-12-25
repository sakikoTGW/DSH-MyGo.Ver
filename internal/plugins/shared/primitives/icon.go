package primitives

import "github.com/egoist/mygo/ui"

// IconProps is the IR attribute subset Icon reads.
//
// The IR node is the `svgUse` kind: its `name` is the sprite symbol id, which
// this component resolves through an IconSet. The official Icon components
// take `size` and `className` only (icons/props.ts), the size defaulting to the
// glyph's own artwork height.
type IconProps struct {
	// Glyph is "name": `dsw-icon-plus-outline-regular`, `dsh-icon-plus-outline`
	// or a bare glyph key such as `plus-outline`.
	Glyph string
	// Weight is "weight", regular (default) or medium, used when Glyph is a
	// bare key.
	Weight IconWeight
	// Size is "size", the rendered height in DIPs. Zero uses the glyph's own
	// height.
	Size float32
	// Label is "label": the accessible name. An icon without one is a
	// decoration that assistive technology skips, as the official components
	// set aria-hidden.
	Label string
	// Color is "color". The zero value inherits the text color, which every
	// official glyph draws with `currentColor`.
	Color ui.Color
}

// Icon renders one official product icon.
//
// The glyph keeps its aspect ratio at the given height, as the sprite's
// `width={(size * width) / height}` does (icons/index.tsx), and takes the text
// color of its ancestors unless Color sets one. A glyph with no artwork fails
// with ErrUnknownIcon: the caller decides whether to draw IconPlaceholder or
// fail the frame.
func Icon(c *ui.Context, set *IconSet, p IconProps) (ui.Element, error) {
	if set == nil {
		return ui.Element{}, ErrBadIconName
	}
	glyph, weight, hasWeight, ok := splitSymbolID(p.Glyph)
	if !ok {
		return ui.Element{}, ErrBadIconName
	}
	if !hasWeight && p.Weight == IconMedium {
		weight = IconMedium
	}
	svg, err := set.SVG(glyph, weight)
	if err != nil {
		return ui.Element{}, err
	}
	w, h := svg.Size()
	side := p.Size
	if side <= 0 {
		side = h
	}
	el := ui.Icon(c, svg).Size(side*w/h, side)
	if p.Color.A != 0 {
		el = el.TextColor(p.Color)
	}
	if p.Label != "" {
		el = el.Label(p.Label)
	}
	return el, nil
}

// IconPlaceholder draws the box a glyph with no artwork leaves behind: a
// bordered square of the asked size, so a layout keeps its geometry and a
// missing icon is visible instead of silently absent.
//
// The native plugin runtime counts these through its own missing-icon report;
// this package only draws them.
func IconPlaceholder(c *ui.Context, pal Palette, side float32) ui.Element {
	if side <= 0 {
		side = 16
	}
	return ui.Box(c).Size(side, side).Shrink(0).Radius(RadiusXS).
		Border(0.5, pal.BorderL3).Background(pal.BgLayer2)
}
