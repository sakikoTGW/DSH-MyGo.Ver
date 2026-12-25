package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestPocketGlassSurfaces(t *testing.T) {
	s := shelfDesktopFixture(t)
	s.launchPocket()
	p := &s.pocket
	p.layout.Detached = true
	for _, page := range []string{"home", "dock", "shelf", "favorites", "prompts", "music", "deck"} {
		t.Run(page, func(t *testing.T) {
			switch page {
			case "dock":
				s.selectPocketPage("home")
				s.compact = true
			case "deck":
				s.selectPocketPage("music")
				p.deck = true
			default:
				s.selectPocketPage(page)
			}
			w, h := s.pocketWidth(), s.pocketHeight()
			v := ui.NewTester(s.view, w, h)
			for _, mode := range []string{"light", "dark", "contrast", "opaque"} {
				s.app.settings.theme = "dark"
				if mode == "light" {
					s.app.settings.theme = mode
				}
				v.SetPreferences(ui.Preferences{TextScale: 1, HighContrast: mode == "contrast", ReduceTransparency: mode == "opaque"})
				v.Frame()
				img := v.Image()
				if img.RGBAAt(0, 0).A != 0 || img.RGBAAt(w-1, h-1).A != 0 {
					t.Fatalf("%s leaked into the corner", mode)
				}
				body := img.RGBAAt(w-5, h/2).A
				opaque := mode == "contrast" || mode == "opaque"
				if body == 0 || (body == 255) != opaque {
					t.Fatalf("%s: unexpected surface alpha %d", mode, body)
				}
			}
		})
	}
}

func TestPocketGlassInputFocus(t *testing.T) {
	s := shelfDesktopFixture(t)
	s.launchPocket()
	s.pocket.layout.Detached = true
	s.selectPocketPage("prompts")
	v := ui.NewTester(s.view, shelfWidth, shelfHeight)
	shelfClick(t, v, "新建")
	v.Frame()
	shelfClick(t, v, "内容")
	v.Type("保留这段尚未保存的提示词")
	v.Frame()
	field, ok := v.Find("内容")
	if !ok || field.H < 50 {
		t.Fatal("editor unavailable", field)
	}
	x, y := int(field.X+field.W/2), int(field.Y+field.H/2)
	if a := v.Image().RGBAAt(x, y).A; a == 255 || a == 0 {
		t.Fatalf("glass editor alpha %d", a)
	}
	v.SetPreferences(ui.Preferences{TextScale: 1, ReduceTransparency: true})
	v.Frame()
	if r, ok := v.Find("内容"); !ok || r != field || v.Image().RGBAAt(x, y).A != 255 || s.entry.Text != "保留这段尚未保存的提示词" {
		t.Fatalf("fallback changed the editor: %+v -> %+v", field, r)
	}
	v.Type("。")
	if s.entry.Text != "保留这段尚未保存的提示词。" {
		t.Fatalf("lost focus after changing transparency: %s", s.entry.Text)
	}
}

func TestPocketGlassBackdrop(t *testing.T) {
	height := float32(shelfHeight)
	v := ui.NewTester(func(c *ui.Context) {
		c.Root().Background(ui.Transparent)
		ui.Box(c).Absolute().Left(8).Top(8).Size(220, height).Radius(0, 18, 18, 18).Material(pocketBackdrop{})
	}, 240, shelfHeight+16)
	if img := v.Image(); img.RGBAAt(9, 9).A == 0 || img.RGBAAt(226, 9).A != 0 || img.RGBAAt(160, 260).A == 0 {
		t.Fatal("drawer backdrop escaped its contour")
	}
	height = shelfBarHeight
	v.Frame()
	if img := v.Image(); img.RGBAAt(120, 26).A == 0 || img.RGBAAt(160, 260).A != 0 {
		t.Fatal("stale glass after fold")
	}
}
