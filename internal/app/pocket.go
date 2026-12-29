package app

import (
	"embed"
	"slices"
	"strings"
	"sync"
	"time"

	"dsh-mygo/internal/features/shelf"
	"github.com/egoist/mygo/ui"
)

//go:embed artwork/pocket/*.svg
var pocketArt embed.FS

var pocketIcons = sync.OnceValue(func() map[string]*ui.SVG {
	m := make(map[string]*ui.SVG)
	for _, key := range append(defaultPocketLayout().Apps, "netease", "qq") {
		data, _ := pocketArt.ReadFile("artwork/pocket/" + key + ".svg")
		m[key], _ = ui.ParseSVG(data)
	}
	return m
})

func pocketIcon(c *ui.Context, key string, size float32) ui.Element {
	if svg := pocketIcons()[key]; svg != nil {
		return ui.Image(c, svg).Size(size, size).Fit(ui.Contain).Shrink(0)
	}
	return glyph(c, "layers-outline-regular", size)
}

type pocketState struct {
	pocketPlacementState
	layout    pocketLayout
	layoutErr error
	page      string // Empty means the existing shelf library, editor, or preview.
	edits     map[string]pocketEdit
	pocketPlayerState
}

type pocketEdit struct {
	entry    *shelf.Item
	original shelf.Item
	pages    shelfEditPages
}

func (s *shelfController) initPocket() {
	p := &s.pocket
	if p.layout.Apps == nil {
		p.layout, p.layoutErr = s.files.loadPocketLayout()
		p.barTop = !p.layout.Detached
		if p.layoutErr != nil {
			s.report(s.errorText(p.layoutErr), true)
		}
	}
}

func (s *shelfController) setPocketLayout(l pocketLayout) {
	p := &s.pocket
	if p.layoutErr != nil {
		s.report(s.tr("无法保存常用栏，原配置已保留", "Couldn't save the dock. Original layout kept."), true)
		return
	}
	if err := s.files.savePocketLayout(l); err != nil {
		s.fail(err)
		return
	}
	resize := s.compact && len(p.layout.Dock) != len(l.Dock)
	p.layout = l
	if resize {
		s.later(s.fitPocket)
	}
	s.refresh()
}

func (s *shelfController) launchPocket() {
	s.initPocket()
	if !s.pocketVisible() {
		// Reopen at the bar, even when reusing a hidden app window.
		// show sizes the window before making it visible.
		s.selectPocketPage("home")
	}
	s.show(true)
}

func (s *shelfController) activePocketApp() string {
	if s.pocket.page != "" {
		return s.pocket.page
	}
	if s.tab == shelfPrompts {
		return "prompts"
	}
	if s.tab == shelfPinned {
		return "favorites"
	}
	return "shelf"
}

func (s *shelfController) pocketName(key string) string {
	switch key {
	case "shelf":
		return s.tr("暂存板", "Shelf")
	case "favorites":
		return s.tr("收藏夹", "Favorites")
	case "prompts":
		return s.tr("提示词", "Prompts")
	case "music":
		return s.tr("音乐", "Music")
	}
	return "Pocket"
}

func (s *shelfController) openPocket(key string) {
	if key != "home" && !slices.Contains(defaultPocketLayout().Apps, key) {
		return
	}
	if key == "music" && s.pocket.page == "home" {
		if s.pocket.path != "" {
			s.changePocketFace(facePlayer)
		} else {
			s.changePocketFace(faceQueue)
			s.discoverMusic()
		}
		return
	}
	if key == "home" && s.pocket.page == "music" {
		s.changePocketFace(faceTools)
		return
	}
	if s.window != nil && s.window.IsVisible() {
		if key == "home" && s.pocket.page != "home" {
			s.pocket.motion.start("fold")
			s.refresh()
			return
		}
		if s.pocket.page == "home" {
			s.pocket.motion.start("expand")
		}
	}
	s.selectPocketPage(key)
	s.later(s.fitPocket)
	s.refresh()
}

