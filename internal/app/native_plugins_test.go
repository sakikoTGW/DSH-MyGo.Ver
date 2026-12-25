package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dsh-mygo/internal/plugins/nativeplugin"
	"dsh-mygo/internal/plugins/shared/slots"
	"github.com/egoist/mygo/ui"
)

// native_plugins_test.go covers the integration, not the runtime: the fixtures
// the transpiler already produced are copied into a throwaway state directory,
// loaded the way startup loads them, and the plugin management page is built
// with ui.Tester so "no panic, and the list has content" is a measured fact.

// nativePluginInstance is one fixture copied into a state directory. The copy
// is the install step: <stateDir>/native-plugins/<name>/{plugin.ir.json,logic.js}.
type nativePluginInstance struct{ name, dir string }

// installNativePluginFixtures copies the `expected/` outputs of the named
// fixtures into <stateDir>/native-plugins/<name>/, the layout runtime.md §11.1
// defines, and returns what it installed.
func installNativePluginFixtures(t *testing.T, stateDir string, names ...string) []nativePluginInstance {
	t.Helper()
	root := nativePluginStateDir(stateDir)
	installed := make([]nativePluginInstance, 0, len(names))
	for _, name := range names {
		source := filepath.Join("tests", "native-plugin", "fixtures", name, "expected")
		target := filepath.Join(root, name)
		if err := os.MkdirAll(target, 0o700); err != nil {
			t.Fatalf("create plugin directory %s: %v", target, err)
		}
		for _, file := range []string{nativeplugin.IRFileName, nativeplugin.LogicFileName} {
			data, err := os.ReadFile(filepath.Join(source, file))
			if err != nil {
				t.Fatalf("read fixture %s/%s: %v", name, file, err)
			}
			if err := os.WriteFile(filepath.Join(target, file), data, 0o600); err != nil {
				t.Fatalf("install fixture %s/%s: %v", name, file, err)
			}
		}
		installed = append(installed, nativePluginInstance{name: name, dir: target})
	}
	return installed
}

// nativePluginPageTestDesktop is a desktop with the plugin page's prerequisites
// and nothing else: no window, no Host connection.
func nativePluginPageTestDesktop() *desktop {
	a := pluginTestDesktop()
	a.plugins.Status = "ready"
	return a
}

// nativePluginTestView builds the plugin management page in a tester.
func nativePluginTestView(a *desktop, w, h int) *ui.Tester {
	return ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Background(workbenchTheme.Background).Font(workbenchTheme.Font).FontSize(14).Children(func() {
			a.pluginsView(c)
		})
	}, w, h)
}

