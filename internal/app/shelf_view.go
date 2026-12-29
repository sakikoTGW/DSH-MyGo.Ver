package app

import (
	"fmt"

	"dsh-mygo/internal/features/shelf"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type shelfTab int

const (
	shelfAll shelfTab = iota
	shelfPinned
	shelfPrompts
)

type shelfSurface struct {
	tab                                       shelfTab
	filter                                    shelfFilter
	search, question, hotkeyErr               string
	scroll                                    ui.ListState
	compact, wantFocus, findFocus, entryFocus bool
	searchOpen                                bool
	entry                                     *shelf.Item
	entryOriginal                             shelf.Item
	editPages                                 shelfEditPages
	review                                    bool
	reviewScroll                              ui.ListState
	previewID, previewPart                    string
	pictures                                  shelfPictures
}

func (s *shelfController) releaseViews() {
	s.previewID, s.previewPart = "", ""
	s.pictures = shelfPictures{}
	s.filter = shelfFilter{}
	s.scroll = ui.ListState{}
	s.findFocus, s.searchOpen = false, false
	s.review = false
	s.reviewScroll = ui.ListState{}
	// An unfinished note and a typed question survive closing the tool window.
}

func (s *shelfController) windowOptions(r mygo.Rectangle) mygo.WindowOptions {
	minW, minH := shelfMinWidth, shelfMinHeight
	fixed := !s.pocket.layout.Detached || s.compact || s.pocket.page != ""
	if fixed {
		minW, minH = min(pocketBarWidth, r.Width), shelfBarHeight
	}
	return mygo.WindowOptions{
		Title: "MyGo Pocket", Width: r.Width, Height: r.Height, X: r.X, Y: r.Y,
		MinWidth: minW, MinHeight: minH, DisableResize: fixed, SkipTaskbar: true,
		Frameless: true, Transparent: true, DisableShadow: true,
		DisableMaximize: true, Hidden: true, AlwaysOnTop: s.pocket.layout.Detached && s.book.Topmost,
		Content: ui.View(s.view).DeferGPU(),
	}
}

func (a *desktop) shelfCaption(c *ui.Context, colors titleStripColors) {
	title := "Pocket"
	hint := localizedText(c, "打开 Pocket，或拖入内容暂存", "Open Pocket or drop items here")
	s := a.shelf
	count := 0
	if s != nil {
		count = len(s.selection)
		if count > 0 {
			hint = fmt.Sprintf(s.tr("已选 %d 项 · 拖走整组，右键操作", "%d selected · Drag the group or right-click for actions"), count)
		}
	}
	// Keep Shift+Tab from an editor returning to the existing Edit trigger.
	// Shelf has a dedicated, rebindable application shortcut.
	b := ui.ButtonBase(c).Key("caption-shelf").TabStop(false).Height(28).Padding(0, 10).Radius(6).Label(title).Tooltip(hint).Cursor(ui.CursorPointer).TextColor(colors.label)
	if b.Hovered() {
		b.Tooltip(a.shortcutHint(c, hint, "mygo.shelf"))
	}
	a.measurePocketCaption(c, b)
	d, over, dropped := shelfDirectDrop(b, true)
	if count > 0 {
		a.shelfSource(b, s.selected())
		b.ContextMenu(func(m *ui.Menu) {
			if m.Item(s.tr("带来源放入草稿", "Quote in draft")).Chosen() {
				s.applySelection(shelfIntent{insert: true, quote: true})
			}
			if m.Item(s.tr("查看已选材料", "Review selection")).Chosen() {
				s.review = true
				s.pocket.page, s.compact = "", false
				s.show(true)
			}
			m.Separator()
			if m.Item(s.tr("取消全部选择", "Clear selection")).Chosen() {
				s.clearSelection()
			}
		})
	}
	visible := s != nil && s.pocketVisible()
	if b.Hovered() || over || visible {
		b.Background(colors.hover).TextColor(colors.hoverLabel)
	}
	if visible {
		s.pocketGlassJoint(c, b)
	}
	if over {
		b.Background(c.Theme().Accent).TextColor(c.Theme().AccentText)
	}
	b.Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
			pocketIcon(c, "shelf", 16)
			if w, _ := c.Size(); w > 620 {
				appText(c, title).FontSize(bodySize).FixedLineHeight(20)
			}
			if count > 0 {
				ui.Box(c).MinWidth(18).Height(18).Radius(9).Padding(0, 4).Center().Background(shelfTint(c)).Children(func() {
					appText(c, fmt.Sprint(count)).FontSize(12).FontWeight(600).TextColor(shelfAccent(c))
				})
			}
		})
	})
	if dropped {
		a.localShelf().gather(d)
	} else if b.Clicked() {
		a.localShelf().togglePocket()
	}
	a.shelfCaptionTargets(c, over, dropped)
}

