package app

import (
	"bytes"
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"dsh-mygo/internal/features/rightbar/dockkit"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// Alpha.2 url.ts:29-32 delegates HTTP(S) separators and dot segments to WHATWG
// URL. Exact expected hrefs are retained in parity51's direct TypeScript oracle.
func TestBrowserAddressPathCanonical(t *testing.T) {
	for _, tc := range []struct{ name, input, want string }{
		{"authority-backslash", `https://Example.COM\a\b`, "https://example.com/a/b"},
		{"bare-host-backslash", `Example.COM\a\b`, "https://example.com/a/b"},
		{"leading-bare-backslashes", `\\Example.COM\a`, "https://example.com/a"},
		{"mixed-separators", `http:/\Example.COM:00080\a/b\c`, "http://example.com/a/b/c"},
		{"literal-dot", "https://example.com/a/./b/../c", "https://example.com/a/c"},
		{"encoded-dot", "https://example.com/a/%2e/b/%2E%2e/c", "https://example.com/a/c"},
		{"mixed-encoded-dot", "https://example.com/a/.%2E/b/%2e./c", "https://example.com/c"},
		{"root-parent", "https://example.com/../../a", "https://example.com/a"},
		{"trailing-dot", "https://example.com/a/.", "https://example.com/a/"},
		{"trailing-parent", "https://example.com/a/b/..", "https://example.com/a/"},
		{"trailing-encoded-single", "https://example.com/a/%2E", "https://example.com/a/"},
		{"trailing-encoded-parent", "https://example.com/a/b/.%2e", "https://example.com/a/"},
		{"repeated-slash", "https://example.com/a//b/../c/", "https://example.com/a//c/"},
		{"repeated-root-slash", "https://example.com//a/../", "https://example.com//"},
		{"double-dot-with-empty", "https://example.com/a//../b", "https://example.com/a/b"},
		{"escaped-separator", "https://example.com/a%2fb/../c%2Fd", "https://example.com/c%2Fd"},
		{"ordinary-percent-control", "https://example.com/a%2eb/.dot/.../%252e/%2f/%5c", "https://example.com/a%2eb/.dot/.../%252e/%2f/%5c"},
		{"query-fragment-dots", "https://example.com/a/../b?q=/../%2e/%2f#/.%2e/%2F", "https://example.com/b?q=/../%2e/%2f#/.%2e/%2F"},
		{"suffix-preservation", `https://example.com/a\b/../c?path=\keep/%2e#frag%5ckeep/../%2e`, `https://example.com/a/c?path=\keep/%2e#frag%5ckeep/../%2e`},
		{"combined-preserved-fragment", `https://Example.COM\a//%2e\b/..\c%2fd/?q=\keep#%5cfrag`, `https://example.com/a//c%2fd/?q=\keep#%5cfrag`},
		{"empty-path-control", "https://example.com", "https://example.com/"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			target, failure := browserPanelAddress(tc.input)
			if failure != "" || target != tc.want {
				t.Fatalf("address %q = %q, %q; want official href %q", tc.input, target, failure, tc.want)
			}
			if again, failure := browserPanelAddress(target); failure != "" || again != target {
				t.Fatalf("canonical address changed on reparse: %q, %q", again, failure)
			}
		})
	}
}

// Only the external guest is replaced; typing and Go use the production panel.
func TestBrowserAddressPathHeadlessNavigation(t *testing.T) {
	for _, tc := range []struct{ name, input, want string }{
		{"host-and-path", `https://Example.COM\a\b`, "https://example.com/a/b"},
		{"bare-host", `Example.COM\a\b`, "https://example.com/a/b"},
		{"encoded-dot", "https://example.com/a/%2e/b/%2E%2e/c", "https://example.com/a/c"},
		{"preserved-suffix", `https://Example.COM\a//%2e\b/..\c%2fd/?q=\keep#%5cfrag`, `https://example.com/a//c%2fd/?q=\keep#%5cfrag`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := rightbarFixture(t)
			tab := browserRefreshTab(t, a)
			a.rightbarPanelOwner().selectTab(tab.id)
			page := &browserHostTestPage{}
			tab.browser.page = page
			tab.browser.target, tab.browser.restoreURL, tab.browser.restoreTitle = "https://retained.example/document", "https://retained.example/document", "Retained title"
			view := browserAddressPathTester51(a)
			browserNoticeParityFillAddress(t, view, tc.input)
			browserAddressPathImage51(t, view, "before-go")
			if err := view.Click("前往"); err != nil {
				t.Fatal(err)
			}
			view.Frame()
			browserAddressPathImage51(t, view, "after-go")
			state := &tab.browser
			if len(page.loads) != 1 || page.URL() != tc.want || state.target != tc.want || state.address != tc.want || state.restoreURL != tc.want || state.restoreTitle != "example.com" || state.notice.address != "" {
				t.Fatalf("Go did not navigate and checkpoint the canonical href: loads=%v address=%q target=%q checkpoint=%q title=%q notice=%+v", page.loads, state.address, state.target, state.restoreURL, state.restoreTitle, state.notice)
			}
		})
	}
}

