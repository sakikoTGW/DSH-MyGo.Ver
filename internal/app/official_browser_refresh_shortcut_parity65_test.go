package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// ui-sidebar-browser/src/client/view/BrowserBody.tsx:84-86 shows the effective
// reload binding in the control's tooltip (aria-keyshortcuts there).
func TestBrowserToolbarRefreshNamesItsShortcutParity65(t *testing.T) {
	a := rightbarFixture(t)
	tab := browserRefreshTab(t, a)
	page := &browserRefreshTestPage{url: "https://shortcut.example/"}
	tab.browser.page = page
	tab.browser.target = page.url
	tab.browser.address = page.url
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		browserPanelToolbar(a, c, &tab.browser)
	}, 1100, 72)
	view.SetLocale("zh-CN")
	view.Frame()
	button, ok := view.AccessByRole(ui.RoleButton, "刷新")
	if !ok {
		t.Fatalf("toolbar has no reload control: %v", view.AccessAll())
	}
	keys := a.shortcutKeysLabel("page.refresh")
	if keys == "" {
		t.Fatal("page.refresh has no effective binding to show")
	}
	if want := "刷新 · " + keys; button.Description != want {
		t.Fatalf("reload tooltip = %q, want %q", button.Description, want)
	}
	if button.KeyShortcuts == "" {
		t.Fatal("reload control does not expose its effective key shortcut to assistive technology")
	}
}
