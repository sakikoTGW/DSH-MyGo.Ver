package app

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"
)

func TestPocketAvailabilityRoundTrip(t *testing.T) {
	f := &shelfFiles{dir: t.TempDir()}
	a := loadPocketAvailability(f)
	path, err := a.path()
	if err != nil {
		t.Fatal(err)
	}
	placeholder := pocketProviderTrack(pocketNetease, "123", "", "")
	original := pocketProviderTrack(pocketNetease, "123", "Private title", "Artist")
	alternate := pocketProviderTrack(pocketQQ, "00ABCDEF1234", original.Title, original.Artist)
	meta := pocketTrack{Source: "清单", Title: original.Title, Artist: original.Artist}
	meta.ID = pocketMetadataID(meta.Source, meta.Title, meta.Artist)
	unavailable := pocketProviderTrack(pocketNetease, "124", "Unavailable", "Artist")
	a.remember(placeholder, placeholder)
	a.remember(meta, alternate)
	a.remember(unavailable, pocketTrack{})
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("remember wrote a file before flush", err)
	}
	if err := a.flush(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || bytes.Contains(data, []byte("https://")) || bytes.Contains(data, []byte("Private")) ||
		bytes.Contains(data, []byte("Artist")) {
		t.Fatal("only IDs should be persisted", string(data), err)
	}
	a = loadPocketAvailability(f)
	for input, want := range map[pocketTrack]pocketTrack{original: original, meta: alternate, unavailable: {}} {
		if got, known := a.lookup(input); !known || got != want {
			t.Fatalf("lookup(%s) = %+v, %t", input.ID, got, known)
		}
		a.remember(input, want)
	}
	stamp := time.Unix(1700000000, 0)
	if err := os.Chtimes(path, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	if err := a.flush(); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(path); err != nil || !info.ModTime().Equal(stamp) {
		t.Fatal("an unchanged scan rewrote the cache", err)
	}
	a.forget(meta)
	if err := a.flush(); err != nil {
		t.Fatal(err)
	}
	if _, known := loadPocketAvailability(f).lookup(meta); known {
		t.Fatal("forgotten track returned after restart")
	}
}

func TestPocketAvailabilityMigrateAbbreviatedTitles(t *testing.T) {
	f := &shelfFiles{dir: t.TempDir()}
	path, err := loadPocketAvailability(f).path()
	if err != nil {
		t.Fatal(err)
	}
	const legacy = `{"netease:316686":"qq:000MRRQh4Vc0UN","qq:000MRRQh4Vc0UN":"qq:000MRRQh4Vc0UN",
		"qq:0048yONg1OiVyU":"netease:123","netease:12":"netease:13","netease:14":"-"}`
	if err := os.WriteFile(path, []byte(legacy), 0600); err != nil {
		t.Fatal(err)
	}
	a := loadPocketAvailability(f)
	for _, id := range []string{"netease:316686", "qq:0048yONg1OiVyU", "netease:14"} {
		if _, known := a.lookup(pocketTrack{ID: id}); known {
			t.Fatal("stale match survived", id)
		}
	}
	if len(a.catalog) != 2 || a.catalog["netease:12"] != "netease:13" || a.catalog["qq:000MRRQh4Vc0UN"] != "qq:000MRRQh4Vc0UN" {
		t.Fatal("lost unrelated matches", a.catalog)
	}
	if err := a.flush(); err != nil {
		t.Fatal(err)
	}
	if got := loadPocketAvailability(f); len(got.catalog) != 2 || got.version != 0 {
		t.Fatal("migration repeated", got.catalog)
	}
}

func TestPocketAvailabilityLocalReplacement(t *testing.T) {
	a := loadPocketAvailability(nil)
	song := pocketLocalTrack(filepath.Join(t.TempDir(), "local.mp3"))
	a.remember(song, pocketTrack{})
	if rec, ok := a.checked(song); !ok || rec.ID != "" {
		t.Fatal("missing file should be a known miss")
	}
	write := func(path string) {
		t.Helper()
		if err := os.WriteFile(path, []byte("data"), 0600); err != nil {
			t.Fatal(err)
		}
		stamp := time.Unix(1700000000, 0)
		if err := os.Chtimes(path, stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}
	write(song.Path)
	if _, ok := a.checked(song); ok {
		t.Fatal("newly created audio needs another check")
	}
	a.remember(song, song)
	if rec, ok := a.checked(song); !ok || rec != song {
		t.Fatal("unchanged local file missed the cache")
	}
	if err := os.Rename(song.Path, song.Path+".old"); err != nil {
		t.Fatal(err)
	}
	write(song.Path)
	if rec, ok := a.lookup(song); !ok || rec != song {
		t.Fatal("UI lookup must not consult the filesystem")
	}
	if _, ok := a.checked(song); ok {
		t.Fatal("a replacement with identical size and timestamp kept the old result")
	}
	a.remember(song, song)
	if err := os.WriteFile(song.Path, []byte("new content"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, ok := a.checked(song); ok {
		t.Fatal("in-place file change kept the old result")
	}
	a.remember(song, song)
	if err := os.Remove(song.Path); err != nil {
		t.Fatal(err)
	}
	if _, ok := a.checked(song); ok {
		t.Fatal("deleted audio remained playable")
	}
}

func TestPocketAvailabilityUntrustedDataAndWriteRetry(t *testing.T) {
	f := &shelfFiles{dir: t.TempDir()}
	original := pocketProviderTrack(pocketNetease, "1", "Title", "Artist")
	other := pocketProviderTrack(pocketQQ, "00ABCDEF1234", "Title", "Artist")
	if err := f.savePocketMusic(pocketMusicLibrary{Tracks: []pocketTrack{original}}); err != nil {
		t.Fatal(err)
	}
	path, err := loadPocketAvailability(f).path()
	if err != nil {
		t.Fatal(err)
	}
	for _, data := range []string{
		`{"netease:1":"qq:invalid"}`, `{"netease:1":null}`, `{"netease:1":"local:private"}`,
		`{"netease:1":"https://example.invalid/?token=secret"}`, `{"netease:1":"netease:2"} []`,
	} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if _, known := loadPocketAvailability(f).lookup(original); known {
			t.Fatal("trusted an invalid cache", data)
		}
	}
	a := loadPocketAvailability(f)
	badURL, badSource := other, other
	badURL.URL += "?token=secret"
	badSource.Source = pocketNetease
	for _, recording := range []pocketTrack{badURL, badSource, pocketLocalTrack(filepath.Join(f.dir, "temp.mp3"))} {
		a.remember(original, recording)
		if _, known := a.lookup(original); known {
			t.Fatal("accepted invalid recording", recording)
		}
	}
	a.remember(original, other)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	if err := a.flush(); err == nil {
		t.Fatal("replaced an unsafe cache path")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := a.flush(); err != nil {
		t.Fatal(err)
	}
	if rec, known := loadPocketAvailability(f).lookup(original); !known || rec != other {
		t.Fatal("failed write lost the pending change")
	}
	if lib, err := f.loadPocketMusic(); err != nil || len(lib.Tracks) != 1 || lib.Tracks[0] != original {
		t.Fatal("cache operation modified the music library", err)
	}
}

func TestPocketAvailabilityConcurrentBatches(t *testing.T) {
	f := &shelfFiles{dir: t.TempDir()}
	a := loadPocketAvailability(f)
	track := func(i int) pocketTrack {
		return pocketProviderTrack(pocketNetease, strconv.Itoa(i+1), "", "")
	}
	var wg sync.WaitGroup
	for worker := range 8 {
		wg.Go(func() {
			for i := range 256 {
				song := track(worker*256 + i)
				a.remember(song, pocketTrack{})
				a.forget(song)
				a.remember(song, song)
				if rec, known := a.lookup(song); !known || rec != song {
					t.Errorf("missing %s", song.ID)
				}
				if i == 128 {
					if err := a.flush(); err != nil {
						t.Error(err)
					}
				}
			}
		})
	}
	wg.Wait()
	if err := a.flush(); err != nil {
		t.Fatal(err)
	}
	reopened := loadPocketAvailability(f)
	for i := range 2048 {
		if rec, known := reopened.lookup(track(i)); !known || rec != track(i) {
			t.Fatal("snapshot lost a concurrent update", i)
		}
	}
}
