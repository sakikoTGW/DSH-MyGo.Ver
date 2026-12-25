package app

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestPocketLyricsLive(t *testing.T) {
	if os.Getenv("MYGO_TEST_POCKET_SOURCES") != "1" {
		t.Skip("public lyric endpoints")
	}
	for _, test := range []struct{ provider, id string }{{pocketNetease, "1330348068"}, {pocketQQ, "0048yONg1OiVyU"}} {
		t.Run(test.provider, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
			defer cancel()
			var album pocketAlbum
			album.online(ctx, pocketProviderClient(), pocketProviderTrack(test.provider, test.id, "test", ""), nil)
			if len(album.lines) < 2 || album.lines[len(album.lines)-1].ms <= album.lines[0].ms {
				t.Fatal("no timed lyrics")
			}
			t.Logf("%d timestamps, artwork=%v", len(album.lines), album.cover != nil)
		})
	}
}

func TestPocketLyricsDoNotWaitForCover(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	c := pocketProviderClient()
	unblock := make(chan struct{})
	c.Transport = pocketRoundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/api/song/lyric" {
			return pocketCloudResponse(`{"lrc":{"lyric":"[00:01]first"}}`), nil
		}
		select {
		case <-unblock:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		return pocketCloudResponse(`{"songs":[]}`), nil
	})
	var a pocketAlbum
	a.online(ctx, c, pocketProviderTrack(pocketNetease, "123", "test", ""), func(part pocketAlbum) {
		if len(part.lines) != 1 || part.lines[0].text != "first" {
			t.Errorf("bad first result %+v", part)
		}
		close(unblock)
	})
	if ctx.Err() != nil || len(a.lines) != 1 {
		t.Fatal("slow cover blocked lyrics")
	}
}

