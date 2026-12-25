package app

import (
	"fmt"
	"time"

	"dsh-mygo/internal/features/rightbar/dockkit"
	"github.com/egoist/mygo/ui"
)

const rightbarDockMinPaneFraction = 0.2

// UI state owns measurements and gestures only. Positions and selection live in Surface.
type rightbarDockUIState struct {
	strips              map[dockkit.PaneID]*ui.ScrollState
	revealed            map[dockkit.PaneID]string
	gestures            map[string]dockkit.LayoutState
	error               string
	fullscreenRequested bool
	focusTab            string
	commands            map[dockkit.PaneID]*rightbarPaneCommands
	chips               map[string]*ui.Handle
	dockHandle          ui.Handle
}

type rightbarDockDrag struct {
	State *rightbarPanelState
	Tab   dockkit.TabID
}

func rightbarDockRecordContentID(tab *rightbarTabRecord) string {
	if tab.resource != "" {
		return tab.resource
	}
	address := "sidebar://" + tab.kind
	if def, ok := rightbarTab(tab.kind); ok && def.Multiple {
		return address + "/" + tab.id
	}
	return address
}

// A restored native panel may float a tab before its first layout pass.
func rightbarFloatBounds(width, height float32) dockkit.FloatBounds {
	if width <= 0 || height <= 60 {
		width, height = 1448, 900
	}
	return dockkit.FloatBounds{Top: 60, Width: float64(width), Height: float64(height)}
}

func (a *desktop) rightbarDockSurface(state *rightbarPanelState) *dockkit.Surface {
	if state.dock != nil {
		if state.project == a.project.Path && a.nativeWorkspace.sessions[state.session] == nil {
			a.syncRestoredRightbarPresentation(state)
		}
		if len(state.history) == 0 {
			rightbarCaptureHistory(state)
		}
		return state.dock
	}
	if state.minter == nil {
		state.minter = dockkit.NewIDMinter(0)
	}
	state.dock = dockkit.NewSurface(state.minter, nil, dockkit.ModePush, 2, rightbarFloatBounds(0, 0), dockkit.CascadePlacement)
	// Compatibility with an in-memory panel created before the surface was installed.
	paneID := dockkit.FirstDockPaneID(state.dock.Layout())
	for _, tab := range state.tabs {
		_ = state.dock.OpenTab(paneID, dockkit.TabRecord{ID: dockkit.TabID(tab.id), Kind: tab.kind, ContentID: rightbarDockRecordContentID(tab)}, len(state.dock.Layout().Tabs))
	}
	if state.activeID != "" {
		_ = state.dock.FocusTab(dockkit.TabID(state.activeID))
	}
	state.dock.SetExpanded(a.nativeRightbarOwnerExpanded())
	rightbarCaptureHistory(state)
	state.projectDockSelection()
	return state.dock
}

func (a *desktop) syncRestoredRightbarPresentation(state *rightbarPanelState) {
	if state.dock == nil {
		return
	}
	if state.project == a.project.Path {
		a.syncNativeWorkspace()
		if a.nativeWorkspace.sessions == nil {
			a.nativeWorkspace.sessions = map[string]*nativeWorkspaceSession{}
		}
		pane := a.nativeWorkspace.sessions[state.session]
		if pane == nil {
			pane = &nativeWorkspaceSession{id: state.session}
			a.nativeWorkspace.sessions[state.session] = pane
		}
		pane.open = state.dock.Expanded()
	}
	state.projectDockSelection()
}

func (a *desktop) rightbarDockCommit(state *rightbarPanelState) {
	if state.dock == nil {
		return
	}
	if pane := a.nativeWorkspace.sessions[state.session]; a.nativeWorkspace.project == state.project && pane != nil {
		state.dock.SetExpanded(pane.open)
	}
	a.clearNativeRightbarPresentation(state.project, state.session)
	rightbarCaptureHistory(state)
	state.projectDockSelection()
	a.persistRightbarPanel(state)
	if service := a.nativePlugins.Rightbar; service != nil {
		service.changed()
	}
	a.invalidateRightbarNativeWindows()
}

func (a *desktop) rightbarDockResult(c *ui.Context, state *rightbarPanelState, err error) bool {
	if err != nil {
		state.dockUI.error = err.Error()
		c.Invalidate()
		return false
	}
	state.dockUI.error = ""
	a.rightbarDockCommit(state)
	c.Invalidate()
	return true
}

