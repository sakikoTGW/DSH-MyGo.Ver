package app

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"dsh-mygo/internal/features/rightbar/dockkit"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const browserBOM = "\uFEFF"

// alpha.2 url.ts:26 trims U+FEFF at both ends before address policy checks.
func TestBrowserBOMBoundaryTrim(t *testing.T) {
	for _, tc := range []struct{ name, input, want string }{
		{"leading", browserBOM + "https://EXAMPLE.com:00443/a?q=1#x", "https://example.com/a?q=1#x"},
		{"trailing", "https://example.com/a" + browserBOM, "https://example.com/a"},
		{"mixed-boundary", " \t" + browserBOM + " https://example.com/a " + browserBOM + "\r\n", "https://example.com/a"},
		{"bare-host", browserBOM + "example.com:8443/path" + browserBOM, "https://example.com:8443/path"},
		{"internal-path", "https://example.com/a" + browserBOM + "b", "https://example.com/a%EF%BB%BFb"},
		{"encoded-path", "https://example.com/a%EF%BB%BF", "https://example.com/a%EF%BB%BF"},
		{"encoded-query", "https://example.com/?q=%EF%BB%BF", "https://example.com/?q=%EF%BB%BF"},
		{"query-tail", "https://example.com/?q=" + browserBOM, "https://example.com/?q="},
		{"space-before-query-tail", "https://example.com/?q=kept " + browserBOM, "https://example.com/?q=kept"},
		{"multiple-query-tail", "https://example.com/?q=kept" + browserBOM + " " + browserBOM, "https://example.com/?q=kept"},
		{"fragment-tail", "https://example.com/#kept" + browserBOM, "https://example.com/#kept"},
		{"port-and-query-tail", "https://example.com:00443/?q=" + browserBOM, "https://example.com/?q="},
		{"long-trimmed-boundary", strings.Repeat(browserBOM, 6000) + "https://example.com/", "https://example.com/"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, failure := browserPanelAddress(tc.input)
			if failure != "" || got != tc.want {
				t.Fatalf("address = %q, %q; want %q", got, failure, tc.want)
			}
			if again, failure := browserPanelAddress(got); failure != "" || again != got {
				t.Fatalf("canonical address changed on reparse: %q, %q", again, failure)
			}
		})
	}
}

func TestBrowserBOMRefusesEmptyAndPreservesAddressPolicy(t *testing.T) {
	for _, tc := range []struct {
		name, input string
		want        browserAddressFailure
	}{
		{"bom-only", browserBOM, browserFailureEmpty},
		{"mixed-empty", " " + browserBOM + " \t" + browserBOM, browserFailureEmpty},
		{"credentials", browserBOM + "https://user:pass@example.com/" + browserBOM, browserFailureCredentials},
		{"file", browserBOM + "file:///C:/notes.md" + browserBOM, browserFailureProtocol},
		{"ftp", browserBOM + "ftp://example.com/file" + browserBOM, browserFailureProtocol},
		{"range", browserBOM + "https://example.com:65536/" + browserBOM, browserFailureInvalid},
		{"javascript", browserBOM + "javascript:alert(1)" + browserBOM, browserFailureProtocol},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if target, failure := browserPanelAddress(tc.input); target != "" || failure != tc.want {
				t.Fatalf("address = %q, %q; want refusal %q", target, failure, tc.want)
			}
		})
	}
}

// alpha.2 url.ts:32 delegates interior query bytes to WHATWG URL encoding.
// U+FEFF remains data here and is serialized as UTF-8 percent escapes.
func TestBrowserAddressSerializationInteriorQueryBOM(t *testing.T) {
	for _, tc := range []struct{ name, input, want string }{
		{"interior", "https://example.com/?q=a" + browserBOM + "b", "https://example.com/?q=a%EF%BB%BFb"},
		{"before-fragment", "https://example.com/?q=" + browserBOM + "#kept", "https://example.com/?q=%EF%BB%BF#kept"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got, failure := browserPanelAddress(tc.input); failure != "" || got != tc.want {
				t.Fatalf("interior query BOM = %q, %q; want official href %q", got, failure, tc.want)
			}
		})
	}
}

