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

// Expected hrefs come from direct imports of pinned alpha.2 url.ts:25-44 in
// parity52/browser/browser-address-serialization-official-oracle.mjs.
func TestBrowserAddressSerializationCanonical(t *testing.T) {
	for _, tc := range []struct{ name, input, want string }{
		{"empty-user", "https://@example.com", "https://example.com/"},
		{"empty-user-password", "https://:@example.com", "https://example.com/"},
		{"bare-empty-user", "@example.com", "https://example.com/"},
		{"empty-user-http-port", "http://:@Example.COM:00080/notes?q=1#kept", "http://example.com/notes?q=1#kept"},
		{"query-space-unicode", "https://example.com/?q=a b中文😀", "https://example.com/?q=a%20b%E4%B8%AD%E6%96%87%F0%9F%98%80"},
		{"query-quotes", "https://example.com/?q='\"<>`{}|^\\", "https://example.com/?q=%27%22%3C%3E`{}|^\\"},
		{"query-percent-and-order", "https://example.com/?q=%zz%2f%2F%25+&x=1&x=2", "https://example.com/?q=%zz%2f%2F%25+&x=1&x=2"},
		{"query-controls", "https://example.com/?q=a\x00b\x01c\x1fd\x7fe", "https://example.com/?q=a%00b%01c%1Fd%7Fe"},
		{"query-tabs-newlines", "https://example.com/?q=a\tb\nc\rd", "https://example.com/?q=abcd"},
		{"encoded-query-controls", "https://example.com/?q=%09%0A%0d%00%7f", "https://example.com/?q=%09%0A%0d%00%7f"},
		{"query-question", "https://example.com/?a=1?b=2", "https://example.com/?a=1?b=2"},
		{"fragment-backslash", `https://example.com/#frag\keep`, `https://example.com/#frag\keep`},
		{"fragment-quotes", "https://example.com/#a b'\"<>`{}|^\\", "https://example.com/#a%20b'%22%3C%3E%60{}|^\\"},
		{"fragment-percent", "https://example.com/#%zz%2f%2F%25+", "https://example.com/#%zz%2f%2F%25+"},
		{"fragment-controls", "https://example.com/#a\x00b\x01c\x1fd\x7fe", "https://example.com/#a%00b%01c%1Fd%7Fe"},
		{"fragment-tabs-newlines", "https://example.com/#a\tb\nc\rd", "https://example.com/#abcd"},
		{"fragment-unicode", "https://example.com/#中文😀", "https://example.com/#%E4%B8%AD%E6%96%87%F0%9F%98%80"},
		{"encoded-fragment-controls", "https://example.com/#%09%0A%0d%00%7f", "https://example.com/#%09%0A%0d%00%7f"},
		{"empty-query", "https://example.com/?", "https://example.com/?"},
		{"empty-fragment", "https://example.com/#", "https://example.com/#"},
		{"empty-query-fragment", "https://example.com/?#", "https://example.com/?#"},
		{"fragment-hashes", "https://example.com/#a#b?c", "https://example.com/#a#b?c"},
		{"question-in-fragment", "https://example.com/#?q=a b", "https://example.com/#?q=a%20b"},
		{"combined-empty-user-suffix", "https://:@Example.COM/?q=' a\\b#f\\g%5c", "https://example.com/?q=%27%20a\\b#f\\g%5c"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			target, failure := browserPanelAddress(tc.input)
			if failure != "" || target != tc.want {
				t.Fatalf("address %q = %q, %q; want official href %q", tc.input, target, failure, tc.want)
			}
			if again, failure := browserPanelAddress(target); failure != "" || again != target {
				t.Fatalf("canonical suffix changed on reparse: %q, %q", again, failure)
			}
			if title := browserHostName(target); title != "example.com" {
				t.Fatalf("canonical suffix lost its hostname title: %q", title)
			}
		})
	}
}

