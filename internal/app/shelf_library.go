package app

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"dsh-mygo/internal/features/shelf"
	"github.com/egoist/mygo/ui"
)

// A Book publishes a fresh, immutable slice for each change. Reuse only
// the current result while the window is open, including for zero hits.
type shelfFilter struct {
	first *shelf.Item
	size  int
	tab   shelfTab
	query string
	rows  shelf.Collection
}

func (s *shelfController) visibleItems() shelf.Collection {
	items := s.book.Items
	var first *shelf.Item
	if len(items) > 0 {
		first = &items[0]
	}
	f := &s.filter
	if f.first == first && f.size == len(items) && f.tab == s.tab && f.query == s.search {
		return f.rows
	}
	*f = shelfFilter{first: first, size: len(items), tab: s.tab, query: s.search}
	for _, v := range items {
		if (s.tab == shelfPrompts) != (v.Kind == shelf.Prompt) || s.tab == shelfPinned && !v.Pinned {
			continue
		}
		if v.Matches(s.search) {
			f.rows = append(f.rows, v)
		}
	}
	return f.rows
}

func (s *shelfController) library(c *ui.Context) {
	ui.Row(c).FillWidth().Height(40).Shrink(0).Padding(0, 16).AlignItems(ui.Center).Gap(6).Children(func() {
		find := s.tr("搜索内容和来源", "Search items and sources")
		input := pocketInput(c, &s.search).Grow(1).MinWidth(0).Height(32).Label(find).Placeholder(find).FontSize(metaSize)
		if s.findFocus {
			input.Focus()
			s.findFocus = false
		}
		if input.Changed() {
			s.scroll = ui.ListState{}
		}
		if s.search != "" && shelfIcon(c, "close-outline-regular", s.tr("清空搜索", "Clear search"), false).Clicked() {
			s.search = ""
			s.scroll = ui.ListState{}
		}
		if len(s.selection) != 0 {
			label := fmt.Sprintf(s.tr("已选 %d", "%d selected"), len(s.selection))
			ui.Row(c).Gap(2).AlignItems(ui.Center).Children(func() {
				b := ui.ButtonBase(c).Label(label).Tooltip(s.tr("查看、排序或拖出已选内容", "Review, reorder or drag your selection")).Cursor(ui.CursorPointer).TextColor(shelfAccent(c)).Height(28).Center()
				b.Children(func() { appText(c, label).FontSize(12).SingleLine() })
				s.app.shelfSource(b, s.selected())
				s.appendTarget(c, b)
				if b.Clicked() {
					s.review = true
					s.reviewScroll = ui.ListState{}
				}
				if shelfIcon(c, "close-outline-regular", s.tr("取消全部选择", "Clear selection"), false).Size(22, 26).Clicked() {
					s.clearSelection()
				}
			})
		}
	})
	rows := s.visibleItems()
	zone := ui.Column(c).FillWidth().Grow(1).MinHeight(0).Padding(10, 12)
	d, over, dropped := shelfDrop(zone, true)
	if over {
		zone.Background(shelfTint(c)).Border(1, shelfAccent(c)).Radius(9)
	}
	zone.Children(func() {
		if len(rows) == 0 {
			s.empty(c, over)
			return
		}
		s.scroll.Key = func(i int) any { return rows[i].ID }
		ui.List(c, &s.scroll, len(rows), func(i int) { s.itemRow(c, rows[i]) }).Grow(1).FillWidth().MinHeight(0)
	})
	if dropped && (len(d.items) == 0 || d.items[0].ID == "") {
		s.take(d, shelfIntent{favorite: s.tab == shelfPinned, makePrompt: s.tab == shelfPrompts, gather: s.tab == shelfAll})
	}
	if s.loadErr != nil || s.busy || s.hotkeyErr != "" || (s.status != "" && c.Now().Before(s.statusUntil)) {
		s.statusLine(c)
	}
	if len(s.selection) > 0 || s.question != "" {
		s.actions(c)
	}
}

func (s *shelfController) empty(c *ui.Context, over bool) {
	ui.Column(c).Fill().Center().Gap(12).Children(func() {
		label := s.tr("拖入消息、图片或文件", "Drop messages, images or files")
		switch {
		case s.search != "":
			label = s.tr("没有匹配的内容", "No matches")
		case s.tab == shelfPinned:
			label = s.tr("拖入想收藏的内容", "Drop something to keep")
		case s.tab == shelfPrompts:
			label = s.tr("拖入文字，或点 + 新建", "Drop text or select + to write")
		}
		if over {
			label = s.tr("松开添加", "Release to add")
		}
		pocketIcon(c, s.activePocketApp(), 32).TextColor(c.Theme().TextMuted)
		appText(c, label).FontSize(metaSize).TextColor(labelSecondary)
	})
}

