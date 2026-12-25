package primitives

import "github.com/egoist/mygo/ui"

// DialogAction is one button of a dialog's footer.
type DialogAction struct {
	// Label is the button's text and accessible name.
	Label string
	// Variant is the button's visual family, as ButtonProps.Variant.
	Variant ButtonVariant
	// OnClick runs when the button is pressed. The dialog does not close on
	// its own; the owner sets Open to false.
	OnClick func()
}

// DialogProps is the IR attribute subset Dialog reads.
//
// The official package names this component `Modal` (Modal.tsx); the IR calls
// the node `Dialog` because a plugin's dialog is the thing it renders.
type DialogProps struct {
	// Open is "open": whether the dialog shows.
	Open *bool
	// Title is "title", the header's text.
	Title string
	// Description is "description", the sentence under the title.
	Description string
	// CloseLabel is "closeLabel", the accessible name of the close button. An
	// empty value hides the button.
	CloseLabel string
	// Actions are the footer buttons, right-aligned.
	Actions []DialogAction
	// Body builds the dialog's content, between the description and the
	// footer.
	Body func(c *ui.Context, body ui.Element)
	// OnClose is "onClose", called when the backdrop, the close button or
	// Escape dismisses the dialog, after Open has been set to false.
	OnClose func()
}

// Dialog renders ui-primitives/src/Modal.tsx.
//
// The mask darkens the window with `bg-mask-1` and blocks input behind it; the
// card is 380 DIP wide with 28 DIP corners over `bg-layer-2`, the prominent
// elevation, a 20 DIP gap between its sections and 24 DIP bottom padding. The
// header is 22/24/12 DIP padded with a 16/24 title at weight 500 and a 28 DIP
// close button on 8 DIP corners; the description and body sit on 24 DIP side
// padding at 14/22; the footer's buttons are right-aligned with an 8 DIP gap.
//
// Clicking the mask and pressing Escape close the dialog, as the official
// component's dismissal does.
func Dialog(c *ui.Context, pal Palette, p DialogProps) ui.Element {
	if p.Open == nil || !*p.Open {
		return ui.Element{}
	}
	panel := ui.DialogBase(c, p.Open, func(backdrop, panel ui.Element) {
		backdrop.Background(pal.BgMask)
		panel.Column().Width(DialogWidth).MaxWidthPercent(100).Radius(RadiusPanel).
			Background(pal.BgLayer2).Padding(0, 0, 24).Gap(20).Clip().
			NoShadow().Shadow(0, 3, 8, 0, ui.RGBA(0, 0, 0, 0.04)).
			Shadow(0, 0, 20, 0, ui.RGBA(0, 0, 0, 0.05)).
			InsetShadow(0, 0, 0, 0.5, pal.BorderL3)
		if p.Title != "" || p.CloseLabel != "" {
			header := panel.Row().Gap(8).Padding(22, 24, 12).AlignItems(ui.Center)
			header.Children(func() {
				if p.Title != "" {
					ui.Text(c, p.Title).Grow(1).FontSize(FontSizeTitle).
						FontWeight(500).FixedLineHeight(LineHeightTitle).
						TextColor(pal.LabelPrimary)
				} else {
					ui.Spacer(c)
				}
				if p.CloseLabel != "" {
					close := ui.ButtonBase(c).Size(28, 28).Shrink(0).
						Radius(RadiusSM).Label(p.CloseLabel).
						Cursor(ui.CursorPointer).TextColor(pal.LabelSecondary)
					if close.Hovered() {
						close = close.Background(pal.InteractiveBgHover)
					}
					close.Children(func() { glyphBox(c, glyphClose, 16, pal.LabelSecondary) })
					if close.Clicked() {
						*p.Open = false
						if p.OnClose != nil {
							p.OnClose()
						}
					}
				}
			})
		}
		if p.Description != "" {
			ui.Text(c, p.Description).Padding(0, 24).FontSize(FontSizeBody).
				FixedLineHeight(LineHeightBody).TextColor(pal.LabelPrimary)
		}
		if p.Body != nil {
			body := ui.Column(c).Padding(0, 24).Shrink(0)
			body.Children(func() { p.Body(c, body) })
		}
		if len(p.Actions) > 0 {
			footer := ui.Row(c).Padding(0, 24).Gap(8).Justify(ui.End).Shrink(0)
			footer.Children(func() {
				for _, action := range p.Actions {
					Button(c, pal, ButtonProps{
						Label:   action.Label,
						Variant: action.Variant,
						OnClick: action.OnClick,
					})
				}
			})
		}
	})
	if p.Open != nil && !*p.Open && p.OnClose != nil {
		p.OnClose()
	}
	return panel
}
