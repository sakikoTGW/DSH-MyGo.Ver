package app

import (
	"strings"

	"dsh-mygo/internal/plugins/shared/slots"
	mygoui "dsh-mygo/packages/mygo-ui"
	"github.com/egoist/mygo/ui"
)

// appText renders each transparent text layer with grayscale coverage, as the
// official browser frontend does. Cache is refreshed when text or style changes.
func appText(c *ui.Context, text string) ui.Element { return ui.Text(c, text).Cache() }
func horizontalRule(c *ui.Context) {
	ui.Box(c).Height(0.5).FillWidth().Shrink(0).Background(c.Theme().Border)
}
func small(c *ui.Context, text string) ui.Element {
	return appText(c, text).FontSize(metaSize).TextColor(c.Theme().TextMuted)
}

// startupView is the one state the window shows while the SDK runtime starts for
// the first time: a title, progress text, or the concrete failure with a retry
// action. It never exposes the empty application shell, and it never replaces a
// shell this window already showed: switching workspaces reconnects in place
// (desktop.go awaitingStartup).
func (a *desktop) startupView(c *ui.Context) {
	// Keep the Windows caption draggable before a workspace is connected,
	// without exposing its menus or sidebar shortcuts during startup.
	a.syncTitleButtons(surfaceIsDark(railChromeBackground))
	ui.Box(c).FillWidth().Height(40).Shrink(0).DragWindow()
	if help := a.startupHelp; help != nil && !a.connecting && !a.runtimeProvisioning && a.notice != "" && a.notice == help.notice {
		a.startupRecoveryView(c, help)
		return
	}
	ui.Column(c).FillWidth().Grow(1).MinHeight(0).AlignItems(ui.Center).Justify(ui.Center).Gap(12).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			brandWordmarkDraw(c, 22)
		})
		if a.runtimeProvisioning {
			small(c, a.notice)
			return
		}
		if a.notice != "" {
			appText(c, a.notice).FontSize(13).TextColor(c.Theme().Danger).MaxWidth(560).TextAlign(ui.Center)
			if ui.Button(c, officialText(c, "重试")).Height(32).Padding(0, 14).Disabled(a.connecting).Clicked() {
				a.notice = ""
				a.reconnect()
			}
			if ui.Button(c, officialText(c, "打开项目文件夹")).Height(32).Padding(0, 14).Clicked() {
				a.pickProject()
			}
			return
		}
		status := officialText(c, "正在启动 DSH…")
		if r := a.runtimes[a.project.Path]; r != nil {
			switch r.startupPhase {
			case "profile":
				status = localizedText(c, "正在读取 DSH 配置…", "Reading the DSH profile…")
			case "plugins":
				status = localizedText(c, "正在加载 DSH 插件…", "Loading DSH plugins…")
			case "history", "administration", "services", "extensions", "ready":
				status = localizedText(c, "正在连接工作区…", "Connecting to the workspace…")
			}
		}
		small(c, status)
	})
	ui.Box(c).Height(40).Shrink(0)
}

func glyph(c *ui.Context, name string, size float32) ui.Element {
	if svg := officialIcon(name); svg != nil {
		return ui.Image(c, svg).Fit(ui.Contain).Size(size, size).Shrink(0)
	}
	return ui.Box(c).Size(size, size).Shrink(0)
}
func iconButton(c *ui.Context, name, label string) ui.Element {
	return iconButtonWithSize(c, name, label, 16, false)
}
func iconButtonWithSize(c *ui.Context, name, label string, size float32, mirrorX bool) ui.Element {
	b := ui.ButtonBase(c).Size(28, 28).Center().Shrink(0).Radius(8).Label(label).Tooltip(label).Cursor(ui.CursorPointer).TextColor(c.Theme().TextMuted)
	if b.Hovered() {
		b.Background(c.Theme().SurfaceHover).TextColor(c.Theme().Text)
	}
	b.Children(func() {
		image := glyph(c, name, size)
		if mirrorX {
			image.Scale(-1, 1)
		}
	})
	return b
}

// Desktop AppFrame.tsx:170-195 uses a zero-width collapsed column on Windows
// and macOS. The 56px rail belongs to the served web layout, not this app.
func (a *desktop) sidebarTargetWidth(c *ui.Context) float32 {
	width, _ := c.Size()
	if width > 0 && width < 1024 {
		if a.narrowExpanded {
			return a.sidebarPanelWidth()
		}
		return 0
	}
	if a.sidebarCollapsed {
		return 0
	}
	// columns.ts:58 — the saved width clamped to [SIDEBAR_MIN, SIDEBAR_MAX];
	// the drag handle writes it (official_sidebar_layout.go).
	return a.sidebarPanelWidth()
}
func (a *desktop) toggleSidebar(c *ui.Context) {
	if w, _ := c.Size(); w > 0 && w < 1024 {
		a.narrowExpanded = !a.narrowExpanded
		a.sidebarMotion.trackAnimated = true
	} else {
		a.toggleExpandedSidebar()
	}
}
func (a *desktop) conversationWidth(c *ui.Context) float32 {
	width := c.Root().Bounds().W
	if width <= 0 {
		width = 1448
	}
	center := width - a.sidebarWidth(c)
	// Official chat content width: min(100% - 32px, 880px)
	// (ConversationRoot.module.css:556); the composer card adds 32px of
	// clearance, so its cap is 912px.
	return max(0, min(center-64, max(float32(680), min(float32(880), center*0.64))))
}

