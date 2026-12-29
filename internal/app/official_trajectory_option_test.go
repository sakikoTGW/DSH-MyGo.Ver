package app

import (
	"encoding/json"
	"fmt"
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

func TestTrajectoryOptionRollbackAndWorkspace(t *testing.T) {
	for _, width := range []int{400, 760} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			a := &desktop{stateDir: t.TempDir(), draft: "还没写完的说明"}
			a.loadClientPreferences()
			off := false
			a.settings.sessionNotifications = &off
			a.settings.codeView = &off
			v := ui.NewTesterWith(func(c *ui.Context) {
				c.Root().Background(c.Theme().Background)
				ui.Column(c).FillWidth().Padding(12, 20).Children(func() {
					a.settingsTrajectoryRow(c)
					a.settingsSessionNotifications(c)
				})
			}, width, 260, ui.TesterOptions{Dark: width == 400, Preferences: ui.Preferences{ReduceMotion: true}})
			v.SetLocale("zh-CN")
			v.Frame()
			toggle := func() {
				settingsPagesToggle(t, v, "始终显示轨迹")
				v.Frame()
			}
			toggle()
			a.switchWorkspaceServices(nil)
			a.settings.namespaces = []settingsNamespaceView{{NS: "ui-settings", Value: json.RawMessage(`{"enabled":false}`)}}
			a.HostRunCommand("mygo.trajectory.show", "")
			a.trajectoryFocus = "trace-1"
			a.syncOfficialClientPreferences()
			if !a.trajectoryVisible() || a.activeTab != "trajectory" || a.codeViewEnabled() || a.settings.developerTools || a.sessionNotificationsEnabled() {
				t.Fatal("lost local options across workspace/Host refresh or changed the official setting")
			}
			v.Frame()
			if sw, ok := v.AccessByRole(ui.RoleSwitch, "始终显示轨迹"); !ok || !sw.Checked {
				t.Fatal("settings no longer reflect the saved option", sw)
			}
			saveInteractionParityImage(t, fmt.Sprintf("trajectory-option-%d", width)+".png", v)
			dir := a.stateDir
			a.stateDir = a.preferencesPath() // an existing file cannot be a parent directory
			toggle()
			if !a.trajectoryVisible() || a.trajectoryFocus != "trace-1" || !a.settings.trajectorySaveFailed || a.activeTab != "trajectory" {
				t.Fatal("failed save must preserve the open trajectory")
			}
			a.stateDir = dir
			toggle()
			fresh := &desktop{stateDir: dir}
			fresh.loadClientPreferences()
			if a.trajectoryVisible() || a.activeTab != "" || a.trajectoryFocus != "" || a.settings.trajectorySaveFailed ||
				fresh.trajectoryVisible() || fresh.sessionNotificationsEnabled() || a.draft != "还没写完的说明" {
				t.Fatal("retry lost desktop preferences or draft, or failed to close the hidden tab")
			}
		})
	}
}
