package app

import (
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"dsh-mygo/internal/features/rightbar/dockkit"
	"github.com/egoist/mygo/ui"
)

// These HTTP(S) href cases come from alpha.2 url.client.spec.ts:7-34.
// They cover the recovered authority slash and root serialization, not the
// complete WHATWG parser (net/url remains the underlying parser).
func TestBrowserAddressCanonicalHTTPAuthorityAndRoot(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{"http:/example.com/path", "http://example.com/path"},
		{"http:example.com/path", "http://example.com/path"},
		{"http:///example.com/path", "http://example.com/path"},
		{"https:/example.com/path", "https://example.com/path"},
		{"HTTP:/Example.COM/Path?q=1#x", "http://example.com/Path?q=1#x"},
		{"example.com", "https://example.com/"},
		{"http:/example.com", "http://example.com/"},
		{"https://example.com?q=1#x", "https://example.com/?q=1#x"},
		{"localhost:3000", "https://localhost:3000/"},
		{"[::1]:8080", "https://[::1]:8080/"},
	} {
		t.Run(tc.input, func(t *testing.T) {
			got, failure := browserPanelAddress(tc.input)
			if failure != "" || got != tc.want {
				t.Fatalf("address %q = %q, %q; want %q", tc.input, got, failure, tc.want)
			}
		})
	}
	for _, tc := range []struct {
		input string
		want  browserAddressFailure
	}{
		{"https:/user:secret@example.com", browserFailureCredentials},
		{"http:/", browserFailureInvalid},
		{"https://", browserFailureInvalid},
		{"ftp:/example.com/file", browserFailureProtocol},
		{"file:/work/index.html", browserFailureProtocol},
	} {
		t.Run(tc.input, func(t *testing.T) {
			if _, failure := browserPanelAddress(tc.input); failure != tc.want {
				t.Fatalf("address %q failure = %q, want %q", tc.input, failure, tc.want)
			}
		})
	}
}

// ElectronWebViewImpl.ts:219-231 uses the current document title or hostname,
// and persists that URL/title pair together. A new address cannot retain A's title.
func TestBrowserCheckpointReplacesPreviousDocumentTitle(t *testing.T) {
	s := &browserPanelState{}
	s.observeAddress("https://first.example/a")
	s.adoptTitle("Document A")
	s.observeAddress("https://second.example/b")
	if s.title != "second.example" || s.restoreTitle != "second.example" {
		t.Fatalf("new document kept old title: chip=%q checkpoint=%q", s.title, s.restoreTitle)
	}
	s.adoptTitle("Document B")
	if !s.adoptTitle("") || s.title != "second.example" || s.restoreTitle != "second.example" {
		t.Fatalf("empty document title did not fall back to hostname: chip=%q checkpoint=%q", s.title, s.restoreTitle)
	}
	if s.adoptTitle("") {
		t.Fatal("identical hostname fallback reported another checkpoint change")
	}
}

func browserRound40Screenshot(t *testing.T, view *ui.Tester, name string) {
	t.Helper()
	_, source, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate browser evidence root")
	}
	path := filepath.Join(filepath.Dir(source), "..", "..", ".research", "evidence", "parity-round40", "browser", name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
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

func TestBrowserAddressAndUntitledCheckpointHeadlessFlow(t *testing.T) {
	dir := t.TempDir()
	a := rightbarPersistenceDesktop(t, dir)
	owner := rightbarPersistencePanel(filepath.Join(dir, "project"), "browser-round40")
	first := dockkit.FirstDockPaneID(owner.dock.Layout())
	id := rightbarPersistenceAdd(t, owner, first, "browser", "", "sidebar://browser")
	tab := owner.tabs[len(owner.tabs)-1]
	a.project.Path, a.sessionID = owner.project, owner.session
	a.rightbar.sessions = map[string]*rightbarPanelState{owner.project + "\x00" + owner.session: owner}
	if !owner.selectTab(string(id)) {
		t.Fatal("could not select browser tab")
	}
	s := &tab.browser
	page := &browserHostTestPage{}
	s.page = page
	s.persist = func() { a.persistRightbarPanel(owner) }
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Background(c.Theme().Background).Children(func() {
			browserPanelBody(a, c)
		})
	}, 1100, 300)
	view.SetLocale("zh-CN")
	view.Frame()
	if err := view.Click("输入 HTTP(S) 地址"); err != nil {
		t.Fatal(err)
	}
	view.Type("http:/first.example/a")
	view.Frame()
	browserRound40Screenshot(t, view, "01-single-slash-input.png")
	if err := view.Click("前往"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if page.URL() != "http://first.example/a" || s.address != page.URL() {
		t.Fatalf("submitted address was not canonical: page=%q address=%q", page.URL(), s.address)
	}
	s.adoptTitle("Document A")
	s.checkpointChanged()
	view.Frame()
	browserRound40Screenshot(t, view, "02-document-a-title.png")

	if err := view.Click("输入 HTTP(S) 地址"); err != nil {
		t.Fatal(err)
	}
	view.Key(ui.Cmd, ui.KeyA)
	view.Type("https:/second.example")
	view.Frame()
	if err := view.Click("前往"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if page.URL() != "https://second.example/" || s.title != "second.example" {
		t.Fatalf("untitled B did not replace A: url=%q title=%q", page.URL(), s.title)
	}
	browserRound40Screenshot(t, view, "03-untitled-b-hostname.png")

	restarted := rightbarPersistenceDesktop(t, dir)
	restored := &rightbarPanelState{project: owner.project, session: owner.session}
	if !restarted.restoreRightbarPanel(restored) {
		t.Fatalf("restore failed: %s", restarted.storageError)
	}
	var checkpoint *browserPanelState
	for _, restoredTab := range restored.tabs {
		if restoredTab.id == string(id) {
			checkpoint = &restoredTab.browser
		}
	}
	if checkpoint == nil || checkpoint.restoreURL != "https://second.example/" || checkpoint.restoreTitle != "second.example" {
		t.Fatalf("saved URL/title pair did not survive restart: %+v", checkpoint)
	}
	restarted.project.Path, restarted.sessionID = restored.project, restored.session
	restarted.rightbar.sessions = map[string]*rightbarPanelState{restored.project + "\x00" + restored.session: restored}
	if !restored.selectTab(string(id)) {
		t.Fatal("could not select restored browser tab")
	}
	restoreView := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Background(c.Theme().Background).Children(func() {
			browserPanelBody(restarted, c)
		})
	}, 1100, 300)
	restoreView.SetLocale("zh-CN")
	restoreView.Frame()
	if !restoreView.HasText("second.example") || !restoreView.HasText("https://second.example/") || restoreView.HasText("Document A") {
		t.Fatalf("restore card shows stale document: %v", restoreView.Texts())
	}
	if checkpoint.address != "https://second.example/" {
		t.Fatalf("restored address bar = %q", checkpoint.address)
	}
	if checkpoint.page != nil || checkpoint.view != nil {
		t.Fatal("restoring a checkpoint started a native page")
	}
	browserRound40Screenshot(t, restoreView, "04-restored-b-checkpoint.png")
}
