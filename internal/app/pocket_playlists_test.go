package app

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"dsh-mygo/internal/features/shelf"
)

func TestPocketPlaylistSaveQueueAndEditByID(t *testing.T) {
	s := shelfDesktopFixture(t)
	p := &s.pocket
	a := pocketProviderTrack(pocketNetease, "123", "夜曲", "甲")
	b := pocketProviderTrack(pocketQQ, "00ABCDEF1234", "清晨", "乙")
	if !s.addMusic([]pocketTrack{a, b}) {
		t.Fatal(p.notice)
	}
	s.toggleMusicFavorite(a)
	// Start from the old array-only format.
	p.loaded = false
	s.loadMusic()
	p.setQueue([]pocketTrack{b, a}, true)
	id := s.savePlaylist("", "  同名  ", p.tracks)
	other := s.savePlaylist("", "同名", nil)
	if id == "" || other == "" || id == other {
		t.Fatal("could not save separate playlists", p.notice)
	}
	got, err := s.files.loadPocketMusic()
	if err != nil || !reflect.DeepEqual(got, p.library) || !got.Favorites[a.ID] ||
		!slices.Equal(got.playlistTracks(id), p.tracks) || len(got.playlistTracks(other)) != 0 {
		t.Fatalf("queue or favorites lost on upgrade: %+v, %v", got, err)
	}
	if !s.addPlaylistTrack(other, a) || !s.addPlaylistTrack(other, a) ||
		!s.movePlaylistTrack(id, b.ID, a.ID) || !s.renamePlaylist(other, "新名字") {
		t.Fatal(p.notice)
	}
	if !slices.Equal(p.library.playlistTracks(id), []pocketTrack{a, b}) ||
		!slices.Equal(p.library.playlistTracks(other), []pocketTrack{a}) ||
		p.library.Playlists[0].Name != "同名" || p.library.Playlists[1].Name != "新名字" ||
		!slices.Equal(p.tracks, []pocketTrack{b, a}) {
		t.Fatalf("edit affected another list or queue: %+v", p.library.Playlists)
	}
	if !s.removePlaylistTrack(id, b.ID) || s.removePlaylistTrack(id, b.ID) ||
		s.savePlaylist(id, "同名", []pocketTrack{b, a, b}) != id || !s.renamePlaylist(other, "同名") {
		t.Fatal("failed to remove or replace by ID", p.notice)
	}
	s.forgetMusic(a.ID)
	got, err = s.files.loadPocketMusic()
	if err != nil || !reflect.DeepEqual(got, p.library) || !slices.Equal(got.playlistTracks(id), []pocketTrack{b}) ||
		len(got.playlistTracks(other)) != 0 || got.Favorites[a.ID] {
		t.Fatal("removing a library track left stale references", got, err)
	}
	if !s.deletePlaylist(other) || s.deletePlaylist(other) || len(p.library.Playlists) != 1 ||
		p.library.Playlists[0].ID != id || !s.deletePlaylist(id) {
		t.Fatal("delete affected another playlist", p.notice)
	}
	if got, err := s.files.loadPocketMusic(); err != nil || len(got.Playlists) != 0 || !slices.Equal(got.Tracks, []pocketTrack{b}) {
		t.Fatal("deleting playlists damaged the catalog", got, err)
	}
}