func TestBrowserAddressSerializationRefusals(t *testing.T) {
	for _, tc := range []struct {
		name, input string
		failure     browserAddressFailure
	}{
		{"nonempty-user", "https://user@example.com/", browserFailureCredentials},
		{"nonempty-password", "https://:secret@example.com/", browserFailureCredentials},
		{"double-at", "https://@@example.com/", browserFailureCredentials},
		{"double-colon", "https://::@example.com/", browserFailureCredentials},
		{"encoded-user", "https://%00@example.com/", browserFailureCredentials},
		{"password-percent-fragment", "https://:secret@example.com/#%zz", browserFailureCredentials},
		{"empty-user-invalid-port", "https://@example.com:65536/", browserFailureInvalid},
		{"empty-user-no-host", "https://@/", browserFailureInvalid},
		{"empty-user-protocol", "ftp://:@example.com/", browserFailureProtocol},
		{"file-suffix", `file:///C:/notes.md#f\g`, browserFailureProtocol},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if target, failure := browserPanelAddress(tc.input); target != "" || failure != tc.failure {
				t.Fatalf("address %q = %q, %q; want refusal %q", tc.input, target, failure, tc.failure)
			}
		})
	}
}

// The official limit applies to the trimmed input before URL byte encoding.
func TestBrowserAddressSerializationSuffixUTF16Limits(t *testing.T) {
	const prefix = "https://example.com/?q="
	for _, tc := range []struct {
		name, input, want string
		failure           browserAddressFailure
	}{
		{"expanded-query-under-limit", prefix + strings.Repeat("😀", 6000), prefix + strings.Repeat("%F0%9F%98%80", 6000), ""},
		{"nonbmp-query-over-limit", prefix + strings.Repeat("😀", 8192), "", browserFailureInvalid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			target, failure := browserPanelAddress(tc.input)
			if target != tc.want || failure != tc.failure {
				t.Fatalf("suffix UTF-16 limit changed: targetBytes=%d failure=%q; wantBytes=%d failure=%q", len(target), failure, len(tc.want), tc.failure)
			}
		})
	}
}

