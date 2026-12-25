package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestPocketCloudExplicitSelection(t *testing.T) {
	s, v, songs := pocketLibraryTester(t)
	p := &s.pocket
	queue := songs[3:6]
	p.setQueue(queue, true)
	p.current, p.playing = queue[0], true
	lists := []pocketCloudPublicList{
		{ID: "202", Name: "海岸线以北", Owned: true, Count: 2},
		{ID: "303", Name: "夜班列车", Count: 3},
		{ID: "404", Name: "在你的窗口看海", Owned: true, Count: 6},
		{ID: "505", Name: "夏日唱片店", Count: 4},
		{ID: "606", Name: "雨过天晴", Owned: true, Count: 15},
		{ID: "707", Name: "留白", Count: 0},
	}
	const picture = "https://p1.music.126.net/abcdefghijklmnopqrstuv==/1234.jpg?param=96y96"
	lists[0].Cover = picture
	var cached, online, public, pictures []string
	cover := pocketTestCover(t, 160)
	const avatar = "https://p1.music.126.net/abcdefghijklmnopqrstuv==/5678.jpg?param=96y96"
	access := pocketCloudAccess{
		picture: func(_ context.Context, url string) []byte { pictures = append(pictures, url); return cover },
		accounts: func(context.Context) ([]pocketCloudLocalAccount, error) {
			return []pocketCloudLocalAccount{{ID: "1024", Name: "夏日放映员", Avatar: avatar, Lists: lists}, {ID: "2048", Name: "另一个账号", Lists: lists[1:]}}, nil
		},
		cached: func(_ context.Context, l pocketCloudPublicList) ([]pocketTrack, error) {
			cached = append(cached, l.ID)
			if l.ID == "202" {
				return songs[:2], nil
			}
			return nil, errPocketPartial
		},
		public: func(_ context.Context, id string) ([]pocketCloudPublicList, error) {
			public = append(public, id)
			if id == "1024" {
				return lists, nil
			}
			return lists[1:], nil
		},
		index: func(_ context.Context, url string) ([]pocketTrack, error) {
			online = append(online, url)
			return songs[1:4], nil
		},
	}
	s.openMusicAccounts(nil, access)
	v.SetSize(s.pocketWidth(), s.pocketHeight())
	v.Frame()
	if !slices.Equal(pictures, []string{avatar}) || p.browser.art.images[avatar] == nil {
		t.Fatal("picture was not loaded automatically", pictures)
	}
	if _, ok := v.Find("联网加载头像和封面"); ok {
		t.Fatal("manual opt-in is still present")
	}
	v.Move(1, 1)
	shelfTestImage(t, v, "music-accounts")
	if p.browser.page != musicAccounts || len(public)+len(online)+len(cached) != 0 {
		t.Fatal("automatic selection")
	}
	shelfClick(t, v, "选择账号 夏日放映员 · 1024")
	v.SetSize(s.pocketWidth(), s.pocketHeight())
	v.Frame()
	if len(p.browser.selected) != 0 || len(p.library.Playlists) != 0 {
		t.Fatal("preselected or imported")
	}
	s.importSelectedCloud(p.browser)
	shelfClick(t, v, "选择歌单 海岸线以北")
	shelfClick(t, v, "选择歌单 夜班列车")
	v.Move(1, 1)
	v.Frame()
	shelfTestImage(t, v, "music-cloud")
	if len(cached)+len(online) != 0 || !slices.Equal(public, []string{"1024"}) || !slices.Equal(pictures, []string{avatar, picture}) {
		t.Fatal("fetched music before confirmation")
	}
	pocketLibraryInput(t, v, "搜索歌单", "列车")
	if v.HasText("海岸线以北") || len(p.browser.selected) != 2 {
		t.Fatal("filter reset selection", v.Texts())
	}
	shelfClick(t, v, "清空选择")
	if len(p.browser.selected) != 0 || len(online)+len(cached) != 0 {
		t.Fatal("unselected request")
	}
	v.Key(0, ui.KeyEscape)
	v.Frame()
	if p.browser.page != musicAccounts || len(p.library.Playlists) != 0 || len(online) != 0 {
		t.Fatal("cancel wrote data")
	}
	shelfClick(t, v, "选择账号 夏日放映员 · 1024")
	shelfClick(t, v, "选择歌单 海岸线以北")
	shelfClick(t, v, "选择歌单 夜班列车")
	shelfClick(t, v, "导入所选（2）")
	if !slices.Equal(cached, []string{"202", "303"}) {
		t.Fatal("read unchecked playlists", cached)
	}
	got, err := s.files.loadPocketMusic()
	if err != nil || len(got.Playlists) != 2 || got.Playlists[0].coverURL() != picture || got.Playlists[1].SourceID != "netease:303" || !slices.Equal(online, []string{lists[1].ID}) || len(public) != 2 {
		t.Fatal("wrong playlist imported", err, online, p.notice)
	}
	if p.browser.art.images[picture] == nil || p.browser.art.images[avatar] != nil {
		t.Fatal("cover lost or profile picture leaked")
	}
	if !slices.Equal(p.tracks, queue) || !p.playing || p.current != queue[0] || !slices.Equal(got.playlistTracks(got.Playlists[1].ID), songs[1:4]) {
		t.Fatal("playback changed or playlist order lost")
	}
	s.openMusicAccounts(nil, access)
	v.Frame()
	shelfClick(t, v, "选择账号 另一个账号 · 2048")
	if !slices.Equal(public, []string{"1024", "1024", "2048"}) || !p.browser.cloud.local || len(p.browser.selected) != 0 {
		t.Fatal("wrong profile or implicit selection")
	}
	shelfClick(t, v, "选择歌单 夜班列车")
	shelfClick(t, v, "导入所选（1）")
	if len(p.library.Playlists) != 2 || len(online) != 2 || online[1] != lists[1].ID {
		t.Fatal("reimport duplicated playlist")
	}
}