func (s *shelfController) detail(v shelf.Item) (icon, info string) {
	switch v.Kind {
	case shelf.Prompt:
		info = shelf.Preview(v.Text, 72)
		if n := len(v.Sources()); n != 0 {
			info = fmt.Sprintf(s.tr("含 %d 项材料 · ", "%d saved sources · "), n) + info
		}
		return "sparkle-regular", info
	case shelf.File, shelf.Image:
		icon = "deliver-doc-regular"
	case shelf.Folder:
		icon = "folder-open-outline-regular"
	case shelf.Message:
		icon = "queue-outline-regular"
	case shelf.Session:
		return s.sessionDetail(v)
	case shelf.Code:
		icon = "code-outline-regular"
	case shelf.Link:
		icon = "link-outline-regular"
	default:
		icon = "list-pen-outline-regular"
	}
	info = v.Origin.Label(s.english())
	if info == "" {
		switch {
		case v.Path != "":
			info = filepath.Dir(v.Path)
		case v.Asset != "":
			info = s.tr("本地副本", "Local copy")
		case v.Name != "":
			info = shelf.Preview(v.Text, 72)
		case v.Kind == shelf.Link:
			info = s.tr("链接", "Link")
		default:
			info = s.tr("文本", "Text")
		}
	}
	if v.Language != "" {
		info = v.Language + " · " + info
	}
	return
}

func (s *shelfController) itemRow(c *ui.Context, v shelf.Item) {
	index := slices.Index(s.selection, v.ID)
	prompt := v.Kind == shelf.Prompt
	title := v.Title()
	icon, info := s.detail(v)
	row := ui.Row(c).FillWidth().Height(57).Padding(0, 4, 0, 8).Radius(9).AlignItems(ui.Center).Gap(2)
	if index >= 0 {
		pocketSelection(c, row)
	} else if row.Hovered() {
		row.Background(c.Theme().SurfaceHover)
	}
	var d shelfDrag
	var over, drop bool
	if prompt {
		d, over, drop = shelfDrop(row, true)
		if len(d.items) == 1 && d.items[0].ID == v.ID {
			over, drop = false, false
		}
		if over {
			row.Background(shelfTint(c)).Border(1, shelfAccent(c))
			info = s.tr("松开以生成草稿", "Release to prepare draft")
		}
	}
	row.Children(func() {
		verb := s.tr("选择", "Select")
		if index >= 0 {
			verb = s.tr("取消选择", "Deselect")
		}
		if prompt {
			verb = s.tr("套用提示词", "Apply prompt")
		}
		b := ui.ButtonBase(c).Grow(1).MinWidth(0).Height(53).Cursor(ui.CursorPointer).Label(verb + " " + title).Radius(8)
		if !prompt {
			b.Role(ui.RoleCheckBox).Checked(index >= 0)
		}
		batch := shelf.Collection{v}
		if index >= 0 && len(s.selection) > 1 {
			batch = s.selected()
		}
		s.app.shelfSource(b, batch)
		b.ContextMenu(func(m *ui.Menu) { s.itemMenu(m, v) })
		b.Children(func() {
			ui.Row(c).Fill().AlignItems(ui.Center).Gap(10).Children(func() {
				if index >= 0 {
					ui.Box(c).Size(22, 22).Margin(0, 2).Radius(11).Center().Background(shelfAccent(c)).TextColor(c.Theme().AccentText).Children(func() { appText(c, fmt.Sprint(index+1)).FontSize(12).FontWeight(600) })
				}
				if image := s.picture(v, false); image != nil {
					ui.Image(c, image).Size(36, 36).Fit(ui.Cover).Radius(6).Shrink(0)
				} else if index < 0 {
					ui.Box(c).Size(26, 26).Center().Children(func() {
						g := glyph(c, icon, 18).TextColor(c.Theme().TextMuted)
						if prompt {
							g.TextColor(shelfAccent(c))
						}
					})
				}
				ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
					appText(c, title).FontSize(14).FontWeight(500).FillWidth().SingleLine()
					appText(c, info).FontSize(12).TextColor(c.Theme().TextMuted).FillWidth().SingleLine()
				})
			})
		})
		if b.Clicked() && !drop {
			if prompt {
				s.usePrompt(v)
			} else if s.tab == shelfPinned && v.Origin.Session != "" {
				s.openOrigin(v)
			} else {
				s.toggle(v.ID)
			}
		}
		pin, label := "pin-outline-regular", s.tr("固定", "Pin")
		if prompt {
			label = s.tr("固定为快捷提示词", "Pin as quick prompt")
		}
		if v.Pinned {
			pin, label = "pin-fill-regular", s.tr("取消固定", "Unpin")
		}
		if shelfIcon(c, pin, label, v.Pinned).Clicked() {
			s.pin(v)
		}
		if prompt && shelfIcon(c, "edit-outline-regular", s.tr("编辑提示词", "Edit prompt"), false).Clicked() {
			s.editItem(v)
		}
		shelfIcon(c, "ellipsis-outline-regular", s.tr("更多操作", "More actions"), false).Menu(func(m *ui.Menu) { s.itemMenu(m, v) })
	})
	if drop {
		s.take(d, shelfIntent{insert: true, quote: true, instruction: v.Text, prepend: v.Sources()})
	}
}

