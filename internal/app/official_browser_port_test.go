package app

import (
	"bytes"
	"encoding/json"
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

// alpha.2 url.ts:32-42 returns WHATWG URL.href or an invalid-address refusal.
// These cases cover HTTP(S) port handling, not the rest of the WHATWG parser.
func TestBrowserPortCanonicalization(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{"https://EXAMPLE.com:443/a", "https://example.com/a"},
		{"http://example.com:80/", "http://example.com/"},
		{"https://example.com:00443/", "https://example.com/"},
		{"http://example.com:00080/", "http://example.com/"},
		{"http://example.com:00081/", "http://example.com:81/"},
		{"http://example.com:443/", "http://example.com:443/"},
		{"https://example.com:80/", "https://example.com:80/"},
		{"example.com:00443", "https://example.com/"},
		{"http://example.com:/", "http://example.com/"},
		{"https://example.com:/", "https://example.com/"},
		{"http://[::1]:00080/", "http://[::1]/"},
		{"https://[2001:DB8::1]:00443/a", "https://[2001:db8::1]/a"},
		{"https://[::1]:/", "https://[::1]/"},
		{"https://[::1]:00081/", "https://[::1]:81/"},
		{"https://example.com:0/", "https://example.com:0/"},
		{"https://example.com:00000/", "https://example.com:0/"},
		{"https://example.com:65535/", "https://example.com:65535/"},
		{"http://[::1]:65535/", "http://[::1]:65535/"},
		{"https://example.com:00000000000000000000000000443/", "https://example.com/"},
		{"https://example.com:443/a//b%2fc?port=00443&next=http://user:pass@other:080/#Port:443", "https://example.com/a//b%2fc?port=00443&next=http://user:pass@other:080/#Port:443"},
	} {
		t.Run(tc.input, func(t *testing.T) {
			got, failure := browserPanelAddress(tc.input)
			if failure != "" || got != tc.want {
				t.Fatalf("address %q = %q, %q; want %q", tc.input, got, failure, tc.want)
			}
			if again, failure := browserPanelAddress(got); failure != "" || again != got {
				t.Fatalf("canonical address changed on reparse: %q, %q", again, failure)
			}
		})
	}
}

func TestBrowserPortRejectsOutOfRangeAndPreservesAddressPolicy(t *testing.T) {
	for _, tc := range []struct {
		input string
		want  browserAddressFailure
	}{
		{"https://example.com:65536/", browserFailureInvalid},
		{"http://[::1]:65536/", browserFailureInvalid},
		{"https://example.com:999999999999999999999999999999/", browserFailureInvalid},
		{"https://example.com:-1/", browserFailureInvalid},
		{"https://example.com:port/", browserFailureInvalid},
		{"https://user:pass@example.com:443/", browserFailureCredentials},
		{"https://user:pass@example.com:65536/", browserFailureInvalid},
		{"file:///C:/notes.md", browserFailureProtocol},
		{"ftp://example.com:80/", browserFailureProtocol},
	} {
		t.Run(tc.input, func(t *testing.T) {
			if target, failure := browserPanelAddress(tc.input); target != "" || failure != tc.want {
				t.Fatalf("address %q = %q, %q; want refusal %q", tc.input, target, failure, tc.want)
			}
		})
	}
}

func browserPortScreenshot(t *testing.T, view *ui.Tester, name string) {
	t.Helper()
	_, source, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate browser port evidence root")
	}
	path := filepath.Join(filepath.Dir(source), "..", "..", ".research", "evidence", "parity44", "browser-port", name)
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

