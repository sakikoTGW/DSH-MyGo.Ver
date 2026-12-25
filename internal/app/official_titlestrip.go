package app

import (
	"math"

	mygoui "dsh-mygo/packages/mygo-ui"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// titleStrip is the 40px Windows caption the desktop shell reserves above both
// columns: the sidebar fill runs behind the application menu (AppFrame.module.css
// L27-47, WINDOWS_TITLEBAR_HEIGHT = 40 in apps/desktop/src/windows-layout.ts).
//
// The window controls are the native ones the operating system paints over the
// page, which is MyGo's counterpart of Electron's titleBarOverlay
// (apps/desktop/src/main.ts L271-276): the page draws no − ▢ ✕ of its own, so
// there is nothing to duplicate. The strip therefore ends at the trailing
// spacer, and the native buttons sit over it in the window's top-right corner.
func (a *desktop) titleStrip(c *ui.Context) {
	a.titleStripFrame(c, railChromeBackground, true)
}

// titleStripColors are the caption's label and hover roles over one strip fill.
// The official menubar reads --dsw-alias-label-secondary for its idle labels and
// --dsw-alias-interactive-bg-hover with --dsw-alias-label-primary for the hovered
// or open one (preload-menu.ts L20-24). A strip that owns its whole window can
// carry a fill from the other appearance (the start page's dark tint in a light
// theme), so the dark sheet's roles replace the theme's there.
type titleStripColors struct {
	label      ui.Color
	muted      ui.Color
	hover      ui.Color
	hoverLabel ui.Color
}

// titleStripOn draws the same caption over a surface that owns its whole window:
// the onboarding page paints alias-bg-base under it and has no sidebar, so the
// strip takes the page colour instead of the shell's sidebar fill. The start
// page passes its own tint for the same reason (official_welcome.go).
func (a *desktop) titleStripOn(c *ui.Context, fill ui.Color) {
	a.titleStripFrame(c, fill, false)
}

// Windows paints these buttons separately from the UI theme. Use the
// surface behind them even when the application appearance stays dark.
func (a *desktop) syncTitleButtons(dark bool) {
	theme := mygo.ThemeLight
	if dark {
		theme = mygo.ThemeDark
	}
	if a.titleButtonsTheme == theme {
		return
	}
	a.titleButtonsTheme = theme
	if a.window != nil {
		a.window.SetWindowButtonsTheme(theme)
	}
}

func (a *desktop) titleStripFrame(c *ui.Context, fill ui.Color, workspace bool) {
	dark := surfaceIsDark(fill)
	a.syncTitleButtons(dark)
	// Windows caption controls occupy x12 and, only when collapsed, x48.
	// SidebarRoot.module.css:52-58,94-120 fixes both at 28x28; the menubar
	// therefore starts at 48px expanded and 84px collapsed.
	menuStart := float32(48)
	collapsed := a.sidebarCollapsed
	if w, _ := c.Size(); w > 0 && w < 1024 {
		collapsed = !a.narrowExpanded
	}
	if collapsed {
		menuStart = 84
	}
	// The caption fill is the sidebar fill the official desktop feeds the native
	// titleBarOverlay as `color` (preload-windows.ts probes
	// --dsw-specific-sidebar-fill); railChromeBackground carries it for the
	// active palette, so the strip follows light and alternate palettes instead
	// of staying on the dark token.
	colors := titleStripColors{
		label:      labelSecondary,
		muted:      c.Theme().TextMuted,
		hover:      c.Theme().SurfaceHover,
		hoverLabel: c.Theme().Text,
	}
	if dark != c.Theme().Dark {
		// The strip carries the other appearance's surface (the start page's dark
		// tint in a light theme): the theme's text and hover roles would vanish
		// on it, so the sheet that owns the fill contributes them. Dark sheet:
		// interactive-bg-hover white 8%, label-primary bluish-50, label-secondary
		// bluish-300, label-tertiary bluish-400 (design-platform.css L394, L411,
		// L350). Light sheet: interactive-bg-hover rgb(38,49,72) 6%,
		// label-primary bluish-1000, label-secondary bluish-700 (L242, L259, L69).
		if dark {
			colors = titleStripColors{
				label:      ui.Hex("#cfd3d6"),
				muted:      ui.Hex("#adb2b8"),
				hover:      ui.RGBA(255, 255, 255, 20.0/255.0),
				hoverLabel: ui.Hex("#f9fafb"),
			}
		} else {
			colors = titleStripColors{
				label:      ui.Hex("#61666b"),
				muted:      ui.Hex("#81858c"),
				hover:      ui.RGBA(38, 49, 72, 0.06),
				hoverLabel: ui.Hex("#0f1115"),
			}
		}
	}
	ui.Row(c).FillWidth().Height(40).Shrink(0).Padding(0, 8).AlignItems(ui.Center).
		Background(fill).DragWindow().Children(func() {
		// 8px strip padding + 4px spacer puts the 28px toggle at x12.
		ui.Box(c).Width(4).Shrink(0)
		toggleLabel := "收起侧边栏"
		if collapsed {
			toggleLabel = "展开侧边栏"
		}
		toggle := ui.ButtonBase(c).Key("sidebar-toggle").Size(28, 28).Center().Shrink(0).Radius(8).
			Label(toggleLabel).Tooltip(toggleLabel).Cursor(ui.CursorPointer).TextColor(colors.label)
		if toggle.Hovered() {
			toggle.Background(colors.hover).TextColor(colors.hoverLabel)
		}
		toggle.Children(func() { glyph(c, "panel-left-outline-regular", 16) })
		if toggle.Clicked() {
			a.toggleSidebar(c)
			// The caption is the window-chrome control: the column must be
			// present on the next frame, not after a 300ms track animation.
			a.sidebarMotion.trackAnimated = false
		}
		if collapsed && workspace {
			ui.Box(c).Width(8).Shrink(0)
			newSession := ui.ButtonBase(c).Key("caption-new-session").Size(28, 28).Center().Shrink(0).Radius(8).
				Label(officialText(c, "新会话")).Tooltip(officialText(c, "新会话")).Cursor(ui.CursorPointer).TextColor(colors.label)
			if newSession.Hovered() {
				newSession.Background(colors.hover).TextColor(colors.hoverLabel)
			}
			newSession.Children(func() { glyph(c, "new-chat-outline-regular", 16) })
			if newSession.Clicked() {
				a.newSession()
			}
			ui.Box(c).Width(8).Shrink(0)
		} else {
			ui.Box(c).Width(menuStart - 40).Shrink(0)
		}
		ui.Row(c).Gap(2).AlignItems(ui.Center).Children(func() {
			a.titleStripMenu(c, "应用", []titleStripItem{
				{label: "关于 DeepSeek Harness", action: func() { a.panel = "about" }},
				{separator: true},
				{label: "设置", shortcut: a.shortcutKeysLabel("settings.open"), disabled: !workspace, action: func() {
					a.HostRunCommand(mygoui.CommandOpenSettings, "")
				}},
				{separator: true},
				{label: "检查更新", action: func() {
					if a.appUpdateURL() != "" {
						a.checkAppUpdate(true)
						return
					}
					a.panel, a.settings.active = "settings", "updates"
					a.checkForUpdate()
				}},
				{label: "管理 dsh 命令…", action: func() { a.showCLIManagement() }},
				{separator: true},
				// The ordinary quit entry retains the Host task confirmation.
				{label: "退出", action: func() { a.quitApplication() }},
			}, colors)
			services := c.Services()
			items := make([]titleStripItem, 0, 9)
			for _, edit := range []struct {
				label, shortcut string
				command         ui.EditCommand
				separator       bool
			}{
				{label: "撤销", shortcut: "Ctrl+Z", command: ui.EditUndo},
				{label: "重做", shortcut: "Ctrl+Y", command: ui.EditRedo},
				{separator: true},
				{label: "剪切", shortcut: "Ctrl+X", command: ui.EditCut},
				{label: "复制", shortcut: "Ctrl+C", command: ui.EditCopy},
				{label: "粘贴", shortcut: "Ctrl+V", command: ui.EditPaste},
				{label: "删除", command: ui.EditDelete},
				{separator: true},
				{label: "全选", shortcut: "Ctrl+A", command: ui.EditSelectAll},
			} {
				if edit.separator {
					items = append(items, titleStripItem{separator: true})
					continue
				}
				command := edit.command
				items = append(items, titleStripItem{label: edit.label, shortcut: edit.shortcut,
					disabled: !services.EditingCommandEnabled(command),
					enabled:  func() bool { return services.EditingCommandEnabled(command) },
					action:   func() { services.PerformEditingCommand(command) }})
			}
			a.titleStripMenu(c, "编辑", items, colors)
		})
		if mygoExtras && workspace {
			a.shelfCaption(c, colors)
		}
		ui.Spacer(c)
	})
}

func (a *desktop) captureTitleMenuInput(input ui.InputEvent) bool {
	if a.titleMenuOpen == "" || input.Kind != ui.InputKeyDown || input.Composing {
		return false
	}
	if input.Key == ui.KeyTab {
		a.titleMenuOpen = ""
		a.titleMenuSelection = -1
		a.titleMenuItems = nil
		return false
	}
	if input.Mods != 0 {
		return false
	}
	items := a.titleMenuItems
	move := func(delta int) bool {
		if len(items) == 0 {
			return false
		}
		index := a.titleMenuSelection
		if index < 0 {
			if delta > 0 {
				index = -1
			} else {
				index = 0
			}
		}
		for range len(items) {
			if delta > 0 {
				index = (index + 1) % len(items)
			} else if index < 0 {
				index = 0
			} else {
				index = (index - 1 + len(items)) % len(items)
			}
			if !items[index].separator && !items[index].isDisabled() {
				a.titleMenuSelection = index
				return true
			}
		}
		a.titleMenuSelection = -1
		return false
	}
	close := func() {
		a.titleMenuOpen = ""
		a.titleMenuItems = nil
		a.titleMenuSelection = -1
	}
	switch input.Key {
	case ui.KeyDown:
		move(1)
		return true
	case ui.KeyUp:
		move(-1)
		return true
	case ui.KeyHome:
		a.titleMenuSelection = -1
		move(1)
		return true
	case ui.KeyEnd:
		a.titleMenuSelection = 0
		move(-1)
		return true
	case ui.KeyEnter:
		index := a.titleMenuSelection
		if index >= 0 && index < len(items) && !items[index].isDisabled() && !items[index].separator {
			item := items[index]
			close()
			if item.action != nil {
				item.action()
			}
		}
		return true
	case ui.KeyEscape:
		close()
		return true
	}
	return false
}

// surfaceIsDark reports whether a caption fill takes the dark sheet's label and
// hover roles: the relative luminance of its sRGB channels, the threshold between
// the official light and dark sidebar fills (#f9fafb and #1b1b1c).
func surfaceIsDark(color ui.Color) bool {
	linear := func(v uint8) float64 {
		s := float64(v) / 255
		if s <= 0.04045 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	luminance := 0.2126*linear(color.R) + 0.7152*linear(color.G) + 0.0722*linear(color.B)
	return luminance < 0.18
}

type titleStripItem struct {
	label, shortcut string
	action          func()
	enabled         func() bool
	disabled        bool
	separator       bool
}

func (item titleStripItem) isDisabled() bool {
	if item.enabled != nil {
		return !item.enabled()
	}
	return item.disabled
}

func (a *desktop) titleStripMenu(c *ui.Context, label string, items []titleStripItem, colors titleStripColors) {
	displayLabel := officialText(c, label)
	if label == "应用" {
		displayLabel = localizedText(c, label, "Application")
	}
	open := a.titleMenuOpen == label
	button := ui.ButtonBase(c).Row().Height(28).Padding(0, 10).Radius(6).AlignItems(ui.Center).
		Label(displayLabel).Cursor(ui.CursorPointer).KeepFocus().
		Role(ui.RoleMenuButton).HasPopup(ui.PopupMenu).Expanded(open)
	labelColor := colors.label
	if open || button.Hovered() {
		button.Background(colors.hover)
		labelColor = colors.hoverLabel
	}
	button.Children(func() { appText(c, displayLabel).FontSize(14).FixedLineHeight(20).TextColor(labelColor) })
	if button.Clicked() {
		if open {
			a.titleMenuOpen = ""
			a.titleMenuItems = nil
			a.titleMenuSelection = -1
		} else {
			a.titleMenuOpen = label
			a.titleMenuItems = items
			a.titleMenuSelection = -1
		}
		open = !open
	}
	if open {
		a.titleMenuItems = items
		index := a.titleMenuSelection
		if index >= 0 && (index >= len(items) || items[index].separator || items[index].isDisabled()) {
			a.titleMenuSelection = -1
		}
	}
	if !open {
		return
	}
	ui.PopoverBase(c, button, &open, func(panel ui.Element) {
		panel.Column().Width(240).Padding(6).Gap(2).Radius(12).KeepFocus().
			Background(a.adaptiveSurface(c, "#28282b")).Border(.5, c.Theme().Border).
			Role(ui.RoleMenu).Label(displayLabel).Children(func() {
			for index, item := range items {
				if item.separator {
					ui.Box(c).FillWidth().Height(1).Margin(4, 6).Background(c.Theme().Border)
					continue
				}
				item := item
				label := officialText(c, item.label)
				row := ui.ButtonBase(c).Row().FillWidth().Height(32).Padding(0, 10).Radius(8).AlignItems(ui.Center).
					Justify(ui.Start).Label(label).Cursor(ui.CursorPointer).KeepFocus().TabStop(false).Disabled(item.isDisabled()).
					Role(ui.RoleMenuItem).AccessSelected(index == a.titleMenuSelection)
				if index == a.titleMenuSelection || row.Hovered() {
					row.Background(c.Theme().SurfaceHover)
				}
				row.Children(func() {
					appText(c, label).FontSize(13).FixedLineHeight(20).Shrink(0)
					if item.shortcut != "" {
						ui.Spacer(c)
						appText(c, item.shortcut).FontSize(12).TextColor(c.Theme().TextMuted)
					}
				})
				if row.Clicked() {
					open = false
					a.titleMenuOpen = ""
					a.titleMenuItems = nil
					a.titleMenuSelection = -1
					if item.action != nil {
						item.action()
					}
				}
			}
		})
	})
	if !open {
		a.titleMenuOpen = ""
		a.titleMenuItems = nil
		a.titleMenuSelection = -1
	}
}
