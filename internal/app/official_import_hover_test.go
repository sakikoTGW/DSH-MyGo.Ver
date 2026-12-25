package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"dsh-mygo/internal/importer"
)

// TestImportRowHoverCardShowsTheFacts opens one row's card by resting the pointer
// on it and checks both what it says and where it sits: the picker row has room
// for one fact, and the card carries the rest under the row it belongs to.
func TestImportRowHoverCardShowsTheFacts(t *testing.T) {
	resetImportHoverCardRest()
	t.Cleanup(resetImportHoverCardRest)
	home, workspace, infos := importOrderFixture()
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

	row, ok := view.Find("bravo parent")
	if !ok {
		t.Fatalf("the parent row is missing: %q", view.Texts())
	}
	view.Move(row.X+40, row.Y+row.H/2)
	view.Frame()
	view.Advance(importHoverDelay + 100*time.Millisecond)
	view.Frame()

	for _, want := range []string{"会话", "大小", "创建", "交互", "格式", "session-parent"} {
		if !view.HasText(want) {
			t.Fatalf("the hover card is missing %q: %q", want, view.Texts())
		}
	}
	// The session id is the card's own line, so its box is the place to compare.
	id, ok := view.Find("session-parent")
	if !ok {
		t.Fatalf("the card did not render the session id: %q", view.Texts())
	}
	if id.Y+id.H > row.Y {
		t.Fatalf("the card sits at y=%.0f..%.0f, over the row it belongs to (y=%.0f)", id.Y, id.Y+id.H, row.Y)
	}

	// A session that names a parent says which one: that line is what makes the
	// hierarchy legible on the card too, not only by the row's indent.
	fresh := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		a.importOverlay(c)
	}, 1000, 760)
	fresh.Frame()
	child, ok := fresh.Find("bravo a child")
	if !ok {
		t.Fatalf("the child row is missing: %q", fresh.Texts())
	}
	fresh.Move(child.X+40, child.Y+child.H/2)
	fresh.Frame()
	fresh.Advance(importHoverDelay + 100*time.Millisecond)
	fresh.Frame()
	if !fresh.HasText("上级") {
		t.Fatalf("a spawned session's card does not name its parent: %q", fresh.Texts())
	}
}
