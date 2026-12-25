package app

import (
	"dsh-mygo/internal/features/rightbar/dockkit"
	"dsh-mygo/internal/features/sidebar/sidebarfiles"
	"github.com/egoist/mygo/ui"
)

// sidebarFilesPaneForTab attaches a tab to its current pane's shared navigator.
func (a *desktop) sidebarFilesPaneForTab(tab *rightbarTabRecord) *sidebarFilesPane {
	if tab == nil || a.project.Path == "" {
		return nil
	}
	state := a.rightbarPanelOwner()
	paneID := tab.id
	if state.dock != nil {
		pane, err := dockkit.FindTabPane(state.dock.Layout(), dockkit.TabID(tab.id))
		if err != nil {
			return nil
		}
		paneID = string(pane.ID)
	}
	root := a.rightbarWindowRoot()
	if root.sidebarFiles == nil {
		root.sidebarFiles = map[string]*sidebarFilesPane{}
	}
	a.sidebarFiles = root.sidebarFiles
	key := a.project.Path + "\x00" + a.sessionID + "\x00" + paneID
	files := a.sidebarFiles[key]
	if files == nil {
		files = &sidebarFilesPane{
			root: a.project.Path, sessionID: a.sessionID, paneID: paneID,
			state: sidebarfiles.NewFilesState(), homes: map[string]bool{},
			treeView: sidebarfiles.NewTreeView(), searchTreeView: sidebarfiles.NewTreeView(),
		}
		a.sidebarFiles[key] = files
	}
	if files.homes == nil {
		files.homes = map[string]bool{}
	}
	// A moved tab adopts the destination pane; its old pane survives only while
	// another tab still uses it.
	for _, other := range a.sidebarFiles {
		if other != files && other.root == files.root && other.sessionID == files.sessionID {
			delete(other.homes, tab.id)
		}
	}
	files.homes[tab.id] = true
	a.sweepSidebarFiles(a.sessionID)
	return files
}

// The pane's current frame width is registered before its children draw,
// including in splits and detached windows. A new tab has no previous bounds.
type filesPreviewLayout struct {
	width      float32
	fill, push bool
}

func (a *desktop) filesPreviewLayout(c *ui.Context, files *sidebarFilesPane) filesPreviewLayout {
	var width float32
	if pane := a.rightbarPanelOwner().dockUI.commands[dockkit.PaneID(files.paneID)]; pane != nil {
		width = pane.width
	} else {
		width = a.rightbarColumnWidth(c)
	}
	viewport, _ := c.Size()
	fill := viewport < sidebarfiles.FULLSCREEN_QUERY_WIDTH || width < sidebarfiles.FILL_BELOW
	return filesPreviewLayout{width: width, fill: fill, push: !fill && width >= sidebarfiles.PushFrom}
}

func (files *sidebarFilesPane) treeShown(layout filesPreviewLayout) bool {
	if choice := files.state.Pane(files.paneID).Open; choice != nil {
		return *choice
	}
	return files.autoShowTree && layout.push && layout.width >= sidebarfiles.AutoShowFrom
}

func (files *sidebarFilesPane) showPreviewTree(open bool) {
	files.state.Shown(files.paneID, open)
	files.searchFocus, files.treeFocus = open, false
}

func (a *desktop) sidebarFilesPreviewToggle(c *ui.Context) {
	files := a.sidebarFilesPaneForTab(a.rightbarCurrentTab())
	if files == nil {
		return
	}
	open := files.treeShown(a.filesPreviewLayout(c, files))
	deps := sidebarfiles.Deps{Theme: c.Theme(), Glyph: glyph}
	if sidebarfiles.NavigatorToggle(c, deps, open).Clicked() {
		files.showPreviewTree(!open)
		c.Invalidate()
	}
}

