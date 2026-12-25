package app

import (
	"errors"

	"dsh-mygo/internal/features/rightbar/dockkit"
)

// A floating pane has one tab. Replace its record as one surface update, keeping the pane id and rectangle.
func (a *desktop) replaceFloatingRightbarTab(state *rightbarPanelState, pane dockkit.PaneNode, previous, next *rightbarTabRecord) error {
	if pane.Host != dockkit.HostFloat || len(pane.Tabs) != 1 || string(pane.Tabs[0]) != previous.id {
		return errors.New("sidebarRight: invalid floating replacement")
	}
	current := state.dock.Layout()
	layout := current
	layout.Nodes = make(map[dockkit.NodeID]dockkit.LayoutNode, len(current.Nodes))
	for id, node := range current.Nodes {
		layout.Nodes[id] = node
	}
	layout.Tabs = make(map[dockkit.TabID]dockkit.TabRecord, len(current.Tabs))
	for id, tab := range current.Tabs {
		layout.Tabs[id] = tab
	}
	delete(layout.Tabs, dockkit.TabID(previous.id))
	layout.Tabs[dockkit.TabID(next.id)] = dockkit.TabRecord{ID: dockkit.TabID(next.id), Kind: next.kind, ContentID: nativeSidebarContentID(next), Title: next.title}
	pane.Tabs = []dockkit.TabID{dockkit.TabID(next.id)}
	pane.ActiveTabID = dockkit.TabID(next.id)
	layout.Nodes[pane.ID.NodeID()] = pane
	layout.ActivePaneID = pane.ID
	restored, err := dockkit.RestoreSurface(layout, state.minter, 2, state.dock.Bounds(), state.dock.PlacementPolicy())
	if err != nil {
		return err
	}
	if !a.removeRightbarRecord(state, previous.id) {
		return errors.New("sidebarRight: tab replacement canceled")
	}
	state.dock = restored
	state.tabs = append(state.tabs, next)
	state.projectDockSelection()
	return nil
}
