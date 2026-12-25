package app

import (
	"context"
	"encoding/json"
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

func settingsFallbackFixture(t *testing.T) *desktop {
	t.Helper()
	a := &desktop{stateDir: t.TempDir(), panel: "settings"}
	a.admin.connecting = true
	a.account.loaded = true
	a.account.view = &accountView{Status: "signed-out"}
	a.plugins.Status = "ready"
	a.modelEditor.loaded = true
	a.settings.loaded, a.settings.writable, a.settings.presetsLoaded = true, true, true
	a.settings.namespaces = []settingsNamespaceView{{
		NS: "future-plugin", Revision: 7,
		Value:  json.RawMessage(`{"enabled":true,"payload":{"count":2}}`),
		Schema: json.RawMessage(`{"uid":1,"refs":{"1":{"type":"object","dict":{"enabled":2,"payload":3}},"2":{"type":"boolean","meta":{"label":"Fixture enabled"}},"3":{"type":"future-json","meta":{"label":"Payload"}}}}`),
	}}
	return a
}

func TestSettingsDialogClosesBackToWorkbench(t *testing.T) {
	a := settingsFallbackFixture(t)
	// The official account launcher opens settings with `openSettings('account')`,
	// so the modal must render that section instead of normalizing it away.
	a.settings.active = "account"
	view := ui.NewTester(a.view, 1448, 838)
	view.SetLocale("zh-CN")
	if a.settings.active != "account" {
		t.Fatalf("account destination was not accepted by the dialog: %q", a.settings.active)
	}
	if _, ok := view.Find("账号与余额"); !ok {
		t.Fatalf("settings dialog does not render the account section: %v", view.Texts())
	}
	// The dialog lists 内置插件 (ui-settings-plugins 0.2.2 nav); the hidden
	// standalone plugin and all-settings routes stay out of it, so 全部设置 must
	// not appear anywhere in the window.
	if _, ok := view.Find("全部设置"); ok {
		t.Fatalf("settings dialog exposes the hidden standalone all-settings route: %v", view.Texts())
	}
	if _, ok := view.Find("关闭"); !ok {
		t.Fatalf("settings dialog header is missing: %v", view.Texts())
	}
	shot, err := os.Create(filepath.Join(t.ArtifactDir(), "settings-dialog.png"))
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(shot, view.Image()); err != nil {
		_ = shot.Close()
		t.Fatal(err)
	}
	if err := shot.Close(); err != nil {
		t.Fatal(err)
	}
	if err := view.Click("关闭"); err != nil {
		t.Fatal(err)
	}
	if a.panel != "" {
		t.Fatalf("close left panel %q open", a.panel)
	}
	// The window caption also carries a 关闭 control, so the dialog's own
	// navigation row is the reliable marker that the panel closed.
	if _, ok := view.Find("通用设置"); ok {
		t.Fatalf("settings dialog remains visible after close: %v", view.Texts())
	}
}

func TestSettingsGeneralKeepsContentWhileReloading(t *testing.T) {
	a := settingsFallbackFixture(t)
	a.settings.active = "general"
	view := ui.NewTester(a.view, 1448, 838)
	if _, ok := view.Find("权限"); !ok {
		t.Fatalf("general page did not render its rows: %v", view.Texts())
	}
	// A preference save reloads the document; the page must keep the previous
	// snapshot instead of flashing the loading placeholder.
	a.settings.loaded = false
	view = ui.NewTester(a.view, 1448, 838)
	if _, ok := view.Find("加载中…"); ok {
		t.Fatalf("general page flashed the loading placeholder during reload: %v", view.Texts())
	}
	if _, ok := view.Find("权限"); !ok {
		t.Fatalf("general page lost its rows during reload: %v", view.Texts())
	}
}
func TestSettingsNavShowsAccountOnlyWhenSignedIn(t *testing.T) {
	for _, signedIn := range []bool{false, true} {
		a := settingsFallbackFixture(t)
		if signedIn {
			a.account.view = &accountView{Status: "credential-stored"}
		}
		view := ui.NewTester(a.view, 1448, 838)
		view.SetLocale("zh-CN")
		_, hasNav := view.AccessByRole(ui.RoleButton, "账号与余额")
		if hasNav != signedIn {
			t.Fatalf("signedIn=%v: account navigation present=%v, texts=%v", signedIn, hasNav, view.Texts())
		}
	}
}

func settingsFallbackView(a *desktop) *ui.Tester {
	return ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Children(func() { a.settingsView(c) })
	}, 1100, 900)
}

func settingsTypeField(t *testing.T, view *ui.Tester, label, value string) {
	t.Helper()
	if err := view.Click(label); err != nil {
		t.Fatal(err)
	}
	view.Key(ui.Cmd, ui.KeyA)
	view.Type(value)
}

