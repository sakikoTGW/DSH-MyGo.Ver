package app

import (
	"testing"

	"dsh-mygo/internal/core/workspace"
	"dsh-mygo/internal/host/dsh"
)

// TestSidebarSessionsUpdatedOrdersPinnedByRecency proves Last updated sorts the
// pinned partition by recency, not by pin time (official workspace README:38).
func TestSidebarSessionsUpdatedOrdersPinnedByRecency(t *testing.T) {
	a := &desktop{}
	a.pinnedSessions = map[string]bool{"a": true, "b": true}
	a.pinnedOrder = []string{"a", "b"}
	a.workspaceSort = "updated"
	sessions := []dsh.Session{{ID: "a", UpdatedAt: 100}, {ID: "b", UpdatedAt: 200}}
	got := a.sidebarSessions("/w", sessions, "")
	if len(got) != 2 || got[0].ID != "b" {
		t.Fatalf("order = %+v, want the newer pinned Session first", got)
	}
}

// TestSidebarSessionsManualKeepsPinOrder proves Manual keeps the saved pin order.
func TestSidebarSessionsManualKeepsPinOrder(t *testing.T) {
	a := &desktop{}
	a.pinnedSessions = map[string]bool{"a": true, "b": true}
	a.pinnedOrder = []string{"a", "b"}
	a.workspaceSort = "manual"
	sessions := []dsh.Session{{ID: "a", UpdatedAt: 100}, {ID: "b", UpdatedAt: 200}}
	got := a.sidebarSessions("/w", sessions, "")
	if len(got) != 2 || got[0].ID != "a" {
		t.Fatalf("order = %+v, want the saved pin order", got)
	}
}

// TestSetWorkspaceSortFreezesAndClears proves the mode switch freezes the
// current recency order for Manual and drops it for Last updated.
func TestSetWorkspaceSortFreezesAndClears(t *testing.T) {
	a := &desktop{project: workspace.Project{Path: "/w"}}
	a.workspaceSessions = map[string][]dsh.Session{"/w": {
		{ID: "a", UpdatedAt: 100},
		{ID: "b", UpdatedAt: 200},
	}}
	a.pinnedSessions = map[string]bool{}
	a.archivedSessions = map[string]bool{}

	a.setWorkspaceSort("manual")
	if order := a.sessionOrders["/w"]; len(order) != 2 || order[0] != "b" {
		t.Fatalf("frozen order = %v, want recency b,a", a.sessionOrders["/w"])
	}
	if a.workspaceSort != "manual" {
		t.Fatalf("mode = %q", a.workspaceSort)
	}

	a.setWorkspaceSort("updated")
	if order := a.sessionOrders["/w"]; len(order) != 0 {
		t.Fatalf("switch to updated kept the manual layout: %v", order)
	}
	if a.workspaceSort != "updated" {
		t.Fatalf("mode = %q", a.workspaceSort)
	}
}

// TestWorkspaceSortPersists proves the mode survives a save/load round trip.
func TestWorkspaceSortPersists(t *testing.T) {
	a := &desktop{}
	dir := t.TempDir()
	a.stateDir = dir
	a.pinnedSessions = map[string]bool{}
	a.archivedSessions = map[string]bool{}
	a.sessionNames = map[string]string{}
	a.sessionOrders = map[string][]string{}
	a.setWorkspaceSort("manual")
	a.saveSessionState()

	b := &desktop{stateDir: dir}
	b.loadSessionState()
	if b.workspaceSort != "manual" {
		t.Fatalf("loaded mode = %q, want manual", b.workspaceSort)
	}
}
