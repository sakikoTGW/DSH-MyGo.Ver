package app

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestOfficialShellTitleMenusNavigateWithKeyboardAndPreserveEditorFocus(t *testing.T) {
	a := &desktop{}
	value := "keyboard menu selection"
	view := ui.NewTester(func(c *ui.Context) {
		c.SetKeyboardCapture(func(input ui.InputEvent) bool {
			return a.captureTitleMenuInput(input)
		})
		ui.Column(c).Fill().Children(func() {
			a.titleStrip(c)
			ui.TextArea(c, &value).Height(140).FillWidth().Label("编辑字段")
		})
	}, 1024, 768)
	view.SetLocale("zh-CN")
	click := func(label string) {
		t.Helper()
		if err := view.Click(label); err != nil {
			t.Fatal(err)
		}
		view.Frame()
	}
	click("编辑字段")
	click("编辑")
	if !view.Focused("编辑字段") || !view.HasText("全选") {
		t.Fatalf("opening the edit menu moved focus or omitted its items: focus=%v texts=%v", view.Focused("编辑字段"), view.Texts())
	}
	if a.titleMenuSelection != -1 {
		t.Fatalf("opening the edit menu selected item %d before navigation", a.titleMenuSelection)
	}
	view.Key(0, ui.KeyEnter)
	view.Frame()
	if a.titleMenuOpen != "编辑" || value != "keyboard menu selection" {
		t.Fatalf("Enter without a selection escaped to the editor: menu=%q value=%q", a.titleMenuOpen, value)
	}

	view.Key(0, ui.KeyEnd)
	view.Frame()
	selected, ok := view.AccessByRole(ui.RoleMenuItem, "全选")
	if !ok || !selected.Checked {
		t.Fatalf("End did not highlight Select All: item=%+v found=%v access=%v", selected, ok, view.AccessAll())
	}
	if output := os.Getenv("DSH_AUDIT_TITLE_MENU_SCREENSHOT"); output != "" {
		if err := os.MkdirAll(filepath.Dir(output), 0o755); err != nil {
			t.Fatal(err)
		}
		file, err := os.Create(output)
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
	view.Key(0, ui.KeyEnter)
	view.Frame()
	if a.titleMenuOpen != "" || view.HasText("全选") {
		t.Fatalf("Enter did not close the menu: title=%q texts=%v", a.titleMenuOpen, view.Texts())
	}
	if !view.Focused("编辑字段") {
		t.Fatal("choosing a menu item did not preserve editor focus")
	}
	view.Key(ui.Cmd, ui.KeyC)
	if got := view.Clipboard(); got != value {
		t.Fatalf("keyboard Select All did not select the original editor text: clipboard=%q", got)
	}

	click("应用")
	view.Key(0, ui.KeyUp)
	view.Frame()
	if selected, ok := view.AccessByRole(ui.RoleMenuItem, "退出"); !ok || !selected.Checked {
		t.Fatalf("Up from the initial state did not select the last item: item=%+v found=%v", selected, ok)
	}
	view.Key(0, ui.KeyEscape)
	view.Frame()
	if a.titleMenuOpen != "" || view.HasText("关于 DeepSeek Harness") {
		t.Fatalf("Escape did not close the application menu: title=%q texts=%v", a.titleMenuOpen, view.Texts())
	}
	click("应用")
	view.Key(0, ui.KeyDown)
	view.Frame()
	if selected, ok := view.AccessByRole(ui.RoleMenuItem, "关于 DeepSeek Harness"); !ok || !selected.Checked {
		t.Fatalf("Down from the initial state did not select the first item: item=%+v found=%v", selected, ok)
	}
	view.Key(0, ui.KeyEnter)
	view.Frame()
	if a.panel != "about" || a.titleMenuOpen != "" {
		t.Fatalf("Enter did not execute the highlighted item: panel=%q menu=%q", a.panel, a.titleMenuOpen)
	}
	click("编辑")
	view.Key(0, ui.KeyTab)
	view.Frame()
	if a.titleMenuOpen != "" {
		t.Fatalf("Tab left a stale title menu open: %q", a.titleMenuOpen)
	}
	click("编辑字段")
	click("编辑")
	view.Key(ui.Shift, ui.KeyTab)
	view.Frame()
	if a.titleMenuOpen != "" {
		t.Fatalf("Shift+Tab left a stale title menu open: %q", a.titleMenuOpen)
	}
	if !view.Focused("编辑") {
		t.Fatalf("Shift+Tab moved focus into a removed menu row or elsewhere: edit trigger focused=%v", view.Focused("编辑"))
	}
}

func TestOfficialShellTitleMenuCaptureUsesLiveCommandAvailability(t *testing.T) {
	enabled := false
	actions := 0
	a := &desktop{
		titleMenuOpen:      "编辑",
		titleMenuSelection: -1,
		titleMenuItems: []titleStripItem{
			{label: "撤销", disabled: true, enabled: func() bool { return enabled }, action: func() { actions++ }},
			{label: "粘贴"},
		},
	}
	enabled = true // Simulate editor state changing before the next render pass.
	if !a.captureTitleMenuInput(ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyDown}) || a.titleMenuSelection != 0 {
		t.Fatalf("navigation used stale disabled state: selection=%d", a.titleMenuSelection)
	}
	enabled = false // The selected command can become disabled before Enter too.
	if !a.captureTitleMenuInput(ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyEnter}) {
		t.Fatal("menu did not consume Enter for a now-disabled command")
	}
	if actions != 0 || a.titleMenuOpen != "编辑" {
		t.Fatalf("stale selection ran after disable: actions=%d menu=%q", actions, a.titleMenuOpen)
	}
}

