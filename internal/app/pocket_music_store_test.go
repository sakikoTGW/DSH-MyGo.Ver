package app

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"dsh-mygo/internal/features/shelf"
)

func TestPocketMusicStoreLibraryAndFavorites(t *testing.T) {
	f := shelfFiles{dir: filepath.Join(t.TempDir(), "shelf")}
	l, err := f.loadPocketMusic()
	if err != nil || len(l.Tracks) != 0 || l.Favorites == nil {
		t.Fatalf("new library: %+v, %v", l, err)
	}
	local := pocketLocalTrack(filepath.Join(t.TempDir(), "夜曲.mp3"))
	online := pocketProviderTrack(pocketNetease, "123", "夜曲", "甲")
	qq := pocketProviderTrack(pocketQQ, "00ABCDEF1234", "早晨", "乙")
	meta := pocketTrack{Source: "清单", Title: "山海", Artist: "甲 & 乙"}
	meta.ID = pocketMetadataID(meta.Source, meta.Title, meta.Artist)
	l.Tracks = []pocketTrack{online, local, meta, qq}
	l.Favorites[local.ID], l.Favorites[qq.ID] = true, true
	if err := f.savePocketMusic(l); err != nil {
		t.Fatal(err)
	}
	path, err := f.pocketMusicPath()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || bytes.Contains(data, []byte("https://")) {
		t.Fatalf("the store should not serialize links: %v", err)
	}
	reopened := shelfFiles{dir: f.dir}
	if got, err := reopened.loadPocketMusic(); err != nil || !reflect.DeepEqual(got, l) {
		t.Fatalf("changed songs or favorites after restart: %+v, %v", got, err)
	}
	delete(l.Favorites, local.ID)
	l.Tracks = l.Tracks[1:]
	if err := reopened.savePocketMusic(l); err != nil {
		t.Fatal(err)
	}
	if got, err := f.loadPocketMusic(); err != nil || !reflect.DeepEqual(got, l) {
		t.Fatalf("library replacement: %+v, %v", got, err)
	}
	if entries, err := os.ReadDir(f.dir); err != nil || len(entries) != 1 || entries[0].Name() != filepath.Base(path) {
		t.Fatalf("unexpected shelf or temporary file: %v, %v", entries, err)
	}
}

func TestPocketMusicStoreRejectsDamagedOrUnsafeInput(t *testing.T) {
	f := shelfFiles{dir: t.TempDir()}
	path, err := f.pocketMusicPath()
	if err != nil {
		t.Fatal(err)
	}
	const track = `{"id":"netease:123","title":"清晨","source":"网易云音乐","favorite":true}`
	for _, raw := range []string{
		"", "null", "{}", "[null]", "[" + track, "[" + track + "] []",
		"[" + track + "," + track + "]",
		"[" + track + `,{"id":"qq:x","source":"QQ音乐","title":"坏记录"}]`,
		`[{"id":"netease:123","source":"网易云音乐","title":"清晨","url":"https://invalid.test/audio"}]`,
	} {
		if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		if got, err := f.loadPocketMusic(); !errors.Is(err, shelf.ErrStorage) || len(got.Tracks) != 0 || len(got.Favorites) != 0 {
			t.Fatalf("accepted a broken or partial library %q: %+v, %v", raw, got, err)
		}
		if data, err := os.ReadFile(path); err != nil || string(data) != raw {
			t.Fatal("damaged library was modified during read")
		}
	}
	for _, bad := range []string{"objects", filepath.Base(path)} {
		unsafe := shelfFiles{dir: t.TempDir()}
		target := filepath.Join(unsafe.dir, bad)
		if bad == "objects" {
			err = os.WriteFile(target, nil, 0600)
		} else {
			err = os.Mkdir(target, 0700)
		}
		if err != nil {
			t.Fatal(err)
		}
		if _, err := unsafe.loadPocketMusic(); !errors.Is(err, shelf.ErrStorage) {
			t.Fatalf("unsafe %s accepted on read: %v", bad, err)
		}
		if err := unsafe.savePocketMusic(pocketMusicLibrary{}); !errors.Is(err, shelf.ErrStorage) {
			t.Fatalf("unsafe %s accepted on save: %v", bad, err)
		}
	}
}

func TestPocketMusicStoreLargeLibraryAndFailedSave(t *testing.T) {
	f := shelfFiles{dir: t.TempDir()}
	l := pocketMusicLibrary{Tracks: make([]pocketTrack, 10000), Favorites: make(map[string]bool)}
	title, artist := strings.Repeat("海岸", 36), strings.Repeat("乐团", 36)
	for i := range l.Tracks {
		track := pocketProviderTrack(pocketNetease, strconv.Itoa(i+1), title, artist)
		l.Tracks[i] = track
		l.Favorites[track.ID] = true
	}
	if err := f.savePocketMusic(l); err != nil {
		t.Fatal(err)
	}
	path, err := f.pocketMusicPath()
	if err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(path); err != nil || info.Size() <= 4<<20 {
		t.Fatal("test catalog should exceed four MiB", err)
	}
	// The buffered encoder must report a failed write, even for a short
	// record which only reaches the writer during the final flush.
	readOnly, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	err = (pocketMusicLibrary{Tracks: l.Tracks[:1]}).encodeMusic(readOnly)
	readOnly.Close()
	if err == nil {
		t.Fatal("failed write was treated as successful")
	}
	temp := l.Tracks[0]
	temp.Path = filepath.Join(t.TempDir(), "pocket-play-123.mp3")
	badURL := l.Tracks[1]
	badURL.URL = "https://invalid.test/media?signed=secret"
	for _, invalid := range []pocketMusicLibrary{
		{Tracks: []pocketTrack{temp}}, {Tracks: []pocketTrack{badURL}},
		{Tracks: []pocketTrack{l.Tracks[0], l.Tracks[0]}}, {Favorites: map[string]bool{"missing": true}},
	} {
		if err := f.savePocketMusic(invalid); err == nil {
			t.Fatal("invalid write accepted")
		}
	}
	if got, err := f.loadPocketMusic(); err != nil || !reflect.DeepEqual(got, l) {
		t.Fatalf("invalid save changed existing catalog: %d tracks, %v", len(got.Tracks), err)
	}
}
