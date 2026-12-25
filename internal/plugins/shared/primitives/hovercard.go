package primitives

import "github.com/egoist/mygo/ui"

// HoverCard metrics, from HoverCard.tsx and HoverCard.module.css.
const (
	// HoverCardWidth is the compact card's width (`width: 244px`).
	HoverCardWidth float32 = 244
	// HoverCardPreviewWidth is the preview variant's width.
	HoverCardPreviewWidth float32 = 300
	// HoverCardMaxHeight is the preview variant's height cap (420).
	HoverCardMaxHeight float32 = 420
	// hoverCardGap is the ANCHOR_GAP between the card and its anchor.
	hoverCardGap float32 = 8
)

// HoverCardProps is the IR attribute subset HoverCard reads.
//
// HoverCard.tsx takes its anchor as a prop and its content as children; the IR
// keeps the same shape, so the anchor is a parameter here.
type HoverCardProps struct {
	// Contents builds the card.
	Contents func(c *ui.Context, card ui.Element)
	// Preview asks for the preview variant: `bg-layer-1`, the panel elevation
	// and a 420 DIP height cap, instead of the compact card.
	Preview bool
	// Width overrides the card's width; 0 uses 244 DIP (300 preview).
	Width float32
	// Disabled suppresses the card without changing the anchor.
	Disabled bool
}

// HoverCard attaches a preview card to anchor and returns the anchor.
//
// The card is 244 DIP wide with 12/16 DIP padding, 16 DIP corners over
// `hovercard-bg` with the level-3 shadow; the preview variant instead fills
// `bg-layer-1` with the panel elevation, up to 300 DIP wide and 420 DIP tall.
// It opens once the pointer dwells on the anchor and stays while the pointer is
// on the card, which MyGo's tooltip layer already does; it goes with Escape or a
// press.
//
// The compact card is placed beside the anchor's end edge 8 DIPs away, which is
// the stylesheet's first position; the browser's own fallbacks that keep it in
// the window are MyGo's placement instead, and the ASCII-art fallback order of
// HoverCard.module.css is therefore not reproduced.
func HoverCard(c *ui.Context, pal Palette, anchor ui.Element, p HoverCardProps) ui.Element {
	if p.Disabled {
		return anchor
	}
	width := p.Width
	if width <= 0 {
		width = HoverCardWidth
		if p.Preview {
			width = HoverCardPreviewWidth
		}
	}
	ui.TooltipBase(c, anchor, func(card ui.Element) {
		card.AttachTo(anchor, ui.AnchorEnd, ui.AnchorStart).MarginStart(hoverCardGap).
			Width(width).Shrink(0).Clip().Radius(RadiusLG).Padding(12, 16)
		if p.Preview {
			card = card.MaxHeight(HoverCardMaxHeight).Padding(0).
				Background(pal.BgLayer1).TextColor(pal.LabelPrimary).
				NoShadow().Shadow(0, 3, 8, 0, ui.RGBA(0, 0, 0, 0.03)).
				Shadow(0, 0, 16, 0, ui.RGBA(0, 0, 0, 0.02)).
				InsetShadow(0, 0, 0, 0.5, pal.BorderL4)
		} else {
			card = card.Background(pal.HoverCardBg).TextColor(pal.HoverCardLabel).
				NoShadow().Shadow(0, 0, 1, 0, ui.RGBA(0, 0, 0, 0.2)).
				Shadow(0, 12, 32, 0, ui.RGBA(0, 0, 0, 0.08))
		}
		if p.Contents != nil {
			card.Children(func() { p.Contents(c, card) })
		}
	})
	return anchor
}
