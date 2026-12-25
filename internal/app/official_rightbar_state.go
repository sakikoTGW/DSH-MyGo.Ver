package app

import (
	"path/filepath"
	"strings"

	"dsh-mygo/internal/features/rightbar/dockkit"
	"dsh-mygo/internal/plugins/nativeplugin"
	"github.com/egoist/mygo/ui"
)

type rightbarDesktopState struct {
	sessions  map[string]*rightbarPanelState
	windows   map[rightbarNativeWindowKey]*rightbarNativeWindow
	returning *rightbarNativeWindow // current native move preview, owned by the main UI thread
	rendering *rightbarTabRecord    // render scope belongs to this window, never the shared layout
}

type rightbarTabRecord struct {
	id                 string
	kind               string
	resource           string
	title              string
	navigationAddress  string
	navigationParams   any
	navigationRevision uint64
	lifetime           *nativeplugin.LifetimeSignal
	pluginActions      *nativeSidebarTabActionsFace
	browser            browserPanelState
	terminal           terminalPanelState
	document           documentPreviewState
	guidePanel         *rightbarPanelState
	filesPane          *nativeWorkspaceSession // navigator preview follows this occurrence between windows
}

func (s *rightbarPanelState) record(id string) *rightbarTabRecord {
	for _, tab := range s.tabs {
		if tab.id == id {
			return tab
		}
	}
	return nil
}

// activeID and tab are compatibility projections; the surface owns selection.
func (s *rightbarPanelState) projectDockSelection() {
	if s.dock == nil {
		return
	}
	layout := s.dock.Layout()
	pane, err := dockkit.GetPane(layout, layout.ActivePaneID.NodeID())
	s.activeID, s.tab = "", ""
	if err == nil {
		s.activeID = string(pane.ActiveTabID)
		if tab := s.record(s.activeID); tab != nil {
			s.tab = tab.kind
		}
	}
}

func (s *rightbarPanelState) active() *rightbarTabRecord {
	s.projectDockSelection()
	return s.record(s.activeID)
}

func (s *rightbarPanelState) selectTab(id string) bool {
	tab := s.record(id)
	if tab == nil {
		return false
	}
	if s.dock != nil {
		if err := s.dock.FocusTab(dockkit.TabID(id)); err != nil {
			return false
		}
	}
	s.activeID, s.tab = id, tab.kind
	return true
}

func (a *desktop) rightbarCurrentTab() *rightbarTabRecord {
	if a.rightbar.rendering != nil {
		return a.rightbar.rendering
	}
	state := a.rightbarPanelOwner()
	if w := a.detachedRightbar; w != nil && state.dock != nil {
		if pane, err := dockkit.GetPane(state.dock.Layout(), w.pane.NodeID()); err == nil {
			return state.record(string(pane.ActiveTabID))
		}
		return nil
	}
	if state.dock != nil {
		if id, err := state.dock.ActiveDockPaneID(); err == nil {
			if pane, err := dockkit.GetPane(state.dock.Layout(), id.NodeID()); err == nil {
				return state.record(string(pane.ActiveTabID))
			}
		}
		return nil
	}
	return state.active()
}

func (a *desktop) openRightbarRecord(kind, resource string, replaceGuide bool) *rightbarTabRecord {
	state := a.rightbarPanelOwner()
	surface := a.rightbarDockSurface(state)
	def, ok := rightbarTab(kind)
	if !ok {
		return nil
	}
	paneID, err := surface.ActiveDockPaneID()
	if err != nil {
		return nil
	}
	guide := a.rightbarCurrentTab()
	// A guide replaces itself in the pane that rendered it. Native tool
	// windows keep their own pane even when another window owns selection.
	if replaceGuide && guide != nil && guide.kind == "guide" {
		if source, err := dockkit.FindTabPane(surface.Layout(), dockkit.TabID(guide.id)); err == nil {
			paneID = source.ID
		}
	}
	pane, _ := dockkit.GetPane(surface.Layout(), paneID.NodeID())
	for _, tab := range state.tabs {
		same := tab.kind == kind && (resource != "" && tab.resource == resource || resource == "" && tab.resource == "" && !def.Multiple)
		// Default pages are unique inside each docked pane. Resources reveal across panes.
		if resource == "" && !def.Multiple {
			host, e := dockkit.FindTabPane(surface.Layout(), dockkit.TabID(tab.id))
			same = same && e == nil && host.ID == paneID
		}
		if same {
			state.selectTab(tab.id)
			if replaceGuide && guide != nil && guide.kind == "guide" && guide != tab {
				a.removeRightbarRecord(state, guide.id)
			}
			a.rightbarDockCommit(state)
			if mygoExtras && kind == "text" {
				a.rememberSearchFile(resource)
			}
			return tab
		}
	}
	id := state.minter.Next("tab")
	tab := &rightbarTabRecord{id: id, kind: kind, resource: resource, document: documentPreviewState{wrap: true}}
	index := len(pane.Tabs)
	if replaceGuide && guide != nil && guide.kind == "guide" {
		for i, tid := range pane.Tabs {
			if string(tid) == guide.id {
				index = i
				break
			}
		}
	}
	if pane.Host == dockkit.HostFloat && replaceGuide && guide != nil && guide.kind == "guide" {
		if err := a.replaceFloatingRightbarTab(state, pane, guide, tab); err != nil {
			return nil
		}
	} else {
		if err := surface.OpenTab(paneID, dockkit.TabRecord{ID: dockkit.TabID(id), Kind: kind, ContentID: rightbarDockRecordContentID(tab)}, index); err != nil {
			return nil
		}
		state.tabs = append(state.tabs, tab)
		if replaceGuide && guide != nil && guide.kind == "guide" {
			a.removeRightbarRecord(state, guide.id)
		}
	}
	state.selectTab(id)
	a.rightbarDockCommit(state)
	if mygoExtras && kind == "text" {
		a.rememberSearchFile(resource)
	}
	return tab
}