// The production input, submit controls and persistence run normally. Only the
// external page records LoadURL and initial guest creation; no window is opened.
func TestBrowserAddressSerializationHeadlessNavigationAndRestore(t *testing.T) {
	for _, tc := range []struct {
		name, input, want string
		enter             bool
	}{
		{"empty-user-go", "https://@example.com", "https://example.com/", false},
		{"empty-user-password-enter", "https://:@example.com/notes", "https://example.com/notes", true},
		{"query-special-go", "https://example.com/?q=' a中文", "https://example.com/?q=%27%20a%E4%B8%AD%E6%96%87", false},
		{"raw-fragment-enter", `https://example.com/#frag\keep`, `https://example.com/#frag\keep`, true},
		{"percent-fragment-go", "https://example.com/#%zz%2f%2F%25+", "https://example.com/#%zz%2f%2F%25+", false},
		{"empty-fragment-enter", "https://example.com/?#", "https://example.com/?#", true},
		{"combined-go", "https://:@Example.COM/?q=' a\\b#f\\g%5c", "https://example.com/?q=%27%20a\\b#f\\g%5c", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, owner, tab, path := browserAddressSerializationPanel52(t)
			state := &tab.browser
			page := &browserHostTestPage{}
			state.page = page
			view := browserAddressSerializationTester52(a)
			browserNoticeParityFillAddress(t, view, tc.input)
			browserAddressSerializationImage52(t, view, "before-submit")
			browserAddressSerializationSubmit52(t, view, tc.enter)
			browserAddressSerializationImage52(t, view, "after-submit")
			field, exists := view.AccessByRole(ui.RoleTextField, "输入 HTTP(S) 地址")
			if len(page.loads) != 1 || page.URL() != tc.want || state.target != tc.want || state.address != tc.want || state.restoreURL != tc.want || state.restoreTitle != "example.com" || state.notice.address != "" || !exists || field.Value != tc.want {
				t.Fatalf("submit lost canonical target, visible input, checkpoint or title: loads=%v target=%q address=%q checkpoint=%q title=%q notice=%+v field=%+v", page.loads, state.target, state.address, state.restoreURL, state.restoreTitle, state.notice, field)
			}
			if a.storageError != "" {
				t.Fatalf("accepted navigation failed to persist: %s", a.storageError)
			}
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var saved rightbarSavedPanel
			if err := decodeRightbarSnapshot(before, &saved); err != nil || saved.Browser[dockkit.TabID(tab.id)].URL != tc.want || saved.Browser[dockkit.TabID(tab.id)].Title != "example.com" {
				t.Fatalf("navigation did not commit its canonical URL/title: %v %+v", err, saved.Browser[dockkit.TabID(tab.id)])
			}
			restored := &rightbarPanelState{project: owner.project, session: owner.session}
			if !a.restoreRightbarPanel(restored) {
				t.Fatal(a.storageError)
			}
			if !reflect.DeepEqual(restored.dock.Layout(), owner.dock.Layout()) || restored.minter.Used() != owner.minter.Used() {
				t.Fatal("canonical suffix round trip changed layout or ID allocation")
			}
			a.rightbar.sessions[owner.project+"\x00"+owner.session] = restored
			if !restored.selectTab(tab.id) {
				t.Fatal("cannot select restored browser")
			}
			restoredState := &restored.record(tab.id).browser
			created, initialURL := 0, ""
			restoredState.newPage = func(_ *desktop, target string) (*mygo.WebView, browserPage, error) {
				created++
				initialURL = target
				return nil, &browserHostTestPage{loads: []string{target}}, nil
			}
			t.Cleanup(restoredState.dispose)
			restoreView := browserAddressSerializationTester52(a)
			browserAddressSerializationImage52(t, restoreView, "restored-card")
			if created != 0 || restoredState.page != nil || restoredState.view != nil || restoredState.address != tc.want || !restoreView.HasText(tc.want) || !restoreView.HasText("example.com") {
				t.Fatalf("restore card navigated or lost canonical URL/title: created=%d address=%q texts=%v", created, restoredState.address, restoreView.Texts())
			}
			unchanged, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(unchanged, before) {
				t.Fatalf("restoring the canonical card rewrote its snapshot: %v", err)
			}
			if err := restoreView.Click("恢复页面"); err != nil {
				t.Fatal(err)
			}
			restoreView.Frame()
			browserAddressSerializationImage52(t, restoreView, "explicitly-restored")
			if created != 1 || initialURL != tc.want || restoredState.page == nil || restoredState.page.URL() != tc.want || restoredState.target != tc.want || restoredState.restoreURL != tc.want || a.storageError != "" {
				t.Fatalf("explicit Restore did not create exactly one canonical guest: created=%d initial=%q target=%q checkpoint=%q storage=%q", created, initialURL, restoredState.target, restoredState.restoreURL, a.storageError)
			}
		})
	}
}

