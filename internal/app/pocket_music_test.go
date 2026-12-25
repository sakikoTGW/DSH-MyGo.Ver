package app

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"dsh-mygo/internal/features/shelf"
	"github.com/egoist/mygo/ui"
)

func TestPocketPlayerQueueInteractions(t *testing.T) {
	s := shelfDesktopFixture(t)
	s.launchPocket()
	v := ui.NewTester(s.view, pocketBarWidth, shelfBarHeight)
	shelfClick(t, v, "音乐")
	v.SetSize(s.pocketWidth(), s.pocketHeight())
	v.Frame()
	shelfTestImage(t, v, "music-empty")
	p := &s.pocket
	first := pocketLocalTrack(filepath.Join(t.TempDir(), "一封未寄的信.mp3"))
	first.Artist = "林间"
	second := pocketProviderTrack(pocketNetease, "101", "车窗以外", "晚班列车")
	third := pocketProviderTrack(pocketQQ, "000aabbccdd123", "晴天散步", "星期四")
	tracks := []pocketTrack{first, second, third, pocketLocalTrack(filepath.Join(t.TempDir(), "排练室现场.wav"))}
	if !s.addMusic(append(tracks, first)) || !slices.Equal(p.tracks, tracks) {
		t.Fatal(p.notice, p.tracks)
	}
	p.current, p.path, p.playing = first, first.Path, true
	v.SetSize(s.pocketWidth(), s.pocketHeight())
	p.position, p.duration = 78000, 216000
	for i := range p.peaks {
		p.peaks[i] = float32((i*i*13+i*7)%29) / 35
	}
	v.Frame()
	shelfClick(t, v, "收藏歌曲")
	if !p.library.Favorites[first.ID] {
		t.Fatal("favorite was not persisted", p.notice)
	}
	shelfTestImage(t, v, "music-queue")
	s.app.settings.theme = "light"
	v.Frame()
	shelfTestImage(t, v, "music-light")
	shelfTestDrag(t, v, "播放 "+first.Title, "播放 "+third.Title)
	if p.index(first.ID) != 2 || p.library.Tracks[0] != first || !p.custom {
		t.Fatalf("queue reorder modified catalog or failed: %+v", p.tracks)
	}
	prompt := "把刚才的最后一首放在开头，后面只留两首"
	s.dropPocketApp("music", shelfDrag{items: shelf.Collection{shelf.Plain(prompt)}})
	if p.prompt != prompt || p.mixing {
		t.Fatalf("dropped text must remain an editable request: %q", p.prompt)
	}
	before := slices.Clone(p.tracks)
	v.Frame()
	if v.HasText("AI 编排") || v.HasText("告诉 AI 想听什么，或怎么改") {
		t.Fatal("old composer visible")
	}
	shelfClick(t, v, "用 AI 调整歌单")
	v.Frame()
	v.Key(0, ui.KeyEnter)
	v.Frame()
	if !slices.Equal(before, p.tracks) || p.mixing || p.notice == "" || p.prompt != prompt {
		t.Fatal("failed model request changed playlist or lost prompt", p.notice)
	}
	shelfClick(t, v, "结束调整")
	v.Frame()
	shelfClick(t, v, "查看我的收藏")
	if !slices.Equal(p.tracks, []pocketTrack{first}) {
		t.Fatal("favorite mix", p.tracks)
	}
	shelfClick(t, v, "移出队列")
	if len(p.tracks) != 0 || len(p.library.Tracks) != 4 {
		t.Fatal("removing from temporary playlist damaged library")
	}
	shelfClick(t, v, "恢复全部")
	if !slices.Equal(p.tracks, tracks) {
		t.Fatal("restore failed", p.tracks)
	}
	shelfClick(t, v, "收起音乐")
	if !p.playing || p.current != first {
		t.Fatal("collapse reset playback")
	}
}

func TestPocketPlayerSkipsMissingMedia(t *testing.T) {
	a := pocketProviderTrack(pocketQQ, "000aabbccdd123", "A", "")
	b := pocketProviderTrack(pocketNetease, "101", "B", "")
	c := pocketProviderTrack(pocketNetease, "102", "C", "")
	q := pocketQueue{tracks: []pocketTrack{a, {ID: "metadata:x"}, b, c}, current: a}
	if next, ok := q.nextSong(1, true); !ok || next != b {
		t.Fatal("metadata entry blocked automatic progression")
	}
	q.failedID = b.ID
	if _, ok := q.nextSong(1, true); ok {
		t.Fatal("automatic retry after platform failure")
	}
	if next, ok := q.nextSong(1, false); !ok || next != c {
		t.Fatal("manual next got stuck retrying an unavailable track")
	}
	q.current, q.failedID = c, ""
	if _, ok := q.nextSong(1, true); ok {
		t.Fatal("unexpected automatic wrap")
	}
}

func TestPocketPlayerForgetKeepsFile(t *testing.T) {
	s := shelfDesktopFixture(t)
	file := filepath.Join(t.TempDir(), "自选.wav")
	if err := os.WriteFile(file, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	track := pocketLocalTrack(file)
	s.importMusic([]string{file}, false)
	if s.pocket.index(track.ID) != 0 {
		t.Fatal(s.pocket.notice)
	}
	s.toggleMusicFavorite(track)
	s.forgetMusic(track.ID)
	l, err := s.files.loadPocketMusic()
	if err != nil || len(l.Tracks) != 0 || len(l.Favorites) != 0 || len(s.pocket.tracks) != 0 {
		t.Fatal(l, err)
	}
	if b, err := os.ReadFile(file); err != nil || string(b) != "fixture" {
		t.Fatal("local file was changed", err)
	}
}
