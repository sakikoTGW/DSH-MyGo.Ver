package app

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestSettingsCodeViewTracksConfirmedHostValue(t *testing.T) {
	a := nativeViewFixture()
	a.stateDir = t.TempDir()
	a.admin.connecting = true
	a.settings.loaded, a.settings.writable, a.settings.presetsLoaded = true, true, true
	a.settings.namespaces = []settingsNamespaceView{{NS: "ui-settings", Revision: 1, Value: json.RawMessage(`{"enabled":false}`)}}
	a.syncOfficialClientPreferences()
	v := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Children(func() {
			a.settingsCodeViewRow(c)
			a.conversationHeader(c)
		})
	}, 800, 250)
	v.SetLocale("zh-CN")
	check := func(enabled bool) {
		t.Helper()
		v.Frame()
		sw, ok := v.AccessByRole(ui.RoleSwitch, "显示代码工作视图")
		_, tab := v.AccessByRole(ui.RoleButton, "轨迹")
		if !ok || sw.Checked != enabled || tab != enabled || a.settings.developerTools {
			t.Fatalf("expected code view %v, switch=%+v tab=%v developer tools=%v", enabled, sw, tab, a.settings.developerTools)
		}
	}
	toggle := func() adminRequest {
		t.Helper()
		sw, ok := v.AccessByRole(ui.RoleSwitch, "显示代码工作视图")
		if !ok || sw.Disabled {
			t.Fatalf("switch unavailable: %+v", sw)
		}
		v.ClickAt(sw.Bounds.X+sw.Bounds.W/2, sw.Bounds.Y+sw.Bounds.H/2)
		return takeOnboardingSettingsRequest(t, a, "mutate", "ui-settings")
	}
	check(false)
	toggle().done(nil, errors.New("write refused"))
	check(false)
	request := toggle()
	if a.codeViewEnabled() {
		t.Fatal("draft enabled trajectory before the Host replied")
	}
	request.done(json.RawMessage(`{"ns":"ui-settings","revision":2,"value":{"enabled":true}}`), nil)
	check(true)
	reopened := &desktop{stateDir: a.stateDir}
	reopened.loadClientPreferences()
	if !reopened.codeViewEnabled() || reopened.settings.developerTools {
		t.Fatal("reopening lost the accepted value or enabled interactive previews")
	}
	a.HostRunCommand("mygo.trajectory.show", "")
	if a.activeTab != "trajectory" {
		t.Fatal("trajectory command did not open the enabled tab")
	}
	toggle().done(json.RawMessage(`{"ns":"ui-settings","revision":3,"value":{"enabled":false}}`), nil)
	check(false)
	if a.activeTab != "" {
		t.Fatal("disabling code view left the trajectory tab active")
	}
	a.HostRunCommand("mygo.trajectory.show", "")
	if !a.settings.dialogOpen || a.settings.active != "general" {
		t.Fatal("disabled trajectory command did not direct the user to settings")
	}
}

func TestSettingsGeneralMissingSwitchesAreDisabledAndUnchecked(t *testing.T) {
	a := settingsSelectsFixture(t)
	a.settings.namespaces = nil
	a.admin.connecting = true
	v := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() { a.settingsGeneralConversationOptions(c) })
	}, 720, 460)
	v.SetLocale("zh-CN")
	v.Frame()
	for _, label := range []string{"显示代码工作视图", "个性化推荐"} {
		sw, ok := v.AccessByRole(ui.RoleSwitch, label)
		if !ok || !sw.Disabled || sw.Checked {
			t.Fatalf("%s unavailable state = %+v", label, sw)
		}
		v.ClickAt(sw.Bounds.X+sw.Bounds.W/2, sw.Bounds.Y+sw.Bounds.H/2)
	}
	if len(a.admin.queue) != 0 || !v.HasText("当前运行时没有提供此设置。") {
		t.Fatal("unavailable settings should explain the missing capability without sending requests")
	}
}

func TestSettingsCodeViewCommandRevealsSwitchInNarrowDialog(t *testing.T) {
	a := settingsSelectsFixture(t)
	a.settings.namespaces = []settingsNamespaceView{{NS: "ui-settings", Revision: 1, Value: json.RawMessage(`{"enabled":false}`)}}
	a.syncOfficialClientPreferences()
	a.HostRunCommand("mygo.trajectory.show", "")
	v := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		a.settingsDialogView(c)
	}, 520, 600)
	v.SetLocale("zh-CN")
	v.Frame()
	v.Frame()
	sw, ok := v.AccessByRole(ui.RoleSwitch, "显示代码工作视图")
	if !ok || sw.Offscreen || sw.Bounds.W <= 0 || sw.Bounds.H <= 0 || sw.Bounds.Y+sw.Bounds.H > 576 {
		t.Fatalf("trajectory command missed the switch: %+v", sw)
	}
}
