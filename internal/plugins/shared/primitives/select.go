package primitives

import "github.com/egoist/mygo/ui"

// SelectOption is one choice of a Select.
type SelectOption struct {
	// Value is the value the option chooses.
	Value string
	// Label is the text the option and the closed trigger show.
	Label string
	// Disabled leaves the option out of the keys' and the pointer's way.
	Disabled bool
}

// SelectProps is the IR attribute subset Select reads.
//
// The official package has no Select.tsx: its drop-downs are built from Menu
// and MenuSurface. This component is the native stand-in the IR uses for a
// listbox, styled with the same card, row and focus metrics as MenuSurface
// (`max-width: min(360px, …)`, 34 DIP rows, 12 DIP row corners). `select` nodes
// are therefore *partial* against the official package — see
// `.research/native-plugin/primitives.md`.
type SelectProps struct {
	// Value is "value", the chosen option's value.
	Value *string
	// Options is "options": the listbox's options, in order.
	Options []SelectOption
	// Label is "label", the accessible name of the trigger.
	Label string
	// Placeholder is "placeholder", shown while no option is chosen.
	Placeholder string
	// Disabled is "disabled": the trigger takes no input.
	Disabled bool
	// OnChange is "onChange", called with the value chosen.
	OnChange func(string)
}

// Select renders a drop-down choosing one of Options.
//
// The trigger is the same 32 DIP frame as Input, with the chosen label and a
// 14 DIP chevron; the popup is the MenuSurface card — 4 DIP padding, 16 DIP
// corners, `--dsw-elevation-prominent`, 34 DIP rows with 6/8 DIP padding and
// 12 DIP corners — whose rows highlight under the pointer, take the arrows and
// Home/End, and are chosen with Enter, Space or a click. Escape closes the
// popup, as Selection.tsx's listbox does through the native control.
func Select(c *ui.Context, pal Palette, p SelectProps) ui.Element {
	sel := ui.SelectBase(c, p.Value)
	chosen := p.Placeholder
	for _, option := range p.Options {
		if p.Value != nil && option.Value == *p.Value {
			chosen = option.Label
		}
	}
	trigger := sel.Trigger.Height(InputHeight).Padding(0, 8).Gap(6).
		Radius(RadiusMD).Border(0.5, pal.BorderL4).Background(pal.BgLayer1).
		MinWidth(MenuMinWidth).Label(p.Label).HasPopup(ui.PopupListBox)
	if p.Disabled {
		trigger = trigger.Disabled(true).DimDisabled(false).Opacity(0.5).
			Cursor(ui.CursorNotAllowed)
	} else {
		trigger = trigger.Cursor(ui.CursorPointer)
	}
	if trigger.Focused() {
		trigger = trigger.BorderColor(pal.StateBusinessPrimary)
	}
	foreground := pal.LabelPrimary
	if p.Value == nil || chosen == p.Placeholder {
		foreground = pal.LabelTertiary
	}
	trigger.Children(func() {
		ui.Text(c, chosen).Grow(1).FontSize(FontSizeBody).
			FixedLineHeight(LineHeightBody).TextColor(foreground)
		glyphBox(c, glyphChevronDown, 14, pal.LabelTertiary)
	})
	sel.Popup(func(panel ui.Element) {
		panel.Padding(4).Radius(RadiusLG).Background(pal.MenuSurfaceFill).
			MaxWidth(MenuMaxWidth).MinWidth(MenuMinWidth).Clip().
			NoShadow().Shadow(0, 3, 8, 0, ui.RGBA(0, 0, 0, 0.04)).
			Shadow(0, 0, 20, 0, ui.RGBA(0, 0, 0, 0.05)).
			InsetShadow(0, 0, 0, 0.5, pal.BorderL1)
		for _, option := range p.Options {
			item := sel.Item(option.Value).MinHeight(MenuItemHeight).
				Padding(6, 8).Radius(RadiusMD).Gap(6).
				FontSize(FontSizeLabel).FixedLineHeight(LineHeightLabel).
				TextColor(pal.LabelPrimary)
			if option.Disabled {
				item = item.Disabled(true).DimDisabled(false).Opacity(0.4).
					Cursor(ui.CursorNotAllowed)
			}
			if item.Highlighted() {
				item = item.Background(pal.InteractiveBgHover)
			}
			label := option.Label
			item.Children(func() { ui.Text(c, label) })
		}
	})
	if p.Value != nil && sel.Trigger.Changed() && p.OnChange != nil {
		p.OnChange(*p.Value)
	}
	return trigger
}