// rightbarColumnWidth is the width the docked right panel actually takes from
// the frame. Width decisions inside the centre column (the composer card and
// its responsive row) subtract this track as well as the left sidebar.
func (a *desktop) rightbarColumnWidth(c *ui.Context) float32 {
	if shown, track, _, reported := a.nativeRightbarPresentation(); reported {
		if !shown || !track {
			return 0
		}
		return a.rightbarPanelWidth(c)
	}
	if !a.rightbarPaneOpen() || rightbarAutoFullscreen(c) {
		return 0
	}
	return a.rightbarPanelWidth(c)
}

func (a *desktop) view(c *ui.Context) {
	c.SetMenuPresentation(ui.PopoverMenus)
	c.SetTheme(workbenchTheme)
	a.applyClientPreferences(c)
	a.applyHostDisplayPreferences(c)
	a.pocketInput = pocketInputRect(ui.FocusedTextBounds(c), c.Zoom())
	c.Root().Background(railChromeBackground).Font(c.Theme().Font).FontSize(c.Theme().FontSize).Lang(a.settings.locale)
	a.syncGenuiPanels()
	a.nativeWorkspace.sidebar.viewing = ""
	a.prepareRightbarPresentationAt(c)
	if id := a.sessionAlerts.uncover; id != "" {
		a.sessionAlerts.uncover = ""
		if id == a.sessionID && a.panel == "" && a.rightbarIsFullscreen(c) {
			a.toggleRightbarFullscreen(c)
		}
	}
	a.installOfficialShortcuts(c)
	a.syncOptionalFeaturesPage()
	if a.panel != "plugins" {
		a.resetPluginsView()
	}
	a.nativeWorkspaceShortcuts(c)
	// Session-scoped plugin contributions follow the shell's current session.
	a.syncNativePluginSession()
	if a.expanded == nil {
		a.expanded = map[string]bool{}
	}
	if backgroundNoticeOpen, _ := shellWindow.backgroundNotice(); !a.paletteOpen && !a.globalSearch.open && !backgroundNoticeOpen {
		switch {
		case c.Shortcut(ui.Cmd, ui.KeyL) && a.shortcutModal(c) == "":
			a.panel = ""
			a.focusInput = true
		case c.Shortcut(0, ui.KeyEscape):
			switch {
			case a.platform.page != "":
				a.closePlatformView()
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
			case a.sessionPanel.overlay && !c.HasOpenDialog() && !c.HasOpenPopover():
				// The overlay handles Esc before the rest of the shell does, as the
				// official panel does while it floats over the transcript
				// (ui-session-panel/README.zh.md:39).
				a.closeSessionPanel(c)
			case a.workspaceSearching:
				a.workspaceSearching = false
				a.workspaceQuery = ""
			case a.panel != "":
				a.panel = ""
			case a.isRunning() && !c.ShortcutRepeated():
				a.handleStopShortcut(c)
			}
		}
	}
	frame := ui.Column(c).Fill()
	a.syncSidebarMotion(c, frame)
	frame.Children(func() {
		if a.awaitingStartup() {
			// Only the conversation composer consumes this focus request.
			a.focusInput = true
			a.leaveWelcomePresentation()
			a.startupView(c)
			return
		}
		// The desktop start page owns the first screen while nobody is signed in:
		// sign in, add an API key, or open a conversation (which dismisses it).
		// A fresh signed-in account walks the official four-page onboarding.
		// The instrumentation build skips both first-run surfaces: the acceptance
		// harness drives the shell deterministically and cannot sign in.
		if (!automationBuild || automationFirstRun()) && a.onboardingActive() {
			a.leaveWelcomePresentation()
			a.onboardingView(c)
			return
		}
		if (!automationBuild || automationFirstRun()) && a.welcomeActive() {
			a.welcomeView(c)
			return
		}
		a.leaveWelcomePresentation()
		a.chrome(c)
		// Windows desktop frame: a 40px caption strip above both columns paints
		// the sidebar fill, carries the application menu and the window controls
		// (AppFrame.module.css / WINDOWS_TITLEBAR_HEIGHT = 40).
		a.titleStrip(c)
		ui.Row(c).Key("workbench-columns").Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
			if a.sidebarWidth(c) > 0 {
				ui.Column(c).Key("sidebar-track").Width(a.sidebarWidth(c)).Shrink(0).FillHeight().Clip().Children(func() {
					a.sidebar(c)
				})
			} else {
				// The transcript is still readable when the Windows sidebar folds to zero.
				a.syncSidebarReading(c)
			}
			ui.Column(c).Key("workbench-center").Grow(1).MinWidth(0).Background(c.Theme().Background).Radius(16, 0, 0, 0).Clip().AlignItems(ui.Stretch).Children(func() {
				a.mainPane(c)
				a.sessionPanelView(c)
				a.computerPreviewView(c)
			})
			// The right sidebar: the tab strip and the active tab
			// (ui-sidebar-right/README.zh.md:12,52).
			a.rightbarPane(c)
			// The frame divider between the sidebar and the centre column sits
			// above both, as the right column's handle does.
			if a.sidebarWidth(c) > 0 {
				a.sidebarResizeHandle(c, a.sidebarWidth(c))
			}
		})
	})
	a.rightbarFullscreenOverlay(c)
	a.rightbarFloatingOverlays(c)
	if a.panel == "settings" {
		a.settingsDialogView(c)
	}
	// The shortcut reference also opens directly from the workbench.
	a.settingsShortcutsDialog(c)
	if a.modelPicker.teamConfirm != nil {
		a.teamDisableConfirmation(c)
	}
	if a.panel == "runtime-config" {
		a.runtimeConfigView(c)
	}
	if a.paletteOpen {
		a.paletteView(c)
	}
	if mygoExtras && a.globalSearch.open {
		a.globalSearchView(c)
	}
	if a.previewOpen {
		a.previewView(c)
	}
	// The import picker is application-wide: it opens from the sidebar's + menu,
	// which is reachable without a conversation on screen.
	a.importOverlay(c)
	a.accountDialogs(c)
	a.permissionDialogs(c)
	a.platformPageView(c)
	// Plugin `shell.overlay` contributions paint above everything the shell owns,
	// matching the Web shell's overlay seat.
	a.nativePluginOverlays(c)
	a.connectorAccountOverlays(c)
	a.workspacePickerDialog(c)
	a.appUpdateDialog(c)
	a.sessionRenameOverlay(c)
	a.sessionArchiveOverlay(c)
	a.backgroundNoticeView(c)
}

