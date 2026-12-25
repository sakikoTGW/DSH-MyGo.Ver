package app

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image/png"
	"slices"
	"unicode/utf8"

	"github.com/egoist/mygo"
)

// The official Windows tray bitmap. apps/desktop renderers draw it from
// resources/icon-windows.svg at 16, 20, 24, 32, 40, 48 and 64 pixels and pack
// the results as resources/tray.ico (apps/desktop/README.zh.md:78); the
// unmodified resource is kept here as assets/official/tray.ico, under the
// release's MIT license in assets/official/LICENSE.txt (official_assets.go:16-18).
var officialTrayICO = mustReadArtwork("official/tray.ico")

// pngSignature starts every PNG stream the Windows ICO entries hold.
var pngSignature = []byte("\x89PNG\r\n\x1a\n")

// trayIconPNG returns the PNG bitmap a tray icon shows, taken from the official
// multi-size ICO. MyGo's tray takes a PNG (third_party/mygo/modules.go:886) and
// Windows picks the bitmap for the display scale from the sizes the ICO carries
// (apps/desktop/README.zh.md:78); the 32px entry is the 1x desktop size, and the
// notification area scales it for other DPI settings. It returns nil when the
// ICO holds no PNG entry, and the tray then installs without a bitmap.
func trayIconPNG(ico []byte) []byte {
	if len(ico) < 6 || ico[0] != 0 || ico[1] != 0 || ico[2] != 1 || ico[3] != 0 {
		return nil
	}
	count := int(binary.LittleEndian.Uint16(ico[4:6]))
	const iconDirEntrySize = 16
	best, bestSize, bestDistance := -1, 0, 1<<30
	for i := 0; i < count; i++ {
		entry := 6 + i*iconDirEntrySize
		if entry+iconDirEntrySize > len(ico) {
			break
		}
		width := int(ico[entry])
		if width == 0 { // 0 means 256 pixels in an ICO directory entry
			width = 256
		}
		size := int(binary.LittleEndian.Uint32(ico[entry+8:]))
		offset := int(binary.LittleEndian.Uint32(ico[entry+12:]))
		if size <= 0 || offset < 0 || offset+size > len(ico) {
			continue
		}
		data := ico[offset : offset+size]
		if !bytes.HasPrefix(data, pngSignature) {
			continue // a BMP entry; the official ICO packs PNG for every size
		}
		distance := width - 32
		if distance < 0 {
			distance = -distance
		}
		if distance < bestDistance {
			best, bestSize, bestDistance = offset, size, distance
		}
	}
	if best < 0 {
		return nil
	}
	return ico[best : best+bestSize]
}

// trayIconSize reports the PNG entry's size, 0 when data is no PNG. The ICO
// directory promises a size; the bitmap is what Windows draws.
func trayIconSize(data []byte) (width, height int) {
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return 0, 0
	}
	return cfg.Width, cfg.Height
}

// installTray adds the always-present notification-area icon: the way back to a
// hidden window and the explicit quit entry (apps/desktop/README.zh.md:78,
// tray.ts:17). The icon stays for the whole run; a failure leaves the window
// reachable by launching the application again (main.ts:1254-1258).
func (a *desktop) installTray() {
	icon := trayIconPNG(officialTrayICO)
	tray, err := mygo.NewTray(mygo.TrayOptions{
		ID:      "dsh-mygo",
		Icon:    icon,
		ToolTip: desktopProductName, // tray.setToolTip(messages.aboutProduct), tray.ts:34
		Menu:    a.trayMenu(),
	})
	if err != nil {
		return
	}
	// A single click shows and focuses the window (tray.ts:25); the context menu
	// belongs to the right click (tray.ts:35-39).
	tray.OnClick(func() { a.activate() })
	shellWindow.mu.Lock()
	shellWindow.tray = tray
	shellWindow.mu.Unlock()
	// MyGo's Windows backend fires RightClicked before opening the native
	// menu. Snapshot the current player here, even while both windows hide.
	refreshMenu := func() {
		if !shellWindow.quitting() {
			tray.SetMenu(a.trayMenu())
		}
	}
	tray.OnRightClick(refreshMenu)
	mygo.App.OnLocaleChanged(func(string) { refreshMenu() })
}