func (s *shelfController) itemMenu(m *ui.Menu, v shelf.Item) {
	one := shelf.Collection{v}
	s.pocketPinMenu(m, "item:"+v.ID)
	s.shelfImageCopyMenu(m, v)
	if pocketAudioFile(v.Path) && m.Item(s.tr("播放", "Play")).Chosen() {
		s.playPocketMusic(v.Path)
		s.openPocket("music")
	}
	if m.Item(s.tr("查看内容", "Preview")).Chosen() {
		s.previewID = v.ID
	}
	if m.Item(s.tr("复制", "Copy")).Chosen() {
		s.copy(one)
	}
	if v.Kind != shelf.Prompt {
		if m.Item(s.tr("放入当前草稿", "Insert in draft")).Chosen() {
			s.take(shelfDrag{items: one}, shelfIntent{insert: true})
		}
		if m.Item(s.tr("带来源引用", "Quote with source")).Chosen() {
			s.take(shelfDrag{items: one}, shelfIntent{insert: true, quote: true})
		}
		back := s.tr("回到来源对话", "Open source conversation")
		if v.Origin.Job != "" {
			back = s.tr("回到后台任务", "Return to background job")
		}
		if v.Origin.Session != "" && m.Item(back).Chosen() {
			s.openOrigin(v)
		}
		if !v.IsReference() && m.Item(s.tr("存为提示词", "Save as prompt")).Chosen() {
			s.editPrompt(v.Text)
		}
	} else if m.Item(s.tr("只插入提示词原文", "Insert prompt text only")).Chosen() {
		s.take(shelfDrag{items: shelf.Collection{v.WithSources(nil)}}, shelfIntent{insert: true})
	}
	if v.Kind != shelf.Session && m.Item(s.tr("编辑", "Edit")).Chosen() {
		s.editItem(v)
	}
	m.Separator()
	if m.Item(s.tr("从暂存板移除", "Remove from Shelf")).Chosen() {
		s.remove([]string{v.ID})
	}
}

func (s *shelfController) editPrompt(text string) {
	s.editItem(shelf.Item{Kind: shelf.Prompt, Name: shelf.Preview(text, 24), Text: text})
}
func (s *shelfController) editItem(v shelf.Item) {
	if s.entry != nil {
		s.report(s.tr("请先保存或取消当前编辑", "Finish editing this item first"), true)
		return
	}
	s.status = ""
	s.problem = false
	s.previewID, s.previewPart = "", ""
	s.entryOriginal = v
	s.entry = &v
	if v.Kind == shelf.Prompt {
		s.tab = shelfPrompts
	}
	s.entryFocus = true
	s.refresh()
}

func (s *shelfController) editorTitle() string {
	v := s.entry
	if v.Kind == shelf.Prompt {
		if v.ID == "" {
			return s.tr("新建提示词", "New prompt")
		}
		return s.tr("编辑提示词", "Edit prompt")
	}
	if v.ID == "" {
		return s.tr("新建便签", "New note")
	}
	return s.tr("编辑条目", "Edit item")
}

