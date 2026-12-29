package app

import (
	"fmt"
	"math"

	"dsh-mygo/internal/core/workspace"
	"dsh-mygo/internal/features/rightbar/dockkit"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// Floating layout nodes retain the same records as the dock. Their presentation
// is a native window, with screen coordinates independent of the main surface.
type rightbarNativeWindowKey struct {
	owner *rightbarPanelState
	pane  dockkit.PaneID
}

type rightbarNativeWindow struct {
	app      *desktop
	owner    *rightbarPanelState
	pane     dockkit.PaneID
	tab      *rightbarTabRecord
	window   *mygo.Window
	host     *desktop
	closing  bool
	quitting bool
	off      []func()
	queued   bool
	title    string
	bounds   mygo.Rectangle
}

func (a *desktop) rightbarWindowRoot() *desktop {
	if a.detachedRightbar != nil {
		return a.detachedRightbar.app
	}
	return a
}

// Never copy desktop: it owns mutexes and runtime lifetimes. This small,
// stable renderer captures the pane's project and Session while sharing the
// actual records, connection and registries with the application's owner.
func (a *desktop) newRightbarWindowHost(w *rightbarNativeWindow) *desktop {
	root := a.rightbarWindowRoot()
	project := workspace.Project{Path: w.owner.project}
	if root.project.Path == project.Path {
		project = root.project
	} else {
		for _, p := range root.projects {
			if p.Path == project.Path {
				project = p
				break
			}
		}
	}
	host := &desktop{
		ctx: root.ctx, store: root.store, stateDir: root.stateDir, runtimeDir: root.runtimeDir, node: root.node,
		isolateWorkspaces: root.isolateWorkspaces,
		memoryPlugin:      root.memoryPlugin,
		project:           project, sessionID: w.owner.session, sessionTitle: root.sessionTitle,
		rightbar: root.rightbar, detachedRightbar: w, runtimes: root.runtimes,
		nativeWorkspaces: root.nativeWorkspaces, nativeUiSession: root.nativeUiSession,
		sidebarFiles: root.sidebarFiles, contextMenus: root.contextMenus, bridge: root.bridge,
		nativeTheme: root.nativeTheme, nativeResources: root.nativeResources, nativeConfigForms: root.nativeConfigForms,
		markdownOptions: root.markdownOptions, images: root.images, imagePending: root.imagePending, imageErrors: root.imageErrors,
		settings: root.settings, hostDisplay: root.hostDisplay, hostDisplayLoaded: root.hostDisplayLoaded,
		nativePlugins: root.nativePlugins,
	}
	// The layout registry is shared, but a new host must not inherit the
	// source window's in-progress frame or its selected occurrence.
	host.rightbar.rendering = nil
	if runtime := root.runtimes[w.owner.project]; runtime != nil {
		host.client = runtime.client
	} else if root.project.Path == w.owner.project {
		host.client = root.client
	}
	if root.nativeWorkspace.project == w.owner.project {
		host.nativeWorkspace = root.nativeWorkspace
	} else {
		host.nativeWorkspace = nativeWorkspaceState{project: w.owner.project, sessions: map[string]*nativeWorkspaceSession{}}
	}
	if host.nativeWorkspace.sessions == nil {
		host.nativeWorkspace.sessions = map[string]*nativeWorkspaceSession{}
	}
	if host.nativeWorkspace.sessions[w.owner.session] == nil {
		host.nativeWorkspace.sessions[w.owner.session] = &nativeWorkspaceSession{id: w.owner.session, open: w.owner.dock.Expanded()}
	}
	host.initNativeRightbarWindowPluginFacade(root)
	return host
}

func validRightbarNativeWindowBounds(b mygo.Rectangle) bool {
	return b.Width >= 400 && b.Width <= 16384 && b.Height >= 300 && b.Height <= 16384 && b.X >= -(1<<20) && b.X <= 1<<20 && b.Y >= -(1<<20) && b.Y <= 1<<20
}

func rightbarNativeWindowRect(main mygo.Rectangle, rect dockkit.FloatRect, zoom float64) mygo.Rectangle {
	if zoom < .5 || zoom > 2 || math.IsNaN(zoom) {
		zoom = 1
	}
	return mygo.Rectangle{X: main.X + int(rect.X*zoom), Y: main.Y + int(rect.Y*zoom), Width: max(400, int(rect.Width*zoom)), Height: max(300, int(rect.Height*zoom))}
}

func (a *desktop) openRightbarNativeWindow(owner *rightbarPanelState, paneID dockkit.PaneID, rect *dockkit.FloatRect) {
	root := a.rightbarWindowRoot()
	if root.window == nil || root.window.IsDestroyed() || owner == nil || owner.dock == nil {
		return
	}
	key := rightbarNativeWindowKey{owner, paneID}
	if root.rightbar.windows == nil {
		root.rightbar.windows = map[rightbarNativeWindowKey]*rightbarNativeWindow{}
	}
	if root.rightbar.windows[key] != nil {
		return // rebuilding the main frame must never steal a tool window's focus
	}
	pane, err := dockkit.GetPane(owner.dock.Layout(), paneID.NodeID())
	if err != nil || pane.Host != dockkit.HostFloat || pane.Rect == nil {
		return
	}
	point := *pane.Rect
	if rect != nil {
		point = *rect
	}
	w := &rightbarNativeWindow{app: root, owner: owner, pane: paneID, tab: owner.record(string(pane.ActiveTabID))}
	w.host = root.newRightbarWindowHost(w)
	w.bounds = rightbarNativeWindowRect(root.window.Bounds(), point, root.hostDisplay.Zoom)
	if saved, ok := owner.windowBounds[paneID]; ok {
		w.bounds = saved
	}
	root.rightbar.windows[key] = w
	// UI build callbacks cannot replace their own surface while laying out.
	// Queue native creation after the current frame/drag has been committed.
	go mygo.RunOnMain(w.create)
}

func (w *rightbarNativeWindow) create() {
	if w.closing || w.app.window == nil || w.app.window.IsDestroyed() {
		return
	}
	pane, err := dockkit.GetPane(w.owner.dock.Layout(), w.pane.NodeID())
	if err != nil || pane.Host != dockkit.HostFloat {
		w.closeHost()
		return
	}
	// An unplugged monitor must not strand a restored tool window off screen.
	if area := mygo.Screen.DisplayMatching(w.bounds).WorkArea; area.Width > 0 && area.Height > 0 {
		w.bounds.Width = max(400, min(w.bounds.Width, area.Width))
		w.bounds.Height = max(300, min(w.bounds.Height, area.Height))
		w.bounds.X = max(area.X, min(w.bounds.X, area.X+area.Width-w.bounds.Width))
		w.bounds.Y = max(area.Y, min(w.bounds.Y, area.Y+area.Height-w.bounds.Height))
	}
	w.window = mygo.NewWindow(mygo.WindowOptions{
		Title: desktopProductName, X: w.bounds.X, Y: w.bounds.Y, Width: w.bounds.Width, Height: w.bounds.Height, MinWidth: 400, MinHeight: 300,
		// A detached pane is an independent application window. An owner on Windows
		// suppresses its taskbar entry and strands it after minimizing.
		BackgroundColor: "#1b1b1c", Content: ui.View(w.view),
		Page: mygo.PageOptions{DevTools: mygo.DevToolsEnabled},
	})
	w.host.window = w.window
	if tab := w.owner.record(string(pane.ActiveTabID)); tab != nil {
		if err := w.moveBrowser(tab, w.window); err != nil {
			w.owner.dockUI.error = err.Error()
			_ = w.owner.dock.DockPane(w.pane, nil)
			w.app.rightbarDockCommit(w.owner)
			w.closeHost()
			return
		}
	}
	w.window.OnMove(w.rememberBounds)
	w.window.OnResize(w.rememberBounds)
	w.rememberBounds()
	if off, err := w.installReturnDrag(); err == nil {
		w.off = append(w.off, off)
	} else {
		w.owner.dockUI.error = err.Error()
	}
	// Independent windows still share the application lifetime. Hiding the main
	// window leaves them usable; destroying it closes their native hosts.
	w.off = append(w.off, w.app.window.OnClosed(w.closeHost))
	w.window.OnFocus(func() {
		if w.closing {
			return
		}
		if changed, _ := w.owner.dock.FocusPane(w.pane); changed {
			w.app.rightbarDockCommit(w.owner)
		}
	})
	w.off = append(w.off, mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) { w.quitting = true }), mygo.App.OnQuitCanceled(func() { w.quitting = false }))
	w.window.OnClose(func(e *mygo.CloseEvent) {
		if w.closing || w.quitting || shellWindow.quitting() || w.app.window.IsDestroyed() {
			return
		}
		e.PreventDefault()
		// Let plugins/terminal veto or finish their asynchronous explicit close.
		if pane, err := dockkit.GetPane(w.owner.dock.Layout(), w.pane.NodeID()); err == nil {
			if w.host.removeRightbarRecord(w.owner, string(pane.ActiveTabID)) {
				w.app.rightbarDockCommit(w.owner)
				go mygo.RunOnMain(w.closeHost)
			}
		}
	})
	w.window.OnClosed(func() {
		for _, off := range w.off {
			off()
		}
		w.off = nil
		w.closing = true
		w.host.window = w.app.window // pending callbacks can still settle on the UI owner
		delete(w.app.rightbar.windows, rightbarNativeWindowKey{w.owner, w.pane})
		w.app.window.Invalidate()
	})
	w.app.window.Invalidate()
}

