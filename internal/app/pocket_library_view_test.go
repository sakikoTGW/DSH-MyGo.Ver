package app

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
)

// Exercise the real Pocket bar and music pane with an isolated catalog. No
// desktop window, account discovery, network or audio device is needed.
func pocketLibraryTester(t *testing.T) (*shelfController, *ui.Tester, []pocketTrack) {
	t.Helper()
	s := shelfDesktopFixture(t)
	s.launchPocket()
	v := ui.NewTester(s.view, pocketBarWidth, shelfBarHeight)
	shelfClick(t, v, "音乐")
	tracks := []pocketTrack{
		pocketProviderTrack(pocketNetease, "101", "末班车经过海面", "回声邮局"),
		pocketProviderTrack(pocketNetease, "102", "橘子汽水的夏天", "星期三放映室"),
		pocketProviderTrack(pocketNetease, "103", "云层下的灯塔", "白帆与岛"),
		pocketProviderTrack(pocketNetease, "104", "天台上的收音机", "月台乐队"),
		pocketProviderTrack(pocketNetease, "105", "再往南一站", "南岸公路"),
		pocketProviderTrack(pocketNetease, "106", "海风吹过无人岛", "白帆与岛"),
		pocketProviderTrack(pocketQQ, "demoTrack007", "雨停在四点半", "灰蓝气象台"),
		pocketProviderTrack(pocketQQ, "demoTrack008", "玻璃窗里的月亮", "小满"),
		pocketProviderTrack(pocketQQ, "demoTrack009", "楼下的旧书店", "一页纸"),
		pocketProviderTrack(pocketQQ, "demoTrack010", "凌晨的路灯", "无眠电台"),
		pocketProviderTrack(pocketQQ, "demoTrack011", "风把信送到春天", "小满"),
		pocketProviderTrack(pocketQQ, "demoTrack012", "城市慢慢亮了", "日出之前"),
	}
	if !s.addMusic(tracks) {
		t.Fatal(s.pocket.notice)
	}
	v.SetSize(s.pocketWidth(), s.pocketHeight())
	v.Frame()
	return s, v, tracks
}

func pocketLibraryInput(t *testing.T, v *ui.Tester, field, text string) {
	t.Helper()
	shelfClick(t, v, field)
	v.Key(ui.Cmd, ui.KeyA)
	v.Type(text)
	v.Frame()
}

func TestPocketPlaylistLibraryView(t *testing.T) {
	s, v, songs := pocketLibraryTester(t)
	p := &s.pocket
	lists := []pocketPlaylistImport{
		{Name: "沿海列车", SourceID: "netease:501", Tracks: songs[:6]},
		{Name: "凌晨两点的电台", SourceID: "qq:502", Tracks: songs[6:10]},
		{Name: "写字时听的歌", Tracks: songs[3:]},
		{Name: "留给周日的清晨", Tracks: songs[7:]},
	}
	if !s.importPlaylists(lists) {
		t.Fatal(p.notice)
	}
	shelfClick(t, v, "歌单")
	v.Move(1, 1)
	v.Frame()
	if !v.HasText("我的歌单") || !v.HasText("全部歌曲") || !v.HasText(lists[1].Name) {
		t.Fatal("missing library entries", v.Texts())
	}
	shelfTestImage(t, v, "music-library")
	shelfClick(t, v, lists[0].Name)
	v.Move(1, 1)
	v.Frame()
	if _, ok := v.Find("播放 " + songs[0].Title); !ok {
		t.Fatal("missing playable song", v.Texts())
	}
	shelfTestImage(t, v, "music-detail")
	shelfTestDrag(t, v, "播放 "+songs[0].Title, "播放 "+songs[1].Title)
	reordered := slices.Clone(lists[0].Tracks)
	reordered[0], reordered[1] = reordered[1], reordered[0]
	if !slices.Equal(p.library.playlistTracks(p.library.Playlists[0].ID), reordered) {
		t.Fatal("dragging in playlist detail did not reorder the saved list", p.notice)
	}
	shelfClick(t, v, "返回上一级")
	shelfClick(t, v, "全部歌曲")
	pocketLibraryInput(t, v, "搜索歌名或歌手", "白帆与岛")
	if !v.HasText(songs[2].Title) || !v.HasText(songs[5].Title) || v.HasText(songs[0].Title) {
		t.Fatal("artist search did not filter the catalog", v.Texts())
	}
	pocketLibraryInput(t, v, "搜索歌名或歌手", "云层")
	if !v.HasText(songs[2].Title) || v.HasText(songs[5].Title) {
		t.Fatal("title search did not narrow the results", v.Texts())
	}
	shelfClick(t, v, "加入歌单")
	shelfClick(t, v, lists[2].Name)
	want := append(slices.Clone(lists[2].Tracks), songs[2])
	if !slices.Equal(p.library.playlistTracks(p.library.Playlists[2].ID), want) ||
		!v.HasText(songs[2].Title) || v.HasText(songs[5].Title) {
		t.Fatal("adding a search result lost the filter or changed the wrong playlist", p.notice)
	}
	shelfClick(t, v, "返回上一级")
	if !slices.Equal(p.tracks, songs) {
		t.Fatal("browsing replaced the queue")
	}
	shelfClick(t, v, lists[1].Name)
	shelfClick(t, v, "播放全部")
	if !p.custom || !slices.Equal(p.tracks, lists[1].Tracks) {
		t.Fatal("play all did not load the chosen playlist", p.tracks)
	}
	shelfClick(t, v, "歌单")
	shelfClick(t, v, lists[0].Name)
	shelfClick(t, v, "播放 "+songs[0].Title)
	if p.browser != nil || !p.custom || !slices.Equal(p.tracks, reordered) {
		t.Fatal("selecting a saved song did not restore its playlist order", p.tracks)
	}
}

