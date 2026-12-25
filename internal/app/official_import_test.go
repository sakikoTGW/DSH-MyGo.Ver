package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"dsh-mygo/internal/host/dsh"
	"dsh-mygo/internal/importer"
)

// importTestHome is one home with one workspace and two sessions, expanded and
// with its info already read, so a frame shows the whole tree.
func importTestHome() (importer.Home, map[string]map[string]importer.SessionInfo) {
	workspace := importer.Workspace{
		Key:   "--E-Anonbot--",
		Label: "E-Anonbot",
		Sessions: []importer.Session{
			{ID: "11111111-1111-1111-1111-111111111111", Log: `E:\DSH-Home\sessions\--E-Anonbot--\a\session.v4.jsonl.zstd`, Bytes: 12, Modified: time.Date(2026, 12, 1, 10, 0, 0, 0, time.Local)},
			{ID: "22222222-2222-2222-2222-222222222222", Log: `E:\DSH-Home\sessions\--E-Anonbot--\b\session.v4.jsonl.zstd`, Bytes: 8, Modified: time.Date(2026, 11, 30, 9, 0, 0, 0, time.Local)},
		},
	}
	home := importer.Home{Path: `E:\DSH-Home`, Workspaces: []importer.Workspace{workspace}, Sessions: 2}
	infos := map[string]map[string]importer.SessionInfo{
		importWorkspaceKey(home.Path, workspace.Key): {
			workspace.Sessions[0].Log: {
				Header: importer.Header{CWD: `E:\Anonbot`, CreatedAt: time.Date(2026, 12, 1, 10, 0, 0, 0, time.Local)},
				Title:  "修导入窗",
			},
			workspace.Sessions[1].Log: {
				Header: importer.Header{CWD: `E:\Anonbot`, CreatedAt: time.Date(2026, 11, 30, 9, 0, 0, 0, time.Local)},
				Title:  "另一个会话",
			},
		},
	}
	return home, infos
}

// TestImportOverlayExpandsWorkspacesAndSessions checks the three levels: a home
// row, the workspace inside it, and the sessions inside that.
func TestImportOverlayExpandsWorkspacesAndSessions(t *testing.T) {
	home, infos := importTestHome()
	workspace := home.Workspaces[0]
	a := &desktop{
		importOpen:     true,
		importHomes:    []importer.Home{home},
		importInfos:    infos,
		importExpanded: map[string]bool{importHomeKey(home.Path): true, importWorkspaceKey(home.Path, workspace.Key): true},
	}
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		a.importOverlay(c)
	}, 900, 700)
	view.Frame()

	for _, want := range []string{`E:\DSH-Home`, `E:\Anonbot`, "修导入窗", "另一个会话", "已选 0 个会话"} {
		if !view.HasText(want) {
			t.Fatalf("import tree is missing %q: %v", want, view.Texts())
		}
	}
}

// TestImportOverlayListsSniffedHomes draws the picker over the results the
// sniffer would find and checks that the user sees each home with its real
// counts — the whole point of the overlay is that it shows where the assets are
// before anything is copied.
func TestImportOverlayListsSniffedHomes(t *testing.T) {
	a := &desktop{
		importOpen: true,
		importHomes: []importer.Home{
			{Path: `E:\Sample-Home`, Sessions: 125, Workspaces: make([]importer.Workspace, 12)},
			{Path: `C:\Users\Sample\.dsh`, Sessions: 1024, Workspaces: make([]importer.Workspace, 24)},
		},
	}
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		a.importOverlay(c)
	}, 900, 700)
	view.Frame()

	for _, want := range []string{
		"导入",
		`E:\Sample-Home`,
		"12 个工作区 · 125 个会话",
		`C:\Users\Sample\.dsh`,
		"24 个工作区 · 1024 个会话",
	} {
		if !view.HasText(want) {
			t.Fatalf("import overlay is missing %q: %v", want, view.Texts())
		}
	}
}

