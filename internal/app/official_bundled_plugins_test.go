package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"dsh-mygo/internal/plugins/nativeplugin"
	"github.com/egoist/mygo/ui"
)

func bundledPluginCount(t *testing.T) int {
	t.Helper()
	packages, err := bundledPlugins.ReadDir("bundled-plugins")
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, p := range packages {
		if p.IsDir() {
			count++
		}
	}
	return count
}

// TestBundledPluginsInstallOnce proves the shipped plugins land in the plugin
// directory as ordinary plugin files and that a second launch leaves them alone.
func TestBundledPluginsInstallOnce(t *testing.T) {
	stateDir := t.TempDir()
	installBundledNativePlugins(stateDir)
	irPath := filepath.Join(nativePluginStateDir(stateDir), "workspace-isolation", nativeplugin.IRFileName)
	if _, err := os.Stat(irPath); err != nil {
		t.Fatalf("bundled plugin was not installed: %v", err)
	}
	// A user edit must survive the next launch.
	if err := os.WriteFile(irPath, []byte(`{"version":0}`), 0o600); err != nil {
		t.Fatal(err)
	}
	installBundledNativePlugins(stateDir)
	body, err := os.ReadFile(irPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != `{"version":0}` {
		t.Fatalf("install overwrote the user's plugin: %s", body)
	}
}

// The shipped plugin was a non-writable placeholder. Even an old installed IR
// must use the new activation path without overwriting user-edited files.
func TestBundledPluginRendersSettingInsidePluginCard(t *testing.T) {
	root := t.TempDir()
	installBundledNativePlugins(root)
	dir := filepath.Join(nativePluginStateDir(root), isolationPluginDir)
	path := filepath.Join(dir, nativeplugin.IRFileName)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	declared := doc["slots"].([]any)[0].(map[string]any)
	if declared["title"] != "每个工作区独立数据目录" || declared["disabled"] != false {
		t.Fatal("bundled IR did not describe available setting")
	}
	declared["disabled"], declared["tooltip"] = true, "敬请期待"
	body, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, body, 0600); err != nil {
		t.Fatal(err)
	}
	installBundledNativePlugins(root)
	a := nativePluginPageTestDesktop()
	a.stateDir = root
	a.memoryPlugin = memoryPluginEnabled(root)
	a.project.Path = filepath.Join(root, "demo")
	a.settings.locale = "zh-CN"
	runtimes, failures, index, err := loadNativePluginsIn(root, a.nativePluginHostServices())
	if err != nil || len(failures) != 0 || len(runtimes) != bundledPluginCount(t)-1 ||
		len(index.Disabled) != 1 || index.Disabled[dir].Name != isolationPluginName {
		t.Fatalf("implicit activation on upgrade: %v %v", err, failures)
	}
	a.adoptNativePlugins(runtimes, failures, index, nil, 0)
	t.Cleanup(a.closeNativePlugins)
	page := nativePluginTestView(a, 900, 680)
	page.Frame()
	checkList := func(enabled bool) {
		t.Helper()
		entries, marks, experimental := 0, 0, 0
		for _, access := range page.AccessAll() {
			if access.Role == ui.RoleButton && access.Name == "查看 工作区隔离" {
				entries++
			}
		}
		for _, text := range page.Texts() {
			switch text {
			case "MyGo":
				marks++
			case "实验性":
				experimental++
			}
		}
		sw, ok := page.AccessByRole(ui.RoleSwitch, "启用 工作区隔离")
		if entries != 1 || marks != bundledPluginCount(t) || experimental != 1 || !ok || sw.Disabled || sw.Checked != enabled || !page.HasText("实验性插件") ||
			!page.HasText("已安装插件") || !page.HasText("查看 内存优化") {
			t.Fatalf("expected one tagged experimental plugin with a real switch: %v", page.Texts())
		}
		for _, hidden := range []string{"每个工作区独立数据目录", "插件目录", "重新加载", "plugins.features", "此版本尚未接入设置保存。", "MyGo 插件", "敬请期待"} {
			if page.HasText(hidden) {
				t.Fatalf("list leaked %q: %v", hidden, page.Texts())
			}
		}
	}
	checkList(false)
	if err := page.Click("查看 工作区隔离"); err != nil {
		t.Fatal(err)
	}
	page.Frame()
	if !page.HasText("每个工作区独立数据目录") || !page.HasText("当前使用共享目录") || page.HasText("启用插件后可查看配置") {
		t.Fatal(page.Texts())
	}
	if err := page.Click("启用 工作区隔离"); err != nil {
		t.Fatal(err)
	}
	page.Frame()
	if !page.HasText("重启应用") || !page.HasText("重新加载") || page.HasText("plugins.features") || page.HasText("不可用") || page.HasText("敬请期待") {
		t.Fatal(page.Texts())
	}
	if active, err := workspaceIsolationEnabled(dir); err != nil || !active {
		t.Fatal("activation not persisted", err)
	}
	if len(nativeplugin.Contributions(mygoFeatureDomain)) != 1 {
		t.Fatal("wrong number of registered features")
	}
	pluginHomeEvidence(t, "isolation-detail", page)
	if err := page.Click("返回插件"); err != nil {
		t.Fatal(err)
	}
	page.Frame()
	checkList(true)
	if err := page.Click("启用 工作区隔离"); err != nil {
		t.Fatal(err)
	}
	page.Frame()
	checkList(false)
	if active, err := workspaceIsolationEnabled(dir); err != nil || active || len(nativeplugin.Contributions(mygoFeatureDomain)) != 0 {
		t.Fatal("deactivation not persisted", err)
	}
}

// The known host-backed plugin is not a general permission to enable an
// arbitrary IR declaration. Keep unrelated controls off until backed by storage.
func TestNativePluginUnknownSettingUnavailable(t *testing.T) {
	view := ui.NewTester(func(c *ui.Context) {
		mygoFeatureSettings(c, nativeplugin.SlotContribution{DeclaredTitle: "无存储的设置", Name: mygoFeatureSlot})
	}, 640, 300)
	view.SetLocale("zh-CN")
	view.Frame()
	sw, ok := view.AccessByRole(ui.RoleSwitch, "无存储的设置")
	if !ok || !sw.Disabled || sw.Checked || !view.HasText("不可用") {
		t.Fatalf("unbacked switch %+v", sw)
	}
}
