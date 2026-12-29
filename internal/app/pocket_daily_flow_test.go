package app

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestPocketDailyFlowTapDuringMotionAndReverseLoad(t *testing.T) {
	s, v, _ := pocketLibraryTester(t)
	fix, _ := stubPocketDaily(t, s)
	shelfClick(t, v, "每日推荐")
	p := &s.pocket
	b := p.browser
	confirmPocketDaily(t, v, b.daily, fix)
	shelfClick(t, v, "单曲")
	f := &b.daily.flow
	shelfClick(t, v, "下一首")
	v.Advance(60 * time.Millisecond)
	if f.offset == 0 {
		t.Fatal("missing transition")
	}
	x, y := shelfTestCenter(t, v, "切换推荐歌曲")
	v.Press(x, y)
	v.Advance(30 * time.Millisecond)
	v.Release(x, y)
	v.Advance(350 * time.Millisecond)
	if f.grabbed || f.offset != 0 || !f.follow || f.index != 1 {
		t.Fatal("tap interrupted motion", f)
	}
	// B is playing while C resolves. Swiping back to B must cancel C
	// and keep the existing position, without opening another device.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p.current, p.playing, p.position = b.tracks[1], true, 9500
	p.pendingID, p.loading, p.cancel = b.tracks[2].ID, true, cancel
	f.index = 2
	shelfClick(t, v, "上一首")
	v.Advance(350 * time.Millisecond)
	if ctx.Err() == nil || p.loading || p.pendingID != "" || !p.playing || p.position != 9500 || f.index != 1 || !f.follow {
		t.Fatal("reverse gesture lost previous playback", f)
	}
}

func TestPocketDailyFlowDragAndKeep(t *testing.T) {
	s, v, _ := pocketLibraryTester(t)
	fix, _ := stubPocketDaily(t, s)
	p := &s.pocket
	p.layout.Detached = true
	original, rev := slices.Clone(p.tracks), p.revision
	s.app.settings.theme = "light"
	shelfTestImage(t, v, "daily-home")
	shelfClick(t, v, "每日推荐")
	b := p.browser
	confirmPocketDaily(t, v, b.daily, fix)
	shelfClick(t, v, "单曲")
	v.Frame()
	v.Frame()
	f := &b.daily.flow
	shelfTestImage(t, v, "daily-first")
	if v.HasText("搜索歌名或歌手") || !v.HasText(b.tracks[0].Title) {
		t.Fatal(v.Texts())
	}
	x, y := shelfTestCenter(t, v, "切换推荐歌曲")
	drag := func(end float32, capture bool) {
		t.Helper()
		v.Press(x, y)
		for i := 1; i <= 5; i++ {
			v.Move(x+end*float32(i)/5, y)
			v.Advance(22 * time.Millisecond)
		}
		if capture {
			if f.offset >= -.3 || f.offset <= -1 || f.index != 0 {
				t.Fatal("drag failed to follow pointer", f)
			}
			if !v.HasText(b.tracks[0].Title) || !v.HasText(b.tracks[1].Title) {
				t.Fatal("both titles should travel with their covers", v.Texts())
			}
			shelfTestImage(t, v, "daily-drag")
		}
		v.Release(x+end, y)
		v.Frame()
	}
	drag(-7, false)
	v.Advance(400 * time.Millisecond)
	if f.index != 0 || f.offset != 0 || f.grabbed {
		t.Fatal("short drag skipped a track", f)
	}
	drag(-93, true)
	if f.index != 1 {
		t.Fatal("swipe did not advance", f)
	}
	v.Advance(65 * time.Millisecond)
	drag(105, false)
	v.Advance(400 * time.Millisecond)
	if f.index != 0 || f.offset != 0 {
		t.Fatal("reverse swipe failed", f)
	}
	v.Key(0, ui.KeyLeft)
	v.Advance(350 * time.Millisecond)
	if f.index != len(b.tracks)-1 || !v.HasText(b.tracks[f.index].Title) {
		t.Fatal("failed to wrap", f, v.Texts())
	}
	shelfClick(t, v, "下一首")
	v.Advance(350 * time.Millisecond)
	shelfClick(t, v, "收藏歌曲")
	if !p.library.Favorites[b.tracks[0].ID] || !v.HasText("取消收藏歌曲") {
		t.Fatal("favorited the wrong song", f, v.Texts())
	}
	s.app.settings.theme = "dark"
	v.SetSize(320, pocketMusicHeight)
	v.Frame()
	v.Frame()
	shelfTestImage(t, v, "daily-favorite")
	for _, name := range []string{"上一首", "下一首", "播放", "推荐列表", "取消收藏歌曲", "刷新推荐", "连接选项"} {
		if r, ok := v.Find(name); !ok || r.X < 0 || r.X+r.W > 320 || r.Y+r.H > pocketMusicHeight {
			t.Fatal("clipped", name, r)
		}
	}
	shelfClick(t, v, "推荐列表")
	v.Frame()
	if !f.list || !v.HasText("搜索歌名或歌手") || !v.HasText("播放全部") {
		t.Fatal(v.Texts())
	}
	for _, track := range b.tracks {
		if r, ok := v.Find("播放 " + track.Title); !ok || r.Y < 0 || r.Y+r.H > pocketMusicHeight {
			t.Fatal("missing daily list row", track.Title, r, v.Texts())
		}
	}
	shelfTestImage(t, v, "daily-all")
	shelfClick(t, v, "返回上一级")
	v.Frame()
	if p.browser != b || f.list || f.index != 0 || p.revision != rev || !slices.Equal(original, p.tracks) || p.playing {
		t.Fatal("browsing changed the player", f)
	}
	v.SetPreferences(ui.Preferences{ReduceMotion: true, TextScale: 1})
	drag(-106, false)
	if f.index != 1 || f.offset != 0 || !f.settling.IsZero() {
		t.Fatal("reduced motion did not skip settling", f)
	}
	// No window or device: verify the request's queue and the controller's
	// reaction to completion using in-memory playback state only.
	shelfClick(t, v, "播放")
	if !slices.Equal(p.tracks, b.tracks) || !p.custom || !f.follow || p.browser != b {
		t.Fatal("play left daily picks", f)
	}
	p.current = p.tracks[2]
	p.playing = true
	v.Frame()
	if f.index != 2 || !v.HasText("暂停") {
		t.Fatal("did not follow playback", f, v.Texts())
	}
	p.playing = false
	shelfClick(t, v, "下一首")
	if f.follow || f.index != 3 || p.playing || p.current.ID != p.tracks[2].ID {
		t.Fatal("browsing after pause changed audio", f)
	}
}
