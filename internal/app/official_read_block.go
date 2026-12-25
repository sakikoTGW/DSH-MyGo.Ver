package app

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

// 官方：packages/client/ui-primitives/src/ReadBlock.tsx:69-150 与
// ReadBlock.module.css:1-45。渲染位是 ui-tool/src/client/tool/components/
// ToolRow.tsx:359-360（maxLines=CHAT_READ_MAX_LINES，read-card-model.ts:17 取 8），
// 头部是共用 CodeToolbar（CodeToolbar.tsx:38-61、CodeCard.module.css:10-85），
// 数据来自 read.ts:125-134 的 presentationMeta 与 read.ts:174-193 的 presentResult
// 文本信封。
const (
	readCardRadius          = float32(16)
	readCardHeaderPadTop    = float32(10)
	readCardHeaderPadRight  = float32(18)
	readCardHeaderPadBottom = float32(8)
	readCardHeaderPadLeft   = float32(22)
	readCardHeaderSize      = float32(11)
	readCardHeaderLine      = float32(18)
	readCardBodyPadTop      = float32(6)
	readCardBodyPadRight    = float32(22)
	readCardBodyPadBottom   = float32(20)
	readCardBodyPadLeft     = float32(22)
	readCardGutterGap       = float32(12)
	readCardGutterMinDigits = 3
	readCardActionSize      = float32(24)
	readCardActionGap       = float32(4)
	readCardActionRadius    = float32(8)
	readCardActionGlyph     = float32(14)
	// readCardMaxLines is CHAT_READ_MAX_LINES: the chat row's resident read body
	// halves the primitive's own 16-line default (read-card-model.ts:7-17).
	readCardMaxLines = 8
)

// toolCardSecondary is --dsw-alias-label-secondary: neutral-bluish-700
// #61666b in light and neutral-bluish-300 #cfd3d6 in dark
// (design-platform.css:260, :412 with :67, :63).
func toolCardSecondary(dark bool) ui.Color {
	if dark {
		return labelSecondary
	}
	return ui.Hex("#61666b")
}

// toolCardTertiary is --dsw-alias-label-tertiary: neutral-bluish-600 #81858c
// in light and neutral-bluish-400 #adb2b8 in dark (design-platform.css:262, :414
// with :67, :63).
func toolCardTertiary(dark bool) ui.Color {
	if dark {
		return ui.Hex("#adb2b8")
	}
	return ui.Hex("#81858c")
}

// toolCardLink is --dsw-alias-link: deepseek-500 #4176e6 in light and
// deepseek-400 #7aaaff in dark (design-platform.css:264, :416 with :28, :114).
func toolCardLink(dark bool) ui.Color {
	if dark {
		return ui.Hex("#7aaaff")
	}
	return ui.Hex("#4176e6")
}

// toolCardHover is --dsw-alias-interactive-bg-hover: rgba(38,49,72,.06) in
// light and rgba(255,255,255,.08) in dark (design-platform.css:242, :394).
func toolCardHover(dark bool) ui.Color {
	if dark {
		return ui.RGBA(255, 255, 255, 0.08)
	}
	return ui.RGBA(38, 49, 72, 0.06)
}

// toolCardCodeLine is --dsw-font-markdown-code-block's line height:
// calc(19px + delta), the code-size setting's delta from its 11px base
// (gradient-shadow-text.css:170).
func toolCardCodeLine(codeSize float32) float32 {
	return codeSize * 19 / 11
}

// toolCardFormat fills an official locale template's {name} placeholders.
func toolCardFormat(template string, values map[string]any) string {
	for name, value := range values {
		template = strings.ReplaceAll(template, "{"+name+"}", toolCardNumberText(value))
	}
	return template
}

// toolCardNumberText is fmt.Sprint without pulling fmt in for one conversion;
// every placeholder value this file formats is an int, an int64 or a string.
func toolCardNumberText(value any) string {
	switch v := value.(type) {
	case int:
		return strconv.Itoa(v)
	case int64:
		return strconv.FormatInt(v, 10)
	case string:
		return v
	}
	return ""
}

// toolCardCollapse is the shared `collapse` copy, owned by the common locale
// namespace (locale/src/locales/zh.ts:31, en.ts:33).
func toolCardCollapse(c *ui.Context) string {
	return officialTextFrom(c, "@deepseek-ai/dsh-client-locale", "收起")
}

