package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func newHostApplicationSettingsUITester(a *desktop, locale string) *ui.Tester {
	view := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Padding(20).Children(func() { a.hostApplicationSettingsView(c) })
	}, 860, 760)
	view.SetLocale(locale)
	view.Frame()
	return view
}

func fillHostApplicationUIField(t *testing.T, view *ui.Tester, label, value string) {
	t.Helper()
	field, ok := view.AccessByRole(ui.RoleTextField, label)
	if !ok {
		t.Fatalf("missing real text field %q", label)
	}
	view.ClickAt(field.Bounds.X+field.Bounds.W/2, field.Bounds.Y+field.Bounds.H/2)
	view.Key(ui.Cmd, ui.KeyA)
	view.Type(value)
	view.Frame()
}

func assertHostApplicationUIValue(t *testing.T, view *ui.Tester, label, expected string) {
	t.Helper()
	field, ok := view.AccessByRole(ui.RoleTextField, label)
	if !ok || field.Value != expected {
		t.Fatalf("field %q = %q (exists=%v), want %q", label, field.Value, ok, expected)
	}
}

func TestHostApplicationSettingsUILoadsSavesAndReloadsAllFiveFields(t *testing.T) {
	a := &desktop{stateDir: t.TempDir()}
	view := newHostApplicationSettingsUITester(a, "zh-CN")
	assertHostApplicationUIValue(t, view, "服务端口", "3080")
	assertHostApplicationUIValue(t, view, "代理地址", "")
	assertHostApplicationUIValue(t, view, "服务内存上限", "")
	if !view.HasText("stdio bridge 未提供 HTTP listener") || !view.HasText("已运行的核心需要重启") {
		t.Fatal("current listener/runtime limits were not explained")
	}
	for _, label := range []string{"启用 dsh 命令", "自动更新"} {
		box, ok := view.AccessByRole(ui.RoleSwitch, label)
		if !ok || !box.Checked {
			t.Fatalf("default switch %q was not on", label)
		}
	}
	fillHostApplicationUIField(t, view, "服务端口", "4080")
	if err := view.Click("保存服务端口"); err != nil {
		t.Fatal(err)
	}
	fillHostApplicationUIField(t, view, "代理地址", " https://127.0.0.1:8443/ ")
	if err := view.Click("保存代理地址"); err != nil {
		t.Fatal(err)
	}
	assertHostApplicationUIValue(t, view, "代理地址", "https://127.0.0.1:8443/")
	fillHostApplicationUIField(t, view, "服务内存上限", "2048")
	if err := view.Click("保存服务内存上限"); err != nil {
		t.Fatal(err)
	}
	for _, label := range []string{"启用 dsh 命令", "自动更新"} {
		switchControl, ok := view.AccessByRole(ui.RoleSwitch, label)
		if !ok {
			t.Fatalf("missing switch %q", label)
		}
		view.ClickAt(switchControl.Bounds.X+switchControl.Bounds.W/2, switchControl.Bounds.Y+switchControl.Bounds.H/2)
		view.Frame()
	}
	if !view.HasText("已保存") {
		t.Fatal("successful persistence was not reported")
	}
	got, err := loadHostApplicationConfig(a.stateDir)
	want := HostApplicationConfig{Port: 4080, ProxyURL: "https://127.0.0.1:8443/", HeapMB: 2048, CLIEnabled: false, AutoUpdate: false}
	if err != nil || got != want {
		t.Fatalf("UI persisted %+v, %v; want %+v", got, err, want)
	}
	fresh := newHostApplicationSettingsUITester(a, "zh-CN")
	assertHostApplicationUIValue(t, fresh, "服务端口", "4080")
	assertHostApplicationUIValue(t, fresh, "代理地址", "https://127.0.0.1:8443/")
	assertHostApplicationUIValue(t, fresh, "服务内存上限", "2048")
	for _, label := range []string{"启用 dsh 命令", "自动更新"} {
		box, ok := fresh.AccessByRole(ui.RoleSwitch, label)
		if !ok || box.Checked {
			t.Fatalf("persisted switch %q was not restored as off", label)
		}
	}
}