func TestBrowserAddressSerializationHeadlessRefusalsKeepDraftAndCheckpoint(t *testing.T) {
	for _, tc := range []struct {
		name, input, refusal string
		enter                bool
	}{
		{"username", "https://user@example.com/?q=a b", "地址不能包含用户名或密码。", false},
		{"password-percent-fragment", "https://:secret@example.com/#%zz", "地址不能包含用户名或密码。", true},
		{"invalid-port", `https://@example.com:65536/#f\g`, "这个地址无效或过长。", false},
		{"empty-host", "https://@/", "这个地址无效或过长。", true},
		{"protocol", "ftp://:@example.com/?q=a b", "只支持 HTTP 和 HTTPS 地址；本地文件请使用文档预览。", false},
		{"length", "https://example.com/?q=" + strings.Repeat("x", 16384), "这个地址无效或过长。", true},
	} {
		for _, existingGuest := range []bool{false, true} {
			mode := "without-guest"
			if existingGuest {
				mode = "with-guest"
			}
			t.Run(tc.name+"-"+mode, func(t *testing.T) {
				a, _, tab, path := browserAddressSerializationPanel52(t)
				state := &tab.browser
				page := &browserHostTestPage{}
				if existingGuest {
					state.page = page
				}
				created := 0
				state.newPage = func(_ *desktop, target string) (*mygo.WebView, browserPage, error) {
					created++
					return nil, &browserHostTestPage{loads: []string{target}}, nil
				}
				before, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				view := browserAddressSerializationTester52(a)
				browserNoticeParityFillAddress(t, view, tc.input)
				browserAddressSerializationSubmit52(t, view, tc.enter)
				browserAddressSerializationImage52(t, view, "refused-submit")
				field, exists := view.AccessByRole(ui.RoleTextField, "输入 HTTP(S) 地址")
				if created != 0 || len(page.loads) != 0 || state.target != "https://retained.example/document" || state.restoreURL != "https://retained.example/document" || state.restoreTitle != "Retained document title" || !view.HasText(tc.refusal) || !exists || field.Value != tc.input {
					t.Fatalf("refusal navigated, created a guest or lost checkpoint/draft/notice: created=%d loads=%v target=%q checkpoint=%q title=%q visible=%v field=%+v", created, page.loads, state.target, state.restoreURL, state.restoreTitle, view.HasText(tc.refusal), field)
				}
				if existingGuest && state.page != page || !existingGuest && state.page != nil {
					t.Fatal("refusal replaced the external guest")
				}
				after, err := os.ReadFile(path)
				if err != nil || !bytes.Equal(after, before) {
					t.Fatalf("refused input changed the persisted checkpoint: %v", err)
				}
			})
		}
	}
}

func TestBrowserAddressSerializationLegacyQuerySnapshotMigration(t *testing.T) {
	for _, tc := range []struct{ name, old, want string }{
		{"space-unicode", "https://example.com/notes?q=a b中文", "https://example.com/notes?q=a%20b%E4%B8%AD%E6%96%87"},
		{"quotes-and-encoded-fragment", "https://example.com/notes?q='\"<>&x=1#%5ckeep", "https://example.com/notes?q=%27%22%3C%3E&x=1#%5ckeep"},
		{"port-combination", "https://example.com:00443/notes?q=a b", "https://example.com/notes?q=a%20b"},
		{"port-and-bom-tail", "https://example.com:00443/notes?q=a b\ufeff", "https://example.com/notes?q=a%20b"},
		{"encoded-order-control", "https://example.com/notes?q=%2f%2F+&x=1&x=2#kept%5c", "https://example.com/notes?q=%2f%2F+&x=1&x=2#kept%5c"},
		{"expanded-emoji-query", "https://example.com/notes?q=" + strings.Repeat("😀", 1500), "https://example.com/notes?q=" + strings.Repeat("%F0%9F%98%80", 1500)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, owner, id, path, before := browserPortLegacySnapshot(t, tc.old)
			restored := &rightbarPanelState{project: owner.project, session: owner.session}
			if !a.restoreRightbarPanel(restored) {
				t.Fatalf("old serialized query blocked layout restore: %s", a.storageError)
			}
			if !reflect.DeepEqual(restored.dock.Layout(), owner.dock.Layout()) || restored.minter.Used() != owner.minter.Used() || restored.persistence.blocked {
				t.Fatal("query migration changed layout, ID allocation or persistence availability")
			}
			tab := restored.record(string(id))
			if tab == nil || tab.browser.restoreURL != tc.want || tab.browser.restoreTitle != "Kept document title" || tab.browser.page != nil || tab.browser.view != nil {
				t.Fatalf("legacy query lost its canonical URL, old title or no-navigation behavior: %+v", tab)
			}
			unchanged, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(unchanged, before) {
				t.Fatalf("query restore rewrote the original snapshot: %v", err)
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
				t.Fatalf("next persistence lost the canonical query or old title: %v %+v", err, saved.Browser[id])
			}
		})
	}
}

