package primitives

import "github.com/egoist/mygo/ui"

// SettingsFormLabels is SettingsForm.tsx's `labels`: the frame's copy, from the
// owning plugin's dictionary.
type SettingsFormLabels struct {
	// Unavailable stands in place of the controls while the Host does not
	// serve the namespace.
	Unavailable string
	// ReadOnly stands over the controls while the document takes no writes.
	ReadOnly string
	// SaveFailed stands beside the save after a save the Host did not accept.
	SaveFailed string
	// Save is the save control's text.
	Save string
	// Saving is the save control's text while a save crosses the wire.
	Saving string
}

// SettingsFormState is SettingsForm.tsx's `state` (the form model's
// SettingsFormShell), reduced to the fields the frame reads.
type SettingsFormState struct {
	// Available reports whether the Host still serves the namespace; false
	// replaces the whole form with the unavailable line.
	Available bool
	// Writable reports whether the document accepts writes.
	Writable bool
	// Dirty reports a staged edit a save would write.
	Dirty bool
	// Invalid reports a staged draft the field's spec rejects.
	Invalid bool
	// Saving reports a save crossing the wire.
	Saving bool
	// Failed reports a save the Host did not accept.
	Failed bool
}

// SettingsFormProps is the IR attribute subset SettingsForm reads.
//
// The IR node carries `labels` and `state` as resolved objects and its controls
// as children; the copy and the flags are decoded into the two structs above.
// `onSave` has no IR attribute in the compiler's output, so the renderer in
// Renderers supplies the callback.
type SettingsFormProps struct {
	// Labels is "labels", the frame's copy.
	Labels SettingsFormLabels
	// State is "state", availability, writability and what a save would do.
	State SettingsFormState
	// OnSave is "onSave", run by the save control.
	OnSave func()
	// OnDiscard is "onDiscard", which the official component runs when the
	// form leaves the page. The IR has no unmount event, so the renderer
	// leaves it nil; a host that owns the page calls it.
	OnDiscard func()
	// Contents builds the plugin's controls inside the form.
	Contents func(c *ui.Context, form ui.Element)
}

// SaveBlocked reports whether the save control is inert: `!dirty || invalid ||
// saving`, as SettingsForm.tsx computes it.
func (p SettingsFormProps) SaveBlocked() bool {
	return !p.State.Dirty || p.State.Invalid || p.State.Saving
}

// SettingsForm renders ui-primitives/src/settings-form/SettingsForm.tsx.
//
// It is the frame one plugin's settings page draws under the plugin's title: an
// unavailable line when the Host stopped serving the namespace (nothing else
// renders then), otherwise the read-only notice when the document takes no
// writes, the plugin's own controls, and a footer holding the save-failure line
// and the save control.
//
// Geometry and colors follow SettingsForm.module.css: the form is a plain
// column, so the controls' own 12 DIP vertical padding and hairline separators
// (fields.module.css `.field`/`.field + .field`) do the spacing; the notices are
// 12/18 in `label-tertiary` with 12 DIPs below them; the footer is a row 16 DIPs
// below the controls with an 8 DIP gap, the failure line taking the free width
// in `state-error-primary`; the save control is 5/14 padding at 13/20 with 12
// DIP corners, a `label-primary` fill and `bg-layer-3` text, fading to 0.4 while
// it is blocked.
//
// Differences from the official component: the page's title and one-liner are
// the page's, as they are on the web; `onDiscard` has no unmount event to run
// from; and the form has no grouping or section chrome of its own, because the
// official component has none either — the field list supplies its own
// separators.
func SettingsForm(c *ui.Context, pal Palette, p SettingsFormProps) ui.Element {
	if !p.State.Available {
		return formNotice(c, pal, p.Labels.Unavailable)
	}
	form := ui.Column(c).Shrink(0)
	form.Children(func() {
		if !p.State.Writable {
			formNotice(c, pal, p.Labels.ReadOnly)
		}
		if p.Contents != nil {
			p.Contents(c, form)
		}
		footer := ui.Row(c).Shrink(0).Gap(SettingsFooterGap).AlignItems(ui.Center).
			Padding(SettingsFooterTop, 0, 0, 0)
		footer.Children(func() {
			if p.State.Failed {
				ui.Text(c, p.Labels.SaveFailed).Role(ui.RoleStatus).IgnoreInput(true).Cache().
					Grow(1).Shrink(1).FontSize(FontSizeSmall).
					FixedLineHeight(LineHeightSmall).TextColor(pal.StateErrorPrimary)
			}
			settingsSaveControl(c, pal, p)
		})
	})
	return form
}

// settingsSaveControl draws `.save`: the primary-filled control that writes the
// staged edits, disabled until there is a valid edit to write.
func settingsSaveControl(c *ui.Context, pal Palette, p SettingsFormProps) ui.Element {
	label := p.Labels.Save
	if p.State.Saving {
		label = p.Labels.Saving
	}
	blocked := p.SaveBlocked()
	save := ui.ButtonBase(c).Shrink(0).Padding(SettingsSavePadY, SettingsSavePadX).
		Radius(RadiusMD).FontSize(FontSizeLabel).FixedLineHeight(LineHeightLabel).
		Background(pal.LabelPrimary)
	if label != "" {
		save = save.Label(label)
	}
	save = save.Children(func() {
		ui.Text(c, label).TextColor(pal.BgLayer3)
	})
	if blocked {
		// The stylesheet's `:disabled` is opacity 0.4 and the default cursor;
		// the fill stays so the control keeps its place in the footer.
		save = save.Disabled(true).DimDisabled(false).Opacity(0.4).Cursor(ui.CursorNotAllowed)
	} else {
		save = save.Cursor(ui.CursorPointer)
	}
	if !blocked && p.OnSave != nil && save.Clicked() {
		p.OnSave()
	}
	return save
}

// formNotice draws the frame's `role="status"` line: `.readOnly` and
// `.unavailable` are 12/18 in `label-tertiary`, 12 DIPs above the controls.
func formNotice(c *ui.Context, pal Palette, text string) ui.Element {
	return ui.Text(c, text).Role(ui.RoleStatus).IgnoreInput(true).Cache().
		Margin(0, 0, SettingsNoticeGap, 0).FontSize(FontSizeSmall).
		FixedLineHeight(LineHeightSmall).TextColor(pal.LabelTertiary)
}