// ui.Tester drives the real native UI controls; only the guest is substituted.
// This proves dispatch and visible refusal, not a WebView2 navigation round trip.
func TestBrowserPortHeadlessCanonicalAddress(t *testing.T) {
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
	if err := view.Click("输入 HTTP(S) 地址"); err != nil {
		t.Fatal(err)
	}
	view.Type("https://EXAMPLE.com:00443/a%2fb?next=http://other:080/#Port:443")
	view.Frame()
	if err := view.Click("前往"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	const want = "https://example.com/a%2fb?next=http://other:080/#Port:443"
	if len(page.loads) != 1 || page.URL() != want || tab.browser.address != want || tab.browser.restoreURL != want {
		browserPortScreenshot(t, view, "red-default-port-address.png")
		t.Fatalf("Go did not dispatch and retain canonical href: loads=%v address=%q checkpoint=%q", page.loads, tab.browser.address, tab.browser.restoreURL)
	}
	browserPortScreenshot(t, view, "01-default-port-address.png")
}

func TestBrowserPortHeadlessInvalidInputNeverNavigates(t *testing.T) {
	for _, tc := range []struct{ locale, address, goLabel, failure, image string }{
		{"zh-CN", "输入 HTTP(S) 地址", "前往", "这个地址无效或过长。", "02-invalid-port-zh.png"},
		{"en-US", "Enter an HTTP(S) address", "Go", "That address is invalid or too long.", "03-invalid-port-en.png"},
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
			view := ui.NewTester(func(c *ui.Context) {
				c.SetTheme(workbenchTheme)
				ui.Column(c).Fill().Children(func() { browserPanelBody(a, c) })
			}, 1100, 300)
			view.SetLocale(tc.locale)
			view.Frame()
			typeAndGo := func(input string) {
				t.Helper()
				if err := view.Click(tc.address); err != nil {
					t.Fatal(err)
				}
				view.Key(ui.Cmd, ui.KeyA)
				view.Type(input)
				view.Frame()
				if err := view.Click(tc.goLabel); err != nil {
					t.Fatal(err)
				}
				view.Frame()
			}
			typeAndGo("https://example.com:65536/")
			if created != 0 || tab.browser.page != nil || tab.browser.target != "" || tab.browser.restoreURL != "" || !view.HasText(tc.failure) {
				browserPortScreenshot(t, view, "red-"+tc.image)
				t.Fatalf("invalid port created a guest or omitted localized refusal: created=%d target=%q checkpoint=%q texts=%v", created, tab.browser.target, tab.browser.restoreURL, view.Texts())
			}
			browserPortScreenshot(t, view, tc.image)

			page := &browserHostTestPage{}
			tab.browser.page = page
			tab.browser.target, tab.browser.restoreURL = "https://retained.example/", "https://retained.example/"
			tab.browser.restoreTitle = "Retained title"
			for _, input := range []string{"http://[::1]:65536/", "https://example.com:" + strings.Repeat("9", 30) + "/"} {
				typeAndGo(input)
				if created != 0 || len(page.loads) != 0 || tab.browser.target != "https://retained.example/" || tab.browser.restoreURL != "https://retained.example/" || tab.browser.restoreTitle != "Retained title" || !view.HasText(tc.failure) {
					t.Fatalf("invalid port navigated or replaced the checkpoint: input=%q loads=%v target=%q checkpoint=%q title=%q texts=%v", input, page.loads, tab.browser.target, tab.browser.restoreURL, tab.browser.restoreTitle, view.Texts())
				}
			}
		})
	}
}

func browserPortLegacySnapshot(t *testing.T, rawURL string) (*desktop, *rightbarPanelState, dockkit.TabID, string, []byte) {
	t.Helper()
	dir := t.TempDir()
	a := rightbarPersistenceDesktop(t, dir)
	owner := rightbarPersistencePanel(filepath.Join(dir, "project"), "browser-port-migration")
	first := dockkit.FirstDockPaneID(owner.dock.Layout())
	second, err := owner.dock.SplitPane(first, dockkit.AxisRow, dockkit.DirectionAfter)
	if err != nil {
		t.Fatal(err)
	}
	rightbarPersistenceAdd(t, owner, second, "text", filepath.Join(owner.project, "notes.md"), filepath.Join(owner.project, "notes.md"))
	id := rightbarPersistenceAdd(t, owner, first, "browser", "", "sidebar://browser")
	if err := owner.dock.FocusTab(id); err != nil {
		t.Fatal(err)
	}
	owner.dock.SetExpanded(true)
	saved, err := snapshotRightbarPanel(owner)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate an already-written checkpoint independently of the current writer.
	saved.Browser[id] = rightbarBrowserCheckpoint{URL: rawURL, Title: "Kept document title"}
	data, err := json.Marshal(saved)
	if err != nil {
		t.Fatal(err)
	}
	path := a.rightbarPersistencePath(owner)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return a, owner, id, path, data
}