func (s *shelfController) selectPocketPage(key string) {
	s.pocket.closeBrowser()
	if s.pocket.stopDiscovery != nil {
		s.pocket.stopDiscovery()
		s.pocket.stopDiscovery = nil
	}
	if key != "music" {
		s.pocket.profiles = nil
	}
	s.finishPocketScrub(false)
	s.pocket.mini, s.pocket.deck = false, false
	s.pocket.editMix, s.pocket.focusMix, s.pocket.artOpen = false, false, false
	if s.entry != nil {
		if s.pocket.edits == nil {
			s.pocket.edits = make(map[string]pocketEdit)
		}
		s.pocket.edits[s.activePocketApp()] = pocketEdit{entry: s.entry, original: s.entryOriginal, pages: s.editPages}
		s.finishEdit()
		s.entryFocus = false
	}
	switch key {
	case "home", "music":
		if key == "music" {
			s.loadMusic()
		}
		s.pocket.page = key
	case "shelf", "favorites", "prompts":
		s.pocket.page = ""
		s.previewID, s.previewPart, s.search = "", "", ""
		s.searchOpen, s.findFocus = false, false
		s.review = false
		s.scroll = ui.ListState{}
		switch key {
		case "shelf":
			s.tab = shelfAll
		case "favorites":
			s.tab = shelfPinned
		case "prompts":
			s.tab = shelfPrompts
		}
		if edit, ok := s.pocket.edits[key]; ok {
			s.entry, s.entryOriginal, s.entryFocus = edit.entry, edit.original, true
			s.editPages = edit.pages
			delete(s.pocket.edits, key)
		}
	default:
		return
	}
	s.compact = key == "home" && s.pocket.layout.Folded
}

type pocketDrag struct {
	key  string
	dock bool
}

func (s *shelfController) dropPocketApp(key string, d shelfDrag) {
	switch key {
	case "music":
		s.take(d, shelfIntent{music: true})
	case "prompts":
		s.take(d, shelfIntent{makePrompt: true})
	case "favorites":
		s.take(d, shelfIntent{favorite: true})
	default:
		s.gather(d)
	}
}

func (s *shelfController) pocketPinMenu(m *ui.Menu, key string) {
	if slices.Contains(s.pocket.layout.Dock, key) {
		if m.Item(s.tr("移出常用栏", "Remove from dock")).Chosen() {
			s.setPocketLayout(s.pocket.layout.removeDock(key))
		}
	} else if m.Item(s.tr("放入常用栏", "Add to dock")).Chosen() {
		s.reorderPocket(key, "", true)
	}
}

func (s *shelfController) pocketLayoutVisible() pocketLayout {
	l := s.pocket.layout
	for _, k := range l.Dock {
		if id, item := strings.CutPrefix(k, "item:"); item {
			if _, ok := s.book.Items.Get(id); !ok {
				l = l.removeDock(k)
			}
		}
	}
	return l
}

func (s *shelfController) reorderPocket(key, target string, dock bool) {
	l := s.pocketLayoutVisible()
	if key == target {
		return
	}
	order := l.Apps
	if dock {
		order = l.Dock
	}
	// Moving forward places the dragged item after its target.
	i, j := slices.Index(order, key), slices.Index(order, target)
	if i >= 0 && j > i {
		target = ""
		if j+1 < len(order) {
			target = order[j+1]
		}
	}
	if !dock {
		s.setPocketLayout(l.moveApp(key, target))
		return
	}
	next, ok := l.moveDock(key, target)
	if !ok {
		s.report(s.tr("常用栏已满，右键可移出", "Dock full. Right-click to remove an item."), true)
		return
	}
	if id, item := strings.CutPrefix(key, "item:"); item {
		v, exists := s.book.Items.Get(id)
		if !exists {
			return
		}
		if !v.Saved() {
			v.Pinned = true
			updated, err := s.book.Items.Replace(v)
			if err != nil {
				s.fail(err)
				return
			}
			if !s.change(updated) {
				return
			}
		}
	}
	s.setPocketLayout(next)
}

