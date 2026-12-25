package app

import (
	"context"
	"errors"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestPocketInspectionAndReuse(t *testing.T) {
	f := &shelfFiles{dir: t.TempDir()}
	index := loadPocketAvailability(f)
	a := pocketProviderTrack(pocketNetease, "11", "Title", "Artist")
	b := pocketProviderTrack(pocketNetease, "22", "Second", "Artist")
	c := pocketProviderTrack(pocketNetease, "33", "Third", "Artist")
	songs := []pocketTrack{a, b, c, a}
	client := pocketProviderClient()
	calls := 0
	client.Transport = pocketRoundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		switch r.URL.Host + r.URL.Path {
		case "music.163.com/api/song/enhance/player/url":
			return pocketCloudResponse(`{"code":200,"data":[{"id":22,"code":200,"freeTrialInfo":{"start":0,"end":30}},{"id":11,"code":200,"size":3336,"time":210,"type":"mp3","url":"http://m1.music.126.net/audio.mp3"},{"id":33,"code":500}]}`), nil
		case "music.163.com/song/media/outer/url":
			return &http.Response{StatusCode: 503, Body: http.NoBody}, nil
		case "m1.music.126.net/audio.mp3":
			return pocketProbeRange(t, r, pocketProbeFrames(), 0), nil
		case "u.y.qq.com/cgi-bin/musicu.fcg":
			return pocketCloudResponse(`{"code":0,"req":{"code":0,"data":{"body":{"song":{"list":[]}}}}}`), nil
		case "music.163.com/api/search/get/web":
			return pocketCloudResponse(`{"code":200,"result":{"songs":[]}}`), nil
		default:
			t.Errorf("unexpected %v", r.URL.Path)
			return nil, context.Canceled
		}
	})
	if err := client.inspectSongs(t.Context(), songs, index, false, nil); err != nil {
		t.Fatal(err)
	}
	index = loadPocketAvailability(f)
	if x, ok := index.lookup(a); !ok || x != a {
		t.Fatal("not playable", x)
	}
	if x, ok := index.lookup(b); !ok || x.ID != "" {
		t.Fatal("missing not recognized", x)
	}
	if _, ok := index.lookup(c); ok {
		t.Fatal("cached an outage")
	}
	q := pocketQueue{tracks: songs, current: a, availability: index}
	if next, ok := q.nextSong(1, true); !ok || next.ID != c.ID {
		t.Fatal("did not skip known miss", next)
	}
	n := calls
	if err := client.inspectSongs(t.Context(), songs[:2], index, false, nil); err != nil || calls != n {
		t.Fatal("repeated known probes", err, calls, n)
	}
	if file := client.cachedRecording(t.Context(), b, "", index); calls != n || !errors.Is(file.err, errPocketUnavailable) {
		t.Fatal("repeated known failure")
	}
	if err := client.inspectSongs(t.Context(), songs[:1], index, true, nil); err != nil || calls == n {
		t.Fatal("explicit recheck ignored", err)
	}
	meta := pocketTrack{Title: a.Title, Artist: a.Artist, Source: "清单", ID: pocketMetadataID("清单", a.Title, a.Artist)}
	index.remember(meta, a)
	if err := index.flush(); err != nil {
		t.Fatal(err)
	}
	client.Transport = pocketRoundTrip(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/song/media/outer/url":
			return &http.Response{StatusCode: 302, Header: http.Header{"Location": {"https://m1.music.126.net/audio.mp3"}}, Body: http.NoBody}, nil
		case "/audio.mp3":
			return pocketCloudResponse(pocketMediaFixture), nil
		default:
			t.Fatalf("repeated catalog search %v", r.URL.Path)
			return nil, nil
		}
	})
	file := client.cachedRecording(t.Context(), meta, t.TempDir(), loadPocketAvailability(f))
	if file.err != nil || file.recording != a || file.cleanup == nil {
		t.Fatal(file.err, file.recording)
	}
	file.cleanup()
}
func TestPocketInspectionScreen(t *testing.T) {
	s, v, songs := pocketLibraryTester(t)
	s.pocket.availability.remember(songs[0], songs[0])
	s.pocket.availability.remember(songs[1], pocketTrack{})
	shelfClick(t, v, "检查音源")
	v.Frame()
	shelfTestImage(t, v, "music-inspection")
	if !v.HasText("可播 1") || !v.HasText("暂无 1") || !v.HasText("未确认 10") {
		t.Fatal(v.Texts())
	}
	shelfClick(t, v, "暂无")
	if !v.HasText(songs[1].Title) || v.HasText(songs[0].Title) {
		t.Fatal(v.Texts())
	}
	shelfClick(t, v, "返回上一级")
	if !v.HasText("播放队列") {
		t.Fatal(v.Texts())
	}
}