func TestBrowserAddressPathRefusalsKeepCheckpointAndDraft(t *testing.T) {
	for _, tc := range []struct{ name, input, refusal string }{
		{"credentials", `https://user:secret@example.com\a\..\b`, "地址不能包含用户名或密码。"},
		{"protocol", "ftp://example.com/a/../b", "只支持 HTTP 和 HTTPS 地址；本地文件请使用文档预览。"},
		{"port", "https://example.com:65536/a/../b", "这个地址无效或过长。"},
		{"length", "https://example.com/a/../" + strings.Repeat("x", 16384), "这个地址无效或过长。"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const retained = "https://retained.example/document"
			a := rightbarFixture(t)
			tab := browserRefreshTab(t, a)
			a.rightbarPanelOwner().selectTab(tab.id)
			page := &browserHostTestPage{}
			tab.browser.page = page
			tab.browser.target, tab.browser.restoreURL, tab.browser.restoreTitle = retained, retained, "Retained title"
			view := browserAddressPathTester51(a)
			browserNoticeParityFillAddress(t, view, tc.input)
			if err := view.Click("前往"); err != nil {
				t.Fatal(err)
			}
			view.Frame()
			browserAddressPathImage51(t, view, "refused-go")
			field, exists := view.AccessByRole(ui.RoleTextField, "输入 HTTP(S) 地址")
			if len(page.loads) != 0 || tab.browser.target != retained || tab.browser.restoreURL != retained || tab.browser.restoreTitle != "Retained title" || !view.HasText(tc.refusal) || !exists || field.Value != tc.input {
				t.Fatalf("refused Go navigated, replaced checkpoint, or changed its draft: loads=%v target=%q checkpoint=%q title=%q refusal=%v field=%+v", page.loads, tab.browser.target, tab.browser.restoreURL, tab.browser.restoreTitle, view.HasText(tc.refusal), field)
			}
		})
	}
}

// Older writers admitted dot paths. Migration only adopts their canonical path;
// it keeps the layout and old title, and never creates a browser guest on load.
func TestBrowserAddressPathLegacyCheckpointMigration(t *testing.T) {
	for _, tc := range []struct{ name, old, want string }{
		{"literal", "https://example.com/a/./b/../c", "https://example.com/a/c"},
		{"encoded", "https://example.com/a/%2e/b/%2E%2e/c", "https://example.com/a/c"},
		{"port-combination", "https://example.com:00443/a/%2e/b/../c?port=443#kept", "https://example.com/a/c?port=443#kept"},
		{"bom-combination", "https://example.com/a/../b?q=kept\ufeff", "https://example.com/b?q=kept"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, owner, id, path, before := browserPortLegacySnapshot(t, tc.old)
			restored := &rightbarPanelState{project: owner.project, session: owner.session}
			if !a.restoreRightbarPanel(restored) {
				t.Fatalf("an old valid dot-path checkpoint blocked layout restore: %s", a.storageError)
			}
			if !reflect.DeepEqual(restored.dock.Layout(), owner.dock.Layout()) || restored.minter.Used() != owner.minter.Used() || restored.persistence.blocked {
				t.Fatal("path migration changed the layout or ID allocation")
			}
			tab := restored.record(string(id))
			if tab == nil || tab.browser.restoreURL != tc.want || tab.browser.restoreTitle != "Kept document title" || tab.browser.page != nil || tab.browser.view != nil {
				t.Fatalf("legacy checkpoint lost the canonical path, title or no-navigation behavior: %+v", tab)
			}
			unchanged, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(unchanged, before) {
				t.Fatalf("restore rewrote the existing snapshot: %v", err)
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
				t.Fatalf("next persistence did not retain the canonical checkpoint and old title: %v %+v", err, saved.Browser[id])
			}
		})
	}
}