// Geometry is previewed on the surface, saved once on release, and rolled back
// on capture loss. The immutable starting layout keeps cancellation exact.
func (a *desktop) rightbarDockGeometry(c *ui.Context, state *rightbarPanelState, handle ui.Element, key string, apply func(float32, float32) error) {
	dx, dy, held := handle.Dragged()
	if held {
		if dx == 0 && dy == 0 {
			return
		}
		if state.dockUI.gestures == nil {
			state.dockUI.gestures = map[string]dockkit.LayoutState{}
		}
		if _, ok := state.dockUI.gestures[key]; !ok {
			state.dockUI.gestures[key] = state.dock.Layout()
		}
		if err := apply(dx, dy); err != nil {
			state.dockUI.error = err.Error()
		}
		state.projectDockSelection()
		c.Invalidate()
		return
	}
	if initial, ok := state.dockUI.gestures[key]; ok {
		delete(state.dockUI.gestures, key)
		if handle.PressCanceled() {
			restored, err := dockkit.RestoreSurface(initial, state.minter, 2, state.dock.Bounds(), state.dock.PlacementPolicy())
			if err != nil {
				state.dockUI.error = err.Error()
			} else {
				state.dock = restored
				state.projectDockSelection()
			}
		} else {
			a.rightbarDockCommit(state)
		}
		c.Invalidate()
	}
}

// Context.Size is build-only. Event callbacks queue presentation gestures so
// the next frame applies them before choosing a docked or fullscreen renderer.
func (a *desktop) rightbarApplyDockActions(c *ui.Context) {
	state := a.rightbarPanel()
	if state.dockUI.fullscreenRequested {
		state.dockUI.fullscreenRequested = false
		if service := a.nativePlugins.Rightbar; service != nil && service.fullscreenTarget != nil {
			target := service.fullscreenTarget
			service.fullscreenTarget = nil
			if _, _, ok := service.currentTarget(target); !ok {
				return
			}
		}
		a.toggleRightbarFullscreen(c)
	}
}

func (a *desktop) rightbarDrawPanel(c *ui.Context, width float32) {
	state := a.rightbarPanel()
	surface := a.rightbarDockSurface(state)
	surface.SetBounds(rightbarFloatBounds(c.Size()))
	dockedTabs := 0
	for _, id := range dockkit.DockPaneIDs(surface.Layout()) {
		pane, _ := dockkit.GetPane(surface.Layout(), id.NodeID())
		dockedTabs += len(pane.Tabs)
	}
	if dockedTabs == 0 {
		if _, _, _, reported := a.nativeRightbarPresentation(); reported {
			return
		}
		kind := rightbarDefaultTabKind()
		if kind == "" {
			kind = "guide"
		}
		a.openRightbarRecord(kind, "", false)
	}
	ui.Column(c.Key("rightbar-dock")).Bind(&state.dockUI.dockHandle).Width(width).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Background(c.Theme().Background).Children(func() {
		a.rightbarDrawDockNode(c, state, surface.Layout().RootID, width, true)
	})
}

func (a *desktop) rightbarDrawDockNode(c *ui.Context, state *rightbarPanelState, id dockkit.NodeID, width float32, chrome bool) {
	node := state.dock.Layout().Nodes[id]
	switch n := node.(type) {
	case dockkit.PaneNode:
		pane := ui.Column(c.Key(string(n.ID))).Label("dock-pane-" + string(n.ID)).Bind(rightbarCommandHandle(state, n.ID, width)).Focusable().Width(width).MinHeight(0).MinWidth(0).AlignItems(ui.Stretch)
		if id == state.dock.Layout().RootID {
			pane.Grow(1)
		} else {
			// Row children keep the measured split width; Grow would equalize
			// their widths while only the divider followed the saved ratio.
			pane.Shrink(0)
		}
		flashSerial := uint64(0)
		if service := a.nativePlugins.Rightbar; service != nil {
			flashSerial = service.flashSerial(state, n.ID)
		}
		rightbarDockFlash(c, pane, flashSerial)
		pane.BorderWidth(0, 0, 0, .5).BorderColor(c.Theme().Border).ObserveInput(func(ev ui.InputEvent) {
			if ev.Kind == ui.InputPointerDown {
				changed, err := state.dock.FocusPane(n.ID)
				if changed || err != nil {
					a.rightbarDockResult(c, state, err)
				}
			}
		}).Children(func() {
			a.rightbarDockStrip(c, state, n, chrome, width)
			if current, err := dockkit.GetPane(state.dock.Layout(), n.ID.NodeID()); err == nil {
				a.rightbarDockBody(c, state, current, width)
			}
		})
	case dockkit.SplitNode:
		ui.Row(c.Key(string(n.ID))).FillWidth().Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
			for i, child := range n.Children {
				a.rightbarDrawDockNode(c, state, child, width*float32(n.Sizes[i]), chrome && i == len(n.Children)-1)
			}
			// A divider takes no room; both panes share the same frozen split extent.
			divider := ui.Box(c.Key("divider")).Label("dock-divider-" + string(n.ID)).Absolute().Top(0).Bottom(0).Start(width*float32(n.Sizes[0]) - 4).Width(8).Cursor(ui.CursorResizeColumn)
			divider.Children(func() { ui.Box(c).Absolute().Start(4).Top(0).Bottom(0).Width(.5).Background(c.Theme().Border) })
			a.rightbarDockGeometry(c, state, divider, "split-"+string(n.ID), func(dx, dy float32) error {
				if width <= 0 {
					return nil
				}
				next := max(rightbarDockMinPaneFraction, min(1-rightbarDockMinPaneFraction, n.Sizes[0]+float64(dx/width)))
				return state.dock.ResizeSplit(n.ID, []float64{next, 1 - next}, rightbarDockMinPaneFraction)
			})
		})
	}
}

