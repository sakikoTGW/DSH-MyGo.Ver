package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// The More flyout keeps its open state outside a desktop, so each test starts
// and ends from a closed flyout whatever ran before it.
func resetSidebarMoreFlyout(t *testing.T) {
	t.Helper()
	sidebarMoreFlyout.open, sidebarMoreFlyout.leftAt = false, time.Time{}
	t.Cleanup(func() { sidebarMoreFlyout.open, sidebarMoreFlyout.leftAt = false, time.Time{} })
}

// The installed Harness window is frameless: content starts at the window edge,
// and the 40px caption owns the sidebar toggle at its official Windows spot
// (left 12, vertically centred in the strip) instead of the brand row.
func TestOfficialShellCaptionOwnsTheSidebarToggle(t *testing.T) {
	a := &desktop{}
	view := ui.NewTester(func(c *ui.Context) {
		c.SetMenuPresentation(ui.PopoverMenus)
		ui.Column(c).Fill().Children(func() {
			a.titleStrip(c)
			ui.Row(c).Grow(1).AlignItems(ui.Stretch).Children(func() { a.sidebar(c) })
		})
	}, 1024, 768)
	view.SetLocale("zh-CN")
	for _, gone := range []string{"文件", "视图", "运行", "帮助", "最小化", "最大化或还原", "关闭窗口"} {
		if _, ok := view.Find(gone); ok {
			t.Fatalf("removed Tauri chrome still renders %q: %q", gone, view.Texts())
		}
	}
	toggle, ok := view.Find("收起侧边栏")
	if !ok {
		t.Fatalf("caption is missing the sidebar toggle: %q", view.Texts())
	}
	// SidebarRoot.module.css:52-58,114-119 fixes a 28px control at x12,y6.
	if toggle.X != 12 || toggle.Y != 6 || toggle.W != 28 || toggle.H != 28 {
		t.Fatalf("caption toggle rect = %.1f,%.1f %.1fx%.1f, want 12,6 28x28", toggle.X, toggle.Y, toggle.W, toggle.H)
	}
	if err := view.Click("收起侧边栏"); err != nil {
		t.Fatalf("caption toggle is not clickable: %v", err)
	}
	view.Frame()
	if !a.sidebarCollapsed {
		t.Fatal("caption toggle did not collapse the sidebar")
	}
	collapsedToggle, ok := view.Find("展开侧边栏")
	if !ok {
		t.Fatalf("collapsed caption is missing its expand control: %q", view.Texts())
	}
	if collapsedToggle.X != 12 || collapsedToggle.Y != 6 || collapsedToggle.W != 28 || collapsedToggle.H != 28 {
		t.Fatalf("collapsed toggle rect = %.1f,%.1f %.1fx%.1f, want 12,6 28x28",
			collapsedToggle.X, collapsedToggle.Y, collapsedToggle.W, collapsedToggle.H)
	}
	if err := view.Click("展开侧边栏"); err != nil {
		t.Fatal(err)
	}
	if a.sidebarCollapsed {
		t.Fatal("collapsed caption toggle did not expand again")
	}
}

// The caption draws the application menu only. The window controls belong to
// the operating system's overlay (apps/desktop main.ts titleBarOverlay), so the
// page must not paint a second − ▢ ✕ set beside them.
func TestOfficialShellCaptionLeavesWindowControlsToTheNativeOverlay(t *testing.T) {
	a := &desktop{}
	view := ui.NewTester(func(c *ui.Context) {
		c.SetMenuPresentation(ui.PopoverMenus)
		a.titleStrip(c)
	}, 1024, 768)
	view.SetLocale("zh-CN")
	for _, gone := range []string{"最小化", "最大化", "关闭"} {
		if _, ok := view.Find(gone); ok {
			t.Fatalf("caption still draws the native control %q: %q", gone, view.Texts())
		}
	}
	for _, item := range []string{"应用", "编辑"} {
		if _, ok := view.Find(item); !ok {
			t.Fatalf("caption lost the native menubar %q: %q", item, view.Texts())
		}
	}
}

