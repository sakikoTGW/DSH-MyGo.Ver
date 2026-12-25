package primitives

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// switchThumbTravel is how long the thumb takes to slide, from
// Switch.module.css `.thumb { transition: transform 120ms ease }`.
var switchThumbTravel = ui.Animation{Duration: 120 * time.Millisecond}

// SwitchProps is the IR attribute subset Switch reads.
//
// Switch.tsx is a `<button role="switch">` with no visible label: `label` is
// its accessible name and `title` its hover text.
type SwitchProps struct {
	// On is "checked", the state the track shows; it is fully controlled.
	On *bool
	// Label is "label", the accessible name.
	Label string
	// Disabled is "disabled": the control refuses input and fades to 0.5.
	Disabled bool
	// Title is "title", the hover text, typically why the switch is locked.
	Title string
	// OnChange is "onChange", called with the state the click asks for, after
	// On has taken it.
	OnChange func(next bool)
}

// Switch renders ui-primitives/src/Switch.tsx.
//
// A 36×20 DIP capsule with a 16 DIP round thumb inset 2 DIPs: the track is
// `border-l3` while off and the brand color while on, the thumb is
// `switch-thumb` while off and `label-primary-foreground` while on, and it
// slides 16 DIPs over 120ms as the stylesheet transitions it. Space toggles it
// while it holds the keyboard focus.
func Switch(c *ui.Context, pal Palette, p SwitchProps) ui.Element {
	on := false
	if p.On != nil {
		on = *p.On
	}
	b := ui.SwitchBase(c, p.On).Size(SwitchWidth, SwitchHeight).Padding(2).
		Radius(999).Label(p.Label)
	if on {
		b = b.Background(pal.BrandPrimary)
	} else {
		b = b.Background(pal.BorderL3)
	}
	if p.Disabled {
		b = b.Disabled(true).DimDisabled(false).Opacity(0.5).Cursor(ui.CursorNotAllowed)
	} else {
		b = b.Cursor(ui.CursorPointer)
	}
	if p.Title != "" {
		b = b.Tooltip(p.Title)
	}
	b.Children(func() {
		thumb := ui.Box(c).Size(SwitchThumb, SwitchThumb).Shrink(0).Radius(999)
		if on {
			thumb = thumb.Background(pal.LabelPrimaryForeground).
				Translate(thumb.AnimateTo("switch-thumb", SwitchWidth-SwitchThumb-4, switchThumbTravel), 0)
		} else {
			thumb = thumb.Background(pal.SwitchThumb).
				Translate(thumb.AnimateTo("switch-thumb", 0, switchThumbTravel), 0)
		}
	})
	if p.On != nil && b.Changed() && p.OnChange != nil {
		p.OnChange(*p.On)
	}
	return b
}