// TestNativePluginsLoadAndRender is the integration's proof: the fixtures load
// through the same call startup makes, adopt their slots without a panic, and
// the plugin page lists them — with the slot text, the load state, and the
// problem counts a user reads — and expands a card.
func TestNativePluginsLoadAndRender(t *testing.T) {
	stateDir := t.TempDir()
	installed := installNativePluginFixtures(t, stateDir, "ui-settings-session-log", "ui-action-cards")
	// A plugin directory that cannot parse is the failure path: it must appear
	// in the list as a failure, not stop the others or the application.
	broken := filepath.Join(nativePluginStateDir(stateDir), "broken-native-plugin")
	if err := os.MkdirAll(broken, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(broken, nativeplugin.IRFileName), []byte(`{"version": 0}`), 0o600); err != nil {
		t.Fatal(err)
	}

	// Startup order: bind the official primitives once, then load.
	bindNativePluginPrimitives()
	if nativeplugin.Icons() == nil {
		t.Fatal("BindPrimitives installed no artwork set")
	}

	a := nativePluginPageTestDesktop()
	// The UI language the host hands to the plugins, as the saved preference
	// provides it; the session-log fixture picks its own copy by locale.
	a.settings.locale = "zh-CN"
	started := time.Now()
	runtimes, failures, index, err := loadNativePluginsIn(stateDir, a.nativePluginHostServices())
	if err != nil {
		t.Fatalf("loadNativePluginsIn: %v", err)
	}
	if len(runtimes) != len(installed) {
		t.Fatalf("loaded %d runtimes, want %d", len(runtimes), len(installed))
	}
	if len(failures) != 1 || failures[0].Plugin != "broken-native-plugin" {
		t.Fatalf("failures = %v, want exactly the broken plugin", failures)
	}
	if len(failures[0].Error()) == 0 {
		t.Fatal("the broken plugin's failure carries no message")
	}
	for _, runtime := range runtimes {
		if index.Dirs[runtime] == "" {
			t.Fatalf("%s has no directory to reload from", runtime.PluginName())
		}
	}

	a.adoptNativePlugins(runtimes, failures, index, nil, time.Since(started))
	if !a.nativePlugins.Loaded || a.nativePlugins.Loading {
		t.Fatalf("adopt left loading=%v loaded=%v", a.nativePlugins.Loading, a.nativePlugins.Loaded)
	}

	// settings.* goes into the kernel registry the settings page reads. The ID
	// stays the full package name (settings.active, cleanups and callers use
	// it); the short navigation label is the runtime's section Title.
	titles := map[string]string{}
	for _, section := range slots.SettingsSections() {
		titles[section.ID] = section.Title
	}
	for _, runtime := range a.nativePlugins.Runtimes {
		for _, name := range runtime.SlotNames() {
			if !strings.HasPrefix(name, "settings.") || name == "settings.models.footer" {
				continue
			}
			want := runtime.PluginName() + ":" + name
			title, ok := titles[want]
			if !ok {
				t.Fatalf("settings slot %q is not registered as %q (have %v)", name, want, titles)
			}
			if title == "" || title == want || strings.Contains(title, "@") || strings.Contains(title, "dsh-client-ui-") {
				t.Fatalf("settings slot %q has no short navigation title: %q", want, title)
			}
		}
	}
	sessionID := "@deepseek-ai/dsh-client-ui-settings-session-log:settings.general.item"
	if got := titles[sessionID]; got != "settings-session-log" {
		t.Fatalf("session-log section title = %q, want settings-session-log", got)
	}
	actionID := "@deepseek-ai/dsh-client-ui-action-cards:settings.general.item"
	if got := titles[actionID]; got != "action-cards" {
		t.Fatalf("action-cards section title = %q, want action-cards", got)
	}
	if _, ok := titles["session-log:settings.general.item"]; ok {
		t.Fatal("a shortened ID is registered; the runtime owns the full ID")
	}
	t.Cleanup(func() { a.closeNativePlugins() })

	// The shells without a seat stay in the ordered catalogs the directory
	// interface exposes; this release renders none of them.
	shell := a.NativeSlots().Domain("shell")
	if len(shell) != 1 || shell[0].Name != "shell.overlay" {
		t.Fatalf("shell catalog = %v, want the fixture's shell.overlay contribution", shell)
	}
	if got := len(a.NativeSlots().Sidebar()); got != 0 {
		t.Fatalf("sidebar catalog has %d contributions, want none", got)
	}

	// Each instance materializes its own tree. View is what a host with no slot
	// seat draws, so building it here is the render half of the contract.
	for _, runtime := range a.nativePlugins.Runtimes {
		runtime := runtime
		view := ui.NewTester(func(c *ui.Context) {
			c.SetTheme(workbenchTheme)
			ui.Column(c).Fill().Background(workbenchTheme.Background).Children(func() { runtime.View(c) })
		}, 720, 480)
		view.Frame()
		if runtime.Renders() == 0 {
			t.Fatalf("%s built no frame", runtime.PluginName())
		}
	}

	// The settings slot itself renders through the kernel registry: selecting
	// the registered section builds the plugin's component, not a placeholder.
	// Renders() is the runtime's own frame count, so this measures the kernel
	// calling the contribution rather than the copy the fixture happens to show.
	var sessionLog *nativeplugin.Runtime
	for _, runtime := range a.nativePlugins.Runtimes {
		if strings.Contains(runtime.PluginName(), "session-log") {
			sessionLog = runtime
		}
	}
	if sessionLog == nil {
		t.Fatal("the session-log fixture did not load")
	}
	rendersBefore := sessionLog.Renders()
	section := sessionLog.PluginName() + ":settings.general.item"
	a.settings.active = section
	body := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Background(workbenchTheme.Background).Children(func() { a.settingsContent(c) })
	}, 720, 480)
	body.Frame()
	if sessionLog.Renders() <= rendersBefore {
		t.Fatalf("the registered settings section %q did not reach the plugin (renders %d -> %d); page text:\n%s",
			section, rendersBefore, sessionLog.Renders(), strings.Join(body.Texts(), "\n"))
	}
	if len(body.Texts()) == 0 {
		t.Fatalf("the registered settings section %q drew nothing", section)
	}

	// The plugin page: every loaded plugin, its slot, its state, and the one
	// that failed.
	page := nativePluginTestView(a, 1090, 790)
	page.Frame()
	texts := strings.Join(page.Texts(), "\n")
	for _, want := range []string{"已安装插件", "加载失败"} {
		if !page.HasText(want) {
			t.Fatalf("plugin page does not show %q; page text:\n%s", want, texts)
		}
	}
	// Card titles come from the same SlotContribution.Title as the settings
	// navigation, never from the old pluginShortName display name.
	cardTitles := map[string]bool{}
	for _, runtime := range a.nativePlugins.Runtimes {
		contributions := runtime.Slots()
		if len(contributions) == 0 {
			continue
		}
		want := contributions[0].Title()
		cardTitles[want] = true
		if !page.HasText(want) {
			t.Fatalf("plugin card does not show the runtime title %q; page text:\n%s", want, texts)
		}
	}
	for _, want := range []string{"settings-session-log", "action-cards"} {
		if !cardTitles[want] {
			t.Fatalf("card titles = %v, want settings-session-log and action-cards", cardTitles)
		}
	}
	for _, old := range []string{"ui-settings-session-log", "ui-action-cards"} {
		if page.HasText(old) {
			t.Fatalf("plugin card still shows the pluginShortName form %q; page text:\n%s", old, texts)
		}
	}
	if page.HasText("@deepseek-ai/dsh-client-ui-settings-session-log") {
		t.Fatalf("plugin page still shows the full package name; page text:\n%s", texts)
	}
	if page.HasText("重新加载") || page.HasText("settings.general.item") || page.HasText("shell.overlay") {
		t.Fatalf("collapsed plugin cards leaked maintenance details; page text:\n%s", texts)
	}

	// Expanding the failure card shows the loader's error, which is what the
	// reader needs to fix the plugin.
	const brokenEntry = "原生插件 broken-native-plugin, 加载失败"
	if err := page.Click(brokenEntry); err != nil {
		t.Fatalf("click the failure card: %v", err)
	}
	page.Frame()
	if !page.HasText("目录") || !page.HasText("错误") {
		t.Fatalf("expanded failure card does not show its details; page text:\n%s", strings.Join(page.Texts(), "\n"))
	}

	// Restore the list before opening each loaded plugin: diagnostics and reload
	// are details of the owning row, not controls competing with its summary.
	if err := page.Click(brokenEntry); err != nil {
		t.Fatal(err)
	}
	page.Frame()
	for _, runtime := range a.nativePlugins.Runtimes {
		name := runtime.PluginName()
		switchLabel := "启用 " + nativePluginDisplayTitle(runtime)
		if sw, ok := page.AccessByRole(ui.RoleSwitch, switchLabel); !ok || !sw.Checked || sw.Disabled {
			t.Fatalf("active runtime switch %q missing: %v", switchLabel, page.Texts())
		}
		before := runtime.Renders()
		if err := page.Click("查看 " + nativePluginDisplayTitle(runtime)); err != nil {
			t.Fatalf("open %s: %v", name, err)
		}
		page.Frame()
		if runtime.Renders() <= before {
			t.Fatalf("details did not render the registered settings for %s", name)
		}
		for _, slot := range runtime.SlotNames() {
			if !page.HasText(slot) {
				t.Fatalf("expanded %s omitted extension %q; text:\n%s", name, slot, strings.Join(page.Texts(), "\n"))
			}
		}
		if !page.HasText(nativePluginReloadLabel(nativePluginDisplayTitle(runtime))) {
			t.Fatalf("expanded %s has no reload control", name)
		}
		if !page.HasText("没有报告问题") && !page.HasText("缺失图标") && !page.HasText("部分实现的组件") {
			t.Fatalf("expanded %s card shows no detail body; page text:\n%s", name, strings.Join(page.Texts(), "\n"))
		}
		if err := page.Click("返回插件"); err != nil {
			t.Fatalf("return from %s detail: %v", name, err)
		}
		page.Frame()
	}
}

