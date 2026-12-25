package app

import (
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// Official spec: pinned alpha.2 4b399c39a6d1479cd84ca591b4d7c88e24d38a96,
// packages/client/ui-sidebar-browser/src/client/browser/BrowserController.ts:121-125,163-167
// and src/client/view/BrowserBody.tsx:40-43. Reload invalidates an edited draft
// before the native page reports any further navigation observations.
func TestBrowserLiveReloadDiscardsUnsubmittedAddressDraft(t *testing.T) {
	for _, action := range []string{"toolbar", "ctrl-r"} {
		t.Run(action, func(t *testing.T) {
			a := rightbarFixture(t)
			a.shellEstablished = true
			tab := browserRefreshTab(t, a)
			state := &tab.browser
			const target = "https://current.example/retained"
			const draft = "https://unsubmitted.example/never-load"
			const title = "Retained document title"
			created := 0
			var page *browserRefreshEventsPage
			state.newPage = func(_ *desktop, initial string) (*mygo.WebView, browserPage, error) {
				created++
				page = &browserRefreshEventsPage{browserRefreshTestPage: &browserRefreshTestPage{url: initial}}
				return nil, page, nil
			}
			t.Cleanup(state.dispose)
			view := ui.NewTester(a.view, 1600, 800)
			view.SetLocale("zh-CN")
			view.Frame()
			if err := view.Click("浏览器"); err != nil {
				t.Fatal(err)
			}
			view.Frame()
			browserCommandStateFillAddress(t, view, target)
			if err := view.Click("前往"); err != nil {
				t.Fatal(err)
			}
			view.Frame()
			if created != 1 || page == nil || page.URL() != target {
				t.Fatalf("address submission did not create the requested page: created=%d page=%v", created, page)
			}
			page.fireDidNavigate(target)
			page.fireTitle(title)
			page.fireFinished()
			view.Frame()
			browserCommandStateAssertAddress(t, view, target)
			if state.loading || state.restoreURL != target || state.restoreTitle != title {
				t.Fatalf("initial page did not settle with its checkpoint: loading=%v URL=%q title=%q", state.loading, state.restoreURL, state.restoreTitle)
			}

			browserCommandStateFillAddress(t, view, draft)
			browserCommandStateAssertAddress(t, view, draft)
			browserCommandStateImage(t, view, "reload-"+action+"-edited")
			switch action {
			case "toolbar":
				if err := view.Click("刷新"); err != nil {
					t.Fatal(err)
				}
			case "ctrl-r":
				view.KeyAt(ui.Cmd, ui.KeyR)
			}
			view.Frame()
			// No page event is emitted between Reload and this accessibility read.
			// The displayed value must change through the real command/input path.
			browserCommandStateAssertAddress(t, view, target)
			browserCommandStateImage(t, view, "reload-"+action+"-reset")
			if created != 1 || page.reloads != 1 || len(page.loads) != 0 {
				t.Fatalf("Reload created or navigated another page: created=%d reloads=%d loads=%v", created, page.reloads, page.loads)
			}
			if !state.loading || state.notice != (browserNotice{}) || state.target != target || state.restoreURL != target || state.restoreTitle != title {
				t.Fatalf("Reload lost its loading state or changed the retained page: loading=%v notice=%+v target=%q checkpoint=%q title=%q", state.loading, state.notice, state.target, state.restoreURL, state.restoreTitle)
			}
			page.fireFinished()
			view.Frame()
			browserCommandStateAssertAddress(t, view, target)
		})
	}
}

// Official spec: the same pinned alpha.2 tree,
// packages/client/ui-sidebar-browser/src/client/electron/ElectronWebViewImpl.ts:135-138,240-249.
// Guest initialization failure ends loading, retains the requested address and
// exposes a failure until the user explicitly retries. Only native storage and
// guest creation are substituted; input, Go, failure rendering and Reload are real.
func TestBrowserGuestCreationFailureAfterStorageReadyStopsLoadingAndKeepsExplicitRetry(t *testing.T) {
	for _, result := range []string{"factory-error", "missing-page"} {
		t.Run(result, func(t *testing.T) {
			a := rightbarFixture(t)
			tab := browserRefreshTab(t, a)
			a.rightbarPanelOwner().selectTab(tab.id)
			state := &tab.browser
			cache, keepers := storageTestCache()
			previous := browserSessions
			browserSessions = *cache
			// The sentinel selects the production storage-readiness path. The
			// injected keeper and page factory never create a native window.
			a.window = &mygo.Window{}
			t.Cleanup(func() {
				a.window = nil
				state.dispose()
				browserSessions.dispose(a)
				browserSessions = previous
			})
			const target = "https://retry.example/checkpoint"
			const failure = "页面加载失败；请刷新重试或在系统浏览器中打开。"
			created := 0
			var page *browserRefreshEventsPage
			state.newPage = func(_ *desktop, initial string) (*mygo.WebView, browserPage, error) {
				created++
				if created == 1 {
					if result == "factory-error" {
						return nil, nil, errors.New("guest creation failed after storage became ready")
					}
					return nil, nil, nil
				}
				page = &browserRefreshEventsPage{browserRefreshTestPage: &browserRefreshTestPage{url: initial}}
				return nil, page, nil
			}
			view := ui.NewTester(func(c *ui.Context) {
				c.SetTheme(workbenchTheme)
				ui.Column(c).Fill().Background(c.Theme().Background).Children(func() { browserPanelBody(a, c) })
			}, 1100, 300)
			view.SetLocale("zh-CN")
			view.Frame()
			browserCommandStateFillAddress(t, view, target)
			if err := view.Click("前往"); err != nil {
				t.Fatal(err)
			}
			view.Frame()
			if len(*keepers) != 1 || created != 0 || !state.storageWaiting || !state.loading {
				t.Fatalf("Go did not wait for storage before guest creation: keepers=%d created=%d waiting=%v loading=%v", len(*keepers), created, state.storageWaiting, state.loading)
			}
			browserCommandStateAssertAddress(t, view, target)
			checkpointURL, checkpointTitle := state.restoreURL, state.restoreTitle
			if checkpointURL != target || checkpointTitle != "retry.example" {
				t.Fatalf("Go did not retain the requested checkpoint: URL=%q title=%q", checkpointURL, checkpointTitle)
			}
			// The real body-only fixture places its visible busy line directly
			// below the 38-pixel toolbar. Compare an actual rendered pixel as
			// well as the state, without adding a test-only status element.
			busyLine := view.Image().RGBAAt(16, 38)
			// Readiness must not invalidate the sentinel as a native window.
			a.window = nil
			(*keepers)[0].ready(nil)
			view.Frame()
			if state.loading {
				t.Error("guest creation failed but the browser is still loading")
			}
			if after := view.Image().RGBAAt(16, 38); after == busyLine {
				t.Errorf("guest creation failure retained the rendered busy line: pixel=%v", after)
			}
			if created != 1 || state.page != nil || state.view != nil || state.storageWaiting || !state.storageReady {
				t.Fatalf("guest failure did not settle the ready storage path: created=%d page=%v view=%v waiting=%v ready=%v", created, state.page, state.view, state.storageWaiting, state.storageReady)
			}
			if !state.notice.load || !view.HasText(failure) || !view.HasText("上次打开") || !view.HasText(checkpointTitle) || !view.HasText(checkpointURL) {
				t.Fatalf("guest failure lost the real notice or saved-address card: notice=%+v texts=%v", state.notice, view.Texts())
			}
			browserCommandStateAssertAddress(t, view, target)
			if state.restoreURL != checkpointURL || state.restoreTitle != checkpointTitle {
				t.Fatal("guest creation failure changed the retained checkpoint")
			}
			browserCommandStateImage(t, view, "guest-"+result+"-failed")
			if refresh, ok := view.AccessByRole(ui.RoleButton, "刷新"); !ok || refresh.Disabled {
				t.Fatalf("failed guest did not expose an enabled Reload control: %+v exists=%v", refresh, ok)
			}
			view.Frame()
			if created != 1 {
				t.Fatal("guest creation failure retried without a user action")
			}

			if err := view.Click("刷新"); err != nil {
				t.Fatal(err)
			}
			view.Frame()
			if created != 2 || page == nil || state.page != page || page.URL() != target || len(*keepers) != 1 {
				t.Fatalf("explicit Reload did not retry the retained target with ready storage: created=%d page=%v keepers=%d", created, page, len(*keepers))
			}
			if !state.loading || state.notice != (browserNotice{}) || view.HasText(failure) {
				t.Fatalf("explicit retry did not clear the failure and restart loading: loading=%v notice=%+v texts=%v", state.loading, state.notice, view.Texts())
			}
			browserCommandStateAssertAddress(t, view, target)
			if state.restoreURL != checkpointURL || state.restoreTitle != checkpointTitle {
				t.Fatal("explicit retry discarded the saved checkpoint")
			}
			page.fireFinished()
			view.Frame()
			if state.loading || view.HasText(failure) {
				t.Fatal("successful explicit retry did not settle the browser")
			}
			browserCommandStateImage(t, view, "guest-"+result+"-retried")
		})
	}
}

func browserCommandStateImage(t *testing.T, view *ui.Tester, name string) {
	t.Helper()
	directory := os.Getenv("DSH_BROWSER_COMMAND_STATE_EVIDENCE")
	if directory == "" {
		return
	}
	if err := os.MkdirAll(directory, 0o755); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(filepath.Join(directory, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := png.Encode(file, view.Image()); err != nil {
		t.Fatal(err)
	}
}

func browserCommandStateFillAddress(t *testing.T, view *ui.Tester, value string) {
	t.Helper()
	field, ok := view.AccessByRole(ui.RoleTextField, "输入 HTTP(S) 地址")
	if !ok {
		t.Fatal("browser address input is missing from the real accessibility tree")
	}
	view.ClickAt(field.Bounds.X+field.Bounds.W/2, field.Bounds.Y+field.Bounds.H/2)
	view.Key(ui.Cmd, ui.KeyA)
	view.Type(value)
	view.Frame()
}

func browserCommandStateAssertAddress(t *testing.T, view *ui.Tester, want string) {
	t.Helper()
	field, ok := view.AccessByRole(ui.RoleTextField, "输入 HTTP(S) 地址")
	if !ok || field.Value != want {
		t.Fatalf("displayed browser address=%q exists=%v; want %q", field.Value, ok, want)
	}
}