func TestPocketPlaylistEditView(t *testing.T) {
	s, v, songs := pocketLibraryTester(t)
	p := &s.pocket
	queue := []pocketTrack{songs[4], songs[2], songs[0]}
	p.setQueue(queue, true)
	v.Frame()
	shelfClick(t, v, "歌单")
	shelfClick(t, v, "保存当前队列")
	pocketLibraryInput(t, v, "歌单名称", "往海边开")
	shelfClick(t, v, "保存")
	if len(p.library.Playlists) != 1 || !slices.Equal(p.library.playlistTracks(p.library.Playlists[0].ID), queue) {
		t.Fatal("save queue did not preserve order", p.notice, p.library.Playlists)
	}
	shelfClick(t, v, "返回上一级")
	shelfClick(t, v, "新建歌单")
	pocketLibraryInput(t, v, "歌单名称", "夏日放映室")
	shelfClick(t, v, "保存")
	if len(p.library.Playlists) != 2 || len(p.library.Playlists[1].TrackIDs) != 0 {
		t.Fatal("could not create empty playlist", p.notice)
	}
	id := p.library.Playlists[1].ID
	shelfClick(t, v, "添加歌曲")
	shelfClick(t, v, "选择 "+songs[1].Title)
	v.Move(1, 1)
	v.Frame()
	shelfTestImage(t, v, "music-pick-tracks")
	shelfClick(t, v, "添加所选（1）")
	if !slices.Equal(p.library.playlistTracks(id), []pocketTrack{songs[1]}) {
		t.Fatal("wrong selection saved", p.notice, p.library.Playlists)
	}
	shelfClick(t, v, "重命名歌单")
	pocketLibraryInput(t, v, "歌单名称", "夏夜露天电影")
	shelfClick(t, v, "保存")
	if list, ok := p.library.playlist(id); !ok || list.Name != "夏夜露天电影" {
		t.Fatal("rename changed playlist identity", p.notice)
	}
	v.Move(shelfTestCenter(t, v, "播放 "+songs[1].Title))
	shelfClick(t, v, "从歌单移除")
	if len(p.library.playlistTracks(id)) != 0 || !slices.Equal(p.library.Tracks, songs) {
		t.Fatal("removing a song damaged the library")
	}
	shelfClick(t, v, "返回上一级")
	shelfClick(t, v, "返回上一级")
	v.Move(shelfTestCenter(t, v, "播放 "+queue[0].Title))
	shelfClick(t, v, "加入歌单")
	shelfClick(t, v, "夏夜露天电影")
	if !slices.Equal(p.library.playlistTracks(id), queue[:1]) || !slices.Equal(p.tracks, queue) {
		t.Fatal("adding from the queue changed playback order or added a different song", p.notice)
	}
	shelfClick(t, v, "歌单")
	shelfClick(t, v, "夏夜露天电影")
	shelfClick(t, v, "删除歌单")
	shelfClick(t, v, "取消")
	if _, ok := p.library.playlist(id); !ok {
		t.Fatal("cancel removed the playlist")
	}
	shelfClick(t, v, "删除歌单")
	shelfClick(t, v, "确认删除")
	got, err := s.files.loadPocketMusic()
	if err != nil || len(got.Playlists) != 1 || got.Playlists[0].Name != "往海边开" ||
		!slices.Equal(got.Tracks, songs) || !slices.Equal(p.tracks, queue) || v.HasText("夏夜露天电影") {
		t.Fatal("deleting a playlist affected another list, catalog or queue", err, p.notice, v.Texts())
	}
}