func TestHostApplicationSettingsUIRejectsInvalidValuesWithoutOverwriting(t *testing.T) {
	a := &desktop{stateDir: t.TempDir()}
	initial := HostApplicationConfig{Port: 3900, HeapMB: 1024, CLIEnabled: true, AutoUpdate: true}
	if err := saveHostApplicationConfig(a.stateDir, initial); err != nil {
		t.Fatal(err)
	}
	view := newHostApplicationSettingsUITester(a, "zh-CN")
	for _, entry := range []struct{ label, value, save, problem string }{
		{"代理地址", "socks5://127.0.0.1:1080", "保存代理地址", "SOCKS"},
		{"服务端口", "65536", "保存服务端口", "service port"},
		{"服务端口", "not-an-integer", "保存服务端口", "整数"},
		{"服务内存上限", "1023", "保存服务内存上限", "heap limit"},
	} {
		fillHostApplicationUIField(t, view, entry.label, entry.value)
		if err := view.Click(entry.save); err != nil {
			t.Fatal(err)
		}
		view.Frame()
		if !view.HasText(entry.problem) || view.HasText("已保存") {
			t.Fatalf("invalid %q did not show the real error", entry.value)
		}
		got, err := loadHostApplicationConfig(a.stateDir)
		if err != nil || got != initial {
			t.Fatalf("invalid %q overwrote valid configuration: %+v, %v", entry.value, got, err)
		}
	}
	fillHostApplicationUIField(t, view, "服务内存上限", "0")
	if err := view.Click("保存服务内存上限"); err != nil {
		t.Fatal(err)
	}
	assertHostApplicationUIValue(t, view, "服务内存上限", "")
	got, err := loadHostApplicationConfig(a.stateDir)
	if err != nil || got.HeapMB != 0 {
		t.Fatalf("Auto was not persisted: %+v, %v", got, err)
	}
}

func TestHostApplicationSettingsUILoadErrorsRemainVisibleUntilRealReload(t *testing.T) {
	a := &desktop{stateDir: t.TempDir()}
	path := writeHostApplicationFixture(t, a.stateDir, `{`)
	view := newHostApplicationSettingsUITester(a, "zh-CN")
	if !view.HasText("decode host application configuration") {
		t.Fatal("corrupt configuration was silently replaced with defaults")
	}
	if _, ok := view.AccessByRole(ui.RoleTextField, "服务端口"); ok {
		t.Fatal("invalid persisted settings were editable as defaults")
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "{" {
		t.Fatalf("opening the UI modified corrupt settings: %s, %v", data, err)
	}
	if err := os.WriteFile(path, []byte(`{"port":4777,"cliEnabled":false}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := view.Click("重新加载配置"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	assertHostApplicationUIValue(t, view, "服务端口", "4777")
	box, ok := view.AccessByRole(ui.RoleSwitch, "启用 dsh 命令")
	if !ok || box.Checked {
		t.Fatal("reload did not read the actual repaired file")
	}
}

func TestHostApplicationSettingsUIEnglishLabelsAndSaveFeedback(t *testing.T) {
	a := &desktop{stateDir: t.TempDir()}
	view := newHostApplicationSettingsUITester(a, "en-US")
	assertHostApplicationUIValue(t, view, "Port", "3080")
	if !view.HasText("no HTTP listener") {
		t.Fatal("English UI omits the current service limitation")
	}
	fillHostApplicationUIField(t, view, "Port", "4888")
	if err := view.Click("Save port"); err != nil {
		t.Fatal(err)
	}
	if !view.HasText("Saved") {
		t.Fatal("English save feedback is missing")
	}
	data, err := os.ReadFile(filepath.Join(a.stateDir, "admin", "host-config.json"))
	if err != nil || len(data) == 0 {
		t.Fatalf("English UI did not create real configuration: %v", err)
	}
}
