package app

import (
	"fmt"
	"sync"

	"github.com/egoist/mygo/ui"
)

var (
	composerStatusRingCache [2]*ui.SVG
	composerStatusRingOnce  [2]sync.Once
)

// composerStatusRing is StateDot's 14px ongoing track and arc, with the
// rotation driven by the native UI animation clock.
func composerStatusRing(dark bool) *ui.SVG {
	index := 0
	color := "#81858c"
	if dark {
		index = 1
		color = "#adb2b8"
	}
	composerStatusRingOnce[index].Do(func() {
		markup := fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><g><circle cx="12" cy="12" r="9.5" fill="none" stroke="%s" stroke-width="2" opacity=".25"/><circle cx="12" cy="12" r="9.5" fill="none" stroke="%s" stroke-width="2" stroke-linecap="round" stroke-dasharray="12 150"/></g></svg>`, color, color)
		composerStatusRingCache[index], _ = ui.ParseSVG([]byte(markup))
	})
	return composerStatusRingCache[index]
}

// composerContextSurface applies the Windows composer dock's translucent menu
// material and panel elevation (design-platform.css, GoalBar/TodoPanel CSS).
func composerContextSurface(c *ui.Context, panel ui.Element, radius float32) ui.Element {
	panel.Radius(radius).Background(settingsMenuFill(c)).BackdropBlur(settingsMenuBackdropBlur)
	return panel.
		Shadow(0, 0, 0, 0.5, settingsMenuStroke(c)).
		Shadow(0, 3, 8, 0, ui.RGBA(0, 0, 0, 0.03)).
		Shadow(0, 0, 16, 0, ui.RGBA(0, 0, 0, 0.02)).
		Clip()
}