func (s *shelfController) editor(c *ui.Context) {
	v := s.entry
	prompt := v.Kind == shelf.Prompt
	ui.Column(c).Fill().Padding(4, 16, 16, 16).Gap(12).Children(func() {
		name := s.tr("名称（选填）", "Name (optional)")
		if prompt || v.Asset != "" {
			name = s.tr("名称", "Name")
		}
		input := pocketInput(c, &v.Name).FillWidth().Height(34).Label(name).Placeholder(name)
		if s.entryFocus {
			input.Focus()
			s.entryFocus = false
		}
		var body ui.Element
		if !v.IsFile() {
			text := s.tr("内容", "Content")
			body = pocketField(c, s.entryBody(c, v)).FillWidth().Grow(1).MinHeight(0).Radius(12).Label(text).Placeholder(text).FontSize(bodySize)
		} else {
			path := v.Path
			if v.Asset != "" {
				path = s.tr("本地副本", "Local copy")
			}
			appText(c, path).FillWidth().Wrap().Selectable().Grow(1).TextColor(c.Theme().TextMuted)
			appText(c, s.tr("只更改暂存板中的显示名称", "Only the display name will change")).FontSize(12)
		}
		if prompt {
			s.promptSources(c, v)
			appText(c, s.tr("材料会填入 {{内容}} 的位置。没有标记时，材料放在末尾。", "Sources replace {{内容}} or appear at the end if omitted.")).FillWidth().Wrap().FontSize(12).TextColor(c.Theme().TextMuted)
		}
		if s.problem && s.status != "" {
			appText(c, s.status).FillWidth().Wrap().MaxLines(2).TextColor(c.Theme().Danger).FontSize(12)
		}
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			if !prompt {
				ui.Checkbox(c, &v.Pinned, s.tr("固定到本机", "Pin"))
			} else if !strings.Contains(s.editedEntry().Text, shelf.Placeholder) {
				if pocketButton(c, s.tr("插入材料标记", "Insert slot"), false).KeepFocus().Clicked() {
					_, at := body.TextSelection()
					body.ReplaceText(at, at, shelf.Placeholder).Focus()
				}
			}
			ui.Box(c).Grow(1)
			if pocketButton(c, s.tr("取消", "Cancel"), false).Clicked() {
				s.finishEdit()
				s.status = ""
				return
			}
			if pocketButton(c, s.tr("保存", "Save"), true).Clicked() && s.saveEntry(s.editedEntry()) {
				s.finishEdit()
			}
		})
	})
}

// Saving a template alone never saves the current selection. Reference
// materials must be attached explicitly and are listed before committing.
func (s *shelfController) promptSources(c *ui.Context, v *shelf.Item) {
	items := v.Sources()
	if len(items) == 0 {
		if n := len(s.selection); n > 0 {
			if pocketButton(c, fmt.Sprintf(s.tr("带上已选的 %d 项材料", "Include %d selected sources"), n), false).FillWidth().Clicked() {
				*v = v.WithSources(s.selected())
			}
		}
		return
	}
	_, height := c.Size()
	h := min(max(64, height-401), 147, 35+float32(len(items))*34)
	ui.Column(c).FillWidth().Height(h).Shrink(0).Background(shelfTint(c)).Radius(8).Padding(5, 9).Children(func() {
		label := fmt.Sprintf(s.tr("随提示词保存 %d 项，本地文件只记路径", "Save %d sources. Local files by path only."), len(items))
		appText(c, label).Height(24).FontSize(12).TextColor(shelfAccent(c)).SingleLine().Tooltip(label)
		ui.Scroll(c).FillWidth().Grow(1).MinHeight(0).Children(func() {
			for _, part := range items {
				ui.Row(c).Key(part.ID).FillWidth().Height(34).AlignItems(ui.Center).Gap(8).Children(func() {
					icon, info := s.detail(part)
					glyph(c, icon, 15).TextColor(c.Theme().TextMuted)
					appText(c, part.Title()).Grow(1).MinWidth(0).SingleLine().FontSize(13).Tooltip(part.Title() + "\n" + info)
					if shelfIcon(c, "close-outline-regular", s.tr("取消附带 ", "Exclude ")+part.Title(), false).Size(24, 24).Clicked() {
						*v = v.WithSources(items.Remove([]string{part.ID}))
					}
				})
			}
		})
	})
}

func (s *shelfController) currentPreview() (shelf.Item, bool) {
	v, ok := s.book.Items.Get(s.previewID)
	if ok && s.previewPart != "" {
		return v.Sources().Get(s.previewPart)
	}
	return v, ok
}

