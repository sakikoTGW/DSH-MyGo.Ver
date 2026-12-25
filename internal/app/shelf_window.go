package app

import (
	"errors"
	"os"
	"path/filepath"
	"time"

	"dsh-mygo/internal/features/shelf"
	"github.com/egoist/mygo"
)

const (
	shelfHotkey    = "Ctrl+Alt+Shift+B"
	shelfWidth     = 366
	shelfHeight    = 486
	shelfMinWidth  = 366
	shelfMinHeight = 435
	shelfBarHeight = 44
	// Native bounds stay fixed as the grip takes space from the shortcuts.
	pocketCellWidth     = 40
	pocketBarControls   = 94
	pocketBarWidth      = pocketBarControls + 4*pocketCellWidth
	pocketGripWidth     = 32
	pocketBarRightPad   = 7
	pocketDividerGap    = 3
	pocketBarTail       = 1 + 2*pocketDividerGap + 2*28 + pocketBarRightPad
	pocketOpenCellWidth = 52
	pocketMusicHeight   = 438
	pocketImportHeight  = 282
)

// One registration per main application. Reading the opt-in flag never
// delays the first frame or creates a window at startup.
func (a *desktop) installShelf() {
	a.installPocketFollow()
	w := a.window
	w.OnClosed(func() {
		if s := a.shelf; s != nil {
			if s.hotkey {
				mygo.GlobalShortcut.Unregister(shelfHotkey)
				s.hotkey = false
			}
			if s.window != nil && !s.window.IsDestroyed() {
				s.window.Destroy()
			}
		}
	})
	if a.stateDir == "" {
		return
	}
	path := filepath.Join(a.stateDir, "shelf", "library.json")
	go func() {
		info, err := os.Lstat(path)
		files := shelfFiles{dir: filepath.Dir(path)}
		if err != nil || !info.Mode().IsRegular() || !files.safeLayout() {
			return
		}
		f, err := os.Open(path)
		if err != nil {
			return
		}
		enabled := shelf.StartupHotkey(f)
		_ = f.Close()
		if !enabled {
			return
		}
		w.Update(func() {
			if w.IsDestroyed() || a.ctx != nil && a.ctx.Err() != nil {
				return
			}
			s := a.localShelf()
			if s.book.Hotkey && !s.hotkey {
				if err := s.registerHotkey(); err != nil {
					s.hotkeyErr = err.Error()
				}
			}
		})
	}()
}

func (s *shelfController) registerHotkey() error {
	if s.hotkey {
		return nil
	}
	binding, _ := normalizeOfficialShortcut(&officialShortcutBinding{Code: "KeyB", Modifiers: []string{"control", "shift", "alt"}}, officialShortcutPlatform())
	for _, row := range s.app.shortcutRows() {
		if row.ID != "mygo.shelf" && officialShortcutOverlap(binding, row.Binding) {
			return errors.New(s.tr("此组合已分配给其他应用内命令", "Shortcut already assigned in MyGo"))
		}
	}
	if err := mygo.GlobalShortcut.Register(shelfHotkey, func() {
		if !s.closed && s.app.window != nil && !s.app.window.IsDestroyed() {
			s.togglePocket()
		}
	}); err != nil {
		return errors.New(s.tr("全局快捷键已被占用或不可用", "Global shortcut is unavailable"))
	}
	s.hotkey = true
	s.hotkeyErr = ""
	return nil
}

func (s *shelfController) preferences(keep, top, hotkey bool) {
	was := s.hotkey
	if hotkey && !was && !s.book.Hotkey {
		if err := s.registerHotkey(); err != nil {
			s.fail(err)
			return
		}
	}
	if err := s.book.Preferences(keep, top, hotkey); err != nil {
		if !was && s.hotkey {
			mygo.GlobalShortcut.Unregister(shelfHotkey)
			s.hotkey = false
		}
		s.fail(err)
		return
	}
	if !hotkey && was {
		mygo.GlobalShortcut.Unregister(shelfHotkey)
		s.hotkey = false
	}
	if !hotkey {
		s.hotkeyErr = ""
	}
	if s.window != nil && s.pocket.layout.Detached && s.window.IsAlwaysOnTop() != top {
		s.window.SetAlwaysOnTop(top)
	}
	s.refresh()
}