func TestSettingsEveryNavigationOpensContent(t *testing.T) {
	a := settingsFallbackFixture(t)
	view := settingsFallbackView(a)
	for _, test := range []struct{ label, id, content string }{
		{"账号与余额", "account", "当前未登录 DeepSeek Harness 账号"},
		{"通用设置", "general", "通用设置"},
		{"模型", "models", "填入各提供商的 API 密钥即可使用其模型。"},
		{"内置插件", "plugin-inventory", "搜索插件"},
		{"Agent 预设", "agent-presets", "当前部署没有提供 Agent 预设。"},
		{"全部设置", "all-settings", "Fixture enabled"},
	} {
		if err := view.Click(test.label); err != nil {
			t.Fatalf("open %s: %v", test.label, err)
		}
		if a.settings.active != test.id || !view.HasText(test.content) {
			t.Fatalf("%s did not open its content: route=%s texts=%v", test.label, a.settings.active, view.Texts())
		}
		if strings.Contains(strings.Join(view.Texts(), " "), "尚未接入") {
			t.Fatal("navigation opened an unimplemented placeholder")
		}
	}
	// 插件管理 leaves settings for the plugin manager page instead of a page body
	// (ui-plugin-manager index.ts registers id "plugins", order 15).
	if err := view.Click("插件管理"); err != nil {
		t.Fatalf("open 插件管理: %v", err)
	}
	if a.panel != "plugins" {
		t.Fatalf("插件管理 opened panel %q, want plugins", a.panel)
	}
	a.panel = "settings"
	settingsTypeField(t, view, "搜索", "Fixture")
	if err := view.Click("future-plugin future-plugin"); err != nil {
		t.Fatal(err)
	}
	if a.settings.active != "namespace:future-plugin" || !view.HasText("Payload") {
		t.Fatal("settings search did not open the SDK namespace")
	}
	// Old callers can still address an SDK namespace directly.
	a.settings.active = "future-plugin"
	view.Frame()
	if !view.HasText("Fixture enabled") {
		t.Fatal("direct namespace route fell through")
	}
}

func TestSettingsUnknownFieldEditsAndInvalidSave(t *testing.T) {
	a := settingsFallbackFixture(t)
	a.settings.active = "namespace:future-plugin"
	view := settingsFallbackView(a)
	settingsTypeField(t, view, "Payload JSON", `{"count":`)
	if !a.settingsFieldsInvalid("future-plugin") || len(a.settings.edits["future-plugin"]) != 0 {
		t.Fatal("invalid JSON became a writable setting")
	}
	settingsTypeField(t, view, "Payload JSON", `{"count":9007199254740993}`)
	if err := view.Click("保存"); err != nil {
		t.Fatal(err)
	}
	if len(a.admin.queue) != 1 || a.settings.notice != "" {
		t.Fatal("save did not wait for the official service")
	}
	request := a.admin.queue[0]
	if request.service != "settings" || request.method != "mutate" || request.args[0] != "future-plugin" || request.args[2] != int64(7) {
		t.Fatalf("save did not use the official namespace revision: %#v", request.args)
	}
	raw, _ := json.Marshal(request.args[1])
	if !strings.Contains(string(raw), "9007199254740993") {
		t.Fatal("generic form lost integer precision")
	}
	request.done(nil, errors.New("fixture settings write rejected"))
	view.Frame()
	if !view.HasText("fixture settings write rejected") || a.settings.notice != "" || len(a.settings.edits["future-plugin"]) == 0 {
		t.Fatal("failed mutation discarded edits or reported success")
	}
	for _, response := range []string{`null`, `{}`, `{"ns":"different","value":{}}`, `{"ns":"future-plugin","value":null}`} {
		a.saveSettingsNamespace(a.settings.namespaces[0])
		a.admin.queue[len(a.admin.queue)-1].done(json.RawMessage(response), nil)
		if a.settings.notice != "" || len(a.settings.edits["future-plugin"]) == 0 {
			t.Fatal("invalid official response was presented as a successful save")
		}
	}
}

