package app

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

func (a *desktop) globalSearchButton(c *ui.Context) {
	label := localizedText(c, "全局搜索", "Global search")
	button := iconButton(c, "search-outline-regular", label).Tooltip(a.shortcutHint(c, label, "mygo.search")).Margin(0, 4)
	if button.Clicked() {
		a.openGlobalSearch()
	}
}

// Keep a single backdrop sample for the whole palette. The input, results
// and tabs share the same blurred background, including at the separators.
func searchPanelSurface(c *ui.Context, backdrop, panel ui.Element) {
	white := ui.Hex("#ffffff")
	fill := settingsMenuFill(c)
	scrim, shadow := ui.RGBA(24, 31, 43, .18), ui.RGBA(15, 24, 40, .16)
	rim, base := white.Alpha(.91), white.Alpha(.36)
	if c.Theme().Dark {
		scrim, shadow = ui.RGBA(0, 0, 0, .32), ui.RGBA(0, 0, 0, .38)
		rim, base = white.Alpha(.26), white.Alpha(.08)
	}
	backdrop.Background(scrim)
	panel.Radius(18).Clip()
	if prefs := c.Preferences(); prefs.HighContrast || prefs.ReduceTransparency {
		panel.Background(c.Theme().Surface).Border(1, c.Theme().Border)
		return
	}
	panel.BackdropBlur(16).
		LinearGradient(ui.LinearGradient{Angle: 160, Stops: []ui.GradientStop{
			{At: 0, Color: fill.Mix(white, .11).Alpha(.84)},
			{At: .48, Color: fill.Alpha(.50)},
			{At: 1, Color: fill},
		}}).
		Border(1, ui.Transparent).BorderLinearGradient(ui.LinearGradient{From: rim, To: base, Angle: 165}).
		Shadow(0, 3, 9, 0, shadow.Alpha(.08)).
		Shadow(0, 16, 44, -6, shadow)
}

func searchCloseButton(c *ui.Context, muted ui.Color) bool {
	label := localizedText(c, "关闭搜索", "Close search")
	b := ui.ButtonBase(c.Key("close-search")).Size(42, 36).Shrink(0).Radius(9).Center().
		Label(label).Tooltip(label).Cursor(ui.CursorPointer)
	ink := c.Theme().Text
	fill, line := ink.Alpha(.025), ink.Alpha(.14)
	if b.Pressed() {
		fill, muted = ink.Alpha(.14), ink
	} else if b.Hovered() || b.FocusVisible() {
		fill, muted = ink.Alpha(.08), ink
	}
	b.Children(func() {
		appText(c, "Esc").FontSize(11).FontWeight(500).TextColor(muted).
			FixedLineHeight(18).Padding(2, 7).Radius(6).Background(fill).Border(.5, line)
	})
	return b.Clicked()
}

