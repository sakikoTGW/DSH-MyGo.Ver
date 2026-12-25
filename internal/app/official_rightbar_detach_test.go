package app

import (
	"path/filepath"
	"testing"

	"dsh-mygo/internal/features/rightbar/dockkit"
	"github.com/egoist/mygo/ui"
)

// A native window can tear off a tab before any overlay frame has measured
// the viewport. Restoring a dock must leave it ready for both placement paths.
func TestRightbarDetachAfterRestore(t *testing.T) {
	for _, placement := range []string{"drag", "cascade"} {
		t.Run(placement, func(t *testing.T) {
			dir := t.TempDir()
			project := filepath.Join(dir, "project")
			seed := rightbarPersistencePanel(project, "test")
			guide := rightbarPersistenceAdd(t, seed, dockkit.FirstDockPaneID(seed.dock.Layout()), "guide", "", "sidebar://guide")
			seed.dock.SetExpanded(true)
			rightbarPersistenceDesktop(t, dir).persistRightbarPanel(seed)

			a := rightbarPersistenceDesktop(t, dir)
			a.project.Path, a.sessionID = project, seed.session
			owner := a.rightbarPanelOwner()
			var rect *dockkit.FloatRect
			if placement == "drag" {
				rect = &dockkit.FloatRect{X: -50, Y: 280, Width: 380, Height: 300}
			}
			pane, err := owner.dock.FloatTab(guide, rect)
			if err != nil {
				t.Fatal(err)
			}
			owner.dock.Settle()
			a.rightbarDockCommit(owner)
			if owner.dockUI.error != "" || owner.persistence.err != nil {
				t.Fatalf("tear-off after restore: history %q, save %v, bounds %+v", owner.dockUI.error, owner.persistence.err, owner.dock.Bounds())
			}
			w := &rightbarNativeWindow{app: a, owner: owner, pane: pane, tab: owner.record(string(guide))}
			w.host = a.newRightbarWindowHost(w)
			view := ui.NewTester(w.view, 400, 260)
			view.SetLocale("zh-CN")
			view.Frame()
			if err := view.Click("浏览器"); err != nil {
				t.Fatal(err)
			}
			view.Frame()
			if w.tab == nil || w.tab.kind != "browser" || owner.record(string(guide)) != nil {
				t.Fatal("guide action failed to replace its floating tab")
			}
			reopened := &rightbarPanelState{project: project, session: seed.session}
			if !rightbarPersistenceDesktop(t, dir).restoreRightbarPanel(reopened) {
				t.Fatal(reopened.persistence.err)
			}
			float, err := dockkit.FindTabPane(reopened.dock.Layout(), dockkit.TabID(w.tab.id))
			if err != nil || float.ID != pane || float.Host != dockkit.HostFloat {
				t.Fatalf("failed to restore floating selection: %+v, %v", float, err)
			}
			if err := reopened.dock.DockPaneHome(pane); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestRightbarDetachedGuideFitsOnResize(t *testing.T) {
	a := rightbarFixture(t)
	owner := a.rightbarPanelOwner()
	guide := a.openRightbarRecord("guide", "", false)
	pane, err := owner.dock.FloatTab(dockkit.TabID(guide.id), nil)
	if err != nil {
		t.Fatal(err)
	}
	w := &rightbarNativeWindow{app: a, owner: owner, pane: pane, tab: guide}
	w.host = a.newRightbarWindowHost(w)
	view := ui.NewTester(w.view, 560, 480)
	view.SetLocale("zh-CN")
	for _, size := range [][2]int{{560, 480}, {386, 260}, {400, 300}, {320, 225}, {680, 520}} {
		view.SetSize(size[0], size[1])
		view.Frame()
		if size[0] == 386 {
			pluginHomeEvidence(t, "rightbar-small", view)
		}
		if size[0] == 560 {
			pluginHomeEvidence(t, "rightbar-default", view)
		}
		bottom := float32(44)
		for _, title := range []string{"工作区文件", "新建终端", "浏览器"} {
			btn, ok := view.AccessByRole(ui.RoleButton, title)
			b := btn.Bounds
			if !ok || btn.Offscreen || b.X < 0 || b.X+b.W > float32(size[0]) || b.Y < bottom ||
				b.Y+b.H > float32(size[1]) || b.H < 36 {
				t.Errorf("guide at %v: %q not fully usable: bounds=%+v offscreen=%v", size, title, b, btn.Offscreen)
			}
			bottom = b.Y + b.H
		}
	}
}
