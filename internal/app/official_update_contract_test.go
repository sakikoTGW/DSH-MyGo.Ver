package app

import (
	"errors"
	"image/png"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func saveUpdateEvidence(t *testing.T, view *ui.Tester, name string) {
	t.Helper()
	root := os.Getenv("DSH_MYGO_UPDATES_EVIDENCE")
	if root == "" {
		return
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, name+".png")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(file, view.Image()); err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	t.Logf("native update screenshot: %s", path)
}

func TestResolveMandatoryPolicyConfigValidatesOriginsAndDurations(t *testing.T) {
	valid := []byte(`{"origin":"https://updates.example.test/","allowedPageOrigins":["https://updates.example.test","https://docs.example.test/"],"intervalMs":2000,"timeoutMs":3000,"maxBackoffMs":6000,"jitter":0.25}`)
	config, err := resolveMandatoryPolicyConfig(valid, false)
	if err != nil {
		t.Fatalf("valid policy rejected: %v", err)
	}
	if config.Origin != "https://updates.example.test" || config.IntervalMS != 2000 || config.Jitter != .25 {
		t.Fatalf("config was not normalized: %+v", config)
	}

	for _, tc := range []struct {
		name string
		data string
	}{
		{name: "malformed JSON", data: "{"},
		{name: "HTTP origin", data: `{"origin":"http://updates.example.test","allowedPageOrigins":["https://docs.example.test"]}`},
		{name: "origin credentials", data: `{"origin":"https://user:pass@updates.example.test","allowedPageOrigins":["https://docs.example.test"]}`},
		{name: "origin query", data: `{"origin":"https://updates.example.test/?token=x","allowedPageOrigins":["https://docs.example.test"]}`},
		{name: "missing page origins", data: `{"origin":"https://updates.example.test"}`},
		{name: "HTTP page origin", data: `{"origin":"https://updates.example.test","allowedPageOrigins":["http://docs.example.test"]}`},
		{name: "too short interval", data: `{"origin":"https://updates.example.test","allowedPageOrigins":["https://docs.example.test"],"intervalMs":999}`},
		{name: "backoff below interval", data: `{"origin":"https://updates.example.test","allowedPageOrigins":["https://docs.example.test"],"intervalMs":5000,"maxBackoffMs":4000}`},
		{name: "jitter out of range", data: `{"origin":"https://updates.example.test","allowedPageOrigins":["https://docs.example.test"],"jitter":1.1}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := resolveMandatoryPolicyConfig([]byte(tc.data), false); err == nil {
				t.Fatal("invalid policy was accepted")
			}
		})
	}

	loopback := []byte(`{"origin":"http://127.0.0.1:8080","allowedPageOrigins":["https://docs.example.test"]}`)
	if _, err := resolveMandatoryPolicyConfig(loopback, false); err == nil {
		t.Fatal("loopback HTTP origin accepted without explicit test allowance")
	}
	if _, err := resolveMandatoryPolicyConfig(loopback, true); err != nil {
		t.Fatalf("loopback HTTP origin rejected with explicit allowance: %v", err)
	}
}

func TestMandatoryPolicyPageRequiresExactAllowedOrigin(t *testing.T) {
	allowed := []string{"https://updates.example.test", "https://docs.example.test/"}
	for _, tc := range []struct {
		name string
		raw  string
		want string
	}{
		{name: "allowed path and query", raw: "https://docs.example.test/guide?lang=zh", want: "https://docs.example.test/guide?lang=zh"},
		{name: "wrong host", raw: "https://docs.example.test.evil/guide"},
		{name: "wrong scheme", raw: "http://docs.example.test/guide"},
		{name: "userinfo", raw: "https://user@docs.example.test/guide"},
		{name: "explicit different port", raw: "https://docs.example.test:444/guide"},
		{name: "oversized", raw: "https://docs.example.test/" + strings.Repeat("x", 2048)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := mandatoryPolicyPage(tc.raw, allowed); got != tc.want {
				t.Fatalf("mandatoryPolicyPage(%q) = %q, want %q", tc.raw, got, tc.want)
			}
		})
	}
}

func TestClassifyDesktopUpdateFailureKeepsPublicFailureKinds(t *testing.T) {
	requestErr := &url.Error{Op: "GET", URL: "https://updates.example.test/manifest", Err: errors.New("network")}
	for _, tc := range []struct {
		name, operation, want string
		err                   error
	}{
		{name: "configuration", operation: "configuration", want: "configuration", err: errors.New("bad channel")},
		{name: "check network", operation: "check", want: "check-network", err: requestErr},
		{name: "download permission", operation: "download", want: "download-permission", err: os.ErrPermission},
		{name: "download idle", operation: "download", want: "download-network", err: errAppUpdateDownloadIdle},
		{name: "install network", operation: "install", want: "install-network", err: errAppUpdateDownloadIdle},
		{name: "stop failed", operation: "install", want: "stop-failed", err: updatePreparationError("stop-failed", errors.New("host did not stop"))},
		{name: "tasks changed", operation: "install", want: "tasks-changed", err: updatePreparationError("tasks-changed", errors.New("new task appeared"))},
		{name: "tasks unavailable", operation: "install", want: "tasks-unavailable", err: updatePreparationError("tasks-unavailable", errors.New("probe failed"))},
		{name: "fullscreen timeout", operation: "install", want: "fullscreen-timeout", err: updatePreparationError("fullscreen-timeout", errors.New("timeout"))},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := classifyDesktopUpdateFailure(tc.operation, tc.err); got != tc.want {
				t.Fatalf("classifyDesktopUpdateFailure(%q, %v) = %q, want %q", tc.operation, tc.err, got, tc.want)
			}
		})
	}
}

func TestUpdateChannelInvalidReadAndFailedWritePreserveActiveState(t *testing.T) {
	a := settingsUpdatesFixture(t)
	invalid := []byte(`{"theme":"dark","locale":"zh-CN","updateChannel":"preview"}`)
	if err := os.WriteFile(a.preferencesPath(), invalid, 0600); err != nil {
		t.Fatal(err)
	}
	if got := a.updateChannel(); got != "" {
		t.Fatalf("invalid explicit channel fell back to %q", got)
	}
	if a.updateContract.configurationError != "channel" {
		t.Fatalf("configuration error = %q, want channel", a.updateContract.configurationError)
	}

	b := settingsUpdatesFixture(t)
	b.settings.theme = "dark"
	b.settings.updateChannel = updateChannelStable
	b.updateContract.channelLoaded = true
	statePath := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(statePath, []byte("locked"), 0600); err != nil {
		t.Fatal(err)
	}
	b.stateDir = statePath
	if err := b.setUpdateChannel(updateChannelNightly); err == nil {
		t.Fatal("channel switch succeeded despite an unwritable preference path")
	}
	if b.settings.updateChannel != updateChannelStable {
		t.Fatalf("failed write changed active channel to %q", b.settings.updateChannel)
	}
}

func TestMandatoryUpdateConfirmationRejectsStaleVersionAndRevision(t *testing.T) {
	a := settingsUpdatesFixture(t)
	a.stateDir = t.TempDir()
	a.updateContract.policy.Blocking = true
	a.pendingAppUpdate = &appUpdateManifest{Version: "1.2.3"}
	a.appUpdate.version = "1.2.3"
	a.updateContract.confirmation = &desktopUpdateConfirmation{Version: "1.2.3", Active: true, Revision: 7}

	for _, tc := range []struct {
		name     string
		version  string
		revision uint64
	}{
		{name: "stale version", version: "1.2.4", revision: 7},
		{name: "stale revision", version: "1.2.3", revision: 8},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := a.mandatoryUpdateAction("later", tc.version, tc.revision); err == nil {
				t.Fatal("stale confirmation was accepted")
			}
			if a.updateContract.deferred {
				t.Fatal("stale confirmation deferred the update")
			}
		})
	}

	if err := a.mandatoryUpdateAction("later", "1.2.3", 7); err != nil {
		t.Fatalf("current confirmation rejected: %v", err)
	}
	if !a.updateContract.deferred || a.updateContract.confirmation != nil {
		t.Fatalf("current confirmation did not defer: deferred=%v confirmation=%+v", a.updateContract.deferred, a.updateContract.confirmation)
	}
}

func TestMandatoryUpdateActionValidationDoesNotStartRealUpdate(t *testing.T) {
	previousURL := defaultAppUpdateURL
	defaultAppUpdateURL = ""
	t.Cleanup(func() { defaultAppUpdateURL = previousURL })
	t.Setenv("DSH_MYGO_APP_UPDATE_URL", "")

	a := settingsUpdatesFixture(t)
	a.stateDir = t.TempDir()
	a.updateContract.policy.Blocking = true
	a.pendingAppUpdate = &appUpdateManifest{Version: "1.2.3"}

	if err := a.mandatoryUpdateAction("refresh", "", 0); err != nil {
		t.Fatalf("refresh validation failed without a configured feed: %v", err)
	}
	if err := a.mandatoryUpdateAction("download", "1.2.4", 0); err == nil || a.appUpdate.downloading {
		t.Fatal("download accepted a stale version or started an update")
	}
	if err := a.mandatoryUpdateAction("install", "1.2.4", 0); err == nil || a.appUpdate.installing {
		t.Fatal("install accepted a stale version or started an update")
	}
	if err := a.mandatoryUpdateAction("later", "1.2.3", 1); err == nil {
		t.Fatal("later accepted without an active confirmation")
	}
	if err := a.mandatoryUpdateAction("unknown", "", 0); err == nil {
		t.Fatal("unknown mandatory action was accepted")
	}

	called := ""
	for _, action := range []string{"page", "copy"} {
		navigation, err := performMandatoryNavigation(action, "https://docs.example.test/guide", []string{"https://docs.example.test"}, func(string) error {
			called = action
			return nil
		}, func(string) error {
			called = action
			return nil
		})
		if err != nil || called != action {
			t.Fatalf("%s action validation = navigation:%+v err:%v called:%q", action, navigation, err, called)
		}
	}
}

func TestMandatoryPolicyConfigSourceAndErrorAreDiscoverable(t *testing.T) {
	preferenceDesktop := settingsUpdatesFixture(t)
	preferenceDesktop.stateDir = t.TempDir()
	preference := `{"theme":"dark","mandatoryUpdatePolicy":{"origin":"https://updates.example.test","allowedPageOrigins":["https://docs.example.test"]}}`
	if err := os.WriteFile(preferenceDesktop.preferencesPath(), []byte(preference), 0600); err != nil {
		t.Fatal(err)
	}
	preferenceDesktop.loadMandatoryPolicyConfig()
	view := preferenceDesktop.mandatoryUpdateView()
	if view.PolicyConfigSource != "preferences" || view.PolicyConfigError != "" || preferenceDesktop.updateContract.policyConfig == nil {
		t.Fatalf("preference policy was not discoverable: source=%q error=%q config=%+v", view.PolicyConfigSource, view.PolicyConfigError, preferenceDesktop.updateContract.policyConfig)
	}

	overrideDesktop := settingsUpdatesFixture(t)
	overrideDesktop.stateDir = t.TempDir()
	t.Setenv("DSH_MYGO_MANDATORY_UPDATE_POLICY", `{"origin":"http://insecure.example.test","allowedPageOrigins":["https://docs.example.test"]}`)
	overrideDesktop.loadMandatoryPolicyConfig()
	overrideView := overrideDesktop.mandatoryUpdateView()
	if overrideView.PolicyConfigSource != "environment" || overrideView.PolicyConfigError == "" || overrideDesktop.updateContract.policyConfig != nil {
		t.Fatalf("invalid environment policy was not discoverable: source=%q error=%q config=%+v", overrideView.PolicyConfigSource, overrideView.PolicyConfigError, overrideDesktop.updateContract.policyConfig)
	}
}

func TestMandatoryUpdateDialogShowsPolicyConfigurationError(t *testing.T) {
	a := settingsUpdatesFixture(t)
	a.stateDir = t.TempDir()
	a.appUpdate = appUpdateState{show: true, mandatory: true, version: "1.2.3"}
	a.updateContract.policy.Blocking = true
	a.updateContract.policyConfigError = "强制更新策略 origin 必须是受信任的 HTTPS 来源"
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		a.appUpdateDialog(c)
	}, 640, 420)
	view.SetLocale("zh-CN")
	if !view.HasText("强制更新策略配置无效：") || !view.HasText("origin 必须是受信任的 HTTPS 来源") {
		t.Fatalf("mandatory dialog omitted policy configuration error: %v", view.Texts())
	}
	saveUpdateEvidence(t, view, "mandatory-update-policy-error")
}

func TestSettingsMandatoryPolicyRowIsDiscoverable(t *testing.T) {
	a := settingsUpdatesFixture(t)
	a.stateDir = t.TempDir()
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Width(640).Children(func() { a.settingsMandatoryPolicyRow(c) })
	}, 700, 140)
	view.SetLocale("zh-CN")
	if !view.HasText("强制更新策略") || !view.HasText("client-preferences.json") || !view.HasText("未配置") {
		t.Fatalf("mandatory policy settings row is not discoverable: %v", view.Texts())
	}
	if _, ok := view.AccessByRole(ui.RoleButton, "打开策略配置"); !ok {
		t.Fatalf("mandatory policy settings row omitted its persisted configuration action: %v", view.AccessAll())
	}
	saveUpdateEvidence(t, view, "settings-mandatory-update-policy")
}
