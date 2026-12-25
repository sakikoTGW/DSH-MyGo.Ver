package primitives

import "github.com/egoist/mygo/ui"

// MenuItemSpec is one row of a menu.
type MenuItemSpec struct {
	// Label is the row's text.
	Label string
	// Shortcut is the command's key labels, shown at the row's end in
	// `label-caption` at 11/16.
	Shortcut []string
	// Icon is the optional 14 DIP leading icon.
	Icon *ui.SVG
	// Disabled makes the row refuse input and fade to 0.4.
	Disabled bool
	// Danger colors the row with the error color and fills it with the danger
	// hover.
	Danger bool
	// Checked marks the row as the current choice with a trailing check.
	Checked bool
	// SeparatorBefore draws a hairline above the row.
	SeparatorBefore bool
	// OnChoose runs when the row is chosen.
	OnChoose func()
}

// MenuProps is the IR attribute subset the Menu primitive reads.
//
// `Menu`, `MenuSurface` and `MenuGroup` in the official package are the card and
// the rows a feature menu is built from; the IR names the whole assembly `Menu`
// and lists its rows here.
type MenuProps struct {
	// Items are the rows, in order.
	Items []MenuItemSpec
	// Label is the trigger's text and accessible name.
	Label string
	// Open is "open": whether the menu shows. Nil lets the trigger own it.
	Open *bool
	// Compact asks for the 24 DIP-row variant (`compactList`).
	Compact bool
	// At and Self place the card relative to the trigger, as AttachTo does.
	At, Self ui.Anchor
	// MinWidth is the card's minimum width; 0 uses 144 DIP (156 compact).
	MinWidth float32
}

// Menu renders a trigger button and the menu it opens, drawn in the window.
//
// The card is the official MenuSurface: 4 DIP padding, 16 DIP corners (12
// compact), `--dsw-menu-surface-fill` over the window, a 0.5 DIP `border-l1`
// stroke and `--dsw-elevation-prominent`. Rows are `--dsh-menu-row-height` tall
// (34 DIP, 24 compact) with 6/8 DIP padding, 12 DIP corners and a 6 DIP gap,
// filling with the hover color for the pointer and the keyboard alike. A row's
// check, chevron and shortcut keep the official 14/11 DIP sizes.
//
// The card is not translucent-blurred: the official surface blurs what is
// behind it with `backdrop-filter: blur(40px) saturate(150%)`, which native
// drawing does not do, so the fill is drawn opaque at its own alpha.
func Menu(c *ui.Context, pal Palette, p MenuProps) ui.Element {
	trigger := ui.ButtonBase(c).Shrink(0).Height(InputHeight).Padding(0, 8).Gap(6).
		Radius(RadiusMD).Label(p.Label).Cursor(ui.CursorPointer)
	trigger.Children(func() {
		ui.Text(c, p.Label).FontSize(FontSizeBody).FixedLineHeight(LineHeightBody).
			TextColor(pal.LabelPrimary)
		glyphBox(c, glyphChevronDown, 14, pal.LabelTertiary)
	})
	minWidth := p.MinWidth
	if minWidth <= 0 {
		minWidth = MenuMinWidth
		if p.Compact {
			minWidth = MenuCompactMinWidth
		}
	}
	open := p.Open
	options := ui.PopoverMenuButtonOptions{
		At:   p.At,
		Self: p.Self,
		Open: open,
		Panel: func(panel ui.Element) {
			panel.Padding(4).Radius(RadiusLG).MinWidth(minWidth).
				MaxWidth(MenuMaxWidth).Background(pal.MenuSurfaceFill).Clip().
				NoShadow().Shadow(0, 3, 8, 0, ui.RGBA(0, 0, 0, 0.04)).
				Shadow(0, 0, 20, 0, ui.RGBA(0, 0, 0, 0.05)).
				InsetShadow(0, 0, 0, 0.5, pal.BorderL1)
			if p.Compact {
				panel.Radius(RadiusMD)
			}
		},
		Item: func(item ui.Element) {
			rowHeight := MenuItemHeight
			fontSize, lineHeight := FontSizeLabel, LineHeightLabel
			if p.Compact {
				rowHeight, fontSize, lineHeight = MenuItemHeightCompact, FontSizeCaption, 17
				item = item.Radius(RadiusSM).Padding(2, 6).Gap(5)
			} else {
				item = item.Radius(RadiusMD).Padding(6, 8).Gap(6)
			}
			item.MinHeight(rowHeight).FontSize(fontSize).FixedLineHeight(lineHeight).
				TextColor(pal.LabelPrimary)
		},
	}
	trigger.PopoverMenuButton(func(m *ui.Menu) {
		for _, spec := range p.Items {
			if spec.SeparatorBefore {
				m.Separator()
			}
			if spec.Label == "" {
				continue
			}
			row := m.Item(spec.Label)
			if spec.Shortcut != nil {
				row.Trailing(shortcutKeysText(spec.Shortcut))
			}
			if spec.Disabled {
				row.Disabled(true)
			}
			if spec.Danger {
				row.Danger()
			}
			if spec.Checked {
				row.Checked(true)
			}
			if row.Chosen() && spec.OnChoose != nil {
				spec.OnChoose()
			}
		}
	}, options)
	return trigger
}

// MenuSurfaceProps is the IR attribute subset MenuSurface reads: the card
// itself, with the rows the caller builds.
type MenuSurfaceProps struct {
	// Compact asks for the 24 DIP-row variant and 12 DIP corners.
	Compact bool
	// MinWidth is the card's minimum width; 0 uses 144 DIP (156 compact).
	MinWidth float32
	// Contents builds the rows, after the card's padding.
	Contents func(c *ui.Context, panel ui.Element)
}

// MenuSurface renders the menu card alone, for a caller that positions and
// populates it itself (a composer's slash menu, a context menu drawn in the
// window).
func MenuSurface(c *ui.Context, pal Palette, p MenuSurfaceProps) ui.Element {
	minWidth := p.MinWidth
	if minWidth <= 0 {
		minWidth = MenuMinWidth
		if p.Compact {
			minWidth = MenuCompactMinWidth
		}
	}
	panel := ui.Column(c).Shrink(0).Padding(4).Radius(RadiusLG).MinWidth(minWidth).
		MaxWidth(MenuMaxWidth).Background(pal.MenuSurfaceFill).Clip().
		NoShadow().Shadow(0, 3, 8, 0, ui.RGBA(0, 0, 0, 0.04)).
		Shadow(0, 0, 20, 0, ui.RGBA(0, 0, 0, 0.05)).
		InsetShadow(0, 0, 0, 0.5, pal.BorderL1).Role(ui.RoleMenu)
	if p.Compact {
		panel = panel.Radius(RadiusMD)
	}
	if p.Contents != nil {
		panel.Children(func() { p.Contents(c, panel) })
	}
	return panel
}

// MenuLabel renders a menu's non-interactive heading: 6/8 DIP padding, 11/15
// text in `label-tertiary` (Menu.module.css `.label`).
func MenuLabel(c *ui.Context, pal Palette, text string) ui.Element {
	return ui.Text(c, text).Padding(6, 8).FontSize(FontSizeCaption).
		FixedLineHeight(LineHeightMicro).TextColor(pal.LabelTertiary)
}

// MenuSeparator renders the hairline between menu groups: 0.5 DIP high, 3 DIP
// vertical and 8 DIP horizontal margin in `border-l2` (Menu.module.css
// `.separator`).
func MenuSeparator(c *ui.Context, pal Palette) ui.Element {
	return ui.Box(c).Height(0.5).Margin(3, 8).Background(pal.BorderL2)
}
