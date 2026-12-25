package app

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"dsh-mygo/internal/features/rightbar/dockkit"
	"dsh-mygo/internal/features/sidebar/sidebarfiles"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// selectRightbarKind selects the one open occurrence of a kind in the fixture.
func selectRightbarKind(t *testing.T, a *desktop, kind string) *rightbarTabRecord {
	t.Helper()
	for _, tab := range a.rightbarPanel().tabs {
		if tab.kind == kind {
			a.rightbarPanel().selectTab(tab.id)
			return tab
		}
	}
	t.Fatalf("no %q tab in the fixture", kind)
	return nil
}

// renderRightbar draws the docked panel at a normal width.
func renderRightbar(a *desktop) *ui.Tester {
	return ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() { a.rightbarPane(c) })
	}, 1400, 700)
}

// TestBrowserPanelAddressFollowsOfficialSchemeRules pins url.ts:36-58,
// including the bare-host and bare-port forms the earlier heuristic got wrong.
func TestBrowserPanelAddressFollowsOfficialSchemeRules(t *testing.T) {
	cases := []struct {
		input string
		want  string
		fail  browserAddressFailure
	}{
		{"example.com", "https://example.com/", ""},
		{" example.com ", "https://example.com/", ""},
		{"localhost:3000", "https://localhost:3000/", ""},
		{"foo:123", "https://foo:123/", ""},
		{"[::1]:8080", "https://[::1]:8080/", ""},
		{"HTTP://Example.com/Path", "http://example.com/Path", ""},
		{"http://127.0.0.1:5173/app", "http://127.0.0.1:5173/app", ""},
		{"", "", browserFailureEmpty},
		{"file:///C:/notes.md", "", browserFailureProtocol},
		{"mailto:user@example.com", "", browserFailureProtocol},
		{"https://user:pass@example.com", "", browserFailureCredentials},
		{strings.Repeat("a", 16*1024+1), "", browserFailureInvalid},
	}
	for _, tc := range cases {
		got, fail := browserPanelAddress(tc.input)
		if fail != tc.fail {
			t.Fatalf("browserPanelAddress(%q) failure = %q, want %q", tc.input, fail, tc.fail)
		}
		if fail == "" && got != tc.want {
			t.Fatalf("browserPanelAddress(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
}

// TestBrowserSessionIsOnePartitionPerWorkspace pins the official desktop
// storage grouping (README.zh.md:110): Browser tabs of one workspace share an
// in-memory session, other workspaces get their own, and the app's default
// session is never used. It also proves the carrier never calls
// NewSession(""), which panics (third_party/mygo/session.go:72-75).
func TestBrowserSessionIsOnePartitionPerWorkspace(t *testing.T) {
	first := rightbarFixture(t)
	first.project.Path = t.TempDir()
	second := rightbarFixture(t)
	second.project.Path = first.project.Path
	other := rightbarFixture(t)
	other.project.Path = t.TempDir()

	shared := first.browserSession()
	if shared == nil || shared.IsEphemeral() != true {
		t.Fatalf("browser session = %v, want an in-memory session", shared)
	}
	if second.browserSession() != shared {
		t.Fatal("two Browser tabs of one workspace did not share a session")
	}
	if other.browserSession() == shared {
		t.Fatal("another workspace shared the first workspace's Browser session")
	}
	if shared == mygo.DefaultSession() {
		t.Fatal("a Browser tab used the app's default session")
	}
	session := first.sessionID
	first.project.Path = ""
	isolated := first.browserSession()
	first.sessionID = session + "-2"
	if first.browserSession() == isolated {
		t.Fatal("Sessions without a workspace did not stay isolated")
	}
}

// TestBrowserPanelLoadNoticeUsesOfficialCopy covers the two official load lines
// and the address refusals (BrowserBody.tsx:112-115, locales.ts load.failed*).
func TestBrowserPanelLoadNoticeUsesOfficialCopy(t *testing.T) {
	var generic, detail, protocol string
	view := ui.NewTester(func(c *ui.Context) {
		generic = browserNotice{load: true}.line(c)
		detail = browserNotice{load: true, loadCode: -105, loadDescription: "NAME_NOT_RESOLVED"}.line(c)
		protocol = browserNotice{address: browserFailureProtocol}.line(c)
	}, 400, 300)
	view.Frame()
	if generic == "" || generic == detail {
		t.Fatalf("generic load line = %q, detail = %q", generic, detail)
	}
	if !strings.Contains(detail, "-105") || !strings.Contains(detail, "NAME_NOT_RESOLVED") {
		t.Fatalf("detail line lost its code or description: %q", detail)
	}
	if !strings.Contains(protocol, "HTTP") {
		t.Fatalf("protocol refusal = %q, want the HTTP(S)-only copy", protocol)
	}
}

// TestBrowserPanelRestoreCardKeepsSavedAddress proves the official restart
// behavior: the saved title and URL are shown and nothing loads until the user
// asks (BrowserBody.tsx:118-125, README.zh.md:47,108).
func TestBrowserPanelRestoreCardKeepsSavedAddress(t *testing.T) {
	a := rightbarFixture(t)
	tab := selectRightbarKind(t, a, "browser")
	tab.browser.restoreURL = "https://example.com/notes"
	tab.browser.restoreTitle = "Example Notes"
	view := renderRightbar(a)
	for _, want := range []string{"上次打开", "Example Notes", "https://example.com/notes", "恢复页面"} {
		if !view.HasText(want) {
			t.Fatalf("restore card missing %q: %v", want, view.Texts())
		}
	}
	if tab.browser.title != "Example Notes" {
		t.Fatalf("chip title = %q, want the saved title", tab.browser.title)
	}
	if tab.browser.page != nil || tab.browser.view != nil {
		t.Fatal("restoring a checkpoint must not start a page")
	}
	if err := view.Click("恢复页面"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if tab.browser.notice.message == "" {
		t.Fatalf("restore without a native carrier did not report the gap: %+v", tab.browser.notice)
	}
}

// TestDocumentPreviewUnviewableSuffixesStartNoRead is the official unviewable
// list: a known binary container shows the unsupported state without reading
// (unviewable.ts:10-28, TextPreview.tsx:227-243). Office documents are not in
// this list: they have a renderer now (official_document_office.go), covered by
// TestDocumentOffice*.
func TestDocumentPreviewUnviewableSuffixesStartNoRead(t *testing.T) {
	for _, name := range []string{"clip.mp4", "song.mp3", "bundle.zip", "tool.exe", "photo.avif"} {
		t.Run(name, func(t *testing.T) {
			a := rightbarFixture(t)
			path := filepath.Join(a.project.Path, name)
			if err := os.WriteFile(path, []byte("not readable text\x00\x01"), 0o600); err != nil {
				t.Fatal(err)
			}
			pane := a.nativeWorkspace.sessions[a.sessionID]
			pane.file = name
			selectRightbarKind(t, a, "text")
			view := renderRightbar(a)
			if !view.HasText("该格式文件暂时无法预览") {
				t.Fatalf("%s did not take the unsupported state: %v", name, view.Texts())
			}
			doc := a.rightbarDocument()
			if doc.text != "" || doc.err != nil || !doc.binary {
				t.Fatalf("%s read %d bytes (err=%v bin=%v); an unviewable suffix must not read", name, len(doc.text), doc.err, doc.binary)
			}
		})
	}
}

// onePixelPNG is a valid 1x1 PNG, used to prove a retry replaces a failed decode.
const onePixelPNG = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="

// TestDocumentPreviewImageFailureEndsLoading proves a failed image decode uses
// the official failure line instead of staying on the loading note
// (ImageBody.tsx:95-101,175-176), and that reload retries the decode.
func TestDocumentPreviewImageFailureEndsLoading(t *testing.T) {
	a := rightbarFixture(t)
	path := filepath.Join(a.project.Path, "broken.png")
	if err := os.WriteFile(path, []byte("not a png"), 0o600); err != nil {
		t.Fatal(err)
	}
	pane := a.nativeWorkspace.sessions[a.sessionID]
	pane.file = "broken.png"
	selectRightbarKind(t, a, "text")
	view := renderRightbar(a)
	if !view.HasText("无法显示这张图片") {
		t.Fatalf("failed image did not show its failure line: %v", view.Texts())
	}
	if view.HasText("文档渲染中...") {
		t.Fatal("failed image stayed on the loading note")
	}
	data, err := base64.StdEncoding.DecodeString(onePixelPNG)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := view.Click("重新读取文件"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if a.images[path] == nil {
		t.Fatalf("reload did not retry the image decode (errors: %v)", a.imageErrors[path])
	}
	if view.HasText("无法显示这张图片") {
		t.Fatalf("a successfully decoded image kept its failure line: %v", view.Texts())
	}
}

// TestDocumentPreviewWrapControlOnlyForWrapRenderers pins the renderer metadata:
// plain text and code expose the wrap control, Markdown and images do not
// (TextPreview.tsx:318-339, documentpreview text|markdown|image registrations).
func TestDocumentPreviewWrapControlOnlyForWrapRenderers(t *testing.T) {
	cases := []struct {
		name string
		body string
		wrap bool
	}{
		{"notes.txt", "plain text body", true},
		{"main.go", "package main", true},
		{"readme.md", "# heading", false},
		{"photo.png", "", false},
		{"report.pdf", "", false},
		{"clip.mp4", "", false},
	}
	for _, tc := range cases {
		if got := documentPreviewShowsWrap(tc.name); got != tc.wrap {
			t.Fatalf("documentPreviewShowsWrap(%q) = %v, want %v", tc.name, got, tc.wrap)
		}
	}
	a := rightbarFixture(t)
	if err := os.WriteFile(filepath.Join(a.project.Path, "body.txt"), []byte("text body"), 0o600); err != nil {
		t.Fatal(err)
	}
	a.nativeWorkspace.sessions[a.sessionID].file = "body.txt"
	selectRightbarKind(t, a, "text")
	view := renderRightbar(a)
	if !view.HasText("自动换行") {
		t.Fatalf("plain text lost its wrap control: %v", view.Texts())
	}
	// The open document tab is bound to its own resource, so open the Markdown
	// file as its own occurrence rather than changing the files selection.
	notes := filepath.Join(a.project.Path, "notes.md")
	if err := os.WriteFile(notes, []byte("# heading"), 0o600); err != nil {
		t.Fatal(err)
	}
	a.openRightbarRecord("text", notes, false)
	view.Frame()
	if view.HasText("自动换行") {
		t.Fatalf("Markdown drew a wrap control it cannot honor: %v", view.Texts())
	}
}

// TestFilesNavigatorStateIsPerDockPane proves a split never shares one files
// TreeView: each pane keeps its own navigator state, so two files pages bind
// their scroll handles once each (store.ts:145-167, FileNavigator per pane).
func TestFilesNavigatorStateIsPerDockPane(t *testing.T) {
	a := rightbarFixture(t)
	a.rightbar = rightbarDesktopState{}
	state := a.rightbarPanel()
	surface := a.rightbarDockSurface(state)
	root := dockkit.FirstDockPaneID(surface.Layout())
	if _, err := surface.SplitPane(root, dockkit.AxisRow, dockkit.DirectionAfter); err != nil {
		t.Fatal(err)
	}
	panes := dockkit.DockPaneIDs(surface.Layout())
	if len(panes) != 2 {
		t.Fatalf("panes = %v, want the split's two panes", panes)
	}
	ids := make([]string, 0, len(panes))
	for _, paneID := range panes {
		id := state.minter.Next("tab")
		if err := surface.OpenTab(paneID, dockkit.TabRecord{ID: dockkit.TabID(id), Kind: "files", ContentID: "sidebar://files/" + id}, 0); err != nil {
			t.Fatal(err)
		}
		state.tabs = append(state.tabs, &rightbarTabRecord{id: id, kind: "files"})
		ids = append(ids, id)
	}
	if _, err := surface.FocusPane(panes[1]); err != nil {
		t.Fatal(err)
	}
	// A frame with both panes must not panic on a doubly bound scroll handle.
	view := renderRightbar(a)
	_ = view
	if got := len(a.sidebarFiles); got != 2 {
		t.Fatalf("files navigator panes = %d, want one per dock pane: %v", got, keysOfFilesPanes(a))
	}
	if a.rightbarContentPaneKey() == "" {
		t.Fatal("the active tab's dock pane was not resolved")
	}
	// Closing one pane's page releases that pane's navigator and its watch
	// instead of leaving a tree nothing draws.
	if !a.removeRightbarRecord(state, ids[1]) {
		t.Fatal("could not close the second files page")
	}
	view.Frame()
	if got := len(a.sidebarFiles); got != 1 {
		t.Fatalf("files navigator panes after the split closed = %d, want 1: %v", got, keysOfFilesPanes(a))
	}
}

// keysOfFilesPanes lists the pane keys for the failure message.
func keysOfFilesPanes(a *desktop) []string {
	keys := make([]string, 0, len(a.sidebarFiles))
	for key := range a.sidebarFiles {
		keys = append(keys, key)
	}
	return keys
}

// TestClassifyFileTypeFollowsOfficialTables covers the code filename rules and
// the official extension table (FileTypeIcon.tsx:49-148, code-file-types.ts:66-222).
func TestClassifyFileTypeFollowsOfficialTables(t *testing.T) {
	cases := map[string]string{
		"Dockerfile":         "docker",
		"dockerfile.dev":     "docker",
		".env":               "env",
		".env.local":         "env",
		".gitignore":         "git",
		"package.json":       "node",
		"package-lock.json":  "node",
		"docker-compose.yml": "docker",
		"CMakeLists.txt":     "cmake",
		"Makefile":           "makefile",
		"Gemfile":            "ruby",
		"app.component.ts":   "angular",
		"serve.dockerfile":   "docker",
		"main.ts":            "typescript",
		"main.go":            "go",
		"README.md":          "markdown",
		"README":             "markdown",
		"CHANGELOG":          "markdown",
		"LICENSE":            "other",
		"deck.key":           "ppt",
		"clip.mpg":           "video",
		"data.numbers":       "excel",
		"notes.odt":          "word",
		"photo.avif":         "image",
		"sheet.xlsm":         "excel",
		"profile.psd":        "other",
	}
	for name, want := range cases {
		if got := classifyFileType(name); got != want {
			t.Errorf("classifyFileType(%q) = %q, want %q", name, got, want)
		}
	}
}

// TestLocalWorkspaceSearchMatchesNamesUnlessTheQueryHasASlash is the end-to-end
// regression for the over-match: a file under a matching directory must not be a
// result unless its own name matches (search.ts:44-47,66-71).
func TestLocalWorkspaceSearchMatchesNamesUnlessTheQueryHasASlash(t *testing.T) {
	a := rightbarFixture(t)
	root := a.project.Path
	for _, path := range []string{"src/main.go", "src/other.c", "notes.txt"} {
		full := filepath.Join(root, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	search := a.localWorkspaceSearch(root)
	run := func(query string) sidebarfiles.WorkspaceSearchAnswer {
		t.Helper()
		answer, failure := search("", sidebarfiles.WorkspaceSearchRequest{Query: query, IncludeHidden: true}, nil)
		if failure != nil {
			t.Fatalf("search(%q) failed: %+v", query, failure)
		}
		return answer
	}
	if got, want := run("src").Matches, []sidebarfiles.SearchMatch{{Path: "src", Kind: sidebarfiles.KindDirectory}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("search(src) = %+v, want %+v", got, want)
	}
	if got, want := run("main").Matches, []sidebarfiles.SearchMatch{{Path: "src/main.go", Kind: sidebarfiles.KindFile}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("search(main) = %+v, want %+v", got, want)
	}
	if got, want := run("src/main").Matches, []sidebarfiles.SearchMatch{{Path: "src/main.go", Kind: sidebarfiles.KindFile}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("search(src/main) = %+v, want %+v", got, want)
	}
	if got := run("txt"); len(got.Matches) == 1 && got.Matches[0].Path == "notes.txt" {
	} else {
		t.Fatalf("search(txt) = %+v, want notes.txt", got.Matches)
	}
}
