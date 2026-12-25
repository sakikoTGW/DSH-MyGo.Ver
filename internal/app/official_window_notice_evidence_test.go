package app

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestBackgroundNoticeDialogFitsAndCapturesThemes(t *testing.T) {
	resetWindowChromeForNoticeTest(t)
	dir := t.TempDir()
	if !shellWindow.beginBackgroundNotice(dir) {
		t.Fatal("notice did not open")
	}
	a := &desktop{settings: settingsState{locale: "zh-CN"}}
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		a.backgroundNoticeView(c)
	}, 520, 420)
	view.SetLocale("zh-CN")
	out := filepath.Join(".cache", "native-sidebar-window-fix", "dialog")
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	var panelPixels [2][4]uint8
	for _, tc := range []struct {
		name string
		dark bool
	}{{"light", false}, {"dark", true}} {
		view := ui.NewTester(func(c *ui.Context) {
			if tc.dark {
				c.SetTheme(workbenchTheme)
			} else {
				c.SetTheme(ui.LightTheme())
			}
			a.backgroundNoticeView(c)
		}, 520, 420)
		view.SetLocale("zh-CN")
		view.Frame()
		if !view.HasText("正在运行的任务不会中断") {
			t.Fatalf("%s notice body missing: %v", tc.name, view.Texts())
		}
		button, ok := view.Find("确认")
		if !ok || button.X < 0 || button.Y < 0 || button.X+button.W > 520 || button.Y+button.H > 420 {
			t.Fatalf("%s confirm bounds = %+v, want inside 520x420", tc.name, button)
		}
		panel := view.Image().RGBAAt(60, 150)
		pixel := [4]uint8{panel.R, panel.G, panel.B, panel.A}
		if tc.dark {
			panelPixels[1] = pixel
		} else {
			panelPixels[0] = pixel
		}
		file, err := os.Create(filepath.Join(out, "background-notice-"+tc.name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(file, view.Image()); err != nil {
			file.Close()
			t.Fatal(err)
		}
		if err := file.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if panelPixels[0] == panelPixels[1] {
		t.Fatalf("light and dark notice panel pixels are identical: %v", panelPixels[0])
	}
}