// The panel-list 更多 launcher is the official plugin flyout
// (entry-customization EntryMenuContent): browse other plugins and create your
// plugin, not the host-action menu the Tauri chrome used to carry. The host
// actions keep their own surfaces: settings in the account menu, the project
// picker in the workspace header, the command palette on the Plugins page, and
// About/Quit in the Windows caption's 应用 menu.
func TestOfficialShellMoreMenuIsThePluginFlyout(t *testing.T) {
	resetSidebarMoreFlyout(t)
	a := &desktop{}
	view := ui.NewTester(func(c *ui.Context) {
		c.SetMenuPresentation(ui.PopoverMenus)
		a.sidebar(c)
	}, 1024, 768)
	view.SetLocale("zh-CN")
	if err := view.Click("更多"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	for _, item := range []string{"浏览更多插件", "创建你的插件"} {
		if !view.HasText(item) {
			t.Fatalf("更多 flyout is missing %q: %q", item, view.Texts())
		}
	}
	for _, gone := range []string{"打开项目文件夹", "命令面板", "关于 DSH-MyGo", "退出"} {
		if _, ok := view.Find(gone); ok {
			t.Fatalf("更多 flyout still carries the host action %q: %q", gone, view.Texts())
		}
	}
}

// The host actions the removed Tauri menu bar carried stay reachable on their
// official surfaces: settings in the account menu (ui-account-notifications
// beside the sidebar account footer), the project picker in the workspace
// header, the command palette on the Plugins page (the installed client has no
// global palette; its Ctrl+K searches sessions), and About/Quit in the Windows
// caption's 应用 menu (apps/desktop preload-menu.ts).
func TestOfficialShellHostActionsKeepTheirOfficialSurfaces(t *testing.T) {
	resetSidebarMoreFlyout(t)
	a := nativeViewFixture()
	view := ui.NewTester(a.view, 1448, 838)
	view.SetLocale("zh-CN")

	// 设置: the account menu row opens the settings dialog.
	if err := view.Click("账号菜单"); err != nil {
		t.Fatalf("account menu is missing: %v; visible: %q", err, view.Texts())
	}
	if !view.HasText("设置") {
		t.Fatalf("account menu lost the settings action: %q", view.Texts())
	}
	if err := view.Click("设置"); err != nil {
		t.Fatalf("settings action is not clickable: %v", err)
	}
	if a.panel != "settings" {
		t.Fatalf("settings action opened panel %q, want settings", a.panel)
	}
	a.panel, a.settings.dialogOpen = "", false
	view.Frame()

	// 打开项目文件夹: the workspace header keeps the project picker.
	if _, ok := view.Find("添加或导入工作区 · Ctrl+O"); !ok {
		t.Fatalf("workspace header lost the project picker: %q", view.Texts())
	}

	// 命令面板: it belongs to the Plugins page now. The installed client has no
	// global palette, so the conversation header carries no palette button.
	if _, ok := view.Find("命令面板 · Ctrl+K"); ok {
		t.Fatalf("conversation header still carries the global palette button: %q", view.Texts())
	}
	if err := view.Click("插件"); err != nil {
		t.Fatalf("sidebar plugin entry: %v; visible: %q", err, view.Texts())
	}
	if a.panel != "plugins" {
		t.Fatalf("plugin entry opened panel %q, want plugins", a.panel)
	}
	if err := view.Click("命令面板"); err != nil {
		t.Fatalf("plugins page lost its command entry: %v; visible: %q", err, view.Texts())
	}
	if !a.paletteOpen || !view.HasText("查找命令") {
		t.Fatalf("the plugins page command entry did not open the palette: %q", view.Texts())
	}
	view.Key(0, ui.KeyEscape)
	if a.paletteOpen {
		t.Fatal("Escape did not close the palette opened from the plugins page")
	}
	a.panel = ""
	view.Frame()

	// 关于/退出: the caption's 应用 menu.
	if err := view.Click("应用"); err != nil {
		t.Fatalf("caption 应用 menu is missing: %v; visible: %q", err, view.Texts())
	}
	for _, item := range []string{"关于 DeepSeek Harness", "退出"} {
		if !view.HasText(item) {
			t.Fatalf("caption 应用 menu lost %q: %q", item, view.Texts())
		}
	}
}

// Ctrl+K is the installed client's session search (aria-keyshortcuts on the
// sidebar's 「搜索会话」), not a command palette: it opens the sidebar field
// with the keyboard and typing reaches it.
func TestOfficialShellCtrlKFocusesSessionSearch(t *testing.T) {
	a := nativeViewFixture()
	view := ui.NewTester(a.view, 1448, 838)
	view.SetLocale("zh-CN")
	view.KeyAt(ui.Cmd, ui.KeyK)
	view.Frame()
	if a.paletteOpen {
		t.Fatal("Ctrl+K opened the command palette; the installed client searches sessions")
	}
	if !a.workspaceSearching {
		t.Fatal("Ctrl+K did not open the sidebar session search")
	}
	if !view.HasText("搜索会话名称") || !view.Focused("搜索会话名称") {
		t.Fatalf("Ctrl+K did not focus the session search field: %q", view.Texts())
	}
	view.Type("验收")
	view.Frame()
	if a.workspaceQuery != "验收" {
		t.Fatalf("typing after Ctrl+K went elsewhere: query=%q", a.workspaceQuery)
	}
}
