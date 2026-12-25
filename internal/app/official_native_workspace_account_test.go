package app

import (
	"encoding/json"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"dsh-mygo/internal/plugins/shared/slots"
	mygoui "dsh-mygo/packages/mygo-ui"
	"github.com/egoist/mygo/ui"
)

func TestNativeSidebarAccountMenuOwnsSettingsEntryAndSignedInInset(t *testing.T) {
	a := accountTestDesktop()
	a.account.loaded = true
	a.account.view = &accountView{Status: "credential-stored"}
	a.account.call = func(string, string, []any, func(json.RawMessage, error)) {}
	view := ui.NewTester(func(c *ui.Context) {
		c.SetMenuPresentation(ui.PopoverMenus)
		a.sidebar(c)
	}, 1024, 768)
	view.SetLocale("zh-CN")

	if _, ok := view.Find("设置"); ok {
		t.Fatalf("sidebar renders a second settings trigger beside its account launcher: %q", view.Texts())
	}
	trigger, ok := view.Find("账号菜单")
	if !ok {
		t.Fatalf("account launcher is missing: %q", view.Texts())
	}
	if trigger.X != 10 {
		t.Fatalf("signed-in wide account launcher starts at x=%v; want the sidebar's 8px padding plus official 2px inset", trigger.X)
	}

	if err := view.Click("账号菜单"); err != nil {
		t.Fatalf("open account menu: %v; texts: %q", err, view.Texts())
	}
	if !view.HasText("设置") || !view.HasText("Ctrl+,") {
		t.Fatalf("account menu lost the desktop settings action or shortcut: %q", view.Texts())
	}
	artifactDir := filepath.Join(".research", "builds")
	if err := os.MkdirAll(artifactDir, 0o755); err != nil {
		t.Fatal(err)
	}
	shotPath := filepath.Join(artifactDir, "sidebar-account-menu.png")
	shot, err := os.Create(shotPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(shot, view.Image()); err != nil {
		shot.Close()
		t.Fatal(err)
	}
	if err := shot.Close(); err != nil {
		t.Fatal(err)
	}
	t.Logf("saved native-render screenshot: %s", shotPath)
	if err := view.Click("设置"); err != nil {
		t.Fatalf("account menu settings action is not clickable: %v", err)
	}
	if a.panel != "settings" {
		t.Fatalf("settings action opened panel %q, want settings", a.panel)
	}

	collapsed := accountTestDesktop()
	collapsed.sidebarCollapsed = true
	collapsed.account.loaded = true
	collapsed.account.view = &accountView{Status: "credential-stored"}
	collapsedView := ui.NewTester(func(c *ui.Context) { collapsed.sidebar(c) }, 900, 768)
	collapsedView.SetLocale("zh-CN")
	if _, ok := collapsedView.Find("设置"); ok {
		t.Fatalf("collapsed sidebar renders a separate settings trigger: %q", collapsedView.Texts())
	}
	if _, ok := collapsedView.Find("账号菜单"); !ok {
		t.Fatalf("collapsed account launcher is missing: %q", collapsedView.Texts())
	}
}

func TestNativeSettingsShortcutComesFromCommandCatalog(t *testing.T) {
	a := accountTestDesktop()
	var settings slots.Command
	for _, command := range slots.ShortcutCommands(a) {
		if command.ID == mygoui.CommandOpenSettings {
			settings = command
			break
		}
	}
	if settings.ID == "" {
		t.Fatal("settings.open is missing from the native shortcut command catalog")
	}
	if settings.Shortcut != "Ctrl+," {
		t.Fatalf("settings.open shortcut = %q; want Windows primary+, Ctrl+,", settings.Shortcut)
	}
	if got := accountSettingsShortcut(a); got != settings.Shortcut {
		t.Fatalf("account menu shortcut = %q; want command catalog value %q", got, settings.Shortcut)
	}
	settings.Run()
	if a.panel != "settings" {
		t.Fatalf("settings.open command left panel %q, want settings", a.panel)
	}

	keyHost := nativeViewFixture()
	view := ui.NewTester(keyHost.view, 1024, 768)
	view.KeyAt(ui.Cmd, ui.KeyComma)
	if keyHost.panel != "settings" {
		t.Fatalf("primary+, did not dispatch the catalog settings.open command: panel=%q", keyHost.panel)
	}
}
