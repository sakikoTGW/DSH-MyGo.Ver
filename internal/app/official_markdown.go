package app

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

// Keep MyGo's native header, copy action and highlighted/selectable body, but
// separate the official fence size from inline code's one-pixel increment.
func (a *desktop) markdownCodeBlock(c *ui.Context, block *markdown.CodeBlockView) {
	a.messageCodeBlock(c, block, transcriptMessage{})
}

func (a *desktop) messageCodeBlock(c *ui.Context, block *markdown.CodeBlockView, message transcriptMessage) {
	// ui-action-cards hides its own fenced payload: the card above is the only
	// rendering (ui-action-cards/src/client/Card.tsx:88-90, mount.ts:54-56).
	// render.tsx:461 lowercases the fence language before dispatching to its
	// renderer, so ActionCard hiding is case-insensitive too.
	if strings.EqualFold(block.Language, "action-card") {
		return
	}
	theme := a.markdownOptions.Theme
	em := func(size float32) float32 { return size * theme.FontSize }
	label := "Code"
	if block.Language != "" {
		label += ", " + block.Language
	}
	ui.Column(c).Direction(ui.LeftToRight).Background(theme.CodeBlockBackground).
		Border(1, theme.CodeBlockBorder).Radius(theme.CodeBlockRadius).AlignSelf(ui.Stretch).
		Clip().Role(ui.RoleGroup).Label(label).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Padding(em(.35), em(.4), 0, em(theme.CodeBlockPadding)).Children(func() {
			ui.Text(c, block.Language).FontSize(em(.8)).TextColor(theme.Muted).Unselectable()
			ui.Spacer(c)
			if message.Role != "" && a.stateDir != "" {
				a.shelfCodeAction(c, message, block.Language, block.Code())
			}
			block.CopyButton(c)
		})
		block.Body(c).FontSize(a.chatFonts().codeSize)
	})
}
