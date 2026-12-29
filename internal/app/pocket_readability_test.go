package app

import (
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestPocketReadingAreaBlocksBackgroundText(t *testing.T) {
	// The two zero values are only presence markers for hasPocketBackdrop.
	// Render the material alone, with no native windows or desktop capture.
	s := &shelfController{app: &desktop{window: &mygo.Window{}}, window: &mygo.Window{}}
	p := &s.pocket
	p.last = mygo.Rectangle{Width: shelfWidth, Height: shelfHeight}
	for _, theme := range []*ui.Theme{ui.LightTheme(), ui.DarkTheme()} {
		v := ui.NewTester(func(c *ui.Context) {
			c.SetTheme(theme)
			c.Root().Background(ui.Transparent)
			s.pocketFrame(c)
		}, shelfWidth, shelfHeight)
		for _, state := range []struct {
			name, page string
			detached   bool
			moving     bool
			motion     pocketMotion
		}{
			{name: "docked"},
			{name: "floating", detached: true},
			{name: "dragging", moving: true},
			{name: "opening", motion: pocketMotion{kind: "expand", drawer: .5}},
		} {
			p.page, p.layout.Detached, p.moving, p.motion = state.page, state.detached, state.moving, state.motion
			v.Frame()
			img := v.Image()
			// Source-over with a pure black vs white desktop differs by
			// 255-alpha per channel. Include the header and bottom input.
			for y := 12; y < shelfHeight-12; y++ {
				for x := 12; x < shelfWidth-12; x++ {
					if a := img.RGBAAt(x, y).A; a < 250 {
						t.Fatalf("%s dark=%t: desktop contrast leaks through at (%d,%d), alpha=%d", state.name, theme.Dark, x, y, a)
					}
				}
			}
			mid := img.RGBAAt(shelfWidth/2, shelfHeight/2).A
			if edge := img.RGBAAt(shelfWidth/2, shelfHeight-4).A; edge >= mid || mid == 255 {
				t.Fatalf("%s dark=%t: lost translucent rim or body, alpha=%d/%d", state.name, theme.Dark, edge, mid)
			}
		}
		p.page, p.motion, p.layout.Detached = "", pocketMotion{}, true
		for _, prefs := range []ui.Preferences{{TextScale: 1, HighContrast: true}, {TextScale: 1, ReduceTransparency: true}} {
			v.SetPreferences(prefs)
			v.Frame()
			img := v.Image()
			if img.RGBAAt(shelfWidth/2, shelfHeight/2).A != 255 || img.RGBAAt(shelfWidth/2, 4).A != 255 || img.RGBAAt(0, 0).A != 0 {
				t.Fatalf("dark=%t: expected solid fallback inside rounded outline for %+v", theme.Dark, prefs)
			}
		}
	}
}
