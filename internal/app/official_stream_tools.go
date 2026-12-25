package app

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
)

// Tool details follow ui-tool's ToolDetails card and the dedicated tool views
// this build can derive from its recorded call/result: the terminal and diff
// bodies here, and the read/search/web cards in official_read_block.go,
// official_search_block.go and official_web_block.go.
//
//   - ToolDetails.module.css:1-9: margin 4px 0 4px 4px, a 0.5px l1 stroke, a
//     16px radius, and the markdown code-block surface (neutral-bluish-900 in
//     dark). Items are 10px/14px with a 0.5px l2 divider between them.
//   - TerminalBlock.module.css:1-207: the command banner is 9px/14px padding
//     with an 11px/22px code font, a 30px gutter holding the run-state dot, an
//     l2 hairline before the body, and output padding 12px/14px at 11px/22px.
//   - DiffBlock.module.css:29-82 / ToolDetails: a diff row names the path at
//     500 weight in the secondary tone; the +N/−N pair uses the success and
//     error tones.
const (
	toolCardRadius      = float32(16)
	toolCardPad         = float32(10)
	toolTerminalLine    = float32(22)
	toolTerminalGutter  = float32(30)
	toolTerminalMaxBody = float32(320)
)

// toolExitCode reads the shell exit code the Host records in the run's detail
// (`exit code: 3`); ok is false when the run recorded none (ExitCodeBadge.tsx).
func toolExitCode(tool *toolRecord) (int, bool) {
	if tool == nil || !isTerminalTool(tool.Name) {
		return 0, false
	}
	const marker = "exit code: "
	at := strings.LastIndex(tool.Detail, marker)
	if at < 0 {
		return 0, false
	}
	rest := strings.TrimSpace(tool.Detail[at+len(marker):])
	if cut := strings.IndexAny(rest, "\r\n "); cut >= 0 {
		rest = rest[:cut]
	}
	code, err := strconv.Atoi(rest)
	if err != nil {
		return 0, false
	}
	return code, true
}

// toolDetailsView is the expanded ToolDetails card. The dedicated tool cards
// keep the official precedence — terminal, diff, read/image, search, web
// (ui-tool/src/client/tool/components/ToolRow.tsx:216) — and every call whose
// recorded fields cannot fill its card keeps the generic body.
func (a *desktop) toolDetailsView(c *ui.Context, tool *toolRecord, attachments []attachmentRecord, running bool) {
	switch shortToolName(tool.Name) {
	case "read":
		if a.readToolDetails(c, tool) {
			return
		}
	case "read_image":
		if a.readImageToolDetails(c, tool, attachments) {
			return
		}
	case "grep", "glob":
		if a.searchToolDetails(c, tool) {
			return
		}
	case "web_search", "web_fetch":
		if a.webToolDetails(c, tool) {
			return
		}
	case "ask_user_question":
		if a.askedQuestionDetails(c, tool) {
			return
		}
	case "office_render", "office_convert", "office_recalculate":
		if a.officeToolDetails(c, tool) {
			return
		}
	case "todo_write":
		if a.todoToolDetails(c, tool, a.transcript.todoBaseline(tool.CallID)) {
			return
		}
	}
	dark := c.Theme().Dark
	card := ui.Column(c).FillWidth().Margin(4, 0, 4, 4).Clip().
		Border(0.5, officialBorderL1(dark)).Radius(toolCardRadius).
		Background(officialCodeBlockSurface(dark)).TextColor(labelSecondary)
	card.Children(func() {
		var output shelfToolText
		switch {
		case isTerminalTool(tool.Name):
			output = a.terminalToolBody(c, tool)
		case len(tool.Diffs) > 0:
			output = a.diffToolBody(c, tool)
		default:
			output = a.genericToolBody(c, tool)
		}
		for _, att := range attachments {
			a.attachmentView(c, att)
		}
		a.toolDetailsToolbar(c, tool, running, output)
	})
}

// isTerminalTool reports the built-in shell tools (ui-tool registers these
// names to the terminal card, ui-tool/src/client/apply.ts).
func isTerminalTool(name string) bool {
	switch shortToolName(name) {
	case "pwsh", "bash", "exec", "exec_command":
		return true
	}
	return false
}

