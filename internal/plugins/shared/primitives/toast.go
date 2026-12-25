package primitives

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// ToastTone is `tone`: the warning banner, or the success one.
type ToastTone string

// The tones of Toast.tsx.
const (
	// ToastWarning keeps the icon seat in the warning tint.
	ToastWarning ToastTone = ""
	// ToastSuccess shows the circled check in the success color.
	ToastSuccess ToastTone = "success"
)

// Toast hold and fade durations, from Toast.tsx `HOLD_MS` and `FADE_MS`.
const (
	DefaultToastHold = 3000 * time.Millisecond
	ToastFade        = 1000 * time.Millisecond
)

// toastFrame is how often the banner asks for a frame while it fades.
const toastFrame = 16 * time.Millisecond

// ToastAction is one inline action of a toast, as Toast.tsx's `actions` entry:
// an optional connective `prefix` and the clickable `label`.
type ToastAction struct {
	// Prefix is the connective text before the action, such as a comma.
	Prefix string
	// Label is the action's text.
	Label string
	// OnClick runs when the action is pressed.
	OnClick func()
}

// ToastProps is the IR attribute subset Toast reads.
type ToastProps struct {
	// Text is "text", the banner copy.
	Text string
	// Tone is "tone": warning (default) or success.
	Tone ToastTone
	// Hold is "holdMs": how long the banner stays at full opacity before it
	// fades. Zero uses 3000ms.
	Hold time.Duration
	// Actions are "actions": the inline actions continuing the sentence.
	Actions []ToastAction
	// OnDone is "onDone", called once the fade completes; unmount the banner
	// there.
	OnDone func()
	// Static renders the banner with no clock: full opacity, no fade and no
	// OnDone. The IR node carries no `onDone` event for the renderer in
	// Renderers to unmount the banner from, so that path renders it static.
	Static bool
}

// Toast renders ui-primitives/src/Toast.tsx.
//
// A banner at the top of the layer, centered, 40 DIP from its top edge: 12/16
// DIP padding, 16 DIP corners, `toast-bg` with `toast-label` text at 14/22, a
// 10 DIP gap to the icon seat and the `--dsw-shadow-lv3` shadow. It holds for
// Hold, fades over 1 second, then calls OnDone. The banner itself takes no
// pointer input, as the stylesheet's `pointer-events: none` does; its actions
// do. Static skips the clock and keeps the banner at full opacity.
//
// Build it inside an overlay layer (`ui.Overlay`), as the official component
// portals to the body. The actions are laid out after the text instead of
// flowing inside the sentence, because native text does not host controls
// mid-line; that difference is recorded as partial in primitives.md.
//
// Build it inside an overlay layer (`ui.Overlay`), as the official component
// portals to the body. The actions are laid out after the text instead of
// flowing inside the sentence, because native text does not host controls
// mid-line; that difference is recorded as partial in primitives.md.
func Toast(c *ui.Context, pal Palette, p ToastProps) ui.Element {
	hold := p.Hold
	if hold <= 0 {
		hold = DefaultToastHold
	}
	layer := ui.Row(c).Absolute().Top(ToastTop).Left(0).Right(0).
		Justify(ui.Center).IgnoreInput(true).Role(ui.RoleAlert)
	opacity := float32(1)
	if !p.Static {
		opacity = toastOpacity(c, layer, hold, p.OnDone)
	}
	layer.Children(func() {
		banner := ui.Row(c).Shrink(0).Gap(10).Padding(12, 16).Radius(RadiusLG).
			Background(pal.ToastBg).TextColor(pal.ToastLabel).FontSize(FontSizeBody).
			FixedLineHeight(LineHeightBody).MaxWidth(ToastMaxWidth).Opacity(opacity).
			Shadow(0, 0, 1, 0, ui.RGBA(0, 0, 0, 0.2)).
			Shadow(0, 12, 32, 0, ui.RGBA(0, 0, 0, 0.08))
		banner.Children(func() {
			if p.Tone == ToastSuccess {
				checkMark(c, 16, pal.StateSuccessPrimary)
			}
			body := ui.Row(c).Gap(3).Shrink(1).AlignItems(ui.Center)
			body.Children(func() {
				ui.Text(c, p.Text)
				for _, action := range p.Actions {
					if action.Prefix != "" {
						ui.Text(c, action.Prefix)
					}
					label, onClick := action.Label, action.OnClick
					button := ui.ButtonBase(c).Shrink(0).Padding(0).Radius(RadiusXS).
						Label(label).Cursor(ui.CursorPointer)
					button.Children(func() {
						ui.Text(c, label).TextColor(pal.ToastAction)
					})
					if onClick != nil && button.Clicked() {
						onClick()
					}
				}
			})
		})
	})
	return layer
}

// toastOpacity advances the banner's clock: full opacity during the hold, then
// falling over ToastFade to nothing, when onDone runs. The stylesheet's
// `dsh-toast-fade` ends at opacity 0, and the banner stays there until its owner
// unmounts it; asking for no frame after the fade keeps an unmounted-owner bug
// from repainting forever.
func toastOpacity(c *ui.Context, layer ui.Element, hold time.Duration, onDone func()) float32 {
	start := ui.Local(layer, "toast-start", func() time.Time { return c.Now() })
	elapsed := c.Now().Sub(*start)
	switch {
	case elapsed >= hold+ToastFade:
		if onDone != nil {
			onDone()
		}
		return 0
	case elapsed > hold:
		c.After(toastFrame)
		return 1 - float32(elapsed-hold)/float32(ToastFade)
	default:
		c.After(hold - elapsed)
		return 1
	}
}
