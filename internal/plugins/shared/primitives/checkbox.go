package primitives

import "github.com/egoist/mygo/ui"

// CheckboxProps is the IR attribute subset Checkbox reads.
//
// Checkbox.tsx takes `checked`, `onChange`, `label`, `disabled` and `title`;
// the IR node carries them by the same names, and Checked points at the state
// the caller owns (the runtime keeps it per plugin instance).
type CheckboxProps struct {
	// Checked is "checked", the current state the box draws and toggles.
	Checked *bool
	// Label is "label", the visible and accessible label.
	Label string
	// Disabled is "disabled": the control refuses changes and fades to 0.5.
	Disabled bool
	// Title is "title", the hover text.
	Title string
	// OnChange is "onChange", called with the state the click or Space asks
	// for, after Checked has taken it.
	OnChange func(next bool)
}

// Checkbox renders ui-primitives/src/Checkbox.tsx.
//
// The control is a 16 DIP box with 4 DIP corners and a 0.5 DIP `border-l4`
// stroke over `bg-layer-1`; checked, it fills with the brand color and shows
// the official 12 DIP check glyph in `label-primary-foreground`. The label sits
// 8 DIPs after the box at 14/20 in `label-primary`, and the whole row is the
// click target. Space toggles it while it holds the keyboard focus, as the
// native `<input type="checkbox">` does; disabled fades the row to 0.5.
func Checkbox(c *ui.Context, pal Palette, p CheckboxProps) ui.Element {
	checked := false
	if p.Checked != nil {
		checked = *p.Checked
	}
	b := ui.CheckboxBase(c, p.Checked).Shrink(0).Gap(8).
		FontSize(FontSizeBody).FixedLineHeight(LineHeightBody).
		TextColor(pal.LabelPrimary).Label(p.Label)
	if p.Disabled {
		b = b.Disabled(true).DimDisabled(false).Opacity(0.5).Cursor(ui.CursorNotAllowed)
	} else {
		b = b.Cursor(ui.CursorPointer)
	}
	if p.Title != "" {
		b = b.Tooltip(p.Title)
	}
	b.Children(func() {
		box := ui.Box(c).Size(CheckboxBox, CheckboxBox).Shrink(0).
			Radius(RadiusXS).Center().Border(0.5, pal.BorderL4).
			Background(pal.BgLayer1)
		if checked {
			box = box.Border(0.5, pal.BrandPrimary).Background(pal.BrandPrimary)
		}
		box.Children(func() {
			if checked {
				checkMark(c, CheckboxMark, pal.LabelPrimaryForeground)
			}
		})
		ui.Text(c, p.Label)
	})
	if p.Checked != nil && b.Changed() && p.OnChange != nil {
		p.OnChange(*p.Checked)
	}
	return b
}
