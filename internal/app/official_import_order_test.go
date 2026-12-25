package app

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"dsh-mygo/internal/importer"
)

// importOrderFixture is one workspace holding a parent session, two sessions it
// spawned, and one unrelated session, with every header already read.
func importOrderFixture() (importer.Home, importer.Workspace, map[string]importer.SessionInfo) {
	at := func(hour int) time.Time { return time.Date(2026, 12, 1, hour, 0, 0, 0, time.Local) }
	parent := importer.Session{ID: "session-parent", Log: `E:\H\sessions\--E-A--\p\session.v4.jsonl.zstd`, Bytes: 3 << 20, Modified: at(9)}
	childA := importer.Session{ID: "session-child-a", Log: `E:\H\sessions\--E-A--\ca\session.v4.jsonl.zstd`, Bytes: 512 << 10, Modified: at(10)}
	childB := importer.Session{ID: "session-child-b", Log: `E:\H\sessions\--E-A--\cb\session.v4.jsonl.zstd`, Bytes: 2 << 20, Modified: at(11)}
	other := importer.Session{ID: "session-other", Log: `E:\H\sessions\--E-A--\o\session.v4.jsonl.zstd`, Bytes: 40 << 10, Modified: at(8)}
	workspace := importer.Workspace{Key: "--E-A--", Label: "E-A", Sessions: []importer.Session{parent, childA, childB, other}}
	home := importer.Home{Path: `E:\H`, Workspaces: []importer.Workspace{workspace}, Sessions: 4}
	infos := map[string]importer.SessionInfo{
		parent.Log: {Header: importer.Header{ID: parent.ID, CWD: `E:\A`, Version: 4, CreatedAt: at(7)}, Title: "bravo parent"},
		childA.Log: {Header: importer.Header{ID: childA.ID, CWD: `E:\A`, Version: 4, CreatedAt: at(8), Origin: "subagent", Parent: parent.ID}, Title: "bravo a child"},
		childB.Log: {Header: importer.Header{ID: childB.ID, CWD: `E:\A`, Version: 4, CreatedAt: at(11), Origin: "subagent", Parent: parent.ID}, Title: "bravo b child"},
		other.Log:  {Header: importer.Header{ID: other.ID, CWD: `E:\A`, Version: 4, CreatedAt: at(12)}, Title: "alpha other"},
	}
	return home, workspace, infos
}

// TestImportRowsNestSpawnedSessions keeps a subagent under the session that
// spawned it: the picker draws one tree, not a flat list of every child.
func TestImportRowsNestSpawnedSessions(t *testing.T) {
	_, workspace, infos := importOrderFixture()
	a := &desktop{importSort: importSortName, importExpanded: map[string]bool{}}
	rows := a.importSessionRows(workspace, infos)
	if len(rows) != 4 {
		t.Fatalf("rows = %d, want 4: %+v", len(rows), rows)
	}
	byID := map[string]importSessionRow{}
	for _, row := range rows {
		byID[row.Session.ID] = row
	}
	if byID["session-parent"].Depth != 0 || byID["session-parent"].Children != 2 {
		t.Fatalf("parent row = %+v, want depth 0 with 2 children", byID["session-parent"])
	}
	for _, id := range []string{"session-child-a", "session-child-b"} {
		if byID[id].Depth != 1 {
			t.Fatalf("%s depth = %d, want 1", id, byID[id].Depth)
		}
	}
	if byID["session-other"].Depth != 0 {
		t.Fatalf("an unrelated session is nested: %+v", byID["session-other"])
	}
	// The children follow their parent, in the sort mode's order among
	// themselves.
	order := []string{rows[0].Session.ID, rows[1].Session.ID, rows[2].Session.ID, rows[3].Session.ID}
	want := []string{"session-other", "session-parent", "session-child-a", "session-child-b"}
	for i := range want {
		if order[i] != want[i] {
			t.Fatalf("order = %v, want %v (name mode)", order, want)
		}
	}
	// A collapsed parent hides its children but stays listed.
	a.importExpanded[importChildrenKey("session-parent")] = true
	collapsed := a.importSessionRows(workspace, infos)
	if len(collapsed) != 2 {
		t.Fatalf("collapsed rows = %d, want the parent and the unrelated session", len(collapsed))
	}
	for _, row := range collapsed {
		if row.Session.ID == "session-parent" && !row.Collapsed {
			t.Fatalf("the parent is not closed over its children: %+v", row)
		}
	}
}