func TestOfficialShellTitleMenuRefreshesEditCommandAvailabilityWhileOpen(t *testing.T) {
	a := &desktop{}
	value := ""
	view := ui.NewTester(func(c *ui.Context) {
		c.SetKeyboardCapture(func(input ui.InputEvent) bool { return a.captureTitleMenuInput(input) })
		ui.Column(c).Fill().Children(func() {
			a.titleStrip(c)
			ui.TextArea(c, &value).Height(140).FillWidth().Label("编辑字段")
		})
	}, 1024, 768)
	view.SetLocale("zh-CN")
	click := func(label string) {
		t.Helper()
		if err := view.Click(label); err != nil {
			t.Fatal(err)
		}
		view.Frame()
	}
	click("编辑字段")
	click("编辑")
	undo, ok := view.AccessByRole(ui.RoleMenuItem, "撤销")
	if !ok || !undo.Disabled {
		t.Fatalf("Undo should start disabled for an empty editor: item=%+v found=%v", undo, ok)
	}
	view.Type("draft")
	view.Frame()
	undo, ok = view.AccessByRole(ui.RoleMenuItem, "撤销")
	if !ok || undo.Disabled {
		t.Fatalf("Undo did not become available after typing: item=%+v found=%v", undo, ok)
	}
	view.Key(0, ui.KeyDown)
	view.Frame()
	undo, ok = view.AccessByRole(ui.RoleMenuItem, "撤销")
	if !ok || !undo.Checked {
		t.Fatalf("Down did not select the newly enabled Undo command: item=%+v found=%v", undo, ok)
	}
}

func TestOfficialShellTitleMenuConsumesUnselectableKeysAndLeavesIMEInputAlone(t *testing.T) {
	a := &desktop{titleMenuOpen: "测试", titleMenuSelection: -1, titleMenuItems: []titleStripItem{{label: "不可用", disabled: true}}}
	for _, key := range []ui.Key{ui.KeyUp, ui.KeyDown, ui.KeyHome, ui.KeyEnd, ui.KeyEnter} {
		if !a.captureTitleMenuInput(ui.InputEvent{Kind: ui.InputKeyDown, Key: key}) {
			t.Errorf("menu did not consume %v with no selectable row", key)
		}
		if a.titleMenuOpen != "测试" || a.titleMenuSelection != -1 {
			t.Errorf("key %v changed menu state: open=%q selection=%d", key, a.titleMenuOpen, a.titleMenuSelection)
		}
	}
	if a.captureTitleMenuInput(ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyDown, Composing: true}) {
		t.Fatal("menu intercepted an IME composition key")
	}
	if a.titleMenuOpen != "测试" || a.titleMenuSelection != -1 {
		t.Fatalf("IME input changed menu state: open=%q selection=%d", a.titleMenuOpen, a.titleMenuSelection)
	}
}

// Menu commands act on the actual editor, not a copy of its document.
func TestOfficialShellEditMenuKeepsTextFieldSelectionAndHistory(t *testing.T) {
	a := &desktop{}
	value := "original 文字"
	view := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() {
			a.titleStrip(c)
			ui.TextArea(c, &value).Height(140).FillWidth().Label("编辑字段")
		})
	}, 1024, 768)
	view.SetLocale("zh-CN")
	click := func(label string) {
		t.Helper()
		if err := view.Click(label); err != nil {
			t.Fatal(err)
		}
		view.Frame()
	}
	choose := func(label string) {
		t.Helper()
		click("编辑")
		click(label)
		if a.titleMenuOpen != "" || !view.Focused("编辑字段") {
			t.Fatalf("menu %q lost editor focus or stayed open", label)
		}
	}
	click("编辑字段")
	choose("全选")
	choose("复制")
	if got := view.Clipboard(); got != value {
		t.Fatalf("copy = %q, want original text %q", got, value)
	}
	choose("剪切")
	if value != "" {
		t.Fatalf("cut left %q", value)
	}
	choose("撤销")
	if value != "original 文字" {
		t.Fatalf("undo did not restore editor history: %q", value)
	}
	choose("重做")
	if value != "" {
		t.Fatalf("redo left %q", value)
	}
	view.SetClipboard("pasted 中文")
	choose("粘贴")
	if value != "pasted 中文" {
		t.Fatalf("paste = %q", value)
	}
	choose("全选")
	choose("删除")
	if value != "" {
		t.Fatalf("delete left %q", value)
	}
}

