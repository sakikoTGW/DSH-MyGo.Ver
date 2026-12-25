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
		surface := ui.RGBA(252, 252, 253, .94)
		if c.Theme().Dark {
			surface = ui.RGBA(27, 27, 29, .93)
		}
		border := c.Theme().Text.Alpha(.105)
		muted := c.Theme().TextMuted
		backdrop.Background(ui.RGBA(0, 0, 0, .23))
		panel.Label(tr("全局搜索", "Global search")).Column().Width(width).Height(height).Radius(17).Clip().Background(surface).BackdropBlur(26).Border(1, border)
		if panel.Shortcut(0, ui.KeyTab) {
			s.tab = (s.tab + 1) % searchCategory(len(tabs))
			s.resetSelection()
		}
		if panel.Shortcut(ui.Shift, ui.KeyTab) {
			s.tab = (s.tab + searchCategory(len(tabs)) - 1) % searchCategory(len(tabs))
			s.resetSelection()
		}
		var input ui.Element
		ui.Row(c).FillWidth().Height(52).Shrink(0).AlignItems(ui.Center).Padding(0, 16).Gap(12).Children(func() {
			glyph(c, "search-outline-regular", 18).TextColor(muted)
			input = ui.TextInputBase(c.Key("global-query"), &s.query).Grow(1).MinWidth(0).Height(42).Padding(0).FontSize(16).AutoFocus().Label(tr("搜索内容", "Search query")).Placeholder(placeholders[s.tab])
			if input.Changed() {
				s.resetSelection()
			}
			if s.query != "" {
				if iconButtonWithSize(c, "close-fill-regular", tr("清除关键词", "Clear query"), 15, false).Clicked() {
					s.query = ""
					s.resetSelection()
					input.Focus()
				}
			} else {
				appText(c, "Esc").FontSize(11).TextColor(muted).Padding(2, 6).Radius(5).Border(.5, border)
			}
		})
		ui.Box(c).FillWidth().Height(1).Shrink(0).Background(border)
		items, busy, status := a.searchEntries(c)
		if len(items) == 0 {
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
			if s.selected != "" {
				for i := range items {
					if items[i].key == s.selected {
						s.index = i
						break
					}
				}
			}
			s.index = min(s.index, len(items)-1)
			move := 0
			if input.Shortcut(0, ui.KeyUp) {
				move = -1
			}
			if input.Shortcut(0, ui.KeyDown) {
				move = 1
			}
			if move != 0 {
				s.index = (s.index + move + len(items)) % len(items)
				s.selected = items[s.index].key
				s.list.ScrollIntoView(s.index)
			}
			if input.Submitted() {
				run = items[s.index].run
			}
			ui.List(c, &s.list, len(items), func(i int) {
				item := items[i]
				ui.Column(c.Key(item.key)).FillWidth().Padding(0, 6).Children(func() {
					if i == 0 || items[i-1].group != item.group {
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
						ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
							title := appText(c, item.title).FontSize(14).FixedLineHeight(22).FillWidth().SingleLine()
							if i == s.index {
								title.FontWeight(500)
							}
							if item.detail != "" {
								appText(c, strings.Join(strings.Fields(item.detail), " ")).FontSize(12).FixedLineHeight(18).TextColor(muted).FillWidth().SingleLine()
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
						run = item.run
					}
				})
			}).FillWidth().Grow(1).MinHeight(0)
		}
		if status != "" {
			appText(c, status).SingleLine().FontSize(12).TextColor(muted).Padding(4, 16)
		}
		ui.Box(c).FillWidth().Height(1).Shrink(0).Background(border)
		ui.Row(c).FillWidth().Height(43).Shrink(0).Padding(0, 7).AlignItems(ui.Center).Gap(2).Children(func() {
			for i, label := range tabs {
				tab := searchCategory(i)
				padding := float32(11)
				if width < 520 {
					padding = 6
				}
				b := ui.ButtonBase(c.Key("category-"+label)).Height(31).Padding(0, padding).Radius(9).Center().Label(label).Cursor(ui.CursorPointer)
				ink := muted
				if tab == s.tab {
					b.Background(c.Theme().Text.Alpha(.09))
					ink = c.Theme().Text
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
