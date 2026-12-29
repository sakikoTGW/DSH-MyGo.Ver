package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestTrajectoryOptionDefaultsOffAndShowTab(t *testing.T) {
	disabled := false
	a := nativeViewFixture()
	a.stateDir = t.TempDir()
	a.settings.codeView = &disabled
	a.settings.developerTools = false
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Children(func() { a.conversationHeader(c) })
	}, 800, 250)
	view.SetLocale("zh-CN")
	view.Frame()
	if _, ok := view.AccessByRole(ui.RoleButton, "轨迹"); ok {
		t.Fatal("trajectory tab appeared with code view and the option off")
	}
	a.settings.trajectoryAlways = true
	view.Frame()
	if _, ok := view.AccessByRole(ui.RoleButton, "轨迹"); !ok {
		t.Fatal("the trajectory option did not show the tab while code view is off")
	}
}

func TestTrajectoryOptionKeepsActiveTrajectoryView(t *testing.T) {
	disabled := false
	a := nativeViewFixture()
	a.stateDir = t.TempDir()
	a.settings.codeView = &disabled
	a.settings.trajectoryAlways = true
	a.activeTab = "trajectory"
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Children(func() { a.timelineView(c) })
	}, 900, 600)
	view.SetLocale("zh-CN")
	view.Frame()
	if a.activeTab != "trajectory" {
		t.Fatalf("active trajectory view fell back despite the option: %q", a.activeTab)
	}
}

func TestTrajectoryOptionPersistsAndRowSaves(t *testing.T) {
	a := settingsSelectsFixture(t)
	a.window = nil
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).FillWidth().Padding(8, 24, 24).Children(func() {
			a.settingsTrajectoryRow(c)
		})
	}, 700, 300)
	view.SetLocale("zh-CN")
	view.Frame()
	sw, ok := view.AccessByRole(ui.RoleSwitch, "始终显示轨迹")
	if !ok || sw.Disabled || sw.Checked {
		t.Fatalf("trajectory option switch = %+v, found=%v", sw, ok)
	}
	view.ClickAt(sw.Bounds.X+sw.Bounds.W/2, sw.Bounds.Y+sw.Bounds.H/2)
	view.Frame()
	if !a.settings.trajectoryAlways {
		t.Fatal("clicking the trajectory option did not enable it")
	}
	data, err := os.ReadFile(filepath.Join(a.stateDir, "client-preferences.json"))
	if err != nil {
		t.Fatal(err)
	}
	var saved map[string]any
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	if value, ok := saved["trajectoryAlways"]; !ok || value != true {
		t.Fatalf("trajectoryAlways was not saved: %#v", saved)
	}
	fresh := &desktop{stateDir: a.stateDir}
	fresh.loadClientPreferences()
	if !fresh.settings.trajectoryAlways {
		t.Fatal("the saved trajectory option was not read back")
	}
}
