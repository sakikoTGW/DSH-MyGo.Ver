package app

import (
	"encoding/json"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestSettingsAppearanceFitsNarrowDialog(t *testing.T) {
	for _, width := range []int{520, 600, 900} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			a := settingsSelectsFixture(t)
			v := ui.NewTester(func(c *ui.Context) { c.SetTheme(workbenchTheme); a.settingsDialogView(c) }, width, 600)
			v.SetLocale("zh-CN")
			v.Frame()
			for _, name := range []string{"浅色", "深色", "跟随系统"} {
				el, ok := v.AccessByRole(ui.RoleToggleButton, name)
				if !ok || el.Offscreen || el.Bounds.W < 60 || el.Bounds.H < 80 || el.Bounds.X+el.Bounds.W > float32(width) {
					t.Errorf("%s is clipped: %+v", name, el)
				}
			}
			if dir := os.Getenv("MYGO_UX_FIX_EVIDENCE"); dir != "" {
				f, err := os.Create(filepath.Join(dir, fmt.Sprintf("settings-%d.png", width)))
				if err != nil {
					t.Fatal(err)
				}
				defer f.Close()
				if err := png.Encode(f, v.Image()); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestSettingsAppearanceNarrowClickWritesPreference(t *testing.T) {
	a := settingsSelectsFixture(t)
	// The fixture stores preferences under t.TempDir and has no connected Host.
	v := ui.NewTester(func(c *ui.Context) { c.SetTheme(workbenchTheme); a.settingsDialogView(c) }, 520, 600)
	v.SetLocale("zh-CN")
	v.Frame()
	if err := v.Click("跟随系统"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	data, err := os.ReadFile(filepath.Join(a.stateDir, "client-preferences.json"))
	if err != nil {
		t.Fatal(err)
	}
	var preferences struct {
		Theme string `json:"theme"`
	}
	if err := json.Unmarshal(data, &preferences); err != nil {
		t.Fatal(err)
	}
	if preferences.Theme != "system" {
		t.Fatalf("saved theme = %q, want system", preferences.Theme)
	}
	if got := a.settings.drafts["ui-theme"]["preference"]; got != "system" {
		t.Fatalf("staged preference = %v", got)
	}
}