func TestBrowserAddressSerializationLegacyQueryHeadlessRestore(t *testing.T) {
	a, owner, id, path, before := browserPortLegacySnapshot(t, "https://example.com/notes?q=' a中文#%5ckeep")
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
	const want = "https://example.com/notes?q=%27%20a%E4%B8%AD%E6%96%87#%5ckeep"
	created, initialURL := 0, ""
	state.newPage = func(_ *desktop, target string) (*mygo.WebView, browserPage, error) {
		created++
		initialURL = target
		return nil, &browserHostTestPage{loads: []string{target}}, nil
	}
	t.Cleanup(state.dispose)
	view := browserAddressSerializationTester52(a)
	browserAddressSerializationImage52(t, view, "legacy-restored-card")
	if created != 0 || state.page != nil || state.view != nil || state.address != want || !view.HasText(want) || !view.HasText("Kept document title") {
		t.Fatalf("legacy card navigated or lost canonical URL/old title: created=%d address=%q texts=%v", created, state.address, view.Texts())
	}
	unchanged, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(unchanged, before) {
		t.Fatalf("legacy card rewrote its original snapshot: %v", err)
	}
	if err := view.Click("恢复页面"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	browserAddressSerializationImage52(t, view, "legacy-explicitly-restored")
	if created != 1 || initialURL != want || state.page == nil || state.target != want || state.restoreURL != want || a.storageError != "" {
		t.Fatalf("legacy Restore did not create one canonical guest: created=%d initial=%q target=%q checkpoint=%q storage=%q", created, initialURL, state.target, state.restoreURL, a.storageError)
	}
}

func TestBrowserAddressSerializationLegacySnapshotRejectsUnrelatedChanges(t *testing.T) {
	for _, tc := range []struct{ name, input string }{
		{"host-case", "https://EXAMPLE.com/notes?q=a b"},
		{"scheme-case", "HTTPS://example.com/notes?q=a b"},
		{"leading-space", " https://example.com/notes?q=a b"},
		{"bare-host", "example.com/notes?q=a b"},
		{"missing-root", "https://example.com?q=a b"},
		{"raw-path-backslash", `https://example.com/notes\kept?q=a b`},
		{"raw-fragment-backslash", `https://example.com/notes?q=a b#raw\keep`},
		{"empty-user", "https://@example.com/notes?q=a b"},
		{"empty-user-password", "https://:@example.com/notes?q=a b"},
		{"nonempty-user", "https://user@example.com/notes?q=a b"},
		{"invalid-port", "https://example.com:65536/notes?q=a b"},
		{"trailing-space", "https://example.com/notes?q=a b "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, owner, _, path, before := browserPortLegacySnapshot(t, tc.input)
			restored := &rightbarPanelState{project: owner.project, session: owner.session}
			if a.restoreRightbarPanel(restored) || !restored.persistence.blocked || a.storageError == "" {
				t.Fatalf("query migration accepted an unrelated checkpoint rewrite: %q", tc.input)
			}
			a.persistRightbarPanel(restored)
			after, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(after, before) {
				t.Fatalf("rejected query snapshot was rewritten: %v", err)
			}
		})
	}
}