// nativePluginDialogDesktop is the workbench the settings modal needs. The
// modal is the only 164 DIP settings navigation in the application, so the
// navigation test renders it rather than settingsView at full width.
func nativePluginDialogDesktop(t *testing.T) *desktop {
	t.Helper()
	a := &desktop{stateDir: t.TempDir(), panel: "settings"}
	a.admin.connecting = true
	a.account.loaded = true
	a.account.view = &accountView{Status: "signed-out"}
	a.plugins.Status = "ready"
	a.modelEditor.loaded = true
	a.settings.loaded, a.settings.writable, a.settings.presetsLoaded = true, true, true
	return a
}

// nativePluginDialogView renders the real settings dialog, whose navigation is
// 164 DIP wide, at the window size the desktop uses.
func nativePluginDialogView(t *testing.T, a *desktop) *ui.Tester {
	t.Helper()
	view := ui.NewTester(a.view, 1448, 838)
	view.SetLocale("zh-CN")
	return view
}

// TestNativePluginSettingsNavShortLabelAndHit is the navigation contract: each
// plugin registers its settings section under the runtime's full package ID,
// the dialog shows the runtime's short section Title in one 40 DIP row, a click
// selects exactly that section, the dialog does not reset it on the following
// frames, and the plugin's own component is what the content pane builds.
func TestNativePluginSettingsNavShortLabelAndHit(t *testing.T) {
	stateDir := t.TempDir()
	installNativePluginFixtures(t, stateDir, "ui-settings-session-log", "ui-action-cards")
	bindNativePluginPrimitives()
	a := nativePluginDialogDesktop(t)
	a.stateDir = stateDir
	runtimes, failures, index, err := loadNativePluginsIn(stateDir, a.nativePluginHostServices())
	if err != nil {
		t.Fatalf("loadNativePluginsIn: %v", err)
	}
	if len(failures) != 0 {
		t.Fatalf("loading the two fixtures failed: %v", failures)
	}
	a.adoptNativePlugins(runtimes, failures, index, nil, time.Since(time.Now()))
	t.Cleanup(func() { a.closeNativePlugins() })

	// The navigation label is whatever the kernel section carries as its Title;
	// the ID stays the runtime's full package name.
	titles := map[string]string{}
	for _, section := range slots.SettingsSections() {
		titles[section.ID] = section.Title
	}
	view := nativePluginDialogView(t, a)
	checked := 0
	for _, runtime := range runtimes {
		slot := ""
		for _, name := range runtime.SlotNames() {
			if name == "settings.general.item" {
				slot = name
			}
		}
		if slot == "" {
			continue
		}
		id := runtime.PluginName() + ":" + slot
		label := titles[id]
		if label == "" || label == id || strings.Contains(label, "@") || strings.Contains(label, "dsh-client-ui-") {
			t.Fatalf("the settings section %q has no short navigation title: %q", id, label)
		}
		if !view.HasText(label) {
			t.Fatalf("the settings dialog does not list the plugin section %q; texts:\n%s", label, strings.Join(view.Texts(), "\n"))
		}
		renders := runtime.Renders()
		// Clicking by title is only reliable when the label stays inside its
		// fixed row: an overflowing label covers the next row and the hit test
		// lands on that row instead (ui.Tester reports "not the input target").
		if err := view.Click(label); err != nil {
			t.Fatalf("click the %q navigation row: %v", label, err)
		}
		if a.settings.active != id {
			t.Fatalf("clicking %q selected %q, want the full ID %q", label, a.settings.active, id)
		}
		view.Frame()
		view.Frame()
		if a.settings.active != id {
			t.Fatalf("the settings dialog reset the plugin destination %q to %q after two frames", id, a.settings.active)
		}
		if runtime.Renders() <= renders {
			t.Fatalf("the selected section %q did not build the plugin component (renders %d -> %d)", id, renders, runtime.Renders())
		}
		checked++
	}
	if checked != 2 {
		t.Fatalf("checked %d plugin settings sections, want 2", checked)
	}
}

