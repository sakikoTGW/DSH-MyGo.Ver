package app

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"dsh-mygo/internal/features/rightbar/dockkit"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// Pinned alpha.2 BrowserController.ts:110-115,159-160 preserves frame.error
// when an address is refused; view/BrowserBody.tsx:112-115 renders both errors.
// Only the native page boundary is substituted. Input, Go, event delivery,
// persistence, notices and Reload use the production panel through ui.Tester.
func TestBrowserNoticePreservesLoadFailureAfterRejectedAddress(t *testing.T) {
	for _, recovery := range []string{"valid-navigation", "reload"} {
		t.Run(recovery, func(t *testing.T) {
			dir := t.TempDir()
			a := rightbarPersistenceDesktop(t, dir)
			owner := rightbarPersistencePanel(filepath.Join(dir, "project"), "browser-notice-parity48")
			id := rightbarPersistenceAdd(t, owner, dockkit.FirstDockPaneID(owner.dock.Layout()), "browser", "", "sidebar://browser")
			tab := owner.record(string(id))
			a.project.Path, a.sessionID = owner.project, owner.session
			a.rightbar.sessions = map[string]*rightbarPanelState{owner.project + "\x00" + owner.session: owner}
			if !owner.selectTab(string(id)) {
				t.Fatal("could not select browser tab")
			}
			state := &tab.browser
			created := 0
			var page *browserRefreshEventsPage
			state.newPage = func(_ *desktop, initial string) (*mygo.WebView, browserPage, error) {
				created++
				page = &browserRefreshEventsPage{browserRefreshTestPage: &browserRefreshTestPage{url: initial}}
				return nil, page, nil
			}
			t.Cleanup(state.dispose)
			view := ui.NewTester(func(c *ui.Context) {
				c.SetTheme(workbenchTheme)
				ui.Column(c).Fill().Background(c.Theme().Background).Children(func() { browserPanelBody(a, c) })
			}, 1100, 320)
			view.SetLocale("zh-CN")
			view.Frame()

			const target = "https://dns-failure.example/document"
			const title = "DNS failure document"
			const rejected = "javascript:alert(1)"
			const loadFailure = "页面加载失败 (-105): DNS_PROBE_FINISHED_NXDOMAIN"
			const refusal = "只支持 HTTP 和 HTTPS 地址；本地文件请使用文档预览。"
			browserNoticeParityFillAddress(t, view, target)
			if err := view.Click("前往"); err != nil {
				t.Fatal(err)
			}
			view.Frame()
			if created != 1 || page == nil || page.URL() != target {
				t.Fatalf("valid Go did not request the expected page: created=%d page=%v", created, page)
			}
			page.fireDidNavigate(target)
			page.fireTitle(title)
			page.fireFailed(-105, "DNS_PROBE_FINISHED_NXDOMAIN")
			view.Frame()
			if state.loading || !view.HasText(loadFailure) {
				t.Fatalf("load failure was not delivered to the real panel: loading=%v texts=%v", state.loading, view.Texts())
			}
			if state.restoreURL != target || state.restoreTitle != title || a.storageError != "" {
				t.Fatalf("initial load lost checkpoint: URL=%q title=%q storageError=%q", state.restoreURL, state.restoreTitle, a.storageError)
			}
			checkpointPath := a.rightbarPersistencePath(owner)
			checkpoint, err := os.ReadFile(checkpointPath)
			if err != nil {
				t.Fatal(err)
			}
			browserNoticeParityScreenshot(t, view, recovery+"-01-load-failure.png")
			browserNoticeParityFillAddress(t, view, rejected)
			if err := view.Click("前往"); err != nil {
				t.Fatal(err)
			}
			view.Frame()
			browserNoticeParityScreenshot(t, view, recovery+"-02-rejected-with-load-failure.png")
			if created != 1 || len(page.loads) != 0 || page.reloads != 0 || page.URL() != target || state.target != target || state.loading {
				t.Errorf("rejected Go navigated or changed the live page: created=%d loads=%v reloads=%d URL=%q target=%q loading=%v", created, page.loads, page.reloads, page.URL(), state.target, state.loading)
			}
			if state.restoreURL != target || state.restoreTitle != title {
				t.Errorf("rejected Go changed checkpoint: URL=%q title=%q", state.restoreURL, state.restoreTitle)
			}
			after, err := os.ReadFile(checkpointPath)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(checkpoint, after) {
				t.Error("rejected Go changed the persisted checkpoint")
			}
			field, ok := view.AccessByRole(ui.RoleTextField, "输入 HTTP(S) 地址")
			if !ok || field.Value != rejected {
				t.Errorf("rejected address draft was lost: exists=%v value=%q", ok, field.Value)
			}
			if !view.HasText(loadFailure) || !view.HasText(refusal) {
				t.Errorf("address refusal must preserve and render both errors: loadVisible=%v refusalVisible=%v texts=%v", view.HasText(loadFailure), view.HasText(refusal), view.Texts())
			}
			if t.Failed() {
				t.FailNow()
			}
			t.Log("rejected Go preserved page navigation and persisted checkpoint; load failure and address refusal are both visible")
			loadStatus, loadOK := view.AccessByRole(ui.RoleStatus, loadFailure)
			addressAlert, addressOK := view.AccessByRole(ui.RoleAlert, refusal)
			if !loadOK || !addressOK || loadStatus.Offscreen || addressAlert.Offscreen || loadStatus.Bounds.H <= 0 || addressAlert.Bounds.H <= 0 || loadStatus.Bounds.Y+loadStatus.Bounds.H > addressAlert.Bounds.Y {
				t.Fatalf("load status and address alert must be separate visible rows in official order: load=%+v exists=%v address=%+v exists=%v", loadStatus, loadOK, addressAlert, addressOK)
			}
			page.fireFailed(-105, "DNS_PROBE_FINISHED_NXDOMAIN")
			view.Frame()
			if !view.HasText(loadFailure) || !view.HasText(refusal) {
				t.Fatalf("later load failure discarded an independent address refusal: texts=%v", view.Texts())
			}

			switch recovery {
			case "valid-navigation":
				const next = "https://recovered.example/next"
				browserNoticeParityFillAddress(t, view, next)
				if err := view.Click("前往"); err != nil {
					t.Fatal(err)
				}
				view.Frame()
				if created != 1 || len(page.loads) != 1 || page.URL() != next || page.reloads != 0 || state.restoreURL != next {
					t.Fatalf("valid Go did not navigate the retained page: created=%d loads=%v URL=%q reloads=%d checkpoint=%q", created, page.loads, page.URL(), page.reloads, state.restoreURL)
				}
				page.fireDidNavigate(next)
			case "reload":
				if err := view.Click("刷新"); err != nil {
					t.Fatal(err)
				}
				view.Frame()
				if created != 1 || page.reloads != 1 || len(page.loads) != 0 || state.target != target || state.restoreURL != target || state.restoreTitle != title {
					t.Fatalf("Reload changed the retained page or checkpoint: created=%d reloads=%d loads=%v target=%q checkpoint=%q title=%q", created, page.reloads, page.loads, state.target, state.restoreURL, state.restoreTitle)
				}
			}
			if !state.loading || view.HasText(loadFailure) || view.HasText(refusal) {
				t.Fatalf("%s did not clear both errors and start loading: loading=%v texts=%v", recovery, state.loading, view.Texts())
			}
			page.fireFinished()
			view.Frame()
			if state.loading || view.HasText(loadFailure) || view.HasText(refusal) {
				t.Fatalf("%s left stale errors after load completion: loading=%v texts=%v", recovery, state.loading, view.Texts())
			}
			browserNoticeParityScreenshot(t, view, recovery+"-03-cleared.png")
			t.Logf("%s cleared both notices and completed without an extra page", recovery)
		})
	}
}

func browserNoticeParityFillAddress(t *testing.T, view *ui.Tester, value string) {
	t.Helper()
	field, ok := view.AccessByRole(ui.RoleTextField, "输入 HTTP(S) 地址")
	if !ok {
		t.Fatal("browser address input is missing")
	}
	view.ClickAt(field.Bounds.X+field.Bounds.W/2, field.Bounds.Y+field.Bounds.H/2)
	view.Key(ui.Cmd, ui.KeyA)
	view.Type(value)
	view.Frame()
}

func browserNoticeParityScreenshot(t *testing.T, view *ui.Tester, name string) {
	t.Helper()
	_, source, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate assigned evidence directory")
	}
	dir := filepath.Join(filepath.Dir(source), "..", "..", ".research", "evidence", "parity48", "browser-notice-preservation")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if os.Getenv("DSH_BROWSER_NOTICE_RED") == "1" {
		name = "red-" + name
	}
	file, err := os.Create(filepath.Join(dir, name))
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
