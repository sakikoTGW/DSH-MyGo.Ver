package app

import (
	"math"

	"github.com/egoist/mygo/ui"
)

func (a *desktop) changeHostDisplayZoom(c *ui.Context, action string) {
	if a.stateDir == "" {
		return
	}
	current, err := loadHostDisplayPreferences(a.stateDir)
	if err != nil {
		a.notice = "无法读取显示配置：" + err.Error()
		return
	}
	zoom := current.Zoom
	switch action {
	case "increase":
		zoom += 0.1
	case "decrease":
		zoom -= 0.1
	case "reset":
		zoom = 1
	default:
		return
	}
	zoom = math.Round(max(0.5, min(2, zoom))*10) / 10
	if zoom == current.Zoom {
		a.hostDisplay, a.hostDisplayLoaded = current, true
		_ = applyHostDisplayZoom(c, current.Zoom)
		return
	}
	saved, err := a.saveHostDisplayPatch(hostDisplayPreferencesPatch{Zoom: &zoom})
	if err != nil {
		a.notice = "无法保存显示配置：" + err.Error()
		return
	}
	if err := applyHostDisplayZoom(c, saved.Zoom); err != nil {
		a.notice = "无法应用界面缩放：" + err.Error()
	}
}

// openSessionSearch is Ctrl+K: the installed 0.2.3 client binds that chord to
// the sidebar's 「搜索会话」 control (aria-keyshortcuts="Control+K"), so the
// native shell expands the sidebar and opens its session search instead of a
// command palette.
func (a *desktop) openSessionSearch(c *ui.Context) {
	if width := c.Root().Bounds().W; width > 0 && width < 1024 {
		a.narrowExpanded = true
	} else {
		a.sidebarCollapsed = false
	}
	a.workspaceSearching = true
}

func (a *desktop) chrome(c *ui.Context) {
	if a.stateDir != "" {
		a.ensureHostDisplayLoaded()
	}
	if a.hostDisplayLoaded {
		_ = applyHostDisplayZoom(c, a.hostDisplay.Zoom)
	}
	if !a.paletteOpen {
		switch {
		case c.Shortcut(ui.Cmd, ui.KeyEqual) || c.Shortcut(ui.Cmd|ui.Shift, ui.KeyEqual):
			a.changeHostDisplayZoom(c, "increase")
		case c.Shortcut(ui.Cmd, ui.KeyMinus):
			a.changeHostDisplayZoom(c, "decrease")
		case c.Shortcut(ui.Cmd, ui.Key0):
			a.changeHostDisplayZoom(c, "reset")
		}
	}
}

func (a *desktop) mainPane(c *ui.Context) {
	if a.panel == "plugins" {
		a.pluginsView(c)
		return
	}
	if a.panel == "schedules" {
		a.scheduleView(c)
		return
	}
	if a.nativeMainPanelKey != "" && a.nativeMainPanel(c) {
		return
	}
	ui.Column(c.Key("conversation-pane")).Fill().AlignItems(ui.Stretch).Children(func() {
		a.conversationHeader(c)
		if a.panel != "" && a.panel != "settings" && a.panel != "runtime-config" {
			a.shellPanel(c)
			return
		}
		if a.notice != "" {
			a.noticeBanner(c)
		}
		if a.project.Path == "" {
			ui.Column(c).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() { a.emptyProject(c) })
			return
		}
		if a.sessionID == "" {
			ui.Column(c).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() { a.emptySession(c) })
			return
		}
		if !a.hasChatHistory() {
			a.heroView(c)
			return
		}
		// A notice changes the sibling index, but must not reset conversation-local state.
		body := ui.Column(c.Key("conversation-content")).Grow(1).MinHeight(0).AlignItems(ui.Stretch)
		if panel := a.sessionPanelPresentation(c); panel.shown && !panel.overlay && panel.inset > 0 {
			body.Margin(0, panel.inset, 0, 0)
		}
		body.Children(func() {
			a.timelineView(c)
			a.composer(c)
		})
	})
}