func rightbarDockButton(c *ui.Context, key, label, icon string, disabled bool) ui.Element {
	button := ui.ButtonBase(c.Key(key)).Size(28, 28).Shrink(0).Center().Radius(rightbarTabChipRadius).
		Label(label).Tooltip(label).Disabled(disabled).TextColor(c.Theme().TextMuted)
	if button.Hovered() && !disabled {
		button = button.Background(c.Theme().SurfaceHover).TextColor(c.Theme().Text)
	}
	button.Children(func() {
		if icon == "panel-left-outline-regular" {
			glyph(c, icon, 15).Scale(-1, 1)
			return
		}
		glyph(c, icon, 15)
	})
	return button
}

func rightbarSplitButton(c *ui.Context, label string, disabled bool) ui.Element {
	return rightbarDockButton(c, "split", label, "rightbar-split", disabled)
}

func (a *desktop) rightbarDockStrip(c *ui.Context, state *rightbarPanelState, pane dockkit.PaneNode, chrome bool, width float32) {
	if state.dockUI.strips == nil {
		state.dockUI.strips = map[dockkit.PaneID]*ui.ScrollState{}
	}
	scroll := state.dockUI.strips[pane.ID]
	if scroll == nil {
		scroll = &ui.ScrollState{}
		state.dockUI.strips[pane.ID] = scroll
	}
	if state.dockUI.revealed == nil {
		state.dockUI.revealed = map[dockkit.PaneID]string{}
	}
	chipLimit := min(rightbarTabChipMaxWidth, max(rightbarTabChipMinWidth, width-rightbarDockStripReserve(chrome)))
	signature := fmt.Sprint(pane.Tabs, pane.ActiveTabID, ":", chipLimit)
	reveal := state.dockUI.revealed[pane.ID] != signature
	state.dockUI.revealed[pane.ID] = signature
	hasGuide := false
	header := ui.Row(c.Key("strip")).Height(rightbarTabStripHeight).FillWidth().Shrink(0).
		Padding(rightbarTabStripPadTop, rightbarTabStripPadEnd, 0, rightbarTabStripPadTop).Gap(rightbarTabStripGap).AlignItems(ui.Center).Children(func() {
		strip := ui.ScrollHorizontal(c.Key("tabs")).Height(rightbarTabChipHeight).Shrink(1).MinWidth(0).Scrollbars(false).TrackScroll(scroll).AlignItems(ui.Center).
			HandleInput(func(ev ui.InputEvent) bool {
				if ev.Kind == ui.InputScroll && ev.DX == 0 && ev.DY != 0 {
					scroll.X += ev.DY
					c.Invalidate()
					return true
				}
				return false
			})
		strip.Children(func() {
			for i, id := range pane.Tabs {
				tab := state.record(string(id))
				if tab == nil {
					continue
				}
				hasGuide = hasGuide || tab.kind == "guide"
				if i > 0 {
					rightbarTabSlot(c, pane.ActiveTabID == id || pane.ActiveTabID == pane.Tabs[i-1])
				}
				a.rightbarDockChip(c, state, pane, tab, i, reveal, chipLimit)
			}
		})
		if drop, ok := ui.Drop[rightbarDockDrag](strip); ok && drop.State == state {
			err := a.rightbarDockPlace(state, drop.Tab, pane.ID, len(pane.Tabs))
			a.rightbarDockResult(c, state, err)
		}
		if !hasGuide && rightbarDockButton(c, "add", officialText(c, "新标签页"), "plus-outline-regular", false).Clicked() {
			_, err := state.dock.FocusPane(pane.ID)
			if a.rightbarDockResult(c, state, err) {
				a.openRightbarRecord("guide", "", false)
			}
		}
		ui.Spacer(c)
		blocked := !dockkit.CanSplit(state.dock.Layout(), 2)
		narrow := width > 0 && width < rightbarDockSplitMinimum(chrome)
		splitLabel := rightbarCopy(c, "分割面板", "Split pane")
		if blocked {
			splitLabel = rightbarCopy(c, "最多支持两个面板", "At most two panes")
		} else if narrow {
			splitLabel = rightbarCopy(c, "面板太窄，无法分割", "Pane is too narrow to split")
		}
		if rightbarSplitButton(c, splitLabel, blocked || narrow).Clicked() {
			a.rightbarDockSplit(c, state, pane.ID, width, chrome)
		}
		if chrome {
			label := officialText(c, "全屏")
			if a.rightbarIsFullscreen(c) {
				label = officialText(c, "退出全屏")
			}
			rightbarDockButton(c, "fullscreen", label, "fullscreen-outline-regular", false).HandleInput(func(ev ui.InputEvent) bool {
				if ev.Button == 0 && ev.Kind == ui.InputPointerDown {
					return true
				}
				if ev.Button == 0 && ev.Kind == ui.InputPointerUp {
					if !ev.Canceled {
						state.dockUI.fullscreenRequested = true
						c.Invalidate()
					}
					return true
				}
				if ev.Kind == ui.InputKeyDown && (ev.Key == ui.KeyEnter || ev.Key == ui.KeySpace) {
					if !ev.Repeat {
						state.dockUI.fullscreenRequested = true
						c.Invalidate()
					}
					return true
				}
				return false
			})
			if rightbarDockButton(c, "collapse", officialText(c, "收起右侧边栏"), "panel-left-outline-regular", false).Clicked() {
				a.rightbarClosePane(c)
			}
		}
	})
	if drop, ok := ui.Drop[rightbarDockDrag](header); ok && drop.State == state {
		x, _, _ := header.PointerPosition()
		x += header.Bounds().X
		slot := len(pane.Tabs)
		for i, id := range pane.Tabs {
			if handle := state.dockUI.chips[string(id)]; handle != nil {
				box := handle.Bounds(c)
				if x < box.X+box.W/2 {
					slot = i
					break
				}
			}
		}
		a.rightbarDockResult(c, state, a.rightbarDockPlace(state, drop.Tab, pane.ID, slot))
	}
}

