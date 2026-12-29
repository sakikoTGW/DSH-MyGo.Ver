package app

import (
	"slices"
	"sort"
	"time"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

// Session rows reorder by dragging them, as the official Workspace browser does
// with native HTML5 drag (Rows.tsx:611-612, 677-701; WorkspaceBrowser.tsx:578-604).
// MyGo has no browser drag events, so the row drags a typed value within the
// window (ui.Drag): a press that moves a few DIPs starts the drag, every listed
// row takes the value, and releasing on a row commits the new order. A press
// that does not move still opens the Session.
//
// The drag carries the Workspace and the pinned block the row started in, so a
// drop lands only in the same block of the same Workspace (Rows.tsx:629-634,
// WorkspaceBrowser.tsx compatibleTarget:580-583). Pinned rows reorder inside
// the pinned section; every other row reorders inside the Workspace's saved
// manual order. A drop saves that order and selects Manual, as the official
// browser does (WorkspaceBrowser.tsx:283-284, 415-428, 1068-1070).

// sidebarSessionDrag is the value one Session row drags.
type sidebarSessionDrag struct {
	// Session references need the actual workspace path.
	path, title string
	// The ordering key can be an account key. Reordering stays inside it.
	project string
	// id is the Session the row lists.
	id string
	// pinned is the block the row was in as the drag started (pin minus
	// archive), which its drop targets must share.
	pinned bool
}

type sidebarQuoteCue struct {
	label   string
	blocked bool
}

const sidebarQuoteDelay = 380 * time.Millisecond

// The marker owns the dwell timer, so moving to another row, leaving the
// sidebar or cancelling the drag also drops the pending hint.
func (hint sidebarQuoteCue) marker(c *ui.Context, row ui.Element) {
	icon, ink := "layers-outline-regular", c.Theme().Text
	if hint.blocked {
		icon, ink = "warning-outline-regular", c.Theme().Warning
	}
	row.Description(hint.label)
	mark := glyph(c.Key("quote-destination"), icon, 14).TextColor(ink)
	since := ui.Local(mark, "since", c.Now)
	if wait := sidebarQuoteDelay - c.Now().Sub(*since); wait > 0 {
		c.After(wait)
		return
	}
	// Point to this row, not the one below. In a narrow popup where neither
	// side has room, place the hint above or below the row instead.
	width, _ := c.Size()
	r := row.Bounds()
	room := width - (r.X + r.W) - 24
	ui.Overlay(c, func() {
		tip := ui.Box(c).IgnoreInput(true)
		if room >= 180 {
			tip.AttachTo(row, ui.AnchorRight, ui.AnchorLeft).MarginStart(16).MaxWidth(room)
		} else {
			tip.AttachTo(row, ui.AnchorBottom, ui.AnchorTop).Margin(10, 0, 0, 0).MaxWidth(width - 16)
		}
		chatDropTip(tip).Children(func() {
			appText(c, hint.label).FontSize(13).FixedLineHeight(18).TextColor(hoverCardLabelPrimary)
		})
	})
}

// sidebarSessionDropTarget wires one row as a Session drop target: it marks the
// half of the row under the pointer (Rows.tsx rowHalf:215-218, Rows.module.css
// .dropBefore/.dropAfter) and commits the drop there.
func (a *desktop) sidebarSessionDropTarget(c *ui.Context, row ui.Element, path string, session dsh.Session, pinned bool) sidebarQuoteCue {
	value, dropped := ui.Drop[shelfDirectSource](row)
	if !dropped {
		value, _ = ui.DragOver[shelfDirectSource](row)
	}
	if value == nil {
		return sidebarQuoteCue{}
	}
	target, reorder := value.(sidebarSessionDrag)
	if !reorder {
		// The status gutter and action area belong to the same destination
		// as its title. Never let them fall through to the current draft.
		if !mygoExtras {
			return sidebarQuoteCue{}
		}
		return a.shelfConversationTarget(c, value.directShelfValue(), dropped, row, path, session.ID)
	}
	a.sidebarSessionDragActive = true
	project := a.workspaceViewOrderAccount(path)
	if !sidebarSessionDragLands(target, project, session.ID, pinned) {
		return sidebarQuoteCue{}
	}
	_, y, _ := row.PointerPosition()
	before := y < row.Bounds().H/2
	if !dropped {
		a.sidebarSessionDropMarker(c, session.ID, before)
	}
	if dropped {
		a.sidebarSessionReorder(target, project, session.ID, before)
		c.Invalidate()
	}
	return sidebarQuoteCue{}
}

// sidebarSessionDragLands reports whether a drag may land on the row: only in
// the Workspace it started in, only in the same pinned block, and never on
// itself (Rows.tsx sessionDragOrder:226-228, compatibleTarget:580-583).
func sidebarSessionDragLands(drag sidebarSessionDrag, project, targetID string, pinned bool) bool {
	return drag.project == project && drag.id != "" && drag.id != targetID && drag.pinned == pinned
}

// sidebarSessionDropMarkerKey identifies the marker among a row's children, so
// showing it, moving it to the other half, or hiding it reuses one element
// instead of remounting the row.
type sidebarSessionDropMarkerKey struct {
	id     string
	before bool
}

// sidebarSessionDropMarker draws the official insert marker over one row: a
// leading chevron and a 2px rule (Rows.module.css:368-408). It is an overlay
// with no layout or hit area of its own, raised above the neighbouring rows'
// fills.
func (a *desktop) sidebarSessionDropMarker(c *ui.Context, id string, before bool) {
	accent := c.Theme().Accent
	marker := ui.Box(c).Key(sidebarSessionDropMarkerKey{id, before}).Absolute().Start(0).End(1).Height(12).IgnoreInput(true).ZIndex(1).AccessHidden(true)
	if before {
		marker.Top(-7)
	} else {
		marker.Bottom(-7)
	}
	marker.Children(func() {
		glyph(c, "chevron-right-outline-regular", 8).Absolute().Start(0).Top(2).TextColor(accent)
		ui.Box(c).Absolute().Start(8).Top(5).End(0).Height(2).Background(accent)
	})
}

// sidebarSessionReorder applies one drop. Pinned rows move inside the saved pin
// order; every other row moves inside this Workspace's manual order, which is
// snapshotted from the order the user saw when the view still sorted by recency
// (WorkspaceBrowser.tsx:1068-1070 saves the active projected order).
func (a *desktop) sidebarSessionReorder(drag sidebarSessionDrag, project, targetID string, before bool) {
	a.existsOrInitSessionState()
	if a.workspaceSort != "manual" {
		a.sessionOrders = a.workspaceViewInitialOrders()
	}
	if drag.pinned {
		if !a.reorderPinnedSession(drag.id, targetID, before) {
			return
		}
	}
	order := a.manualSessionOrder(project)
	from := slices.Index(order, drag.id)
	if from < 0 {
		return
	}
	order = slices.Delete(order, from, from+1)
	to := slices.Index(order, targetID)
	if to < 0 {
		return
	}
	if !before {
		to++
	}
	if a.sessionOrders == nil {
		a.sessionOrders = map[string][]string{}
	}
	a.sessionOrders[project] = slices.Insert(order, to, drag.id)
	// A dropped order selects Manual so the list keeps it, as the official
	// browser's setSessionOrder does.
	a.workspaceSort = "manual"
	a.saveSessionState()
}

// reorderPinnedSession moves source beside target in the saved pin order. The
// order is global across Workspaces, so moving within one slice keeps every
// other pin where it was.
func (a *desktop) reorderPinnedSession(source, target string, before bool) bool {
	from := slices.Index(a.pinnedOrder, source)
	if from < 0 {
		return false
	}
	order := slices.Delete(slices.Clone(a.pinnedOrder), from, from+1)
	to := slices.Index(order, target)
	if to < 0 {
		return false
	}
	if !before {
		to++
	}
	a.pinnedOrder = slices.Insert(order, to, source)
	return true
}

// manualSessionOrder is the complete member order of one Workspace to move a
// dragged row inside: its saved order when the view already sorts manually, or
// the recency order the default view showed. Members the saved order does not
// know yet follow it by recency (tree.ts reconcileManualOrder: saved entries
// keep their relative order, new ordinary members follow).
func (a *desktop) manualSessionOrder(project string) []string {
	sessions := a.sidebarProjectSessions(project)
	if project == workspaceFlatSessionOrder {
		sessions, _ = a.workspaceViewFlatMembers()
	}
	members := make([]dsh.Session, 0, len(sessions))
	seen := make(map[string]bool, len(sessions))
	for _, session := range sessions {
		if session.ID == "" || session.Origin == subagentOrigin || seen[session.ID] {
			continue
		}
		seen[session.ID] = true
		members = append(members, session)
	}
	order := make([]string, 0, len(members))
	if a.workspaceSort == "manual" {
		ordered := make(map[string]bool, len(members))
		for _, id := range a.sessionOrders[project] {
			if id == "" || ordered[id] || !seen[id] {
				continue
			}
			ordered[id] = true
			order = append(order, id)
		}
		missing := make([]dsh.Session, 0, len(members))
		for _, session := range members {
			if !ordered[session.ID] {
				missing = append(missing, session)
			}
		}
		sort.SliceStable(missing, func(i, j int) bool { return missing[i].UpdatedAt > missing[j].UpdatedAt })
		for _, session := range missing {
			order = append(order, session.ID)
		}
		return order
	}
	sort.SliceStable(members, func(i, j int) bool { return members[i].UpdatedAt > members[j].UpdatedAt })
	for _, session := range members {
		order = append(order, session.ID)
	}
	return order
}
