package app

import (
	"path/filepath"
	"strings"

	"dsh-mygo/internal/features/shelf"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"
)

// Split long documents between complete blocks or tight list items. Keep
// reference definitions, footnotes and local anchors in a shared document.
func promptSections(src string) []string {
	const budget = 768
	if len(src) <= 2*budget || strings.Contains(src, "]:") || strings.Contains(src, "](#") {
		return []string{src}
	}
	doc := parser.Parse(src)
	var sections []string
	start := 0
	for i := 1; i < doc.Len(); {
		block := doc.Block(i)
		cut := func(at int) {
			if at-start >= budget && at < len(src) {
				sections = append(sections, src[start:at])
				start = at
			}
		}
		cut(block.Start)
		// Long checklists are one block. An unordered list can also be
		// paged between complete items without resetting any numbering.
		if block.Kind == parser.List && !block.Ordered && block.Tight {
			for j := i + 1; j < block.Next; j = doc.Block(j).Next {
				cut(doc.Block(j).Start)
			}
		}
		i = block.Next
	}
	return append(sections, src[start:])
}

type promptReading struct {
	src      string
	sections []string
	list     ui.ListState
	style    markdown.Options
	theme    markdown.Theme
}

// This reader never invokes the chat's tool renderers or loads linked images.
// The native Markdown view retains parsed blocks and paragraph runs by key.
func promptMarkdown(c *ui.Context, src string) {
	box := ui.Column(c.Key("prompt-document")).FillWidth().Grow(1).MinHeight(0)
	p := ui.Local(box, "reader", func() promptReading { return promptReading{} })
	if p.src != src {
		p.src = src
		p.sections = promptSections(src)
		p.list = ui.ListState{}
	}
	t := c.Theme()
	p.theme = markdown.Theme{FontSize: 14, LineHeight: 1.5, Text: t.Text, Strong: t.Text, Muted: t.TextMuted, Link: t.Accent,
		BlockSpacing: .58, ItemSpacing: .17, ListIndent: 1.35, CodeBlockPadding: .65,
		Headings: [6]markdown.HeadingStyle{{Size: 1.4, Weight: 650}, {Size: 1.23, Weight: 600}, {Size: 1.12, Weight: 600}}}
	p.style.Theme = &p.theme
	box.Children(func() {
		if len(p.sections) == 1 {
			ui.Scroll(c).Fill().Children(func() { markdown.View(c, src, &p.style).FillWidth() })
			return
		}
		ui.List(c, &p.list, len(p.sections), func(i int) {
			row := markdown.View(c, p.sections[i], &p.style).FillWidth()
			if i+1 < len(p.sections) {
				row.Margin(0, 0, 8, 0)
			}
		}).Fill()
	})
}

// Only build the visible rows, even when a prompt carries a full batch.
// Editing removes a reference. Reading opens it without affecting the draft.
func (s *shelfController) promptAttachments(c *ui.Context, items shelf.Collection, edit *shelf.Item) {
	w, h := c.Size()
	cols := max(2, int((w-24)/144))
	const tileH = 78
	rows := (len(items) + cols - 1) / cols
	visible := min(rows, max(1, int((h-360)/tileH)))
	height := float32(visible * tileH)
	// Keep a full row in view, with the scrollbar away from remove buttons.
	var gutter float32
	if rows > visible {
		gutter = 10
	}
	width := (w - 32 - gutter - 8*float32(cols-1)) / float32(cols)
	row := func(i int) {
		ui.Row(c).FillWidth().Height(tileH).AlignItems(ui.Center).Gap(8).Children(func() {
			for _, part := range items[i*cols : min(len(items), (i+1)*cols)] {
				s.promptTile(c.Key(part.ID), part, width, edit)
			}
		})
	}
	if rows == 1 {
		row(0)
		return
	}
	box := ui.Column(c.Key("prompt-attachments")).FillWidth().Height(height).Shrink(0)
	list := ui.Local(box, "rows", func() ui.ListState { return ui.ListState{} })
	box.Children(func() {
		ui.List(c, list, rows, row).Fill().KeepScrollbars(true).ScrollbarStyle(ui.ScrollbarStyle{ThumbWidth: 3})
	})
}

// File classification and accessible labels are independent of keystrokes.
// Cache them only while their tile is mounted, never the referenced bytes.
type promptTileInfo struct {
	item                            shelf.Item
	english                         bool
	title, tip, kind, exclude, view string
}

func (s *shelfController) promptTile(c *ui.Context, part shelf.Item, width float32, edit *shelf.Item) {
	var tile ui.Element
	if edit == nil {
		tile = ui.ButtonBase(c).Column()
	} else {
		tile = ui.Column(c)
	}
	info := ui.Local(tile, "source", func() promptTileInfo { return promptTileInfo{} })
	if info.item != part || info.english != s.english() {
		title := part.Title()
		*info = promptTileInfo{item: part, english: s.english(), title: title, tip: title,
			exclude: s.tr("取消附带 ", "Exclude ") + title, view: s.tr("查看材料 ", "View source ") + title}
		if part.Path != "" {
			info.tip = part.Path + "\n" + s.tr("仅保存文件路径", "Only the path is saved")
			if part.Name != "" && !strings.EqualFold(filepath.Ext(title), filepath.Ext(part.Path)) {
				info.title = filepath.Base(part.Path)
				info.tip = part.Name + "\n" + info.tip
			}
		}
		if part.Kind == shelf.File {
			name := part.Path
			if name == "" {
				name = part.Name
			}
			info.kind = classifyFileType(name)
		}
	}
	if edit == nil {
		tile.Label(info.view).Cursor(ui.CursorPointer)
		s.app.shelfSource(tile, shelf.Collection{part})
	}
	tile.Width(width).MinWidth(0).Height(76).Padding(4).Radius(12).AlignItems(ui.Center).Justify(ui.Center).Gap(5).Tooltip(info.tip)
	if tile.Hovered() || tile.FocusWithin() {
		tile.Background(c.Theme().Text.Alpha(.05))
	}
	tile.Children(func() {
		switch part.Kind {
		case shelf.File:
			fileTypeImage(c, info.kind, 42)
		case shelf.Folder:
			fileTypeImage(c, "folder", 42)
		case shelf.Image:
			// The saved prompt reader opens images individually on demand.
			var image *ui.Bitmap
			if edit != nil {
				image = s.picture(part, false)
			}
			if image != nil {
				ui.Image(c, image).Size(64, 42).Fit(ui.Contain).Radius(6)
			} else {
				fileTypeImage(c, "image", 42)
			}
		default:
			icon, _ := s.detail(part)
			ui.Box(c).Size(42, 42).Center().Children(func() { glyph(c, icon, 28).TextColor(c.Theme().TextMuted) })
		}
		label := appText(c, info.title).FontSize(13).FixedLineHeight(19).FillWidth().TextAlign(ui.Center).SingleLine()
		if part.IsFile() {
			label.TruncateMiddle()
		}
		if edit != nil {
			remove := shelfIcon(c.Key("exclude"), "close-outline-regular", info.exclude, false).Absolute().Top(2).Right(2).Size(26, 26)
			if !tile.Hovered() && !remove.Hovered() && !remove.FocusVisible() {
				remove.Opacity(0)
			}
			if remove.Clicked() {
				*edit = edit.WithSources(edit.Sources().Remove([]string{part.ID}))
			}
		}
	})
	if edit == nil && tile.Clicked() {
		s.previewPart = part.ID
	}
}
