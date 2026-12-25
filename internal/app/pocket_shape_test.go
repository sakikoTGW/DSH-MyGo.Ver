package app

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestPocketPlayerShape(t *testing.T) {
	s := shelfDesktopFixture(t)
	s.launchPocket()
	p := &s.pocket
	p.barTop = true
	first := pocketLocalTrack(filepath.Join(t.TempDir(), "一封未寄的信.mp3"))
	first.Artist = "林间"
	other := pocketLocalTrack(filepath.Join(t.TempDir(), "车窗以外.wav"))
	if !s.addMusic([]pocketTrack{first, other}) {
		t.Fatal(p.notice)
	}
	tools := s.pocketForm()
	v := ui.NewTester(s.view, s.pocketWidth(), s.pocketHeight())
	p.current, p.path, p.playing = first, first.Path, true
	p.duration, p.position = 216000, 78000
	for i := range p.peaks {
		p.peaks[i] = float32((i*i*13+i*7)%29) / 35
	}
	resize := func() { v.SetSize(s.pocketWidth(), s.pocketHeight()); v.Frame() }
	shelfClick(t, v, "音乐")
	resize()
	player := s.pocketForm()
	if player.face != facePlayer || player.height != pocketMiniHeight || !v.HasText(first.Title) {
		t.Fatal(player, v.Texts())
	}
	for _, label := range []string{"返回 Pocket", "展开随身听", "暂停", "上一首", "下一首", "播放进度"} {
		if radius, ok := v.Find(label); !ok || radius.W <= 0 || radius.X < 0 || radius.Y < 0 || radius.X+radius.W > pocketMiniWidth || radius.Y+radius.H > pocketMiniHeight {
			t.Errorf("%s bounds %+v, found=%v", label, radius, ok)
		}
	}
	shelfTestImage(t, v, "player")
	shelfClick(t, v, "展开随身听")
	resize()
	if !p.deck {
		t.Fatal("no expanded player")
	}
	shelfTestImage(t, v, "deck-record")
	p.album = pocketAlbum{id: first.ID, lines: pocketLyrics("[01:09]远山折进一页纸里\n[01:16.1]等第一班风经过窗台\n[01:21]把没说完的那句带来")}
	v.Frame()
	shelfTestImage(t, v, "deck-lyrics")
	if err := os.WriteFile(first.Path, pocketTestTag(pocketTestCover(t, 320), true), 0600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(first.Path)
	if err != nil {
		t.Fatal(err)
	}
	p.album.embedded(f)
	f.Close()
	if p.album.cover == nil {
		t.Fatal("missing cover")
	}
	v.Frame()
	shelfTestImage(t, v, "deck-cover")
	shelfClick(t, v, "歌单")
	resize()
	if p.browser == nil || !v.HasText("我的歌单") {
		t.Fatal("deck playlist shortcut", v.Texts())
	}
	shelfClick(t, v, "返回上一级")
	resize()
	if !p.deck || p.browser != nil || !p.playing {
		t.Fatal("playlist back lost deck")
	}
	disc, ok := v.Find("转动唱片调节进度")
	if !ok {
		t.Fatal("missing jog wheel")
	}
	v.Press(disc.X+disc.W-10, disc.Y+disc.H*.5)
	v.Move(disc.X+disc.W-20, disc.Y+disc.H*.75)
	if !p.scrub.active || p.displayPosition() <= p.position {
		t.Fatal("vinyl did not scrub", p.scrub)
	}
	v.Release(disc.X+disc.W-20, disc.Y+disc.H*.75)
	v.Frame()
	if p.scrub.active {
		t.Fatal("stale record gesture")
	}
	shelfClick(t, v, "放大封面")
	v.Frame()
	shelfTestImage(t, v, "deck-art")
	shelfClick(t, v, "返回歌词")
	v.Frame()
	for _, key := range []string{"暂停", "上一首", "下一首", "播放进度", "1:16 等第一班风经过窗台", "顺序播放", "收藏歌曲", "收起随身听", "打开播放队列", "用 AI 调整歌单"} {
		if radius, ok := v.Find(key); !ok || radius.W <= 0 || radius.X < 0 || radius.Y < 0 || radius.X+radius.W > pocketMiniWidth || radius.Y+radius.H > pocketDeckHeight {
			t.Errorf("%s bounds %+v, found=%v", key, radius, ok)
		}
	}
	shelfClick(t, v, "收藏歌曲")
	if !p.library.Favorites[first.ID] {
		t.Fatal("favorite")
	}
	for _, label := range []string{"顺序播放", "列表循环", "单曲循环", "随机播放"} {
		shelfClick(t, v, label)
		v.Frame()
	}
	shelfClick(t, v, "用 AI 调整歌单")
	v.Frame()
	shelfTestImage(t, v, "deck-ai")
	if _, ok := v.Find("调整临时歌单"); !ok {
		t.Fatal(v.Texts())
	}
	p.editMix = false
	s.app.settings.theme = "light"
	v.Frame()
	shelfTestImage(t, v, "deck-light")
	s.app.settings.theme = "dark"
	shelfClick(t, v, "收起随身听")
	resize()
	if !p.playing || !p.mini {
		t.Fatal("collapse lost song")
	}
	shelfTestImage(t, v, "player-art")
	shelfClick(t, v, "专辑封面")
	resize()
	shelfClick(t, v, "打开播放队列")
	resize()
	if p.mini || !v.HasText("播放队列 · 2") {
		t.Fatal(v.Texts())
	}
	shelfClick(t, v, "收起音乐")
	resize()
	shelfClick(t, v, "音乐")
	resize()
	shelfClick(t, v, "返回 Pocket")
	resize()
	if !p.playing || s.pocketForm() != tools {
		t.Fatal("return interrupted playback or lost toolbar")
	}
	shape := pocketShape{before: tools, after: player}
	w0, h0, _ := shape.at(0)
	w, h, radius := shape.at(.2)
	w1, h1, _ := shape.at(1)
	if w0 != float32(tools.width) || h0 != shelfBarHeight || w1 != pocketMiniWidth || h1 != pocketMiniHeight || w <= w0 || w >= w1 || h <= h0 || h >= h1 || radius <= 18 || 2*radius > h {
		t.Fatal(w0, h0, w, h, radius, w1, h1)
	}
	s.changePocketFace(facePlayer)
	p.motion.shape = shape
	p.motion.start("morph")
	resize()
	v.Advance(60 * time.Millisecond)
	shelfTestImage(t, v, "player-mid")
	v.Advance(pocketMorphDuration)
	if p.motion.kind != "" || !v.HasText(first.Title) {
		t.Fatal("morph did not finish", v.Texts())
	}

	if os.Getenv("MYGO_POCKET_FRAMES") == "" {
		return
	}
	p.layout.Detached = true
	preview := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		s.app.applyClientPreferences(c)
		s.app.ensureHostDisplayLoaded()
		s.app.applyHostDisplayPalette(c)
		c.Root().Background(c.Theme().Background)
		ui.Column(c).Absolute().Left(18).Top(16).Width(pocketMiniWidth).Height(pocketMiniHeight).Children(func() { s.drawPocketShape(c) })
	}, 374, 100)
	preview.SetScale(2)
	for i := 0; i < 84; i++ {
		t0 := min(1.0, max(0.0, float64(i-12)/21))
		if i >= 46 {
			p.mini, p.page = false, "home"
			shape.before, shape.after = player, tools
			t0 = min(1.0, max(0.0, float64(i-46)/21))
		}
		p.motion.shape = shape
		p.motion.kind = "morph"
		p.motion.startAt = preview.Now().Add(-time.Duration(t0 * float64(pocketMorphDuration-1)))
		shelfTestImage(t, preview, fmt.Sprintf("player-frame-%03d", i))
	}

	preview.SetSize(374, pocketDeckHeight+32)
	deck := pocketForm{face: faceDeck, width: pocketMiniWidth, height: pocketDeckHeight}
	for i := 0; i < 135; i++ {
		shape.before, shape.after = player, deck
		p.page, p.mini, p.deck = "music", false, true
		t0 := min(1.0, max(0.0, float64(i-12)/29))
		if i >= 92 {
			shape.before, shape.after = deck, player
			p.mini, p.deck = true, false
			t0 = min(1.0, float64(i-92)/29)
		}
		p.position = 74500 + i*56
		p.motion.shape = shape
		p.motion.kind = "morph"
		p.motion.startAt = preview.Now().Add(-time.Duration(t0 * float64(pocketMorphDuration-1)))
		shelfTestImage(t, preview, fmt.Sprintf("album-frame-%03d", i))
	}
}
