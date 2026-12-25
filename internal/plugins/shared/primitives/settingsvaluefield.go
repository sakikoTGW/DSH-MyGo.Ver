package primitives

import "github.com/egoist/mygo/ui"

// SettingsValueFieldProps is the IR attribute subset SettingsValueField reads.
//
// SettingsValueField in settings-form/fields.tsx renders one staged value: a
// label, the text input that stages the draft, and one line under it holding
// either the invalid message or the hint. The IR node carries `id`, `label`,
// `hint`, `placeholder`, `disabled`, `invalid`, `invalidLabel`, `overridden`,
// `overriddenLabel`, `resetLabel` and `numeric`; its `text` arrives through the
// spread the owner builds the field's props from.
type SettingsValueFieldProps struct {
	// ID is "id", the element id the label is associated with.
	ID string
	// Label is "label", the visible name of the field.
	Label string
	// Text is "text", the draft text; the field edits it in place.
	Text *string
	// Hint is "hint", the one-line explanation under the control.
	Hint string
	// Placeholder is "placeholder", shown while the draft is empty.
	Placeholder string
	// Disabled is "disabled": the field takes no input, as a read-only
	// document or an unavailable namespace shows.
	Disabled bool
	// Invalid is "invalid": the draft is not a value the field accepts.
	Invalid bool
	// InvalidLabel is "invalidLabel", shown in place of the hint while the
	// draft is invalid.
	InvalidLabel string
	// Overridden is "overridden": saving would leave a user-layer entry.
	Overridden bool
	// OverriddenLabel is "overriddenLabel", the copy of the overridden badge.
	OverriddenLabel string
	// ResetLabel is "resetLabel", the copy of the reset that stages a clear.
	ResetLabel string
	// Divider draws the `.field + .field` hairline above the field. The
	// stylesheet keys it off the field's position among its siblings, which
	// no IR attribute carries, so the caller states it.
	Divider bool
	// OnEdit is "onEdit", run with the staged draft after the user changes it.
	OnEdit func(text string)
	// OnReset is "onReset", run by the reset that stages a clear.
	OnReset func()
}

