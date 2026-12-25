package app

import (
	"slices"
	"testing"
	"time"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

// sidebarDragSessions is one Workspace whose default (recency) order is A, B, C.
func sidebarDragSessions() []dsh.Session {
	return []dsh.Session{
		{ID: "chat-a", Title: "会话 A", UpdatedAt: 3},
		{ID: "chat-b", Title: "会话 B", UpdatedAt: 2},
		{ID: "chat-c", Title: "会话 C", UpdatedAt: 1},
	}
}

// sidebarRowTops returns the top edge of each named row, in the order asked.
func sidebarRowTops(t *testing.T, view *ui.Tester, labels ...string) []float32 {
	t.Helper()
	tops := make([]float32, 0, len(labels))
	for _, label := range labels {
		box, ok := view.Find(label)
		if !ok {
			t.Fatalf("missing row %q: %v", label, view.Texts())
		}
		tops = append(tops, box.Y)
	}
	return tops
}

// dragSidebarSession drags the first named row onto the second, above or below
// the target row's middle, and settles the frames the drag and drop ask for.
func dragSidebarSession(t *testing.T, view *ui.Tester, source, target string, above bool) {
	t.Helper()
	from, ok := view.Find(source)
	if !ok {
		t.Fatalf("missing drag source %q: %v", source, view.Texts())
	}
	to, ok := view.Find(target)
	if !ok {
		t.Fatalf("missing drop target %q: %v", target, view.Texts())
	}
	fromX, fromY := from.X+from.W/2, from.Y+from.H/2
	toX := to.X + to.W/2
	toY := to.Y + to.H - 2
	if above {
		toY = to.Y + 2
	}
	view.Press(fromX, fromY)
	for k := 1; k <= 4; k++ {
		f := float32(k) / 4
		view.Move(fromX+(toX-fromX)*f, fromY+(toY-fromY)*f)
	}
	view.Frame()
	view.Release(toX, toY)
	view.Frame()
	// Row motion animates 200ms; settle it before the next gesture reads the
	// row boxes.
	view.Advance(300 * time.Millisecond)
}

// TestSidebarSessionDragReordersWithinWorkspace covers the gesture the official
// browser gets from native row dragging: the row moves above or below the row
// under the pointer, the drop saves that order and selects Manual, and the list
// keeps it (Rows.tsx:677-701, WorkspaceBrowser.tsx:283-284, 415-428).
func TestSidebarSessionDragReordersWithinWorkspace(t *testing.T) {
	a := testSidebarDesktop(t)
	a.sessions = sidebarDragSessions()
	view := renderSidebar(a)
	if tops := sidebarRowTops(t, view, "会话 A", "会话 B", "会话 C"); !(tops[0] < tops[1] && tops[1] < tops[2]) {
		t.Fatalf("default order = %v; want A, B, C by recency", tops)
	}

	dragSidebarSession(t, view, "会话 A", "会话 C", false)

	want := []string{"chat-b", "chat-c", "chat-a"}
	if got := a.sessionOrders[a.project.Path]; !slices.Equal(got, want) {
		t.Fatalf("manual order = %v, want %v", got, want)
	}
	if a.workspaceSort != "manual" {
		t.Fatalf("a drop did not select Manual order: %q", a.workspaceSort)
	}
	if tops := sidebarRowTops(t, view, "会话 B", "会话 C", "会话 A"); !(tops[0] < tops[1] && tops[1] < tops[2]) {
		t.Fatalf("rows after the drop = %v; want B, C, A", tops)
	}

	// Dragging upward inserts above the target instead.
	dragSidebarSession(t, view, "会话 A", "会话 B", true)
	if got, want := a.sessionOrders[a.project.Path], []string{"chat-a", "chat-b", "chat-c"}; !slices.Equal(got, want) {
		t.Fatalf("order after an upward drop = %v, want %v", got, want)
	}
}

// TestSidebarSessionDragKeepsPinnedBlock covers the official gate: pinned rows
// reorder only among pinned rows, a plain row never lands in the pinned block,
// and a drop snapshots all accounts before saving the dragged account's order
// (WorkspaceBrowser.tsx setSessionOrder; stores.ts:114-118).
func TestSidebarSessionDragKeepsPinnedBlock(t *testing.T) {
	a := testSidebarDesktop(t)
	a.sessions = sidebarDragSessions()
	a.pinnedSessions = map[string]bool{"chat-a": true, "chat-b": true}
	a.pinnedOrder = []string{"chat-a", "chat-b"}
	view := renderSidebar(a)
	if tops := sidebarRowTops(t, view, "会话 A", "会话 B", "会话 C"); !(tops[0] < tops[1] && tops[1] < tops[2]) {
		t.Fatalf("pinned rows did not lead: %v", tops)
	}

	dragSidebarSession(t, view, "会话 B", "会话 A", true)
	if got, want := a.pinnedOrder, []string{"chat-b", "chat-a"}; !slices.Equal(got, want) {
		t.Fatalf("pin order after the drop = %v, want %v", got, want)
	}
	if got, want := a.sessionOrders[a.project.Path], []string{"chat-b", "chat-a", "chat-c"}; !slices.Equal(got, want) {
		t.Fatalf("a pinned drag did not save its account order: %v", got)
	}
	if got := a.sessionOrders[workspaceFlatSessionOrder]; !slices.Equal(got, []string{"chat-a", "chat-b", "chat-c"}) {
		t.Fatalf("a pinned drag lost the flat account's starting order: %v", got)
	}

	// An unpinned row cannot land among pinned rows.
	dragSidebarSession(t, view, "会话 C", "会话 A", true)
	if got, want := a.pinnedOrder, []string{"chat-b", "chat-a"}; !slices.Equal(got, want) {
		t.Fatalf("an unpinned drop moved the pinned block: %v", got)
	}
	if got := a.sessionOrders[a.project.Path]; !slices.Equal(got, []string{"chat-b", "chat-a", "chat-c"}) {
		t.Fatalf("an unpinned drop into the pinned block changed the order: %v", a.sessionOrders)
	}
}

// TestSidebarSessionOrderPersistsAcrossReload keeps a dropped order in the same
// state file as the pin and archive sets.
func TestSidebarSessionOrderPersistsAcrossReload(t *testing.T) {
	stateDir := t.TempDir()
	a := &desktop{stateDir: stateDir}
	a.loadSessionState()
	a.sessionOrders = map[string][]string{"E:/workspace": {"chat-b", "chat-a"}}
	a.saveSessionState()

	reloaded := &desktop{stateDir: stateDir}
	reloaded.loadSessionState()
	if got, want := reloaded.sessionOrders["E:/workspace"], []string{"chat-b", "chat-a"}; !slices.Equal(got, want) {
		t.Fatalf("reloaded session order = %v, want %v", got, want)
	}
}

// TestSidebarSessionClickSurvivesDragWiring keeps a press that does not move a
// click: the row only drags once the pointer travels, as a browser row does.
func TestSidebarSessionClickSurvivesDragWiring(t *testing.T) {
	a := testSidebarDesktop(t)
	a.sessions = sidebarDragSessions()
	view := renderSidebar(a)
	if err := view.Click("会话 A"); err != nil {
		t.Fatalf("a plain press on a Session row failed: %v", err)
	}
	view.Frame()
	if a.workspaceSort == "manual" || len(a.sessionOrders) != 0 {
		t.Fatalf("a click reordered the list: sort=%q orders=%v", a.workspaceSort, a.sessionOrders)
	}
}