func shelfPlacement(saved, main, area mygo.Rectangle, compact bool) mygo.Rectangle {
	if area.Width <= 0 || area.Height <= 0 {
		area = main
	}
	if saved.Width < shelfMinWidth || saved.Height < shelfMinHeight {
		saved = mygo.Rectangle{X: main.X + main.Width - shelfWidth - 24, Y: main.Y + 80, Width: shelfWidth, Height: shelfHeight}
		// Prefer an adjacent window over covering an editable conversation.
		if main.X+main.Width+12+shelfWidth <= area.X+area.Width {
			saved.X = main.X + main.Width + 12
		} else if main.X-12-shelfWidth >= area.X {
			saved.X = main.X - 12 - shelfWidth
		}
	}
	saved.Width = max(shelfMinWidth, min(saved.Width, area.Width))
	saved.Height = max(shelfMinHeight, min(saved.Height, area.Height))
	if compact {
		saved.Height = shelfBarHeight
	}
	saved.X = max(area.X, min(saved.X, area.X+area.Width-saved.Width))
	saved.Y = max(area.Y, min(saved.Y, area.Y+area.Height-saved.Height))
	return saved
}

func (s *shelfController) show(activate bool) {
	if s.closed || s.app.window == nil || s.app.window.IsDestroyed() {
		return
	}
	s.wantFocus = s.wantFocus || activate
	if s.opening {
		return
	}
	s.opening = true
	go mygo.RunOnMain(func() {
		s.opening = false
		focus := s.wantFocus
		s.wantFocus = false
		if s.closed || s.app.window.IsDestroyed() || s.ctx.Err() != nil {
			return
		}
		if w := s.window; w != nil && !w.IsDestroyed() {
			if !w.IsVisible() || w.IsMinimized() {
				s.pocket.motion.start("show")
				s.pocket.resume = false
			}
			if focus && w.IsMinimized() {
				w.Restore()
			}
			if focus {
				s.fitPocket()
				w.Show()
				w.Focus()
			} else if w.IsMinimized() || !w.IsVisible() {
				s.fitPocket()
				w.ShowInactive()
			}
			w.Invalidate()
			return
		}
		main := s.app.window.Bounds()
		s.initPocket()
		s.bounds = shelfPlacement(s.bounds, main, mygo.Screen.DisplayMatching(main).WorkArea, false)
		s.pocket.anchor = s.initialPocketAnchor(main)
		rect := s.pocketRect()
		s.pocket.motion.start("show")
		w := mygo.NewWindow(s.windowOptions(rect))
		s.window = w
		setPocketFrame(w)
		s.syncPocketOwner()
		installPocketDrag(s)
		w.SetBounds(rect)
		s.pocket.last = w.Bounds()
		remember := func() {
			if s.window != w || w.IsDestroyed() || w.IsMinimized() || s.pocket.fitting {
				return
			}
			b := w.Bounds()
			p := &s.pocket
			if b == p.last || b.Width < pocketBarControls-1 || b.Height < shelfBarHeight-1 {
				return
			}
			p.last = b
			if p.moving {
				s.trackPocketGlass(b)
				return
			}
			if !p.layout.Detached {
				return
			}
			if b.Width >= shelfMinWidth && b.Height >= shelfMinHeight && !s.compact && p.page == "" {
				s.bounds.Width, s.bounds.Height = b.Width, b.Height
			}
			p.anchor.X, p.anchor.Y = b.X, b.Y
			if !p.barTop {
				p.anchor.Y += b.Height - shelfBarHeight
			}
			if p.alignRight {
				p.anchor.X += b.Width - p.anchor.Width
			}
			p.saveAfter = time.Now().Add(350 * time.Millisecond)
			w.Invalidate()
		}
		w.OnMove(remember)
		w.OnResize(remember)
		s.protectMusicWindow(w)
		w.OnClosed(func() {
			if s.window == w {
				s.flushPocketPosition()
				s.window = nil
				s.pocket.trayArea = mygo.Rectangle{}
				s.pocket.moving, s.pocket.resume = false, false
				s.pocket.fluid = pocketFluid{}
				s.pocket.motion = pocketMotion{}
				s.compact = false
				s.pocket.closeMusic()
				s.pocket.page = ""
				s.releaseViews()
				if !s.app.window.IsDestroyed() {
					s.app.window.Invalidate()
				}
			}
		})
		if s.pocket.page == "music" && !s.pocket.keepMusic() {
			s.discoverMusic()
		}
		if focus {
			w.Show()
			w.Focus()
		} else {
			w.ShowInactive()
		}
		s.refresh()
	})
}

