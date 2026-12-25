package app

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"dsh-mygo/internal/core/workspace"
	"dsh-mygo/internal/host/dsh"
)

// Click the actual sidebar, including its Session navigation, while the Host is
// still pending. All disk state belongs to this test; no runtime is started.
func TestWorkspaceCollapsedFolderCanReopenAfterSwitch(t *testing.T) {
	store, err := workspace.Open(filepath.Join(t.TempDir(), "workspace.json"))
	if err != nil {
		t.Fatal(err)
	}
	first, err := store.Select(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	second, err := store.Select(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Rename(first.Path, "甲工作区"); err != nil {
		t.Fatal(err)
	}
	if err := store.Rename(second.Path, "乙工作区"); err != nil {
		t.Fatal(err)
	}
	projects := store.Snapshot().Projects
	for _, p := range projects {
		if p.Path == first.Path {
			first = p
		}
		if p.Path == second.Path {
			second = p
		}
	}
	firstSessions := []dsh.Session{{ID: "first-session", Title: "甲工作区历史会话", CWD: first.Path}}
	secondSessions := []dsh.Session{{ID: "second-session", Title: "乙工作区历史会话", CWD: second.Path}}
	a := &desktop{
		ctx: context.Background(), store: store, stateDir: t.TempDir(), project: first, projects: projects,
		sessions: firstSessions, shellEstablished: true,
		workspaceSessions: map[string][]dsh.Session{first.Path: firstSessions, second.Path: secondSessions},
		runtimes:          map[string]*projectRuntime{first.Path: {active: map[string]struct{}{}}, second.Path: {active: map[string]struct{}{}}},
	}
	view := renderSidebar(a)
	click := func(label string) {
		t.Helper()
		if err := view.Click(label); err != nil {
			t.Fatalf("click %q: %v; sidebar=%v", label, err, view.Texts())
		}
		view.Advance(300 * time.Millisecond)
	}
	if !view.HasText("甲工作区历史会话") {
		t.Fatal("selected folder did not start expanded")
	}
	click(first.Name)
	if view.HasText("甲工作区历史会话") {
		t.Fatal("selected folder did not collapse")
	}
	click(second.Name)
	click("乙工作区历史会话")
	if a.project.Path != second.Path {
		t.Fatalf("Session click did not select second workspace: %s", a.project.Path)
	}
	// The same row must open after becoming unselected, even though it retains
	// its previous selected-folder collapse preference.
	click(first.Name)
	if !view.HasText("甲工作区历史会话") {
		t.Fatalf("previously collapsed folder cannot reopen after workspace switch: %v", view.Texts())
	}
	click("甲工作区历史会话")
	if a.project.Path != first.Path {
		t.Fatalf("could not navigate back to first workspace: %s", a.project.Path)
	}
	if !view.HasText("甲工作区历史会话") {
		t.Fatal("returning to first workspace collapsed the reopened folder")
	}
	// Repeat with the other folder and two toggles to catch either latch sticking.
	click(second.Name)
	if view.HasText("乙工作区历史会话") {
		t.Fatal("expanded unselected folder did not collapse")
	}
	click(second.Name)
	if !view.HasText("乙工作区历史会话") {
		t.Fatal("unselected folder could not reopen repeatedly")
	}
	writeSidebarShot(t, view, "workspace-switch-return.png")
}