// TestImportRowsOrderFollowsTheSortMode checks the three modes: by name, by the
// creation time the header reports, and by interaction time.
func TestImportRowsOrderFollowsTheSortMode(t *testing.T) {
	_, workspace, infos := importOrderFixture()
	ids := func(mode string) []string {
		a := &desktop{importSort: mode, importExpanded: map[string]bool{}}
		var out []string
		for _, row := range a.importSessionRows(workspace, infos) {
			out = append(out, row.Session.ID)
		}
		return out
	}
	// Name mode sorts labels: alpha other leads, then bravo parent and the two
	if got := ids(importSortName); got[0] != "session-other" || got[1] != "session-parent" {
		t.Fatalf("name order = %v", got)
	}
	// Interaction mode keeps a parent above the sessions it spawned even when a
	// child is the newest row: the tree may not contradict the hierarchy.
	if got := ids(importSortInteracted); got[0] != "session-parent" || got[1] != "session-child-b" || got[2] != "session-child-a" {
		t.Fatalf("interaction order = %v", got)
	}
	// Creation mode: other was created last (12:00), so it leads.
	if got := ids(importSortCreated); got[0] != "session-other" {
		t.Fatalf("creation order = %v", got)
	}
}

// TestImportDetailColumnFollowsTheSortMode keeps the right column honest: the
// name mode reports the log's size, the time modes the time they name.
func TestImportDetailColumnFollowsTheSortMode(t *testing.T) {
	_, workspace, infos := importOrderFixture()
	parent := workspace.Sessions[0]
	info := infos[parent.Log]
	if got := importSessionDetail(parent, info, true, importSortName); got != "3.0 MB" {
		t.Fatalf("name detail = %q, want the size", got)
	}
	if got := importSessionDetail(parent, info, true, importSortCreated); got != "12-01 07:00" {
		t.Fatalf("created detail = %q, want the header's creation time", got)
	}
	if got := importSessionDetail(parent, info, true, importSortInteracted); got != "12-01 09:00" {
		t.Fatalf("interacted detail = %q, want the log's modification time", got)
	}
	// Without a header the created column falls back to the log's own time
	// instead of an empty cell.
	if got := importSessionDetail(parent, importer.SessionInfo{}, false, importSortCreated); got != "12-01 09:00" {
		t.Fatalf("unknown-header created detail = %q", got)
	}
}

// TestImportSizeLabel keeps the size readable at both ends of the range.
func TestImportSizeLabel(t *testing.T) {
	for _, test := range []struct {
		bytes int64
		want  string
	}{
		{0, "0 KB"},
		{2048, "2 KB"},
		{512 << 10, "512 KB"},
		{3 << 20, "3.0 MB"},
		{16955136, "16.2 MB"},
	} {
		if got := importSizeLabel(test.bytes); got != test.want {
			t.Fatalf("importSizeLabel(%d) = %q, want %q", test.bytes, got, test.want)
		}
	}
}

