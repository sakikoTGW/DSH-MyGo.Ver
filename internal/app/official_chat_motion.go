package app

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// Let the list own the anchor, including cancelling a glide on manual
// scroll, a direct jump, or a change of session. Only paint moves.
var chatFollowAnimation = ui.Animation{
	Duration: 145 * time.Millisecond,
	Ease:     ui.CubicBezier(.18, .76, .28, 1),
}

func chatTransition(c *ui.Context, e ui.Element, key string, on bool) float32 {
	var target float32
	if on {
		target = 1
	}
	if c.WindowHidden() {
		return e.Jump(key, target)
	}
	return e.AnimateTo(key, target, ui.Animation{Duration: 130 * time.Millisecond, Ease: ui.EaseOut})
}

// Press the ink, keeping the button's hit area and the text beside it still.
func composerButtonGlyph(c *ui.Context, button ui.Element, icon string, size float32, color ui.Color, enabled bool) {
	ink := glyph(c, icon, size).TextColor(color)
	if !enabled || c.Preferences().ReduceMotion || c.WindowHidden() {
		button.Jump("press", 1)
		return
	}
	var scale float32
	if button.Pressed() {
		scale = button.Jump("press", .85)
	} else {
		scale = button.AnimateTo("press", 1, ui.Animation{Duration: 110 * time.Millisecond, Ease: ui.EaseOut})
	}
	if scale != 1 {
		ink.Scale(scale, scale)
	}
}