func TestPocketCloudOfflineAndCanceled(t *testing.T) {
	s := shelfDesktopFixture(t)
	s.launchPocket()
	s.openPocket("music")
	p := &s.pocket
	lists := []pocketCloudPublicList{{ID: "123", Name: "春日", Count: 1}}
	track := pocketProviderTrack(pocketNetease, "123456", "想听的歌", "歌手")
	source := pocketCloudAccess{cached: func(context.Context, pocketCloudPublicList) ([]pocketTrack, error) { return []pocketTrack{track}, nil }}
	parent := &pocketMusicBrowser{cloud: pocketCloudPicker{access: source}}
	s.showCloudLists(parent, "999", "离线", lists, true)
	b := p.browser
	b.toggle("123")
	runPocketLookup(s, b, "", func(context.Context) (string, error) {
		s.musicBack(b)
		return "late", nil
	}, func(string, error) { t.Fatal("late result applied after cancel") })
	if len(p.library.Playlists) != 0 || b.cancel != nil {
		t.Fatal("cancel wrote playlist")
	}
	s.importSelectedCloud(b)
	if len(p.library.Playlists) != 1 || !slices.Equal(p.tracks, []pocketTrack{track}) {
		t.Fatal("offline import failed", p.notice)
	}
	// A failed request must not replace a complete saved playlist.
	lists[0].Count = 2
	parent.cloud.access.index = func(context.Context, string) ([]pocketTrack, error) { return nil, errPocketNetwork }
	s.showCloudLists(parent, "999", "公开", lists, false)
	p.browser.toggle("123")
	s.importSelectedCloud(p.browser)
	if p.browser.page != musicCloudLists || p.notice == "" || len(p.library.Playlists[0].TrackIDs) != 1 {
		t.Fatal("silent partial replacement")
	}
}

