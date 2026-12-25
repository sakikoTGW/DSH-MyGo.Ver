package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestPocketShelfBackButton(t *testing.T) {
	for _, target := range []string{"arrow", "title", "keyboard"} {
		t.Run(target, func(t *testing.T) {
			s := shelfDesktopFixture(t)
			s.selectPocketPage("shelf")
			// Isolate the header from the launcher's own “暂存板” label.
			v := ui.NewTester(func(c *ui.Context) {
				c.SetTheme(workbenchTheme)
				s.header(c)
			}, shelfWidth, 48)
			back, ok := v.Find("返回 Pocket")
			if !ok {
				t.Fatal(v.Texts())
			}
			x, y := shelfTestCenter(t, v, "暂存板")
			paste, ok := v.Find("从剪贴板暂存  Ctrl+V")
			if !ok || !v.HasText("新建") || back.X+back.W >= paste.X || x <= back.X+28 || x >= back.X+back.W {
				t.Fatalf("header layout: back=%+v title=(%v,%v) paste=%+v", back, x, y, paste)
			}
			switch target {
			case "arrow":
				v.ClickAt(back.X+14, back.Y+back.H/2)
			case "title":
				v.ClickAt((back.X+back.W+paste.X)/2, y)
				if s.pocket.page == "home" {
					t.Fatal("the window drag area triggered Back")
				}
				v.ClickAt(x, y)
			case "keyboard":
				v.Key(0, ui.KeyTab)
				if !v.Focused("返回 Pocket") {
					t.Fatal("back button did not receive keyboard focus")
				}
				v.Key(0, ui.KeyEnter)
			}
			if s.pocket.page != "home" {
				t.Fatalf("did not return to Pocket, page=%q", s.pocket.page)
			}
		})
	}
}
