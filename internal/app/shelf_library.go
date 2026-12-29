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
	query := strings.ToLower(strings.TrimSpace(s.search))
	for _, v := range items {
		if (s.tab == shelfPrompts) != (v.Kind == shelf.Prompt) || s.tab == shelfPinned && !v.Pinned {
			continue
		}
		if v.Matches(query) || materialSourceMatches(v.Origin, query) {
			f.rows = append(f.rows, v)
		}
	}
	return f.rows
}

// The conversation title is already indexed by Item.Matches. Search the
// visible speaker and turn in either language, without exposing internal IDs.
func materialSourceMatches(o shelf.Origin, query string) bool {
	if o.Role == "" && o.Turn <= 0 {
		return false
	}
	o.Conversation = ""
	return strings.Contains(o.Label(false), query) || strings.Contains(strings.ToLower(o.Label(true)), query)
}

func (s *shelfController) closeLibrarySearch() {
	s.searchOpen, s.findFocus, s.search = false, false, ""
	s.scroll = ui.ListState{}
}

func (s *shelfController) librarySearch(c *ui.Context) {
	s.searchOpen = true
	find := s.tr("搜索内容和来源", "Search items and sources")
	input := pocketInput(c, &s.search).Grow(1).MinWidth(0).Height(32).Label(find).Placeholder(find).FontSize(metaSize)
	if s.findFocus {
		input.Focus()
		s.findFocus = false
	}
	if input.Changed() {
		s.scroll = ui.ListState{}
	}
	if shelfIcon(c, "close-outline-regular", s.tr("关闭搜索", "Close search"), false).Clicked() {
		s.closeLibrarySearch()
	}
}