func (a *desktop) noticeBanner(c *ui.Context) {
	ui.Row(c).FillWidth().Shrink(0).Padding(10, 24).Gap(10).
		Background(c.Theme().Warning.Alpha(.08)).AlignItems(ui.Center).Children(func() {
		glyph(c, "question-outline-regular", 16).TextColor(c.Theme().Warning)
		appText(c, a.notice).FontSize(13).TextColor(c.Theme().Text).Grow(1).MinWidth(0).Selectable()
		a.fileActionNotice(c)
		if iconButton(c, "close-outline-regular", "关闭通知").Clicked() {
			a.notice = ""
			a.fileActions.saved = nil
		}
	})
}

func (a *desktop) emptyProject(c *ui.Context) {
	if a.storageError == "" {
		a.heroView(c)
		return
	}
	ui.Column(c).Grow(1).MinHeight(0).Center().Gap(12).Children(func() {
		glyph(c, "folder-open-regular", 28).TextColor(c.Theme().TextMuted)
		appText(c, officialText(c, "打开一个项目文件夹")).FontSize(20).Bold()
		if a.storageError != "" {
			appText(c, a.storageError).FontSize(13).TextColor(c.Theme().Warning).MaxWidth(500).Selectable()
		} else {
			small(c, officialText(c, "选择本地项目以连接 DSH 并开始会话。")).FontSize(13)
		}
		open := ui.PrimaryButton(c, "打开项目文件夹").Height(36).Disabled(a.store == nil || a.picking)
		if open.Clicked() {
			a.pickProject()
		}
	})
}

func (a *desktop) emptySession(c *ui.Context) {
	ui.Column(c).Grow(1).MinHeight(0).Center().Gap(10).Children(func() {
		// The first send already has a connected Host. Keep its editor alive
		// across session creation, including any subsequent edits.
		if a.connecting || a.opening && (a.sessionNavigation == nil || !a.sessionNavigation.send) {
			appText(c, officialText(c, "正在连接 DSH")).FontSize(18).Bold()
			small(c, officialText(c, "连接完成后即可打开会话。")).FontSize(13)
			return
		}
		if a.client == nil {
			appText(c, officialText(c, "DSH 尚未连接")).FontSize(18).Bold()
			if a.notice != "" {
				small(c, a.notice).FontSize(13).Selectable()
			}
			retry := ui.PrimaryButton(c, "连接 DSH").Height(36).Disabled(a.connecting)
			if retry.Clicked() {
				a.reconnect()
			}
			return
		}
		a.heroView(c)
	})
}

func (a *desktop) shellPanel(c *ui.Context) {
	ui.Column(c).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
		ui.Row(c).Height(56).FillWidth().Padding(0, 28).Gap(12).AlignItems(ui.Center).Children(func() {
			appText(c, officialText(c, "关于 DSH-MyGo")).FontSize(18).FontWeight(500).Grow(1).MinWidth(0)
			if ui.Button(c, officialText(c, "返回对话")).Height(32).Clicked() {
				a.panel = ""
			}
		})
		horizontalRule(c)
		ui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
			ui.Column(c).FillWidth().MaxWidth(720).AlignSelf(ui.Center).Padding(24, 28).Gap(16).Children(func() {
				a.panelValue(c, "应用", "DSH-MyGo")
				a.panelValue(c, "连接状态", a.connectionDescription())
				if a.runtimeDir != "" {
					a.panelValue(c, "运行时目录", a.runtimeDir)
				}
			})
		})
	})
}

func (a *desktop) panelValue(c *ui.Context, label, value string) {
	ui.Column(c).FillWidth().Gap(6).Children(func() {
		small(c, label).FontSize(12)
		appText(c, value).FontSize(14).LineHeight(1.4).Selectable().FillWidth()
	})
}

func (a *desktop) connectionDescription() string {
	if a.client != nil {
		return "已连接"
	}
	if a.connecting {
		return "正在连接"
	}
	if a.project.Path != "" {
		return "未连接"
	}
	return "未选择项目"
}

func permissionLabel(mode string) string {
	switch mode {
	case "read-only":
		return "只读权限"
	case "workspace-write":
		return "工作区写入"
	case "danger-full-access":
		return "完全访问"
	default:
		if mode == "" {
			return "权限未指定"
		}
		return mode
	}
}