func TestOfficialShellEditMenuKeepsComposerSelectionAndHistory(t *testing.T) {
	a := &desktop{}
	a.setComposerDraftText("composer 文字")
	// The editor takes the focus on its first build, before the menu clicks.
	a.focusInput = true
	view := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() {
			a.titleStrip(c)
			a.composerCardHero(c)
		})
	}, 1280, 820)
	view.SetLocale("zh-CN")
	click := func(label string) {
		t.Helper()
		if err := view.Click(label); err != nil {
			t.Fatal(err)
		}
		view.Frame()
	}
	choose := func(label string) {
		t.Helper()
		click("编辑")
		click(label)
	}
	if !view.Focused("消息") {
		t.Fatalf("composer editor did not take the focus")
	}
	choose("全选")
	choose("复制")
	if got := view.Clipboard(); got != "composer 文字" {
		t.Fatalf("composer copy = %q", got)
	}
	choose("剪切")
	if a.draft != "" {
		t.Fatalf("composer cut left %q", a.draft)
	}
	choose("撤销")
	if a.draft != "composer 文字" {
		t.Fatalf("composer undo = %q", a.draft)
	}
	choose("重做")
	if a.draft != "" {
		t.Fatalf("composer redo = %q", a.draft)
	}
	view.SetClipboard("paste to composer")
	choose("粘贴")
	if a.draft != "paste to composer" {
		t.Fatalf("composer paste = %q", a.draft)
	}
	choose("全选")
	choose("删除")
	if a.draft != "" {
		t.Fatalf("composer delete left %q", a.draft)
	}
}

func TestOfficialShellMenusExposeMenuAccessibilitySemantics(t *testing.T) {
	a := &desktop{}
	view := ui.NewTester(a.titleStrip, 1024, 768)
	view.SetLocale("zh-CN")

	for _, label := range []string{"应用", "编辑"} {
		trigger, ok := view.AccessByRole(ui.RoleMenuButton, label)
		if !ok {
			t.Fatalf("menu trigger %q is not exposed as a menu button: %v", label, view.AccessAll())
		}
		if trigger.HasPopup != ui.PopupMenu || trigger.Expanded {
			t.Fatalf("closed menu trigger %q has popup=%v expanded=%v", label, trigger.HasPopup, trigger.Expanded)
		}
	}

	if err := view.Click("应用"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	trigger, ok := view.AccessByRole(ui.RoleMenuButton, "应用")
	if !ok || trigger.HasPopup != ui.PopupMenu || !trigger.Expanded {
		t.Fatalf("open application menu trigger: %+v (found=%v)", trigger, ok)
	}
	if menu, ok := view.AccessByRole(ui.RoleMenu, "应用"); !ok {
		t.Fatalf("application popup is not exposed as a menu: %v", view.AccessAll())
	} else if menu.Name != "应用" {
		t.Fatalf("application popup name = %q, want 应用", menu.Name)
	}
	for _, label := range []string{"关于 DeepSeek Harness", "设置", "检查更新"} {
		if _, ok := view.AccessByRole(ui.RoleMenuItem, label); !ok {
			t.Errorf("application menu item %q is not exposed as a menu item: %v", label, view.AccessAll())
		}
	}
}

func TestOfficialShellApplicationMenuOpensSettingsAndAbout(t *testing.T) {
	a := &desktop{}
	view := ui.NewTester(a.titleStrip, 1024, 768)
	view.SetLocale("zh-CN")
	for _, tc := range []struct{ label, panel string }{
		{"设置", "settings"},
		{"关于 DeepSeek Harness", "about"},
	} {
		if err := view.Click("应用"); err != nil {
			t.Fatal(err)
		}
		if err := view.Click(tc.label); err != nil {
			t.Fatal(err)
		}
		view.Frame()
		if a.panel != tc.panel || a.titleMenuOpen != "" {
			t.Fatalf("%s left panel=%q menu=%q", tc.label, a.panel, a.titleMenuOpen)
		}
	}
}