func (s *shelfController) pocketBar(c *ui.Context) {
	s.pocketBarFace(c, !s.compact && s.pocket.page != "home", s.compact)
}

// Only the bare surface moves the window. Child controls keep their own
// gestures, and a second press on this fixed-size window must not maximize it.
func pocketWindowHandle(area ui.Element) {
	area.Cursor(ui.CursorGrab).DragWindow().WindowDoubleClicked()
}

func pocketBarTip(c *ui.Context, b ui.Element, text string) {
	// MyGo places tooltips inside the window. On the single-row bar there
	// is no space above or below the button, so keep only its description.
	if _, height := c.Size(); height < 2*shelfBarHeight {
		b.Description(text)
		return
	}
	b.Tooltip(text)
}

func pocketBarControl(c *ui.Context, icon, label string) ui.Element {
	// An empty initial label prevents shelfIcon from creating its own tip.
	b := shelfIcon(c, icon, "", false).Label(label).DragWindow()
	pocketBarTip(c, b, label)
	return b
}

func pocketShortcutWidth(count int) float32 {
	if count == 0 {
		count = 2 // Empty dock still has a drop target.
	}
	return float32(pocketBarControls+count*pocketCellWidth-pocketGripWidth-pocketBarTail) / float32(count)
}

func (s *shelfController) pocketBarFace(c *ui.Context, open, dock bool) {
	p := &s.pocket
	row := ui.Row(c).FillWidth().Height(shelfBarHeight).Shrink(0).AlignItems(ui.Center).Padding(0, pocketBarRightPad, 0, 0)
	pocketWindowHandle(row)
	if open {
		row.BorderColor(pocketRule(c))
		if p.barTop {
			row.BorderWidth(0, 0, .5, 0)
		} else {
			row.BorderWidth(.5, 0, 0, 0)
		}
	}
	row.ContextMenu(s.pocketMenu)
	row.Children(func() {
		s.pocketGrip(c)
		// Keep shortcuts anchored while the window controls track the right edge.
		if p.alignRight {
			ui.Box(c).Grow(1)
		}
		l := s.pocketLayoutVisible()
		keys := l.Apps
		if dock {
			keys = l.Dock
		}
		cellWidth := pocketShortcutWidth(len(keys))
		if open {
			if p.motion.kind == "fold" || p.motion.kind == "expand" {
				cellWidth += (pocketOpenCellWidth - cellWidth) * p.motion.drawer
			} else {
				cellWidth = pocketOpenCellWidth
			}
			// The native panel can be clamped below the preferred width.
			// Keep both window controls in bounds on that smaller surface.
			width, _ := c.Size()
			slots := len(keys)
			if slots > 0 && width > pocketGripWidth+pocketBarTail {
				cellWidth = min(cellWidth, (width-pocketGripWidth-pocketBarTail)/float32(slots))
			}
		}
		zoneWidth := float32(len(keys)) * cellWidth
		if len(keys) == 0 {
			zoneWidth = 2 * cellWidth
		}
		zone := ui.Row(c).Width(zoneWidth).Height(shelfBarHeight - 4).AlignItems(ui.Center).Justify(ui.Center)
		d, over, dropped := shelfDirectDrop(zone, true)
		if over {
			zone.Background(shelfTint(c)).Radius(settingsMenuRowRadius)
		}
		if dropped {
			s.dropPocketPin(d)
		}
		zone.Children(func() {
			if len(keys) == 0 {
				appText(c, s.tr("拖到这里固定", "Drop here to pin")).FontSize(12).TextColor(c.Theme().TextMuted)
			}
			hot, selected := -1, -1
			for i, key := range keys {
				if open && !dock && s.activePocketApp() == key {
					selected = i
				}
				if s.pocketShortcut(c, key, dock, keys, cellWidth) {
					hot = i
				}
			}
			if hot < 0 {
				hot = selected
			}
			// The lens is one continuous surface under the glyphs. It follows
			// focus across stable targets and doesn't add a frame when idle.
			if hot >= 0 && !p.moving && p.motion.drag.key == "" && p.motion.nextDrag.key == "" {
				offset := (float32(hot) + .5) * cellWidth
				x := offset
				if p.motion.kind != "fold" && p.motion.kind != "expand" && !c.Preferences().ReduceMotion {
					x = zone.AnimateTo("lens", offset, ui.Animation{Duration: 135 * time.Millisecond, Ease: pocketShift.at})
				}
				lensWidth := min(float32(36), cellWidth)
				lens := ui.Box(c).Absolute().Left(x-lensWidth/2).Top(4).Size(lensWidth, 32).Radius(16).PassThrough()
				if p.motion.kind == "fold" || p.motion.kind == "expand" {
					lens.Opacity(p.motion.drawer)
				}
				if c.Preferences().HighContrast || c.Preferences().ReduceTransparency {
					lens.Background(c.Theme().SurfacePressed)
				} else {
					pocketGlassLens(c, lens, false)
				}
			}
		})
		if !p.alignRight {
			ui.Box(c).Grow(1)
		}
		ui.Box(c).Width(1).Height(16).Shrink(0).Margin(0, pocketDividerGap).Background(c.Theme().TextMuted.Alpha(.23))
		tip, icon := s.tr("常用栏", "Dock"), "pin-outline-regular"
		if dock {
			tip, icon = s.tr("所有应用", "All apps"), "layers-outline-regular"
		}
		if open {
			tip, icon = s.tr("收起", "Collapse"), "chevron-down-outline-regular"
			if p.barTop {
				icon = "chevron-up-outline-regular"
			}
		}
		swap := pocketBarControl(c, icon, tip)
		swap.ContextMenu(s.pocketMenu)
		// A real target even when the user's dock is not showing.
		if move, ok := ui.Drop[pocketDrag](swap); ok {
			s.reorderPocket(move.key, "", true)
		}
		if _, ok := ui.DragOver[pocketDrag](swap); ok {
			swap.Background(shelfTint(c))
		}
		if swap.Clicked() {
			if open {
				s.openPocket("home")
			} else {
				s.resize(!dock)
			}
		}
		if pocketBarControl(c, "close-outline-regular", s.pocketCloseLabel()).Clicked() {
			s.hide()
		}
	})
}