func TestBrowserAddressPathLegacyCheckpointExplicitRestore(t *testing.T) {
	a, owner, id, _, _ := browserPortLegacySnapshot(t, "https://example.com/a/%2e/b/%2E%2e/c")
	restored := &rightbarPanelState{project: owner.project, session: owner.session}
	if !a.restoreRightbarPanel(restored) {
		t.Fatal(a.storageError)
	}
	a.project.Path, a.sessionID = restored.project, restored.session
	a.rightbar.sessions = map[string]*rightbarPanelState{restored.project + "\x00" + restored.session: restored}
	if !restored.selectTab(string(id)) {
		t.Fatal("cannot select restored browser")
	}
	state := &restored.record(string(id)).browser
	const want = "https://example.com/a/c"
	created, initialURL := 0, ""
	state.newPage = func(_ *desktop, target string) (*mygo.WebView, browserPage, error) {
		created++
		initialURL = target
		return nil, &browserHostTestPage{loads: []string{target}}, nil
	}
	t.Cleanup(state.dispose)
	view := browserAddressPathTester51(a)
	browserAddressPathImage51(t, view, "restored-card")
	if created != 0 || state.page != nil || state.view != nil || !view.HasText(want) || !view.HasText("Kept document title") || state.address != want {
		t.Fatalf("restoring the card created a guest or lost its URL/title: created=%d address=%q texts=%v", created, state.address, view.Texts())
	}
	if err := view.Click("恢复页面"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	browserAddressPathImage51(t, view, "explicitly-restored")
	if created != 1 || initialURL != want || state.page == nil || state.target != want || state.restoreURL != want {
		t.Fatalf("Restore did not create exactly one guest at the canonical href: created=%d initial=%q target=%q checkpoint=%q", created, initialURL, state.target, state.restoreURL)
	}
}

func TestBrowserAddressPathLegacyCheckpointRejectsUnrelatedChanges(t *testing.T) {
	for _, input := range []string{
		"https://EXAMPLE.com/a/../b",
		"HTTPS://example.com/a/../b",
		" https://example.com/a/../b",
		"example.com/a/../b",
		`https://example.com/a\..\b`,
		"https://user:secret@example.com/a/../b",
		"https://example.com:65536/a/../b",
		"file:///C:/a/../b",
	} {
		t.Run(input, func(t *testing.T) {
			a, owner, _, path, before := browserPortLegacySnapshot(t, input)
			restored := &rightbarPanelState{project: owner.project, session: owner.session}
			if a.restoreRightbarPanel(restored) || !restored.persistence.blocked || a.storageError == "" {
				t.Fatalf("path migration accepted an unrelated checkpoint rewrite: %q", input)
			}
			a.persistRightbarPanel(restored)
			after, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(after, before) {
				t.Fatalf("rejected snapshot was rewritten: %v", err)
			}
		})
	}
}

func browserAddressPathTester51(a *desktop) *ui.Tester {
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Background(c.Theme().Background).Children(func() { browserPanelBody(a, c) })
	}, 1100, 320)
	view.SetLocale("zh-CN")
	view.Frame()
	return view
}

func browserAddressPathImage51(t *testing.T, view *ui.Tester, stage string) {
	t.Helper()
	directory := os.Getenv("DSH_MYGO_BROWSER_ADDRESS_PATH_EVIDENCE")
	if directory == "" {
		directory = filepath.Join(t.ArtifactDir(), "browser-address-path")
	}
	if err := os.MkdirAll(directory, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(directory, strings.ReplaceAll(t.Name(), "/", "-")+"-"+stage+".png")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(png.Encode(file, view.Image()), file.Close()); err != nil {
		t.Fatal(err)
	}
	t.Logf("real native browser path frame: %s", path)
}