// toolCommand extracts the command line(s) a shell call ran.
func toolCommand(tool *toolRecord) string {
	var args struct {
		Command string `json:"command"`
	}
	if json.Unmarshal(tool.Args, &args) == nil {
		return args.Command
	}
	return ""
}

// terminalToolBody is the TerminalBlock card: a command banner with the
// lifecycle dot, an l2 hairline, then the recorded output.
func (a *desktop) terminalToolBody(c *ui.Context, tool *toolRecord) (output shelfToolText) {
	dark := c.Theme().Dark
	fonts := a.chatFonts()
	command := strings.TrimSpace(toolCommand(tool))
	if command == "" {
		command = tool.Summary
	}
	if command != "" {
		ui.Row(c).FillWidth().Padding(9, 14).Gap(8).AlignItems(ui.Center).Children(func() {
			dot := c.Theme().Success
			switch tool.Status {
			case "error":
				dot = c.Theme().Danger
			case "running", "preparing", "pending":
				dot = labelCaption
			}
			ui.Box(c).Size(10, 10).Shrink(0).Radius(5).Background(dot)
			appText(c, command).Font(fonts.codeFamily).FontSize(a.chatFonts().codeSize).
				FixedLineHeight(toolTerminalLine).TextColor(c.Theme().Text).Selectable().Grow(1).MinWidth(0)
			// ExitCodeBadge.tsx:10-17: the recorded code, the failure signal, or
			// nothing when the run recorded none.
			if code, ok := toolExitCode(tool); ok {
				color := c.Theme().TextMuted
				if code != 0 {
					color = c.Theme().Danger
				}
				appText(c, fmt.Sprintf("exit %d", code)).FontSize(11).FixedLineHeight(toolTerminalLine).
					TextColor(color).Shrink(0)
			}
		})
	}
	if tool.Detail != "" {
		ui.Box(c).FillWidth().Height(0.5).Shrink(0).Background(officialBorderL2(dark))
		ui.Scroll(c).FillWidth().MaxHeight(toolTerminalMaxBody).Children(func() {
			ui.Column(c).FillWidth().Padding(12, 14).Children(func() {
				const maxLines = 400
				detail := appText(c, tool.Detail).Font(fonts.codeFamily).FontSize(fonts.codeSize).
					FixedLineHeight(toolTerminalLine).TextColor(c.Theme().Text).Selectable().
					FillWidth().MaxLines(maxLines)
				a.shelfToolParagraph(c, detail, tool, tool.Detail)
				output = a.shelfToolPreview(c, detail, tool.Detail, fonts, maxLines)
			})
		})
	}
	if command == "" && tool.Detail == "" {
		ui.Row(c).Padding(12, 14).Children(func() {
			small(c, officialText(c, "无输出")).FontSize(12)
		})
	}
	return output
}

// diffToolBody is the file-mutation card: one row per changed path with the
// recorded line counts; a row opens the full unified diff in the preview.
func (a *desktop) diffToolBody(c *ui.Context, tool *toolRecord) (output shelfToolText) {
	dark := c.Theme().Dark
	ui.Row(c).FillWidth().Padding(10, 14).Gap(6).AlignItems(ui.Center).Children(func() {
		appText(c, officialStreamText(c, "改动文件", "Changed files")).FontSize(12).FixedLineHeight(18).
			TextColor(c.Theme().TextMuted).Grow(1).MinWidth(0)
	})
	// The recorded result text stays visible above the file rows: a successful
	// mutation's ToolRow still carries its flattened output, and dropping it
	// hides the only human-readable confirmation of the call
	// (ToolRow.tsx:332-357 keeps output next to the diff body; the caption slot
	// is ToolDetails.module.css:35-39).
	if detail := strings.TrimSpace(tool.Detail); detail != "" {
		ui.Row(c).FillWidth().Padding(0, 14, 8, 14).Children(func() {
			body := appText(c, detail).FontSize(12).FixedLineHeight(18).TextColor(labelSecondary).
				Selectable().Grow(1).MinWidth(0)
			a.shelfToolParagraph(c, body, tool, detail)
			output = a.shelfToolMasked(body, detail)
		})
	}
	ui.Box(c).FillWidth().Height(0.5).Shrink(0).Background(officialBorderL2(dark))
	for i := range tool.Diffs {
		diff := tool.Diffs[i]
		row := ui.ButtonBase(c).Row().FillWidth().Padding(10, 14).Gap(10).AlignItems(ui.Center).
			Label(officialStreamText(c, "查看改动 · ", "View diff · ") + a.displayToolPath(diff.Path)).
			Cursor(ui.CursorPointer)
		if row.Hovered() {
			row.Background(c.Theme().SurfaceHover)
		}
		row.Children(func() {
			appText(c, a.displayToolPath(diff.Path)).FontSize(12).FixedLineHeight(18).
				TextColor(labelSecondary).SingleLine().Grow(1).MinWidth(0)
			added, removed := tool.Added, tool.Removed
			if len(tool.Diffs) > 1 {
				oldText := ""
				if diff.OldText != nil {
					oldText = *diff.OldText
				}
				added, removed = lineChanges(oldText, diff.NewText)
			}
			a.changedCounts(c, added, removed, 11, 18)
			appText(c, officialStreamText(c, "查看改动", "View diff")).FontSize(11).FixedLineHeight(18).
				TextColor(c.Theme().TextMuted).Shrink(0).Margin(8, 0, 0, 0)
		})
		if i < len(tool.Diffs)-1 {
			ui.Box(c).FillWidth().Height(0.5).Shrink(0).Background(officialBorderL2(dark))
		}
		if row.Clicked() {
			a.showDiff(diff, i)
		}
	}
	return output
}

