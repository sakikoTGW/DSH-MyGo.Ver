package app

import (
	"fmt"
	"strings"

	"dsh-mygo/internal/features/shelf"
	"github.com/egoist/mygo/ui"
)

func (s *shelfController) applyPrompt(instruction string) {
	intent := shelfIntent{insert: true, quote: true, instruction: instruction}
	s.applySelection(intent)
}

func (s *shelfController) usePrompt(p shelf.Item) {
	if len(p.Sources()) == 0 {
		s.applyPrompt(p.Text)
		return
	}
	// Use saved references first, then only the explicitly selected material.
	s.take(shelfDrag{items: shelfJoined(p.Sources(), s.selected())}, shelfIntent{insert: true, quote: true, instruction: p.Text})
}

func (s *shelfController) promptTitle(p shelf.Item) string {
	if n := len(p.Sources()); n != 0 {
		return fmt.Sprintf(s.tr("%s · 含 %d 项", "%s · %d saved"), p.Name, n)
	}
	return p.Name
}

func (s *shelfController) applySelection(intent shelfIntent) {
	if len(s.selection) == 0 {
		s.writeDraft(nil, intent)
		return
	}
	s.take(shelfDrag{items: s.selected()}, intent)
}

func (s *shelfController) actions(c *ui.Context) {
	ui.Column(c).FillWidth().Shrink(0).Padding(10, 13, 13, 13).Gap(9).Children(func() {
		if s.tab != shelfPrompts || s.review {
			s.favoriteActions(c)
		}
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
			for i, action := range []struct{ title, body string }{
				{s.tr("总结", "Recap"), s.tr("请总结以下材料，提取关键结论和待办。", "Summarize the main points and next actions.")},
				{s.tr("翻译", "Translate"), s.tr("请将以下内容翻译为中文，保留原格式和专有名词。", "Translate into English, preserving formatting and proper nouns.")},
				{s.tr("解释", "Explain"), s.tr("请用通俗的语言解释以下材料，并举一个例子。", "Explain in plain language and give an example.")},
				{s.tr("对比", "Compare"), s.tr("请对比以下材料，指出异同、冲突和仍需确认的地方。", "Compare the sources, noting differences, conflicts and open questions.")},
			} {
				b := pocketButton(c, action.title, false).Grow(1).Padding(0, 4).MinWidth(0).Tooltip(s.tr("拖到这里或使用已选内容", "Drop here or use selection"))
				d, over, drop := shelfDrop(b, true)
				intent := shelfIntent{insert: true, quote: true, instruction: action.body}
				if i == 3 && len(s.selection) > 0 {
					intent.prepend = s.selected()
					b.Tooltip(s.tr("拖到这里与已选内容对比", "Drop here to compare with selection"))
				}
				if over {
					b.Background(shelfTint(c)).Border(1, shelfAccent(c)).TextColor(shelfAccent(c))
				}
				if drop {
					s.take(d, intent)
				} else if b.Clicked() {
					if len(s.selection) == 0 {
						s.fail(shelf.ErrSelect)
					} else {
						s.applyPrompt(action.body)
					}
				}
			}
		})
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(7).Children(func() {
			hint := s.tr("想问什么？可留空", "Optional question")
			q := pocketInput(c, &s.question).Label(hint).Placeholder(hint).Height(34).Grow(1).MinWidth(0).FontSize(13)
			b := pocketButton(c, s.tr("放入草稿", "Insert"), true).Height(34).Shrink(0)
			d, over, drop := shelfDrop(b, true)
			if over {
				b.Background(shelfAccent(c))
			}
			if drop {
				s.take(d, shelfIntent{insert: true, quote: strings.TrimSpace(s.question) != "", instruction: s.question, question: s.question})
			} else if b.Clicked() || q.Submitted() {
				if strings.TrimSpace(s.question) != "" {
					s.applySelection(shelfIntent{insert: true, quote: true, instruction: s.question, question: s.question})
				} else if len(s.selection) > 0 {
					s.take(shelfDrag{items: s.selected()}, shelfIntent{insert: true})
				} else {
					s.fail(shelf.ErrSelect)
				}
			}
		})
	})
}

const shelfFavoriteLimit = 3

func (s *shelfController) favorites() shelf.Collection {
	var items shelf.Collection
	for _, v := range s.book.Items {
		if v.Kind == shelf.Prompt && v.Pinned {
			items = append(items, v)
			if len(items) == shelfFavoriteLimit {
				break
			}
		}
	}
	return items
}

// A saved prompt can become a persistent, named drop target beside the
// built-in actions. No scripting or external command execution is involved.
func (s *shelfController) favoriteActions(c *ui.Context) {
	favorites := s.favorites()
	if len(favorites) == 0 {
		return
	}
	ui.Row(c).FillWidth().Gap(5).AlignItems(ui.Center).Children(func() {
		glyph(c, "sparkle-regular", 15).TextColor(shelfAccent(c))
		for _, p := range favorites {
			name := s.promptTitle(p)
			title := s.tr("套用 ", "Apply ") + name
			b := ui.ButtonBase(c).Key(p.ID).Grow(1).MinWidth(0).Height(29).Padding(0, 8).Center().Radius(8).
				Background(shelfTint(c)).TextColor(shelfAccent(c)).Label(title).Tooltip(name + " · " + shelf.Preview(p.Text, 100)).Cursor(ui.CursorPointer)
			d, over, drop := shelfDrop(b, true)
			if over && len(d.items) == 1 && d.items[0].ID == p.ID {
				over = false
			}
			if over || b.Hovered() {
				b.Border(1, shelfAccent(c))
			}
			b.Children(func() { appText(c, name).SingleLine().FontSize(13).MinWidth(0) })
			if drop {
				if len(d.items) != 1 || d.items[0].ID != p.ID {
					s.take(d, shelfIntent{insert: true, quote: true, instruction: p.Text, prepend: p.Sources()})
				}
			} else if b.Clicked() {
				s.usePrompt(p)
			}
		}
	})
}
