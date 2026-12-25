package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"dsh-mygo/internal/importer"
)

// TestTickingOneSubagentImportsJustIt drives the row's own checkbox: a spawned
// session can be imported on its own, and its parent then reads as partially
// selected rather than untouched or fully taken.
func TestTickingOneSubagentImportsJustIt(t *testing.T) {
	home, workspace, infos := importOrderFixture()
	key := importWorkspaceKey(home.Path, workspace.Key)
	a := &desktop{
		importOpen:     true,
		importSort:     importSortName,
		importHomes:    []importer.Home{home},
		importInfos:    map[string]map[string]importer.SessionInfo{key: infos},
		importExpanded: map[string]bool{importHomeKey(home.Path): true, key: true},
		importSelected: map[string]bool{},
	}
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		a.importOverlay(c)
	}, 1000, 760)
	view.Frame()

	child, ok := view.Find("bravo a child")
	if !ok {
		t.Fatalf("the child row is missing: %q", view.Texts())
	}
	// The checkbox sits in the row's 22px slot, ahead of the label's padding.
	view.ClickAt(child.X-17, child.Y+child.H/2)
	view.Frame()

	childLog := workspace.Sessions[1].Log
	if len(a.importSelected) != 1 || !a.importSelected[childLog] {
		t.Fatalf("selected = %v, want only the child's log %s", a.importSelected, childLog)
	}
	if !view.HasText("已选 1 个会话") {
		t.Fatalf("the footer does not count the single selection: %q", view.Texts())
	}
	rows := a.importSessionRows(workspace, infos)
	for _, row := range rows {
		if row.Session.ID != "session-parent" {
			continue
		}
		if state := a.importSelectionState(importRowSelection(row)); state != 1 {
			t.Fatalf("the parent reads %d, want 1 (part of its tree is ticked)", state)
		}
	}
	// Ticking the parent now takes the rest of the tree with it.
	for _, row := range rows {
		if row.Session.ID != "session-parent" {
			continue
		}
		a.importToggle(importRowSelection(row), a.importSelectionState(importRowSelection(row)))
	}
	if len(a.importSelected) != 3 {
		t.Fatalf("selected = %d after ticking the parent, want 3", len(a.importSelected))
	}
}
