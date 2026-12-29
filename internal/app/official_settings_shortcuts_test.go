package app

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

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
