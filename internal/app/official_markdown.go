package app

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

// Keep MyGo's native header layout and highlighted/selectable body, but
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
		header := ui.Row(c).AlignItems(ui.Center).Padding(em(.35), em(.4), 0, em(theme.CodeBlockPadding))
		header.Children(func() {
			appText(c, block.Language).FontSize(em(.8)).TextColor(theme.Muted).Unselectable()
			ui.Spacer(c)
			text := block.Code
			if message.Role != "" && a.shelfEnabled() {
				code := chatShelfCode(header, message.Text, block)
				a.shelfCodeAction(c, message, block.Language, code)
				text = func() string { return code }
			}
			key := a.sessionID + ":" + message.ID + ":" + strconv.Itoa(block.Index)
			button := ui.ButtonBase(c).KeepFocus().Padding(em(.2), em(.45)).Radius(5).Gap(em(.3)).Disabled(block.Open)
			if button.Hovered() && !block.Open {
				button.Background(theme.Text.Alpha(.08))
			}
			label, copied, failed := chatCopyControl(c, button, key, text,
				localizedText(c, "复制代码", "Copy code"), localizedText(c, "已复制", "Copied"))
			button.Children(func() {
				icon, ink := "copy-outline-regular", theme.Muted
				switch {
				case copied:
					icon, ink = "check-outline-regular", c.Theme().Success
				case failed:
					icon, ink = "warning-outline-regular", c.Theme().Warning
					label = localizedText(c, "重试", "Retry")
				default:
					label = officialText(c, "复制")
				}
				glyph(c, icon, em(.95)).TextColor(ink)
				appText(c, label).FontSize(em(.8)).TextColor(ink)
			})
		})
		body := block.Body(c).FontSize(a.chatFonts().codeSize)
		// A code block has its own opaque background. Keep smoothing on
		// the text layer, bounded to small samples, even inside a reply.
		if b := body.Bounds(); b.W > 0 && b.H > 0 && b.H <= 240 && b.W*b.H <= 128*1024 {
			body.Cache()
		}
	})
}

// Pocket needs a drag payload before a click. Code joins all the parsed
// lines, so keep the result on the mounted header while its source is stable.
func chatShelfCode(header ui.Element, source string, block *markdown.CodeBlockView) string {
	if block.Open || source == "" {
		return block.Code()
	}
	type cachedCode struct {
		source, code string
		index        int
	}
	cache := ui.Local(header, "shelf-code", func() cachedCode { return cachedCode{} })
	if cache.source != source || cache.index != block.Index {
		*cache = cachedCode{source: source, code: block.Code(), index: block.Index}
	}
	return cache.code
}
