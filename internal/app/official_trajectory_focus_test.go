package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestTrajectoryFocusKeptUntilTheRowExists proves a locate request survives a
// frame without the row (the ledger may still be loading) instead of being
// dropped, matching the official retained locate request.
func TestTrajectoryFocusKeptUntilTheRowExists(t *testing.T) {
	a := &desktop{}
	a.trajectoryFocus = "tool:call-1"
	view := ui.NewTester(func(c *ui.Context) { a.trajectoryView(c) }, 900, 600)
	view.Frame()
	if a.trajectoryFocus != "tool:call-1" {
		t.Fatalf("trajectoryFocus = %q, want the request kept while its row is missing", a.trajectoryFocus)
	}
}

// TestTrajectoryFocusConsumedWhenRowExists proves the request lands on the row
// and clears once the ledger has it.
func TestTrajectoryFocusConsumedWhenRowExists(t *testing.T) {
	a := &desktop{}
	a.transcript.rows = []transcriptMessage{
		{ID: "tool:call-1", Role: "tool", Kind: "tool", Live: true, Tool: &toolRecord{CallID: "call-1", Name: "read", Status: "done"}},
	}
	a.trajectoryFocus = "tool:call-1"
	view := ui.NewTester(func(c *ui.Context) { a.trajectoryView(c) }, 900, 600)
	view.Frame()
	if a.trajectoryFocus != "" {
		t.Fatalf("trajectoryFocus = %q, want it consumed", a.trajectoryFocus)
	}
}