func TestSettingsTypedObjectUnionAndReadOnly(t *testing.T) {
	a := settingsFallbackFixture(t)
	entry := settingsNamespaceView{NS: "future-plugin", Value: json.RawMessage(`{"policy":{"mode":"normal","maxRetries":5},"enabled":false}`), Schema: json.RawMessage(`{"uid":1,"refs":{"1":{"type":"object","dict":{"policy":2,"enabled":7}},"2":{"type":"union","list":[3,4]},"3":{"type":"object","meta":{"default":{}},"dict":{"mode":5,"maxRetries":8}},"4":{"type":"object","meta":{"default":{}},"dict":{"mode":6}},"5":{"type":"const","value":"normal"},"6":{"type":"const","value":"always"},"7":{"type":"union","list":[9,10]},"8":{"type":"number","meta":{"default":5}},"9":{"type":"const","value":false},"10":{"type":"const","value":true}}}`)}
	a.settings.namespaces = []settingsNamespaceView{entry}
	a.settings.active = "namespace:future-plugin"
	view := settingsFallbackView(a)
	if err := view.Click("normal"); err != nil {
		t.Fatal(err)
	}
	if err := view.Click("always"); err != nil {
		t.Fatal(err)
	}
	if got := settingsMap(a.settings.drafts[entry.NS]["policy"]); got["mode"] != "always" || got["maxRetries"] != nil {
		t.Fatalf("object union saved the selector label instead of the object: %#v", got)
	}
	if err := view.Click("false"); err != nil {
		t.Fatal(err)
	}
	if err := view.Click("true"); err != nil {
		t.Fatal(err)
	}
	if a.settings.drafts[entry.NS]["enabled"] != true {
		t.Fatal("boolean union converted its value into a string")
	}
	a.settings.writable = false
	view.Frame()
	before, _ := json.Marshal(a.settings.edits)
	_ = view.Click("always")
	_ = view.Click("normal")
	_ = view.Click("保存")
	after, _ := json.Marshal(a.settings.edits)
	if string(before) != string(after) || len(a.admin.queue) != 0 {
		t.Fatal("read-only form changed or saved settings")
	}
}

func TestSettingsReadFailureOffersRetry(t *testing.T) {
	a := settingsFallbackFixture(t)
	a.settings.loaded = false
	a.settings.active = "all-settings"
	view := settingsFallbackView(a)
	if len(a.admin.queue) != 1 {
		t.Fatal("settings did not request the official describe API")
	}
	a.admin.queue[0].done(nil, errors.New("fixture offline"))
	view.Frame()
	view.Frame()
	if !view.HasText("无法读取设置：fixture offline") || len(a.admin.queue) != 1 {
		t.Fatal("read failure disappeared or automatically retried on every frame")
	}
	if err := view.Click("重试"); err != nil {
		t.Fatal(err)
	}
	if len(a.admin.queue) != 2 {
		t.Fatal("retry did not request settings again")
	}
}

func TestSettingsReadTimeoutWaitsForAdminConnection(t *testing.T) {
	a := settingsFallbackFixture(t)
	a.settings.loaded, a.settings.loading = false, true
	a.settings.loadStarted = time.Now().Add(-time.Minute)
	a.admin.queue = []adminRequest{{service: "settings", method: "describe"}}
	view := settingsFallbackView(a)
	view.Frame()
	if view.HasText("无法读取设置：设置读取超时") || a.settings.loadRetried || !a.settings.loading || len(a.admin.queue) != 1 {
		t.Fatalf("settings timed out while the administration Host was still connecting: %v", view.Texts())
	}
	// The Host has now connected. Its cold-start wait must not count against
	// the settings read budget, so the old queued timestamp cannot fail it now.
	a.admin.client = &dsh.Client{}
	a.admin.connectedAt = time.Now()
	a.settings.loadRetried = true
	view.Frame()
	if view.HasText("无法读取设置：设置读取超时") {
		t.Fatal("settings timeout counted the administration Host startup time")
	}
}

func TestSettingsReadTimeoutAfterAdminConnection(t *testing.T) {
	a := settingsFallbackFixture(t)
	a.settings.loaded, a.settings.loading, a.settings.loadRetried = false, true, true
	a.settings.loadStarted = time.Now().Add(-time.Minute)
	a.admin.client = &dsh.Client{}
	a.admin.connectedAt = time.Now().Add(-time.Minute)
	view := settingsFallbackView(a)
	view.Frame()
	if !view.HasText("无法读取设置：设置读取超时") {
		t.Fatal("a settings read that outlived the post-connection budget did not offer the error row")
	}
}

func TestSettingsGenericPermissionRequiresAcknowledgement(t *testing.T) {
	a := settingsFallbackFixture(t)
	a.settings.namespaces = []settingsNamespaceView{{NS: "permission", Value: json.RawMessage(`{"defaultPreset":"workspace-write"}`), Schema: json.RawMessage(`{"uid":1,"refs":{"1":{"type":"object","dict":{"defaultPreset":2}},"2":{"type":"union","list":[3,4]},"3":{"type":"const","value":"workspace-write"},"4":{"type":"const","value":"danger-full-access"}}}`)}}
	a.settings.active = "namespace:permission"
	view := settingsFallbackView(a)
	if err := view.Click("workspace-write"); err != nil {
		t.Fatal(err)
	}
	if err := view.Click("danger-full-access"); err != nil {
		t.Fatal(err)
	}
	if err := view.Click("保存"); err != nil {
		t.Fatal(err)
	}
	if len(a.admin.queue) != 0 || !a.permissionGate.defaults {
		t.Fatal("generic permission form bypassed the existing confirmation")
	}
	dialog := ui.NewTester(func(c *ui.Context) { a.permissionDialogs(c) }, 800, 600)
	_ = dialog.Click("启用完全权限")
	if len(a.admin.queue) != 0 {
		t.Fatal("unacknowledged permission was saved")
	}
	if err := dialog.Click("我已了解风险，并愿意继续"); err != nil {
		t.Fatal(err)
	}
	if err := dialog.Click("启用完全权限"); err != nil {
		t.Fatal(err)
	}
	if len(a.admin.queue) != 1 || a.admin.queue[0].service != "settings" {
		t.Fatal("confirmed generic permission was not saved")
	}
}

