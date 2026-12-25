package primitives

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

// ShortcutKeysVariant is `variant`: unboxed keys in running text, or the
// keycaps a tooltip shows after its label.
type ShortcutKeysVariant string

// The variants of ShortcutKeys.tsx.
const (
	// ShortcutKeysPlain is the default: unboxed keys, 12/16.
	ShortcutKeysPlain ShortcutKeysVariant = "plain"
	// ShortcutKeysTooltip boxes each key in `tooltip-key-bg` at 11/14.
	ShortcutKeysTooltip ShortcutKeysVariant = "tooltip"
)

// shortcutSeparator is the label that joins one combination, as ShortcutKeys.tsx
// renders a `+` key without a face of its own.
const shortcutSeparator = "+"

// ShortcutKeysProps is the IR attribute subset ShortcutKeys reads.
type ShortcutKeysProps struct {
	// Keys is "keys": the command's effective key labels, already localized
	// and formatted by the caller, as the official component requires.
	Keys []string
	// Variant is "variant": plain or tooltip.
	Variant ShortcutKeysVariant
}

// ShortcutKeys renders ui-primitives/src/ShortcutKeys.tsx.
//
// The keys sit in a row with a 3 DIP gap (2 in the tooltip variant) in
// `label-tertiary` at 12/16, or at 11/14 in `16` DIP keycaps with 4 DIP corners
// over `tooltip-key-bg`. A combination given as `["+"]`-separated labels is
// boxed as one cap, so `Ctrl` `+` `K` reads as a single chord.
func ShortcutKeys(c *ui.Context, pal Palette, p ShortcutKeysProps) ui.Element {
	variant := p.Variant
	if variant != ShortcutKeysTooltip {
		variant = ShortcutKeysPlain
	}
	joined := false
	for _, key := range p.Keys {
		if key == shortcutSeparator {
			joined = true
			break
		}
	}
	row := ui.Row(c).Shrink(0).Center()
	switch variant {
	case ShortcutKeysTooltip:
		row = row.Gap(2).FontSize(FontSizeCaption).FixedLineHeight(LineHeightCaption).
			TextColor(pal.TooltipLabel)
		if joined {
			row = row.Height(16).Padding(0, 4).Radius(RadiusXS).
				Background(pal.TooltipKeyBg)
		}
	default:
		row = row.Gap(3).Height(16).FontSize(FontSizeSmall).
			FixedLineHeight(LineHeightCaption).TextColor(pal.LabelTertiary)
	}
	row.Children(func() {
		for _, key := range p.Keys {
			if key == shortcutSeparator || variant != ShortcutKeysTooltip || joined {
				ui.Text(c, key)
				continue
			}
			ui.Box(c).MinWidth(16).Height(16).PaddingX(2).Radius(RadiusXS).
				Background(pal.TooltipKeyBg).Center().Children(func() {
				ui.Text(c, key)
			})
		}
	})
	return row
}

// shortcutKeysText returns the keys as one string, for an accessible name.
func shortcutKeysText(keys []string) string {
	return strings.Join(keys, " ")
}
