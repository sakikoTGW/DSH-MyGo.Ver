package app

import (
	"net/url"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// Each occurrence owns an untrusted native WebView, its address draft and
// navigation provider, matching BrowserController/BrowserFrame's lifetime.
type browserPage interface {
	LoadURL(string) error
	GoBack()
	GoForward()
	Reload()
	CanGoBack() bool
	CanGoForward() bool
	URL() string
	FindInPage(text string, opts mygo.FindOptions) (mygo.FindResult, error)
	StopFindInPage()
	SetZoomFactor(float64)
}

type browserPageFactory func(*desktop, string) (*mygo.WebView, browserPage, error)

type browserPageEventSource interface {
	OnWillNavigate(func(*mygo.NavigateEvent)) func()
	OnDidNavigate(func(string)) func()
	OnPageTitleUpdated(func(*mygo.TitleEvent)) func()
	OnDidFinishLoad(func()) func()
	OnDidFailLoad(func(*mygo.LoadError)) func()
	OnRenderProcessGone(func(string)) func()
	SetWindowOpenHandler(func(mygo.WindowOpenRequest) *mygo.WindowOptions)
}

// browserPanelState is one browser tab occurrence's live navigation. The
// restore fields are the official per-tab checkpoint (BrowserPersistence.ts:13-45,
// BrowserController.ts:155-157): the last observed address and title, kept for
// the layout persistence that may restore this tab later. Restoring never
// starts a page by itself (BrowserBody.tsx:118-125: the saved address is offered
// behind an explicit action).
type browserPanelState struct {
	address string
	target  string
	title   string
	notice  browserNotice
	loading bool
	closed  bool
	// restoreURL and restoreTitle are the saved checkpoint. A layout restore
	// writes them before the first frame; the body offers the official
	// 上次打开 card instead of loading the address.
	restoreURL     string
	restoreTitle   string
	view           *mygo.WebView
	page           browserPage
	session        *mygo.Session
	owner          *rightbarPanelState
	currentHost    *desktop
	storageReady   bool
	storageWaiting bool
	storageTarget  string
	pageOff        []func()
	pageGeneration uint64
	newPage        browserPageFactory
	off            []func()
	// persist writes this tab's checkpoint into the layout snapshot when the
	// address or title moves; the owning panel is captured at construction.
	persist func()
	// zoom is the page's zoom factor; find is the in-page find bar's state.
	zoom        float32
	findOpen    bool
	findQuery   string
	findApplied string
	findMatches int
	findActive  int
}

func (s *browserPanelState) beginNavigation() {
	if s.closed {
		return
	}
	s.loading = true
	s.clearNotice()
}

func (s *browserPanelState) handleWillNavigate(event *mygo.NavigateEvent) bool {
	if event == nil || s.closed {
		return false
	}
	if _, failure := browserPanelAddress(event.URL); failure != "" {
		event.PreventDefault()
		s.failAddress(failure)
		return false
	}
	s.beginNavigation()
	return true
}

func (s *browserPanelState) clearFind() {
	if s.page != nil {
		s.page.StopFindInPage()
	}
	s.findQuery, s.findApplied = "", ""
	s.findMatches, s.findActive = 0, 0
}

func (s *browserPanelState) applyFindQuery() {
	query := s.findQuery
	s.findApplied = query
	if query == "" || s.page == nil {
		if query == "" && s.page != nil {
			s.page.StopFindInPage()
		}
		s.findMatches, s.findActive = 0, 0
		return
	}
	res, err := s.page.FindInPage(query, mygo.FindOptions{})
	if err != nil {
		s.page.StopFindInPage()
		s.findMatches, s.findActive = 0, 0
		return
	}
	s.findMatches, s.findActive = res.Matches, res.Active
}

func (s *browserPanelState) handleFindTextKey(key ui.TextKey) bool {
	switch {
	case key.Key == ui.KeyEscape && key.Mods == 0:
		s.findOpen = false
		s.clearFind()
		return true
	case key.Key != ui.KeyEnter || key.Mods != 0 && key.Mods != ui.Shift:
		return false
	}
	if s.page == nil {
		return true
	}
	s.findQuery = key.Text()
	if s.findQuery != s.findApplied {
		s.applyFindQuery()
	}
	if s.findQuery == "" {
		return true
	}
	result, err := s.page.FindInPage(s.findQuery, mygo.FindOptions{FindNext: true, Backward: key.Mods == ui.Shift})
	if err != nil {
		s.page.StopFindInPage()
		s.findMatches, s.findActive = 0, 0
	} else {
		s.findMatches, s.findActive = result.Matches, result.Active
	}
	return true
}

func browserZoomStep(zoom float32, delta int) float32 {
	steps := int(zoom*10 + 0.5)
	if steps < 5 {
		steps = 10
	}
	steps += delta
	if steps < 5 {
		steps = 5
	}
	if steps > 30 {
		steps = 30
	}
	return float32(steps) / 10
}

func browserZoomPercent(zoom float32) int {
	return int(zoom*100 + 0.5)
}

// setHost changes only the native carrier. The occurrence keeps the Session
// owner it first acquired, including while the main window selects another one.
// Body builds and successful native moves call this on the UI thread.
func (s *browserPanelState) setHost(host *desktop) {
	if s.closed || host == nil {
		return
	}
	s.currentHost = host
	if s.owner == nil {
		s.owner = host.rightbarPanel()
	}
	if s.persist == nil {
		root, owner := host.rightbarWindowRoot(), s.owner
		s.persist = func() { root.persistRightbarPanel(owner) }
	}
}

// popupOwner resolves the original panel against the current carrier. Popups
// become docked tabs, so their pages belong to the main native window even
// when the originating page is floating. The facade fixes the original owner
// without changing the main window's selected project or Session.
func (s *browserPanelState) popupOwner() (*desktop, *rightbarPanelState) {
	if s.closed || s.currentHost == nil || s.owner == nil {
		return nil, nil
	}
	root, owner := s.currentHost.rightbarWindowRoot(), s.owner
	if root.project.Path == owner.project && root.sessionID == owner.session {
		return root, owner
	}
	w := &rightbarNativeWindow{app: root, owner: owner}
	host := root.newRightbarWindowHost(w)
	host.window = root.window
	return host, owner
}

func (s *browserPanelState) openPopup(raw string) *rightbarTabRecord {
	host, owner := s.popupOwner()
	if host == nil || owner == nil {
		return nil
	}
	if _, failure := browserPanelAddress(raw); failure != "" {
		s.failAddress(failure)
		return nil
	}
	tab := host.openRightbarRecord("browser", "", false)
	if tab != nil {
		tab.browser.navigate(host, raw)
	}
	return tab
}

// browserAddressFailure is why an address was refused before navigation, the
// official BrowserAddressFailure (url.ts:9-13). The copy is looked up at render
// time so a language change carries the notice with it.
type browserAddressFailure string

const (
	browserFailureEmpty       browserAddressFailure = "empty"
	browserFailureInvalid     browserAddressFailure = "invalid"
	browserFailureProtocol    browserAddressFailure = "protocol"
	browserFailureCredentials browserAddressFailure = "credentials"
)

// browserNotice keeps address refusals and load failures independently, matching
// BrowserController.ts:159-160 and BrowserBody.tsx:112-115. The copy comes from
// locales.ts error.* and load.failed*; message is a carrier-level problem.
type browserNotice struct {
	address         browserAddressFailure
	load            bool
	loadCode        int
	loadDescription string
	message         string
}

// line resolves the notice for the current locale, or "" for no notice.
func (n browserNotice) line(c *ui.Context) string {
	switch {
	case n.message != "":
		return n.message
	case n.address != "":
		switch n.address {
		case browserFailureEmpty:
			return officialText(c, "请输入地址。")
		case browserFailureCredentials:
			return officialText(c, "地址不能包含用户名或密码。")
		case browserFailureProtocol:
			return officialText(c, "只支持 HTTP 和 HTTPS 地址；本地文件请使用文档预览。")
		default:
			return officialText(c, "这个地址无效或过长。")
		}
	case n.load:
		if n.loadDescription != "" {
			detail := strings.ReplaceAll(officialText(c, "页面加载失败 ({code}): {description}"), "{code}", strconv.Itoa(n.loadCode))
			return strings.ReplaceAll(detail, "{description}", n.loadDescription)
		}
		return officialText(c, "页面加载失败；请刷新重试或在系统浏览器中打开。")
	}
	return ""
}

func (s *browserPanelState) failAddress(reason browserAddressFailure) {
	s.notice.address, s.notice.message = reason, ""
}

func (s *browserPanelState) failLoad(code int, description string) {
	s.notice.load, s.notice.loadCode, s.notice.loadDescription = true, code, description
	s.notice.message = ""
}

func (s *browserPanelState) clearNotice() { s.notice = browserNotice{} }

func (s *browserPanelState) checkpointChanged() {
	if s.persist != nil && !s.closed {
		s.persist()
	}
}

func (s *browserPanelState) releaseCurrentGuest() (*mygo.WebView, bool) {
	if s.view == nil && s.page == nil {
		return nil, false
	}
	view := s.view
	s.view, s.page = nil, nil
	s.pageGeneration++
	for _, off := range s.pageOff {
		off()
	}
	s.pageOff = nil
	s.findApplied = ""
	s.findMatches, s.findActive = 0, 0
	return view, true
}

func (s *browserPanelState) handleGuestCrash(generation uint64) (*mygo.WebView, bool) {
	if s.closed || generation != s.pageGeneration {
		return nil, false
	}
	view, released := s.releaseCurrentGuest()
	if !released {
		return nil, false
	}
	s.loading = false
	s.failLoad(0, "")
	return view, true
}

func destroyBrowserViewLater(view *mygo.WebView) {
	if view == nil {
		return
	}
	go mygo.RunOnMain(func() {
		if !view.IsDestroyed() {
			view.Destroy()
		}
	})
}

func (s *browserPanelState) bindGuestEvents(view *mygo.WebView, page browserPage, generation uint64) {
	events, ok := page.(browserPageEventSource)
	if !ok {
		return
	}
	changed := func() {
		if !s.closed && s.currentHost != nil {
			s.currentHost.updateRightbarUI(func() {})
		}
	}
	current := func() bool { return !s.closed && s.view == view && s.pageGeneration == generation }
	addOff := func(off func()) { s.pageOff = append(s.pageOff, off) }
	addOff(events.OnWillNavigate(func(event *mygo.NavigateEvent) {
		if !current() {
			return
		}
		s.handleWillNavigate(event)
		changed()
	}))
	addOff(events.OnDidNavigate(func(target string) {
		if !current() || target == "about:blank" {
			return
		}
		normalized, failure := browserPanelAddress(target)
		if failure != "" {
			s.failAddress(failure)
			changed()
			return
		}
		s.target, s.address = normalized, normalized
		s.clearNotice()
		s.observeAddress(normalized)
		s.checkpointChanged()
		changed()
	}))
	addOff(events.OnPageTitleUpdated(func(event *mygo.TitleEvent) {
		// The app window keeps its own title; the observed page title belongs
		// to the tab chip (BrowserTitle.tsx:13-16, ElectronWebViewImpl.ts:219-223).
		event.PreventDefault()
		if current() && s.adoptTitle(event.Title) {
			s.checkpointChanged()
			changed()
		}
	}))
	addOff(events.OnDidFinishLoad(func() {
		if current() {
			s.loading = false
			changed()
		}
	}))
	addOff(events.OnDidFailLoad(func(err *mygo.LoadError) {
		if !current() {
			return
		}
		// A newer navigation cancels the previous one; that is not a failure
		// (ElectronWebViewImpl.ts:178-182 ignores ERR_ABORTED).
		if err.Code == -3 || err.Code == -999 {
			return
		}
		s.loading = false
		s.failLoad(err.Code, err.Description)
		changed()
	}))
	addOff(events.OnRenderProcessGone(func(string) {
		view, released := s.handleGuestCrash(generation)
		if !released {
			return
		}
		changed()
		destroyBrowserViewLater(view)
	}))
	events.SetWindowOpenHandler(func(request mygo.WindowOpenRequest) *mygo.WindowOptions {
		if !current() {
			return nil
		}
		// An approved popup becomes its own Sidebar tab, never a native
		// window (README.zh.md:110; BrowserController.ts:54-59).
		s.openPopup(request.URL)
		changed()
		return nil
	})
}

// dispose releases a tab occurrence; renderer failure uses releaseCurrentGuest
// without closing the retained checkpoint or workspace storage owner.
func (s *browserPanelState) dispose() {
	s.closed = true
	for _, off := range s.off {
		off()
	}
	s.off = nil
	s.storageTarget = ""
	s.storageWaiting = false
	s.newPage = nil
	view, _ := s.releaseCurrentGuest()
	if view != nil && !view.IsDestroyed() {
		view.Destroy()
	}
	s.session, s.persist = nil, nil
	s.currentHost = nil
}

// browserPanelBody is the tab body: the toolbar, the notice line, then the page,
// the saved-address card, or the start copy.
func browserPanelFindShortcut(c *ui.Context, state *browserPanelState) {
	if state.page != nil && c.Shortcut(ui.Cmd, ui.KeyF) {
		state.findOpen = true
	}
}

func browserPanelBody(a *desktop, c *ui.Context) {
	tab := a.rightbarCurrentTab()
	if tab == nil {
		return
	}
	state := &tab.browser
	state.setHost(a)
	browserPanelFindShortcut(c, state)
	// A restored checkpoint names the chip and fills the address bar, as
	// BrowserBody's draft and BrowserTitle read the saved target before a page
	// is requested (BrowserBody.tsx:58-60, BrowserTitle.tsx:15-16). The strip
	// draws before the body, so this also repairs its first-frame fallback.
	if state.page == nil && state.restoreURL != "" {
		if state.title == "" {
			state.title = state.restoreTitle
			if state.title == "" {
				state.title = browserHostName(state.restoreURL)
			}
		}
		if state.address == "" {
			state.address = state.restoreURL
		}
	}
	ui.Column(c).FillWidth().Grow(1).MinHeight(0).Children(func() {
		browserPanelToolbar(a, c, state)
		if state.loading {
			// A thin progress line under the toolbar while the page loads, the
			// desktop counterpart of the official busy state (BrowserBody.tsx:112-129).
			ui.Box(c).Height(2).FillWidth().Shrink(0).Background(c.Theme().Accent.Alpha(.65))
		}
		if state.findOpen {
			browserPanelFind(c, state)
		}
		for _, notice := range []struct {
			value browserNotice
			role  ui.Role
		}{
			{browserNotice{load: state.notice.load, loadCode: state.notice.loadCode, loadDescription: state.notice.loadDescription}, ui.RoleStatus},
			{browserNotice{address: state.notice.address, message: state.notice.message}, ui.RoleAlert},
		} {
			if line := notice.value.line(c); line != "" {
				appText(c, line).Role(notice.role).FillWidth().Shrink(0).Padding(6, 12).FontSize(11).FixedLineHeight(16).
					TextColor(c.Theme().Danger).Background(c.Theme().Danger.Alpha(.08)).Wrap()
			}
		}
		switch {
		case state.view != nil && !state.view.IsDestroyed():
			ui.WebView(c, state.view).FillWidth().Grow(1).MinHeight(0)
		case state.restoreURL != "":
			browserPanelRestore(a, c, state)
		default:
			ui.Column(c).Grow(1).MinHeight(0).FillWidth().Center().Padding(24).Gap(10).Children(func() {
				glyph(c, "globe-outline-regular", 24).TextColor(c.Theme().TextMuted)
				appText(c, officialText(c, "输入 HTTP(S) 地址开始浏览")).FontSize(13).FixedLineHeight(20).TextColor(c.Theme().TextMuted)
			})
		}
	})
}

// browserPanelRestore is the official restore card: the saved title, its URL,
// and the action that loads it (BrowserBody.tsx:118-125, restore.previous and
// restore.action). No page is started until the user asks.
func browserPanelRestore(a *desktop, c *ui.Context, state *browserPanelState) {
	ui.Column(c).Grow(1).MinHeight(0).FillWidth().Center().Padding(24).Gap(10).Children(func() {
		appText(c, officialText(c, "上次打开")).FontSize(12).FixedLineHeight(16).TextColor(c.Theme().TextMuted)
		title := state.restoreTitle
		if title == "" {
			title = state.restoreURL
		}
		appText(c, title).FontSize(13).FixedLineHeight(20).TextColor(c.Theme().Text).Wrap().MaxWidth(360).TextAlign(ui.Center)
		appText(c, state.restoreURL).FontSize(12).FixedLineHeight(17).TextColor(c.Theme().TextMuted).
			Wrap().MaxWidth(360).TextAlign(ui.Center).MaxLines(2).Tooltip(state.restoreURL)
		button := ui.Button(c, officialText(c, "恢复页面")).Height(28).Padding(0, 12).
			Background(c.Theme().Accent).TextColor(c.Theme().AccentText)
		if button.Clicked() {
			state.navigate(a, state.restoreURL)
			c.Invalidate()
		}
	})
}

func browserPanelToolbar(a *desktop, c *ui.Context, state *browserPanelState) {
	externalURL := state.target
	if externalURL == "" {
		externalURL = state.restoreURL
	}
	reloadable := state.target != "" || state.restoreURL != ""
	ui.Row(c).Height(38).FillWidth().Shrink(0).Padding(5, 6).Gap(4).AlignItems(ui.Center).
		BorderWidth(0, 0, .5, 0).BorderColor(c.Theme().Border).Children(func() {
		type tool struct {
			icon, label string
			enabled     bool
			run         func()
		}
		tools := []tool{
			{"chevron-left-outline-regular", "后退", state.page != nil && state.page.CanGoBack(), func() {
				if state.page == nil || !state.page.CanGoBack() {
					return
				}
				state.beginNavigation()
				state.address = state.target
				state.page.GoBack()
			}},
			{"chevron-right-outline-regular", "前进", state.page != nil && state.page.CanGoForward(), func() {
				if state.page == nil || !state.page.CanGoForward() {
					return
				}
				state.beginNavigation()
				state.address = state.target
				state.page.GoForward()
			}},
			{"refresh-outline-regular", "刷新", reloadable, func() {
				a.refreshBrowserPanel(state)
			}},
		}
		for _, tool := range tools {
			tooltip := officialText(c, tool.label)
			if tool.label == "刷新" {
				// BrowserBody.tsx:84-86 names the reload shortcut beside the
				// control, in its tooltip and aria-keyshortcuts.
				tooltip = a.shortcutHint(c, tool.label, "page.refresh")
			}
			button := ui.ButtonBase(c.Key(tool.label)).Size(28, 28).Center().Radius(sessionPanelRowRadius).
				Label(officialText(c, tool.label)).Tooltip(tooltip).Disabled(!tool.enabled).TextColor(c.Theme().TextMuted)
			if tool.label == "刷新" {
				if mods, key, ok := a.shortcutKeyShortcuts("page.refresh"); ok {
					button = button.KeyShortcuts(mods, key)
				}
			}
			if button.Hovered() && tool.enabled {
				button = button.Background(c.Theme().SurfaceHover).TextColor(c.Theme().Text)
			}
			button.Children(func() { glyph(c, tool.icon, 16) })
			if button.Clicked() {
				tool.run()
				c.Invalidate()
			}
		}
		input := ui.TextInput(c, &state.address).Label(officialText(c, "输入 HTTP(S) 地址")).
			Placeholder(officialText(c, "输入 HTTP(S) 地址")).Grow(1).MinWidth(0).Height(28)
		goButton := ui.ButtonBase(c).Size(28, 28).Center().Radius(sessionPanelRowRadius).
			Label(officialText(c, "前往")).Tooltip(officialText(c, "前往")).TextColor(c.Theme().TextMuted)
		// The official go control is the link glyph (BrowserBody.tsx:97).
		goButton.Children(func() { glyph(c, "link-outline-regular", 16) })
		if input.Submitted() || goButton.Clicked() {
			state.navigate(a, state.address)
			c.Invalidate()
		}
		if state.page != nil {
			// Zoom and find controls. The zoom factor persists per tab; the
			// find bar is the in-page search (FindInPage).
			zoom := state.zoom
			if zoom == 0 {
				zoom = 1
			}
			zoomStep := browserZoomStep(zoom, -1)
			zoomOut := ui.ButtonBase(c.Key("browser-zoom-out")).Size(28, 28).Center().Radius(sessionPanelRowRadius).
				Label(officialText(c, "缩小")).Tooltip(strconv.Itoa(browserZoomPercent(zoom)) + "%").Disabled(zoomStep == zoom).TextColor(c.Theme().TextMuted)
			if zoomOut.Hovered() {
				zoomOut = zoomOut.Background(c.Theme().SurfaceHover).TextColor(c.Theme().Text)
			}
			// The official sprite has a plus but no corresponding minus glyph.
			zoomOut.Children(func() { appText(c, "−").FontSize(16).SingleLine() })
			if zoomOut.Clicked() && zoomStep != zoom {
				state.zoom = zoomStep
				state.page.SetZoomFactor(float64(state.zoom))
				c.Invalidate()
			}
			zoomInStep := browserZoomStep(zoom, 1)
			zoomIn := ui.ButtonBase(c.Key("browser-zoom-in")).Size(28, 28).Center().Radius(sessionPanelRowRadius).
				Label(officialText(c, "放大")).Tooltip(strconv.Itoa(browserZoomPercent(zoom)) + "%").Disabled(zoomInStep == zoom).TextColor(c.Theme().TextMuted)
			if zoomIn.Hovered() {
				zoomIn = zoomIn.Background(c.Theme().SurfaceHover).TextColor(c.Theme().Text)
			}
			zoomIn.Children(func() { glyph(c, "plus-outline-regular", 14) })
			if zoomIn.Clicked() && zoomInStep != zoom {
				state.zoom = zoomInStep
				state.page.SetZoomFactor(float64(state.zoom))
				c.Invalidate()
			}
			find := ui.ButtonBase(c.Key("browser-find")).Size(28, 28).Center().Radius(sessionPanelRowRadius).
				Label(officialText(c, "在页面中查找")).Tooltip(officialText(c, "在页面中查找")).TextColor(c.Theme().TextMuted)
			if state.findOpen {
				find = find.Background(c.Theme().SurfaceHover).TextColor(c.Theme().Text)
			}
			find.Children(func() { glyph(c, "search-outline-regular", 16) })
			if find.Clicked() {
				state.findOpen = !state.findOpen
				if !state.findOpen {
					state.clearFind()
				}
				c.Invalidate()
			}
		}
		external := ui.ButtonBase(c).Size(28, 28).Center().Radius(sessionPanelRowRadius).
			Label(officialText(c, "在系统浏览器中打开")).Tooltip(officialText(c, "在系统浏览器中打开")).
			Disabled(externalURL == "").TextColor(c.Theme().TextMuted)
		external.Children(func() { glyph(c, "right-up-outline-regular", 14) })
		a.shelfBrowserLink(c, external, externalURL)
		if external.Clicked() {
			if err := openExternalURL(externalURL); err != nil {
				state.notice = browserNotice{message: err.Error()}
			} else {
				state.clearNotice()
			}
			c.Invalidate()
		}
	})
}

// browserPanelFind is the in-page find bar: the query, the match count, the
// previous/next controls and close. Typing searches as it goes, as the native
// FindInPage does.
func browserPanelFind(c *ui.Context, state *browserPanelState) {
	ui.Row(c).Height(36).FillWidth().Shrink(0).Padding(4, 8).Gap(4).AlignItems(ui.Center).
		BorderWidth(0, 0, .5, 0).BorderColor(c.Theme().Border).Children(func() {
		ui.TextInput(c, &state.findQuery).Label(officialText(c, "在页面中查找")).
			Placeholder(officialText(c, "在页面中查找")).Height(26).Grow(1).MinWidth(0).AutoFocus().OnTextKey(state.handleFindTextKey)
		if state.findQuery != state.findApplied {
			state.applyFindQuery()
			c.Invalidate()
		}
		if state.findQuery != "" {
			count := strconv.Itoa(state.findActive) + "/" + strconv.Itoa(state.findMatches)
			appText(c, count).FontSize(12).FixedLineHeight(17).TextColor(c.Theme().TextMuted).Shrink(0)
		}
		step := func(label, icon string, opts mygo.FindOptions) {
			button := ui.ButtonBase(c).Size(26, 26).Center().Radius(sessionPanelRowRadius).KeepFocus().
				Label(officialText(c, label)).Tooltip(officialText(c, label)).TextColor(c.Theme().TextMuted)
			if button.Hovered() {
				button = button.Background(c.Theme().SurfaceHover).TextColor(c.Theme().Text)
			}
			button.Children(func() { glyph(c, icon, 14) })
			if button.Clicked() && state.page != nil && state.findQuery != "" {
				if res, err := state.page.FindInPage(state.findQuery, opts); err == nil {
					state.findMatches, state.findActive = res.Matches, res.Active
				} else {
					state.findMatches, state.findActive = 0, 0
				}
				c.Invalidate()
			}
		}
		step("上一个", "chevron-up-outline-regular", mygo.FindOptions{FindNext: true, Backward: true})
		step("下一个", "chevron-down-outline-regular", mygo.FindOptions{FindNext: true})
		closeButton := ui.ButtonBase(c).Size(26, 26).Center().Radius(sessionPanelRowRadius).
			Label(officialText(c, "关闭查找")).Tooltip(officialText(c, "关闭查找")).TextColor(c.Theme().TextMuted)
		closeButton.Children(func() { glyph(c, "close-outline-regular", 14) })
		if closeButton.Clicked() {
			state.findOpen = false
			state.clearFind()
			c.Invalidate()
		}
	})
}

func (s *browserPanelState) navigate(a *desktop, raw string) {
	s.setHost(a)
	if s.closed || s.currentHost == nil {
		return
	}
	a = s.currentHost
	target, problem := browserPanelAddress(raw)
	if problem != "" {
		s.failAddress(problem)
		return
	}
	if s.page == nil && !s.storageReady && a.window != nil {
		// Reacquire on explicit retry so a failed keeper can be replaced.
		// The fixed owner determines the partition even if main selection moved.
		scopeHost, _ := s.popupOwner()
		s.session = scopeHost.browserSession()
		s.storageTarget = target
		s.target, s.address, s.loading = target, target, true
		s.clearNotice()
		s.observeAddress(target)
		s.checkpointChanged()
		if s.storageWaiting {
			return
		}
		s.storageWaiting = true
		off := a.whenBrowserSessionReady(s.session, func(err error) {
			if s.closed {
				return
			}
			s.storageWaiting = false
			target := s.storageTarget
			s.storageTarget = ""
			if err != nil {
				s.loading = false
				s.failLoad(0, "")
			} else {
				s.storageReady = true
				s.navigate(s.currentHost, target)
			}
			if host := s.currentHost; host != nil {
				host.invalidateRightbarNativeWindows()
			}
		})
		s.off = append(s.off, off)
		return
	}
	created := s.page == nil
	if created {
		if a.window == nil && s.newPage == nil {
			// The native carrier is missing (unit tests and previews only).
			s.notice = browserNotice{message: "浏览器尚未连接，请重试。"}
			return
		}
		if s.session == nil {
			s.session = a.browserSession()
		}
		var view *mygo.WebView
		var page browserPage
		var err error
		if s.newPage != nil {
			view, page, err = s.newPage(a, target)
		} else {
			view, err = a.window.NewWebView(mygo.WebViewOptions{URL: target, Page: mygo.PageOptions{Untrusted: true, Session: s.session}})
			if err == nil {
				page = view.Page()
			}
		}
		if err != nil || page == nil {
			if view != nil && !view.IsDestroyed() {
				view.Destroy()
			}
			s.loading = false
			s.failLoad(0, "")
			return
		}
		s.view, s.page = view, page
		s.pageGeneration++
		s.bindGuestEvents(view, page, s.pageGeneration)
	}
	s.target, s.address, s.loading = target, target, true
	s.clearNotice()
	s.observeAddress(target)
	s.checkpointChanged()
	// NewWebView starts its initial URL; load again only for an existing page.
	if created {
		return
	}
	if err := s.page.LoadURL(target); err != nil {
		s.loading = false
		s.failLoad(0, "")
	}
}

// observeAddress records the official address checkpoint for a committed
// target: the title provisionally names the host until the page reports one.
func (s *browserPanelState) observeAddress(target string) {
	s.restoreURL = target
	s.title = browserHostName(target)
	s.restoreTitle = s.title
}

// adoptTitle uses the current document title or its hostname, including when a
// page clears its title (alpha.2 ElectronWebViewImpl.ts:219-231).
func (s *browserPanelState) adoptTitle(title string) bool {
	if s.closed {
		return false
	}
	if title == "" {
		title = browserHostName(s.restoreURL)
	}
	if s.title == title && (s.restoreURL == "" || s.restoreTitle == title) {
		return false
	}
	s.title = title
	if s.restoreURL != "" {
		s.restoreTitle = title
	}
	return true
}

// browserSession returns the in-memory partition its workspace's Browser tabs
// share (README.zh.md:110). A hidden native keeper owned by the main window
// retains it even when the workspace has no visible Browser tabs. The app's
// DefaultSession is never used; workspace-less chat Sessions stay isolated.
func (a *desktop) browserSession() *mygo.Session {
	key := strings.TrimSpace(a.project.Path)
	if key == "" {
		key = "session:" + a.sessionID
	} else {
		key = "workspace:" + filepath.Clean(key)
	}
	return browserSessions.session(a.rightbarWindowRoot(), key)
}

// browserHostName is the provisional title: the target's host, as BrowserTitle
// falls back to the navigation target's title (url.ts:53).
func browserHostName(target string) string {
	base, _ := browserPanelSplitSuffix(target)
	if u, err := url.Parse(base); err == nil {
		host := u.Hostname()
		if strings.Contains(host, ":") {
			return "[" + host + "]"
		}
		return host
	}
	return ""
}

// browserSchemePrefix and browserPortOnly implement the official scheme test
// (url.ts:36): a scheme-like prefix is not a scheme when what follows the
// colon is a port only.
var (
	browserSchemePrefix = regexp.MustCompile("^[A-Za-z][A-Za-z\\d+.-]*:")
	browserPortOnly     = regexp.MustCompile("^\\d+([/?#]|$)")
)

// browserPanelAddress follows alpha.2 url.ts:25-44's HTTP(S) allowlist,
// nonempty credentials refusal and bare-host/port handling. HTTP(S) separators,
// dot segments, root paths, ports and query/fragment encoding match the pinned
// href, including domain-to-ASCII and special-IP normalization. This native
// build has no HTTP application origin, so the application-origin rule does not
// apply.
func browserPanelAddress(raw string) (string, browserAddressFailure) {
	return browserPanelParseAddress(raw, true)
}

// Only persistence's exact canonical comparison may omit the input length gate.
func browserPanelParseAddress(raw string, enforceInputLimit bool) (string, browserAddressFailure) {
	value := strings.TrimFunc(raw, browserAddressTrimSpace)
	if value == "" {
		return "", browserFailureEmpty
	}
	if enforceInputLimit {
		units := 0
		for _, r := range value {
			units += utf16.RuneLen(r)
			if units > 16*1024 {
				return "", browserFailureInvalid
			}
		}
	}
	explicit := false
	if prefix := browserSchemePrefix.FindStringIndex(value); prefix != nil {
		explicit = !browserPortOnly.MatchString(value[prefix[1]:])
	}
	if !explicit {
		value = "https://" + value
	}
	base, suffix := browserPanelSplitSuffix(value)
	normalizedHost, validHost := browserPanelNormalizeHostInput(browserPanelHTTPSeparators(base))
	if !validHost {
		return "", browserFailureInvalid
	}
	parsed, err := url.Parse(normalizedHost)
	if err != nil {
		return "", browserFailureInvalid
	}
	if !browserPanelNormalizePort(parsed) {
		return "", browserFailureInvalid
	}
	if parsed.User != nil {
		password, _ := parsed.User.Password()
		if parsed.User.Username() != "" || password != "" {
			return "", browserFailureCredentials
		}
		parsed.User = nil
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "https" && scheme != "http" {
		return "", browserFailureProtocol
	}
	if parsed.Hostname() == "" || strings.ContainsAny(parsed.Host, " \t\r\n") {
		return "", browserFailureInvalid
	}
	// WHATWG URL lowercases the scheme and host (url.ts:47-53 returns
	// url.href); the path keeps its case.
	parsed.Scheme = scheme
	parsed.Host = strings.ToLower(parsed.Host)
	if !browserPanelNormalizePath(parsed) {
		return "", browserFailureInvalid
	}
	if parsed.Path == "" {
		parsed.Path = "/"
	}
	return suffix.appendTo(parsed.String()), ""
}

// browserAddressTrimSpace shares the composer's ECMAScript whitespace class.
func browserAddressTrimSpace(r rune) bool {
	return composerWhitespace(r)
}

// browserPanelNormalizePort matches HTTP(S) URL.href's decimal port encoding.
// It changes only Host; existing path, query, fragment and userinfo stay intact.
func browserPanelNormalizePort(target *url.URL) bool {
	if target.Scheme != "http" && target.Scheme != "https" {
		return true
	}
	port := target.Port()
	if port == "" {
		target.Host = strings.TrimSuffix(target.Host, ":")
		return true
	}
	number, err := strconv.ParseUint(port, 10, 16)
	if err != nil {
		return false
	}
	host := strings.TrimSuffix(target.Host, ":"+port)
	if target.Scheme == "http" && number == 80 || target.Scheme == "https" && number == 443 {
		target.Host = host
	} else {
		target.Host = host + ":" + strconv.FormatUint(number, 10)
	}
	return true
}

// browserPanelURL keeps the earlier address entry point for callers that only
// need the Chinese refusal text.
func browserPanelURL(raw string) (string, string) {
	target, failure := browserPanelAddress(raw)
	if failure == "" {
		return target, ""
	}
	switch failure {
	case browserFailureEmpty:
		return "", "请输入地址。"
	case browserFailureCredentials:
		return "", "地址不能包含用户名或密码。"
	case browserFailureProtocol:
		return "", "只支持 HTTP 和 HTTPS 地址；本地文件请使用文档预览。"
	}
	return "", "这个地址无效或过长。"
}

func init() {
	registerRightbarTab(rightbarTabDefinition{Kind: "browser", ID: "@deepseek-ai/dsh-client-ui-sidebar-browser", Title: "浏览器", Order: 30,
		Priority: "builtin", Multiple: true, GuideTitle: "浏览器", GuideDescription: "浏览网页", Body: browserPanelBody})
}
