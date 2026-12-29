package app

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"dsh-mygo/internal/features/shelf"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown/parser"
)

type shelfNoteExcerpt struct {
	source, plain string
}

// A list row needs at most 80 visible characters. Allow some extra markup
// around them without parsing or retaining a large pasted document.
func (p *shelfNoteExcerpt) preview(text string) string {
	const budget = 1024
	if len(text) > budget {
		n := budget
		for n > 0 && !utf8.RuneStart(text[n]) {
			n--
		}
		text = text[:n]
	}
	if text == p.source {
		return p.plain
	}
	p.source = strings.Clone(text)
	doc := parser.Parse(text)
	var visible strings.Builder
	for i := 1; i < doc.Len() && visible.Len() < 80*utf8.UTFMax; i++ {
		var part string
		switch doc.Block(i).Kind {
		case parser.CodeBlock, parser.HTMLBlock, parser.MathBlock:
			part = doc.Lines(i)
		default:
			part = parser.PlainText(doc.Inlines(i))
		}
		if part = strings.TrimSpace(part); part != "" {
			if visible.Len() != 0 {
				visible.WriteByte(' ')
			}
			visible.WriteString(part)
		}
	}
	if visible.Len() != 0 {
		text = visible.String()
	}
	p.plain = shelf.Preview(text, 80)
	return p.plain
}

func (s *shelfController) materialRowText(row ui.Element, v shelf.Item) (title, icon, info string) {
	if v.Kind == shelf.Text && v.Origin.Job == "" && v.Origin.Role != "tool" && v.Language == "" {
		p := ui.Local(row, "note-excerpt", func() shelfNoteExcerpt { return shelfNoteExcerpt{} })
		// Only the presentation copy changes. Drag, copy and edit use v.Text.
		v.Text = p.preview(v.Text)
	}
	title = v.Title()
	icon, info = s.materialDetail(v, title)
	return
}

func (s *shelfController) materialAttachments(c *ui.Context, button ui.Element, n int) {
	label := s.tr("1 个附件", "1 attachment")
	if n > 1 {
		label = fmt.Sprintf(s.tr("%d 个附件", "%d attachments"), n)
	}
	button.Description(label)
	ui.Row(c).AlignItems(ui.Center).Gap(3).Shrink(0).Tooltip(label).Children(func() {
		ink := c.Theme().TextMuted
		glyph(c, "paperclip-outline-regular", 14).TextColor(ink)
		appText(c, strconv.Itoa(n)).FontSize(12).TextColor(ink)
	})
}

// The row already shows the type icon and the first words of unnamed text.
// Reserve the second line for context that distinguishes similar items.
func (s *shelfController) materialDetail(v shelf.Item, title string) (string, string) {
	if v.Origin.Conversation != "" && shelf.SourceTitle(v.Origin.Conversation) == title {
		v.Origin.Conversation = ""
	}
	icon, info := s.detail(v)
	if v.IsReference() {
		if v.Path != "" && title != filepath.Base(v.Path) && info == filepath.Dir(v.Path) {
			info = v.Path // Keep the original filename when the user sets an alias.
		}
		return icon, info
	}
	if v.Origin.Conversation == "" && v.Origin.Turn <= 0 && v.Origin.Role == "" {
		if v.Name == "" || shelf.Preview(title, 72) == shelf.Preview(v.Text, 72) {
			return icon, v.Language
		}
	}
	return icon, info
}

// A linked favorite opens a location. Reserve space for the turn so a long
// conversation title cannot obscure which of its bookmarks will open.
func (s *shelfController) favoriteSource(c *ui.Context, v shelf.Item, title, info string) bool {
	o := v.Origin
	if v.Kind == shelf.Session || o.Conversation == "" {
		return false
	}
	source := shelf.SourceTitle(o.Conversation)
	if source == "" || source == title {
		return false
	}
	where := ""
	if o.Job != "" {
		where = s.tr("后台任务", "Background job")
	} else if o.Turn > 0 {
		where = (shelf.Origin{Turn: o.Turn}).Label(s.english())
	}
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Tooltip(info).Children(func() {
		appText(c, source).Grow(1).MinWidth(0).SingleLine().FontSize(14).FixedLineHeight(20).FontWeight(500)
		if where != "" {
			appText(c, where).Shrink(0).SingleLine().FontSize(13).TextColor(c.Theme().TextMuted)
		}
	})
	return true
}

func (s *shelfController) materialIcon(c *ui.Context, v shelf.Item, icon string) {
	if v.Kind == shelf.Image {
		// Use the existing bounded thumbnail cache. Keep the slot the same
		// size while the decode is pending or if the original is unavailable.
		ui.Box(c).Size(68, 52).Shrink(0).Center().Radius(8).Background(c.Theme().Text.Alpha(.045)).Children(func() {
			if pic := s.picture(v, false); pic != nil {
				ui.Image(c, pic).Fill().Fit(ui.Contain).Radius(8)
			} else {
				fileTypeImage(c, "image", 28)
			}
		})
		return
	}
	ui.Box(c).Size(30, 32).Center().Shrink(0).Children(func() {
		switch v.Kind {
		case shelf.Folder:
			fileTypeImage(c, "folder", 28)
		case shelf.File:
			name := v.Path
			if name == "" {
				name = v.Name
				if strings.Contains(v.Asset, "/") {
					name = v.Asset
				}
			}
			fileTypeIcon(c, name, 28)
		default:
			glyph(c, icon, 20).TextColor(c.Theme().TextMuted)
		}
	})
}