func TestPocketPlaylistBatchRefreshBySource(t *testing.T) {
	s := shelfDesktopFixture(t)
	p := &s.pocket
	a := pocketProviderTrack(pocketNetease, "123", "夜曲", "甲")
	b := pocketProviderTrack(pocketNetease, "456", "夜曲", "乙")
	c := pocketLocalTrack(filepath.Join(t.TempDir(), "本地.mp3"))
	batch := []pocketPlaylistImport{
		{Name: "同名", SourceID: "netease:123", Tracks: []pocketTrack{a, b, a}},
		{Name: "同名", SourceID: "qq:123", Tracks: []pocketTrack{b}},
		{Name: "同名", Tracks: []pocketTrack{a}},
	}
	if !s.importMusicBatch(batch, []pocketTrack{b, c}) || len(p.library.Playlists) != 3 ||
		!slices.Equal(p.library.Tracks, []pocketTrack{a, b, c}) ||
		!slices.Equal(p.library.Playlists[0].TrackIDs, []string{a.ID, b.ID}) {
		t.Fatal("mixed import lost a playlist or duplicated a track", p.library, p.notice)
	}
	before := p.library.Playlists
	s.toggleMusicFavorite(a)
	if !s.renamePlaylist(before[0].ID, "手动改名") ||
		!s.importPlaylists([]pocketPlaylistImport{{Name: "更新", SourceID: "netease:123", Tracks: []pocketTrack{b}}, batch[2]}) {
		t.Fatal(p.notice)
	}
	got, err := s.files.loadPocketMusic()
	if err != nil || !reflect.DeepEqual(got, p.library) || !got.Favorites[a.ID] || len(got.Playlists) != 4 ||
		got.Playlists[0].ID != before[0].ID || got.Playlists[0].Name != "更新" ||
		!slices.Equal(got.Playlists[0].TrackIDs, []string{b.ID}) || !reflect.DeepEqual(before[1:], got.Playlists[1:3]) ||
		got.Playlists[2].ID == got.Playlists[3].ID {
		t.Fatal("source refresh or independent local import failed", got, err)
	}
	path, err := s.files.pocketMusicPath()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || bytes.Contains(data, []byte("https://")) {
		t.Fatal("public links should be reconstructed on load", err)
	}
	if s.importPlaylists(nil) || s.importPlaylists([]pocketPlaylistImport{batch[0], batch[0]}) ||
		s.importPlaylists([]pocketPlaylistImport{batch[0], {Name: "空歌单"}}) ||
		s.importMusicBatch(batch, []pocketTrack{{}}) || s.renamePlaylist(before[0].ID, "x\ny") ||
		s.savePlaylist("", "   ", nil) != "" {
		t.Fatal("accepted invalid batch or edit")
	}
	p.readOnly = true
	if s.deletePlaylist(before[0].ID) || s.removePlaylistTrack(before[0].ID, b.ID) ||
		s.importPlaylists(batch) || !reflect.DeepEqual(got, p.library) {
		t.Fatal("failed write published edits", p.library)
	}
	if after, err := os.ReadFile(path); err != nil || !bytes.Equal(after, data) {
		t.Fatal("rejected edit altered disk state", err)
	}
}

func TestPocketPlaylistLargeBatchCountsUniqueTracks(t *testing.T) {
	s := shelfDesktopFixture(t)
	tracks := make([]pocketTrack, 1200)
	for i := range tracks {
		tracks[i] = pocketProviderTrack(pocketNetease, strconv.Itoa(i+1), "曲目", "")
	}
	longName := strings.Repeat("沿海公路", 80)
	batch := []pocketPlaylistImport{{Name: longName, Tracks: tracks}, {Name: "乙", Tracks: tracks}}
	for i := range tracks {
		batch = append(batch, pocketPlaylistImport{Name: "第" + strconv.Itoa(i+1) + "站", Tracks: tracks[i : i+1]})
	}
	if !s.importMusicBatch(batch, tracks[:1]) {
		t.Fatal(s.pocket.notice)
	}
	l := s.pocket.library
	if len(l.Playlists) != len(batch) || l.Playlists[0].Name != longName ||
		!slices.Equal(l.playlistTracks(l.Playlists[1].ID), tracks) || !slices.Equal(l.Tracks, tracks) {
		t.Fatal("large import was truncated or duplicated")
	}
	if !s.renamePlaylist(l.Playlists[1].ID, longName+" · 返程") {
		t.Fatal(s.pocket.notice)
	}
	before, err := s.files.loadPocketMusic()
	if err != nil || !reflect.DeepEqual(before, s.pocket.library) {
		t.Fatal("large catalog did not survive restart", err)
	}
	extra := pocketProviderTrack(pocketNetease, "99999", "未提交曲目", "")
	if s.importMusicBatch(batch, []pocketTrack{extra, {}}) || !reflect.DeepEqual(s.pocket.library, before) {
		t.Fatal("late error published partial changes")
	}
	if got, err := s.files.loadPocketMusic(); err != nil || !reflect.DeepEqual(got, before) {
		t.Fatal("failed import damaged original library", err)
	}
}