func (s *shelfController) pocketGrip(c *ui.Context) {
	col := ui.Box(c).Size(pocketGripWidth, shelfBarHeight).Shrink(0).Center().Label(s.tr("移动 Pocket", "Move Pocket"))
	pocketWindowHandle(col)
	color := c.Theme().TextMuted.Alpha(.67)
	tip := s.tr("拖出为悬浮窗 · 右键选项", "Drag to detach · Right-click for options")
	if s.pocket.layout.Detached {
		tip = s.tr("拖回 Pocket 按钮下方接回 · 右键选项", "Drag below Pocket to dock · Right-click for options")
	}
	if col.Hovered() {
		color = c.Theme().Text
	}
	if c.Now().Before(s.statusUntil) && s.status != "" {
		tip = s.status
		color = shelfAccent(c)
		if s.problem {
			color = c.Theme().Danger
		}
	}
	if !s.pocket.moving {
		pocketBarTip(c, col, tip)
	}
	col.Children(func() {
		ui.Row(c).Center().Gap(2).Children(func() {
			for range 2 {
				ui.Column(c).Gap(2).Children(func() {
					for range 3 {
						ui.Box(c).Size(2, 2).Radius(1).Background(color)
					}
				})
			}
		})
	})
}

func (s *shelfController) dropPocketPin(d shelfDrag) {
	if len(d.items) == 1 && d.items[0].ID != "" {
		if _, known := s.book.Items.Get(d.items[0].ID); known {
			s.reorderPocket("item:"+d.items[0].ID, "", true)
			return
		}
	}
	s.take(d, shelfIntent{dock: true})
}