func (s *shelfController) selectionSummary(c *ui.Context) {
	if len(s.selection) != 0 {
		label := fmt.Sprintf(s.tr("已选 %d", "%d selected"), len(s.selection))
		ui.Row(c).Shrink(0).Gap(2).AlignItems(ui.Center).Children(func() {
			b := ui.ButtonBase(c).Label(label).Tooltip(s.tr("查看、排序或拖出已选内容", "Review, reorder or drag your selection")).Cursor(ui.CursorPointer).TextColor(shelfAccent(c)).Height(28).Center()
			b.Children(func() { appText(c, label).FontSize(12).SingleLine() })
			s.app.shelfSource(b, s.selected())
			shelfObserveActionDrag(c, b)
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
}

func (s *shelfController) library(c *ui.Context) {
	rows := s.visibleItems()
	zone := ui.Column(c).FillWidth().Grow(1).MinHeight(0).Padding(10, 12)
	d, over, dropped := shelfDrop(zone, true)
	// Items already in this library can move to an action or a prompt, but
	// dropping them back in the list does nothing. Do not invite that drop.
	accept := len(d.items) == 0 || d.items[0].ID == ""
	if over && accept {
		shelfActionDragState(c).active = true
		zone.Background(c.Theme().SurfaceHover).Radius(9)
	}
	zone.Children(func() {
		if len(rows) == 0 {
			s.empty(c, over && accept)
			return
		}
		s.scroll.Key = func(i int) any { return rows[i].ID }
		ui.List(c, &s.scroll, len(rows), func(i int) { s.itemRow(c, rows[i]) }).Grow(1).FillWidth().MinHeight(0)
	})
	if dropped && accept {
		s.take(d, shelfIntent{favorite: s.tab == shelfPinned, makePrompt: s.tab == shelfPrompts, gather: s.tab == shelfAll})
	}
	if s.loadErr != nil || s.busy || s.hotkeyErr != "" || (s.status != "" && c.Now().Before(s.statusUntil)) {
		s.statusLine(c)
	}
	if len(s.selection) > 0 || s.question != "" || shelfActionDragging(c) {
		s.actions(c)
	}
}

func (s *shelfController) empty(c *ui.Context, over bool) {
	ui.Column(c).Fill().Center().Gap(12).Children(func() {
		label := s.tr("拖入消息、图片或文件", "Drop messages, images or files")
		searching := strings.TrimSpace(s.search) != ""
		switch {
		case searching:
			label = s.tr("没有匹配的内容", "No matches")
		case s.tab == shelfPinned:
			label = s.tr("拖入想收藏的内容", "Drop something to keep")
		case s.tab == shelfPrompts:
			label = s.tr("拖入文字，或点 + 新建", "Drop text or select + to write")
		}
		ink := c.Theme().TextMuted
		if over {
			label = s.tr("松开添加", "Release to add")
			ink = shelfAccent(c)
		}
		if !over && searching {
			glyph(c, "search-outline-regular", 26).TextColor(ink)
		} else {
			pocketIcon(c, s.activePocketApp(), 32).TextColor(ink)
		}
		appText(c, label).FontSize(metaSize).TextColor(ink)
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
	if v.Kind == shelf.Prompt {
		s.promptLibraryRow(c, v)
		return
	}
	index := slices.Index(s.selection, v.ID)
	jump := s.tab == shelfPinned && v.Origin.Session != ""
	height := float32(58)
	if v.Kind == shelf.Image {
		height = 72
	}
	row := ui.Row(c).FillWidth().Height(height).Padding(0, 4, 0, 8).Radius(11).AlignItems(ui.Center).Gap(2)
	title, icon, info := s.materialRowText(row, v)
	// The numbered marker already carries selection and its order. Keep
	// the row itself available for pointer and keyboard feedback.
	if row.Hovered() {
		row.Background(c.Theme().SurfaceHover)
	}
	menu := func(m *ui.Menu) {
		label := s.tr("固定", "Pin")
		if v.Pinned {
			label = s.tr("取消固定", "Unpin")
		}
		if m.Item(label).Chosen() {
			s.pin(v)
		}
		s.itemMenu(m, v)
	}
	row.Children(func() {
		verb := s.tr("选择", "Select")
		if jump {
			verb = s.tr("回到来源对话", "Open source conversation")
			if v.Origin.Job != "" {
				verb = s.tr("回到后台任务", "Return to background job")
			}
		} else if index >= 0 {
			verb = s.tr("取消选择", "Deselect")
		}
		b := ui.ButtonBase(c.Key("material")).Grow(1).MinWidth(0).Height(height - 4).Cursor(ui.CursorPointer).
			Label(verb + " " + title).Description(info).Radius(8)
		if b.Pressed() && !b.Dragging() {
			b.Background(c.Theme().SurfacePressed)
		} else if b.FocusVisible() {
			b.Background(shelfTint(c))
		}
		if !jump {
			b.Role(ui.RoleCheckBox).Checked(index >= 0)
		}
		batch := shelf.Collection{v}
		if index >= 0 && len(s.selection) > 1 {
			batch = s.selected()
		}
		s.app.shelfSource(b, batch)
		shelfObserveActionDrag(c, b)
		b.ContextMenu(menu)
		b.Children(func() {
			ui.Row(c).Fill().AlignItems(ui.Center).Gap(10).Children(func() {
				s.materialIcon(c, v, icon)
				ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
					if jump && s.favoriteSource(c, v, title, info) {
						label := appText(c, title).FillWidth().SingleLine().FontSize(13).TextColor(c.Theme().TextMuted).Tooltip(title)
						if v.IsReference() {
							label.TruncateMiddle()
						}
						return
					}
					name := appText(c, title).FontSize(14).FontWeight(500).FillWidth().FixedLineHeight(20).Tooltip(title)
					if info == "" && !v.IsReference() {
						name.Wrap().MaxLines(2)
					} else {
						name.SingleLine()
						if v.IsReference() {
							name.TruncateMiddle()
						}
					}
					if info != "" {
						sub := appText(c, info).FontSize(13).TextColor(c.Theme().TextMuted).FillWidth().SingleLine().Tooltip(info)
						if v.IsFile() && v.Path != "" && (info == v.Path || info == filepath.Dir(v.Path)) {
							sub.TruncateStart()
						}
					}
				})
				if n := len(v.Sources()); n > 0 {
					s.materialAttachments(c, b, n)
				}
				// A fixed slot keeps the thumbnail and text still when selected.
				ui.Box(c).Size(22, 22).Center().Shrink(0).Children(func() {
					switch {
					case index >= 0:
						ui.Box(c).Fill().Radius(11).Center().Background(c.Theme().Text).Children(func() {
							appText(c, fmt.Sprint(index+1)).FontSize(12).FontWeight(600).TextColor(c.Theme().Surface)
						})
					case jump:
						glyph(c, "chevron-right-outline-regular", 14).TextColor(c.Theme().TextMuted)
					case v.Pinned && s.tab != shelfPinned:
						glyph(c, "pin-fill-regular", 14).TextColor(c.Theme().TextMuted)
					}
				})
			})
		})
		if b.Clicked() {
			if jump {
				s.openOrigin(v)
			} else {
				s.toggle(v.ID)
			}
		}
		shelfIcon(c.Key("more"), "ellipsis-outline-regular", s.tr("更多操作", "More actions"), false).Description(title).Menu(menu)
	})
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
			s.editPromptWithFiles(v)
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
	s.editPromptWithFiles(shelf.Item{Text: text})
}
func (s *shelfController) editPromptWithFiles(v shelf.Item) {
	s.editItem(shelf.Item{Kind: shelf.Prompt, Name: shelf.Preview(v.Text, 24), Text: v.Text}.WithSources(v.Sources()))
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
	if v.Kind == shelf.Text && v.Origin.Job == "" {
		return s.tr("编辑便签", "Edit note")
	}
	return s.tr("编辑条目", "Edit item")
}

func shelfMarkdown(v shelf.Item) bool {
	return v.Kind == shelf.Prompt || v.Kind == shelf.Text && v.Origin.Job == "" && len(v.Text) <= shelf.MaxPrompt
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
		// Keep the active buffer, caret and undo history even if a paste
		// takes a short note past the threshold for the paged editor.
		if s.editPages.live != nil || len(s.editPages.parts) == 0 && shelfMarkdown(*v) {
			body = s.promptEditorView(c, v)
		} else if !v.IsFile() {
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
		if prompt || v.Kind == shelf.Text && v.Origin.Job == "" {
			s.editorDrop(c, body, v)
		}
		if prompt {
			s.promptSources(c, v)
		} else if items := v.Sources(); len(items) > 0 {
			s.promptAttachments(c, items, v)
		}
		if s.problem && s.status != "" {
			appText(c, s.status).FillWidth().Wrap().MaxLines(2).TextColor(c.Theme().Danger).FontSize(12)
		}
		composing := s.editPages.live != nil && s.editPages.live.state.Composing()
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			if !prompt {
				ui.Checkbox(c, &v.Pinned, s.tr("固定到本机", "Pin"))
			} else if !s.editPages.live.hasSlot {
				if pocketButton(c, s.tr("插入材料标记", "Insert slot"), false).Tooltip(s.tr("没有标记时，材料放在末尾。", "Without a slot, sources appear at the end.")).KeepFocus().Disabled(composing).Clicked() {
					s.editPages.live.insertSlot(v)
					body.Focus()
				}
			}
			ui.Box(c).Grow(1)
			if pocketButton(c, s.tr("取消", "Cancel"), false).Clicked() {
				s.finishEdit()
				s.status = ""
				return
			}
			if pocketButton(c, s.tr("保存", "Save"), true).Disabled(composing || s.busy).Clicked() && s.saveEntry(s.editedEntry()) {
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
				*v = v.WithSources(s.selected().ExpandNotes())
			}
		}
		return
	}
	s.promptAttachments(c, items, v)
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
		// A prompt's detail is an excerpt of the raw template. Don't repeat
		// it above the formatted document.
		if !shelfMarkdown(v) {
			if _, info := s.detail(v); info != "" {
				appText(c, info).FillWidth().SingleLine().TextColor(c.Theme().TextMuted).FontSize(12)
			}
		}
		if shelfMarkdown(v) {
			promptMarkdown(c, v.Text)
		} else if len(v.Text) > shelfLongLine {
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
			})
		}
		if items := v.Sources(); len(items) > 0 {
			s.promptAttachments(c, items, nil)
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
