package app

import (
	"os"
	"path/filepath"
	"testing"

	"dsh-mygo/internal/plugins/nativeplugin"
	"github.com/egoist/mygo/ui"
)

func TestNativePluginSwitchPersistsAndReconciles(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(nativePluginStateDir(root), "workspace-isolation")
	launch := func() *desktop {
		installBundledNativePlugins(root)
		a := nativePluginPageTestDesktop()
		a.stateDir = root
		a.memoryPlugin = memoryPluginEnabled(root)
		isolated, err := workspaceIsolationEnabled(dir)
		if err != nil {
			t.Fatal(err)
		}
		a.isolateWorkspaces = isolated
		runtimes, failures, index, err := loadNativePluginsIn(root, a.nativePluginHostServices())
		if err != nil || len(failures) != 0 {
			t.Fatalf("unexpected load failure %v %v", err, failures)
		}
		a.adoptNativePlugins(runtimes, failures, index, nil, 0)
		return a
	}

	a := launch()
	page := nativePluginTestView(a, 900, 640)
	const label = "启用 工作区隔离"
	check := func(enabled bool) {
		t.Helper()
		page.Frame()
		sw, ok := page.AccessByRole(ui.RoleSwitch, label)
		if !ok || sw.Disabled || sw.Checked != enabled || !page.HasText("MyGo") {
			t.Fatalf("wrong toggle %+v, texts %v", sw, page.Texts())
		}
		want := 0
		if enabled {
			want = 1
		}
		active := bundledPluginCount(t) - 1 + want
		if len(a.nativePlugins.Runtimes) != active || len(a.nativePlugins.Disabled) != 1-want ||
			len(nativeplugin.Contributions(mygoFeatureDomain)) != want || len(a.nativePlugins.SlotCleanups) != active {
			t.Fatalf("switch, runtimes and registered slots diverged; enabled=%t texts=%v", enabled, page.Texts())
		}
	}
	click := func() {
		t.Helper()
		if err := page.Click(label); err != nil {
			t.Fatal(err)
		}
		page.Frame()
		if a.plugins.NativeDetail != "" || a.plugins.Detail != "" {
			t.Fatal("clicking the switch opened details")
		}
	}
	defer func() { a.closeNativePlugins() }()
	check(false)
	marker := filepath.Join(dir, isolationChoiceFile)
	if err := os.Mkdir(marker, 0700); err != nil {
		t.Fatal(err)
	}
	click()
	check(false)
	if !page.HasText("无法更改插件状态") {
		t.Fatal("write failure was hidden")
	}
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}
	click()
	check(true)
	if !page.HasText("重启应用") || a.isolateWorkspaces {
		t.Fatal("switch must stage the next launch without mixing live clients")
	}
	click()
	check(false)
	if page.HasText("重启应用") {
		t.Fatal("reverting should remove the restart prompt")
	}
	if page.HasText("无法更改插件状态") {
		t.Fatal("successful retry left the previous error")
	}
	if err := a.nativeModulesFace().reconcile(); err != nil {
		t.Fatal(err)
	}
	check(false)
	a.closeNativePlugins()

	// An invalid module would fail immediately if startup executed it.
	logic := filepath.Join(dir, nativeplugin.LogicFileName)
	original, err := os.ReadFile(logic)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(logic); err != nil {
		t.Fatal(err)
	}
	a = launch()
	page = nativePluginTestView(a, 900, 640)
	check(false)
	click()
	check(false)
	if !page.HasText("无法更改插件状态") {
		t.Fatal("activation failure was hidden")
	}
	if err := os.WriteFile(logic, original, 0600); err != nil {
		t.Fatal(err)
	}
	click()
	check(true)
	if err := a.nativeModulesFace().reconcile(); err != nil {
		t.Fatal(err)
	}
	check(true)
	a.closeNativePlugins()
	a = launch()
	page = nativePluginTestView(a, 900, 640)
	check(true)
	if !a.isolateWorkspaces || page.HasText("重启应用") {
		t.Fatal("workspace isolation failed to survive relaunch")
	}
	if err := page.Click("查看 工作区隔离"); err != nil {
		t.Fatal(err)
	}
	for _, enabled := range []bool{false, true} {
		if err := page.Click(label); err != nil {
			t.Fatal(err)
		}
		check(enabled)
		if !page.HasText("返回插件") || !page.HasText("每个工作区独立数据目录") || page.HasText("重启应用") == enabled {
			t.Fatalf("detail did not follow plugin availability: %v", page.Texts())
		}
	}
}