// genericToolBody is the recorded-field form: a small caption and the JSON
// arguments/output in the code family, bounded so one call cannot take over the
// flow.
func (a *desktop) genericToolBody(c *ui.Context, tool *toolRecord) (output shelfToolText) {
	fonts := a.chatFonts()
	if len(tool.Args) > 0 {
		ui.Column(c).FillWidth().Padding(10, 14).Gap(6).Children(func() {
			small(c, officialText(c, "参数")).FontSize(12)
			appText(c, prettyJSON(tool.Args)).Font(fonts.codeFamily).FontSize(fonts.codeSize).
				Selectable().FillWidth().MaxLines(12)
		})
	}
	if tool.Detail != "" {
		ui.Box(c).FillWidth().Height(0.5).Shrink(0).Background(officialBorderL2(c.Theme().Dark))
		outputColor := labelSecondary
		if tool.Status == "error" {
			// ToolRow.module.css:243-313 paints a failed call's output in the
			// error tone.
			outputColor = c.Theme().Danger
		}
		ui.Column(c).FillWidth().Padding(10, 14).Gap(6).Children(func() {
			small(c, officialText(c, "输出")).FontSize(12)
			const maxLines = 16
			detail := appText(c, tool.Detail).Font(fonts.codeFamily).FontSize(fonts.codeSize).
				TextColor(outputColor).LineHeight(1.45).Selectable().FillWidth().MaxLines(maxLines)
			a.shelfToolParagraph(c, detail, tool, tool.Detail)
			output = a.shelfToolPreview(c, detail, tool.Detail, fonts, maxLines)
		})
	}
	return output
}

// toolDetailsToolbar keeps the "open the whole value" affordances below the
// card's content.
func (a *desktop) toolDetailsToolbar(c *ui.Context, tool *toolRecord, running bool, output shelfToolText) {
	if tool.Detail == "" && len(tool.Diffs) == 0 && !running {
		ui.Row(c).Padding(0, 14, 12, 14).Children(func() {
			small(c, officialText(c, "工具已完成")).FontSize(12)
		})
		return
	}
	ui.Row(c).Padding(0, 14, 12, 14).Gap(12).Children(func() {
		if len(tool.Args) > 0 && ui.Button(c, officialText(c, "查看完整参数")).Height(26).FontSize(12).Clicked() {
			a.previewTitle = tool.Name + " · 参数"
			a.previewText = prettyJSON(tool.Args)
			a.previewDiff = nil
			a.previewOpen = true
		}
		if tool.Detail != "" && ui.Button(c, officialText(c, "查看完整输出")).Height(26).FontSize(12).Clicked() {
			a.previewTitle = tool.Name + " · 输出"
			a.previewText = tool.Detail
			a.previewDiff = nil
			a.previewOpen = true
		}
		if !running {
			a.shelfToolAction(c, tool, output)
		}
	})
}
