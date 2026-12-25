package app

import (
	"encoding/json"
	"strings"

	"github.com/egoist/mygo/ui"
)

// officeToolFile returns the input, never a generated output path. Official:
// .research/official-022/dsh-client-ui-tool/src/client/tool/toolviews/
// office-row.tsx:1-2,31-35,48-49. The readable reference does not establish the
// input argument key; these aliases are deliberately a compatibility boundary.
func officeToolFile(tool *toolRecord) string {
	if tool == nil {
		return ""
	}
	var args map[string]json.RawMessage
	if json.Unmarshal(tool.Args, &args) != nil {
		return ""
	}
	for _, key := range []string{"file_path", "path", "input", "file"} {
		var path string
		if json.Unmarshal(args[key], &path) == nil {
			if path = strings.TrimSpace(path); path != "" {
				return path
			}
		}
	}
	return ""
}

// officeToolText follows office-row.tsx:27-30: join only text blocks, ignoring
// image/attachment blocks. Accept the message.content envelope requested by the
// adapter, the content array currently persisted by the Go projection, and a
// legacy plain-text result. Detail is not a substitute for missing text blocks.
func officeToolText(tool *toolRecord) string {
	if tool == nil || len(tool.Result) == 0 {
		return ""
	}
	var text string
	if json.Unmarshal(tool.Result, &text) == nil {
		return text
	}
	if !json.Valid(tool.Result) {
		return string(tool.Result)
	}
	if blocks, ok := toolResultContent(tool.Result); ok {
		return toolResultText(blocks)
	}
	var message struct {
		Content []contentBlock `json:"content"`
	}
	if json.Unmarshal(tool.Result, &message) != nil {
		return ""
	}
	return toolResultText(message.Content)
}

// officeToolSummary is the collapsed input-file summary (office-row.tsx:31,
// :43,48-49). Missing input arguments keep the call's recorded generic summary.
func officeToolSummary(tool *toolRecord) string {
	if path := officeToolFile(tool); path != "" {
		return path
	}
	if tool != nil {
		return tool.Summary
	}
	return ""
}

// officeToolDetails renders the Office text output with input-file navigation.
// Official office-row.tsx:27-30,41-49 owns the browse icon, filtered output and
// open-input action. Returning false leaves an image-only/missing result to the
// caller's generic fallback; no JSON arguments or image blocks enter this card.
func (a *desktop) officeToolDetails(c *ui.Context, tool *toolRecord) bool {
	text := officeToolText(tool)
	if strings.TrimSpace(text) == "" {
		return false
	}
	dark := c.Theme().Dark
	fonts := a.chatFonts()
	card := ui.Column(c).FillWidth().Margin(4, 0, 4, 4).Clip().
		Border(0.5, officialBorderL1(dark)).Radius(toolCardRadius).
		Background(officialCodeBlockSurface(dark)).TextColor(toolCardSecondary(dark))
	card.Children(func() {
		ui.Row(c).FillWidth().Padding(10, 14).Gap(8).AlignItems(ui.Center).Children(func() {
			glyph(c, "browse-outline-regular", 14).TextColor(toolCardSecondary(dark)).Shrink(0)
			appText(c, shortToolName(tool.Name)).FontSize(12).FixedLineHeight(18).
				TextColor(c.Theme().Text).Grow(1).MinWidth(0)
			a.shelfToolAction(c, tool, a.shelfToolMasked(card, text))
		})
		if path := officeToolFile(tool); path != "" {
			resolved := a.resolveToolPath(path)
			button := ui.ButtonBase(c).FillWidth().Padding(0, 14, 10, 14).
				Label(path).Tooltip(resolved).Cursor(ui.CursorPointer)
			button.Children(func() {
				appText(c, a.displayToolPath(path)).Font(fonts.codeFamily).FontSize(fonts.codeSize).
					FixedLineHeight(toolCardCodeLine(fonts.codeSize)).TextColor(toolCardLink(dark)).
					Underline().Wrap().Grow(1).MinWidth(0)
			})
			if button.Clicked() {
				a.openConversationFile(c, resolved)
			}
			if a.stateDir != "" && resolved != "" {
				a.mountFileActionMenu(c, button, fileActionSource{Path: resolved})
			}
		}
		ui.Box(c).FillWidth().Height(0.5).Shrink(0).Background(officialBorderL2(dark))
		ui.Scroll(c).FillWidth().MaxHeight(toolTerminalMaxBody).Children(func() {
			ui.Column(c).FillWidth().Padding(10, 14).Children(func() {
				output := appText(c, text).Font(fonts.codeFamily).FontSize(fonts.codeSize).
					FixedLineHeight(toolCardCodeLine(fonts.codeSize)).TextColor(c.Theme().Text).
					Selectable().Wrap().FillWidth()
				a.shelfToolParagraph(c, output, tool, text)
			})
		})
	})
	return true
}
