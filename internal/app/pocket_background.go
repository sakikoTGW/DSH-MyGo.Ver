package app

import "github.com/egoist/mygo"

func (p *pocketPlayerState) keepMusic() bool {
	return p.path != "" || p.loading
}

func (s *shelfController) pocketCloseLabel() string {
	if s.pocket.keepMusic() {
		return s.tr("隐藏 Pocket，保留音乐", "Hide Pocket and keep music")
	}
	return s.tr("关闭 Pocket", "Close Pocket")
}

// Closing the player is independent of stopping the audio session. An
// actual application quit must still close every owned or floating window.
func (s *shelfController) protectMusicWindow(w *mygo.Window) {
	quitting := false
	before := mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) { quitting = true })
	cancel := mygo.App.OnQuitCanceled(func() { quitting = false })
	w.OnClose(func(e *mygo.CloseEvent) {
		if s.window != w || s.closed || quitting || shellWindow.quitting() || s.app.window.IsDestroyed() || !s.pocket.keepMusic() {
			return
		}
		e.PreventDefault()
		s.pocket.resume = false
		s.pocket.motion = pocketMotion{}
		w.Hide()
		s.refresh()
	})
	w.OnClosed(func() { before(); cancel() })
}

func (s *shelfController) stopPocketMusic() {
	if s.closed {
		return
	}
	p := &s.pocket
	p.releasePlayback()
	if p.mini || p.deck {
		s.selectPocketPage("music")
		p.motion = pocketMotion{}
		s.later(s.fitPocket)
	}
	s.refresh()
}

// When the main window is in the tray, temporarily give the player its
// own position. Never overwrite the user's saved drawer/floating layout.
func (s *shelfController) openPocketMusicFromTray() {
	if s.closed {
		return
	}
	s.initPocket()
	p := &s.pocket
	p.resume = false
	p.motion = pocketMotion{}
	s.selectPocketPage("music")
	p.deck = p.path != ""
	if main := s.app.window; main != nil && !main.IsDestroyed() {
		p.trayArea = mygo.Rectangle{}
		if !p.layout.Detached && (main.IsMinimized() || !main.IsVisible()) {
			p.trayArea = mygo.Screen.DisplayNearestPoint(mygo.Screen.CursorScreenPoint()).WorkArea
		}
		s.syncPocketOwner()
	}
	if p.deck {
		s.loadPocketAlbum()
	} else {
		s.discoverMusic()
	}
	s.show(true)
}

func pocketTrayRect(area mygo.Rectangle, width, height int) mygo.Rectangle {
	return clampPocket(mygo.Rectangle{X: area.X + area.Width - width - 16, Y: area.Y + area.Height - height - 16, Width: width, Height: height}, area)
}
