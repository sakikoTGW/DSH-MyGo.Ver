package app

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/egoist/mygo"
)

func musicTrayRow(t *testing.T, items []*mygo.MenuItem, label string) *mygo.MenuItem {
	t.Helper()
	for _, item := range items {
		if item.Label == label && !item.Hidden {
			return item
		}
	}
	t.Fatalf("missing top-level tray item %q", label)
	return nil
}

func TestPocketTrayMenuPlayerEntryBeforePlayback(t *testing.T) {
	a := &desktop{window: &mygo.Window{}, stateDir: t.TempDir()}
	a.settings.locale = "zh-CN"
	items := a.trayMenu().Items()
	if a.shelf != nil {
		t.Fatal("opening the tray initialized Pocket without a user action")
	}
	if items[0].Label != "打开 DSH-MyGo" || items[len(items)-1].Label != "退出 DSH-MyGo" {
		t.Fatal("the shell's open and quit actions must remain available")
	}
	for _, label := range []string{"Pocket", "打开随身听"} {
		row := musicTrayRow(t, items, label)
		if row.Disabled || row.Click == nil || len(row.Submenu) != 0 {
			t.Fatalf("%q must be a direct action before playback", label)
		}
	}
	a.settings.locale = "en-US"
	if musicTrayRow(t, a.trayMenu().Items(), "Open music player").Click == nil {
		t.Fatal("locale change removed the music action")
	}
	// Exercise the launch action with no native window to display.
	a.window = nil
	open := musicTrayRow(t, items, "打开随身听")
	open.Click(open, nil)
	if a.shelf == nil {
		t.Fatal("player action did not initialize Pocket")
	}
	t.Cleanup(a.shelf.dispose)
	if p := &a.shelf.pocket; p.page != "music" || p.deck || p.mini {
		t.Fatal("idle player action did not open Music")
	}
}

func TestPocketTrayMenuReflectsPlayback(t *testing.T) {
	s := shelfDesktopFixture(t)
	p := &s.pocket
	a := s.app
	// The tray belongs to the main desktop. There is no visible Pocket window
	// and rendering the menu must not access a native window or audio device.
	a.window = &mygo.Window{}
	first := pocketProviderTrack(pocketNetease, "101", "风 & 雨", "南岸")
	second := pocketProviderTrack(pocketNetease, "102", strings.Repeat("夜车", 50), "南岸")
	p.loaded, p.tracks = true, []pocketTrack{first, second}
	p.current, p.path, p.playing = first, "track.mp3", true
	rows := a.trayMenu().Items()
	header := musicTrayRow(t, rows, "Pocket 音乐")
	if header.Subtitle != first.Title || !header.Disabled {
		t.Fatal("missing now-playing title", header)
	}
	for _, label := range []string{"打开随身听", "暂停", "上一首", "下一首", "桌面歌词", "停止音乐"} {
		row := musicTrayRow(t, rows, label)
		if row.Disabled || row.Click == nil {
			t.Fatalf("%q is unavailable while playing", label)
		}
	}
	lyrics := musicTrayRow(t, rows, "桌面歌词")
	if lyrics.Type != mygo.MenuItemCheckbox || lyrics.Checked {
		t.Fatal("incorrect lyrics toggle state")
	}
	// Dispatch without a native window; the toggle must reach this player's
	// state, without starting another playback session.
	a.window = nil
	open := musicTrayRow(t, rows, "打开随身听")
	open.Click(open, nil)
	if !p.deck || !p.playing || p.current != first {
		t.Fatal("tray did not reopen the active player")
	}
	lyrics.Click(lyrics, nil)
	if p.desktopLyrics == pocketLyricsOff || p.current != first || !p.playing {
		t.Fatal("tray did not toggle lyrics on the playing device")
	}
	a.window = &mygo.Window{}
	p.current, p.playing = second, false
	rows = a.trayMenu().Items()
	title := musicTrayRow(t, rows, "Pocket 音乐").Subtitle
	if !utf8.ValidString(title) || !strings.HasSuffix(title, "…") || !strings.HasPrefix(title, "夜车") ||
		!musicTrayRow(t, rows, "桌面歌词").Checked || musicTrayRow(t, rows, "继续播放").Disabled {
		t.Fatal("reopening the menu did not reflect the new track, transport or lyrics")
	}
	p.loading = true
	rows = a.trayMenu().Items()
	if musicTrayRow(t, rows, "继续播放").Disabled || musicTrayRow(t, rows, "下一首").Disabled {
		t.Fatal("resolving remote audio locked the current player")
	}
	p.switching = true
	rows = a.trayMenu().Items()
	for _, label := range []string{"上一首", "继续播放", "下一首"} {
		if !musicTrayRow(t, rows, label).Disabled {
			t.Fatalf("%q should be disabled during the device swap", label)
		}
	}
	stop := musicTrayRow(t, rows, "停止音乐")
	if stop.Disabled {
		t.Fatal("loading must remain cancelable from the tray")
	}
	a.window = nil
	canceled := false
	p.cancel = func() { canceled = true }
	stop.Click(stop, nil)
	if !canceled || p.loading || p.desktopLyrics != pocketLyricsOff || p.path != "" || len(s.musicTrayItems()) != 0 {
		t.Fatal("stop did not cancel in-flight playback and retire music controls")
	}
}