func (s *shelfController) hide() { s.dismissPocket(true) }

func (s *shelfController) resize(compact bool) {
	s.compact = compact
	l := s.pocket.layout
	l.Folded = compact
	s.setPocketLayout(l)
	s.later(s.fitPocket)
	s.refresh()
}

// The bar's saved rectangle stays independent of the open application's
// size. Clamping a large editor to the work area must not move the bar.
type pocketPlacementState struct {
	anchor, last                mygo.Rectangle
	trayArea                    mygo.Rectangle
	moving, resume              bool
	fluid                       pocketFluid
	motion                      pocketMotion
	barTop, alignRight, fitting bool
	saveAfter                   time.Time
}

func (s *shelfController) initialPocketAnchor(main mygo.Rectangle) mygo.Rectangle {
	if pos := s.pocket.layout.Position; pos != nil {
		r := mygo.Rectangle{X: pos.X, Y: pos.Y, Width: pocketBarWidth, Height: shelfBarHeight}
		return clampPocket(r, mygo.Screen.DisplayMatching(r).WorkArea)
	}
	if s.pocket.anchor.Width != 0 {
		return s.pocket.anchor
	}
	return pocketStart(main, mygo.Screen.DisplayMatching(main).WorkArea)
}

func pocketStart(main, area mygo.Rectangle) mygo.Rectangle {
	// Prefer free space beside MyGo, then the rail above the account row.
	r := mygo.Rectangle{X: main.X + 8, Y: main.Y + main.Height - shelfBarHeight - 68, Width: pocketBarWidth, Height: shelfBarHeight}
	if main.X+main.Width+12+r.Width <= area.X+area.Width {
		r.X = main.X + main.Width + 12
	} else if main.X-12-r.Width >= area.X {
		r.X = main.X - 12 - r.Width
	}
	return clampPocket(r, area)
}

func clampPocket(r, area mygo.Rectangle) mygo.Rectangle {
	if area.Width > 0 && area.Height > 0 {
		r.Width, r.Height = min(area.Width, r.Width), min(area.Height, r.Height)
		r.X = max(area.X, min(r.X, area.X+area.Width-r.Width))
		r.Y = max(area.Y, min(r.Y, area.Y+area.Height-r.Height))
	}
	return r
}

func pocketPlacement(bar, area mygo.Rectangle, width, height int) (mygo.Rectangle, bool, bool) {
	right := bar.X+bar.Width/2 > area.X+area.Width/2
	top := bar.Y+bar.Height-height < area.Y && bar.Y+bar.Height/2 < area.Y+area.Height/2
	r := mygo.Rectangle{X: bar.X, Y: bar.Y, Width: width, Height: height}
	if !top {
		r.Y += bar.Height - height
	}
	if right {
		r.X += bar.Width - width
	}
	return clampPocket(r, area), top, right
}

func (s *shelfController) pocketHeight() int {
	switch {
	case s.pocket.deck:
		return pocketDeckHeight
	case s.pocket.mini:
		return pocketMiniHeight
	case s.compact || s.pocket.page == "home":
		return shelfBarHeight
	case s.pocket.page == "music":
		if b := s.pocket.browser; b != nil {
			switch b.page {
			case musicAccounts:
				return min(pocketMusicHeight, 205+72*max(1, len(b.cloud.accounts)))
			case musicNewList, musicRename, musicDelete:
				return 324
			case musicPlaylists:
				if len(s.pocket.library.Playlists) <= 3 {
					return 352
				}
			}
			return pocketMusicHeight
		}
		if len(s.pocket.tracks) == 0 && len(s.pocket.library.Tracks) == 0 && s.pocket.path == "" {
			return pocketImportHeight
		}
		// Size the editable queue to its rows, with room for import and feedback.
		return min(pocketMusicHeight, 190+42*max(2, len(s.pocket.library.Tracks), len(s.pocket.tracks)))
	default:
		return max(shelfMinHeight, s.bounds.Height)
	}
}