// Reserve the strip's fixed controls even for a single long title, so that
// revealing its chip also reveals the close button at its trailing edge.
func rightbarDockStripReserve(chrome bool) float32 {
	fixed := float32(10 + 8 + 28 + 8 + 28 + 8)
	if chrome {
		fixed += 64
	}
	return fixed
}

// Both halves must fit a minimum chip, add control, and the rightmost chrome.
func rightbarDockSplitMinimum(chrome bool) float32 {
	return 2 * (rightbarTabChipMinWidth + rightbarDockStripReserve(chrome))
}

func (a *desktop) rightbarDockSplit(c *ui.Context, state *rightbarPanelState, paneID dockkit.PaneID, width float32, chrome bool) {
	if width > 0 && width < rightbarDockSplitMinimum(chrome) {
		return
	}
	id, err := state.dock.SplitPane(paneID, dockkit.AxisRow, dockkit.DirectionAfter)
	if !a.rightbarDockResult(c, state, err) {
		return
	}
	_, err = state.dock.FocusPane(id)
	if a.rightbarDockResult(c, state, err) {
		kind := rightbarDefaultTabKind()
		if kind == "" {
			kind = "guide"
		}
		a.openRightbarRecord(kind, "", false)
	}
}

func (a *desktop) rightbarTabIcon(c *ui.Context, tab *rightbarTabRecord) ui.Element {
	if tab.kind == "text" {
		path := tab.resource
		if path == "" {
			path = documentPreviewTitle(a)
		}
		if path != "" {
			return fileTypeIcon(c, path, 16)
		}
	}
	return glyph(c, rightbarTabGlyph(tab.kind), 16)
}