func TestPocketImmersiveLyrics(t *testing.T) {
	s := shelfDesktopFixture(t)
	s.launchPocket()
	p := &s.pocket
	first := pocketLocalTrack(filepath.Join(t.TempDir(), "一封未寄的信.mp3"))
	if !s.addMusic([]pocketTrack{first}) {
		t.Fatal(p.notice)
	}
	p.current, p.path, p.playing = first, first.Path, true
	p.position, p.duration = 78000, 216000
	p.album = pocketAlbum{id: first.ID, lines: pocketLyrics("[01:09]远山折进一页纸里\n[01:16.1]等第一班风经过窗台\n[01:21]把没说完的那句带来\n[01:26]我在这里等你回来\n[01:35]\n[01:43]那是雨还没落下的地方")}
	s.changePocketFace(faceDeck)
	v := ui.NewTester(s.view, s.pocketWidth(), s.pocketHeight())
	before := s.pocketForm()
	shelfClick(t, v, "桌面歌词")
	if p.desktopLyrics != pocketLyricsScroll {
		t.Fatal("first click should scroll")
	}
	scroll := ui.NewTester(s.desktopLyricView, 800, 132)
	if !scroll.HasText("远山折进一页纸里") || !scroll.HasText("等第一班风经过窗台") || !scroll.HasText("把没说完的那句带来") {
		t.Fatal(scroll.Texts())
	}
	shelfTestImage(t, scroll, "desktop-lyric-scroll")
	shelfClick(t, v, "桌面歌词")
	if p.desktopLyrics != pocketLyricsStage || before != s.pocketForm() || !p.playing {
		t.Fatal("opening desktop lyrics replaced the player")
	}
	for _, area := range []mygo.Rectangle{{X: -1600, Y: 100, Width: 1600, Height: 900}, {Width: 400, Height: 455}} {
		b := pocketLyricBounds(area)
		opt := s.lyricOptions(b)
		if !opt.Panel || !opt.Frameless || !opt.Transparent || !opt.Hidden || !opt.IgnoreMouseEvents || !opt.DisableClose || !opt.SkipTaskbar || !opt.AlwaysOnTop || opt.Parent != nil || b != clampPocket(b, area) {
			t.Fatal("overlay owns input or exceeds display bounds", b)
		}
	}
	shelfClick(t, v, "收起随身听")
	s.changePocketFace(faceTools)
	if !p.keepMusic() || p.desktopLyrics == pocketLyricsOff || !p.playing {
		t.Fatal("collapsed player lost desktop lyrics")
	}
	l := ui.NewTester(s.desktopLyricView, 800, 132)
	check := func(want string) {
		t.Helper()
		l.Frame()
		l.Advance(450 * time.Millisecond)
		if !l.HasText(want) || l.HasText(first.Title) {
			t.Fatal(want, l.Texts())
		}
	}
	check("等第一班风经过窗台")
	shelfTestImage(t, l, "desktop-lyric")
	if a := l.Image().RGBAAt(0, 0); a.A != 0 {
		t.Fatal("opaque backdrop", a)
	}
	p.position = 81155
	l.Frame()
	l.Advance(155 * time.Millisecond)
	shelfTestImage(t, l, "desktop-lyric-motion")
	check("把没说完的那句带来")
	for _, at := range []int{0, 97000} {
		p.position = at
		l.Frame()
		l.Advance(500 * time.Millisecond)
		if len(l.Texts()) != 0 {
			t.Fatal("singing during rest", l.Texts())
		}
	}
	p.album.lines = pocketLyrics("[01:36]There is a light between the pages\n[01:36]在书页之间，藏着一束光")
	check("在书页之间，藏着一束光")
	shelfTestImage(t, l, "desktop-lyric-dual")
	l.SetSize(420, 132)
	l.SetPreferences(ui.Preferences{ReduceMotion: true})
	check("在书页之间，藏着一束光")
	shelfTestImage(t, l, "desktop-lyric-small")
	p.playing = false
	l.Frame()
	l.Advance(500 * time.Millisecond)
	if len(l.Texts()) != 0 || p.desktopLyrics == pocketLyricsOff {
		t.Fatal("pause must clear ink but keep setting")
	}
	p.playing = true
	check("在书页之间，藏着一束光")
	s.openPocketMusicFromTray()
	if !p.deck || !p.playing || p.position != 97000 || p.desktopLyrics == pocketLyricsOff {
		t.Fatal("tray did not restore deck")
	}
	s.toggleDesktopLyrics()
	if p.desktopLyrics != pocketLyricsOff {
		t.Fatal("third click must turn off desktop lyrics")
	}
	s.toggleDesktopLyrics()
	s.stopPocketMusic()
	if p.keepMusic() || p.desktopLyrics != pocketLyricsOff || p.deck || s.pocketForm().face != faceQueue || len(p.tracks) != 1 {
		t.Fatal("stop lost tracks or left the player alive")
	}
	s.openPocketMusicFromTray()
	if s.pocketForm().face != faceQueue {
		t.Fatal("tray must open queue before playback")
	}
}

func TestPocketLyricTiming(t *testing.T) {
	a := pocketAlbum{lines: pocketLyrics("[00:02.23]first\n[00:02.23]译文\n[00:04]\n[00:07.1]last")}
	for pos, want := range map[int]int{0: -1, 2229: -1, 2230: 0, 3999: 0, 4000: 1, 7099: 1, 7100: 2} {
		if a.currentLine(pos) != want {
			t.Fatal(pos, a.currentLine(pos))
		}
	}
	if a.lines[0].translation != "译文" || a.lines[1].text != "" {
		t.Fatal(a.lines)
	}
	if len(pocketLyrics(strings.Repeat("[00:03]a\n", 800))) != 1 {
		t.Fatal("duplicate LRC")
	}
	c := pocketProviderClient()
	c.Transport = pocketRoundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.Query().Get("tv") == "" {
			t.Fatal("translation not requested")
		}
		return pocketCloudResponse(`{"lrc":{"lyric":"[00:01]song\n[00:03]night\n[00:05]day"},"tlyric":{"lyric":"[00:01]歌\n[00:02]无对应原文\n[00:05]昼"}}`), nil
	})
	lines := c.onlineLyrics(t.Context(), "netease", "123")
	if len(lines) != 3 || lines[0].translation != "歌" || lines[1].translation != "" || lines[2].translation != "昼" {
		t.Fatal(lines)
	}
}
