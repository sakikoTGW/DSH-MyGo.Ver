package app

import (
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"dsh-mygo/internal/features/rightbar/dockkit"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type browserRefreshTestPage struct {
	url          string
	reloads      int
	back         bool
	forward      bool
	backCalls    int
	forwardCalls int
	zoom         []float64
	finds        []struct {
		text string
		opts mygo.FindOptions
	}
	findResult mygo.FindResult
	findErr    error
	findStops  int
	loads      []string
}

func (p *browserRefreshTestPage) LoadURL(target string) error {
	p.url = target
	p.loads = append(p.loads, target)
	return nil
}
func (p *browserRefreshTestPage) GoBack()            { p.backCalls++ }
func (p *browserRefreshTestPage) GoForward()         { p.forwardCalls++ }
func (p *browserRefreshTestPage) Reload()            { p.reloads++ }
func (p *browserRefreshTestPage) CanGoBack() bool    { return p.back }
func (p *browserRefreshTestPage) CanGoForward() bool { return p.forward }
func (p *browserRefreshTestPage) URL() string        { return p.url }
func (p *browserRefreshTestPage) FindInPage(text string, opts mygo.FindOptions) (mygo.FindResult, error) {
	p.finds = append(p.finds, struct {
		text string
		opts mygo.FindOptions
	}{text, opts})
	return p.findResult, p.findErr
}
func (p *browserRefreshTestPage) StopFindInPage()              { p.findStops++ }
func (p *browserRefreshTestPage) SetZoomFactor(factor float64) { p.zoom = append(p.zoom, factor) }

type browserRefreshEventsPage struct {
	*browserRefreshTestPage
	willNavigate []func(*mygo.NavigateEvent)
	didNavigate  []func(string)
	titles       []func(*mygo.TitleEvent)
	finished     []func()
	failed       []func(*mygo.LoadError)
	crashed      []func(string)
	offCalls     int
}

func (p *browserRefreshEventsPage) subscription() func() {
	return func() { p.offCalls++ }
}
func (p *browserRefreshEventsPage) OnWillNavigate(fn func(*mygo.NavigateEvent)) func() {
	p.willNavigate = append(p.willNavigate, fn)
	return p.subscription()
}
func (p *browserRefreshEventsPage) OnDidNavigate(fn func(string)) func() {
	p.didNavigate = append(p.didNavigate, fn)
	return p.subscription()
}
func (p *browserRefreshEventsPage) OnPageTitleUpdated(fn func(*mygo.TitleEvent)) func() {
	p.titles = append(p.titles, fn)
	return p.subscription()
}
func (p *browserRefreshEventsPage) OnDidFinishLoad(fn func()) func() {
	p.finished = append(p.finished, fn)
	return p.subscription()
}
func (p *browserRefreshEventsPage) OnDidFailLoad(fn func(*mygo.LoadError)) func() {
	p.failed = append(p.failed, fn)
	return p.subscription()
}
func (p *browserRefreshEventsPage) OnRenderProcessGone(fn func(string)) func() {
	p.crashed = append(p.crashed, fn)
	return p.subscription()
}
func (*browserRefreshEventsPage) SetWindowOpenHandler(func(mygo.WindowOpenRequest) *mygo.WindowOptions) {
}
func (p *browserRefreshEventsPage) fireWillNavigate(event *mygo.NavigateEvent) {
	for _, fn := range p.willNavigate {
		fn(event)
	}
}
func (p *browserRefreshEventsPage) fireDidNavigate(target string) {
	for _, fn := range p.didNavigate {
		fn(target)
	}
}
func (p *browserRefreshEventsPage) fireTitle(title string) {
	event := &mygo.TitleEvent{Title: title}
	for _, fn := range p.titles {
		fn(event)
	}
}
func (p *browserRefreshEventsPage) fireFinished() {
	for _, fn := range p.finished {
		fn()
	}
}
func (p *browserRefreshEventsPage) fireFailed(code int, description string) {
	event := &mygo.LoadError{Code: code, Description: description}
	for _, fn := range p.failed {
		fn(event)
	}
}
func (p *browserRefreshEventsPage) fireCrash(reason string) {
	for _, fn := range p.crashed {
		fn(reason)
	}
}

func browserParityEvidencePath(name string) string {
	_, source, _, ok := runtime.Caller(0)
	if !ok {
		return filepath.Join(".research", "evidence", "parity43", "browser", name)
	}
	root := filepath.Clean(filepath.Join(filepath.Dir(source), "..", ".."))
	return filepath.Join(root, ".research", "evidence", "parity43", "browser", name)
}

func browserRefreshTab(t *testing.T, a *desktop) *rightbarTabRecord {
	t.Helper()
	for _, tab := range a.rightbarPanelOwner().tabs {
		if tab.kind == "browser" {
			return tab
		}
	}
	t.Fatal("fixture has no browser tab")
	return nil
}

func assertBrowserRefreshStarted(t *testing.T, tab *rightbarTabRecord, page *browserRefreshTestPage) {
	t.Helper()
	if page.reloads != 1 {
		t.Fatalf("reload count = %d, want 1", page.reloads)
	}
	if !tab.browser.loading {
		t.Fatal("refresh did not set loading state")
	}
	if tab.browser.notice != (browserNotice{}) {
		t.Fatalf("refresh retained stale notice: %+v", tab.browser.notice)
	}
}

func TestBrowserToolbarRefreshRemainsAvailableWhileLoadingAndWritesHeadlessScreenshot(t *testing.T) {
	a := rightbarFixture(t)
	tab := browserRefreshTab(t, a)
	page := &browserRefreshTestPage{url: "https://refresh.example/"}
	tab.browser.page = page
	tab.browser.target = page.url
	tab.browser.address = page.url
	tab.browser.notice = browserNotice{message: "stale failure"}

	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		browserPanelToolbar(a, c, &tab.browser)
	}, 1100, 72)
	view.SetLocale("zh-CN")
	view.Frame()
	if err := view.Click("刷新"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	assertBrowserRefreshStarted(t, tab, page)
	if !view.HasText("刷新") {
		t.Fatalf("toolbar hid Reload while the page is loading: %v", view.Texts())
	}
	if view.HasText("停止") {
		t.Fatalf("toolbar exposes Stop instead of the official Reload: %v", view.Texts())
	}
	path := browserParityEvidencePath("toolbar-refresh.png")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(file, view.Image()); err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}

	if err := view.Click("刷新"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if page.reloads != 2 || !tab.browser.loading {
		t.Fatalf("repeated Reload changed unexpectedly: reloads=%d loading=%v", page.reloads, tab.browser.loading)
	}
}