func (a *desktop) rightbarDockChip(c *ui.Context, state *rightbarPanelState, pane dockkit.PaneNode, tab *rightbarTabRecord, index int, reveal bool, chipLimit float32) {
	title := a.rightbarRecordTitle(c, tab)
	active := pane.ActiveTabID == dockkit.TabID(tab.id)
	ink := c.Theme().TextMuted
	if active {
		ink = c.Theme().Text
	}
	if state.dockUI.chips == nil {
		state.dockUI.chips = make(map[string]*ui.Handle)
	}
	handle := state.dockUI.chips[tab.id]
	if handle == nil {
		handle = &ui.Handle{}
		state.dockUI.chips[tab.id] = handle
	}
	chip := ui.ButtonBase(c.Key(tab.id)).Bind(handle).TabStop(active).Row().Height(rightbarTabChipHeight).Padding(0, 6, 0, 10).Gap(rightbarTabTitleGap).
		Radius(rightbarTabChipRadius).MinWidth(rightbarTabChipMinWidth).MaxWidth(chipLimit).Shrink(0).AlignItems(ui.Center).
		Label(title).Tooltip(title).Cursor(ui.CursorPointer).Drag(rightbarDockDrag{state, dockkit.TabID(tab.id)})
	if chip.Hovered() {
		chip = chip.Background(c.Theme().SurfaceHover)
	} else if active {
		chip = chip.Background(rightbarActiveChipFill(c.Theme().Dark))
	}
	closeClicked := false
	chip.Children(func() {
		a.rightbarTabIcon(c, tab).TextColor(ink)
		if def, ok := rightbarTab(tab.kind); !ok || def.TitleBody == nil || !def.TitleBody(a, c, tab) {
			appText(c, title).FontSize(metaSize).FixedLineHeight(18).TextColor(ink).SingleLine().Grow(1).MinWidth(0)
		}
		close := ui.ButtonBase(c.Key("close")).Size(24, 24).Center().Shrink(0).Radius(6).
			Label(officialText(c, "关闭标签页") + " · " + title).Tooltip(officialText(c, "关闭标签页")).Cursor(ui.CursorPointer)
		if close.Hovered() {
			close.Background(c.Theme().Text.Alpha(.1)).TextColor(c.Theme().Text)
		}
		close.Children(func() { glyph(c, "close-fill-regular", 14) })
		closeClicked = close.Clicked()
	})
	if active && reveal {
		chip.ScrollIntoView()
	}
	if state.dockUI.focusTab == tab.id {
		chip.Focus()
		state.dockUI.focusTab = ""
	}
	chip.HandleInput(func(ev ui.InputEvent) bool {
		if ev.Button == 2 && ev.Kind == ui.InputPointerDown {
			return true
		}
		if ev.Button == 2 && ev.Kind == ui.InputPointerUp {
			if !ev.Canceled {
				a.rightbarCloseTab(c, tab.id)
			}
			return true
		}
		if ev.Kind == ui.InputKeyDown && ev.Mods == 0 {
			next := index
			switch ev.Key {
			case ui.KeyLeft:
				next = (index + len(pane.Tabs) - 1) % len(pane.Tabs)
			case ui.KeyRight:
				next = (index + 1) % len(pane.Tabs)
			case ui.KeyHome:
				next = 0
			case ui.KeyEnd:
				next = len(pane.Tabs) - 1
			default:
				return false
			}
			state.dockUI.focusTab = string(pane.Tabs[next])
			c.Invalidate()
			return true
		}
		return false
	})
	chip.ContextMenu(func(m *ui.Menu) { a.rightbarDockTabMenu(c, m, state, tab) })
	if drop, ok := ui.Drop[rightbarDockDrag](chip); ok && drop.State == state {
		x, _, _ := chip.PointerPosition()
		slot := index
		if x > chip.Bounds().W/2 {
			slot++
		}
		err := a.rightbarDockPlace(state, drop.Tab, pane.ID, slot)
		a.rightbarDockResult(c, state, err)
	}
	if _, over := ui.DragOver[rightbarDockDrag](chip); over {
		chip.BorderWidth(0, 0, 2, 0).BorderColor(c.Theme().Accent)
	}
	if point, missed := chip.DragMissed(); missed {
		box := state.dockUI.dockHandle.Bounds(c)
		inside := point.X >= box.X && point.X <= box.X+box.W && point.Y >= box.Y && point.Y <= box.Y+box.H
		if box.W > 0 && box.H > 0 && inside {
			return
		}
		a.rightbarDetachTab(c, state, tab, float64(point.X), float64(point.Y))
	}
	if closeClicked {
		a.rightbarCloseTab(c, tab.id)
	} else if chip.Clicked() {
		state.selectTab(tab.id)
		a.rightbarDockCommit(state)
		c.Invalidate()
	}
}