// TestNativePluginReloadCard covers the card's reload control: a reload
// re-reads the directory and refreshes the card (new name, new slot
// registration), and a directory that no longer parses is reported on the card
// while the running document keeps rendering instead of crashing.
func TestNativePluginReloadCard(t *testing.T) {
	stateDir := t.TempDir()
	installed := installNativePluginFixtures(t, stateDir, "ui-settings-session-log")
	bindNativePluginPrimitives()
	a := nativePluginPageTestDesktop()
	a.stateDir = stateDir
	runtimes, failures, index, err := loadNativePluginsIn(stateDir, a.nativePluginHostServices())
	if err != nil {
		t.Fatalf("loadNativePluginsIn: %v", err)
	}
	if len(runtimes) != 1 || len(failures) != 0 {
		t.Fatalf("runtimes=%d failures=%d, want the one fixture", len(runtimes), len(failures))
	}
	a.adoptNativePlugins(runtimes, failures, index, nil, 0)
	t.Cleanup(func() { a.closeNativePlugins() })
	runtime := a.nativePlugins.Runtimes[0]
	oldName := runtime.PluginName()
	if oldName != "@deepseek-ai/dsh-client-ui-settings-session-log" {
		t.Fatalf("the fixture loaded as %q, want its full package name", oldName)
	}

	page := nativePluginTestView(a, 1090, 790)
	page.Frame()
	oldTitle := nativePluginDisplayTitle(runtime)
	if oldTitle != "settings-session-log" {
		t.Fatalf("the card title is %q, want the runtime title settings-session-log", oldTitle)
	}
	if page.HasText(nativePluginReloadLabel(oldTitle)) {
		t.Fatal("a collapsed plugin exposes its maintenance action")
	}
	if err := page.Click("查看 " + oldTitle); err != nil {
		t.Fatalf("open plugin maintenance: %v", err)
	}
	page.Frame()
	if !page.HasText(nativePluginReloadLabel(oldTitle)) {
		t.Fatalf("the expanded card has no reload control; texts:\n%s", strings.Join(page.Texts(), "\n"))
	}

	// A reload reads the directory again: rename the package in its IR and the
	// card, the runtime name, and the slot registration all follow.
	irPath := filepath.Join(installed[0].dir, nativeplugin.IRFileName)
	document := map[string]any{}
	data, err := os.ReadFile(irPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &document); err != nil {
		t.Fatal(err)
	}
	plugin, ok := document["plugin"].(map[string]any)
	if !ok {
		t.Fatalf("the fixture IR has no plugin object: %v", document["plugin"])
	}
	plugin["name"] = "@deepseek-ai/dsh-client-ui-settings-session-log-reloaded"
	updated, err := json.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(irPath, updated, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := page.Click(nativePluginReloadLabel(oldTitle)); err != nil {
		t.Fatalf("click reload: %v", err)
	}
	newName := "@deepseek-ai/dsh-client-ui-settings-session-log-reloaded"
	if got := runtime.PluginName(); got != newName {
		t.Fatalf("reload left the plugin named %q, want %q", got, newName)
	}
	if len(a.nativePlugins.ReloadErrors) != 0 {
		t.Fatalf("a successful reload reported an error: %v", a.nativePlugins.ReloadErrors)
	}
	page.Frame()
	newTitle := nativePluginDisplayTitle(runtime)
	if newTitle != "settings-session-log-reloaded" {
		t.Fatalf("the card title after reload is %q, want the reloaded package tail", newTitle)
	}
	if !page.HasText("返回插件") || !page.HasText(newTitle) || !page.HasText(nativePluginReloadLabel(newTitle)) {
		t.Fatalf("renamed runtime did not remain in its refreshed detail view; texts:\n%s", strings.Join(page.Texts(), "\n"))
	}
	newID := newName + ":settings.general.item"
	if !settingsSectionRegistered(newID) {
		t.Fatal("the reloaded plugin's settings section was not re-registered")
	}
	if settingsSectionRegistered(oldName + ":settings.general.item") {
		t.Fatal("the reload left the old settings section registered")
	}

	// Mid-reload the control says so and refuses a second press; a re-entrant
	// call is ignored as well.
	a.nativePlugins.Reloading[runtime] = true
	page.Frame()
	if !page.HasText("重新加载中…") {
		t.Fatalf("a reload in flight is not reported on the card; texts:\n%s", strings.Join(page.Texts(), "\n"))
	}
	reloadingLabel := "重新加载中… " + newTitle
	info, ok := page.AccessByRole(ui.RoleButton, reloadingLabel)
	if !ok || !info.Disabled {
		t.Fatalf("the mid-reload control is not a disabled button: ok=%v disabled=%v", ok, info.Disabled)
	}
	if err := page.Click(nativePluginReloadLabel(newTitle)); err == nil {
		t.Fatal("a mid-reload control still accepted a press")
	}
	a.reloadNativePlugin(runtime)
	if len(a.nativePlugins.ReloadErrors) != 0 || runtime.PluginName() != newName {
		t.Fatal("a re-entrant reload ran while one was already in flight")
	}
	delete(a.nativePlugins.Reloading, runtime)
	page.Frame()

	// A directory that cannot be parsed must be reported on the card, not end
	// the frame: the runtime keeps the document it already runs.
	if err := os.WriteFile(irPath, []byte(`{"version": 0}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := page.Click(nativePluginReloadLabel(newTitle)); err != nil {
		t.Fatalf("click reload after corrupting the IR: %v", err)
	}
	page.Frame()
	reloadError := a.nativePlugins.ReloadErrors[runtime]
	if reloadError == "" {
		t.Fatal("a failed reload recorded no error")
	}
	if !page.HasText("重新加载失败") || !page.HasText(reloadError) {
		t.Fatalf("the card does not show the reload failure; texts:\n%s", strings.Join(page.Texts(), "\n"))
	}
	if got := runtime.PluginName(); got != newName {
		t.Fatalf("a failed reload replaced the running document (name %q)", got)
	}
	before := runtime.Renders()
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Background(workbenchTheme.Background).Children(func() { runtime.View(c) })
	}, 720, 480)
	view.Frame()
	if runtime.Renders() <= before {
		t.Fatal("the plugin stopped rendering after a failed reload")
	}
}

// TestNativePluginStartupWithoutInstall covers a state root that has never had
// a plugin: the loader reports nothing (not an error), and the page explains
// itself instead of going blank.
func TestNativePluginStartupWithoutInstall(t *testing.T) {
	stateDir := t.TempDir()
	a := nativePluginPageTestDesktop()
	runtimes, failures, index, err := loadNativePluginsIn(stateDir, a.nativePluginHostServices())
	if err != nil {
		t.Fatalf("loadNativePluginsIn: %v", err)
	}
	if len(runtimes) != 0 || len(failures) != 0 || len(index.Dirs) != 0 {
		t.Fatalf("runtimes=%d failures=%d dirs=%d, want none of them", len(runtimes), len(failures), len(index.Dirs))
	}
	a.adoptNativePlugins(runtimes, failures, index, nil, 0)
	page := nativePluginTestView(a, 900, 600)
	page.Frame()
	if page.HasText("MyGo 插件") || page.HasText("已安装插件") || page.HasText("还没有安装原生插件") {
		t.Fatalf("empty native directory rendered an empty section or placeholder; text:\n%s", strings.Join(page.Texts(), "\n"))
	}
	for _, forbidden := range []string{"GenUI", "DSH-MyGo", "内置", "@changfenhuang/dsh-genui"} {
		if page.HasText(forbidden) {
			t.Fatalf("empty native directory listed %q although the loader loaded nothing; text:\n%s", forbidden, strings.Join(page.Texts(), "\n"))
		}
	}
}

// TestNativePluginHostServicesRoutesCall covers the host surface without a live
// Host: a malformed method is refused by name, and an unavailable connection is
// refused rather than blocking.
func TestNativePluginHostServicesRoutesCall(t *testing.T) {
	a := &desktop{}
	if _, err := a.nativePluginHostCall("no-separator", nil); err == nil {
		t.Fatal("a method without a service was accepted")
	}
	if _, err := a.nativePluginHostCall("pluginManager.listBundles", nil); err == nil {
		t.Fatal("a host call without a connection was accepted")
	}
	services := a.nativePluginHostServices()
	if services.Now == nil || services.OpenURL == nil || services.Translate == nil || services.HostCall == nil {
		t.Fatal("host services left a required function nil")
	}
	if got := services.Translate("插件"); got != "插件" {
		t.Fatalf("translation outside English changed the copy: %q", got)
	}
	if now := services.Now(); now.IsZero() {
		t.Fatal("the host clock returned the zero time")
	}
	// English is the saved language in this frame: static copy goes through the
	// official catalog, and anything the catalog lacks stays as written.
	a.settings.locale = "en"
	if got := services.Translate("API 地址"); got != "Base URL" {
		t.Fatalf("English translation = %q, want Base URL", got)
	}
	if got := services.Translate("not a catalogued string"); got != "not a catalogued string" {
		t.Fatalf("uncatalogued copy was rewritten: %q", got)
	}
}
