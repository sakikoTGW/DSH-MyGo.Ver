package app

import (
	"image/color"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestBrandBadgePixels(t *testing.T) {
	// Exercise the first load even if another test already rendered the shell.
	previous := brandVariants
	brandVariants = map[string][2]*ui.SVG{}
	t.Cleanup(func() { brandVariants = previous })

	for _, tc := range []struct {
		name      string
		dark      bool
		badgeText color.RGBA
	}{
		{name: "dark", dark: true, badgeText: color.RGBA{R: 0x35, G: 0x36, B: 0x38, A: 0xff}},
		{name: "light", dark: false, badgeText: color.RGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			view := ui.NewTester(func(c *ui.Context) {
				if tc.dark {
					c.SetTheme(ui.DarkTheme())
				} else {
					c.SetTheme(ui.LightTheme())
				}
				ui.Row(c).Children(func() {
					brandWordmarkDraw(c, 24).Label("brand")
					brandWordmarkNameDraw(c, 24).Label("sidebar")
				})
			}, 360, 40)
			view.Frame()
			pixels := view.Image()
			for _, label := range []string{"brand", "sidebar"} {
				bounds, ok := view.Find(label)
				if !ok {
					t.Fatalf("%s wordmark is missing", label)
				}
				// Both viewBoxes end at x=182. Sample only the badge interior
				// so the light canvas outside it cannot count as white letters.
				right := int(bounds.X + bounds.W)
				ink := 0
				for y := int(bounds.Y) + 7; y < int(bounds.Y)+18; y++ {
					for x := right - 50; x < right-3; x++ {
						if pixels.RGBAAt(x, y) == tc.badgeText {
							ink++
						}
					}
				}
				if ink == 0 {
					t.Errorf("%s HARNESS badge text is missing in %s theme", label, tc.name)
				}
			}
		})
	}
}
