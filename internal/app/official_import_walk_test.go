package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dsh-mygo/internal/host/dsh"
	"dsh-mygo/internal/importer"
)

// importWalkSource builds a home of another client: one workspace whose session
// log declares the project the app already has open.
func importWalkSource(t *testing.T, cwd, sessionID, title string) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "DSH-Home")
	log := filepath.Join(root, "sessions", importer.ProjectKey(cwd), importer.EncodeSegment(sessionID), "session.v4.jsonl")
	if err := os.MkdirAll(filepath.Dir(log), 0o700); err != nil {
		t.Fatal(err)
	}
	header := fmt.Sprintf(`{"type":"session","version":4,"id":%q,"createdAt":%d,"cwd":%q}`, sessionID, time.Now().UnixMilli(), cwd)
	body := header + "\n" + `{"type":"session/title","data":{"title":` + fmt.Sprintf("%q", title) + `}}` + "\n"
	if err := os.WriteFile(log, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return root
}

// importWalkState points the app at a fresh state directory and returns the home
// the kernel would read.
func importWalkState(t *testing.T, a *desktop) string {
	t.Helper()
	a.stateDir = filepath.Join(t.TempDir(), "state")
	if err := os.MkdirAll(a.stateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	a.client = nil
	a.importExpanded = map[string]bool{}
	a.importInfos = map[string]map[string]importer.SessionInfo{}
	a.importLoadingKeys = map[string]bool{}
	a.importSelected = map[string]bool{}
	a.importOpen = true
	return filepath.Join(a.stateDir, "home")
}

// TestImportCopiesIntoTheKernelHome walks the copy the picker's 导入 button
// starts and checks the log lands where the kernel reads sessions:
// <state>/home/sessions/--<project>--/<id>/.
func TestImportCopiesIntoTheKernelHome(t *testing.T) {
	a, current, _ := workspaceSwitchFixture(t)
	shared := importWalkState(t, a)

	id := "8a7b6c5d-1111-2222-3333-444455556666"
	source := importWalkSource(t, current.Path, id, "导入进来的会话")

	home, err := importer.ScanHome(source)
	if err != nil {
		t.Fatalf("scan the source home: %v", err)
	}
	if home.Sessions != 1 {
		t.Fatalf("source home sessions = %d, want 1", home.Sessions)
	}
	a.importHomes = []importer.Home{home}

	// Tick the home row, as clicking its checkbox does.
	a.importToggle(importHomeLogs(home), 0)
	if picks := a.importPicks(); len(picks) != 1 {
		t.Fatalf("ticked picks = %d, want 1", len(picks))
	}
	items, unresolved := resolveImportPicks(t.Context(), a.importPicks(), importer.LogHeaders{})
	if len(items) != 1 || unresolved != 0 {
		t.Fatalf("resolved %d items (%d unresolved), want 1", len(items), unresolved)
	}

	target := runtimeStateDir(a.stateDir, current.Path)
	if target != shared {
		t.Fatalf("import target home = %q, want %q", target, shared)
	}
	result, err := importer.Copy(t.Context(), items, target)
	if err != nil {
		t.Fatalf("copy: %v", err)
	}
	if result.Copied != 1 {
		t.Fatalf("copied = %d, want 1", result.Copied)
	}
	want := filepath.Join(shared, "sessions", importer.ProjectKey(current.Path), importer.EncodeSegment(id), "session.v4.jsonl.zstd")
	if _, err := os.Stat(want); err != nil {
		t.Fatalf("the imported log is not where the kernel reads it (%v): %s", err, want)
	}

	// The listing the sidebar draws: the kernel adds nothing, the log carries the
	// title, and the row must not read as an unnamed 新会话.
	filled := a.withTitlesFromDisk([]dsh.Session{{ID: id, CWD: current.Path, State: "cold"}}, current.Path)
	if filled[0].Title != "导入进来的会话" {
		t.Fatalf("listed title = %q, want the log's own title", filled[0].Title)
	}
}

// TestImportRestoresArchivedSessions keeps an imported conversation visible: a
// session the sidebar hid as archived must come back when it is imported.
func TestImportRestoresArchivedSessions(t *testing.T) {
	a, _, _ := workspaceSwitchFixture(t)
	importWalkState(t, a)
	id := "8a7b6c5d-7777-8888-9999-000011112222"
	a.archivedSessions = map[string]bool{id: true, "keep-me": true}
	a.saveSessionState()

	a.restoreImportedSessions([]string{id})
	if a.archivedSessions[id] {
		t.Fatal("the imported session is still archived, so the sidebar hides it")
	}
	if !a.archivedSessions["keep-me"] {
		t.Fatal("restoring an import dropped another session's archive")
	}
	saved, err := os.ReadFile(a.sessionStatePath())
	if err != nil {
		t.Fatalf("read the session state: %v", err)
	}
	if strings.Contains(string(saved), id) {
		t.Fatalf("the archived set still lists the imported session:\n%s", saved)
	}
	if !strings.Contains(string(saved), "keep-me") {
		t.Fatalf("the archived set lost an unrelated session:\n%s", saved)
	}
}