func (s *shelfController) pocketWidth() int {
	if s.pocket.mini || s.pocket.deck {
		return pocketMiniWidth
	}
	if s.compact || s.pocket.page == "home" {
		return s.pocketBarWidth(s.compact)
	}
	return shelfWidth
}

func (s *shelfController) pocketBarWidth(dock bool) int {
	if dock {
		n := len(s.pocketLayoutVisible().Dock)
		if n == 0 {
			n = 2
		}
		return pocketBarControls + pocketCellWidth*n
	}
	return pocketBarWidth
}

func (s *shelfController) pocketRect() mygo.Rectangle {
	p := &s.pocket
	width, height := s.pocketWidth(), s.pocketHeight()
	if p.motion.kind == "morph" {
		width = max(width, p.motion.shape.before.width)
		height = max(height, p.motion.shape.before.height)
	}
	if !p.layout.Detached {
		if p.trayArea.Width > 0 {
			p.barTop, p.alignRight = false, true
			return pocketTrayRect(p.trayArea, width, height)
		}
		p.barTop, p.alignRight = true, false
		r := s.drawerRect(width, height)
		if p.fluid.landing {
			r.X += int(p.fluid.offset.X)
			r.Y += int(p.fluid.offset.Y)
		}
		return r
	}
	area := mygo.Screen.DisplayMatching(p.anchor).WorkArea
	if !s.compact && p.page == "" {
		width = max(shelfMinWidth, s.bounds.Width)
	}
	rect, top, right := pocketPlacement(p.anchor, area, width, height)
	p.barTop, p.alignRight = top, right
	return rect
}

func (s *shelfController) fitPocket() {
	w := s.window
	if w == nil || w.IsDestroyed() {
		return
	}
	p := &s.pocket
	p.fitting = true
	defer func() { p.fitting = false }()
	r := s.pocketRect()
	resize := p.layout.Detached && !s.compact && p.page == ""
	w.SetMinimumSize(min(pocketBarWidth, r.Width), shelfBarHeight)
	if w.IsResizable() != resize {
		w.SetResizable(resize)
		setPocketFrame(w)
	}
	w.SetBounds(r)
	if resize {
		w.SetMinimumSize(shelfMinWidth, min(shelfMinHeight, r.Height))
	}
	previous := p.last
	p.last = w.Bounds()
	// A fold can finish painting before Windows applies the smaller HWND.
	// Retire the matching glass in the parent with the new client bounds.
	if previous != p.last && s.hasPocketBackdrop() {
		s.app.window.Invalidate()
	}
	w.Invalidate()
}

func (s *shelfController) flushPocketPosition() {
	p := &s.pocket
	if p.saveAfter.IsZero() {
		return
	}
	p.saveAfter = time.Time{}
	l := p.layout
	l.Position = &pocketBarPosition{p.anchor.X, p.anchor.Y}
	s.setPocketLayout(l)
}

func (s *shelfController) pocketVisible() bool {
	w := s.window
	return w != nil && !w.IsDestroyed() && w.IsVisible() && !w.IsMinimized()
}

// Hiding from the main window preserves an unfinished edit and playback.
// The explicit close button still releases the native audio device.
func (s *shelfController) togglePocket() {
	if s.pocketVisible() {
		s.dismissPocket(false)
		return
	}
	s.launchPocket()
}

func (s *shelfController) dock(right bool) {
	w := s.window
	if w == nil {
		return
	}
	b := w.Bounds()
	area := mygo.Screen.DisplayMatching(b).WorkArea
	if area.Width <= 0 {
		return
	}
	b.X = area.X + 10
	if right {
		b.X = area.X + area.Width - b.Width - 10
	}
	w.SetPosition(b.X, b.Y)
	s.setPocketDetached(true)
}
