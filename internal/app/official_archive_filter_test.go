package app

import (
	"testing"

	"dsh-mygo/internal/host/dsh"
)

// TestSidebarArchiveFilterStates covers the official three-state archived
// filter: hidden, all, archived only (ui-workspace README:66).
func TestSidebarArchiveFilterStates(t *testing.T) {
	a := &desktop{}
	a.archivedSessions = map[string]bool{"b": true}
	sessions := []dsh.Session{{ID: "a", UpdatedAt: 2}, {ID: "b", UpdatedAt: 1}}

	a.showArchived, a.archiveOnly = false, false
	if got := a.sidebarSessions("/w", sessions, ""); len(got) != 1 || got[0].ID != "a" {
		t.Fatalf("hidden state = %+v, want only the live Session", got)
	}

	a.showArchived, a.archiveOnly = true, false
	if got := a.sidebarSessions("/w", sessions, ""); len(got) != 2 {
		t.Fatalf("all state = %+v, want both Sessions", got)
	}

	a.showArchived, a.archiveOnly = true, true
	if got := a.sidebarSessions("/w", sessions, ""); len(got) != 1 || got[0].ID != "b" {
		t.Fatalf("only state = %+v, want only the archived Session", got)
	}
}