func (a *desktop) rightbarDockBody(c *ui.Context, state *rightbarPanelState, pane dockkit.PaneNode, width float32) {
	body := ui.Column(c.Key("body")).Label("dock-body-" + string(pane.ID)).FillWidth().Grow(1).MinHeight(0).AlignItems(ui.Stretch).Clip()
	body.Children(func() {
		if tab := state.record(string(pane.ActiveTabID)); tab != nil {
			a.rightbarDrawRecord(c, state, tab)
		} else {
			a.rightbarNote(c, officialText(c, "新标签页"))
		}
	})
	drag, over := ui.DragOver[rightbarDockDrag](body)
	drop, dropped := ui.Drop[rightbarDockDrag](body)
	if !(over && drag.State == state || dropped && drop.State == state) {
		return
	}
	x, _, _ := body.PointerPosition()
	zone := dockkit.ZoneCenter
	if dockkit.CanSplit(state.dock.Layout(), 2) && width >= rightbarDockSplitMinimum(true) {
		if x < width/2 {
			zone = dockkit.ZoneLeft
		} else {
			zone = dockkit.ZoneRight
		}
	}
	if over {
		hint := ui.Box(c).PassThrough().Absolute().Top(rightbarTabStripHeight).Bottom(0).Start(0).End(0).Background(c.Theme().Accent.Alpha(.10))
		if zone == dockkit.ZoneLeft {
			hint.End(width / 2)
		} else if zone == dockkit.ZoneRight {
			hint.Start(width / 2)
		}
	}
	if dropped && drop.State == state {
		a.rightbarDockDrop(c, state, drop.Tab, pane.ID, zone)
	}
}

func (a *desktop) rightbarDockDrop(c *ui.Context, state *rightbarPanelState, tab dockkit.TabID, paneID dockkit.PaneID, zone dockkit.DockZone) {
	backfill := dockkit.PaneID("")
	if zone == dockkit.ZoneLeft || zone == dockkit.ZoneRight {
		if source, e := dockkit.FindTabPane(state.dock.Layout(), tab); e == nil && source.ID == paneID && len(source.Tabs) == 1 {
			backfill = paneID
		}
		direction := dockkit.DirectionAfter
		if zone == dockkit.ZoneLeft {
			direction = dockkit.DirectionBefore
		}
		id, err := state.dock.SplitPane(paneID, dockkit.AxisRow, direction)
		if !a.rightbarDockResult(c, state, err) {
			return
		}
		paneID = id
	}
	pane, err := dockkit.GetPane(state.dock.Layout(), paneID.NodeID())
	if err != nil {
		a.rightbarDockResult(c, state, err)
		return
	}
	if backfill != "" {
		_, err = state.dock.PlaceTab(tab, paneID, len(pane.Tabs))
		if err == nil {
			state.dock.FocusPane(backfill)
			kind := rightbarDefaultTabKind()
			if kind == "" {
				kind = "guide"
			}
			a.openRightbarRecord(kind, "", false)
			state.dock.FocusTab(tab)
			state.dock.Settle()
		}
	} else {
		err = a.rightbarDockPlace(state, tab, paneID, len(pane.Tabs))
	}
	a.rightbarDockResult(c, state, err)
}

func (a *desktop) rightbarDockPlace(state *rightbarPanelState, tabID dockkit.TabID, paneID dockkit.PaneID, index int) error {
	incoming := state.record(string(tabID))
	if incoming != nil && incoming.resource == "" {
		if def, ok := rightbarTab(incoming.kind); ok && !def.Multiple {
			pane, err := dockkit.GetPane(state.dock.Layout(), paneID.NodeID())
			if err != nil {
				return err
			}
			for _, id := range pane.Tabs {
				if id == tabID {
					continue
				}
				if existing := state.record(string(id)); existing != nil && existing.kind == incoming.kind && existing.resource == "" {
					a.removeRightbarRecord(state, incoming.id)
					state.selectTab(existing.id)
					return nil
				}
			}
		}
	}
	_, err := state.dock.PlaceTab(tabID, paneID, index)
	if err != nil {
		return err
	}
	state.dock.Settle()
	state.projectDockSelection()
	return nil
}

func (a *desktop) rightbarDrawRecord(c *ui.Context, state *rightbarPanelState, tab *rightbarTabRecord) {
	def, ok := rightbarTab(tab.kind)
	if !ok {
		a.rightbarNote(c, officialText(c, "这类内容还没有可用的查看方式。"))
		return
	}
	previous := a.rightbar.rendering
	a.rightbar.rendering = tab
	defer func() { a.rightbar.rendering = previous }()
	if tab.kind == "terminal" {
		tab.terminal.persist = func() { a.persistRightbarPanel(state) }
	}
	def.Body(a, c.Key(tab.id))
}

