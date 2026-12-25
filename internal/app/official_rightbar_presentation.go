package app

import (
	"dsh-mygo/internal/features/rightbar/dockkit"
	"github.com/egoist/mygo/ui"
)

const rightbarAutomaticFullscreenWidth = float32(768)

// The official panel derives narrow-screen fullscreen without changing its
// recorded mode (SidebarRight.tsx:404-411). The desktop caption stays usable.
func rightbarAutoFullscreen(c *ui.Context) bool {
	return rightbarFrameWidth(c) < rightbarAutomaticFullscreenWidth
}

func (a *desktop) rightbarIsFullscreen(c *ui.Context) bool {
	if shown, _, full, reported := a.nativeRightbarPresentation(); reported {
		return shown && full
	}
	if !a.rightbarPaneOpen() {
		return false
	}
	state := a.rightbarPanel()
	return rightbarAutoFullscreen(c) || a.rightbarDockSurface(state).Layout().Mode == dockkit.ModeFullscreen
}

// On an automatically fullscreen screen the same command closes the panel and
// resets its recorded mode. A desktop toggle preserves the saved track width.
func (a *desktop) toggleRightbarFullscreen(c *ui.Context) {
	if !a.rightbarPaneOpen() {
		return
	}
	state := a.rightbarPanel()
	surface := a.rightbarDockSurface(state)
	if a.rightbarIsFullscreen(c) {
		surface.SetMode(dockkit.ModePush)
		if rightbarAutoFullscreen(c) {
			a.rightbarClosePane(c)
			surface.SetExpanded(false)
		}
	} else {
		surface.SetMode(dockkit.ModeFullscreen)
	}
	a.persistRightbarPanel(state)
	c.Invalidate()
}

// Windows keeps the Workspace sidebar and native caption above a fullscreen
// panel (SidebarRight.module.css:110-117). Below 768px the sidebar is normally
// collapsed, so the panel takes the available frame instead of disappearing.
func (a *desktop) rightbarFullscreenOverlay(c *ui.Context) {
	a.nativeSidebarCaptureContext(c)
	if !a.rightbarIsFullscreen(c) {
		return
	}
	frame, height := c.Size()
	left := a.sidebarWidth(c)
	width := max(float32(0), frame-left)
	ui.Overlay(c, func() {
		ui.Column(c.Key("rightbar-fullscreen-" + a.sessionID)).Absolute().
			Left(left).Top(40).Width(width).Height(max(float32(0), height-40)).
			MinWidth(0).MinHeight(0).Clip().Background(c.Theme().Background).
			Label(officialStreamText(c, "右侧边栏全屏", "Fullscreen right sidebar")).Children(func() {
			a.rightbarDrawPanel(c, width)
		})
	})
}

// Restore before testing the open flag: otherwise a saved open layout would
// never mount its panel in a fresh window. Empty, unconfigured test desktops
// use the same in-memory state without touching a user directory.
func (a *desktop) prepareRightbarPresentationAt(c *ui.Context) {
	a.prepareRightbarPresentation()
	// A plugin occupant reports frame presentation without changing DockKit expansion.
	if _, _, _, reported := a.nativeRightbarPresentation(); reported {
		return
	}
	// SidebarRight.tsx collapses a normal panel when its track cannot fit.
	if a.rightbarPaneOpen() && !a.rightbarIsFullscreen(c) && a.rightbarPanelWidth(c) <= 0 {
		a.rightbarClosePane(c)
	}
}

func (a *desktop) prepareRightbarPresentation() {
	if !a.nativeWorkspacePaneAvailable() || (a.sessionID == "" && !a.rightbarPaneOpen()) {
		return
	}
	a.syncNativeWorkspace()
	a.rightbarDockSurface(a.rightbarPanel())
}