func (s *shelfController) pocketReorderTarget(slot ui.Element, key string, dock bool) bool {
	if move, ok := ui.Drop[pocketDrag](slot); ok && move.dock == dock {
		s.reorderPocket(move.key, key, dock)
		return true
	}
	if move, ok := ui.DragOver[pocketDrag](slot); ok && move.dock == dock {
		s.pocket.motion.nextTarget = key
		return true
	}
	return false
}

func (s *shelfController) pocketShortcut(c *ui.Context, key string, dock bool, keys []string, cellWidth float32) bool {
	hot := false
	slot := ui.Box(c).Key(key).ZIndex(1).Height(40).Width(cellWidth).Shrink(1).MinWidth(0).Center()
	reordering := s.pocketReorderTarget(slot, key, dock)
	slot.Children(func() {
		id, item := strings.CutPrefix(key, "item:")
		v, _ := s.book.Items.Get(id)
		name := s.pocketName(key)
		if item {
			name = v.Title()
		}
		label := name
		if dock {
			label = s.tr("常用 · ", "Dock · ") + label
		}
		active := !dock && s.activePocketApp() == key
		if active {
			name = s.tr("收起", "Collapse ") + name
			label = name
		}
		b := ui.ButtonBase(c).Key("shortcut-" + key).Row().Width(min(cellWidth, max(float32(30), cellWidth-2))).Height(34).Center().Radius(16).Label(label).Cursor(ui.CursorPointer).Drag(pocketDrag{key: key, dock: dock})
		b.ContextMenu(func(m *ui.Menu) { s.pocketPinMenu(m, key) })
		// A shelf drag and a reorder have different payloads. Register
		// them on child and parent so neither steals the other's drop.
		d, over, drop := shelfDirectDrop(b, true)
		if drop {
			if !dock {
				s.dropPocketApp(key, d)
			} else {
				s.dropPocketPin(d)
			}
		}
		if over && !dock {
			switch key {
			case "shelf":
				name = s.tr("松开暂存", "Release to collect")
			case "favorites":
				name = s.tr("松开收藏", "Release to save")
			case "prompts":
				name = s.tr("松开新建提示词", "Release to create prompt")
			case "music":
				name = s.tr("松开播放", "Release to play")
			}
		}
		if key == "music" && s.pocket.path != "" && !active {
			name = s.pocket.current.Title
		}
		hot = b.Hovered() || b.FocusVisible() || over || reordering
		pocketBarTip(c, b, name)
		b.TextColor(c.Theme().Text.Mix(c.Theme().TextMuted, .24))
		if hot || active {
			b.TextColor(c.Theme().Text)
		}
		if b.Pressed() && !c.Preferences().ReduceMotion {
			b.Scale(.93, .93)
		}
		face := s.pocket.motion.shortcut(c, b, keys, key, dock, cellWidth)
		face.Children(func() {
			switch {
			case item && v.Kind == shelf.Prompt:
				glyph(c, "sparkle-regular", 16)
			case item:
				if pic := s.picture(v, false); pic != nil {
					ui.Image(c, pic).Size(26, 26).Radius(8).Fit(ui.Cover)
				} else {
					icon, _ := s.detail(v)
					glyph(c, icon, 16)
				}
			case key == "music" && s.pocket.motion.flowsToPlayer():
				// The shared signal is painted over both faces.
			case key == "music" && s.pocket.playing:
				s.pocketLevels(c)
			case dock && key == "music" && s.pocket.path != "":
				s.pocketTransportIcon(c, 20)
			default:
				pocketIcon(c, key, 21)
			}
		})
		if !b.Clicked() || drop || reordering {
			return
		}
		switch {
		case active:
			s.openPocket("home")
		case item && v.Kind == shelf.Prompt:
			s.usePrompt(v)
		case item && pocketAudioFile(v.Path):
			s.playPocketMusic(v.Path)
		case item && v.Origin.Session != "":
			s.openOrigin(v)
		case item:
			s.openPocket("shelf")
			s.previewID = v.ID
		case dock && key == "music" && s.pocket.path != "":
			s.changePocketFace(facePlayer)
		default:
			s.openPocket(key)
		}
	})
	return hot
}

