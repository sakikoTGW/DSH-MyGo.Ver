package app

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dsh-mygo/internal/importer"
	"dsh-mygo/internal/sessionlog"
	"github.com/egoist/mygo/ui"
)

// Deliver worker results synchronously on the test's UI thread. No window or
// live workspace is needed for a real scan, import and workspace registration.
func importTestWorker(t *testing.T, a *desktop) func() {
	t.Helper()
	a.window = nil
	queue := make(chan func(), 4)
	a.runtimeUI = func(fn func()) { queue <- fn }
	return func() {
		t.Helper()
		deadline := time.After(15 * time.Second)
		for a.importBusy {
			select {
			case fn := <-queue:
				fn()
			case <-deadline:
				t.Fatal("import worker did not finish")
			}
		}
	}
}

func importTestChoose(t *testing.T, a *desktop, cwd, id string) importer.Session {
	t.Helper()
	home, err := importer.ScanHome(importWalkSource(t, cwd, id, "项目交接记录"))
	if err != nil || home.Sessions != 1 {
		t.Fatalf("scan: %v, %v", home, err)
	}
	a.importHomes = append(a.importHomes, home)
	a.importToggle(importHomeLogs(home), 0)
	return home.Workspaces[0].Sessions[0]
}

func importTestShot(t *testing.T, view *ui.Tester, name string) {
	t.Helper()
	root := os.Getenv("MYGO_IMPORT_ARTIFACTS")
	if root == "" {
		return
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(root, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, view.Image()); err != nil {
		t.Fatal(err)
	}
}

func TestImportMissingWorkspaceRequiresExplicitChoice(t *testing.T) {
	a, current, other := workspaceSwitchFixture(t)
	shared := importWalkState(t, a)
	finish := importTestWorker(t, a)
	missing := filepath.Join(t.TempDir(), "已迁走的项目")
	s := importTestChoose(t, a, missing, "8a7b6c5d-1111-2222-3333-444455556666")
	second := importTestChoose(t, a, missing, "8a7b6c5d-1111-2222-3333-444455556667")
	keep := importTestChoose(t, a, other.Path, "8a7b6c5d-1111-2222-3333-444455556668")
	source, err := os.ReadFile(s.Log)
	if err != nil {
		t.Fatal(err)
	}
	view := ui.NewTester(func(c *ui.Context) { c.SetTheme(workbenchTheme); a.importOverlay(c) }, 830, 560)
	view.SetLocale("zh-CN")
	view.Frame()
	click := func(label string) {
		t.Helper()
		element, ok := view.AccessByRole(ui.RoleButton, label)
		if !ok || element.Disabled {
			t.Fatalf("button %s unavailable: %q", label, view.Texts())
		}
		r := element.Bounds
		view.ClickAt(r.X+r.W/2, r.Y+r.H/2)
		view.Frame()
	}
	click("导入")
	finish()
	view.Frame()
	view.Frame()
	importTestShot(t, view, "confirm")
	if a.importRecovery == nil || a.importOutcome.missingWorkspaces != 1 {
		t.Fatalf("two sessions in one missing workspace: %+v, %q", a.importOutcome, view.Texts())
	}
	if _, err := os.Stat(filepath.Join(shared, "sessions")); !os.IsNotExist(err) {
		t.Fatal("import wrote without approval")
	}
	const action = "导入到当前工作区"
	if button, ok := view.AccessByRole(ui.RoleButton, action); !ok || !button.Disabled {
		t.Fatal("relocation must start disabled")
	}
	const choice = "将缺失工作区的会话导入到当前工作区"
	if err := view.Click(choice); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if check, ok := view.AccessByRole(ui.RoleCheckBox, choice); !ok || !check.Checked {
		t.Fatal("no checked recovery choice")
	}
	importTestShot(t, view, "approved")
	click(action)
	finish()
	view.Frame()
	view.Frame()
	importTestShot(t, view, "done")
	if a.importOutcome == nil || a.importOutcome.copied != 3 || a.importOutcome.failure != "" {
		t.Fatalf("import: %+v", a.importOutcome)
	}
	for _, item := range []importer.Item{{CWD: current.Path, Session: s}, {CWD: current.Path, Session: second}, {CWD: other.Path, Session: keep}} {
		path := importer.SessionLogInWorkspace(shared, item)
		hdr, err := (importer.LogHeaders{}).ReadHeader(t.Context(), path)
		if err != nil || hdr.ID != item.ID || hdr.CWD != item.CWD || !strings.HasSuffix(path, ".zstd") {
			t.Fatalf("%s header %+v: %v", path, hdr, err)
		}
	}
	if a.sidebarProjectSessions(other.Path) != nil {
		t.Fatal("inactive workspace still shows the pre-import sidebar cache")
	}
	if preview := a.scanWorkspaceSessions(other.Path); len(preview) != 1 || preview[0].ID != keep.ID || preview[0].Title != "项目交接记录" {
		t.Fatalf("workspace preview: %+v", preview)
	}
	if raw, err := os.ReadFile(s.Log); err != nil || !bytes.Equal(raw, source) {
		t.Fatal("source log was changed")
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Fatal("import recreated missing workspace")
	}
}

func TestImportRevalidatesConsentAndSelection(t *testing.T) {
	a, _, other := workspaceSwitchFixture(t)
	shared := importWalkState(t, a)
	finish := importTestWorker(t, a)
	missing := filepath.Join(t.TempDir(), "unavailable")
	first := importTestChoose(t, a, missing, "missing-1")
	second := importTestChoose(t, a, other.Path, "present-2")
	a.runImport()
	a.importToggle([]string{first.Log}, 2)
	a.runImport()
	view := ui.NewTester(func(c *ui.Context) { c.SetTheme(workbenchTheme); a.importOverlay(c) }, 390, 600)
	view.SetLocale("zh-CN")
	view.Frame()
	view.Key(0, ui.KeyEscape)
	view.Frame()
	view.ClickAt(4, 5)
	view.Frame()
	if !a.importOpen || len(a.importSelected) != 2 {
		t.Fatal("busy picker lost selection or closed")
	}
	finish()
	if a.importRecovery == nil || a.importOutcome.missingWorkspaces != 1 {
		t.Fatalf("missing approval: %+v", a.importOutcome)
	}
	a.importRecovery.confirmed = true
	a.importToggle([]string{second.Log}, 2)
	if a.importRecovery != nil || a.importOutcome != nil {
		t.Fatal("stale consent retained after deselection")
	}
	a.importToggle([]string{second.Log}, 0)
	a.runImport()
	finish()
	if a.importRecovery == nil || a.importRecovery.confirmed {
		t.Fatal("new selection reused approval")
	}
	a.importRecovery.confirmed = true
	if err := os.Remove(other.Path); err != nil {
		t.Fatal(err)
	}
	a.runImport()
	finish()
	if a.importRecovery == nil || a.importRecovery.confirmed || a.importOutcome.missingWorkspaces != 2 {
		t.Fatalf("newly missing directory was silently redirected: %+v", a.importOutcome)
	}
	if _, err := os.Stat(filepath.Join(shared, "sessions")); !os.IsNotExist(err) {
		t.Fatal("unexpected writes before fresh approval")
	}
	view.Frame()
	view.Frame()
	importTestShot(t, view, "confirm-390")
	if button, ok := view.AccessByRole(ui.RoleButton, "导入到当前工作区"); !ok || !button.Disabled || button.Bounds.X+button.Bounds.W > 390 || button.Bounds.Y+button.Bounds.H > 600 {
		t.Fatalf("narrow action %+v", button)
	}
	view.Key(0, ui.KeyEscape)
	view.Frame()
	if a.importOpen || a.importRecovery != nil {
		t.Fatal("idle picker did not dismiss and revoke consent")
	}
}

func TestImportFailedBatchRestoresOnlyRegisteredSuccesses(t *testing.T) {
	a, _, _ := workspaceSwitchFixture(t)
	shared := importWalkState(t, a)
	finish := importTestWorker(t, a)
	cwd, unattempted := t.TempDir(), t.TempDir()
	first := importTestChoose(t, a, cwd, "8a7b6c5d-1111-2222-3333-444455556661")
	bad := importTestChoose(t, a, cwd, "8a7b6c5d-1111-2222-3333-444455556662")
	tail := importTestChoose(t, a, unattempted, "8a7b6c5d-1111-2222-3333-444455556663")
	appendRow := func(path, row string) {
		t.Helper()
		f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if _, err := f.WriteString(row + "\n"); err != nil {
			t.Fatal(err)
		}
	}
	appendRow(first.Log, `{"type":"subagent/catalog","seq":1,"time":3,"data":{"version":3,"childId":"child","childCreatedAt":3,"mode":"continuable","label":"检查","name":"review"}}`)
	appendRow(bad.Log, `{"type":"user/message","data":{"attachments":["sha256:`+strings.Repeat("a", 64)+`"]}}`)
	a.archivedSessions = map[string]bool{first.ID: true, bad.ID: true, tail.ID: true}
	a.runImport()
	finish()
	if result := a.importOutcome; result == nil || result.copied != 1 || result.missing != 1 || result.failure == "" {
		t.Fatalf("partial import: %+v", result)
	}
	view := ui.NewTester(func(c *ui.Context) { c.SetTheme(workbenchTheme); a.importOverlay(c) }, 390, 600)
	view.SetLocale("zh-CN")
	view.Frame()
	view.Frame()
	importTestShot(t, view, "partial-390")
	if !view.HasText("缺少 1 个附件。请选择包含原附件的数据目录后重试。") || !view.HasText("已导入 1 个会话") {
		t.Fatalf("incomplete failure notice: %v", view.Texts())
	}
	if a.archivedSessions[first.ID] || !a.archivedSessions[bad.ID] || !a.archivedSessions[tail.ID] {
		t.Fatalf("archive set: %v", a.archivedSessions)
	}
	added := false
	for _, p := range a.store.Snapshot().Projects {
		if p.Path == cwd {
			added = true
		}
		if p.Path == unattempted {
			t.Fatal("unattempted workspace registered")
		}
	}
	if !added || importer.SessionLogIn(shared, bad.ID) != "" || importer.SessionLogIn(shared, tail.ID) != "" {
		t.Fatal("partial batch was not published at the correct boundary")
	}
	log, err := sessionlog.Read(importer.SessionLogIn(shared, first.ID))
	if err != nil || len(log.Rows) != 2 || !bytes.Contains(log.Rows[1], []byte(`"name":"review"`)) {
		t.Fatalf("supported named subagent lost: %s %v", log.Rows, err)
	}
}