// toolCardCopyIconButton is CodeToolbar's clipboard action: a 24x24 icon
// button with a 14px glyph, an 8px corner and the hover wash from
// CodeCard.module.css:56-79. The label goes from `copy` to `copied` for one
// second (CodeToolbar.tsx:38-58, use-clipboard-copy.ts:18-43).
func (a *desktop) toolCardCopyIconButton(c *ui.Context, text string) {
	dark := c.Theme().Dark
	button := ui.ButtonBase(c).Size(readCardActionSize, readCardActionSize).Center().Shrink(0).
		Radius(readCardActionRadius).Cursor(ui.CursorPointer).
		Label(officialText(c, "复制")).Tooltip(officialText(c, "复制"))
	flash := ui.Local(button, "copy-flash", func() copyFlash { return copyFlash{} })
	copied := flash != nil && time.Now().Before(flash.until)
	label := officialText(c, "复制")
	if copied {
		label = officialText(c, "复制成功")
		button.Label(label).Tooltip(label)
	}
	if button.Hovered() {
		button.Background(toolCardHover(dark))
	}
	button.Children(func() {
		icon := "copy"
		if copied {
			icon = "check"
		}
		glyph(c, icon, readCardActionGlyph).TextColor(toolCardSecondary(dark))
	})
	if button.Clicked() && !copied && flash != nil {
		c.WriteClipboardThen(text, func(err error) {
			if err == nil {
				flash.until = time.Now().Add(copyFeedbackDuration)
			}
		})
		a.repaintAfter(copyFeedbackDuration)
	}
}

// toolCardCopyTextButton is SearchBlock's copy control: plain 13px copy in the
// header that reads `copy`, then `copied` for one second
// (SearchBlock.tsx:243-252, SearchBlock.module.css:32-41).
func (a *desktop) toolCardCopyTextButton(c *ui.Context, text string) {
	dark := c.Theme().Dark
	label := officialText(c, "复制")
	button := ui.ButtonBase(c).Shrink(0).Padding(0).Cursor(ui.CursorPointer).Label(label)
	flash := ui.Local(button, "copy-flash", func() copyFlash { return copyFlash{} })
	copied := flash != nil && time.Now().Before(flash.until)
	if copied {
		label = officialText(c, "复制成功")
		button.Label(label)
	}
	button.Children(func() {
		appText(c, label).FontSize(13).FixedLineHeight(20).TextColor(toolCardSecondary(dark))
	})
	if button.Clicked() && !copied && flash != nil {
		c.WriteClipboardThen(text, func(err error) {
			if err == nil {
				flash.until = time.Now().Add(copyFeedbackDuration)
			}
		})
		a.repaintAfter(copyFeedbackDuration)
	}
}

// toolResultContent decodes a recorded tool/result message's content blocks.
// The projection stores `message.content`, the same array the official client
// narrows in read-card-model.ts:109-111, search-card-model.ts:69-75 and
// image-card-model.ts:111-148.
func toolResultContent(raw json.RawMessage) ([]contentBlock, bool) {
	if len(raw) == 0 {
		return nil, false
	}
	var blocks []contentBlock
	if json.Unmarshal(raw, &blocks) != nil {
		return nil, false
	}
	return blocks, true
}