func (w *rightbarNativeWindow) moveBrowser(tab *rightbarTabRecord, dst *mygo.Window) error {
	if tab.kind != "browser" {
		return nil
	}
	if view := tab.browser.view; view != nil && !view.IsDestroyed() {
		if err := mygo.MoveWebView(view, dst); err != nil {
			return fmt.Errorf("move browser to separate window: %w", err)
		}
	}
	w.host.window = dst
	tab.browser.setHost(w.host)
	return nil
}

func (w *rightbarNativeWindow) rememberBounds() {
	if w.closing || w.window == nil || w.window.IsMinimized() {
		return
	}
	bounds := w.window.Bounds()
	if !validRightbarNativeWindowBounds(bounds) || bounds == w.owner.windowBounds[w.pane] {
		return
	}
	w.bounds = bounds
	if w.owner.windowBounds == nil {
		w.owner.windowBounds = map[dockkit.PaneID]mygo.Rectangle{}
	}
	w.owner.windowBounds[w.pane] = bounds
	w.app.persistRightbarPanel(w.owner)
}

func (w *rightbarNativeWindow) dock() {
	if w.closing || w.owner.dock == nil {
		return
	}
	pane, err := dockkit.GetPane(w.owner.dock.Layout(), w.pane.NodeID())
	if err != nil {
		return
	}
	tab := w.owner.record(string(pane.ActiveTabID))
	if tab == nil {
		return
	}
	// Transfer the exact live WebView before destroying its old native host.
	if err = w.moveBrowser(tab, w.app.window); err == nil {
		err = w.owner.dock.DockPaneHome(w.pane)
	}
	if err != nil {
		w.owner.dockUI.error = err.Error()
		if w.window != nil {
			w.window.Invalidate()
		}
		return
	}
	delete(w.owner.windowBounds, w.pane)
	w.owner.dock.Settle()
	w.owner.dock.SetExpanded(true)
	if native := w.host.nativeWorkspace.sessions[w.owner.session]; native != nil {
		native.open = true
	}
	if w.app.nativeWorkspace.project == w.owner.project {
		if native := w.app.nativeWorkspace.sessions[w.owner.session]; native != nil {
			native.open = true
		}
	}
	w.app.rightbarDockCommit(w.owner)
	// A former owner relationship used to hand focus back implicitly. Do this
	// explicitly before destroying the independent host so the returned content
	// immediately receives input, without changing the selected conversation.
	if main := w.app.window; main != nil && !main.IsDestroyed() {
		main.Show()
		main.Focus()
	}
	w.closeHost()
}