func TestPocketPlayNextAndNamedFile(t *testing.T) {
	s, _, songs := pocketLibraryTester(t)
	p := &s.pocket
	p.current = songs[3]
	p.mode = pocketShuffle
	p.playNext(songs[0])
	if p.index(songs[0].ID) != p.index(songs[3].ID)+1 || p.library.Tracks[0] != songs[0] {
		t.Fatal("play-next mutated library")
	}
	if next, ok := p.nextSong(1, true); !ok || next != songs[0] {
		t.Fatal("manual choice lost in shuffle")
	}
	queue := slices.Clone(p.tracks)
	file := filepath.Join(t.TempDir(), "小夜曲.m3u8")
	if err := os.WriteFile(file, []byte("#EXTM3U\n"+songs[0].URL+"\n"+songs[1].URL+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	s.importMusic([]string{file}, false)
	if len(p.library.Playlists) != 1 || p.library.Playlists[0].Name != "小夜曲" || !slices.Equal(p.tracks, queue) {
		t.Fatal("export name or custom queue lost", p.notice)
	}
}

func TestPocketCloudOneClickPlayback(t *testing.T) {
	for _, byCover := range []bool{true, false} {
		t.Run(fmt.Sprint(byCover), func(t *testing.T) {
			s := shelfDesktopFixture(t)
			s.launchPocket()
			s.openPocket("music")
			p := &s.pocket
			got := 0
			access := pocketCloudAccess{
				accounts: func(context.Context) ([]pocketCloudLocalAccount, error) {
					return []pocketCloudLocalAccount{{ID: "777", Name: "示例", Lists: []pocketCloudPublicList{{ID: "222", Name: "常听", Count: 1478}}}}, nil
				},
				public: func(context.Context, string) ([]pocketCloudPublicList, error) {
					return []pocketCloudPublicList{{ID: "333", Name: "新歌", Count: 1}}, nil
				},
				cached: func(context.Context, pocketCloudPublicList) ([]pocketTrack, error) { return nil, errPocketPartial },
				index: func(_ context.Context, id string) ([]pocketTrack, error) {
					if id != "222" {
						t.Fatalf("unexpected index %s", id)
					}
					tracks := make([]pocketTrack, 1486)
					for i := range tracks {
						tracks[i].ID = fmt.Sprintf("netease:%d", i+1)
					}
					return tracks, nil
				},
				details: func(_ context.Context, ids []string) ([]pocketTrack, error) {
					if byCover && len(p.tracks) != 1486 {
						t.Fatal("metadata blocked initial playback")
					}
					if len(ids) > 100 {
						t.Fatal("unbatched metadata")
					}
					var tracks []pocketTrack
					for _, id := range ids {
						tracks = append(tracks, pocketProviderTrack(pocketNetease, id, "曲目"+id, "演唱者"))
					}
					got += len(ids)
					return tracks, nil
				},
			}
			s.openMusicAccounts(nil, access)
			v := ui.NewTester(s.view, s.pocketWidth(), s.pocketHeight())
			v.Frame()
			if p.browser.page != musicCloudLists || !v.HasText("新歌") || len(p.browser.selected) > 0 {
				t.Fatal("single-account discovery", v.Texts())
			}
			if byCover {
				shelfClick(t, v, "播放歌单 常听")
			} else {
				shelfClick(t, v, "打开歌单 常听")
				if len(p.tracks) > 0 {
					t.Fatal("browsing started playback")
				}
				shelfClick(t, v, "播放 曲目2")
			}
			v.SetSize(s.pocketWidth(), s.pocketHeight())
			v.Frame()
			if p.browser != nil || got != 1486 || len(p.tracks) != 1486 || !p.custom || !v.HasText("曲目1") || p.tracks[1485].Title != "曲目1486" || len(p.library.Tracks)+len(p.library.Playlists) != 0 {
				t.Fatal("incomplete temporary playback", got, len(p.tracks), v.Texts())
			}
		})
	}
}
