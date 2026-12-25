package app

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestWindowsDesktopCaptionButtonsFollowVisibleFill(t *testing.T) {
	old := railChromeBackground
	t.Cleanup(func() { railChromeBackground = old })
	a := &desktop{}
	// Start with the app-wide dark appearance over a light startup page,
	// then change the same window's surfaces without changing that appearance.
	railChromeBackground = ui.Hex("#f9fafb")
	draw := a.startupView
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(ui.DarkTheme())
		draw(c)
	}, 1024, 600)
	if a.titleButtonsTheme != mygo.ThemeLight {
		t.Fatalf("startup buttons = %q, want dark glyphs", a.titleButtonsTheme)
	}
	check := func(want mygo.ThemeSource) {
		t.Helper()
		view.Frame()
		if a.titleButtonsTheme != want {
			t.Fatalf("button theme = %q, want %q", a.titleButtonsTheme, want)
		}
	}
	draw = a.titleStrip
	for _, palette := range hostDisplayPalettes {
		railChromeBackground = ui.Hex(palette.Dark.Panel)
		check(mygo.ThemeDark)
		railChromeBackground = ui.Hex(palette.Light.Panel)
		check(mygo.ThemeLight)
	}
	// Welcome and onboarding paint their own fill, independent of the rail.
	draw = func(c *ui.Context) {
		c.SetTheme(ui.LightTheme())
		a.titleStripOn(c, ui.RGBA(24, 25, 28, .5))
	}
	check(mygo.ThemeDark)
	draw = a.titleStrip
	check(mygo.ThemeLight)
}

// Official app-frame.client.spec.tsx:236-250 keeps Windows caption controls
// mounted at both wide and narrow sizes while the collapsed column is zero.
// SidebarRoot.module.css:52-58,94-120 owns these exact caption positions.
func TestWindowsDesktopCollapsedColumnKeepsCaptionControlsWithoutARail(t *testing.T) {
	for _, frameWidth := range []int{520, 767, 900, 1024, 1920} {
		t.Run(fmt.Sprint(frameWidth), func(t *testing.T) {
			a := nativeViewFixture()
			a.sidebarCollapsed = true
			var column float32
			view := ui.NewTester(func(c *ui.Context) {
				a.view(c)
				column = a.sidebarWidth(c)
			}, frameWidth, 820)
			view.SetLocale("zh-CN")
			if column != 0 {
				t.Fatalf("collapsed desktop sidebar track=%v, want 0", column)
			}
			for _, hidden := range []string{"账号菜单", "打开项目文件夹 · Ctrl+O", "视图选项"} {
				if _, ok := view.Find(hidden); ok {
					t.Errorf("collapsed desktop still mounts sidebar control %q", hidden)
				}
			}
			toggle, ok := view.Find("展开侧边栏")
			if !ok || toggle.X != 12 || toggle.Y != 6 || toggle.W != 28 || toggle.H != 28 {
				t.Fatalf("caption reopen=%+v present=%v; want x12,y6,28x28", toggle, ok)
			}
			newSession, ok := view.Find("新会话")
			if !ok || newSession.X != 48 || newSession.Y != 6 || newSession.W != 28 || newSession.H != 28 {
				t.Fatalf("caption new-session=%+v present=%v; want x48,y6,28x28", newSession, ok)
			}
			menu, ok := view.Find("应用")
			if !ok || menu.X != 84 {
				t.Fatalf("collapsed menubar=%+v present=%v; want x84", menu, ok)
			}
			if err := view.Click("展开侧边栏"); err != nil {
				t.Fatal(err)
			}
			view.Frame()
			if column != 280 {
				t.Fatalf("caption reopened column=%v, want default280", column)
			}
			if _, ok := view.Find("账号菜单"); !ok {
				t.Fatalf("caption reopen did not mount the sidebar: %v", view.Texts())
			}
		})
	}
}

func TestWindowsDesktopNativeWindowUsesOfficialCreationDimensions(t *testing.T) {
	options := nativeMainWindowOptions(&desktop{}, false, mygo.VibrancyNone)
	// apps/desktop/src/main.ts:264-276; WindowOptions sizes are whole-window DIPs.
	if options.Width != 1280 || options.Height != 820 || options.MinWidth != 520 || options.MinHeight != 600 || options.UseContentSize {
		t.Fatalf("native window geometry=%dx%d min=%dx%d content-sized=%v; want official 1280x820, min520x600 whole-window dimensions", options.Width, options.Height, options.MinWidth, options.MinHeight, options.UseContentSize)
	}
	if options.Content == nil || options.URL != "" || options.TitleBarStyle != mygo.TitleBarHidden || options.TitleBarHeight != 40 || options.HideWindowButtons {
		t.Fatalf("main window must use native Content with the 40px OS-button caption, not a loaded URL: %+v", options)
	}
}
