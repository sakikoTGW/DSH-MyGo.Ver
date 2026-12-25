package primitives

import "github.com/egoist/mygo/ui"

// InputProps is the IR attribute subset Input reads.
//
// Input.tsx wraps a native `<input>` in a bordered row with an optional leading
// icon; the IR node carries `value`, `placeholder`, `label`, `disabled`,
// `invalid` and `onChange`, and its `icon` child arrives pre-resolved.
type InputProps struct {
	// Value is "value", the text the field edits.
	Value *string
	// Placeholder is "placeholder", shown while the field is empty.
	Placeholder string
	// Label is "label", the accessible name.
	Label string
	// Disabled is "disabled": the field takes no input.
	Disabled bool
	// Invalid is "invalid": the stroke turns to the error color, as a failed
	// validation shows.
	Invalid bool
	// Icon is the optional leading 16 DIP icon.
	Icon *ui.SVG
	// OnChange is "onChange", called when the text changes.
	OnChange func(string)
	// Field is handed the editing control the frame wraps, so that a runtime
	// focusing the node reaches the input rather than the frame around it.
	Field func(ui.Element)
}

// Input renders ui-primitives/src/Input.tsx.
//
// A 32 DIP row with 8 DIP side padding, a 6 DIP gap, 12 DIP corners and a 0.5
// DIP `border-l4` stroke over `bg-layer-1`; the text is 14/22 in
// `label-primary` and the placeholder takes `label-tertiary`. The stroke turns
// to `state-business-primary` while the field holds the focus, which is the
// stylesheet's `:focus-within`.
//
// The MyGo text input brings selection, undo and input methods on its own, so
// the field is the native control with the official frame around it.
func Input(c *ui.Context, pal Palette, p InputProps) ui.Element {
	wrap := ui.Row(c).Height(InputHeight).Padding(0, 8).Gap(6).
		Radius(RadiusMD).Border(0.5, pal.BorderL4).Background(pal.BgLayer1).
		Shrink(0)
	stroke := pal.BorderL4
	switch {
	case p.Invalid:
		stroke = pal.StateErrorPrimary
	}
	var field ui.Element
	wrap.Children(func() {
		if p.Icon != nil {
			ui.Box(c).Size(16, 16).Shrink(0).Center().TextColor(pal.LabelTertiary).
				Children(func() { ui.Icon(c, p.Icon).Size(16, 16) })
		}
		field = ui.TextInputBase(c, p.Value).Grow(1).FontSize(FontSizeBody).
			FixedLineHeight(LineHeightBody).TextColor(pal.LabelPrimary).
			Placeholder(p.Placeholder).
			PlaceholderColor(pal.LabelTertiary).Label(p.Label)
		if p.Field != nil {
			p.Field(field)
		}
		if p.Disabled {
			field = field.Disabled(true).Cursor(ui.CursorNotAllowed)
		}
	})
	if field.Focused() && !p.Invalid {
		stroke = pal.StateBusinessPrimary
	}
	wrap = wrap.BorderColor(stroke)
	if p.Disabled {
		wrap = wrap.Opacity(0.5)
	}
	if p.Value != nil && field.Changed() && p.OnChange != nil {
		p.OnChange(*p.Value)
	}
	return wrap
}