func TestBrowserRefreshShortcutRestoresCheckpoint(t *testing.T) {
	a := rightbarFixture(t)
	tab := browserRefreshTab(t, a)
	tab.browser.restoreURL = "https://restore.example/path"
	tab.browser.restoreTitle = "Restore page"
	tab.browser.address = tab.browser.restoreURL
	tab.browser.notice = browserNotice{message: "stale failure"}

	cache, created := storageTestCache()
	previous := browserSessions
	browserSessions = *cache
	a.window = &mygo.Window{}
	a.shellEstablished = true
	t.Cleanup(func() {
		tab.browser.dispose()
		browserSessions.dispose(a)
		browserSessions = previous
	})
	view := ui.NewTester(a.view, 1600, 800)
	view.SetLocale("zh-CN")
	view.Frame()
	if err := view.Click("浏览器"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if err := view.Click("输入 HTTP(S) 地址"); err != nil {
		t.Fatal(err)
	}
	view.KeyAt(ui.Cmd, ui.KeyR)
	view.Frame()

	if !tab.browser.loading || !tab.browser.storageWaiting {
		t.Fatalf("refresh did not start restoring the saved page: loading=%v waiting=%v", tab.browser.loading, tab.browser.storageWaiting)
	}
	if tab.browser.target != tab.browser.restoreURL || tab.browser.address != tab.browser.restoreURL {
		t.Fatalf("restore target = %q address=%q", tab.browser.target, tab.browser.address)
	}
	if tab.browser.notice != (browserNotice{}) {
		t.Fatalf("refresh retained stale notice: %+v", tab.browser.notice)
	}
	if len(*created) != 1 {
		t.Fatalf("storage keeper requests = %d, want 1", len(*created))
	}
	if !view.HasText("刷新") {
		t.Fatalf("restore card did not retain its toolbar refresh control: %v", view.Texts())
	}
}

func TestBrowserCrashThenToolbarRefreshCreatesFreshGuest(t *testing.T) {
	a := rightbarFixture(t)
	tab := browserRefreshTab(t, a)
	state := &tab.browser
	target := "https://crash.example/start"
	state.storageReady = true
	state.session = mygo.NewEphemeralSession()
	created := make([]*browserRefreshEventsPage, 0, 2)
	state.newPage = func(_ *desktop, url string) (*mygo.WebView, browserPage, error) {
		page := &browserRefreshEventsPage{browserRefreshTestPage: &browserRefreshTestPage{url: url}}
		created = append(created, page)
		return nil, page, nil
	}
	t.Cleanup(state.dispose)

	state.navigate(a, target)
	if len(created) != 1 || state.page != created[0] || !state.loading {
		t.Fatalf("initial fake guest did not start loading: created=%d page=%T loading=%v", len(created), state.page, state.loading)
	}
	oldPage := created[0]
	state.currentHost = nil // Keep the headless native-window fixture detached.
	oldPage.fireWillNavigate(&mygo.NavigateEvent{URL: "https://crash.example/redirect"})
	if !state.loading || state.notice != (browserNotice{}) {
		t.Fatalf("valid guest navigation state: loading=%v notice=%+v", state.loading, state.notice)
	}
	oldPage.fireDidNavigate("https://crash.example/redirect")
	target, title, session, owner := state.target, state.title, state.session, state.owner
	generation := state.pageGeneration
	oldPage.fireCrash("crashed")
	if state.closed || state.page != nil || state.view != nil || state.loading || !state.notice.load {
		t.Fatalf("crash did not drop only the live guest: closed=%v page=%v view=%v loading=%v notice=%+v", state.closed, state.page, state.view, state.loading, state.notice)
	}
	if state.target != target || state.restoreURL != target || state.session != session || state.owner != owner || !state.storageReady {
		t.Fatal("crash discarded the checkpoint, workspace session, owner, or ready storage state")
	}
	if oldPage.offCalls != 6 {
		t.Fatalf("crash detached %d page subscriptions, want 6", oldPage.offCalls)
	}

	// A queued callback from the dead guest must not rewrite the retained tab.
	state.loading = true
	oldPage.fireFinished()
	oldPage.fireFailed(77, "late failure")
	oldPage.fireTitle("Late old title")
	oldPage.fireDidNavigate("https://stale.example/")
	if !state.loading || state.notice.loadCode != 0 || state.target != target || state.title != title || state.page != nil {
		t.Fatalf("stale guest event changed retained state: loading=%v notice=%+v target=%q title=%q page=%T", state.loading, state.notice, state.target, state.title, state.page)
	}
	state.loading = false

	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		browserPanelToolbar(a, c, state)
	}, 1100, 72)
	view.SetLocale("zh-CN")
	view.Frame()
	if !view.HasText("刷新") {
		t.Fatalf("failed guest did not expose Reload: %v", view.Texts())
	}
	if err := view.Click("刷新"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if len(created) != 2 || state.page != created[1] || state.pageGeneration == generation {
		t.Fatalf("Reload did not initialize a new guest: created=%d page=%T generation=%d old=%d", len(created), state.page, state.pageGeneration, generation)
	}
	if oldPage.reloads != 0 || created[1].URL() != target {
		t.Fatalf("Reload reused the dead page: old reloads=%d new URL=%q", oldPage.reloads, created[1].URL())
	}
	if !state.loading || state.notice != (browserNotice{}) || !view.HasText("刷新") || view.HasText("停止") {
		t.Fatalf("new guest UI did not clear failure and retain Reload: loading=%v notice=%+v texts=%v", state.loading, state.notice, view.Texts())
	}
	oldPage.fireFailed(88, "late after reinitialize")
	if state.page != created[1] || !state.loading || state.notice != (browserNotice{}) {
		t.Fatalf("old guest callback affected replacement page: page=%T loading=%v notice=%+v", state.page, state.loading, state.notice)
	}

	path := browserParityEvidencePath("crash-recreated-reload.png")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(file, view.Image()); err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestBrowserRefreshContextMenuUsesUnifiedLoadingState(t *testing.T) {
	a := rightbarFixture(t)
	tab := browserRefreshTab(t, a)
	page := &browserRefreshTestPage{url: "https://context.example/"}
	tab.browser.page = page
	tab.browser.target = page.url
	tab.browser.address = page.url
	tab.browser.notice = browserNotice{message: "stale failure"}
	a.rightbarPanel().selectTab(tab.id)

	view := rightbarPresentationView(a, 1600)
	view.SetLocale("zh-CN")
	view.Frame()
	if err := view.RightClick("浏览器"); err != nil {
		t.Fatal(err)
	}
	hasRefresh := false
	for _, item := range view.Menu() {
		hasRefresh = hasRefresh || item == "刷新"
	}
	if !hasRefresh {
		t.Fatalf("browser context menu omitted Refresh: %v", view.Menu())
	}
	if err := view.Click("刷新"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	assertBrowserRefreshStarted(t, tab, page)
	if !view.HasText("刷新") || view.HasText("停止") {
		t.Fatalf("context-menu reload changed the alpha.2 toolbar: %v", view.Texts())
	}
}

func TestBrowserRefreshFloatingShortcutUsesUnifiedLoadingState(t *testing.T) {
	a := rightbarFixture(t)
	owner := a.rightbarPanelOwner()
	tab := browserRefreshTab(t, a)
	page := &browserRefreshTestPage{url: "https://floating.example/"}
	tab.browser.page = page
	tab.browser.target = page.url
	tab.browser.address = page.url
	tab.browser.notice = browserNotice{message: "stale failure"}
	paneID, err := owner.dock.FloatTab(dockkit.TabID(tab.id), &dockkit.FloatRect{X: 300, Y: 120, Width: 560, Height: 400})
	if err != nil {
		t.Fatal(err)
	}
	window := &rightbarNativeWindow{app: a, owner: owner, pane: paneID, tab: tab}
	window.host = a.newRightbarWindowHost(window)

	view := ui.NewTester(window.view, 600, 450)
	view.SetLocale("zh-CN")
	view.Frame()
	view.KeyAt(ui.Cmd, ui.KeyR)
	view.Frame()
	assertBrowserRefreshStarted(t, tab, page)
	if !view.HasText("刷新") || view.HasText("停止") {
		t.Fatalf("floating browser toolbar changed the alpha.2 Reload control: %v", view.Texts())
	}
}

func TestBrowserBackAndForwardStartLoadingAndClearOldFailure(t *testing.T) {
	for _, tc := range []struct {
		label   string
		back    bool
		forward bool
	}{
		{label: "后退", back: true},
		{label: "前进", forward: true},
	} {
		t.Run(tc.label, func(t *testing.T) {
			a := rightbarFixture(t)
			tab := browserRefreshTab(t, a)
			page := &browserRefreshTestPage{url: "https://history.example/", back: tc.back, forward: tc.forward}
			tab.browser.page = page
			tab.browser.target = page.url
			tab.browser.address = page.url
			tab.browser.notice = browserNotice{message: "stale failure"}
			view := ui.NewTester(func(c *ui.Context) {
				c.SetTheme(workbenchTheme)
				browserPanelToolbar(a, c, &tab.browser)
			}, 1100, 72)
			view.SetLocale("zh-CN")
			view.Frame()
			if err := view.Click(tc.label); err != nil {
				t.Fatal(err)
			}
			view.Frame()
			calls := page.backCalls
			if tc.forward {
				calls = page.forwardCalls
			}
			if calls != 1 || !tab.browser.loading || tab.browser.notice != (browserNotice{}) {
				t.Fatalf("%s state: calls=%d loading=%v notice=%+v", tc.label, calls, tab.browser.loading, tab.browser.notice)
			}
		})
	}
}

func TestBrowserWillNavigateUpdatesLoadingAndRejectsInvalidAddresses(t *testing.T) {
	s := browserPanelState{notice: browserNotice{message: "stale failure"}}
	valid := &mygo.NavigateEvent{URL: "https://linked.example/path"}
	if !s.handleWillNavigate(valid) || valid.DefaultPrevented() {
		t.Fatal("valid in-page navigation was refused")
	}
	if !s.loading || s.notice != (browserNotice{}) {
		t.Fatalf("valid navigation did not clear old failure and start loading: loading=%v notice=%+v", s.loading, s.notice)
	}

	s.loading = false
	invalid := &mygo.NavigateEvent{URL: "file:///private/document"}
	if s.handleWillNavigate(invalid) || !invalid.DefaultPrevented() {
		t.Fatal("unsupported navigation was not prevented")
	}
	if s.loading || s.notice.address != browserFailureProtocol {
		t.Fatalf("invalid navigation changed loading or lost refusal: loading=%v notice=%+v", s.loading, s.notice)
	}
}

func TestBrowserFindClearsHighlightsAndCountsOnEmptyOrFailure(t *testing.T) {
	page := &browserRefreshTestPage{findResult: mygo.FindResult{Matches: 4, Active: 2}}
	s := browserPanelState{page: page, findQuery: "needle"}
	s.applyFindQuery()
	if s.findApplied != "needle" || s.findMatches != 4 || s.findActive != 2 || len(page.finds) != 1 {
		t.Fatalf("find result was not applied: state=%+v calls=%+v", s, page.finds)
	}

	s.findQuery = ""
	s.applyFindQuery()
	if s.findApplied != "" || s.findMatches != 0 || s.findActive != 0 || page.findStops != 1 {
		t.Fatalf("empty query did not stop old highlights and clear results: state=%+v stops=%d", s, page.findStops)
	}

	s.findQuery = "failing query"
	page.findErr = errors.New("find bridge unavailable")
	s.findMatches, s.findActive = 9, 3
	s.applyFindQuery()
	if s.findApplied != "failing query" || s.findMatches != 0 || s.findActive != 0 || page.findStops != 2 {
		t.Fatalf("failed query retained stale highlights or counts: state=%+v stops=%d", s, page.findStops)
	}
}

func TestBrowserFindKeyboardShortcutsNavigateAndDismiss(t *testing.T) {
	page := &browserRefreshTestPage{findResult: mygo.FindResult{Matches: 3, Active: 1}}
	state := browserPanelState{page: page}
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		browserPanelFindShortcut(c, &state)
		if state.findOpen {
			browserPanelFind(c, &state)
		}
	}, 720, 100)
	view.SetLocale("zh-CN")
	view.Frame()
	view.KeyAt(ui.Cmd, ui.KeyF)
	view.Frame()
	if !state.findOpen || !view.HasText("在页面中查找") {
		t.Fatalf("Ctrl+F did not open the find bar: open=%v text=%v", state.findOpen, view.Texts())
	}

	view.Type("fox")
	view.Frame()
	if state.findApplied != "fox" || state.findMatches != 3 || state.findActive != 1 {
		t.Fatalf("typing did not search current page: state=%+v", state)
	}
	view.Key(0, ui.KeyEnter)
	view.Frame()
	if len(page.finds) < 2 || !page.finds[len(page.finds)-1].opts.FindNext || page.finds[len(page.finds)-1].opts.Backward {
		t.Fatalf("Enter did not select next match: %+v", page.finds)
	}
	path := browserParityEvidencePath("find-bar.png")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(file, view.Image()); err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}

	view.Key(ui.Shift, ui.KeyEnter)
	view.Frame()
	if !page.finds[len(page.finds)-1].opts.FindNext || !page.finds[len(page.finds)-1].opts.Backward {
		t.Fatalf("Shift+Enter did not select previous match: %+v", page.finds[len(page.finds)-1])
	}
	view.Key(0, ui.KeyEscape)
	view.Frame()
	if state.findOpen || state.findQuery != "" || state.findMatches != 0 || page.findStops != 1 {
		t.Fatalf("Escape did not close and clear page search: state=%+v stops=%d", state, page.findStops)
	}
}

