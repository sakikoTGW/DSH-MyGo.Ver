package app

import (
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

// The assistant reply body follows ui-chat's AssistantMarkdown and ui-primitives'
// MarkdownText:
//
//   - AssistantMarkdown.module.css:6-19: a 14px/24px column with a 16px gap
//     between blocks, label-primary ink, and a 16px top margin before the
//     actions row.
//   - MarkdownText.module.css:5-301 and the markdown font tokens
//     (ui-theme/src/styles/gradient-shadow-text.css:65-183): 16px paragraph
//     margins, 32px/16px heading margins, heading sizes 21/19/18/14px, 18px list
//     indent with 6px item gaps, a 2px quote bar at 14px indent, a 0.5px 32px
//     rule, 0.875em inline code with an 8px radius and 5px side padding, and a
//     16px code block radius with 16px padding at 11px/19px.
//
// The theme drives MyGo's shared Markdown renderer; the numbers below are the
// same tokens expressed in the theme's em units (ems are multiples of the body
// font size, as markdown.Theme documents).
func officialStreamMarkdownTheme(theme *markdown.Theme, dark bool, textSize, codeSize float32) {
	body := textSize
	if body <= 0 {
		body = 14
	}
	em := func(px float32) float32 { return px / body }

	theme.BlockSpacing = em(16) // MarkdownText.module.css:45-47
	theme.ItemSpacing = em(6)   // :117-119
	theme.ListIndent = em(18)   // :112-115
	theme.LinkWeight = 500      // :60-66
	theme.StrongWeight = 600    // :12-14
	// Inline code is the code size plus ui-theme's one-pixel inline step, whose
	// 12px default equals MarkdownText.module.css:173-184's 0.875em of 14px.
	theme.CodeSize = (codeSize + 1) / body
	theme.CodeLineHeight = 19.0 / 11.0
	theme.QuoteBarWidth = 2 // :161-165
	theme.QuoteBar = theme.Muted
	theme.QuoteText = theme.Text
	theme.Rule = theme.CodeBlockBorder
	theme.CodeBackground = officialInlineCodeSurface(dark)
	theme.CodeBlockRadius = 16 // CodeBlock.module.css:6, radius-lg
	theme.CodeBlockPadding = em(16)
	theme.TableBorder = officialBorderL2(dark)
	// The official header row paints no fill, only a border (design: transparent
	// th); a 3% text wash keeps the row readable without a band.
	theme.TableHeader = theme.Text.Alpha(0.03)
	theme.TableMaxColumn = em(320)
	theme.TableCellPadding = [2]float32{em(16), em(10)} // :260-278

	// gradient-shadow-text.css applies the body font delta to each level.
	// Preserve that hierarchy when the user enlarges the conversation.
	headings := [6]markdown.HeadingStyle{
		{Size: em(body + 7), Weight: 700, Top: em(32), Bottom: em(16)},
		{Size: em(body + 5), Weight: 700, Top: em(32), Bottom: em(16)},
		{Size: em(body + 4), Weight: 700, Top: em(32), Bottom: em(16)},
		{Size: 1, Weight: 600, Top: em(16), Bottom: em(16)},
		{Size: 1, Weight: 600, Top: em(16), Bottom: em(16)},
		{Size: 1, Weight: 600, Top: em(16), Bottom: em(16)},
	}
	for i := range headings {
		headings[i].Color = theme.Text
	}
	theme.Headings = headings
}

// officialInlineCodeSurface is --dsw-alias-markdown-inline-code: neutral-800 in
// dark and neutral-50 in light (design-platform.css:422, :270 with :53, :49).
func officialInlineCodeSurface(dark bool) ui.Color {
	if dark {
		return ui.Hex("#292929")
	}
	return ui.Hex("#fafafa")
}