// TestImportOverlayDrivesASelection clicks the overlay the way a user would:
// expand the home, expand the workspace, tick a session, and read the footer.
// It uses the headless tester's synthetic pointer, so it never moves the real
// mouse and never needs the window.
func TestImportOverlayDrivesASelection(t *testing.T) {
	home, infos := importTestHome()
	a := &desktop{importOpen: true, importHomes: []importer.Home{home}, importInfos: infos}
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		a.importOverlay(c)
	}, 900, 700)
	view.Frame()

	if err := view.Click(`E:\DSH-Home`); err != nil {
		t.Fatalf("click home: %v", err)
	}
	view.Frame()
	if !view.HasText(`E:\Anonbot`) {
		t.Fatalf("workspace did not expand: %v", view.Texts())
	}

	if err := view.Click(`E:\Anonbot`); err != nil {
		t.Fatalf("click workspace: %v", err)
	}
	view.Frame()
	if !view.HasText("修导入窗") {
		t.Fatalf("sessions did not expand: %v", view.Texts())
	}

	rect, ok := view.Find("修导入窗")
	if !ok {
		t.Fatalf("session row has no box: %v", view.Texts())
	}
	view.ClickAt(rect.X-12, rect.Y+rect.H/2)
	view.Frame()
	if len(a.importSelected) != 1 {
		t.Fatalf("selected = %d, want 1", len(a.importSelected))
	}
	if !view.HasText("已选 1 个会话") {
		t.Fatalf("footer did not follow the selection: %v", view.Texts())
	}
}

// TestImportedSessionAppearsInTheSidebar closes the display side of the import
// without a window or a screenshot: the list the Host returns (proven by the
// real-SDK check) is what the sidebar draws, so one session in that list has to
// become one row.
func TestImportedSessionAppearsInTheSidebar(t *testing.T) {
	a, _, _ := workspaceSwitchFixture(t)
	a.sessions = []dsh.Session{{ID: "imported-session", Title: "导入进来的会话"}}
	view := ui.NewTester(a.view, 1448, 838)
	view.Frame()
	if !view.HasText("导入进来的会话") {
		t.Fatalf("sidebar does not list the imported session: %v", view.Texts())
	}
}

func TestImportOverlayExplainsAnEmptySniff(t *testing.T) {
	a := &desktop{importOpen: true}
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		a.importOverlay(c)
	}, 900, 700)
	view.Frame()
	if !view.HasText("本机没有发现可导入的 home。") {
		t.Fatalf("empty result has no explanation: %v", view.Texts())
	}
}

// TestSelectedImportItemsNeedsARealCwd checks that a checked session without a
// header is reported instead of being copied somewhere arbitrary.
// TestImportOverlayAcceptsAFolderDroppedAnywhere drops a home on the dialog
// body instead of a dedicated strip: the whole dialog is the target.
func TestImportOverlayAcceptsAFolderDroppedAnywhere(t *testing.T) {
	home, infos := importTestHome()
	a := &desktop{importOpen: true, importHomes: []importer.Home{home}, importInfos: infos}
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		a.importOverlay(c)
	}, 900, 760)
	view.Frame()

	dropped := t.TempDir()
	sessionDir := filepath.Join(dropped, "sessions", "--E-Dropped--", "11111111-1111-1111-1111-111111111111")
	if err := os.MkdirAll(sessionDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sessionDir, "session.v4.jsonl.zstd"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	if !view.DropFiles(450, 400, dropped) {
		t.Fatal("the dialog did not accept a file drop")
	}
	view.Frame()
	found := false
	for _, candidate := range a.importHomes {
		if importHomeKey(candidate.Path) == importHomeKey(dropped) {
			found = true
		}
	}
	if !found {
		t.Fatalf("dropped home is not in the list: %+v", a.importHomes)
	}
}

