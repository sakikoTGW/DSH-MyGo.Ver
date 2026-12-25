package app

import (
	"dsh-mygo/internal/features/rightbar/dockkit"
	"github.com/egoist/mygo/ui"
)

// Commands resolve actual committed focus, including descendants and native
// browser/terminal surfaces, before this frame builds the pane again.
type rightbarPaneCommands struct {
	handle ui.Handle
	width  float32
}

func rightbarCommandHandle(state *rightbarPanelState, paneID dockkit.PaneID, width float32) *ui.Handle {
	if state.dockUI.commands == nil {
		state.dockUI.commands = make(map[dockkit.PaneID]*rightbarPaneCommands)
	}
	entry := state.dockUI.commands[paneID]
	if entry == nil {
		entry = &rightbarPaneCommands{}
		state.dockUI.commands[paneID] = entry
	}
	entry.width = width
	return &entry.handle
}

func (a *desktop) focusedRightbarPane(c *ui.Context) (*rightbarPanelState, dockkit.PaneNode, float32, bool) {
	state := a.rightbar.sessions[a.project.Path+"\x00"+a.sessionID]
	if state == nil || state.dock == nil {
		return nil, dockkit.PaneNode{}, 0, false
	}
	for id, entry := range state.dockUI.commands {
		if !entry.handle.FocusWithin(c) {
			continue
		}
		pane, err := dockkit.GetPane(state.dock.Layout(), id.NodeID())
		if err == nil && (pane.Host == dockkit.HostFloat || a.rightbarPaneOpen()) {
			return state, pane, entry.width, true
		}
	}
	return nil, dockkit.PaneNode{}, 0, false
}

func (a *desktop) rightbarPageCommand(c *ui.Context, command string) bool {
	state, pane, width, ok := a.focusedRightbarPane(c)
	if !ok {
		return false
	}
	tab := state.record(string(pane.ActiveTabID))
	for _, id := range pane.Tabs {
		if handle := state.dockUI.chips[string(id)]; handle != nil && handle.Focused(c) {
			tab = state.record(string(id))
			break
		}
	}
	if tab == nil {
		return false
	}
	switch command {
	case "close":
		if !rightbarDockCanClose(state, tab.id) {
			a.rightbarClosePane(c)
			return true
		}
		a.rightbarCloseTab(c, tab.id)
		state.dockUI.focusTab = state.activeID
	case "refresh":
		if tab.kind != "browser" || !a.refreshBrowserPanel(&tab.browser) {
			return false
		}
	case "split":
		if pane.Host == dockkit.HostFloat || len(dockkit.DockPaneIDs(state.dock.Layout())) >= 2 {
			return false
		}
		a.rightbarDockSplit(c, state, pane.ID, width, true)
	case "fullscreen":
		if pane.Host == dockkit.HostFloat {
			return false
		}
		a.toggleRightbarFullscreen(c)
		state.dockUI.focusTab = tab.id
	default:
		return false
	}
	c.Invalidate()
	return true
}

// pageDialogBase lets the top modal consume page.close in its own scope. The
// caller keeps its existing open-state cleanup, including canceled requests.
func pageDialogBase(c *ui.Context, open *bool, build func(ui.Element, ui.Element)) ui.Element {
	return ui.DialogBase(c, open, build)
}

// Desktop page.close dismisses the current modal before considering a sidebar
// occurrence. A platform page keeps the official native-window close fallback.
func (a *desktop) closePage(c *ui.Context) {
	if a.globalSearch.open {
		a.globalSearch.close()
		c.Invalidate()
		return
	}
	if shellWindow.cancelBackgroundNotice() {
		c.Invalidate()
		return
	}
	if a.platform.page == "" {
		switch {
		case a.account.quotaCode != "":
			a.account.quotaCode = ""
		case a.permissionGate.preset != "":
			a.permissionGate = permissionGateState{}
		case a.account.loginOpen:
			a.cancelSignIn(true)
		case a.account.signOutOpen:
			a.account.signOutOpen = false
		case a.account.menuOpen:
			a.account.menuOpen = false
		case a.team.open:
			a.team.open = false
		case a.previewOpen:
			a.previewOpen = false
		case a.panel != "":
			a.panel = ""
		default:
			if a.rightbarPageCommand(c, "close") {
				return
			}
			if a.window != nil {
				a.window.Close()
			}
		}
		c.Invalidate()
		return
	}
	if a.window != nil {
		a.window.Close()
	}
}
