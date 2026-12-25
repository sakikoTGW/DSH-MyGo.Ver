package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestWorkspaceHeaderImportMenuItemOpensPicker drives the real door the user
// goes through: the workspace header's + button, its menu, and the 导入… item.
// The picker must be open once the item is chosen, whether or not the sniffer
// has answered yet.
func TestWorkspaceHeaderImportMenuItemOpensPicker(t *testing.T) {
	a, _, _ := workspaceSwitchFixture(t)
	a.stateDir = t.TempDir()
	var ctx *ui.Context
	view := ui.NewTester(func(c *ui.Context) {
		ctx = c
		a.view(c)
	}, 1448, 838)
	view.SetLocale("zh-CN")
	view.Frame()

	add := a.shortcutHint(ctx, "添加或导入工作区", "workspace.add")
	if err := view.Click(add); err != nil {
		t.Fatalf("click the + button %q: %v; texts: %q", add, err, view.Texts())
	}
	if items := view.Menu(); len(items) == 0 {
		t.Fatalf("the + button opened no menu; texts: %q", view.Texts())
	} else {
		t.Logf("menu: %q", items)
	}
	if err := view.ChooseMenuItem("导入…"); err != nil {
		t.Fatalf("choose 导入…: %v; menu: %q", err, view.Menu())
	}
	view.Frame()
	if !a.importOpen {
		t.Fatalf("choosing 导入… left the picker closed; texts: %q", view.Texts())
	}
	view.Frame()
	if !view.HasText("正在嗅探本机的 home…") && !view.HasText("导入") {
		t.Fatalf("the picker drew nothing: %q", view.Texts())
	}
}