func TestImportDroppedHomeAddsItToTheList(t *testing.T) {
	home := t.TempDir()
	logDir := filepath.Join(home, "sessions", "--E-Anonbot--", "11111111-1111-1111-1111-111111111111")
	if err := os.MkdirAll(logDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(logDir, "session.v4.jsonl.zstd"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := &desktop{importOpen: true}
	a.importDropped([]string{home})
	if len(a.importHomes) != 1 || a.importHomes[0].Sessions != 1 {
		t.Fatalf("homes = %+v, want the dropped home with one session", a.importHomes)
	}
	// Dropping the same home twice must not duplicate the row.
	a.importDropped([]string{home})
	if len(a.importHomes) != 1 {
		t.Fatalf("homes = %d after a second drop, want 1", len(a.importHomes))
	}
}

// mapInfoReader resolves headers the picker never loaded, keyed by log path.
type mapInfoReader struct {
	infos map[string]importer.SessionInfo
}

func (m mapInfoReader) ReadSessionInfo(_ context.Context, logPath string) (importer.SessionInfo, error) {
	info, ok := m.infos[logPath]
	if !ok {
		return importer.SessionInfo{}, errors.New("no info")
	}
	return info, nil
}

// batchHeaderInfoReader counts the batch header reads whole-home selection uses.
type batchHeaderInfoReader struct {
	infos map[string]importer.SessionInfo
	calls int
}

func (b *batchHeaderInfoReader) ReadSessionInfo(_ context.Context, logPath string) (importer.SessionInfo, error) {
	info, ok := b.infos[logPath]
	if !ok {
		return importer.SessionInfo{}, errors.New("no info")
	}
	return info, nil
}

func (b *batchHeaderInfoReader) ReadHeaders(_ context.Context, logs []string) (map[string]importer.Header, error) {
	b.calls++
	found := make(map[string]importer.Header, len(logs))
	for _, logPath := range logs {
		if info, ok := b.infos[logPath]; ok {
			found[logPath] = info.Header
		}
	}
	return found, nil
}

func TestResolveImportPicksReadsOneHeaderBatch(t *testing.T) {
	home, infos := importTestHome()
	workspace := home.Workspaces[0]
	key := importWorkspaceKey(home.Path, workspace.Key)
	a := &desktop{
		importHomes:    []importer.Home{home},
		importSelected: map[string]bool{workspace.Sessions[0].Log: true, workspace.Sessions[1].Log: true},
	}
	reader := &batchHeaderInfoReader{infos: infos[key]}
	items, unresolved := resolveImportPicks(context.Background(), a.importPicks(), reader)
	if reader.calls != 1 {
		t.Fatalf("header batches = %d, want 1", reader.calls)
	}
	if len(items) != 2 || unresolved != 0 {
		t.Fatalf("items=%d unresolved=%d, want 2/0", len(items), unresolved)
	}
}

func TestResolveImportPicksReadsHeadersItHasNotLoaded(t *testing.T) {
	home, infos := importTestHome()
	workspace := home.Workspaces[0]
	key := importWorkspaceKey(home.Path, workspace.Key)
	a := &desktop{importHomes: []importer.Home{home}, importSelected: map[string]bool{workspace.Sessions[0].Log: true}}

	picks := a.importPicks()
	if len(picks) != 1 || picks[0].known {
		t.Fatalf("picks = %+v, want one pick without info", picks)
	}
	items, unresolved := resolveImportPicks(context.Background(), picks, mapInfoReader{infos: infos[key]})
	if len(items) != 1 || unresolved != 0 {
		t.Fatalf("items=%d unresolved=%d, want 1/0", len(items), unresolved)
	}
	if items[0].CWD != `E:\Anonbot` {
		t.Fatalf("item cwd = %q", items[0].CWD)
	}
}

// TestResolveImportPicksKeepsSpawnedSessions: a session another one spawned is
// copied like any other once its parent is selected. It belongs to that parent,
// so it is never offered on its own, but it is never silently dropped either.
func TestResolveImportPicksKeepsSpawnedSessions(t *testing.T) {
	home, infos := importTestHome()
	workspace := home.Workspaces[0]
	key := importWorkspaceKey(home.Path, workspace.Key)
	child := infos[key][workspace.Sessions[1].Log]
	child.Header.Origin = "subagent"
	child.Header.Parent = workspace.Sessions[0].ID
	infos[key][workspace.Sessions[1].Log] = child

	a := &desktop{
		importHomes:    []importer.Home{home},
		importInfos:    infos,
		importSelected: map[string]bool{workspace.Sessions[0].Log: true, workspace.Sessions[1].Log: true},
	}
	items, unresolved := resolveImportPicks(context.Background(), a.importPicks(), mapInfoReader{infos: infos[key]})
	if len(items) != 2 || unresolved != 0 {
		t.Fatalf("items=%d unresolved=%d, want 2/0 (the child rides with its parent)", len(items), unresolved)
	}
}

func TestResolveImportPicksCountsAnUnreadableHeader(t *testing.T) {
	home, _ := importTestHome()
	workspace := home.Workspaces[0]
	a := &desktop{
		importHomes:    []importer.Home{home},
		importSelected: map[string]bool{workspace.Sessions[0].Log: true},
	}
	items, unresolved := resolveImportPicks(context.Background(), a.importPicks(), mapInfoReader{})
	if len(items) != 0 || unresolved != 1 {
		t.Fatalf("items=%d unresolved=%d, want 0/1", len(items), unresolved)
	}
}
