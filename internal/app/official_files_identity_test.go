package app

import (
	"testing"

	"dsh-mygo/internal/features/rightbar/dockkit"
	"github.com/egoist/mygo/ui"
)

// TestFilesNavigatorFloatAndRedockKeepTabState drives the two real render
// paths: panes keep independent trees while split, and tabs in a shared pane
// use the destination pane's tree after docking.
func TestFilesNavigatorFloatAndRedockKeepTabState(t *testing.T) {
	a := rightbarFixture(t)
	writeFiles(t, a.project.Path, map[string]string{
		"docs/guide.txt": "floating file preview",
		"src/main.go":    "package main",
	})
	owner := a.rightbarPanelOwner()
	mainTab := owner.tabs[0]
	// Both hosts retain navigators in the same app map, but pane identity must
	// keep their tree state independent.
	if !owner.selectTab(mainTab.id) {
		t.Fatal("could not select the main Files tab")
	}
	main := renderRightbar(a)
	main.Frame()
	t.Cleanup(func() {
		for _, files := range a.sidebarFiles {
			files.controller.Close()
		}
	})
	pane := dockkit.FirstDockPaneID(owner.dock.Layout())
	floatTab := &rightbarTabRecord{id: owner.minter.Next("tab"), kind: "files"}
	if err := owner.dock.OpenTab(pane, dockkit.TabRecord{ID: dockkit.TabID(floatTab.id), Kind: "files", ContentID: "sidebar://files/" + floatTab.id}, 0); err != nil {
		t.Fatal(err)
	}
	owner.tabs = append(owner.tabs, floatTab)
	float, err := owner.dock.FloatTab(dockkit.TabID(floatTab.id), nil)
	if err != nil {
		t.Fatal(err)
	}
	w := &rightbarNativeWindow{app: a, owner: owner, pane: float, tab: floatTab}
	w.host = a.newRightbarWindowHost(w)
	floating := ui.NewTester(w.view, 900, 620)
	floating.Frame()
	if len(a.sidebarFiles) != 2 || len(w.host.sidebarFiles) != 2 {
		t.Fatalf("main and float did not share two retained navigators: main=%d float=%d", len(a.sidebarFiles), len(w.host.sidebarFiles))
	}
	if err := floating.Click("docs"); err != nil {
		t.Fatal(err)
	}
	floating.Frame()
	main.Frame()
	if !floating.HasText("guide.txt") || main.HasText("guide.txt") {
		t.Fatalf("float expansion changed the main tree: main=%v float=%v", main.Texts(), floating.Texts())
	}
	if err := main.Click("src"); err != nil {
		t.Fatal(err)
	}
	main.Frame()
	floating.Frame()
	if !main.HasText("main.go") || floating.HasText("main.go") {
		t.Fatalf("main expansion changed the floating tree: main=%v float=%v", main.Texts(), floating.Texts())
	}
	if err := floating.Click("guide.txt"); err != nil {
		t.Fatal(err)
	}
	floating.Frame()
	main.Frame()
	if !main.HasText("floating file preview") || floating.HasText("floating file preview") || !floating.HasText("guide.txt") {
		t.Fatalf("opening a floating Files page did not use the default dock destination: main=%v float=%v", main.Texts(), floating.Texts())
	}
	if _, ok := main.AccessByRole(ui.RoleGroup, "文件导航"); !ok {
		t.Fatalf("opened preview did not show its dock pane navigator: %v", main.AccessAll())
	}
	if shared := a.nativeWorkspace.sessions[a.sessionID]; shared.file != "" {
		t.Fatalf("Files occurrence changed the Session-wide selection: %q", shared.file)
	}
	var previewTab *rightbarTabRecord
	for _, candidate := range owner.tabs {
		if candidate.kind == "text" && candidate.title == "guide.txt" {
			previewTab = candidate
			break
		}
	}
	if previewTab == nil || !a.removeRightbarRecord(owner, previewTab.id) {
		t.Fatal("could not close the floating resource tab")
	}
	if err := owner.dock.DockPane(float, nil); err != nil {
		t.Fatal(err)
	}
	a.sweepSidebarFiles(a.sessionID)
	if !owner.selectTab(floatTab.id) {
		t.Fatal("could not select the redocked Files tab")
	}
	main.Frame()
	if !main.HasText("main.go") || main.HasText("guide.txt") {
		t.Fatalf("redocked Files did not adopt the destination pane tree: %v", main.Texts())
	}
	if !owner.selectTab(mainTab.id) {
		t.Fatal("could not reselect the original Files tab")
	}
	main.Frame()
	if !main.HasText("main.go") || main.HasText("guide.txt") {
		t.Fatalf("same-pane Files tabs do not share the destination tree: %v", main.Texts())
	}
	if len(a.sidebarFiles) != 1 {
		t.Fatalf("redocking retained one navigator per tab instead of per pane: %d", len(a.sidebarFiles))
	}
}