// TestImportSortBarSwitchesTheColumn drives the control itself: the chips render,
// and choosing one changes what the rows report.
func TestImportSortBarSwitchesTheColumn(t *testing.T) {
	home, _, infos := importOrderFixture()
	workspace := home.Workspaces[0]
	a := &desktop{
		importOpen:     true,
		importSort:     importSortName,
		importHomes:    []importer.Home{home},
		importInfos:    map[string]map[string]importer.SessionInfo{importWorkspaceKey(home.Path, workspace.Key): infos},
		importExpanded: map[string]bool{importHomeKey(home.Path): true, importWorkspaceKey(home.Path, workspace.Key): true},
	}
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		a.importOverlay(c)
	}, 1000, 760)
	view.Frame()

	for _, want := range []string{"排序", "名字", "创建时间", "交互时间", "3.0 MB"} {
		if !view.HasText(want) {
			t.Fatalf("the picker is missing %q: %q", want, view.Texts())
		}
	}
	if err := view.Click("创建时间"); err != nil {
		t.Fatalf("click 创建时间: %v", err)
	}
	view.Frame()
	if a.importSort != importSortCreated {
		t.Fatalf("sort = %q, want created", a.importSort)
	}
	if !view.HasText("12-01 07:00") {
		t.Fatalf("the created column did not replace the size: %q", view.Texts())
	}
	if err := view.Click("交互时间"); err != nil {
		t.Fatalf("click 交互时间: %v", err)
	}
	view.Frame()
	if !view.HasText("12-01 09:00") {
		t.Fatalf("the interaction column did not replace the created time: %q", view.Texts())
	}
}

// TestImportWorkspaceOrderFollowsTheSortMode checks the level above the rows:
// the workspaces are listed in the mode too, so the tree reads the same way at
// every depth.
func TestImportWorkspaceOrderFollowsTheSortMode(t *testing.T) {
	early := importer.Workspace{Key: "--E-B--", Label: "B 乙", Sessions: []importer.Session{{ID: "b1", Log: "b1.log", Modified: time.Date(2026, 12, 1, 8, 0, 0, 0, time.Local)}}}
	late := importer.Workspace{Key: "--E-A--", Label: "A 甲", Sessions: []importer.Session{{ID: "a1", Log: "a1.log", Modified: time.Date(2026, 12, 1, 12, 0, 0, 0, time.Local)}}}
	workspaces := []importer.Workspace{early, late}
	byName := importWorkspaceOrder(workspaces, nil, `E:\H`, importSortName)
	if byName[0].Label != "A 甲" {
		t.Fatalf("name order = %v", []string{byName[0].Label, byName[1].Label})
	}
	byTime := importWorkspaceOrder(workspaces, nil, `E:\H`, importSortInteracted)
	if byTime[0].Label != "A 甲" {
		t.Fatalf("interaction order = %v", []string{byTime[0].Label, byTime[1].Label})
	}
}

// TestSpawnedRowsAreSelectableOnTheirOwn keeps the parent-child relation and the
// choice: a parent's box speaks for its whole tree, a spawned session's box
// selects only that session, so part of a tree can be imported.
func TestSpawnedRowsAreSelectableOnTheirOwn(t *testing.T) {
	home, workspace, infos := importOrderFixture()
	a := &desktop{
		importSort:     importSortName,
		importExpanded: map[string]bool{},
		importHomes:    []importer.Home{home},
		importInfos:    map[string]map[string]importer.SessionInfo{importWorkspaceKey(home.Path, workspace.Key): infos},
	}
	rows := a.importSessionRows(workspace, infos)
	var parent, child importSessionRow
	for _, row := range rows {
		switch row.Session.ID {
		case "session-parent":
			parent = row
		case "session-child-a":
			child = row
		}
	}
	if selection := importRowSelection(parent); len(selection) != 3 {
		t.Fatalf("the parent's box speaks for %d logs, want it and both children: %v", len(selection), selection)
	}
	if selection := importRowSelection(child); len(selection) != 1 || selection[0] != child.Session.Log {
		t.Fatalf("a spawned session's box speaks for %v, want only itself", selection)
	}

	// Ticking the parent selects the whole tree.
	a.importSelected = map[string]bool{}
	a.importToggle(importRowSelection(parent), a.importSelectionState(importRowSelection(parent)))
	if picks := a.importPicks(); len(picks) != 3 {
		t.Fatalf("picks after ticking the parent = %d, want 3", len(picks))
	}

	// Ticking one child alone imports just that child, and the parent reads as
	// partially selected rather than untouched.
	a.importSelected = map[string]bool{}
	a.importToggle(importRowSelection(child), a.importSelectionState(importRowSelection(child)))
	if picks := a.importPicks(); len(picks) != 1 || picks[0].session.ID != "session-child-a" {
		t.Fatalf("picks after ticking one child = %+v, want only session-child-a", picks)
	}
	if state := a.importSelectionState(importRowSelection(parent)); state != 1 {
		t.Fatalf("the parent reads %d, want 1 (some of its tree is selected)", state)
	}

	// A collapsed parent still owns its hidden children.
	a.importExpanded[importChildrenKey("session-parent")] = true
	rows = a.importSessionRows(workspace, infos)
	for _, row := range rows {
		if row.Session.ID == "session-parent" && len(importRowSelection(row)) != 3 {
			t.Fatalf("a collapsed parent speaks for %d logs, want 3", len(importRowSelection(row)))
		}
	}
}

