package app

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestSettingsShortcutsWorkbenchAndHotkey(t *testing.T) {
	for _, width := range []int{520, 1200} {
		a := settingsSelectsFixture(t)
		a.account.loaded, a.admin.connecting = true, true
		a.settings.modelsLoaded, a.settings.presetsLoaded, a.modelEditor.loaded = true, true, true
		a.sidebarCollapsed = width == 520
		v := ui.NewTester(a.view, width, 600)
		v.SetLocale("zh-CN")
		v.Frame()
		for i := 0; i < 9; i++ {
			btn, ok := v.AccessByRole(ui.RoleButton, "编辑快捷键")
			if ok && btn.Bounds.Y > 100 && btn.Bounds.Y+btn.Bounds.H < 540 && !btn.Offscreen {
				break
			}
			v.Scroll(float32(width)*.65, 300, 0, 130)
			v.Frame()
		}
		if err := v.Click("编辑快捷键"); err != nil {
			t.Fatal(err)
		}
		v.Frame()
		if !v.HasText("搜索快捷键") {
			t.Fatalf("%d: shortcut reference not visible in settings", width)
		}
		v.Key(0, ui.KeyEscape)
		v.Frame()
		if a.settings.shortcutsOpen || !a.settings.dialogOpen || a.settings.active != "general" {
			t.Fatalf("%d: Escape did not return to general settings", width)
		}
		a.closeSettings()
		v.Frame()
		for _, open := range []bool{true, false} {
			v.CodeDown(ui.Cmd, ui.CodeSlash)
			v.CodeUp(ui.Cmd, ui.CodeSlash)
			v.Frame()
			if v.HasText("搜索快捷键") != open || a.settings.shortcutsOpen != open || a.settings.dialogOpen {
				t.Fatalf("%d: Ctrl+/ expected open=%t, state=%t", width, open, a.settings.shortcutsOpen)
			}
		}
	}
}

// TestSettingsShortcutReferenceIncludesSettingsSeat pins the settings entry's
// shortcut seat. ui-settings-general registers settings.open with the label
// 打开设置, the aliases settings/preferences and the desktop primary+Comma
// (ui-settings-general/src/client/index.ts:214-223); the account menu displays
// that seat (ui-settings-account AccountMenu.tsx:70-71) and the shortcut
// reference card lists every registered command, this one included
// (ui-shortcuts Reference.tsx ShortcutsRow). MyGo's own palette names the
// command 设置, so the seat keeps that label and adds the key.
func TestSettingsShortcutReferenceIncludesSettingsSeat(t *testing.T) {
	a := &desktop{stateDir: t.TempDir()}
	a.settings.shortcutsOpen = true
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		a.settingsShortcutsDialog(c)
	}, 800, 700)
	view.SetLocale("zh-CN")
	texts := strings.Join(view.Texts(), "\n")
	if !strings.Contains(texts, "设置") {
		t.Fatalf("shortcut reference is missing the settings entry: %v", view.Texts())
	}
	if !strings.Contains(texts, "Ctrl+,") {
		t.Fatalf("settings entry shows no shortcut: %v", view.Texts())
	}
	if !strings.Contains(texts, "快捷键") {
		t.Fatalf("shortcut reference lost its title: %v", view.Texts())
	}
}

// TestSettingsViewDrawsShortcutReferenceDialog pins the actual entry: the
// settings surface owns the dialog overlay. Drawing settingsDialogView without
// this call leaves 编辑快捷键 setting shortcutsOpen with nothing on screen.
func TestSettingsViewDrawsShortcutReferenceDialog(t *testing.T) {
	a := settingsPagesFixture(t)
	a.settings.active = "general"
	a.settings.shortcutsOpen = true
	view := ui.NewTester(a.view, 1448, 838)
	view.SetLocale("zh-CN")
	view.Frame()
	if _, ok := view.AccessByRole(ui.RoleTextField, "搜索快捷键"); !ok {
		t.Fatalf("settings view did not draw the shortcut reference dialog: %v", view.Texts())
	}
}