func (s *shelfController) backFromPreview() {
	if s.previewPart != "" {
		s.previewPart = ""
	} else {
		s.previewID = ""
	}
	s.pictures.preview = shelfPicture{}
}

func (s *shelfController) preview(c *ui.Context) {
	v, ok := s.currentPreview()
	if !ok {
		s.backFromPreview()
		c.Invalidate()
		return
	}
	pocketHeaderRow(c).Children(func() {
		if shelfIcon(c, "chevron-left-outline-regular", s.tr("返回", "Back"), false).Clicked() {
			s.backFromPreview()
		}
		appText(c, v.Title()).FontSize(bodySize).FontWeight(600).Grow(1).MinWidth(0).SingleLine().Tooltip(v.Title())
	})
	ui.Column(c).FillWidth().Grow(1).MinHeight(0).Padding(0, 16, 16, 16).Gap(10).Children(func() {
		_, info := s.detail(v)
		appText(c, info).FillWidth().SingleLine().TextColor(c.Theme().TextMuted).FontSize(12)
		if len(v.Text) > shelfLongLine && len(v.Sources()) == 0 {
			s.longPreview(c, v)
		} else {
			ui.Scroll(c).Key(v.ID).FillWidth().Grow(1).MinHeight(0).Children(func() {
				if picture := s.picture(v, true); picture != nil {
					w, h := picture.Size()
					cw, ch := c.Size()
					im := ui.Image(c, picture).FillWidth().Height(min(ch-195, (cw-34)*float32(h)/float32(w))).Fit(ui.Contain).Radius(8)
					s.app.shelfSource(im, shelf.Collection{v})
				} else if v.Kind == shelf.Image {
					if s.pictures.preview.id == v.ID {
						appText(c, s.tr("图片无法预览，请检查文件位置和格式", "Preview unavailable. Check the file and format.")).FillWidth().Wrap().TextColor(c.Theme().TextMuted)
						if pocketButton(c, s.tr("重试", "Retry"), false).Margin(8, 0).Clicked() {
							s.pictures.preview = shelfPicture{}
						}
					} else {
						appText(c, s.tr("正在读取图片…", "Loading image…")).FontSize(13).TextColor(c.Theme().TextMuted)
					}
				}
				text := v.Text
				if v.IsFile() && v.Asset == "" {
					text = v.Path
				}
				if strings.TrimSpace(text) != "" {
					appText(c, text).FillWidth().Wrap().Selectable()
				}
				// Large prompts can have dozens of images. Inspect just the one
				// requested, and retain each original drag payload independently.
				for i, part := range v.Sources() {
					icon, info := s.detail(part)
					b := ui.ButtonBase(c).Key(part.ID).Label(s.tr("查看材料 ", "View source ")+part.Title()).Cursor(ui.CursorPointer).FillWidth().Height(55).Margin(8, 0, 0, 0).Padding(0, 10).Radius(10).Background(c.Theme().SurfaceHover)
					if b.Hovered() {
						b.Background(c.Theme().SurfacePressed)
					}
					s.app.shelfSource(b, shelf.Collection{part})
					b.Children(func() {
						ui.Row(c).Fill().AlignItems(ui.Center).Gap(8).Children(func() {
							glyph(c, icon, 17).TextColor(shelfAccent(c))
							ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
								appText(c, fmt.Sprintf("%d · %s", i+1, part.Title())).FontSize(13).FontWeight(500).SingleLine().FillWidth()
								appText(c, info).FontSize(12).TextColor(c.Theme().TextMuted).FillWidth().SingleLine()
							})
							glyph(c, "chevron-right-outline-regular", 15).TextColor(c.Theme().TextMuted)
						})
					})
					if b.Clicked() {
						s.previewPart = part.ID
					}
				}
			})
		}
		ui.Row(c).Gap(8).FillWidth().Children(func() {
			ui.Box(c).Grow(1)
			if pocketButton(c, s.tr("复制", "Copy"), false).Clicked() {
				s.copy(shelf.Collection{v})
			}
			if s.previewPart != "" || v.Kind == shelf.Session {
				if v.Origin.Session != "" && pocketButton(c, s.tr("回到来源", "Open source"), true).Clicked() {
					s.openOrigin(v)
				}
			} else if pocketButton(c, s.tr("编辑", "Edit"), true).Clicked() {
				s.editItem(v)
			}
		})
	})
}
