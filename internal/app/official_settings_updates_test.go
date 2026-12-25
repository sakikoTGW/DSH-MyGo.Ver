package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// settingsUpdatesFixture renders the General page's 当前版本 row and the settings
// header update indicator.
func settingsUpdatesFixture(t *testing.T) *desktop {
	t.Helper()
	a := &desktop{stateDir: t.TempDir(), panel: "settings"}
	a.settings.loaded, a.settings.writable = true, true
	a.settings.active = "general"
	return a
}

// TestSettingsVersionRowIsPlainCopy pins ui-settings-general CurrentVersionRow
// (order 100): the row is a plain 「当前版本：{version}」 line with 16px vertical
// padding and no action (CurrentVersionRow.tsx:10-14, .module.css:1-7). The
// desktop update control lives in the settings header instead.
func TestSettingsVersionRowIsPlainCopy(t *testing.T) {
	a := settingsUpdatesFixture(t)
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Width(560).Children(func() { a.settingsVersionRow(c) })
	}, 600, 120)
	view.SetLocale("zh-CN")
	if !view.HasText("当前版本：") {
		t.Fatalf("version row draws no copy: %v", view.Texts())
	}
	if _, ok := view.AccessByRole(ui.RoleButton, "检查更新"); ok {
		t.Fatalf("version row must not carry an update action: %v", view.Texts())
	}
}

// TestUpdateChannelFallsBackToBuildDefault keeps a nightly build on the
// prerelease feed before the user touches the channel selector, while an
// explicit choice still wins.
func TestUpdateChannelFallsBackToBuildDefault(t *testing.T) {
	previous := defaultUpdateChannel
	t.Cleanup(func() { defaultUpdateChannel = previous })
	defaultUpdateChannel = updateChannelNightly
	a := settingsUpdatesFixture(t)
	if got := a.updateChannel(); got != updateChannelNightly {
		t.Fatalf("nightly build defaulted to %q", got)
	}
	a.settings.updateChannel = updateChannelStable
	if got := a.updateChannel(); got != updateChannelStable {
		t.Fatalf("explicit stable choice was overridden by the build default: %q", got)
	}
}

func TestUpdateChannelSelectorTracksBusyUpdateState(t *testing.T) {
	for _, tc := range []struct {
		name         string
		updateStatus string
		downloading  bool
		installing   bool
		wantDisabled bool
	}{
		{name: "idle"},
		{name: "downloading", downloading: true, wantDisabled: true},
		{name: "installing", installing: true, wantDisabled: true},
		{name: "legacy runtime installing", updateStatus: "installing", wantDisabled: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := settingsUpdatesFixture(t)
			a.settings.updateChannel = updateChannelStable
			a.settings.updateStatus = tc.updateStatus
			a.appUpdate.downloading = tc.downloading
			a.appUpdate.installing = tc.installing
			view := ui.NewTester(func(c *ui.Context) {
				c.SetTheme(workbenchTheme)
				ui.Column(c).Width(600).Children(func() { a.settingsChannelRow(c) })
			}, 640, 120)
			view.SetLocale("zh-CN")

			selector, ok := view.AccessByRole(ui.RolePopUpButton, "更新渠道")
			if !ok {
				t.Fatalf("update-channel selector missing: %v", view.AccessAll())
			}
			if selector.Disabled != tc.wantDisabled {
				t.Fatalf("selector disabled=%v, want %v", selector.Disabled, tc.wantDisabled)
			}
			if tc.wantDisabled {
				view.ClickAt(selector.Bounds.X+selector.Bounds.W/2, selector.Bounds.Y+selector.Bounds.H/2)
				if a.settings.updateChannel != updateChannelStable || a.settings.notice != "" {
					t.Fatalf("busy selector changed channel or announced success: channel=%q notice=%q", a.settings.updateChannel, a.settings.notice)
				}
			}
		})
	}
}

func TestRuntimeUpdateCheckIndicatorCannotInterruptInstall(t *testing.T) {
	previousURL := defaultAppUpdateURL
	defaultAppUpdateURL = ""
	t.Cleanup(func() { defaultAppUpdateURL = previousURL })
	t.Setenv("DSH_MYGO_APP_UPDATE_URL", "")

	a := settingsUpdatesFixture(t)
	a.settings.updateStatus = "installing" // Legacy runtime installs do not set appUpdate.installing.
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Row(c).FillWidth().Children(func() { a.settingsHeaderUpdateIndicator(c) })
	}, 600, 80)
	view.SetLocale("zh-CN")

	if err := view.Click("正在安装更新…"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if a.settings.updateStatus != "installing" {
		t.Fatalf("checking from the update indicator replaced active runtime install status with %q", a.settings.updateStatus)
	}
}

func TestSetUpdateChannelRejectsDuringLegacyRuntimeInstall(t *testing.T) {
	previousURL := defaultAppUpdateURL
	defaultAppUpdateURL = ""
	t.Cleanup(func() { defaultAppUpdateURL = previousURL })
	t.Setenv("DSH_MYGO_APP_UPDATE_URL", "")

	a := settingsUpdatesFixture(t)
	a.settings.updateChannel = updateChannelStable
	a.settings.updateLatest = "1.2.3"
	a.settings.updateStatus = "installing" // Legacy runtime installs do not set appUpdate.installing.
	a.setUpdateChannel(updateChannelNightly)

	if got := a.updateChannel(); got != updateChannelStable {
		t.Fatalf("runtime install accepted channel change to %q", got)
	}
	if a.settings.updateStatus != "installing" || a.settings.updateLatest != "1.2.3" {
		t.Fatalf("runtime install state was cleared by channel change: status=%q latest=%q", a.settings.updateStatus, a.settings.updateLatest)
	}
}

// TestSettingsHeaderUpdateIndicatorAppearsForActiveStates pins
// DesktopUpdateIndicator.tsx:70: the control is hidden while the desktop update
// state is idle and appears in the header for every other phase.
func TestSettingsHeaderUpdateIndicatorAppearsForActiveStates(t *testing.T) {
	for _, status := range []string{"checking", "downloading", "installing", "available", "ready", "failed"} {
		a := settingsUpdatesFixture(t)
		a.settings.updateStatus = status
		a.settings.updateLatest = "0.2.3"
		view := ui.NewTester(func(c *ui.Context) {
			c.SetTheme(workbenchTheme)
			ui.Row(c).FillWidth().Children(func() { a.settingsHeaderUpdateIndicator(c) })
		}, 600, 80)
		view.SetLocale("zh-CN")
		if len(view.Texts()) == 0 {
			t.Fatalf("status %q draws no update indicator", status)
		}
	}
	a := settingsUpdatesFixture(t)
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Row(c).FillWidth().Children(func() { a.settingsHeaderUpdateIndicator(c) })
	}, 600, 80)
	view.SetLocale("zh-CN")
	if len(view.Texts()) != 0 {
		t.Fatalf("idle update state must draw nothing, got %v", view.Texts())
	}
}