func (w *rightbarNativeWindow) closeHost() {
	if w.closing {
		return
	}
	w.closing = true
	w.setReturnHover(false)
	w.host.window = w.app.window
	w.host.disposeBrowserStorage()
	delete(w.app.rightbar.windows, rightbarNativeWindowKey{w.owner, w.pane})
	if w.window != nil && !w.window.IsDestroyed() {
		w.window.Destroy()
	}
	if w.app.window != nil {
		w.app.window.Invalidate()
	}
}

// The main window outlives every tool window. Pending work may finish after a
// pane is docked or closed; its owner still settles on the same UI thread.
func (a *desktop) updateRightbarUI(fn func()) {
	root := a.rightbarWindowRoot()
	if root.window == nil {
		fn()
		return
	}
	root.window.Update(func() { fn(); root.invalidateRightbarNativeWindows() })
}

func (a *desktop) invalidateRightbarNativeWindows() {
	root := a.rightbarWindowRoot()
	if root.window != nil {
		root.window.Invalidate()
	}
	for _, w := range root.rightbar.windows {
		if w.window != nil && !w.closing {
			w.window.Invalidate()
		}
	}
}

func (a *desktop) syncRightbarNativeWindows() {
	root := a.rightbarWindowRoot()
	for _, w := range root.rightbar.windows {
		pane, err := dockkit.GetPane(w.owner.dock.Layout(), w.pane.NodeID())
		if err != nil || pane.Host != dockkit.HostFloat {
			// API/undo moves keep their same resource, just as the dock button does.
			if w.tab != nil && w.owner.record(w.tab.id) == w.tab {
				if err := w.moveBrowser(w.tab, root.window); err != nil {
					w.owner.dockUI.error = err.Error()
					continue
				}
			}
			if !w.queued {
				w.queued = true
				go mygo.RunOnMain(w.closeHost)
			}
		}
	}
	if root.nativeMainPanelKey != "" || root.sessionID == "" {
		return
	}
	owner := root.rightbarPanelOwner()
	for _, id := range append([]dockkit.PaneID(nil), root.rightbarDockSurface(owner).Layout().Floats...) {
		root.openRightbarNativeWindow(owner, id, nil)
	}
}