// pendingView renders one pending human interaction in the composer takeover
// seat: a tool approval uses the shared approval card, a question set uses the
// question composer (official ui-approval and ui-user-questions).
func (a *desktop) pendingView(c *ui.Context, pending *interaction) {
	if len(pending.Questions) == 0 {
		a.approvalCardView(c, pending)
		return
	}
	a.questionCardView(c, pending)
}

func (a *desktop) statusText() (string, ui.Color) {
	t := workbenchTheme
	switch {
	case a.storageError != "":
		return "项目状态读取失败", t.Warning
	case a.pending[a.sessionID] != nil:
		return "等待你处理", t.Warning
	case a.isRunning():
		return "DSH 正在工作", t.Success
	case a.sending[a.sessionID]:
		return "正在提交消息", t.TextMuted
	case a.opening || a.connecting:
		return "正在连接 DSH", t.TextMuted
	case a.client != nil:
		return "DSH 已连接", t.Success
	case a.project.Path != "":
		return "DSH 未连接", t.Warning
	default:
		return "尚未打开项目", t.TextMuted
	}
}

// openPalette opens the command palette from the Plugins page's 「命令面板」
// row. The installed 0.2.3 client has no global command palette (Ctrl+K there
// searches sessions), so this shell keeps the surface inside Plugins instead of
// a header button, a shortcut or an application-wide hotkey.
func (a *desktop) openPalette() {
	a.paletteOpen = true
	a.query = ""
	a.highlight = 0
	a.commandList = ui.ListState{}
}
func (a *desktop) paletteView(c *ui.Context) {
	mygoui.RenderCommandPalette(c, mygoui.CommandPalette{
		Open: &a.paletteOpen, Query: &a.query, Highlight: &a.highlight,
		List: &a.commandList, Commands: a.paletteActions,
		Surface: railBackground, Selected: activeRow, MetaSize: metaSize,
		Translate: func(value string) string { return officialText(c, value) },
		Commit: func(action func()) {
			if a.window != nil {
				a.window.Update(action)
			} else {
				action()
			}
		},
	})
}
func (a *desktop) paletteActions() []slots.Command {
	return mygoui.MatchCommands(slots.ShortcutCommands(a), a.query)
}
func sessionTitle(title string) string {
	if strings.TrimSpace(title) == "" {
		return "新会话"
	}
	return title
}