func TestBrowserAddressSerializationLegacyBOMQuerySnapshotRestoresWithoutNavigation(t *testing.T) {
	for _, tc := range []struct{ name, old, want string }{
		{"query-tail", "https://example.com/?q=" + browserBOM, "https://example.com/?q="},
		{"space-before-tail", "https://example.com/?q=kept " + browserBOM, "https://example.com/?q=kept"},
		{"multiple-tail", "https://example.com/?q=kept" + browserBOM + " " + browserBOM, "https://example.com/?q=kept"},
		{"default-port-and-tail", "https://example.com:00443/?q=" + browserBOM, "https://example.com/?q="},
		{"ipv6-port-and-tail", "http://[::1]:00080/?q=kept" + browserBOM, "http://[::1]/?q=kept"},
		{"interior-canonical", "https://example.com/?q=a" + browserBOM + "b", "https://example.com/?q=a%EF%BB%BFb"},
		{"encoded-unchanged", "https://example.com/?q=%EF%BB%BF", "https://example.com/?q=%EF%BB%BF"},
		{"fragment-canonical", "https://example.com/?q=" + browserBOM + "#kept", "https://example.com/?q=%EF%BB%BF#kept"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, owner, id, path, before := browserPortLegacySnapshot(t, tc.old)
			restored := &rightbarPanelState{project: owner.project, session: owner.session}
			if !a.restoreRightbarPanel(restored) {
				t.Fatalf("legacy BOM checkpoint blocked layout restore: %s", a.storageError)
			}
			if !reflect.DeepEqual(restored.dock.Layout(), owner.dock.Layout()) || restored.minter.Used() != owner.minter.Used() || restored.persistence.blocked {
				t.Fatal("BOM migration changed the layout, ID allocation or blocked persistence")
			}
			tab := restored.record(string(id))
			if tab == nil || tab.browser.restoreURL != tc.want || tab.browser.restoreTitle != "Kept document title" || tab.browser.page != nil || tab.browser.view != nil {
				t.Fatalf("legacy BOM checkpoint did not retain the expected URL/title without navigation: want URL %q", tc.want)
			}
			unchanged, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(unchanged, before) {
				t.Fatalf("BOM restoration rewrote the original file: %v", err)
			}
			restored.dock.SetMode(dockkit.ModeFullscreen)
			a.persistRightbarPanel(restored)
			if a.storageError != "" {
				t.Fatal(a.storageError)
			}
			after, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var saved rightbarSavedPanel
			if err := decodeRightbarSnapshot(after, &saved); err != nil || saved.Browser[id].URL != tc.want || saved.Browser[id].Title != "Kept document title" {
				t.Fatalf("committed snapshot lost canonical BOM URL or original title: %v", err)
			}
		})
	}
}

func TestBrowserBOMLegacySnapshotRejectsUnrelatedChanges(t *testing.T) {
	for _, tc := range []struct{ name, input string }{
		{"host-case", "https://EXAMPLE.com/?q=" + browserBOM},
		{"missing-root", "https://example.com?q=" + browserBOM},
		{"leading-bom", browserBOM + "https://example.com/?q=1" + browserBOM},
		{"leading-space", " https://example.com/?q=1" + browserBOM},
		{"trailing-space", "https://example.com/?q=1" + browserBOM + " "},
		{"credentials", "https://user:pass@example.com/?q=" + browserBOM},
		{"range", "https://example.com:65536/?q=" + browserBOM},
		{"file", "file:///C:/notes.md?q=" + browserBOM},
		{"raw-path-bom", "https://example.com/a" + browserBOM},
		{"raw-fragment-bom", "https://example.com/?q=kept#title" + browserBOM},
		{"scheme-case", "HTTPS://example.com/?q=" + browserBOM},
		{"bare-host", "example.com/?q=" + browserBOM},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, owner, _, path, before := browserPortLegacySnapshot(t, tc.input)
			restored := &rightbarPanelState{project: owner.project, session: owner.session}
			if a.restoreRightbarPanel(restored) || !restored.persistence.blocked || a.storageError == "" {
				t.Fatalf("unrelated checkpoint change was accepted: %q", tc.input)
			}
			a.persistRightbarPanel(restored)
			after, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(after, before) {
				t.Fatalf("rejected BOM checkpoint rewrote the file: %v", err)
			}
		})
	}
}

