package primitives

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// TooltipSide is the preferred placement of a tooltip bubble.
type TooltipSide string

// The sides of tooltip-placement.ts.
const (
	TooltipRight  TooltipSide = "right"
	TooltipLeft   TooltipSide = "left"
	TooltipTop    TooltipSide = "top"
	TooltipBottom TooltipSide = "bottom"
)

// TooltipProps is the IR attribute subset a tooltip reads.
//
// Tooltip.tsx clones its anchor and adds the handlers; the IR keeps the same
// shape, so the anchor is a parameter of this component rather than a prop.
type TooltipProps struct {
	// Label is "label", the bubble text. An empty label shows the shortcut keys
	// alone.
	Label string
	// ShortcutKeys is "shortcutKeys", the command's key labels shown as keycaps
	// after the text.
	ShortcutKeys []string
	// Side is "side": right (the default), left, top or bottom.
	Side TooltipSide
	// Disabled is "disabled": the anchor renders identically and no bubble
	// shows.
	Disabled bool
	// MaxWidth caps the bubble in DIPs; 0 uses half the window, as
	// `max-width: min(50vw, calc(100vw - 24px))` does.
	MaxWidth float32
	// Delay overrides the theme's pointer-hover delay when positive.
	Delay time.Duration
}

// WithTooltip attaches an official tooltip to anchor and returns the anchor.
//
// The bubble is 3/7 DIP padded with 8 DIP corners over `tooltip-bg`, its text
// 13/20 in `tooltip-label`, with an 8 DIP gap to the shortcut keycaps. It shows
// after the pointer rests on the anchor and at once on keyboard focus, and goes
// with Escape, a press or the pointer leaving, as the official component does;
// MyGo decides the placement so that the bubble stays in the window, trying the
// opposite side when the preferred one has no room.
//
// The anchor does not get `aria-describedby` to the bubble: MyGo's tooltip is
// read as a tooltip node, and the label therefore belongs in the anchor's
// Description, as the official component's docs also require.
func WithTooltip(c *ui.Context, pal Palette, anchor ui.Element, p TooltipProps) ui.Element {
	if p.Delay > 0 {
		// The anchor carries its own delay, so the component's half second
		// does not depend on the theme around it, and the rest of the frame
		// keeps the theme's.
		anchor = anchor.TooltipDelay(p.Delay)
	}
	if p.Disabled || (p.Label == "" && len(p.ShortcutKeys) == 0) {
		return anchor
	}
	side := p.Side
	if side == "" {
		side = TooltipRight
	}
	ui.TooltipBase(c, anchor, func(tip ui.Element) {
		tip.Padding(3, 7).Radius(RadiusSM).Background(pal.TooltipBg).
			TextColor(pal.TooltipLabel).FontSize(FontSizeLabel).
			FixedLineHeight(LineHeightLabel).Gap(8).
			MaxWidth(tooltipMaxWidth(c, p.MaxWidth))
		placeTooltip(tip, anchor, side)
		tip.Children(func() {
			if p.Label != "" {
				ui.Text(c, p.Label)
			}
			if len(p.ShortcutKeys) > 0 {
				ShortcutKeys(c, pal, ShortcutKeysProps{
					Keys:    p.ShortcutKeys,
					Variant: ShortcutKeysTooltip,
				})
			}
		})
	})
	return anchor
}

// placeTooltip attaches the bubble to the side of the anchor the stylesheet
// uses: 10 DIP away on the sides, 8 above or below.
func placeTooltip(tip, anchor ui.Element, side TooltipSide) {
	switch side {
	case TooltipLeft:
		tip.AttachTo(anchor, ui.AnchorStart, ui.AnchorEnd).MarginEnd(10)
	case TooltipTop:
		tip.AttachTo(anchor, ui.AnchorTop, ui.AnchorBottom).Margin(0, 0, 8, 0)
	case TooltipBottom:
		tip.AttachTo(anchor, ui.AnchorBottom, ui.AnchorTop).Margin(8, 0, 0, 0)
	default:
		tip.AttachTo(anchor, ui.AnchorEnd, ui.AnchorStart).MarginStart(10)
	}
}

// tooltipMaxWidth resolves the bubble's width cap.
func tooltipMaxWidth(c *ui.Context, maxWidth float32) float32 {
	if maxWidth > 0 {
		return maxWidth
	}
	root := c.Root()
	width := root.Bounds().W
	if width <= 0 {
		width = 640
	}
	return width * TooltipMaxWidthRatio
}
