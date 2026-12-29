package app

import (
	"fmt"
	"slices"
	"strings"

	"dsh-mygo/internal/features/shelf"
	"github.com/egoist/mygo/ui"
)

// Reordering changes just this selection, never the library, file system or
// the order of messages. A grip uses a local drag; the item exports content.
type shelfOrderDrag string

func (s *shelfController) moveSelection(from, to string) {
	i, j := slices.Index(s.selection, from), slices.Index(s.selection, to)
	if i < 0 || j < 0 || i == j {
		return
	}
	s.selection = slices.Delete(s.selection, i, i+1)
	s.selection = slices.Insert(s.selection, j, from)
	s.status = ""
	s.refresh()
}

func (s *shelfController) reviewSelection(c *ui.Context) {
	selected := s.selected()
	pocketHeaderRow(c).Children(func() {
		if shelfIcon(c, "chevron-left-outline-regular", s.tr("返回暂存板", "Back to Shelf"), false).Clicked() {
			s.review = false
		}
		appText(c, fmt.Sprintf(s.tr("已选材料 · %d", "Selection · %d"), len(selected))).Grow(1).MinWidth(0).FontSize(14).FontWeight(600)
		if shelfIcon(c, "sparkle-regular", s.tr("连同材料存为提示词", "Save prompt with sources"), false).Clicked() {
			s.editItem(shelf.Item{Kind: shelf.Prompt, Text: s.question, Name: shelf.Preview(s.question, 20)}.WithSources(selected.ExpandNotes()))
		}
		if len(selected) > 1 && !slices.ContainsFunc(selected, shelf.Item.IsReference) {
			if shelfIcon(c, "list-pen-outline-regular", s.tr("合并为带来源的便签", "Merge into a note with sources"), false).Clicked() {
				s.mergeNote(selected)
			}
		}
		button := pocketButton(c, s.tr("复制全部", "Copy all"), false).Tooltip(s.tr("也可以从这里拖走全部材料", "Drag here to take the whole selection"))
		s.app.shelfSource(button, selected)
		shelfObserveActionDrag(c, button)
		if button.Clicked() {
			s.copy(selected)
		}
	})
	dest := s.app.sessionTitle
	if dest == "" {
		dest = s.tr("新会话", "New conversation")
	}
	if !s.app.shelfCanInsert() {
		dest = s.tr("当前对话不可编辑", "Read-only conversation")
	}
	hint := s.tr("目标草稿 · ", "Draft · ") + dest
	appText(c, hint).FontSize(12).TextColor(c.Theme().TextMuted).Margin(0, 16, 10, 16).SingleLine().Tooltip(hint)
	horizontalRule(c)
	s.reviewScroll.Key = func(i int) any { return selected[i].ID }
	list := ui.List(c, &s.reviewScroll, len(selected), func(i int) {
		v := selected[i]
		row := ui.Row(c).FillWidth().Height(64).Radius(8).AlignItems(ui.Center).Gap(4).Padding(0, 6)
		payload, over := ui.DragOver[shelfOrderDrag](row)
		if drop, ok := ui.Drop[shelfOrderDrag](row); ok {
			s.moveSelection(string(drop), v.ID)
		}
		title, _, info := s.materialRowText(row, v)
		row.Children(func() {
			// moveSelection inserts after the destination when moving down
			// and before it when moving up. Mark that edge without reflow.
			if over && string(payload) != v.ID {
				if from := slices.Index(s.selection, string(payload)); from >= 0 {
					line := ui.Box(c.Key("insertion")).Absolute().Left(8).Right(8).Height(2).Radius(1).Background(shelfAccent(c)).PassThrough()
					if from < i {
						line.Bottom(0)
					} else {
						line.Top(0)
					}
				}
			}
			shelfIcon(c, "drag-handle-outline-regular", s.tr("拖动排序", "Drag to reorder"), false).Drag(shelfOrderDrag(v.ID))
			appText(c, fmt.Sprint(i+1)).Width(19).FontSize(13).FontWeight(600)
			b := ui.ButtonBase(c).Grow(1).MinWidth(0).Height(54).Radius(6).Cursor(ui.CursorPointer).Label(s.tr("预览 ", "Preview ") + title).Description(info)
			s.app.shelfSource(b, shelf.Collection{v})
			shelfObserveActionDrag(c, b)
			if b.Hovered() {
				b.Background(c.Theme().SurfaceHover)
			}
			b.Children(func() {
				ui.Column(c).FillWidth().Gap(3).Children(func() {
					name := appText(c, title).SingleLine().FillWidth().FontSize(14).FontWeight(500).Tooltip(title)
					if v.IsReference() {
						name.TruncateMiddle()
					}
					if info != "" {
						appText(c, info).FontSize(13).FillWidth().SingleLine().TextColor(c.Theme().TextMuted).Tooltip(info)
					}
				})
			})
			if b.Clicked() {
				s.previewID = v.ID
			}
			if shelfIcon(c, "chevron-up-outline-regular", s.tr("上移", "Move up"), false).Disabled(i == 0).Clicked() && i > 0 {
				s.moveSelection(v.ID, selected[i-1].ID)
			}
			if shelfIcon(c, "chevron-down-outline-regular", s.tr("下移", "Move down"), false).Disabled(i == len(selected)-1).Clicked() && i+1 < len(selected) {
				s.moveSelection(v.ID, selected[i+1].ID)
			}
			if shelfIcon(c, "close-outline-regular", s.tr("取消选择", "Deselect"), false).Clicked() {
				s.toggle(v.ID)
			}
		})
	}).FillWidth().Grow(1).MinHeight(0).Padding(6)
	s.appendTarget(c, list)
	s.statusLine(c)
	horizontalRule(c)
	s.actions(c)
}

func (s *shelfController) appendTarget(c *ui.Context, control ui.Element) {
	d, over, drop := shelfDrop(control, true)
	if over {
		control.Border(1, shelfAccent(c)).Background(shelfTint(c)).Radius(7)
	}
	if drop {
		s.take(d, shelfIntent{extend: true})
	}
}

func (s *shelfController) mergeNote(items shelf.Collection) {
	parts, err := shelf.Compose(shelf.Request{Items: items, Quote: true, English: s.english()})
	if err != nil {
		s.fail(err)
		return
	}
	var text strings.Builder
	for _, part := range parts {
		if part.Ref != nil {
			s.fail(shelf.ErrText)
			return
		}
		text.WriteString(part.Text)
	}
	var files shelf.Collection
	for _, item := range items.ExpandNotes() {
		if item.IsFile() {
			files = append(files, item)
		}
	}
	s.editItem(shelf.Item{Kind: shelf.Text, Text: text.String()}.WithSources(files))
}