func (w *rightbarNativeWindow) view(c *ui.Context) {
	a := w.host
	if w.app.window != nil && a.window == nil {
		return
	} // native creation has not assigned the new host yet
	restorePluginScope := a.enterNativeRightbarPluginCommandScope()
	defer restorePluginScope()
	// Theme, language and zoom follow the app; project/session identity never does.
	a.settings = w.app.settings
	a.hostDisplay, a.hostDisplayLoaded = w.app.hostDisplay, w.app.hostDisplayLoaded
	// Reconnects replace SDK clients without replacing the retained pane owner.
	a.client = nil
	if runtime := w.app.runtimes[w.owner.project]; runtime != nil {
		a.client = runtime.client
	} else if w.app.project.Path == w.owner.project {
		a.client = w.app.client
	}
	c.SetMenuPresentation(ui.PopoverMenus)
	c.SetTheme(workbenchTheme)
	a.applyClientPreferences(c)
	a.applyHostDisplayPreferences(c)
	a.pocketInput = pocketInputRect(ui.FocusedTextBounds(c), c.Zoom())
	c.Root().Background(c.Theme().Background).Font(c.Theme().Font).FontSize(c.Theme().FontSize).Lang(a.settings.locale)
	a.nativeSidebarCaptureContext(c)
	pane, err := dockkit.GetPane(w.owner.dock.Layout(), w.pane.NodeID())
	if err != nil || pane.Host != dockkit.HostFloat || w.closing {
		return
	}
	tab := w.owner.record(string(pane.ActiveTabID))
	if tab == nil {
		return
	}
	// Replacement keeps the pane identity but changes its retained occurrence.
	w.tab = tab
	title := a.rightbarRecordTitle(c, tab) + " · " + desktopProductName
	if title != w.title && w.window != nil {
		w.title = title
		w.window.SetTitle(title)
	}
	if c.Shortcut(ui.Cmd, ui.KeyW) {
		a.rightbarCloseTab(c, tab.id)
		w.app.syncRightbarNativeWindows()
		return
	}
	if c.Shortcut(ui.Cmd, ui.KeyR) && tab.kind == "browser" && a.refreshBrowserPanel(&tab.browser) {
		c.Invalidate()
	}
	width, _ := c.Size()
	ui.Column(c.Key("detached-rightbar")).Label("dock-float-" + string(w.pane)).Bind(rightbarCommandHandle(w.owner, w.pane, width)).Focusable().Fill().AlignItems(ui.Stretch).Children(func() {
		ui.Row(c.Key("toolbar")).Label("dock-float-grip-"+string(w.pane)).Tooltip(rightbarCopy(c, "拖回主窗口以返回原对话", "Drag to the main window to return to the original conversation")).Height(44).Shrink(0).FillWidth().Padding(6, 10).Gap(8).AlignItems(ui.Center).DragWindow().Children(func() {
			a.rightbarTabIcon(c, tab)
			appText(c, a.rightbarRecordTitle(c, tab)).FontSize(13).SingleLine().Grow(1).MinWidth(0)
			if rightbarDockButton(c, "dock", rightbarCopy(c, "停靠面板", "Dock panel"), "panel-left-outline-regular", false).Clicked() {
				go mygo.RunOnMain(w.dock)
			}
		})
		horizontalRule(c)
		ui.Column(c.Key("content")).FillWidth().Grow(1).MinHeight(0).Clip().Children(func() { a.rightbarDrawRecord(c, w.owner, tab) })
		if w.owner.dockUI.error != "" {
			appText(c, w.owner.dockUI.error).FontSize(12).TextColor(c.Theme().Danger).Padding(8)
		}
	})
}