func TestPocketPlaylistCoverReference(t *testing.T) {
	s := shelfDesktopFixture(t)
	const ref = "p1.music.126.net/abcdefghijklmnopqrstuv==/123456789012345678.jpg"
	const raw = "http://" + ref + "?token=discard-this"
	const invalid = "https://example.invalid/track.jpg"
	songs := []pocketTrack{pocketProviderTrack(pocketNetease, "123", "夜曲", "甲")}
	entry := pocketPlaylistImport{Name: "海岸", SourceID: "netease:345", Tracks: songs, Cover: raw}
	if !s.importPlaylists([]pocketPlaylistImport{
		entry,
		{Name: "云层", SourceID: "netease:456", Tracks: songs, Cover: invalid},
		{Name: "橘子", SourceID: "qq:345", Tracks: songs, Cover: raw},
		{Name: "本地", Tracks: songs, Cover: raw},
	}) {
		t.Fatal(s.pocket.notice)
	}
	path, err := s.files.pocketMusicPath()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || bytes.Count(data, []byte(ref)) != 1 || bytes.ContainsAny(data, "?#") ||
		bytes.Contains(data, []byte("://")) || bytes.Contains(data, []byte("discard-this")) {
		t.Fatal("playlist store leaked an image URL or query", err)
	}
	l, err := s.files.loadPocketMusic()
	if err != nil || len(l.Playlists) != 4 {
		t.Fatal("failed to reopen playlists", err)
	}
	first := l.Playlists[0]
	if first.Cover != ref || first.coverURL() == "" || first.coverURL() != pocketCloudPictureURL(raw) {
		t.Fatal("lost canonical thumbnail", first)
	}
	for _, item := range l.Playlists[1:] {
		if item.Cover != "" || item.coverURL() != "" {
			t.Fatal("accepted a non-NetEase or unsafe image", item)
		}
	}
	if !s.renamePlaylist(first.ID, "山海") ||
		!s.addPlaylistTrack(first.ID, pocketProviderTrack(pocketNetease, "789", "晨光", "乙")) ||
		s.pocket.library.Playlists[0].Cover != ref {
		t.Fatal("manual edits lost cover", s.pocket.notice)
	}
	for _, cover := range []string{"", invalid, strings.Replace(raw, "123456789", "987654321", 1)} {
		entry.Cover = cover
		want := ref
		if cover != "" && cover != invalid {
			want = strings.Replace(ref, "123456789", "987654321", 1)
		}
		if !s.importPlaylists([]pocketPlaylistImport{entry}) || s.pocket.library.Playlists[0].Cover != want {
			t.Fatal("refresh did not preserve or replace the cover", s.pocket.notice)
		}
	}
	for _, bad := range []string{"https://" + ref, ref + "?token=secret", invalid} {
		l.Playlists[0].Cover = bad
		if l.Playlists[0].coverURL() != "" || !errors.Is(s.files.savePocketMusic(l), shelf.ErrStorage) {
			t.Fatal("accepted noncanonical image reference", bad)
		}
	}
}

func TestPocketPlaylistDamagedLibraryReadOnly(t *testing.T) {
	s := shelfDesktopFixture(t)
	if err := os.MkdirAll(s.files.dir, 0700); err != nil {
		t.Fatal(err)
	}
	path, err := s.files.pocketMusicPath()
	if err != nil {
		t.Fatal(err)
	}
	const list = `{"id":"abc","name":"夜曲","sourceId":"netease:123","trackIds":[]}`
	for _, raw := range []string{
		`{"tracks":[]}`, `{"tracks":[],"playlists":[],"playlists":[]}`,
		`{"tracks":[],"playlists":[` + list + `,` + list + `]}`,
		`{"tracks":[],"playlists":[` + list + `,` + strings.ReplaceAll(list, "abc", "xyz") + `]}`,
		`{"tracks":[],"playlists":[{"id":"abc","name":"夜曲","trackIds":["missing"]}]}`,
		`{"tracks":[],"playlists":[{"id":"abc","name":"夜曲","trackIds":[],"url":"x"}]}`,
	} {
		if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		if got, err := s.files.loadPocketMusic(); !errors.Is(err, shelf.ErrStorage) || len(got.Playlists) != 0 {
			t.Fatalf("accepted malformed playlist library %q: %+v, %v", raw, got, err)
		}
		s.pocket.loaded = false
		s.pocket.readOnly = false
		if s.savePlaylist("", "未保存", nil) != "" || !s.pocket.readOnly {
			t.Fatal("damaged library was writable")
		}
		if data, err := os.ReadFile(path); err != nil || string(data) != raw {
			t.Fatal("damaged library was overwritten", err)
		}
	}
}