func TestBrowserBOMNewInputCheckpointRoundTrip(t *testing.T) {
	target, failure := browserPanelAddress(browserBOM + "https://example.com/a%EF%BB%BF?q=kept" + browserBOM)
	const want = "https://example.com/a%EF%BB%BF?q=kept"
	if failure != "" || target != want {
		t.Fatalf("new BOM input = %q, %q; want %q", target, failure, want)
	}
	dir := t.TempDir()
	a := rightbarPersistenceDesktop(t, dir)
	owner := rightbarPersistencePanel(filepath.Join(dir, "project"), "browser-bom-new-input")
	id := rightbarPersistenceAdd(t, owner, dockkit.FirstDockPaneID(owner.dock.Layout()), "browser", "", "sidebar://browser")
	owner.record(string(id)).browser.restoreURL = target
	owner.record(string(id)).browser.restoreTitle = "New BOM input title"
	a.persistRightbarPanel(owner)
	if a.storageError != "" {
		t.Fatal(a.storageError)
	}
	path := a.rightbarPersistencePath(owner)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	restored := &rightbarPanelState{project: owner.project, session: owner.session}
	if !a.restoreRightbarPanel(restored) {
		t.Fatal(a.storageError)
	}
	tab := restored.record(string(id))
	if tab == nil || tab.browser.restoreURL != want || tab.browser.restoreTitle != "New BOM input title" || tab.browser.page != nil || tab.browser.view != nil {
		t.Fatal("new canonical BOM checkpoint did not round trip without navigation")
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(after, before) {
		t.Fatalf("canonical checkpoint restoration changed the file: %v", err)
	}
}

func browserBOMScreenshot(t *testing.T, view *ui.Tester, name string) {
	t.Helper()
	_, source, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate browser BOM evidence root")
	}
	path := filepath.Join(filepath.Dir(source), "..", "..", ".research", "evidence", "parity46", "browser", name)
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

// Native input and Go controls run through ui.Tester; the page records LoadURL.
// No native window or WebView2 instance is launched by these checks.
func TestBrowserBOMHeadlessInputAndPolicy(t *testing.T) {
	a := rightbarFixture(t)
	tab := browserRefreshTab(t, a)
	a.rightbarPanelOwner().selectTab(tab.id)
	page := &browserHostTestPage{}
	tab.browser.page = page
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Children(func() { browserPanelBody(a, c) })
	}, 1100, 300)
	view.SetLocale("zh-CN")
	view.Frame()
	submit := func(input string) {
		t.Helper()
		if err := view.Click("输入 HTTP(S) 地址"); err != nil {
			t.Fatal(err)
		}
		view.Key(ui.Cmd, ui.KeyA)
		view.Type(input)
		view.Frame()
		if err := view.Click("前往"); err != nil {
			t.Fatal(err)
		}
		view.Frame()
	}
	submit(browserBOM + "https://EXAMPLE.com:00443/a%EF%BB%BF?q=kept" + browserBOM + " \t" + browserBOM)
	const want = "https://example.com/a%EF%BB%BF?q=kept"
	if len(page.loads) != 1 || page.URL() != want || tab.browser.address != want || tab.browser.restoreURL != want {
		browserBOMScreenshot(t, view, "red-bom-native-input.png")
		t.Fatalf("Go did not dispatch canonical BOM input: loads=%v address=%q checkpoint=%q", page.loads, tab.browser.address, tab.browser.restoreURL)
	}
	browserBOMScreenshot(t, view, "01-bom-native-address.png")
	for _, tc := range []struct{ input, message string }{
		{browserBOM + "https://user:pass@example.com/" + browserBOM, "地址不能包含用户名或密码。"},
		{browserBOM + "file:///C:/notes.md" + browserBOM, "只支持 HTTP 和 HTTPS 地址；本地文件请使用文档预览。"},
		{browserBOM + "https://example.com:65536/" + browserBOM, "这个地址无效或过长。"},
	} {
		submit(tc.input)
		if len(page.loads) != 1 || tab.browser.target != want || tab.browser.restoreURL != want || !view.HasText(tc.message) {
			t.Fatalf("BOM policy refusal navigated or lost localized notice: loads=%v target=%q checkpoint=%q texts=%v", page.loads, tab.browser.target, tab.browser.restoreURL, view.Texts())
		}
	}
	browserBOMScreenshot(t, view, "02-bom-policy-refused.png")
}