// sidebarFilesPreview keeps the renderer below the full-width path header.
// The navigator is a card beside wide content, an overlay in intermediate
// panes, and fills narrow panes (PreviewFrame.tsx:70-78, navigator-layout.ts).
func (a *desktop) sidebarFilesPreview(c *ui.Context, body func(*ui.Context)) {
	files := a.sidebarFilesPaneForTab(a.rightbarCurrentTab())
	row := ui.Row(c.Key("file-preview-row")).Grow(1).FillWidth().MinWidth(0).MinHeight(0).Clip()
	if files == nil {
		row.Children(func() { body(c) })
		return
	}
	layout := a.filesPreviewLayout(c, files)
	open := files.treeShown(layout)
	fill, push, available := layout.fill, layout.push, layout.width
	record := files.state.Pane(files.paneID)
	width := sidebarfiles.NavigatorGeometry(&available, record.Width).Width
	row.AlignItems(ui.Stretch).Children(func() {
		content := ui.Column(c.Key("file-preview-content")).Grow(1).FillWidth().MinWidth(0).MinHeight(0)
		if open && fill {
			content.Invisible().IgnoreInput(true).AccessHidden(true)
		}
		content.Children(func() { body(c) })
		if !open {
			return
		}
		navigator := ui.Column(c.Key("file-preview-navigator")).MinWidth(0).MinHeight(0).
			Role(ui.RoleGroup).Label(rightbarCopy(c, "文件导航", "File navigator")).
			Background(c.Theme().Surface).Clip()
		switch {
		case fill:
			navigator.Absolute().Start(0).End(0).Top(0).Bottom(0)
		case push:
			navigator.Width(width).Shrink(0).Margin(8).Radius(sidebarfiles.RadiusLG).
				Border(.5, officialBorderL2(c.Theme().Dark))
		default:
			navigator.Absolute().End(8).Top(8).Bottom(8).Width(width).
				Radius(sidebarfiles.RadiusLG).Border(.5, officialBorderL2(c.Theme().Dark))
		}
		navigator.Children(func() {
			ui.Row(c.Key("tree-header")).Height(34).Shrink(0).FillWidth().Padding(4, 6, 0, 12).
				AlignItems(ui.Center).Children(func() {
				appText(c, localizedText(c, "文件树", "File tree")).FontSize(13).FontWeight(500).SingleLine().Grow(1).MinWidth(0)
				if iconButton(c.Key("close-tree"), "close-outline-regular", localizedText(c, "收起文件树", "Collapse file tree")).Clicked() {
					files.showPreviewTree(false)
					c.Invalidate()
				}
			})
			a.sidebarFilesNavigator(c, false)
			if !fill {
				handle := ui.Box(c.Key("file-tree-resize")).Absolute().Start(-4).Top(0).Bottom(0).
					Width(8).Cursor(ui.CursorResizeColumn).Label(rightbarCopy(c, "调整文件树宽度", "Resize file tree"))
				if dx, _, held := handle.Dragged(); held && dx != 0 {
					record.Width = sidebarfiles.NavigatorGeometry(&available, width-dx).Width
					c.Invalidate()
				}
			}
		})
	})
}

// workspaceFilesShortcut follows the focused occurrence before opening a page.
// A document in the dock retains its tab and gives its navigator search focus.
func (a *desktop) workspaceFilesShortcut(c *ui.Context) {
	a.nativeSidebarCaptureContext(c)
	service := a.nativeSidebarRightService()
	target := service.commandTarget(nil)
	state, pane, ok := service.currentTarget(target)
	if !ok {
		return
	}
	tabID, _ := target["tabId"].(string)
	tab := state.record(tabID)
	if pane.Host == dockkit.HostDock && tab != nil && tab.kind == "text" && a.project.Path != "" {
		files := a.sidebarFilesPaneForTab(tab)
		if files != nil {
			files.showPreviewTree(true)
			files.searchOpen = true
			a.nativeSidebarRightSetExpandedIn(state, true)
			c.Invalidate()
			return
		}
	}
	if err := service.openTabFromTarget("files", target); err != nil {
		a.notice = err.Error()
		return
	}
	if pane.Host == dockkit.HostFloat && tab != nil && tab.kind == "files" {
		// The existing floating Files occurrence remains the target.
	} else if id, err := state.dock.ActiveDockPaneID(); err == nil {
		if selected, err := dockkit.GetPane(state.dock.Layout(), id.NodeID()); err == nil {
			tab = state.record(string(selected.ActiveTabID))
		}
	}
	if tab != nil && tab.kind == "files" {
		if files := a.sidebarFilesPaneForTab(tab); files != nil {
			files.searchOpen, files.searchFocus = true, true
			files.state.SearchBarShown(files.paneID, true)
		}
	}
	c.Invalidate()
}