func shelfIcon(c *ui.Context, name, label string, active bool) ui.Element {
	b := iconButton(c, name, label)
	if b.Pressed() {
		b.Background(c.Theme().SurfacePressed)
	}
	if active {
		b.TextColor(shelfAccent(c))
	}
	return b
}

func shelfAccent(c *ui.Context) ui.Color { return c.Theme().Accent }
func shelfTint(c *ui.Context) ui.Color   { return c.Theme().Accent.Alpha(.12) }

func shelfButton(c *ui.Context, label string, primary bool) ui.Element {
	b := ui.ButtonBase(c).Height(32).Padding(0, 12).Radius(smallRadius).Center().Cursor(ui.CursorPointer).Label(label)
	if primary {
		b.Background(c.Theme().Text).TextColor(c.Theme().Surface)
		if b.Pressed() {
			b.Opacity(.75)
		} else if b.Hovered() {
			b.Opacity(.85)
		}
	} else {
		b.Background(c.Theme().SurfaceHover)
		if b.Pressed() || b.Hovered() {
			b.Background(c.Theme().SurfacePressed)
		}
	}
	b.Children(func() { appText(c, label).FontSize(13).FontWeight(500).SingleLine() })
	return b
}

// Music progress and lyrics invalidate the window independently of the
// shell. Reuse its resolved palette until a real appearance input changes.
type pocketAppearance struct {
	system                        ui.Preferences
	scheme, palette, font, locale string
}

func (s *shelfController) pocketTheme(c *ui.Context) {
	a := s.app
	a.loadClientPreferences()
	a.ensureHostDisplayLoaded()
	font, _ := a.settings.drafts["ui-theme"]["textFontFamily"].(string)
	key := pocketAppearance{c.Preferences(), a.clientTheme(), a.hostDisplay.Palette, font, a.settings.locale}
	type palette struct {
		key   pocketAppearance
		theme *ui.Theme
	}
	last := ui.Local(c.Root(), "pocket.palette", func() palette { return palette{} })
	if last.theme != nil && key == last.key {
		c.SetTheme(last.theme)
		return
	}
	c.SetTheme(workbenchTheme)
	a.applyClientPreferences(c)
	a.applyHostDisplayPalette(c)
	if pocketGlassEnabled(c) {
		// This palette belongs only to the transparent tool window.
		t := *c.Theme()
		t.SurfaceHover = t.Text.Alpha(.075)
		t.SurfacePressed = t.Text.Alpha(.13)
		t.TextMuted = t.TextMuted.Mix(t.Text, .23)
		c.SetTheme(&t)
	}
	last.key, last.theme = key, c.Theme()
}

func (s *shelfController) view(c *ui.Context) {
	if s.closed {
		return
	}
	s.initPocket()
	s.pocketInput = pocketInputRect(ui.FocusedTextBounds(c), c.Zoom())
	defer s.pocket.rememberMusic()
	if due := s.pocket.saveAfter; !due.IsZero() {
		if delay := due.Sub(c.Now()); delay > 0 {
			c.After(delay)
		} else {
			s.flushPocketPosition()
		}
	}
	c.SetKeyboardCapture(func(input ui.InputEvent) bool {
		if input.Kind != ui.InputKeyDown || input.Composing {
			return false
		}
		ev := officialShortcutEventFromUI(input)
		if ev.Code == "" {
			ev.Code = officialShortcutForwardedCode(input.Key)
		}
		if ev.Code == "" || s.window == nil {
			return false
		}
		binding := s.app.shortcutBinding("mygo.shelf")
		if binding == nil || binding.SecondCode != "" {
			return false
		}
		event, err := normalizeOfficialShortcut(&officialShortcutBinding{Code: ev.Code, Modifiers: ev.Mods}, officialShortcutPlatform())
		if err != nil || !officialShortcutOverlap(binding, event) {
			return false
		}
		if !input.Repeat {
			s.togglePocket()
		}
		return true
	})
	// The folded window is shorter than its menu. Let the OS place it.
	c.SetMenuPresentation(ui.SystemMenus)
	s.pocketTheme(c)
	c.Root().Background(ui.Transparent).Font(c.Theme().Font).FontSize(c.Theme().FontSize).Lang(s.app.settings.locale)
	s.pictures.visible = 0
	s.samplePocketMusic(c)
	if !s.compact && s.pocket.page == "" {
		s.keys(c)
	} else if c.Shortcut(ui.Cmd, ui.KeyW) {
		s.hide()
	} else if c.Shortcut(0, ui.KeyEscape) {
		if s.pocket.lyricEditor != pocketLyricsOff {
			s.pocket.lyricEditor = pocketLyricsOff
		} else if s.pocket.editMix || s.pocket.artOpen {
			s.pocket.editMix, s.pocket.artOpen = false, false
		} else if b := s.pocket.browser; b != nil {
			s.musicBack(b)
		} else if s.pocket.deck {
			s.changePocketFace(facePlayer)
		} else if !s.compact && s.pocket.page == "music" {
			s.openPocket("home")
		} else {
			s.hide()
		}
	} else if !c.FocusTakesText() && !ui.ClipboardPasteOwned(c) && c.Shortcut(ui.Cmd, ui.KeyV) {
		s.paste(c)
	}
	if d := s.statusUntil.Sub(c.Now()); d > 0 && s.status != "" {
		c.After(d)
	}
	s.drawPocket(c)
	if s.pocket.prepareAfterEdit {
		s.prepareNextMusic()
	}
}
func (s *shelfController) drawPocketContent(c *ui.Context) {
	s.pocketFrame(c).Children(func() {
		if s.pocket.deck {
			s.pocketDeck(c)
			return
		}
		if s.pocket.mini {
			s.pocketMiniPlayer(c)
			return
		}
		if !s.compact && s.pocket.page == "music" {
			s.pocketPlayer(c)
			return
		}
		top := s.pocket.barTop
		if top {
			s.pocketBar(c)
		}
		if !s.compact && s.pocket.page != "home" {
			ui.Column(c).FillWidth().Grow(1).MinHeight(0).Children(func() { s.shelfBody(c) })
		}
		if !top {
			s.pocketBar(c)
		}
	})
}

