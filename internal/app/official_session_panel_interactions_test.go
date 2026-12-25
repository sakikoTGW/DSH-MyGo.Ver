package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestSessionPanelOverlayInteractions(t *testing.T) {
	a := nativeViewFixture()
	a.sessionID = t.Name()
	view := ui.NewTester(a.view, 1100, 838)
	open := func() {
		t.Helper()
		if err := view.Click("显示会话面板"); err != nil {
			t.Fatal(err)
		}
		view.Frame()
		if _, ok := view.Find("会话面板"); !ok {
			t.Fatal("the header toggle did not open the overlay")
		}
	}
	wantClosed := func(after string) {
		t.Helper()
		view.Frame()
		if _, ok := view.Find("会话面板"); ok {
			t.Fatalf("overlay still visible after %s", after)
		}
		if _, ok := view.Find("显示会话面板"); !ok {
			t.Fatalf("missing show toggle after %s", after)
		}
	}

	open()
	// The section heading is inside the card but has no action of its own.
	heading, ok := view.Find("环境")
	if !ok {
		t.Fatal("missing environment heading")
	}
	view.ClickAt(heading.X+heading.W/2, heading.Y+heading.H/2)
	view.Frame()
	if _, ok := view.Find("会话面板"); !ok {
		t.Fatal("clicking the environment heading dismissed the overlay")
	}

	// The same outside click must also expand the task list in the chat.
	if err := view.Click("任务"); err != nil {
		t.Fatal(err)
	}
	wantClosed("clicking the task list")
	if !view.HasText("验收原生窗口") {
		t.Fatal("dismissing the overlay swallowed the task-list click")
	}

	open()
	view.Key(0, ui.KeyEscape)
	wantClosed("Escape")

	open()
	a.sessionID = t.Name() + "-other"
	wantClosed("switching sessions")
	a.sessionID = t.Name()
	wantClosed("returning to the original session")
}