// The shelf remains available while the conversation window is hidden.
func (a *desktop) trayMenu() *mygo.Menu {
	locale := a.nativeLocale()
	items := []*mygo.MenuItem{
		{Label: nativeDesktopText(locale, "openApplication"), Click: func(*mygo.MenuItem, *mygo.Window) { a.activate() }},
	}
	if mygoExtras && a.window != nil {
		// Opening the context menu alone must not load a shelf or discover
		// local music accounts. Only the launch actions create a missing shelf.
		items = append(items,
			&mygo.MenuItem{Label: "Pocket", Click: func(*mygo.MenuItem, *mygo.Window) { a.localShelf().launchPocket() }},
			mygo.Separator(),
			&mygo.MenuItem{
				Label: localizedTextForLanguage(locale, "打开随身听", "Open music player"),
				Click: func(*mygo.MenuItem, *mygo.Window) { a.localShelf().openPocketMusicFromTray() },
			})
		if s := a.shelf; s != nil && !s.closed {
			items = append(items, s.musicTrayItems()...)
		}
	}
	return mygo.NewMenu(append(items,
		mygo.Separator(),
		// The tray's quit runs the same confirmation as every other quit entry
		// (tray.ts:14, README.zh.md:80).
		&mygo.MenuItem{Label: nativeDesktopText(locale, "quitApplication"), Click: func(*mygo.MenuItem, *mygo.Window) { mygo.App.Quit() }},
	))
}

func (s *shelfController) musicTrayItems() []*mygo.MenuItem {
	p := &s.pocket
	if !p.keepMusic() {
		return nil
	}
	title := p.current.Title
	if title == "" && p.loading {
		title = s.tr("正在加载…", "Loading…")
	}
	// Keep a long title from pushing the native menu off screen. Subtitle
	// displays literal ampersands instead of treating them as accelerators.
	if utf8.RuneCountInString(title) > 32 {
		title = fmt.Sprintf("%.31s…", title)
	}
	ready := !p.switching && (!p.loading || p.path != "")
	canStep := ready && slices.ContainsFunc(p.tracks, pocketTrack.playable)
	canBack := canStep
	if canStep && p.mode == pocketShuffle {
		_, canBack = p.previous(nil)
	}
	playing := p.playing
	transport := s.tr("继续播放", "Resume")
	if playing {
		transport = s.tr("暂停", "Pause")
	}
	return []*mygo.MenuItem{
		{Label: s.tr("Pocket 音乐", "Pocket Music"), Subtitle: title, Disabled: true},
		{Label: s.tr("上一首", "Previous track"), Disabled: !canBack, Click: func(*mygo.MenuItem, *mygo.Window) { s.stepMusic(-1, false) }},
		{Label: transport, Disabled: !ready, Click: func(*mygo.MenuItem, *mygo.Window) {
			if p.playing == playing && p.current.ID != "" {
				s.togglePocketMusic()
			}
		}},
		{Label: s.tr("下一首", "Next track"), Disabled: !canStep, Click: func(*mygo.MenuItem, *mygo.Window) { s.stepMusic(1, false) }},
		{Label: s.tr("桌面歌词", "Desktop lyrics"), Subtitle: s.lyricModeName(p.desktopLyrics), Type: mygo.MenuItemCheckbox, Checked: p.desktopLyrics != pocketLyricsOff, Disabled: !ready && p.desktopLyrics == pocketLyricsOff,
			Click: func(*mygo.MenuItem, *mygo.Window) { s.toggleDesktopLyrics() }},
		{Label: s.tr("停止音乐", "Stop music"), Click: func(*mygo.MenuItem, *mygo.Window) { s.stopPocketMusic() }},
	}
}