func (s *shelfController) shelfBody(c *ui.Context) {
	switch {
	case s.entry == nil && s.previewID != "":
		s.preview(c)
	case s.entry == nil && s.review && len(s.selection) > 0:
		s.reviewSelection(c)
	default:
		if s.entry == nil {
			s.review = false
		}
		s.header(c)
		if s.entry != nil {
			s.editor(c)
		} else {
			s.library(c)
		}
	}
}

func (s *shelfController) keys(c *ui.Context) {
	if c.Shortcut(0, ui.KeyEscape) {
		switch {
		case s.entry != nil:
			if s.editedEntry() != s.entryOriginal {
				s.hide()
				return
			}
			s.finishEdit()
		case s.previewID != "":
			s.backFromPreview()
		case s.review:
			s.review = false
		case s.searchOpen || s.search != "":
			s.closeLibrarySearch()
		default:
			s.openPocket("home")
		}
		return
	}
	if c.Shortcut(ui.Cmd, ui.KeyW) {
		s.hide()
		return
	}
	if s.entry != nil || s.previewID != "" {
		return
	}
	if !s.compact {
		if c.Shortcut(ui.Cmd, ui.KeyF) {
			s.review = false
			s.findFocus = true
		}
		if c.Shortcut(ui.Cmd, ui.KeyN) {
			s.editPrompt("")
			return
		}
	}
	if c.FocusTakesText() || ui.ClipboardPasteOwned(c) {
		return
	}
	switch {
	case c.Shortcut(ui.Cmd, ui.KeyV):
		s.paste(c)
	case c.Shortcut(ui.Cmd, ui.KeyC):
		s.copy(s.selected())
	case c.Shortcut(ui.Cmd, ui.KeyZ):
		s.history(false)
	case c.Shortcut(ui.Cmd, ui.KeyY):
		s.history(true)
	case c.Shortcut(0, ui.KeyDelete):
		if len(s.selection) == 0 {
			return
		}
		if !s.review || s.compact {
			visible := s.visibleItems()
			for _, id := range s.selection {
				if _, shown := visible.Get(id); !shown || s.compact {
					s.review = true
					s.reviewScroll = ui.ListState{}
					if s.compact {
						s.later(func() { s.resize(false) })
					}
					s.report(s.tr("请核对已选内容，再按 Delete 移除", "Check the selection, then press Delete to remove"), false)
					return
				}
			}
		}
		s.remove(s.selection)
	}
}

func (s *shelfController) later(fn func()) {
	w := s.window
	if w == nil {
		return
	}
	go mygo.RunOnMain(func() {
		if !s.closed && s.window == w && !w.IsDestroyed() {
			fn()
		}
	})
}

func pocketHeaderRow(c *ui.Context) ui.Element {
	return ui.Row(c).FillWidth().Height(48).Shrink(0).Padding(0, 12).Gap(4).AlignItems(ui.Center).DragWindow()
}

