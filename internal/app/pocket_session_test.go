package app

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"dsh-mygo/internal/features/shelf"
)

func TestPocketSessionRestoresCloudQueueWithoutImportOrAutoplay(t *testing.T) {
	s := shelfDesktopFixture(t)
	s.loadMusic()
	p := &s.pocket
	local := pocketLocalTrack(filepath.Join(t.TempDir(), "旧唱片.mp3"))
	saved := pocketProviderTrack(pocketNetease, "112", "曲库里的歌", "青山")
	list := s.savePlaylist("", "夜行列车", []pocketTrack{saved, local})
	if list == "" {
		t.Fatal(p.notice)
	}
	path, err := s.files.pocketMusicPath()
	if err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	cloud := pocketProviderTrack(pocketNetease, "145", "北岸", "池月")
	qq := pocketProviderTrack(pocketQQ, "00ABCDEF1234", "夏天来信", "白露")
	queue := []pocketTrack{qq, local, cloud, saved}
	p.setQueue(queue, true)
	p.lastPlaylist, p.current, p.nextID = list, cloud, local.ID
	p.mode, p.desktopLyrics = pocketShuffle, pocketLyricsStage
	styles := [2]pocketLyricStyle{{Size: 110, X: 15, Y: 80, Offset: -240}, {Opacity: 75, Speed: 115, Range: 90}}
	p.lyricStyles = styles
	p.position, p.duration, p.playing = 81402, 230000, true
	p.path = filepath.Join(t.TempDir(), "unrelated-buffer.mp3")
	p.media = pocketTrack{Title: "临时匹配", URL: "https://example.invalid/temporary?token=secret"}
	p.closeMusic()

	sessionPath, err := s.files.pocketSessionPath()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(sessionPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, private := range []string{"https:", "token", "unrelated-buffer", "临时匹配", "旧唱片", saved.Title} {
		if bytes.Contains(raw, []byte(private)) {
			t.Fatalf("session leaked %q", private)
		}
	}
	s.loadMusic()
	if !slices.Equal(p.tracks, queue) || !p.custom || p.current != cloud || p.nextID != local.ID || p.lastPlaylist != list {
		t.Fatalf("failed to restore order, current track or playlist: %+v, %q", p.tracks, p.notice)
	}
	if p.mode != pocketShuffle || p.desktopLyrics != pocketLyricsStage || p.lyricStyles != styles {
		t.Fatal("lost playback mode or independent lyric styles")
	}
	if p.keepMusic() || p.audio != nil || p.playing || p.end != nil || p.lyricWindow != nil || p.media.ID != "" {
		t.Fatal("restoring a selection must never start playback, lyrics or a device")
	}
	if p.position != 81402 || p.duration != 230000 || p.resumePosition(cloud) != 81402 || p.resumePosition(qq) != 0 {
		t.Fatal("resume offset was lost or applied to a different track")
	}
	if after, err := os.ReadFile(path); err != nil || !bytes.Equal(before, after) || len(p.library.Tracks) != 2 {
		t.Fatal("listening to an unsaved playlist changed the library")
	}
	p.position = p.duration
	if p.resumePosition(cloud) != 0 {
		t.Fatal("a completed song would resume at its end")
	}
}

func TestPocketSessionDropsRemovedReferences(t *testing.T) {
	s := shelfDesktopFixture(t)
	a := pocketProviderTrack(pocketNetease, "169", "第一首", "月光")
	b := pocketProviderTrack(pocketNetease, "173", "第二首", "雨声")
	c := pocketLocalTrack(filepath.Join(t.TempDir(), "第三首.wav"))
	p := &s.pocket
	p.lastPlaylist = s.savePlaylist("", "收藏", []pocketTrack{a, b, c})
	if p.lastPlaylist == "" {
		t.Fatal(p.notice)
	}
	p.setQueue([]pocketTrack{c, a, b}, true)
	p.current, p.nextID = a, c.ID
	p.position, p.duration = 12345, 60000
	p.closeMusic()
	// Simulate removal and a title correction after the last checkpoint.
	b.Title = "雨后的第二首"
	if err := s.files.savePocketMusic(pocketMusicLibrary{Tracks: []pocketTrack{b}}); err != nil {
		t.Fatal(err)
	}
	s.loadMusic()
	if !slices.Equal(p.tracks, []pocketTrack{b}) || !p.custom || p.current.ID != "" || p.nextID != "" ||
		p.lastPlaylist != "" || p.position != 0 || p.duration != 0 {
		t.Fatalf("resurrected a removed song or playlist: %+v, %q", p.tracks, p.notice)
	}
}

func TestPocketSessionStopKeepsQueueAndPreferences(t *testing.T) {
	s := shelfDesktopFixture(t)
	s.loadMusic()
	p := &s.pocket
	queue := []pocketTrack{pocketProviderTrack(pocketNetease, "567", "遥远的站台", "月光")}
	p.setQueue(queue, true)
	p.current, p.path = queue[0], "playing.mp3"
	p.position, p.duration = 45678, 250000
	p.mode, p.desktopLyrics = pocketLoop, pocketLyricsScroll
	p.lyricStyles[0].Offset = -350
	p.rememberMusic()
	s.stopPocketMusic()
	if p.desktopLyrics != pocketLyricsOff || p.current.ID != "" {
		t.Fatal("stop must still clear the live playback and overlay")
	}
	p.restoreStoppedLyrics()
	if p.desktopLyrics != pocketLyricsScroll {
		t.Fatal("a later play lost the lyric preference")
	}
	s.stopPocketMusic()
	p.closeMusic()
	s.loadMusic()
	if p.current.ID != "" || p.position != 0 || p.duration != 0 || p.desktopLyrics != pocketLyricsScroll ||
		p.lyricStyles[0].Offset != -350 || p.mode != pocketLoop || !slices.Equal(p.tracks, queue) {
		t.Fatal("explicit stop restored a playhead or forgot the queue and preferences")
	}
}

func TestPocketSessionCheckpointsAndFinalFlush(t *testing.T) {
	s := shelfDesktopFixture(t)
	s.loadMusic()
	p := &s.pocket
	track := pocketProviderTrack(pocketNetease, "120", "", "")
	p.setQueue([]pocketTrack{track}, true)
	p.current, p.playing, p.duration = track, true, 180000
	p.rememberMusic()
	if p.session == nil {
		t.Fatal("missing session")
	}
	p.session.flush()
	for i := 1; i <= 1200; i++ {
		p.position = i * 16
		p.rememberMusic()
	}
	if p.session.last.Position != 0 {
		t.Fatal("frame-by-frame progress queued a disk write")
	}
	p.position = 31680
	p.rememberMusic()
	p.session.flush()
	if d, err := s.files.readMusicSession(); err != nil || d.Player == nil || d.Player.Position != 31680 {
		t.Fatalf("missing progress checkpoint: %v", err)
	}
	p.playing, p.position = false, 32800
	p.rememberMusic()
	if p.session.last.Position != 32800 {
		t.Fatal("pause did not checkpoint the exact playhead")
	}
	p.tracks[0].Title = "迟来的歌名"
	p.musicTitlesChanged()
	p.position = 32886
	p.closeMusic()
	s.loadMusic()
	if p.current.Title != "迟来的歌名" || p.position != 32886 {
		t.Fatal("a pending write overrode the final title batch or shutdown playhead")
	}
}

func TestPocketSessionRejectsCorruptOrUnsafeState(t *testing.T) {
	s := shelfDesktopFixture(t)
	path, err := s.files.pocketSessionPath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(s.files.dir, 0700); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{
		"", "null", "{}", `{"version":1,"player":null}`, `{"version":2,"player":{}}`,
		`{"version":1,"player":{"lyrics":9}}`, `{"version":1,"player":{"mode":8}}`,
		`{"version":1,"player":{"current":"netease:999","position":22,"duration":1}}`,
		`{"version":1,"player":{"custom":true},"queue":[{"id":"netease:1","url":"https://invalid.test"}]}`,
		`{"version":1,"player":{"custom":true},"queue":[{"id":"netease:1"},{"id":"netease:1"}]}`,
		`{"version":1,"player":{"custom":true},"queue":[{"id":"local:bad","title":"test"}]}`,
		`{"version":1,"player":{"current":"https://example.invalid"}}`,
		`{"version":1,"player":{}} []`,
	} {
		if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := s.files.readMusicSession(); !errors.Is(err, shelf.ErrStorage) {
			t.Fatalf("accepted %q, error %v", raw, err)
		}
	}
	s.loadMusic()
	if s.pocket.readOnly || s.pocket.session != nil || s.pocket.notice == "" {
		t.Fatal("damaged playback state must not disable the library or permit a silent overwrite")
	}
	before, err := os.ReadFile(path)
	if err != nil || !s.addMusic([]pocketTrack{pocketProviderTrack(pocketNetease, "120", "清晨", "白露")}) {
		t.Fatal("library is no longer writable")
	}
	s.pocket.closeMusic()
	if after, err := os.ReadFile(path); err != nil || !bytes.Equal(after, before) {
		t.Fatal("damaged file was overwritten")
	}
	unsafe := shelfFiles{dir: t.TempDir()}
	if err := os.Mkdir(filepath.Join(unsafe.dir, "pocket-session.json"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := unsafe.pocketSessionPath(); !errors.Is(err, shelf.ErrStorage) {
		t.Fatal("accepted a non-regular session file")
	}
}
