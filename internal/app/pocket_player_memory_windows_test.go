//go:build windows

package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// Run separately in a fresh process for each first format, e.g.
// $env:MYGO_POCKET_PLAYER_PROBE="wav"; go test ./internal/app -run '^TestPocketPlayerMemory$' -count=1 -v.
// Includes MyGo's headless Frames and real WinMM playback, but not a native
// window, compositor, or graphics driver. No user files or volume changes.
func TestPocketPlayerMemory(t *testing.T) {
	first := os.Getenv("MYGO_POCKET_PLAYER_PROBE")
	if first != "wav" && first != "mp3" {
		t.Skip("Set MYGO_POCKET_PLAYER_PROBE=wav or mp3 to measure player memory")
	}
	paths := []string{pocketLongSilence(t, ".wav"), pocketLongSilence(t, ".mp3")}
	// Exercise actual cover decoding and LRC sync as well as the bare record.
	if os.Getenv("MYGO_POCKET_PROBE_COVER") != "" {
		for _, path := range paths {
			base := strings.TrimSuffix(path, filepath.Ext(path))
			if err := os.WriteFile(base+".jpg", pocketTestCover(t, 160), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(base+".lrc", []byte("[00:00]a\n[00:30]b\n[01:30]c"), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	if first == "mp3" {
		paths[0], paths[1] = paths[1], paths[0]
	}
	s := shelfDesktopFixture(t)
	p := &s.pocket
	s.launchPocket()
	v := ui.NewTester(s.view, pocketBarWidth, shelfBarHeight)
	v.Frame()
	if p.page != "home" {
		t.Fatal("Pocket bar was not shown")
	}

	base := pocketMemorySample()
	t.Logf("bar B: private=%d private-resident=%d resident=%d peak-commit=%d", base.private, base.privateResident, base.resident, base.peakPagefile)
	check := func(stage string) {
		m := pocketMemorySample()
		t.Logf("%s B: private=%+d private-resident=%+d resident=%+d process-peak-commit-vs-base=%+d",
			stage, int64(m.private)-int64(base.private), int64(m.privateResident)-int64(base.privateResident),
			int64(m.resident)-int64(base.resident), int64(m.peakPagefile)-int64(base.pagefile))
		const limit = 5_000_000
		if m.private > base.private+limit || m.peakPagefile > max(base.peakPagefile, base.pagefile+limit) {
			t.Errorf("player private commit exceeded %d added bytes during %s", limit, stage)
		}
	}
	shelfClick(t, v, "音乐")
	v.SetSize(s.pocketWidth(), s.pocketHeight())
	v.Frame()
	if !v.HasText("选择或拖入音乐") {
		t.Fatal(v.Texts())
	}
	check("empty player")
	s.importMusic(paths, false)
	var lyrics *ui.Tester
	v.SetSize(s.pocketWidth(), s.pocketHeight())
	v.Frame()
	if len(p.tracks) != 2 || !v.HasText("播放队列 · 2") {
		t.Fatalf("tracks=%v error=%q", p.tracks, p.notice)
	}
	check("playlist")

	// The headless tester has no native window event queue. Resolve and
	// open the selected local file synchronously, like playTrack on success.
	p.audio = &pocketPlayback{}
	for _, track := range []pocketTrack{p.tracks[0], p.tracks[1], p.tracks[0]} {
		path, cleanup, err := resolvePocketTrack(s.ctx, track, "")
		if err != nil {
			t.Fatal(err)
		}
		if cleanup != nil {
			defer cleanup()
		}
		if err := p.audio.Open(path); err != nil {
			t.Fatal(err)
		}
		p.current, p.path, p.peaks = track, path, p.audio.Peaks()
		s.updateMusic()
		p.album = pocketAlbum{id: track.ID}
		p.album.local(path)
		if os.Getenv("MYGO_POCKET_PROBE_COVER") != "" && (p.album.cover == nil || len(p.album.lines) != 3) {
			t.Fatal("artwork missing")
		}
		s.changePocketFace(facePlayer)
		v.SetSize(s.pocketWidth(), s.pocketHeight())
		v.Frame()
		check("open " + filepath.Ext(path))
		shelfClick(t, v, "展开随身听")
		v.SetSize(s.pocketWidth(), s.pocketHeight())
		v.Frame()
		check("expanded " + filepath.Ext(path))
		time.Sleep(650 * time.Millisecond)
		v.Advance(650 * time.Millisecond)
		s.updateMusic()
		v.Frame()
		if !p.playing || p.position < 500 || p.duration < 175000 {
			t.Fatalf("playing=%t position=%d duration=%d", p.playing, p.position, p.duration)
		}
		if len(p.album.lines) > 0 {
			if p.desktopLyrics == pocketLyricsOff {
				shelfClick(t, v, "桌面歌词")
			}
			if lyrics == nil {
				lyrics = ui.NewTester(s.desktopLyricView, 800, 132)
			}
			lyrics.Frame()
			if !lyrics.HasText("a") {
				t.Fatal("missing desktop lyric", lyrics.Texts())
			}
			check("desktop lyrics " + filepath.Ext(path))
			shelfClick(t, v, "0:30 b")
			s.updateMusic()
			if p.position < 28500 || p.position > 31500 {
				t.Fatalf("lyric seek %d", p.position)
			}
			lyrics.Frame()
			if !lyrics.HasText("b") {
				t.Fatal("desktop lyric lost sync after seek", lyrics.Texts())
			}
		}
		shelfClick(t, v, "播放进度") // Click at the midpoint of the waveform.
		time.Sleep(100 * time.Millisecond)
		v.Advance(100 * time.Millisecond)
		s.updateMusic()
		v.Frame()
		if p.position < p.duration/2-2000 || p.position > p.duration/2+2000 || !p.playing {
			t.Fatalf("seek playing=%t position=%d", p.playing, p.position)
		}
		check("seek " + filepath.Ext(path))
		shelfClick(t, v, "暂停")
		v.Frame()
		if p.playing {
			t.Fatal("pause failed")
		}
		check("pause " + filepath.Ext(path))
		shelfClick(t, v, "收起随身听")
		v.SetSize(s.pocketWidth(), s.pocketHeight())
		v.Frame()
	}
	shelfClick(t, v, "返回 Pocket")
	p.closeMusic()
	v.SetSize(pocketBarWidth, shelfBarHeight)
	v.Frame()
	if p.audio != nil || p.page != "home" {
		t.Fatal("player not closed")
	}
	check("closed")
}