func (s *shelfController) header(c *ui.Context) {
	pocketHeaderRow(c).Children(func() {
		library := s.entry == nil && s.previewID == "" && !s.review
		if library && (s.searchOpen || s.findFocus || s.search != "") {
			s.librarySearch(c)
			s.selectionSummary(c)
			return
		}
		name := s.pocketName(s.activePocketApp())
		if s.entry != nil {
			name = s.editorTitle()
		}
		label := s.tr("返回 Pocket", "Back to Pocket")
		back := ui.ButtonBase(c).Height(30).MinWidth(0).Padding(0, 8, 0, 6).Gap(10).Radius(8).
			Label(label).Tooltip(label).Cursor(ui.CursorPointer)
		arrow := c.Theme().TextMuted
		if back.Hovered() || back.FocusVisible() {
			back.Background(c.Theme().SurfaceHover)
			arrow = c.Theme().Text
		}
		if back.Pressed() {
			back.Background(c.Theme().SurfacePressed)
		}
		back.Children(func() {
			glyph(c, "chevron-left-outline-regular", 16).TextColor(arrow)
			appText(c, name).MinWidth(0).FontSize(bodySize).FontWeight(600).SingleLine()
		})
		if back.Clicked() {
			s.openPocket("home")
		}
		ui.Box(c).Grow(1)
		if library {
			s.selectionSummary(c)
			if shelfIcon(c, "search-outline-regular", s.tr("搜索", "Search"), false).Clicked() {
				s.findFocus = true
				c.AnimationFrame()
			}
			if s.tab == shelfAll && shelfIcon(c, "context-injection-outline-regular", s.tr("从剪贴板暂存", "Collect from clipboard")+"  Ctrl+V", false).Clicked() {
				s.paste(c)
			}
			if s.tab != shelfPinned && shelfIcon(c, "plus-outline-regular", s.tr("新建", "New"), false).Clicked() {
				if s.tab == shelfPrompts {
					s.editPrompt("")
				} else {
					s.editItem(shelf.Item{Kind: shelf.Text})
				}
			}
		}
	})
}

func (s *shelfController) options(m *ui.Menu) {
	if m.Item(s.tr("靠屏幕左边", "Dock left")).Chosen() {
		s.later(func() { s.dock(false) })
	}
	if m.Item(s.tr("靠屏幕右边", "Dock right")).Chosen() {
		s.later(func() { s.dock(true) })
	}
	m.Separator()
	if m.Item(s.tr("退出后保留所有内容", "Keep all items after exit")).Checked(s.book.KeepAll).Chosen() {
		s.preferences(!s.book.KeepAll, s.book.Topmost, s.book.Hotkey)
	}
	if m.Item(s.tr("全局快捷键", "Global shortcut") + "  " + shelfHotkey).Checked(s.book.Hotkey).Chosen() {
		s.preferences(s.book.KeepAll, s.book.Topmost, !s.book.Hotkey)
	}
	if s.entry != nil || s.previewID != "" {
		return
	}
	m.Separator()
	if m.Item(s.tr("撤销", "Undo") + "  Ctrl+Z").Disabled(!s.book.CanUndo()).Chosen() {
		s.history(false)
	}
	if m.Item(s.tr("重做", "Redo") + "  Ctrl+Y").Disabled(!s.book.CanRedo()).Chosen() {
		s.history(true)
	}
	var ids []string
	for _, v := range s.book.Items {
		if !v.Saved() {
			ids = append(ids, v.ID)
		}
	}
	if m.Item(s.tr("清除未固定的条目", "Clear unpinned items")).Disabled(len(ids) == 0).Chosen() {
		s.remove(ids)
	}
}

func (s *shelfController) statusLine(c *ui.Context) {
	label := s.tr("退出时清除未固定内容", "Unpinned items clear on exit")
	if s.book.KeepAll {
		label = s.tr("所有内容保留在本机", "All items kept on this device")
	}
	if s.tab == shelfPrompts {
		label = s.tr("提示词保存在本机", "Prompts are kept on this device")
	}
	problem := false
	switch {
	case s.loadErr != nil:
		label, problem = s.errorText(s.loadErr), true
	case s.busy:
		label = s.tr("正在读取…", "Reading…")
	case s.status != "" && c.Now().Before(s.statusUntil):
		label, problem = s.status, s.problem
	case s.hotkeyErr != "":
		label, problem = s.hotkeyErr, true
	}
	ui.Row(c).FillWidth().Height(32).Shrink(0).Padding(0, 14).AlignItems(ui.Center).Gap(6).Children(func() {
		l := appText(c, label).Tooltip(label).SingleLine().FontSize(12).TextColor(c.Theme().TextMuted).Grow(1).MinWidth(0)
		if problem {
			l.TextColor(c.Theme().Danger).Role(ui.RoleAlert)
		}
		if s.entry == nil && s.book.CanUndo() && s.undoNotice && c.Now().Before(s.statusUntil) {
			if pocketButton(c, s.tr("撤销", "Undo"), false).Height(24).Padding(0, 8).Clicked() {
				s.history(false)
			}
		}
	})
}
