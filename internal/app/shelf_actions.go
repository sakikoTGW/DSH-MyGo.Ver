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

// A released source no longer reports Dragging in the pass that delivers
// the drop. Keep its targets mounted through that pass, including on cancel.
type shelfActionDrag struct {
	active, previous bool
}

func shelfActionDragState(c *ui.Context) *shelfActionDrag {
	return ui.Local(c.Root(), "shelf-action-drag", func() shelfActionDrag { return shelfActionDrag{} })
}

func shelfObserveActionDrag(c *ui.Context, source ui.Element) {
	if source.Dragging() {
		shelfActionDragState(c).active = true
	}
}

func shelfActionDragging(c *ui.Context) bool {
	d := shelfActionDragState(c)
	return d.active || d.previous
}

func shelfActionDrop(c *ui.Context, b ui.Element) (shelfDrag, bool, bool) {
	d, over, drop := shelfDrop(b, true)
	if over {
		shelfActionDragState(c).active = true
	}
	return d, over, drop
}

type shelfAction struct {
	title, body string
	compare     bool
}

func (s *shelfController) compareAction() shelfAction {
	return shelfAction{title: s.tr("对比", "Compare"), body: s.tr("请对比以下材料，指出异同、冲突和仍需确认的地方。", "Compare the sources, noting differences, conflicts and open questions."), compare: true}
}

func (s *shelfController) quickActions() []shelfAction {
	return []shelfAction{
		{title: s.tr("总结", "Recap"), body: s.tr("请总结以下材料，提取关键结论和待办。", "Summarize the main points and next actions.")},
		{title: s.tr("翻译", "Translate"), body: s.tr("请将以下内容翻译为中文，保留原格式和专有名词。", "Translate into English, preserving formatting and proper nouns.")},
		{title: s.tr("解释", "Explain"), body: s.tr("请用通俗的语言解释以下材料，并举一个例子。", "Explain in plain language and give an example.")},
		s.compareAction(),
	}
}

func (s *shelfController) quickActionMenu(m *ui.Menu) {
	for _, action := range s.quickActions() {
		if action.compare && len(s.selection) > 1 {
			continue // Already beside the prompt picker for multiple sources.
		}
		if m.Item(action.title).Chosen() {
			s.applyPrompt(action.body)
		}
	}
	favorites := s.favorites()
	if len(favorites) != 0 {
		m.Separator()
		for _, p := range favorites {
			if m.Item(s.tr("套用 ", "Apply ") + s.promptTitle(p)).Chosen() {
				s.usePrompt(p)
			}
		}
	}
}

func shelfActionLink(c *ui.Context, title, icon string) ui.Element {
	b := ui.ButtonBase(c).Label(title).Height(30).Padding(0, 7).Radius(9).Center().Cursor(ui.CursorPointer).TextColor(c.Theme().TextMuted)
	if b.Hovered() || b.Pressed() {
		b.Background(shelfTint(c)).TextColor(shelfAccent(c))
	}
	b.Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(5).Children(func() {
			appText(c, title).FontSize(13).SingleLine()
			if icon != "" {
				glyph(c, icon, 13)
			}
		})
	})
	return b
}

func (s *shelfController) selectionActions(c *ui.Context) {
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(4).Children(func() {
		if shelfActionLink(c, s.tr("选择提示词", "Choose prompt"), "chevron-right-outline-regular").TextColor(shelfAccent(c)).Clicked() {
			s.openPocket("prompts")
		}
		ui.Box(c).Grow(1)
		if len(s.selection) > 1 {
			action := s.compareAction()
			if shelfActionLink(c, action.title, "").Clicked() {
				s.applyPrompt(action.body)
			}
		}
		shelfActionLink(c, s.tr("快捷操作", "Actions"), "chevron-down-outline-regular").Menu(s.quickActionMenu)
	})
}

func (s *shelfController) actionDropTargets(c *ui.Context) {
	if s.tab != shelfPrompts || s.review {
		s.favoriteActions(c)
	}
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
		for _, action := range s.quickActions() {
			b := pocketButton(c, action.title, false).Grow(1).Padding(0, 4).MinWidth(0).Tooltip(s.tr("拖到这里或使用已选内容", "Drop here or use selection"))
			d, over, drop := shelfActionDrop(c, b)
			intent := shelfIntent{insert: true, quote: true, instruction: action.body}
			if action.compare && len(s.selection) > 0 {
				intent.prepend = s.selected()
				b.Tooltip(s.tr("拖到这里与已选内容对比", "Drop here to compare with selection"))
			}
			if over {
				b.Background(shelfTint(c)).Border(1, shelfAccent(c)).TextColor(shelfAccent(c))
			}
			if drop {
				s.take(d, intent)
			}
		}
	})
}

func (s *shelfController) actions(c *ui.Context) {
	drag := shelfActionDragState(c)
	ui.Column(c).FillWidth().Shrink(0).Padding(4, 13, 13, 13).Gap(6).Children(func() {
		if shelfActionDragging(c) {
			s.actionDropTargets(c)
		} else if len(s.selection) > 0 && (s.tab != shelfPrompts || s.review) {
			s.selectionActions(c)
		}
		ui.Row(c).Key("shelf-question").FillWidth().AlignItems(ui.Center).Gap(7).Children(func() {
			hint := s.tr("想问什么？可留空", "Optional question")
			q := pocketInput(c, &s.question).Label(hint).Placeholder(hint).Height(34).Grow(1).MinWidth(0).FontSize(13)
			b := pocketButton(c, s.tr("放入草稿", "Insert"), true).Height(34).Shrink(0)
			d, over, drop := shelfActionDrop(c, b)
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
	if drag.previous && !drag.active {
		c.AnimationFrame()
	}
	drag.previous, drag.active = drag.active, false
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

// Reveal pinned prompts alongside the other drop targets while dragging.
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
			d, over, drop := shelfActionDrop(c, b)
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
			}
		}
	})
}