// Official checkpoints retain expanded hrefs, while an explicit Restore applies
// the address input limit again (BrowserController.ts:101-114).
func TestBrowserAddressSerializationExpandedQueryHeadlessCheckpointAndRestoreRefusal(t *testing.T) {
	const prefix = "https://example.com/?q="
	input := prefix + strings.Repeat("😀", 1500)
	want := prefix + strings.Repeat("%F0%9F%98%80", 1500)
	if len(input) >= 16*1024 || len(want) <= 16*1024 {
		t.Fatal("fixture must expand a short input beyond the canonical address input limit")
	}
	dir := t.TempDir()
	a := rightbarPersistenceDesktop(t, dir)
	owner := rightbarPersistencePanel(filepath.Join(dir, "project"), "browser-expanded-query")
	id := rightbarPersistenceAdd(t, owner, dockkit.FirstDockPaneID(owner.dock.Layout()), "browser", "", "sidebar://browser")
	a.project.Path, a.sessionID = owner.project, owner.session
	a.rightbar.sessions = map[string]*rightbarPanelState{owner.project + "\x00" + owner.session: owner}
	if !owner.selectTab(string(id)) {
		t.Fatal("cannot select browser")
	}
	state := &owner.record(string(id)).browser
	page := &browserHostTestPage{}
	state.page = page
	t.Cleanup(state.dispose)
	view := browserAddressSerializationTester52(a)
	browserNoticeParityFillAddress(t, view, input)
	browserAddressSerializationSubmit52(t, view, false)
	browserAddressSerializationImage52(t, view, "expanded-after-go")
	if len(page.loads) != 1 || page.URL() != want || state.address != want || state.restoreURL != want || state.restoreTitle != "example.com" || state.notice.address != "" {
		t.Fatalf("short query did not navigate to its expanded checkpoint: loads=%d addressBytes=%d checkpointBytes=%d title=%q notice=%+v", len(page.loads), len(state.address), len(state.restoreURL), state.restoreTitle, state.notice)
	}
	if a.storageError != "" {
		t.Fatalf("expanded canonical query blocked layout persistence: %s", a.storageError)
	}
	path := a.rightbarPersistencePath(owner)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var saved rightbarSavedPanel
	if err := decodeRightbarSnapshot(before, &saved); err != nil || saved.Browser[id].URL != want || saved.Browser[id].Title != "example.com" {
		t.Fatalf("expanded query was not saved exactly: %v checkpointBytes=%d", err, len(saved.Browser[id].URL))
	}

	restarted := rightbarPersistenceDesktop(t, dir)
	restored := &rightbarPanelState{project: owner.project, session: owner.session}
	if !restarted.restoreRightbarPanel(restored) {
		t.Fatalf("expanded checkpoint prevented the new desktop from restoring its layout: %s", restarted.storageError)
	}
	if !reflect.DeepEqual(restored.dock.Layout(), owner.dock.Layout()) || restored.minter.Used() != owner.minter.Used() || restored.persistence.blocked {
		t.Fatal("expanded checkpoint changed layout, IDs or persistence availability")
	}
	restarted.project.Path, restarted.sessionID = restored.project, restored.session
	restarted.rightbar.sessions = map[string]*rightbarPanelState{restored.project + "\x00" + restored.session: restored}
	if !restored.selectTab(string(id)) {
		t.Fatal("cannot select the expanded restored checkpoint")
	}
	restoredState := &restored.record(string(id)).browser
	created := 0
	restoredState.newPage = func(_ *desktop, target string) (*mygo.WebView, browserPage, error) {
		created++
		return nil, &browserHostTestPage{loads: []string{target}}, nil
	}
	t.Cleanup(restoredState.dispose)
	restoreView := browserAddressSerializationTester52(restarted)
	browserAddressSerializationImage52(t, restoreView, "expanded-restored-card")
	if created != 0 || restoredState.page != nil || restoredState.view != nil || restoredState.target != "" || restoredState.address != want || restoredState.restoreURL != want || restoredState.restoreTitle != "example.com" || !restoreView.HasText(want) || !restoreView.HasText("example.com") {
		t.Fatalf("expanded restore card created a guest or lost the saved URL/title: created=%d addressBytes=%d checkpointBytes=%d title=%q", created, len(restoredState.address), len(restoredState.restoreURL), restoredState.restoreTitle)
	}
	unchanged, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(unchanged, before) {
		t.Fatalf("loading the expanded card rewrote its snapshot: %v", err)
	}
	if err := restoreView.Click("恢复页面"); err != nil {
		t.Fatal(err)
	}
	restoreView.Frame()
	browserAddressSerializationImage52(t, restoreView, "expanded-restore-refused")
	field, exists := restoreView.AccessByRole(ui.RoleTextField, "输入 HTTP(S) 地址")
	if created != 0 || restoredState.page != nil || restoredState.view != nil || restoredState.target != "" || restoredState.restoreURL != want || restoredState.restoreTitle != "example.com" || restoredState.notice.address != browserFailureInvalid || !exists || field.Value != want || !restoreView.HasText("这个地址无效或过长。") || !restoreView.HasText("上次打开") || !restoreView.HasText(want) || !restoreView.HasText("恢复页面") {
		t.Fatalf("oversized explicit Restore navigated or lost its card/checkpoint/refusal: created=%d targetBytes=%d checkpointBytes=%d title=%q notice=%+v fieldExists=%v", created, len(restoredState.target), len(restoredState.restoreURL), restoredState.restoreTitle, restoredState.notice, exists)
	}
	if !reflect.DeepEqual(restored.dock.Layout(), owner.dock.Layout()) || restored.minter.Used() != owner.minter.Used() || restored.persistence.blocked || restarted.storageError != "" {
		t.Fatal("Restore refusal changed the layout, ID allocation or persistence state")
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(after, before) {
		t.Fatalf("refused expanded Restore changed its persisted layout: %v", err)
	}
}

func browserAddressSerializationPanel52(t *testing.T) (*desktop, *rightbarPanelState, *rightbarTabRecord, string) {
	t.Helper()
	dir := t.TempDir()
	a := rightbarPersistenceDesktop(t, dir)
	owner := rightbarPersistencePanel(filepath.Join(dir, "project"), "browser-serialization")
	id := rightbarPersistenceAdd(t, owner, dockkit.FirstDockPaneID(owner.dock.Layout()), "browser", "", "sidebar://browser")
	a.project.Path, a.sessionID = owner.project, owner.session
	a.rightbar.sessions = map[string]*rightbarPanelState{owner.project + "\x00" + owner.session: owner}
	if !owner.selectTab(string(id)) {
		t.Fatal("cannot select browser")
	}
	tab := owner.record(string(id))
	state := &tab.browser
	state.target, state.address, state.restoreURL = "https://retained.example/document", "https://retained.example/document", "https://retained.example/document"
	state.title, state.restoreTitle = "Retained document title", "Retained document title"
	a.persistRightbarPanel(owner)
	if a.storageError != "" {
		t.Fatal(a.storageError)
	}
	t.Cleanup(state.dispose)
	return a, owner, tab, a.rightbarPersistencePath(owner)
}

func browserAddressSerializationTester52(a *desktop) *ui.Tester {
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Background(c.Theme().Background).Children(func() { browserPanelBody(a, c) })
	}, 1100, 360)
	view.SetLocale("zh-CN")
	view.Frame()
	return view
}

func browserAddressSerializationSubmit52(t *testing.T, view *ui.Tester, enter bool) {
	t.Helper()
	if enter {
		view.Key(0, ui.KeyEnter)
	} else if err := view.Click("前往"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
}

func browserAddressSerializationImage52(t *testing.T, view *ui.Tester, stage string) {
	t.Helper()
	directory := os.Getenv("DSH_MYGO_BROWSER_ADDRESS_SERIALIZATION_EVIDENCE")
	if directory == "" {
		directory = filepath.Join(t.ArtifactDir(), "browser-address-serialization")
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
	t.Logf("native browser serialization ui.Tester frame: %s", path)
}
