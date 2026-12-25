//go:build windows

package app

import (
	"bufio"
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

const (
	pocketMatchTitle  = "Banger Machine"
	pocketMatchArtist = "Castion / Sweet Harmony"
)

func pocketMatchListEntry(t *testing.T) pocketTrack {
	t.Helper()
	path := filepath.Join(t.TempDir(), "private-playlist.txt")
	if err := os.WriteFile(path, []byte(pocketMatchTitle+" - "+pocketMatchArtist+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	tracks, err := importPocketSource(t.Context(), path)
	if err != nil || len(tracks) != 1 {
		t.Fatal(len(tracks), err)
	}
	song := tracks[0]
	if song.ID != pocketMetadataID("清单", pocketMatchTitle, pocketMatchArtist) || song.URL != "" || song.Path != "" || !song.playable() {
		t.Fatal("expected a selectable entry without a URL", song)
	}
	return song
}

func TestPocketMatchRecording(t *testing.T) {
	for _, original := range []pocketTrack{
		pocketMatchListEntry(t),
		pocketProviderTrack(pocketQQ, "QQ0001234567", pocketMatchTitle, pocketMatchArtist),
	} {
		t.Run(original.Source, func(t *testing.T) {
			var p pocketPlayerState
			first := pocketProviderTrack(pocketNetease, "12", "Opening", "Artist")
			p.started(first, false)
			p.setQueue([]pocketTrack{first, original}, true)
			if got, ok := p.nextSong(1, true); !ok || got != original {
				t.Fatal("skipped entry", got)
			}
			p.playNext(original)
			selected, ok := p.nextSong(1, false)
			if !ok || p.nextID != original.ID || selected != original {
				t.Fatal("wrong queue selection", selected, p.nextID)
			}

			var requests []string
			c := pocketProviderClient()
			c.Transport = pocketRoundTrip(func(r *http.Request) (*http.Response, error) {
				if r.URL.Scheme != "https" || r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
					t.Fatal("expected a guest request")
				}
				requests = append(requests, r.URL.Host+r.URL.Path)
				switch r.URL.Host + r.URL.Path {
				case "u.y.qq.com/cgi-bin/musicu.fcg":
					if original.Source != pocketQQ {
						t.Fatal("unexpected QQ request")
					}
					if r.Method == http.MethodPost {
						return pocketCloudResponse(`{"code":0,"req":{"code":0,"data":{"body":{"song":{"list":[]}}}}}`), nil
					}
					return pocketCloudResponse(`{"req_0":{"data":{"track_info":{"mid":"QQ0001234567","pay":{"pay_play":1}}}}}`), nil
				case "music.163.com/api/search/get/web":
					if r.URL.Query().Get("s") != pocketMatchTitle+" "+pocketMatchArtist {
						t.Fatal("search must contain only title and credits")
					}
					return pocketCloudResponse(`{"code":200,"result":{"songs":[
						{"id":1,"name":"Banger Machine (Live)","artists":[{"name":"Castion"},{"name":"Sweet Harmony"}]},
						{"id":2,"name":"Banger Machine","artists":[{"name":"Unrelated"}]},
						{"id":3,"name":"Banger Machine","artists":[{"name":"Sweet Harmony"},{"name":"Castion"}]}
					]}}`), nil
				case "music.163.com/song/media/outer/url":
					if r.URL.Query().Get("id") != "3.mp3" {
						t.Fatal("resolved a different recording")
					}
					return &http.Response{StatusCode: http.StatusFound, Header: http.Header{"Location": {"https://m1.music.126.net/song.mp3"}}, Body: http.NoBody}, nil
				case "m1.music.126.net/song.mp3":
					return pocketCloudResponse(pocketMediaFixture), nil
				default:
					t.Fatal("unexpected host or path", r.URL.Host, r.URL.Path)
					return nil, nil
				}
			})
			file := c.findRecording(t.Context(), selected, t.TempDir())
			if file.cleanup != nil {
				defer file.cleanup()
			}
			if file.err != nil || file.cleanup == nil || file.path == "" || file.recording.ID != "netease:3" {
				t.Fatal(file.recording, file.err)
			}
			want := []string{"music.163.com/api/search/get/web", "music.163.com/song/media/outer/url", "m1.music.126.net/song.mp3"}
			if original.Source == pocketQQ {
				want = append([]string{"u.y.qq.com/cgi-bin/musicu.fcg", "u.y.qq.com/cgi-bin/musicu.fcg"}, want...)
			}
			if !slices.Equal(requests, want) {
				t.Fatal(requests)
			}
			p.media = file.recording
			p.started(selected, false)
			if p.current != original || p.index(original.ID) != 1 || p.index(file.recording.ID) != -1 || p.recording() != file.recording {
				t.Fatal("alternate media changed the playlist identity", p.current, p.tracks, p.recording())
			}
		})
	}
}

func TestPocketMatchRejectsWrongVersion(t *testing.T) {
	original := pocketMatchListEntry(t)
	for _, candidate := range []pocketTrack{
		pocketProviderTrack(pocketNetease, "1", pocketMatchTitle+" (Live)", pocketMatchArtist),
		pocketProviderTrack(pocketNetease, "2", pocketMatchTitle+" [Remix]", pocketMatchArtist),
		pocketProviderTrack(pocketNetease, "3", pocketMatchTitle, "Another singer"),
		pocketProviderTrack(pocketNetease, "4", pocketMatchTitle, ""),
	} {
		if got := pocketMatches(original, []pocketTrack{candidate}); len(got) != 0 {
			t.Fatal(got)
		}
	}
	original.Artist = ""
	if got := pocketMatches(original, []pocketTrack{
		pocketProviderTrack(pocketNetease, "5", pocketMatchTitle, "First singer"),
		pocketProviderTrack(pocketNetease, "6", pocketMatchTitle, "Second singer"),
	}); len(got) != 0 {
		t.Fatal("ambiguous title", got)
	}
}

func TestPocketMatchTitleAcrossCatalogs(t *testing.T) {
	c := pocketProviderClient()
	calls := 0
	c.Transport = pocketRoundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		switch {
		case r.URL.Path == "/api/search/get/web":
			return pocketCloudResponse(`{"code":200,"result":{"songs":[{"id":1,"name":"Rain","artists":[{"name":"First"}]}]}}`), nil
		case r.URL.Host == "u.y.qq.com" && r.Method == http.MethodPost:
			return pocketCloudResponse(`{"code":0,"req":{"code":0,"data":{"body":{"song":{"list":[{"mid":"002p1g2y3RKJ3f","name":"Rain","singer":[{"name":"Second"}]}]}}}}}`), nil
		default:
			t.Fatal("resolved an ambiguous title", r.URL.Path)
			return nil, nil
		}
	})
	song := pocketTrack{Title: "Rain", Source: "清单", ID: pocketMetadataID("清单", "Rain", "")}
	if file := c.findRecording(t.Context(), song, t.TempDir()); calls != 2 || !errors.Is(file.err, errPocketUnavailable) {
		t.Fatal(calls, file.err)
	}
}