// toolResultText is ui-tool's flattenContent: the text blocks joined by
// newlines, used by the capped search's recovery footer
// (search-card-model.ts:69-75).
func toolResultText(blocks []contentBlock) string {
	parts := make([]string, 0, len(blocks))
	for _, block := range blocks {
		if block.Type == "text" {
			parts = append(parts, block.Text)
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, "\n")
}

// readCardLine is ReadBlockLine (ReadBlock.tsx:23-29): the file's own 1-based
// line number and the line text.
type readCardLine struct {
	Number int    `json:"number"`
	Text   string `json:"text"`
}

// readCardModel is ReadCardModel (read-card-model.ts:24) after validation.
type readCardModel struct {
	Path       string
	Offset     int
	Lines      []readCardLine
	TotalLines int
	Lang       string
	tool       *toolRecord
}

// readCardFileEnvelope is the model-facing read envelope presentResult matches
// before it emits a read card (read.ts:182, read-card-model.ts:111).
var readCardFileEnvelope = regexp.MustCompile(`(?s)^<path>[^\n]*</path>\n<type>file</type>\n<content>\n.*\n</content>$`)

// readCardModelOf derives a settled root `read` card after validating its
// arguments (read-card-model.ts:39-47), persisted metadata (:49-72) and the
// read envelope (:109-111). Anything else declines to the generic card.
func readCardModelOf(tool *toolRecord) (readCardModel, bool) {
	if shortToolName(tool.Name) != "read" || tool.ParentCallID != "" || tool.Status != "done" || len(tool.Meta) == 0 {
		return readCardModel{}, false
	}
	var args struct {
		FilePath *string  `json:"file_path"`
		Offset   *float64 `json:"offset"`
		Limit    *float64 `json:"limit"`
	}
	if json.Unmarshal(tool.Args, &args) != nil || args.FilePath == nil || strings.TrimSpace(*args.FilePath) == "" {
		return readCardModel{}, false
	}
	if args.Offset != nil && !readCardPositiveInteger(*args.Offset) {
		return readCardModel{}, false
	}
	if args.Limit != nil && !readCardPositiveInteger(*args.Limit) {
		return readCardModel{}, false
	}
	var meta struct {
		Path       *string         `json:"path"`
		Offset     *float64        `json:"offset"`
		Lines      *[]readCardLine `json:"lines"`
		TotalLines *float64        `json:"totalLines"`
		Lang       *string         `json:"lang"`
	}
	if json.Unmarshal(tool.Meta, &meta) != nil || meta.Path == nil || *meta.Path == "" {
		return readCardModel{}, false
	}
	if meta.Offset == nil || !readCardPositiveInteger(*meta.Offset) {
		return readCardModel{}, false
	}
	if meta.TotalLines == nil || !readCardInteger(*meta.TotalLines) || *meta.TotalLines < 0 || meta.Lines == nil {
		return readCardModel{}, false
	}
	totalLines := int(*meta.TotalLines)
	lines := make([]readCardLine, 0, len(*meta.Lines))
	previous := int(*meta.Offset) - 1
	for _, line := range *meta.Lines {
		if line.Number < 1 || line.Number <= previous || line.Number > totalLines {
			return readCardModel{}, false
		}
		previous = line.Number
		lines = append(lines, line)
	}
	blocks, ok := toolResultContent(tool.Result)
	if !ok || len(blocks) != 1 || blocks[0].Type != "text" || !readCardFileEnvelope.MatchString(blocks[0].Text) {
		return readCardModel{}, false
	}
	model := readCardModel{
		Path:       *meta.Path,
		Offset:     int(*meta.Offset),
		Lines:      lines,
		TotalLines: totalLines,
	}
	if meta.Lang != nil {
		model.Lang = *meta.Lang
	}
	return model, true
}

func readCardInteger(value float64) bool {
	return value == float64(int64(value))
}

func readCardPositiveInteger(value float64) bool {
	return readCardInteger(value) && value >= 1
}

// readCardLanguages are the language ids and aliases the official highlighter
// resolves (ui-primitives/src/markdown/highlight.ts:199-311). CodeToolbar shows
// the hint itself only for these and the `codeBlock.title` copy otherwise
// (CodeToolbar.tsx:44, highlight.ts:327-329); the read tool persists the short
// ids, which the table carries beside their canonical names.
var readCardLanguages = map[string]bool{
	"typescript": true, "ts": true, "tsx": true, "javascript": true, "js": true, "jsx": true,
	"shellscript": true, "bash": true, "sh": true, "shell": true, "zsh": true,
	"json": true, "jsonc": true, "py": true, "python": true, "rb": true, "ruby": true,
	"go": true, "rs": true, "rust": true, "java": true, "c": true, "cpp": true,
	"cs": true, "csharp": true, "kotlin": true, "swift": true, "php": true,
	"yaml": true, "yml": true, "toml": true, "ini": true, "properties": true,
	"md": true, "markdown": true, "mdx": true, "html": true, "css": true, "scss": true,
	"less": true, "sql": true, "xml": true, "lua": true, "bat": true, "batch": true,
	"powershell": true, "ps1": true, "ps": true, "fish": true, "dotenv": true,
	"env": true, "log": true, "csv": true, "diff": true, "patch": true, "http": true,
	"rst": true, "latex": true, "tex": true, "bibtex": true, "bib": true,
	"asciidoc": true, "adoc": true, "r": true, "julia": true, "jl": true, "dart": true,
	"scala": true, "clojure": true, "clj": true, "erlang": true, "erl": true,
	"elixir": true, "ex": true, "exs": true, "haskell": true, "hs": true,
	"fsharp": true, "fs": true, "fsi": true, "fsx": true, "vb": true, "vbnet": true,
	"perl": true, "pl": true, "pm": true, "verilog": true, "v": true,
	"system-verilog": true, "systemverilog": true, "sv": true, "svh": true,
	"graphql": true, "gql": true, "proto": true, "protobuf": true, "hcl": true,
	"tf": true, "tfvars": true, "nix": true, "vue": true, "svelte": true,
	"make": true, "makefile": true, "mk": true, "cmake": true, "groovy": true, "gradle": true,
}

// readToolDetails draws the read card, or declines so the caller keeps the
// generic body.
func (a *desktop) readToolDetails(c *ui.Context, tool *toolRecord) bool {
	model, ok := readCardModelOf(tool)
	if !ok {
		return false
	}
	model.tool = tool
	a.readCardBody(c, model)
	return true
}

// readCardBody is ReadBlock: the CodeToolbar banner over a line-numbered,
// head-tail capped window (ReadBlock.tsx:128-150).
func (a *desktop) readCardBody(c *ui.Context, model readCardModel) {
	dark := c.Theme().Dark
	fonts := a.chatFonts()
	line := toolCardCodeLine(fonts.codeSize)
	label := abbreviateRightbarHome(a.displayToolPath(model.Path))
	language := officialText(c, "代码块")
	if model.Lang != "" && readCardLanguages[strings.ToLower(model.Lang)] {
		language = model.Lang
	}
	digits := readCardGutterMinDigits
	for _, entry := range model.Lines {
		if n := len(strconv.Itoa(entry.Number)); n > digits {
			digits = n
		}
	}
	gutterWidth := float32(digits) * fonts.codeSize * 0.6
	root := ui.Column(c).FillWidth().Margin(4, 0, 4, 4).Clip().Radius(readCardRadius).
		Background(officialCodeBlockSurface(dark)).TextColor(c.Theme().Text)
	highlight := ui.Local(root, "read-highlight", func() readHighlightState { return readHighlightState{} })
	spans := highlight.lines(model, c.Theme().Dark)
	expanded := ui.Local(root, "read-expanded", func() bool { return false })
	wrapped := ui.Local(root, "read-wrapped", func() bool { return false })
	hidden := len(model.Lines) - readCardMaxLines
	capped := hidden > 0 && !*expanded
	head, tailStart := len(model.Lines), len(model.Lines)
	if capped {
		head = (readCardMaxLines + 1) / 2
		tailStart = len(model.Lines) - (readCardMaxLines - head)
	}
	root.Children(func() {
		ui.Row(c).FillWidth().
			Padding(readCardHeaderPadTop, readCardHeaderPadRight, readCardHeaderPadBottom, readCardHeaderPadLeft).
			Gap(12).AlignItems(ui.Center).Children(func() {
			ui.Row(c).Grow(1).MinWidth(0).Gap(12).AlignItems(ui.Baseline).Children(func() {
				appText(c, language).Font(fonts.codeFamily).FontSize(readCardHeaderSize).
					FixedLineHeight(readCardHeaderLine).TextColor(toolCardTertiary(dark)).Shrink(0)
				// ToolRow.tsx:235-241 makes the path open the file; the read card
				// carries the same affordance.
				pathLabel := ui.ButtonBase(c).Row().Grow(1).MinWidth(0).Justify(ui.Start).Padding(0).
					Height(readCardHeaderLine).Label(model.Path).Tooltip(model.Path).Cursor(ui.CursorPointer)
				pathLabel.Children(func() {
					appText(c, label).Font(fonts.textFamily).FontSize(readCardHeaderSize).
						FixedLineHeight(readCardHeaderLine).TextColor(toolCardTertiary(dark)).
						SingleLine().Grow(1).MinWidth(0).Underline()
				})
				if pathLabel.Clicked() {
					a.openConversationFile(c, model.Path)
				}
				if a.stateDir != "" && model.Path != "" {
					a.mountFileActionMenu(c, pathLabel, fileActionSource{Path: model.Path})
				}
			})
			ui.Row(c).Shrink(0).Gap(readCardActionGap).AlignItems(ui.Center).Children(func() {
				// CodeToolbar's status: the "showing N of M lines" note only when
				// the returned window is shorter than the file
				// (ReadBlock.tsx:110-113, :131).
				if len(model.Lines) < model.TotalLines {
					note := toolCardFormat(officialText(c, "显示 {shown} / {total} 行"),
						map[string]any{"shown": len(model.Lines), "total": model.TotalLines})
					appText(c, note).Font(fonts.textFamily).FontSize(readCardHeaderSize).
						FixedLineHeight(readCardHeaderLine).TextColor(toolCardTertiary(dark)).
						SingleLine().Shrink(0).Margin(0, 8, 0, 0)
				}
				a.readCardWrapButton(c, wrapped)
				if len(model.Lines) > 0 {
					texts := make([]string, len(model.Lines))
					for i, entry := range model.Lines {
						texts[i] = entry.Text
					}
					text := strings.Join(texts, "\n")
					a.toolCardCopyIconButton(c, text)
					a.shelfReadToolAction(c, root, model.tool, text, len(texts), head, tailStart)
				}
			})
		})
		var body ui.Element
		if *wrapped {
			body = ui.Box(c).FillWidth()
		} else {
			body = ui.ScrollHorizontal(c).FillWidth()
		}
		body.Children(func() {
			column := ui.Column(c).Shrink(0).
				Padding(readCardBodyPadTop, readCardBodyPadRight, readCardBodyPadBottom, readCardBodyPadLeft)
			if *wrapped {
				column.FillWidth().MinWidth(0)
			}
			column.Children(func() {
				for i := 0; i < head; i++ {
					a.readCardRow(c, model.Lines[i], spans[i], fonts, line, gutterWidth, dark, *wrapped)
				}
				if hidden > 0 {
					a.readCardFold(c, hidden, expanded, fonts, line, gutterWidth, dark)
				}
				if capped {
					for i := tailStart; i < len(model.Lines); i++ {
						a.readCardRow(c, model.Lines[i], spans[i], fonts, line, gutterWidth, dark, *wrapped)
					}
				}
			})
		})
	})
}

// readCardWrapButton is CodeToolbar.tsx:49-53: a stable toggle name and a tooltip
// describing the next action, with the official 14px wrap/nowrap artwork.
func (a *desktop) readCardWrapButton(c *ui.Context, wrapped *bool) {
	label := officialTextFrom(c, "@deepseek-ai/dsh-client-locale", "自动换行")
	tip, icon := label, "wrap-fill-regular"
	if *wrapped {
		tip, icon = officialText(c, "取消换行"), "nowrap-fill-regular"
	}
	button := ui.ButtonBase(c).Size(readCardActionSize, readCardActionSize).Center().Shrink(0).
		Radius(readCardActionRadius).Cursor(ui.CursorPointer).Label(label).Tooltip(tip).Checked(*wrapped)
	if button.Hovered() {
		button.Background(toolCardHover(c.Theme().Dark))
	}
	button.Children(func() {
		glyph(c, icon, readCardActionGlyph).TextColor(toolCardSecondary(c.Theme().Dark))
	})
	if button.Clicked() {
		*wrapped = !*wrapped
	}
}

// readCardRow is one source line (ReadBlock.module.css:1-27). Its gutter stays
// at the top while wrapped content grows to as many visual rows as it needs.
func (a *desktop) readCardRow(c *ui.Context, entry readCardLine, spans []ui.Span, fonts chatFontPreferences, line, gutter float32, dark, wrapped bool) {
	row := ui.Row(c).Shrink(0).MinHeight(line).AlignItems(ui.Start)
	if wrapped {
		row.FillWidth().MinWidth(0)
	} else {
		row.Height(line)
	}
	row.Children(func() {
		appText(c, strconv.Itoa(entry.Number)).Font(fonts.codeFamily).FontSize(fonts.codeSize).
			FixedLineHeight(line).TextColor(toolCardTertiary(dark)).Width(gutter).
			TextAlign(ui.End).Shrink(0).Margin(0, readCardGutterGap, 0, 0)
		text := ui.RichText(c, spans...).Font(fonts.codeFamily).FontSize(fonts.codeSize).
			FixedLineHeight(line).TextColor(c.Theme().Text).PreserveSpaces().Selectable()
		if wrapped {
			text.Grow(1).MinWidth(0)
		} else {
			text.NoWrap()
		}
	})
}

// readCardFold is ReadBlock's FoldToggle (ReadBlock.tsx:138-146,
// ReadBlock.module.css:29-45): `… N more lines`, then `collapse` when open,
// indented past the gutter.
func (a *desktop) readCardFold(c *ui.Context, hidden int, expanded *bool, fonts chatFontPreferences, line, gutter float32, dark bool) {
	label := toolCardFormat(officialText(c, "… 其余 {count} 行"), map[string]any{"count": hidden})
	aria := toolCardFormat(officialText(c, "展开其余 {count} 行"), map[string]any{"count": hidden})
	if *expanded {
		label = toolCardCollapse(c)
		aria = officialText(c, "收起内容")
	}
	button := ui.ButtonBase(c).FillWidth().Padding(0, 0, 0, gutter+readCardGutterGap).
		Label(aria).Cursor(ui.CursorPointer)
	color := toolCardTertiary(dark)
	if button.Hovered() {
		color = toolCardSecondary(dark)
	}
	button.Children(func() {
		appText(c, label).Font(fonts.codeFamily).FontSize(fonts.codeSize).
			FixedLineHeight(line).TextColor(color)
	})
	if button.Clicked() {
		*expanded = !*expanded
	}
}

// readImageRef is the durable image reference the read_image result's content
// carries (image-card-model.ts:111-148).
type readImageRef struct {
	Width, Height   int
	Bytes           int64
	OriginalWidth   int
	OriginalHeight  int
	HasOriginalSize bool
}

// readImageCard is ImageCardModel (image-card-model.ts:15-27).
type readImageCard struct {
	Path      string
	Images    []readImageRef
	ExtraText string
}

// readImageEnvelope is formatImageReadOutput's model-facing envelope
// (read-image.ts:189-193, image-card-model.ts:59).
var readImageEnvelope = regexp.MustCompile(`(?s)^<path>[^\n]*</path>\n<type>image</type>\n<content>\n.*\n</content>$`)

// readImageMediaTypes are the durable media types an image block may claim
// (image-card-model.ts:66-73).
var readImageMediaTypes = map[string]bool{
	"image/png": true, "image/jpeg": true, "image/webp": true, "image/gif": true,
}

// readImageCardOf derives a settled `read_image` card after validating the
// persisted path (image-card-model.ts:88-93, :195-210), the result content
// (:175-181) and every image block's reference (:111-148).
func readImageCardOf(tool *toolRecord, attachments []attachmentRecord) (readImageCard, bool) {
	if shortToolName(tool.Name) != "read_image" || tool.ParentCallID != "" || tool.Status != "done" || len(tool.Meta) == 0 || len(attachments) == 0 {
		return readImageCard{}, false
	}
	var args struct {
		FilePath *string `json:"file_path"`
	}
	if json.Unmarshal(tool.Args, &args) != nil || args.FilePath == nil || strings.TrimSpace(*args.FilePath) == "" {
		return readImageCard{}, false
	}
	var meta struct {
		Path *string `json:"path"`
	}
	if json.Unmarshal(tool.Meta, &meta) != nil || meta.Path == nil || *meta.Path == "" {
		return readImageCard{}, false
	}
	var blocks []struct {
		Type       string  `json:"type"`
		Text       *string `json:"text"`
		Attachment *struct {
			AttachmentID       string   `json:"attachmentId"`
			MediaType          string   `json:"mediaType"`
			Bytes              *float64 `json:"bytes"`
			Width              *float64 `json:"width"`
			Height             *float64 `json:"height"`
			Name               *string  `json:"name"`
			OriginalDimensions *struct {
				Width  *float64 `json:"width"`
				Height *float64 `json:"height"`
			} `json:"originalDimensions"`
		} `json:"attachment"`
	}
	if json.Unmarshal(tool.Result, &blocks) != nil {
		return readImageCard{}, false
	}
	card := readImageCard{Path: *meta.Path}
	var texts []string
	hasEnvelope := false
	for _, block := range blocks {
		switch block.Type {
		case "text":
			if block.Text == nil {
				return readImageCard{}, false
			}
			if readImageEnvelope.MatchString(*block.Text) {
				hasEnvelope = true
				continue
			}
			texts = append(texts, *block.Text)
		case "image":
			ref := block.Attachment
			if ref == nil || ref.AttachmentID == "" || !readImageMediaTypes[ref.MediaType] {
				return readImageCard{}, false
			}
			if ref.Bytes == nil || *ref.Bytes <= 0 || !readCardInteger(*ref.Bytes) {
				return readImageCard{}, false
			}
			if ref.Width == nil || *ref.Width <= 0 || !readCardInteger(*ref.Width) {
				return readImageCard{}, false
			}
			if ref.Height == nil || *ref.Height <= 0 || !readCardInteger(*ref.Height) {
				return readImageCard{}, false
			}
			image := readImageRef{
				Width: int(*ref.Width), Height: int(*ref.Height), Bytes: int64(*ref.Bytes),
			}
			if ref.OriginalDimensions != nil {
				original := ref.OriginalDimensions
				if original.Width == nil || *original.Width <= 0 || !readCardInteger(*original.Width) ||
					original.Height == nil || *original.Height <= 0 || !readCardInteger(*original.Height) {
					return readImageCard{}, false
				}
				image.OriginalWidth, image.OriginalHeight = int(*original.Width), int(*original.Height)
				image.HasOriginalSize = true
			}
			card.Images = append(card.Images, image)
		default:
			// A block type this card does not render must not be hidden; the
			// generic card shows the flattened content instead
			// (image-card-model.ts:164-181).
			return readImageCard{}, false
		}
	}
	if len(card.Images) == 0 || !hasEnvelope {
		return readImageCard{}, false
	}
	card.ExtraText = strings.Join(texts, "\n")
	return card, true
}

// readImageToolDetails draws the image card, or declines to the generic body.
func (a *desktop) readImageToolDetails(c *ui.Context, tool *toolRecord, attachments []attachmentRecord) bool {
	card, ok := readImageCardOf(tool, attachments)
	if !ok {
		return false
	}
	fonts := a.chatFonts()
	ui.Column(c).FillWidth().Margin(4, 0, 4, 4).Children(func() {
		for _, attachment := range attachments {
			a.attachmentView(c, attachment)
		}
		// .imageMeta: the recorded path and each image's size in the small code
		// font, tertiary (ToolRow.module.css:345-356, ToolRow.tsx:373-388).
		meta := ui.Column(c).FillWidth().Margin(4, 0, 0, 0)
		meta.Children(func() {
			appText(c, card.Path).Font(fonts.codeFamily).FontSize(11).FixedLineHeight(16).
				TextColor(toolCardTertiary(c.Theme().Dark)).PreserveSpaces()
			for _, image := range card.Images {
				appText(c, readImageSizeCopy(c, image)).Font(fonts.codeFamily).FontSize(11).
					FixedLineHeight(16).TextColor(toolCardTertiary(c.Theme().Dark))
			}
		})
		if card.ExtraText != "" {
			appText(c, card.ExtraText).FontSize(13).FixedLineHeight(20).
				TextColor(toolCardTertiary(c.Theme().Dark)).Wrap().Margin(4, 0, 0, 0)
		}
	})
	return true
}

// readImageSizeCopy is row.imageSize / row.imageSizeDownscaled
// (ui-conversation/src/client/locales.ts:331-332, :753-754).
func readImageSizeCopy(c *ui.Context, image readImageRef) string {
	if image.HasOriginalSize {
		return toolCardFormat(officialText(c, "{width}x{height}px（由 {originalWidth}x{originalHeight}px 缩小），{bytes} 字节"),
			map[string]any{
				"width": image.Width, "height": image.Height,
				"originalWidth": image.OriginalWidth, "originalHeight": image.OriginalHeight,
				"bytes": image.Bytes,
			})
	}
	return toolCardFormat(officialText(c, "{width}x{height}px，{bytes} 字节"),
		map[string]any{"width": image.Width, "height": image.Height, "bytes": image.Bytes})
}