func TestPocketLyricsAdjust(t *testing.T) {
	s, _, songs := pocketLibraryTester(t)
	p := &s.pocket
	p.current, p.path, p.playing = songs[0], "fixture", true
	p.album = pocketAlbum{id: p.current.ID, lines: pocketLyrics("[00:01]星群向海面坠落\n[00:04]Wind across the sea\n[00:07]作曲：灯塔")}
	p.position, p.duration = 1120, 13000
	p.desktopLyrics = pocketLyricsStage
	s.changePocketFace(faceDeck)
	v := ui.NewTester(s.view, s.pocketWidth(), s.pocketHeight())
	v.Frame()
	if err := v.RightClick("桌面歌词"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if p.lyricEditor != pocketLyricsStage || !v.HasText("移动范围") {
		t.Fatal("right-click did not open styles", v.Texts())
	}
	shelfTestImage(t, v, "lyrics-tune")
	// The right-hand part of the slider, not its caption.
	_, y := shelfTestCenter(t, v, "字号")
	v.ClickAt(225, y)
	v.Frame()
	if p.lyricStyles[1] == (pocketLyricStyle{}) || p.lyricStyles[0] != (pocketLyricStyle{}) {
		t.Fatal("independent sliders", p.lyricStyles)
	}
	shelfClick(t, v, "还原")
	if p.lyricStyles[1] != (pocketLyricStyle{}) {
		t.Fatal("reset", p.lyricStyles)
	}
	shelfClick(t, v, "标准滚动歌词")
	if v.HasText("移动范围") || p.desktopLyrics != pocketLyricsStage {
		t.Fatal("changed mode when editing another style", v.Texts())
	}
	shelfClick(t, v, "返回随身听")
	if p.lyricEditor != 0 || !p.playing {
		t.Fatal("editing interrupted playback")
	}
	p.lyricStyles[1] = pocketLyricStyle{Offset: 3000}
	if cue, _, _, on := p.currentVerse(); !on || cue.line != 1 {
		t.Fatal("offset ignored", cue)
	}
	p.lyricStyles[1] = pocketLyricStyle{}
	l := ui.NewTester(s.desktopLyricView, 800, 132)
	for _, tc := range []struct {
		ms   int
		name string
	}{{1120, "verse-in"}, {1900, "verse-full"}, {3800, "verse-exit"}, {4800, "verse-english"}, {7900, "verse-credit"}} {
		p.position = tc.ms
		l.Frame()
		shelfTestImage(t, l, tc.name)
	}
	if !p.verseAt(2).credit || p.verseAt(2).size >= p.verseAt(1).size {
		t.Fatal("credit style")
	}
}

func TestPocketInspectLive(t *testing.T) {
	if os.Getenv("MYGO_TEST_POCKET_MATCH") != "1" {
		t.Skip("opt-in public audio range")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	orig := pocketProviderTrack(pocketNetease, "1804648011", "Banger Machine", "Castion / Sweet Harmony")
	index := loadPocketAvailability(nil)
	c := pocketProviderClient()
	if err := c.inspectSongs(ctx, []pocketTrack{orig}, index, false, nil); err != nil {
		t.Fatal(err)
	}
	if got, known := index.lookup(orig); !known || got.ID != orig.ID {
		t.Fatal("public sample was not identified", got.ID, known)
	}
}