func TestBrowserBOMHeadlessEmptyInputNeverCreatesGuest(t *testing.T) {
	for _, tc := range []struct{ locale, address, goLabel, empty, image string }{
		{"zh-CN", "输入 HTTP(S) 地址", "前往", "请输入地址。", "03-bom-empty-zh.png"},
		{"en-US", "Enter an HTTP(S) address", "Go", "Enter an address.", "04-bom-empty-en.png"},
	} {
		t.Run(tc.locale, func(t *testing.T) {
			a := rightbarFixture(t)
			tab := browserRefreshTab(t, a)
			a.rightbarPanelOwner().selectTab(tab.id)
			created := 0
			tab.browser.newPage = func(*desktop, string) (*mygo.WebView, browserPage, error) {
				created++
				return nil, &browserHostTestPage{}, nil
			}
			t.Cleanup(tab.browser.dispose)
			view := ui.NewTester(func(c *ui.Context) {
				c.SetTheme(workbenchTheme)
				ui.Column(c).Fill().Children(func() { browserPanelBody(a, c) })
			}, 1100, 300)
			view.SetLocale(tc.locale)
			view.Frame()
			if err := view.Click(tc.address); err != nil {
				t.Fatal(err)
			}
			view.Type(" " + browserBOM + " \t" + browserBOM)
			view.Frame()
			if err := view.Click(tc.goLabel); err != nil {
				t.Fatal(err)
			}
			view.Frame()
			if created != 0 || tab.browser.page != nil || tab.browser.target != "" || tab.browser.restoreURL != "" || !view.HasText(tc.empty) {
				browserBOMScreenshot(t, view, "red-"+tc.image)
				t.Fatalf("empty BOM input navigated or lost localized empty notice: created=%d target=%q texts=%v", created, tab.browser.target, view.Texts())
			}
			browserBOMScreenshot(t, view, tc.image)
		})
	}
}

func TestBrowserBOMLegacySnapshotHeadlessExplicitRestore(t *testing.T) {
	a, owner, id, _, _ := browserPortLegacySnapshot(t, "https://example.com/notes?q=kept "+browserBOM)
	restored := &rightbarPanelState{project: owner.project, session: owner.session}
	if !a.restoreRightbarPanel(restored) {
		t.Fatalf("legacy BOM checkpoint blocked layout restore: %s", a.storageError)
	}
	a.project.Path, a.sessionID = restored.project, restored.session
	a.rightbar.sessions = map[string]*rightbarPanelState{restored.project + "\x00" + restored.session: restored}
	if !restored.selectTab(string(id)) {
		t.Fatal("could not select restored BOM browser")
	}
	state := &restored.record(string(id)).browser
	const want = "https://example.com/notes?q=kept"
	created, initialURL := 0, ""
	state.newPage = func(_ *desktop, target string) (*mygo.WebView, browserPage, error) {
		created++
		initialURL = target
		return nil, &browserHostTestPage{loads: []string{target}}, nil
	}
	t.Cleanup(state.dispose)
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Children(func() { browserPanelBody(a, c) })
	}, 1100, 300)
	view.SetLocale("zh-CN")
	view.Frame()
	if created != 0 || state.page != nil || !view.HasText("Kept document title") || !view.HasText(want) || state.address != want {
		browserBOMScreenshot(t, view, "red-legacy-bom-checkpoint.png")
		t.Fatalf("restored BOM card navigated or retained its old suffix: created=%d address=%q texts=%v", created, state.address, view.Texts())
	}
	browserBOMScreenshot(t, view, "05-legacy-bom-checkpoint.png")
	if err := view.Click("恢复页面"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if created != 1 || initialURL != want || state.page == nil || state.target != want {
		t.Fatalf("BOM Restore did not create exactly one guest at canonical URL: created=%d initial=%q target=%q", created, initialURL, state.target)
	}
	browserBOMScreenshot(t, view, "06-explicit-bom-restore.png")
}