func (a *desktop) removeRightbarRecord(state *rightbarPanelState, id string) bool {
	for i, tab := range state.tabs {
		if tab.id != id {
			continue
		}
		if service := a.nativePlugins.Rightbar; service != nil {
			kind := strings.TrimPrefix(tab.kind, nativePluginRightbarKind+":")
			if handler := service.closeHandlers[kind]; handler != nil {
				if err := handler(state.session, service.tabRecord(tab)); err != nil {
					a.notice = err.Error()
					return false
				}
			}
		}
		if tab.kind == "terminal" && !a.closeRightbarTerminalRecord(state, tab) {
			return false
		}
		var filesPaneID string
		if state.dock != nil {
			if tab.kind == "files" {
				if pane, err := dockkit.FindTabPane(state.dock.Layout(), dockkit.TabID(id)); err == nil {
					filesPaneID = string(pane.ID)
				}
			}
			if err := state.dock.CloseTab(dockkit.TabID(id)); err != nil {
				return false
			}
			state.dock.Settle()
		}
		if service := a.nativePlugins.Rightbar; service != nil {
			delete(service.commands, nativeSidebarOccurrence{state, tab})
		}
		if tab.lifetime != nil {
			tab.lifetime.Abort("tab closed")
		}
		if service := a.nativePlugins.Rightbar; service != nil && service.tabDomain != nil {
			service.tabDomain.releaseRecord(state, tab)
		}
		tab.browser.dispose()
		tab.document.closeHTML()
		tab.document.revision++
		state.tabs = append(state.tabs[:i], state.tabs[i+1:]...)
		state.projectDockSelection()
		if tab.kind == "files" || tab.kind == "text" {
			a.closeSidebarFiles(state, tab.id, filesPaneID)
		}
		return true
	}
	return false
}

// finishRightbarTerminalClose runs on the UI thread after the Host confirms
// explicit closure. The user may have changed Session or workspace meanwhile.
func (a *desktop) finishRightbarTerminalClose(owner *rightbarPanelState, tabID string) {
	if owner == nil || !a.removeRightbarRecord(owner, tabID) {
		return
	}
	a.commitRightbarTabClose(owner)
}

// User gestures, extension commands and confirmed terminal closes share the
// same last-tab behavior. The owner may belong to a background session.
func (a *desktop) commitRightbarTabClose(owner *rightbarPanelState) {
	if owner.dock == nil {
		return
	}
	layout := owner.dock.Layout()
	for _, pid := range dockkit.DockPaneIDs(layout) {
		if pane, err := dockkit.GetPane(layout, pid.NodeID()); err != nil || len(pane.Tabs) > 0 {
			a.rightbarDockCommit(owner)
			return
		}
	}
	owner.dock.SetMode(dockkit.ModePush)
	owner.dock.SetExpanded(false)
	if a.nativeWorkspace.project == owner.project {
		if pane := a.nativeWorkspace.sessions[owner.session]; pane != nil {
			pane.open = false
		}
	}
	a.rightbarDockCommit(owner)
}

func (a *desktop) rightbarCloseTab(c *ui.Context, id string) {
	state := a.rightbarPanelOwner()
	if !rightbarDockCanClose(state, id) {
		// Closing the last docked guide hides the pane and keeps its restart point.
		if tab := state.record(id); tab != nil && tab.kind == "guide" {
			a.rightbarClosePane(c)
		}
		return
	}
	a.closeGenuiPanelTab(state, id)
	if a.removeRightbarRecord(state, id) {
		a.commitRightbarTabClose(state)
		c.Invalidate()
	}
}

func (a *desktop) rightbarRecordTitle(c *ui.Context, tab *rightbarTabRecord) string {
	if tab.kind == "browser" && tab.browser.title != "" {
		return tab.browser.title
	}
	if tab.kind == "terminal" && tab.terminal.title != "" {
		return tab.terminal.title
	}
	if tab.kind == "text" && tab.resource != "" {
		return filepath.Base(tab.resource)
	}
	def, ok := rightbarTab(tab.kind)
	if !ok {
		return tab.kind
	}
	if def.RetainText != nil {
		previous := a.rightbar.rendering
		a.rightbar.rendering = tab
		defer func() { a.rightbar.rendering = previous }()
		return def.RetainText(a, c)
	}
	if tab.title != "" {
		return tab.title
	}
	return officialText(c, def.Title)
}

// Closing the desktop releases resources without replacing saved layouts.
func (a *desktop) disposeRightbar() {
	for _, state := range a.rightbar.sessions {
		a.persistRightbarPanel(state)
		for _, tab := range state.tabs {
			if tab.lifetime != nil {
				tab.lifetime.Abort("desktop closed")
			}
			tab.browser.dispose()
			a.detachTerminalRecord(tab)
			tab.document.closeHTML()
			tab.document.revision++
		}
	}
	if service := a.nativePlugins.Rightbar; service != nil && service.tabDomain != nil {
		service.tabDomain.dispose()
	}
	a.rightbar.sessions = nil
}