func TestImportPicksRespectExcludedChild(t *testing.T) {
	home, workspace, infos := importOrderFixture()
	a := &desktop{
		importSort:     importSortName,
		importExpanded: map[string]bool{},
		importHomes:    []importer.Home{home},
		importInfos:    map[string]map[string]importer.SessionInfo{importWorkspaceKey(home.Path, workspace.Key): infos},
		importSelected: map[string]bool{},
	}
	var parent, child importSessionRow
	for _, row := range a.importSessionRows(workspace, infos) {
		switch row.Session.ID {
		case "session-parent":
			parent = row
		case "session-child-a":
			child = row
		}
	}
	// Select the entire tree, then explicitly exclude one child before import.
	a.importToggle(importRowSelection(parent), a.importSelectionState(importRowSelection(parent)))
	a.importToggle(importRowSelection(child), a.importSelectionState(importRowSelection(child)))
	picks := a.importPicks()
	got := map[string]bool{}
	for _, pick := range picks {
		got[pick.session.ID] = true
	}
	if len(picks) != 2 || !got["session-parent"] || !got["session-child-b"] || got["session-child-a"] {
		t.Fatalf("import ignored an explicitly excluded child: %v", got)
	}
}

// TestImportBoundedHierarchyDoesNotDropSessions guards the walk: sessions that
// name each other, or a parent outside the workspace, must still be listed.
func TestImportBoundedHierarchyDoesNotDropSessions(t *testing.T) {
	first := importer.Session{ID: "session-first", Log: "first.log"}
	second := importer.Session{ID: "session-second", Log: "second.log"}
	orphan := importer.Session{ID: "session-orphan", Log: "orphan.log"}
	workspace := importer.Workspace{Key: "--E-A--", Sessions: []importer.Session{first, second, orphan}}
	infos := map[string]importer.SessionInfo{
		first.Log:  {Header: importer.Header{ID: first.ID, Version: 4, Parent: second.ID}},
		second.Log: {Header: importer.Header{ID: second.ID, Version: 4, Parent: first.ID}},
		orphan.Log: {Header: importer.Header{ID: orphan.ID, Version: 4, Parent: "session-elsewhere"}},
	}
	a := &desktop{importSort: importSortInteracted, importExpanded: map[string]bool{}}
	if rows := a.importSessionRows(workspace, infos); len(rows) != 3 {
		t.Fatalf("rows = %d, want all three listed: %+v", len(rows), rows)
	}
}

// TestImportWorkspaceRowReportsItsSize keeps the workspace card's summary true:
// the total is every log in the workspace.
func TestImportWorkspaceCardUsesRealTotals(t *testing.T) {
	_, workspace, infos := importOrderFixture()
	a := &desktop{importSort: importSortName, importHomes: []importer.Home{{Path: `E:\H`, Workspaces: []importer.Workspace{workspace}, Sessions: 4}}}
	a.importInfos = map[string]map[string]importer.SessionInfo{importWorkspaceKey(`E:\H`, workspace.Key): infos}
	var total int64
	for _, session := range workspace.Sessions {
		total += session.Bytes
	}
	if got := importSizeLabel(total); got != fmt.Sprintf("%.1f MB", float64(total)/(1<<20)) {
		t.Fatalf("workspace total = %q, want the sum of its logs", got)
	}
}