func (s *shelfController) pocketLevels(c *ui.Context) {
	p := &s.pocket
	if p.desktopLyrics == pocketLyricsStage && p.playing && !c.Preferences().ReduceMotion && !c.Preferences().HighContrast {
		ink := p.album.ink(c)
		ui.Box(c).Size(18, 20).Draw(func(g *ui.Painter, r ui.Rect) {
			beat := p.liveBeat(g.Now())
			if beat.power > 0 && g.Accelerated() {
				g.AnimationFrameRate(24)
			}
			for i, h := range [...]float32{7, 14, 19, 12, 6} {
				h = h*(.78+.22*beat.attack) + beat.attack*float32((i+1)%3)*2
				g.Fill(ui.Rect{X: r.X + float32(i*4), Y: r.Y + (r.H-h)/2, W: 2, H: h}, ink, 1)
			}
		})
		return
	}
	ui.Row(c).AlignItems(ui.Center).Gap(2).Children(func() {
		for _, h := range []float32{7, 14, 19, 12, 6} {
			ui.Box(c).Width(2).Height(h).Radius(1).Background(c.Theme().Text)
		}
	})
}

func (s *shelfController) pocketMenu(m *ui.Menu) {
	detached := s.pocket.layout.Detached
	action := s.tr("取下为悬浮窗", "Detach Pocket")
	if detached {
		action = s.tr("接回标题栏", "Dock below title bar")
	}
	if m.Item(action).Chosen() {
		s.later(func() { s.setPocketDetached(!detached) })
	}
	if detached && m.Item(s.tr("置顶窗口", "Always on top")).Checked(s.book.Topmost).Chosen() {
		s.later(func() { s.preferences(s.book.KeepAll, !s.book.Topmost, s.book.Hotkey) })
	}
	if s.compact || s.pocket.page != "home" {
		if m.Item(s.tr("返回 Pocket", "Back to Pocket")).Chosen() {
			if s.compact {
				s.resize(false)
			} else {
				s.openPocket("home")
			}
		}
	}
	if s.pocket.page == "home" || s.compact {
		if s.compact {
			for _, k := range s.pocket.layout.Apps {
				if m.Item(s.pocketName(k)).Chosen() {
					s.openPocket(k)
				}
			}
		}
		if m.Item(s.tr("全局快捷键", "Global shortcut") + "  " + shelfHotkey).Checked(s.book.Hotkey).Chosen() {
			s.preferences(s.book.KeepAll, s.book.Topmost, !s.book.Hotkey)
		}
	} else if s.pocket.page == "" {
		s.options(m)
	}
	m.Separator()
	if s.pocket.path != "" {
		if m.Item(s.tr("桌面歌词 · ", "Desktop lyrics · ") + s.lyricModeName(s.pocket.desktopLyrics)).Checked(s.pocket.desktopLyrics != pocketLyricsOff).Chosen() {
			s.toggleDesktopLyrics()
		}
		if m.Item(s.tr("调整桌面歌词", "Adjust desktop lyrics")).Chosen() {
			if !s.pocket.deck {
				s.changePocketFace(faceDeck)
			}
			s.openLyricControls()
		}
		if m.Item(s.tr("停止音乐", "Stop music")).Chosen() {
			s.stopPocketMusic()
		}
		m.Separator()
	}
	if m.Item(s.pocketCloseLabel() + "  Ctrl+W").Chosen() {
		s.hide()
	}
}