func TestBrowserZoomButtonsClampAtFiftyAndThreeHundredPercent(t *testing.T) {
	a := rightbarFixture(t)
	tab := browserRefreshTab(t, a)
	page := &browserRefreshTestPage{url: "https://zoom.example/"}
	tab.browser.page = page
	tab.browser.target = page.url
	tab.browser.address = page.url
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		browserPanelToolbar(a, c, &tab.browser)
	}, 1100, 72)
	view.SetLocale("zh-CN")

	for i := 0; i < 20; i++ {
		view.Frame()
		if err := view.Click("放大"); err != nil {
			t.Fatalf("zoom-in click %d: %v", i+1, err)
		}
	}
	if tab.browser.zoom != 3 || browserZoomPercent(tab.browser.zoom) != 300 {
		t.Fatalf("zoom-in limit = %v (%d%%), want 3 (300%%)", tab.browser.zoom, browserZoomPercent(tab.browser.zoom))
	}
	for _, factor := range page.zoom {
		if factor > 3 || factor < 0.5 {
			t.Fatalf("zoom factor escaped bounds: %v", factor)
		}
	}

	for i := 0; i < 25; i++ {
		view.Frame()
		if err := view.Click("缩小"); err != nil {
			t.Fatalf("zoom-out click %d: %v", i+1, err)
		}
	}
	if tab.browser.zoom != 0.5 || browserZoomPercent(tab.browser.zoom) != 50 {
		t.Fatalf("zoom-out limit = %v (%d%%), want 0.5 (50%%)", tab.browser.zoom, browserZoomPercent(tab.browser.zoom))
	}
	for _, factor := range page.zoom {
		if factor > 3 || factor < 0.5 {
			t.Fatalf("zoom factor escaped bounds: %v", factor)
		}
	}
}