func TestSettingsFallbackPreservesRedactedSecretChildren(t *testing.T) {
	a := settingsFallbackFixture(t)
	a.settings.namespaces[0].Value = json.RawMessage(`{"payload":{"count":2}}`)
	a.settings.namespaces[0].Secrets = []settingsSecretView{{Path: []string{"payload", "apiKey"}, Set: true}}
	a.settings.active = "namespace:future-plugin"
	view := settingsFallbackView(a)
	if _, ok := view.AccessByRole(ui.RoleTextField, "Payload JSON"); ok {
		t.Fatal("redacted object was exposed as a whole-object JSON replacement")
	}
	field, ok := view.AccessByRole(ui.RoleTextField, "API Key")
	if !ok || field.Value != "" {
		t.Fatal("redacted secret was not offered as an empty password field")
	}
	settingsTypeField(t, view, "结果数量 JSON", "3")
	if err := view.Click("保存"); err != nil {
		t.Fatal(err)
	}
	ops, ok := a.admin.queue[0].args[1].([]settingsPathOp)
	if !ok || len(ops) != 1 || strings.Join(ops[0].Path, ".") != "payload.count" {
		t.Fatal("editing a nonsecret child restated or cleared the stored credential")
	}
}

func TestSettingsInstalledSDKFormPersistence(t *testing.T) {
	root := os.Getenv("DSH_MYGO_RUNTIME_ROOT")
	if root == "" {
		t.Skip("set DSH_MYGO_RUNTIME_ROOT for the real settings service")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	state := t.TempDir()
	cfg := dsh.Config{RuntimeRoot: root, StateDir: state, ManagementStateDir: state, WorkingDirectory: t.TempDir(), Administration: true}
	client, err := dsh.New(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = client.Close() }()
	a := &desktop{stateDir: t.TempDir()}
	a.admin.connecting = true
	drain := func() {
		t.Helper()
		for len(a.admin.queue) > 0 {
			request := a.admin.queue[0]
			a.admin.queue = a.admin.queue[1:]
			raw, callErr := client.Call(ctx, request.service, request.method, request.args...)
			request.done(raw, callErr)
		}
	}
	a.ensureSettingsLoaded(false)
	drain()
	if !a.settings.loaded || a.settings.loadError != "" || !a.settings.writable {
		t.Fatalf("real settings describe failed: %s", a.settings.loadError)
	}
	entry, ok := a.settingsNamespace("session-log-deepseek")
	if !ok {
		t.Fatal("installed SDK did not expose session-log-deepseek")
	}
	a.settings.active = "namespace:" + entry.NS
	view := settingsFallbackView(a)
	if err := view.Click("启用"); err != nil {
		t.Fatal(err)
	}
	if err := view.Click("保存"); err != nil {
		t.Fatal(err)
	}
	drain()
	view.Frame()
	if a.settings.error != "" || !view.HasText("设置已保存。") {
		t.Fatalf("native form did not save through the real SDK: %s", a.settings.error)
	}
	if err := client.Close(); err != nil {
		t.Fatal(err)
	}
	client, err = dsh.New(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	a.settings.loaded = false
	a.ensureSettingsLoaded(true)
	drain()
	if value := a.settings.drafts[entry.NS]["enabled"]; value != false {
		t.Fatalf("restart lost the saved native checkbox: %#v", value)
	}
	// Capture real native rendering without launching a GUI or web server.
	if out := os.Getenv("DSH_SETTINGS_NATIVE_EVIDENCE"); out != "" {
		if err := os.MkdirAll(out, 0o755); err != nil {
			t.Fatal(err)
		}
		for _, page := range []string{"all-settings", "namespace:session-log-deepseek"} {
			a.settings.active = page
			view.Frame()
			file, err := os.Create(filepath.Join(out, strings.ReplaceAll(page, ":", "-")+".png"))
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
		}
	}
	t.Logf("real settings.describe -> checkbox -> settings.mutate revision %d -> process restart -> persisted false; %d namespaces available", entry.Revision, len(a.settings.namespaces))
}
