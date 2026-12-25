package mygoui

import (
	"strings"

	"dsh-mygo/internal/plugins/shared/slots"
	"github.com/egoist/mygo/ui"
)

type CommandPalette struct {
	Open      *bool
	Query     *string
	Highlight *int
	List      *ui.ListState
	Commands  func() []slots.Command
	Commit    func(func())
	Surface   ui.Color
	Selected  ui.Color
	MetaSize  float32
	// Translate localizes the palette's own chrome. Nil keeps the source copy.
	Translate func(string) string
}

func RenderCommandPalette(c *ui.Context, palette CommandPalette) {
	text := func(value string) string {
		if palette.Translate == nil {
			return value
		}
		return palette.Translate(value)
	}
	caption := func(value string) ui.Element {
		return ui.Text(c, text(value)).Cache().FontSize(palette.MetaSize).TextColor(c.Theme().TextMuted)
	}
	ui.DialogBase(c, palette.Open, func(backdrop, panel ui.Element) {
		if panel.OverlayShortcut(ui.Cmd, ui.KeyW) && !c.ShortcutRepeated() {
			*palette.Open = false
		}
		backdrop.Background(ui.RGBA(0, 0, 0, 110.0/255.0))
		panel.Label(text("命令面板")).Column().Width(540).Gap(6).Radius(16).Padding(12).Background(palette.Surface).Border(0.5, c.Theme().Border)
		input := ui.TextInput(c, palette.Query).AutoFocus().FillWidth().Height(38).Label(text("查找命令")).Placeholder(text("查找命令、项目或会话"))
		if input.Changed() {
			*palette.Highlight = 0
		}
		items := palette.Commands()
		if len(items) == 0 {
			caption("没有匹配项").Padding(12)
			return
		}
		*palette.Highlight = max(0, min(*palette.Highlight, len(items)-1))
		if input.Shortcut(0, ui.KeyUp) {
			*palette.Highlight = max(0, *palette.Highlight-1)
			palette.List.ScrollIntoView(*palette.Highlight)
		}
		if input.Shortcut(0, ui.KeyDown) {
			*palette.Highlight = min(len(items)-1, *palette.Highlight+1)
			palette.List.ScrollIntoView(*palette.Highlight)
		}
		run := func(action slots.Command) {
			commit := func() {
				*palette.Open = false
				action.Run()
			}
			if palette.Commit != nil {
				palette.Commit(commit)
			} else {
				commit()
			}
		}
		if input.Submitted() {
			run(items[*palette.Highlight])
			return
		}
		ui.List(c, palette.List, len(items), func(i int) {
			item := items[i]
			background := ui.Transparent
			if i == *palette.Highlight {
				background = palette.Selected
			}
			row := ui.ButtonBase(c.Key(item.ID)).Key(item.ID).Row().Height(36).FillWidth().Padding(0, 10).Gap(8).Radius(8).Background(background).AlignItems(ui.Center).Label(item.Label).Cursor(ui.CursorPointer)
			if row.Hovered() {
				row.Background(c.Theme().SurfaceHover)
			}
			row.Children(func() {
				ui.Text(c, item.Label).Cache().SingleLine().Grow(1).MinWidth(0)
				caption(item.Shortcut).SingleLine()
			})
			if row.Clicked() {
				run(item)
			}
		}).Height(float32(min(7, len(items)) * 36)).FillWidth()
	})
}

func MatchCommands(commands []slots.Command, query string) []slots.Command {
	query = strings.ToLower(strings.TrimSpace(query))
	if query == "" {
		return commands
	}
	matched := make([]slots.Command, 0, len(commands))
	for _, command := range commands {
		match := strings.Contains(strings.ToLower(command.Label), query) || strings.Contains(strings.ToLower(command.Shortcut), query)
		if !match {
			for _, keyword := range command.Keywords {
				if strings.Contains(strings.ToLower(keyword), query) {
					match = true
					break
				}
			}
		}
		if match {
			matched = append(matched, command)
		}
	}
	return matched
}
