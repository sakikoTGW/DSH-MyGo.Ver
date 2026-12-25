package app

import (
	"encoding/json"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"dsh-mygo/internal/features/rightbar/dockkit"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// This cross-layer replay consumes only events observed by a real MyGo Page
// after fake.Window.H.TitleChanged. It does not manufacture the missing empty
// event or call adoptTitle directly. Without an explicit trace it stays opt-in.
func TestBrowserEmptyTitleReplaysMyGoObserverParity54(t *testing.T) {
	tracePath := os.Getenv("DSH_BROWSER_TITLE_PARITY54_TRACE")
	if tracePath == "" {
		t.Skip("cross-layer replay requires DSH_BROWSER_TITLE_PARITY54_TRACE from TestPageTitleEmptyEventParity54; no external evidence is required by default")
	}
	var trace struct {
		Version   int    `json:"version"`
		URL       string `json:"url"`
		HostTitle string `json:"hostTitle"`
		Steps     []struct {
			Input       string   `json:"input"`
			Events      []string `json:"events"`
			NativeTitle string   `json:"nativeTitle"`
		} `json:"steps"`
	}
	data, err := os.ReadFile(tracePath)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &trace); err != nil {
		t.Fatal(err)
	}
	if trace.Version != 1 || trace.URL != "https://title.example/document" || trace.HostTitle != "Browser host" || len(trace.Steps) != 2 || trace.Steps[0].Input != "Document A" || trace.Steps[1].Input != "" {
		t.Fatalf("unexpected MyGo title trace: %+v", trace)
	}
	evidence := os.Getenv("DSH_BROWSER_TITLE_PARITY54_EVIDENCE")
	if evidence == "" {
		evidence = filepath.Dir(tracePath)
	}
	if err := os.MkdirAll(evidence, 0o755); err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	a := rightbarPersistenceDesktop(t, dir)
	owner := rightbarPersistencePanel(filepath.Join(dir, "project"), "browser-empty-title-parity54")
	id := rightbarPersistenceAdd(t, owner, dockkit.FirstDockPaneID(owner.dock.Layout()), "browser", "", "sidebar://browser")
	tab := owner.record(string(id))
	a.project.Path, a.sessionID = owner.project, owner.session
	a.rightbar.sessions = map[string]*rightbarPanelState{owner.project + "\x00" + owner.session: owner}
	if !owner.selectTab(string(id)) {
		t.Fatal("could not select browser tab")
	}
	state := &tab.browser
	var page *browserRefreshEventsPage
	state.newPage = func(_ *desktop, initial string) (*mygo.WebView, browserPage, error) {
		page = &browserRefreshEventsPage{browserRefreshTestPage: &browserRefreshTestPage{url: initial}}
		return nil, page, nil
	}
	t.Cleanup(func() {
		state.dispose()
		browserSessions.dispose(a)
	})
	newView := func(host *desktop) *ui.Tester {
		view := ui.NewTester(func(c *ui.Context) {
			c.SetTheme(workbenchTheme)
			ui.Column(c).Fill().Background(c.Theme().Background).Children(func() {
				host.rightbarDrawPanel(c, 1100)
			})
		}, 1100, 380)
		view.SetLocale("zh-CN")
		view.Frame()
		view.Frame()
		return view
	}
	view := newView(a)
	browserNoticeParityFillAddress(t, view, trace.URL)
	if err := view.Click("前往"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if page == nil {
		t.Fatal("Go did not create the browser page boundary")
	}
	page.fireDidNavigate(trace.URL)
	page.fireFinished()

	assertTitle := func(view *ui.Tester, current *browserPanelState, want string) {
		t.Helper()
		if current.title != want || current.restoreTitle != want || current.restoreURL != trace.URL {
			t.Errorf("browser chip/checkpoint = %q/%q/%q, want title %q at %q", current.title, current.restoreTitle, current.restoreURL, want, trace.URL)
		}
		chip, ok := view.AccessByRole(ui.RoleButton, want)
		if !ok || chip.Offscreen || chip.Bounds.W <= 0 || chip.Bounds.H <= 0 || !view.HasText(want) {
			t.Errorf("browser dock chip %q is not visible: exists=%v chip=%+v texts=%v", want, ok, chip, view.Texts())
		}
	}
	for index, step := range trace.Steps {
		// Replaying an empty event list is intentional: a RED MyGo trace must
		// leave the native panel stale instead of having the fixture repair it.
		for _, title := range step.Events {
			page.fireTitle(title)
		}
		view.Frame()
		want, name := "Document A", "01-document-title.png"
		if index == 1 {
			want, name = "title.example", "02-empty-title-hostname.png"
			if view.HasText("Document A") {
				t.Error("clearing the document title left its old title visible")
			}
		}
		browserEmptyTitleParity54Screenshot(t, view, filepath.Join(evidence, name))
		assertTitle(view, state, want)
		if step.NativeTitle != trace.HostTitle {
			t.Errorf("MyGo Page observer did not preserve its host title: %q", step.NativeTitle)
		}
	}
	checkpointPath := a.rightbarPersistencePath(owner)
	checkpoint, err := os.ReadFile(checkpointPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(evidence, "checkpoint-after-clear.json"), checkpoint, 0o600); err != nil {
		t.Fatal(err)
	}
	var saved rightbarSavedPanel
	if err := decodeRightbarSnapshot(checkpoint, &saved); err != nil {
		t.Fatal(err)
	}
	if entry := saved.Browser[id]; entry.URL != trace.URL || entry.Title != "title.example" {
		t.Errorf("persisted empty-title checkpoint = %+v, want hostname title", entry)
	}
	state.dispose()

	restarted := rightbarPersistenceDesktop(t, dir)
	restored := &rightbarPanelState{project: owner.project, session: owner.session}
	if !restarted.restoreRightbarPanel(restored) {
		t.Fatalf("restore checkpoint failed: %s", restarted.storageError)
	}
	restarted.project.Path, restarted.sessionID = restored.project, restored.session
	restarted.rightbar.sessions = map[string]*rightbarPanelState{restored.project + "\x00" + restored.session: restored}
	if !restored.selectTab(string(id)) {
		t.Fatal("could not select restored browser tab")
	}
	restoredState := &restored.record(string(id)).browser
	t.Cleanup(restoredState.dispose)
	restoreView := newView(restarted)
	browserEmptyTitleParity54Screenshot(t, restoreView, filepath.Join(evidence, "03-restored-hostname-checkpoint.png"))
	assertTitle(restoreView, restoredState, "title.example")
	if restoredState.page != nil || restoredState.view != nil || !restoreView.HasText("上次打开") || !restoreView.HasText(trace.URL) || !restoreView.HasText("恢复页面") || restoreView.HasText("Document A") {
		t.Errorf("restart did not show the hostname restore card without loading a page: page=%T view=%v texts=%v", restoredState.page, restoredState.view, restoreView.Texts())
	}
	t.Logf("replayed real MyGo Page events; browser dock chip, disk checkpoint and restart restore card rendered to %s", evidence)
}

func browserEmptyTitleParity54Screenshot(t *testing.T, view *ui.Tester, path string) {
	t.Helper()
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	encodeErr := png.Encode(file, view.Image())
	closeErr := file.Close()
	if encodeErr != nil {
		t.Fatal(encodeErr)
	}
	if closeErr != nil {
		t.Fatal(closeErr)
	}
}