// SettingsValueField renders ui-primitives/src/settings-form/fields.tsx's
// SettingsValueField.
//
// Geometry and colors follow settings-form/fields.module.css: a column with a
// 6 DIP gap and 12 DIPs of vertical padding, the label at 13/20 weight 500 in
// `label-primary` with 8 DIPs to the overridden badge and its reset, the field
// 34 DIPs tall with 12 DIPs of side padding, a 0.5 DIP `border-l4` stroke, 12
// DIP corners and `bg-layer-3` over 13/20 `label-primary` text, and the message
// line at 12/18 in `label-tertiary` — or in `state-error-primary` while the
// draft is invalid, when the stroke turns to `state-error-primary` too and the
// control reads invalid to assistive technology. The stroke turns to
// `state-business-primary` while the field holds the focus. A disabled field
// keeps its frame and reads in `label-tertiary`.
//
// Differences from the official component: the `help` disclosure beside the
// label takes its rules from a plugin's own `help` prop, which the IR does not
// carry, so it is not drawn; the stylesheet's sibling hairline is a prop here
// (Divider), because a native field cannot see its siblings; and the IR binds
// no event for `onReset`, so the renderer in Renderers draws the reset control
// without a handler.
func SettingsValueField(c *ui.Context, pal Palette, p SettingsValueFieldProps) ui.Element {
	text := p.Text
	if text == nil {
		// The native text input edits through the pointer, so a nil one would
		// fail the frame; an empty draft renders and still reports its edits.
		text = new(string)
	}
	field := ui.Column(c).Shrink(0).Gap(SettingsFieldGap).
		Padding(SettingsFieldPadY, 0)
	var input ui.Element
	field.Children(func() {
		if p.Divider {
			ui.Box(c).FillWidth().Height(0.5).Shrink(0).Background(pal.BorderL2)
		}
		head := ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(0).FillWidth()
		head.Children(func() {
			group := ui.Row(c).Gap(4).AlignItems(ui.Center).Grow(1).Shrink(1)
			group.Children(func() {
				ui.Text(c, p.Label).Shrink(1).FontSize(FontSizeLabel).
					FixedLineHeight(LineHeightLabel).FontWeight(500).
					TextColor(pal.LabelPrimary)
			})
			if p.Overridden {
				badges := ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(0)
				badges.Children(func() {
					if p.OverriddenLabel != "" {
						tagBadge(c, pal, p.OverriddenLabel)
					}
					if p.ResetLabel != "" {
						settingsResetControl(c, pal, p)
					}
				})
			}
		})
		stroke := pal.BorderL4
		if p.Invalid {
			stroke = pal.StateErrorPrimary
		}
		textColor := pal.LabelPrimary
		if p.Disabled {
			textColor = pal.LabelTertiary
		}
		input = ui.TextInputBase(c, text).Height(SettingsInputHeight).
			Padding(0, SettingsInputPadX).Radius(RadiusMD).Border(0.5, stroke).
			Background(pal.BgLayer3).FontSize(FontSizeLabel).
			FixedLineHeight(LineHeightLabel).TextColor(textColor).
			Placeholder(p.Placeholder).PlaceholderColor(pal.LabelTertiary).
			Label(p.Label).Invalid(p.Invalid)
		if p.Disabled {
			input = input.Disabled(true).Cursor(ui.CursorNotAllowed)
		}
		// `:focus-visible` keeps the stroke in the business color; the
		// stylesheet's error stroke wins over it.
		if input.Focused() && !p.Invalid {
			input = input.BorderColor(pal.StateBusinessPrimary)
		}
		message, messageColor := p.Hint, pal.LabelTertiary
		if p.Invalid {
			message, messageColor = p.InvalidLabel, pal.StateErrorPrimary
		}
		if message != "" {
			ui.Text(c, message).IgnoreInput(true).Cache().FontSize(FontSizeSmall).
				FixedLineHeight(LineHeightSmall).TextColor(messageColor)
		}
	})
	if input.Changed() && p.OnEdit != nil {
		p.OnEdit(*text)
	}
	return field
}

// settingsResetControl draws `.reset`: the quiet control that stages a clear so
// the field re-inherits the layer under it.
func settingsResetControl(c *ui.Context, pal Palette, p SettingsValueFieldProps) ui.Element {
	reset := ui.ButtonBase(c).Shrink(0).Padding(0).Radius(RadiusXS).
		FontSize(FontSizeSmall).FixedLineHeight(LineHeightSmall).Label(p.ResetLabel)
	color := pal.LabelSecondary
	switch {
	case p.Disabled:
		reset = reset.Disabled(true).DimDisabled(false).Cursor(ui.CursorNotAllowed)
	case reset.Hovered():
		color = pal.LabelPrimary
	}
	reset = reset.Children(func() {
		ui.Text(c, p.ResetLabel).TextColor(color)
	})
	if !p.Disabled && p.OnReset != nil && reset.Clicked() {
		p.OnReset()
	}
	return reset
}

// tagBadge draws the `neutral` tone of ui-primitives/src/Tag.tsx, which the
// field shows for an overridden value: a capsule at 11/17 with 1 DIP of
// vertical and 8 DIPs of side padding, weight 500, filled with
// `bg-module-platform` in `label-secondary`.
func tagBadge(c *ui.Context, pal Palette, label string) ui.Element {
	badge := ui.Row(c).Shrink(0).Padding(SettingsTagPadY, SettingsTagPadX).
		Radius(RadiusPanel).Background(pal.BgModulePlatform).AlignItems(ui.Center)
	badge.Children(func() {
		ui.Text(c, label).IgnoreInput(true).Cache().FontSize(FontSizeCaption).
			FixedLineHeight(LineHeightTag).FontWeight(500).
			TextColor(pal.LabelSecondary)
	})
	return badge
}