func TestPocketMatchPrivacyAndCancellation(t *testing.T) {
	c := pocketProviderClient()
	c.Transport = pocketRoundTrip(func(*http.Request) (*http.Response, error) {
		t.Fatal("sent a local path, URL or canceled search")
		return nil, nil
	})
	for _, field := range []string{`C:\Users\Private\track.mp3`, "C:/Private/track.mp3", "/home/private/filename", "../private/team/meeting.flac", "private/team/file.opus", "https://example.invalid/private"} {
		for _, pair := range [][2]string{{field, "Artist"}, {"Title", field}} {
			song := pocketTrack{Title: pair[0], Artist: pair[1], Source: "清单", ID: pocketMetadataID("清单", pair[0], pair[1])}
			if file := c.findRecording(t.Context(), song, t.TempDir()); file.err == nil || file.path != "" {
				t.Fatal("matched a path")
			}
		}
	}
	original := pocketMatchListEntry(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if file := c.findRecording(ctx, original, t.TempDir()); !errors.Is(file.err, context.Canceled) {
		t.Fatal(file.err)
	}
	ctx, cancel = context.WithCancel(t.Context())
	defer cancel()
	calls := 0
	c.Transport = pocketRoundTrip(func(*http.Request) (*http.Response, error) {
		calls++
		cancel()
		return nil, context.Canceled
	})
	if file := c.findRecording(ctx, original, t.TempDir()); !errors.Is(file.err, context.Canceled) || calls != 1 || file.path != "" {
		t.Fatal("continued after cancel", calls, file.err)
	}
}

// Explicit public sample only. Index the whole MP3 with the player's real
// parser and seek near the end without opening an audio output device.
func TestPocketMatchLive(t *testing.T) {
	if os.Getenv("MYGO_TEST_POCKET_MATCH") != "1" {
		t.Skip("opt in to public music search and download")
	}
	original := pocketMatchListEntry(t)
	dir := t.TempDir()
	file := pocketProviderClient().findRecording(t.Context(), original, dir)
	if file.cleanup == nil {
		t.Fatal("no playable file", file.err)
	}
	defer func() {
		file.cleanup()
		if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
			t.Error("media was not removed", err)
		}
	}()
	if file.err != nil || file.recording.ID != "netease:1804648011" ||
		pocketSongName(file.recording.Title) != pocketSongName(original.Title) || pocketCredits(file.recording.Artist) != pocketCredits(original.Artist) {
		t.Fatal("wrong public recording", file.recording.ID, file.err)
	}
	f, err := pocketLocalFile(file.path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var track pocketAudioTrack
	if err := track.load(f, bufio.NewReader(f)); err != nil {
		t.Fatal(err)
	}
	// The public recording runs 145.161 seconds. Allow for codec padding.
	if track.format.tag != pocketMP3 || track.frames < 2 || track.duration < 143000 || track.duration > 147000 {
		t.Fatal("expected complete recording", track.frames, track.duration)
	}
	off, err := track.offset(track.duration - 1000)
	if err != nil || off <= track.start || off >= track.end {
		t.Fatal("seek failed", off, err)
	}
	var header [4]byte
	if _, err = f.ReadAt(header[:], off); err != nil {
		t.Fatal(err)
	}
	if length, _, _, _, _ := pocketMP3Frame(header[:]); length <= 0 || off+int64(length) > track.end {
		t.Fatal("missing final second")
	}
	t.Logf("%s: %d frames, %d ms", file.recording.ID, track.frames, track.duration)
}