func (a *desktop) globalSearchView(c *ui.Context) {
	s := &a.globalSearch
	tr := func(zh, en string) string { return localizedText(c, zh, en) }
	tabs := []string{tr("全部", "All"), tr("聊天", "Chats"), tr("操作", "Actions"), tr("工作区", "Workspaces"), tr("文件", "Files"), tr("正文", "Messages")}
	placeholders := []string{tr("搜索 DSH-MyGo", "Search DSH-MyGo"), tr("搜索聊天", "Search chats"), tr("搜索操作和设置", "Search actions and settings"), tr("搜索工作区", "Search workspaces"), tr("搜索当前工作区文件", "Search workspace files"), tr("搜索聊天正文", "Search messages")}
	w, h := c.Size()
	width := min(float32(744), w-32)
	height := min(float32(500), h-48)
	var run func()
	ui.DialogBase(c.Key("mygo-global-search"), &s.open, func(backdrop, panel ui.Element) {
		if !s.open {
			return
		}
		if panel.OverlayShortcut(ui.Cmd, ui.KeyW) {
			s.open = false
			return
		}
		panel.Label(tr("全局搜索", "Global search")).Column().Width(width).Height(height)
		searchPanelSurface(c, backdrop, panel)
		border := c.Theme().Text.Alpha(.09)
		muted := hostDisplayAliases(c.Theme().Dark).LabelSecondary
		if c.Preferences().HighContrast {
			muted, border = c.Theme().Text, c.Theme().Border
		}
		if panel.Shortcut(0, ui.KeyTab) {
			s.tab = (s.tab + 1) % searchCategory(len(tabs))
			s.resetSelection()
		}
		if panel.Shortcut(ui.Shift, ui.KeyTab) {
			s.tab = (s.tab + searchCategory(len(tabs)) - 1) % searchCategory(len(tabs))
			s.resetSelection()
		}
		var input ui.Element
		ui.Row(c).FillWidth().Height(56).Shrink(0).AlignItems(ui.Center).Padding(0, 12, 0, 18).Gap(10).Children(func() {
			glyph(c, "search-outline-regular", 18).TextColor(muted)
			input = ui.TextInputBase(c.Key("global-query"), &s.query).Grow(1).MinWidth(0).Height(42).Padding(0).FontSize(16).AutoFocus().Label(tr("搜索内容", "Search query")).Placeholder(placeholders[s.tab]).PlaceholderColor(muted)
			if input.Changed() {
				s.resetSelection()
			}
			if s.query != "" {
				if iconButtonWithSize(c, "close-fill-regular", tr("清除关键词", "Clear query"), 15, false).Clicked() {
					s.query = ""
					s.resetSelection()
					input.Focus()
				}
			}
			if searchCloseButton(c, muted) {
				s.open = false
			}
		})
		if !s.open {
			return
		}
		ui.Box(c).Height(1).Margin(0, 16).Shrink(0).Background(border)
		items, busy, status := a.searchEntries(c)
		n := items.len()
		if n == 0 {
			empty := tr("没有匹配结果", "No matches")
			switch {
			case busy:
				empty = tr("正在搜索…", "Searching…")
			case status != "":
				empty = status
				status = ""
			case s.tab == searchBody && strings.TrimSpace(s.query) == "":
				empty = tr("输入关键词，查找聊天中的原文", "Type to search message content")
			case s.tab == searchFiles && strings.TrimSpace(s.query) == "":
				empty = tr("输入文件名或路径", "Enter a file name or path")
			case strings.TrimSpace(s.query) == "":
				empty = tr("暂无内容", "Nothing here yet")
			}
			ui.Column(c).FillWidth().Grow(1).Center().Children(func() { appText(c, empty).FontSize(14).TextColor(muted) })
		} else {
			if s.selected != "" && (s.index >= n || !items.matches(s.index, s.selected)) {
				for i := range n {
					if items.matches(i, s.selected) {
						s.index = i
						break
					}
				}
			}
			s.index = min(s.index, n-1)
			move := 0
			if input.Shortcut(0, ui.KeyUp) {
				move = -1
			}
			if input.Shortcut(0, ui.KeyDown) {
				move = 1
			}
			if move != 0 {
				s.index = (s.index + move + n) % n
				s.selected = items.at(s.index).key
				s.list.ScrollIntoView(s.index)
			}
			if input.Submitted() {
				run = items.action(a, s.index)
			}
			ui.List(c, &s.list, n, func(i int) {
				item := items.at(i)
				ui.Column(c.Key(item.key)).FillWidth().Padding(0, 6).Children(func() {
					if items.startsGroup(i, item.group) {
						appText(c, item.group).FontSize(12).FontWeight(500).TextColor(muted).Padding(10, 10, 5).SingleLine()
					}
					row := ui.ButtonBase(c.Key(item.key)).Row().FillWidth().Padding(6, 10).MinHeight(36).Gap(10).Radius(9).AlignItems(ui.Center).Label(item.title).Cursor(ui.CursorPointer)
					if i == s.index {
						row.Background(c.Theme().Text.Alpha(.085))
					} else if row.Hovered() {
						row.Background(c.Theme().Text.Alpha(.05))
					}
					row.Children(func() {
						glyph(c, item.icon, 15).TextColor(muted)
						// Preserve grayscale coverage without caching the empty space
						// between short filenames and the folder on the right.
						compact := items.lazyFile(i)
						line := ui.Column(c).Grow(1).MinWidth(0).Gap(2)
						if !compact {
							line.Cache()
						}
						line.Children(func() {
							title := ui.Text(c, item.title).FontSize(14).FixedLineHeight(22).SingleLine()
							if compact {
								title.AlignSelf(ui.Start).MaxWidthPercent(100).Cache()
							} else {
								title.FillWidth()
							}
							if i == s.index {
								title.FontWeight(500)
							}
							if item.detail != "" {
								ui.Text(c, strings.Join(strings.Fields(item.detail), " ")).FontSize(12).FixedLineHeight(18).TextColor(muted).FillWidth().SingleLine()
							}
						})
						if item.hint != "" {
							hint := appText(c, item.hint).MaxWidth(width * .32).SingleLine().FontSize(12).TextColor(muted)
							if strings.HasPrefix(item.key, "action/") {
								hint.Padding(1, 6).Radius(5).Background(c.Theme().Text.Alpha(.06))
							}
						}
					})
					if row.Clicked() {
						run = items.action(a, i)
					}
				})
			}).FillWidth().Grow(1).MinHeight(0)
		}
		if status != "" {
			appText(c, status).SingleLine().FontSize(12).TextColor(muted).Padding(4, 16)
		}
		ui.Box(c).FillWidth().Height(1).Shrink(0).Background(border)
		ui.Row(c).FillWidth().Height(46).Shrink(0).Padding(0, 8).AlignItems(ui.Center).Gap(2).Children(func() {
			for i, label := range tabs {
				tab := searchCategory(i)
				padding := float32(11)
				if width < 520 {
					padding = 6
				}
				b := ui.ButtonBase(c.Key("category-"+label)).Height(31).Padding(0, padding).Radius(9).Center().Label(label).AccessSelected(tab == s.tab).Cursor(ui.CursorPointer)
				ink := muted
				if tab == s.tab {
					fill := ui.RGBA(255, 255, 255, .76)
					if c.Theme().Dark {
						fill = ui.RGBA(255, 255, 255, .13)
					}
					ink = c.Theme().Text
					if c.Preferences().HighContrast {
						b.Background(c.Theme().Accent)
						ink = c.Theme().AccentText
					} else {
						b.Background(fill).Shadow(0, 1, 4, 0, ui.RGBA(0, 0, 0, .09))
					}
				} else if b.Hovered() {
					b.Background(c.Theme().SurfaceHover)
				}
				b.Children(func() { appText(c, label).FontSize(13).FontWeight(500).TextColor(ink).SingleLine() })
				if b.Clicked() {
					s.tab = tab
					s.resetSelection()
					input.Focus()
					c.Invalidate()
				}
			}
			ui.Spacer(c)
			if width >= 560 {
				hint := "↑ ↓   " + tr("选择", "Select") + "    ↵   " + tr("打开", "Open")
				if busy {
					hint = tr("正在搜索…", "Searching…")
				} else if s.tab == searchFiles {
					hint = a.project.Name
				}
				appText(c, hint).MaxWidth(width*.25).SingleLine().TextColor(muted).FontSize(12).Margin(0, 9)
			}
		})
	})
	if run != nil || !s.open {
		s.close()
		if run != nil {
			if a.window != nil {
				a.window.Update(run)
			} else {
				run()
			}
		}
	}
}
