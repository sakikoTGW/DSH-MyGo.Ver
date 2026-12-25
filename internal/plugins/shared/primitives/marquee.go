package primitives

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// Marquee metrics, from Marquee.tsx: text narrower than MIN_REVEAL_PX over its
// cell stays put, and the rest travels at PX_PER_MS so the tail can be read.
const (
	marqueeMinReveal float32 = 8
	marqueePXPerMS   float32 = 0.03
)

// marqueeState is the overflow one marquee text measured, kept across frames
// because a build runs before its own layout.
type marqueeState struct{ overflow float32 }

// MarqueeTextProps is the IR attribute subset MarqueeText reads.
type MarqueeTextProps struct {
	// Text is the single line of text.
	Text string
	// Hold travels the text without the pointer on it, as while the row's menu
	// is open (`useHoverMarquee`'s `hold`).
	Hold bool
	// FontSize is the text size; 0 uses 14.
	FontSize float32
	// Color is the text color; the zero value uses `label-primary`.
	Color ui.Color
}

// MarqueeText renders ui-primitives/src/Marquee.tsx.
//
// At rest it is one clipped line with an ellipsis. While the pointer is on it,
// or while Hold is set, text wider than its cell travels left until its far edge
// is in view, at 30 DIPs per second, with 12 DIP fades at both clipping edges;
// overflow of 8 DIPs or less stays put, as the component's threshold does.
//
// The travel starts from the previous frame's measurement, because a native
// build runs before the frame's layout: the first hovered frame measures the
// overflow and the next one starts moving. The official hook re-measures on each
// pointer entry and swaps its arrival mask when the travel ends; here the mask
// stays constant. Reduced motion shows the far edge at once, as the
// stylesheet's rule does.
func MarqueeText(c *ui.Context, pal Palette, p MarqueeTextProps) ui.Element {
	size := p.FontSize
	if size <= 0 {
		size = FontSizeBody
	}
	color := p.Color
	if color.A == 0 {
		color = pal.LabelPrimary
	}
	lineHeight := LineHeightLabel
	if size == FontSizeBody {
		lineHeight = LineHeightBody
	}
	clip := ui.Box(c).Shrink(1).Grow(1).Clip()
	state := ui.Local(clip, "marquee", func() marqueeState { return marqueeState{} })
	running := p.Hold || clip.Hovered()
	travel := float32(0)
	var text ui.Element
	clip.Children(func() {
		text = ui.Text(c, p.Text).FontSize(size).FixedLineHeight(lineHeight).
			TextColor(color).NoWrap().MaxLines(1)
	})
	// Last frame's boxes: measuring after building costs one frame, which the
	// pointer's dwell covers.
	if w, avail := text.Bounds().W, clip.Bounds().W; w > 0 && avail > 0 {
		state.overflow = max(0, w-avail)
	}
	if running && state.overflow > marqueeMinReveal {
		ms := state.overflow / marqueePXPerMS
		travel = -text.AnimateTo("marquee-travel", state.overflow,
			ui.Animation{Duration: time.Duration(ms) * time.Millisecond})
	} else {
		travel = -text.AnimateTo("marquee-travel", 0,
			ui.Animation{Duration: 0})
	}
	text.Translate(travel, 0)
	if running && state.overflow > marqueeMinReveal {
		clip.MaskLinearGradient(ui.LinearGradient{Angle: 90, Stops: marqueeFade(state.overflow, clip.Bounds().W)})
	}
	return clip
}

// marqueeFade is the 12 DIP fade at both clipping edges, in stops across the
// clip's width.
func marqueeFade(overflow, width float32) []ui.GradientStop {
	black := ui.RGB(0, 0, 0)
	if width <= 24 {
		return []ui.GradientStop{{Color: ui.Transparent, At: 0}, {Color: black, At: 1}}
	}
	fade := float32(12) / width
	return []ui.GradientStop{
		{Color: ui.Transparent, At: 0},
		{Color: black, At: fade},
		{Color: black, At: 1 - fade},
		{Color: ui.Transparent, At: 1},
	}
}