func rightbarDockCanClose(state *rightbarPanelState, id string) bool {
	tab := state.record(id)
	if tab == nil {
		return false
	}
	if tab.kind != "guide" || state.dock == nil {
		return true
	}
	pane, err := dockkit.FindTabPane(state.dock.Layout(), dockkit.TabID(id))
	if err != nil {
		return false
	}
	if pane.Host == dockkit.HostFloat {
		return true
	}
	count := 0
	for _, pid := range dockkit.DockPaneIDs(state.dock.Layout()) {
		p, _ := dockkit.GetPane(state.dock.Layout(), pid.NodeID())
		count += len(p.Tabs)
	}
	return count > 1
}

func (a *desktop) rightbarDetachTab(c *ui.Context, state *rightbarPanelState, tab *rightbarTabRecord, x, y float64) {
	rect := dockkit.FloatRectAt(x, y, dockkit.FloatDefaultSize)
	if a.window != nil {
		// The OS window needs room for its own title bar and tool header.
		// Keep signed coordinates until the destination monitor is known.
		rect.Width, rect.Height = 560, 520
		rect.X, rect.Y = x-dockkit.GrabOffset.Width, y-dockkit.GrabOffset.Height
	}
	paneID, err := state.dock.FloatTab(dockkit.TabID(tab.id), &rect)
	if err == nil {
		state.dock.Settle()
		a.openRightbarNativeWindow(state, paneID, &rect)
	}
	a.rightbarDockResult(c, state, err)
}

func (a *desktop) rightbarDockTabMenu(c *ui.Context, m *ui.Menu, state *rightbarPanelState, tab *rightbarTabRecord) {
	if m.Item(officialText(c, "关闭标签页")).Chosen() {
		a.rightbarCloseTab(c, tab.id)
	}
	if m.Item(rightbarCopy(c, "在独立窗口打开", "Open in separate window")).Chosen() {
		a.rightbarDetachTab(c, state, tab, 80, 100)
	}
	// Resource actions apply to the same retained tab in either host.
	if tab.resource != "" {
		if m.Item(rightbarCopy(c, "复制路径", "Copy path")).Chosen() {
			c.WriteClipboard(tab.resource)
		}
	}
	if tab.kind == "browser" && tab.browser.page != nil {
		if m.Item(officialText(c, "复制链接")).Chosen() {
			c.WriteClipboard(tab.browser.page.URL())
		}
		if m.Item(officialText(c, "刷新")).Chosen() {
			a.refreshBrowserPanel(&tab.browser)
			c.Invalidate()
		}
	}
}