func TestNativePluginInstalledAlongsideBundles(t *testing.T) {
	root := t.TempDir()
	installBundledNativePlugins(root)
	a := pluginHomeFixture()
	a.stateDir = root
	a.memoryPlugin = memoryPluginEnabled(root)
	a.plugins.Bundles = append(a.plugins.Bundles, pluginBundle{Name: "mygo.a-dsh-package", Installed: true, Meta: pluginMeta{Title: pluginText(`"普通插件"`)}})
	a.plugins.Entries = []pluginEntry{{ModuleName: "@deepseek-ai/dsh-plugin-market", Enabled: true, FiberPhase: "active"}}
	runtimes, failures, index, err := loadNativePluginsIn(root, a.nativePluginHostServices())
	if err != nil || len(failures) != 0 {
		t.Fatalf("load: %v %v", err, failures)
	}
	a.adoptNativePlugins(runtimes, failures, index, nil, 0)
	defer a.closeNativePlugins()
	view := nativePluginTestView(a, 1000, 1050)
	view.Frame()
	headers, marks, entries := 0, 0, 0
	for _, text := range view.Texts() {
		switch text {
		case "已安装插件":
			headers++
		case "MyGo":
			marks++
		case "查看 工作区隔离":
			entries++
		}
	}
	if headers != 1 || marks != bundledPluginCount(t) || entries != 1 || !view.HasText("查看 内存优化") {
		t.Fatalf("unexpected grouping: %v", view.Texts())
	}
	dsh, ok := view.AccessByRole(ui.RoleSwitch, "启用 普通插件")
	local, found := view.AccessByRole(ui.RoleSwitch, "启用 工作区隔离")
	header, present := view.Find("已安装插件")
	experimental, visible := view.Find("实验性插件")
	if !ok || !found || !present || !visible || local.Bounds.Y <= experimental.Y || local.Bounds.Y >= header.Y || dsh.Bounds.Y < header.Y || dsh.Bounds.X != local.Bounds.X || dsh.Checked || local.Checked {
		t.Fatalf("inconsistent rows: %+v %+v", dsh, local)
	}
	pluginHomeEvidence(t, "plugins-installed-together", view)
	if err := view.Click("更多"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if !view.HasText("查看 工作区隔离") || view.HasText("普通插件") {
		t.Fatalf("wrong More page: %v", view.Texts())
	}
	if err := view.Click("查看 工作区隔离"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if err := view.Click("返回 实验性插件"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if !a.plugins.More || a.plugins.NativeDetail != "" {
		t.Fatal("back lost More page")
	}
	if err := view.Click("返回插件"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	view.SetSize(700, 500)
	a.plugins.Scroll.Y = 800
	view.Frame()
	saved := a.plugins.Scroll.Y
	if err := view.Click("查看 工作区隔离"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if err := view.Click("返回插件"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if saved < 1 || a.plugins.Scroll.Y != saved {
		t.Fatalf("lost scroll position: %f -> %f", saved, a.plugins.Scroll.Y)
	}
	a.plugins.Status = "unavailable"
	view.Frame()
	if !view.HasText("实验性插件") || !view.HasText("查看 工作区隔离") ||
		!view.HasText("已安装插件") || !view.HasText("查看 内存优化") || view.HasText("普通插件") {
		t.Fatalf("incorrect native plugins without DSH inventory: %v", view.Texts())
	}
}