func TestBrowserPortLegacySnapshotRestoresWithoutNavigation(t *testing.T) {
	for _, tc := range []struct{ old, want string }{
		{"https://example.com:443/a?port=443#x", "https://example.com/a?port=443#x"},
		{"http://example.com:00080/", "http://example.com/"},
		{"http://[::1]:00081/", "http://[::1]:81/"},
		{"https://[::1]:/", "https://[::1]/"},
		{"https://example.com:00000/", "https://example.com:0/"},
		{"https://example.com:065535/", "https://example.com:65535/"},
	} {
		t.Run(tc.old, func(t *testing.T) {
			a, owner, id, path, before := browserPortLegacySnapshot(t, tc.old)
			restored := &rightbarPanelState{project: owner.project, session: owner.session}
			if !a.restoreRightbarPanel(restored) {
				t.Fatalf("legacy checkpoint blocked layout restore: %s", a.storageError)
			}
			if !reflect.DeepEqual(restored.dock.Layout(), owner.dock.Layout()) || restored.minter.Used() != owner.minter.Used() || restored.persistence.blocked {
				t.Fatal("migration changed the layout, ID allocation or blocked persistence")
			}
			tab := restored.record(string(id))
			if tab == nil || tab.browser.restoreURL != tc.want || tab.browser.restoreTitle != "Kept document title" || tab.browser.page != nil || tab.browser.view != nil {
				t.Fatalf("legacy URL/title pair did not migrate without navigation: %+v", tab)
			}
			unchanged, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(unchanged, before) {
				t.Fatalf("restoration rewrote the existing file: %v", err)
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
				t.Fatalf("committed snapshot did not retain canonical URL and old title: %v, %+v", err, saved.Browser[id])
			}
		})
	}
}

func TestBrowserPortLegacySnapshotRejectsUnsafeOrUnrelatedChanges(t *testing.T) {
	for _, input := range []string{
		"https://example.com:65536/",
		"https://user:pass@example.com:443/",
		"file:///C:/notes.md",
		"https://EXAMPLE.com:443/",
		"https://example.com:443",
		" https://example.com:443/ ",
	} {
		t.Run(input, func(t *testing.T) {
			a, owner, _, path, before := browserPortLegacySnapshot(t, input)
			restored := &rightbarPanelState{project: owner.project, session: owner.session}
			if a.restoreRightbarPanel(restored) || !restored.persistence.blocked || a.storageError == "" {
				t.Fatalf("unsafe or unrelated checkpoint migration was accepted: %q", input)
			}
			a.persistRightbarPanel(restored)
			after, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(after, before) {
				t.Fatalf("rejected snapshot was rewritten: %v", err)
			}
		})
	}
}

func TestBrowserPortLegacySnapshotHeadlessExplicitRestore(t *testing.T) {
	a, owner, id, _, _ := browserPortLegacySnapshot(t, "https://example.com:00443/notes?port=443#kept")
	restored := &rightbarPanelState{project: owner.project, session: owner.session}
	if !a.restoreRightbarPanel(restored) {
		t.Fatal(a.storageError)
	}
	a.project.Path, a.sessionID = restored.project, restored.session
	a.rightbar.sessions = map[string]*rightbarPanelState{restored.project + "\x00" + restored.session: restored}
	if !restored.selectTab(string(id)) {
		t.Fatal("could not select restored browser")
	}
	state := &restored.record(string(id)).browser
	const want = "https://example.com/notes?port=443#kept"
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
		browserPortScreenshot(t, view, "red-legacy-checkpoint.png")
		t.Fatalf("restored card navigated or retained the legacy port: created=%d address=%q texts=%v", created, state.address, view.Texts())
	}
	browserPortScreenshot(t, view, "04-legacy-checkpoint.png")
	if err := view.Click("恢复页面"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if created != 1 || initialURL != want || state.page == nil || state.target != want {
		t.Fatalf("explicit Restore did not create exactly one guest at canonical URL: created=%d initial=%q target=%q", created, initialURL, state.target)
	}
	browserPortScreenshot(t, view, "05-explicit-restore.png")
}
