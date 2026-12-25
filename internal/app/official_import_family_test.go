package app

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"dsh-mygo/internal/host/dsh"
	"dsh-mygo/internal/importer"
)

func writeFamilyLog(t *testing.T, home, cwd, id, fields string) {
	t.Helper()
	dir := filepath.Join(home, "sessions", importer.ProjectKey(cwd), importer.EncodeSegment(id))
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	header := fmt.Sprintf(`{"type":"session","version":4,"id":%q,"cwd":%q%s}`, id, cwd, fields)
	writeFrames(t, filepath.Join(dir, "session.v4.jsonl.zstd"), header, `{"type":"session/title","seq":0,"data":{"title":"shared title"}}`)
}

func TestImportPreviewUsesHeaderBeforeHost(t *testing.T) {
	a, current, _ := workspaceSwitchFixture(t)
	home := importWalkState(t, a)
	for id, fields := range map[string]string{
		"main":     "",
		"fork":     `,"isSeeded":true`,
		"child":    `,"origin":"subagent","parentSession":"main"`,
		"nested":   `,"parentSession":"child"`,
		"unlinked": `,"origin":"subagent"`,
	} {
		writeFamilyLog(t, home, current.Path, id, fields)
	}
	invalid := filepath.Join(home, "sessions", importer.ProjectKey(current.Path), "broken")
	if err := os.MkdirAll(invalid, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(invalid, "session.v4.jsonl"), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	a.showArchived = true
	a.pinnedSessions = map[string]bool{"child": true}
	rows := a.scanWorkspaceSessions(current.Path)
	visible := a.sidebarSessions(current.Path, rows, "")
	if len(rows) != 5 || len(visible) != 2 {
		t.Fatalf("preview %v visible %v", rows, visible)
	}
	for _, r := range visible {
		if r.Title != "shared title" || r.ID != "main" && r.ID != "fork" || r.ID == "main" && r.SubagentCount != 1 {
			t.Fatalf("unexpected row %+v", r)
		}
	}
	if a.prepareMainSessionLog("child") || a.prepareMainSessionLog("nested") || !a.prepareMainSessionLog("main") {
		t.Fatal("direct open admitted a child or refused the main session")
	}
	refreshed := a.withTitlesFromDisk([]dsh.Session{{ID: "main"}, {ID: "child"}, {ID: "nested"}}, current.Path)
	if len(a.sidebarSessions(current.Path, refreshed, "")) != 1 {
		t.Fatal("title fallback promoted a child")
	}
}

func TestImportFamiliesRequireReachableParents(t *testing.T) {
	cwd, target := t.TempDir(), t.TempDir()
	item := func(id, parent string) importer.Item {
		return importer.Item{CWD: cwd, Home: "source", ParentSession: parent, Session: importer.Session{ID: id}}
	}
	input := []importer.Item{
		item("nested", "child"), item("orphan", "missing"), item("child", "main"), item("main", ""),
		item("loop-a", "loop-b"), item("loop-b", "loop-a"), item("self", "self"),
	}
	ordered := connectedImportItems(t.Context(), input, target, cwd)
	if len(ordered) != 3 || ordered[0].ID != "main" || ordered[1].ID != "child" || ordered[2].ID != "nested" {
		t.Fatalf("wrong publication order %+v", ordered)
	}
	if len(connectedImportItems(t.Context(), input[:3], target, cwd)) != 0 {
		t.Fatal("imported child without parent")
	}
	writeFamilyLog(t, target, cwd, "main", "")
	repair := connectedImportItems(t.Context(), input[:3], target, cwd)
	if len(repair) != 2 || repair[0].ID != "child" || repair[1].ID != "nested" {
		t.Fatal("partial reimport lost an existing parent")
	}
}

func TestImportReportsOnlyMainSessionsAndKeepsChildren(t *testing.T) {
	a, current, _ := workspaceSwitchFixture(t)
	target := importWalkState(t, a)
	finish := importTestWorker(t, a)
	source := t.TempDir()
	writeFamilyLog(t, source, current.Path, "main", "")
	writeFamilyLog(t, source, current.Path, "child", `,"origin":"subagent","parentSession":"main"`)
	writeFamilyLog(t, source, current.Path, "orphan", `,"origin":"subagent","parentSession":"gone"`)
	home, err := importer.ScanHome(source)
	if err != nil {
		t.Fatal(err)
	}
	a.importHomes = []importer.Home{home}
	a.importToggle(importHomeLogs(home), 0)
	a.runImport()
	finish()
	if result := a.importOutcome; result == nil || result.failure != "" || result.copied != 1 || result.children != 1 || result.detached != 1 {
		t.Fatalf("import counts %+v", result)
	}
	rows := a.scanWorkspaceSessions(current.Path)
	if visible := a.sidebarSessions(current.Path, rows, ""); len(rows) != 2 || len(visible) != 1 || visible[0].ID != "main" {
		t.Fatalf("unexpected rows %v, visible %v", rows, visible)
	}
	if log := importer.SessionLogInWorkspace(target, importer.Item{CWD: current.Path, Session: importer.Session{ID: "orphan"}}); log != "" {
		t.Fatal("orphan published")
	}
	a.runImport()
	finish()
	if result := a.importOutcome; result == nil || result.failure != "" || result.skipped != 1 || result.copied != 0 || result.detached != 1 {
		t.Fatalf("reimport counts %+v", result)
	}
}

func TestWorkspaceNavigationStaleChildDoesNotReplaceDraft(t *testing.T) {
	f := newWorkspaceNavigationFixture56(t)
	f.a.stateDir = t.TempDir()
	writeFamilyLog(t, f.a.workspaceHome(f.first.Path), f.first.Path, "nav-b", `,"origin":"subagent","parentSession":"lists-a"`)
	clickWorkspaceNavigation56(t, f, "sidebar", "同区目标B")
	settleWorkspaceNavigation56(t, f, func() bool { return !f.a.opening })
	if f.a.notice != "" || len(f.requests(t)) != 0 {
		t.Fatalf("dead link reached Host or raised a warning %s", f.a.notice)
	}
	assertWorkspaceNavigationPair56(t, f, f.first.Path, "lists-a", "甲独立草稿", "甲会话原有正文")
	for _, r := range f.a.sidebarSessions(f.first.Path, f.a.sessions, "") {
		if r.ID == "nav-b" {
			t.Fatal("child stayed in sidebar")
		}
	}
}