func (a *desktop) rightbarFloatingOverlays(c *ui.Context) {
	a.nativeSidebarCaptureContext(c)
	if a.window != nil {
		a.syncRightbarNativeWindows()
		a.rightbarReturnPreview(c)
		return
	}
	if a.nativeMainPanelKey != "" || a.sessionID == "" {
		return
	}
	state := a.rightbarPanel()
	surface := a.rightbarDockSurface(state)
	surface.SetBounds(rightbarFloatBounds(c.Size()))
	// Keep the single nativeWorkspace open flag projected into persisted Expanded.
	if surface.SetExpanded(a.nativeRightbarOwnerExpanded()) {
		a.rightbarDockCommit(state)
	}
	layout := surface.Layout()
	ui.Overlay(c, func() {
		for _, id := range append([]dockkit.PaneID(nil), layout.Floats...) {
			pane, err := dockkit.GetPane(layout, id.NodeID())
			if err != nil || pane.Rect == nil {
				continue
			}
			tab := state.record(string(pane.ActiveTabID))
			if tab == nil {
				continue
			}
			rect := dockkit.LegalFloatRect(*pane.Rect, surface.Bounds())
			floatPane := ui.Column(c.Key("float-"+string(id))).Label("dock-float-"+string(id)).Bind(rightbarCommandHandle(state, id, float32(rect.Width))).Focusable().Absolute().Start(float32(rect.X)).Top(float32(rect.Y)).Size(float32(rect.Width), float32(rect.Height)).
				MinHeight(0).AlignItems(ui.Stretch).Background(c.Theme().Background).BorderWidth(1).BorderColor(c.Theme().Border).Radius(8)
			flashSerial := uint64(0)
			if service := a.nativePlugins.Rightbar; service != nil {
				flashSerial = service.flashSerial(state, id)
			}
			rightbarDockFlash(c, floatPane, flashSerial)
			floatPane.ObserveInput(func(ev ui.InputEvent) {
				if ev.Kind == ui.InputPointerDown {
					changed, e := surface.FocusPane(id)
					if changed || e != nil {
						a.rightbarDockResult(c, state, e)
					}
				}
			}).Children(func() {
				ui.Row(c.Key("header")).Height(rightbarTabStripHeight).Shrink(0).FillWidth().Padding(5, 6).Gap(4).AlignItems(ui.Center).Children(func() {
					grip := ui.Row(c.Key("grip")).Label("dock-float-grip-" + string(id)).Grow(1).MinWidth(0).Height(28).AlignItems(ui.Center).Gap(6).Cursor(ui.CursorMove)
					grip.Children(func() {
						a.rightbarTabIcon(c, tab)
						if def, ok := rightbarTab(tab.kind); !ok || def.TitleBody == nil || !def.TitleBody(a, c, tab) {
							appText(c, a.rightbarRecordTitle(c, tab)).FontSize(13).SingleLine().Grow(1).MinWidth(0)
						}
					})
					a.rightbarDockGeometry(c, state, grip, "move-"+string(id), func(dx, dy float32) error { return state.dock.MoveFloat(id, rect.X+float64(dx), rect.Y+float64(dy)) })
					if rightbarDockButton(c, "dock", rightbarCopy(c, "停靠面板", "Dock panel"), "panel-left-outline-regular", false).Clicked() {
						target, err := surface.ActiveDockPaneID()
						if err == nil {
							destination, _ := dockkit.GetPane(surface.Layout(), target.NodeID())
							err = a.rightbarDockPlace(state, pane.ActiveTabID, target, len(destination.Tabs))
						}
						if err == nil {
							if native := a.nativeWorkspace.sessions[state.session]; native != nil {
								native.open = true
							}
							surface.SetExpanded(true)
						}
						a.rightbarDockResult(c, state, err)
					}
					if rightbarDockButton(c, "close", officialText(c, "关闭标签页"), "close-fill-regular", false).Clicked() {
						a.rightbarCloseTab(c, tab.id)
					}
				})
				ui.Column(c.Key("content")).FillWidth().Grow(1).MinHeight(0).Clip().Children(func() {
					if state.record(tab.id) == tab {
						a.rightbarDrawRecord(c, state, tab)
					}
				})
				resize := ui.Box(c.Key("resize")).Absolute().End(0).Bottom(0).Size(16, 16).Cursor(ui.CursorResizeNWSE).Label(rightbarCopy(c, "调整面板大小", "Resize panel"))
				a.rightbarDockGeometry(c, state, resize, "resize-"+string(id), func(dx, dy float32) error {
					next := dockkit.ResizedRect(rect, float64(dx), float64(dy), dockkit.FloatMinSize)
					return state.dock.ResizeFloat(id, next)
				})
			})
		}
		if state.dockUI.error != "" {
			ui.Box(c.Key("dock-error")).Absolute().End(12).Bottom(12).Padding(8).Background(c.Theme().Surface).Children(func() {
				appText(c, fmt.Sprintf("%s: %s", rightbarCopy(c, "面板操作失败", "Panel operation failed"), state.dockUI.error)).FontSize(12).TextColor(c.Theme().Danger)
			})
		}
	})
}

const rightbarDockFlashDuration = 1200 * time.Millisecond

type rightbarDockFlashState struct {
	serial  uint64
	started time.Time
}

func rightbarDockFlash(c *ui.Context, pane ui.Element, serial uint64) {
	const animationKey = "sidebar-right-flash"
	state := ui.Local(pane, animationKey+"-state", func() rightbarDockFlashState {
		return rightbarDockFlashState{serial: serial}
	})
	if state == nil {
		return
	}
	if serial == 0 {
		if state.serial != 0 {
			state.serial = 0
			state.started = time.Time{}
			pane.Jump(animationKey, 0)
		}
		return
	}
	if state.serial != serial {
		state.serial = serial
		state.started = c.Now()
		pane.Jump(animationKey, 1)
	}
	if state.started.IsZero() {
		return
	}
	elapsed := c.Now().Sub(state.started)
	if elapsed >= rightbarDockFlashDuration {
		state.started = time.Time{}
		pane.Jump(animationKey, 0)
		return
	}
	intensity := float32(1)
	if c.Preferences().ReduceMotion {
		c.After(rightbarDockFlashDuration - elapsed)
	} else {
		intensity = pane.AnimateTo(animationKey, 0, ui.Animation{Duration: rightbarDockFlashDuration, Ease: ui.EaseInOut, NonMotion: true})
	}
	if intensity <= 0 {
		return
	}
	color := c.Theme().Accent
	if c.Theme().Dark {
		color = ui.RGB(255, 255, 255)
	}
	pane.InsetShadow(0, 0, 0, 1, color.Alpha(intensity*.48))
	pane.InsetShadow(0, 2, 4, 0, color.Alpha(intensity*.16))
	pane.InsetShadow(0, 0, 10, 0, color.Alpha(intensity*.10))
}
