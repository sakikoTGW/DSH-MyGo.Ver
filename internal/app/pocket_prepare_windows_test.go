//go:build windows

package app

import (
	"encoding/binary"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo"
)

// The synthetic tracks from pocketSilentTrack have no audible samples.
// Verify the offset of the queued buffers too, so changing just the clock
// while feeding the stream from the beginning cannot pass this test.
func checkPocketPreparedStart(t *testing.T, path string, prepared *pocketPrepared, duration int, reused bool) {
	t.Helper()
	var a pocketAudio
	defer a.Close()
	start := duration / 2
	if err := a.openAt(path, start, prepared); err != nil {
		t.Fatal(err)
	}
	if (a.reader == nil) != reused {
		t.Fatalf("expected prepared index reuse = %t", reused)
	}
	if playing, position, length := a.Status(); !playing || position < start || position >= length || length != duration {
		t.Fatalf("mid-track start: playing=%t position=%d length=%d, wanted %d/%d", playing, position, length, start, duration)
	}
	var queuedAt, expected, end int64
	err := a.command(false, func() error {
		queuedAt, end = a.cursor, a.track.end
		for i := range a.queued {
			queuedAt -= int64(a.buffers.headers[(a.first+i)%len(a.buffers.headers)].length)
		}
		var err error
		expected, err = a.track.offset(start)
		return err
	})
	if err != nil || queuedAt < expected || queuedAt >= end {
		t.Fatalf("first queued byte = %d, expected [%d, %d): %v", queuedAt, expected, end, err)
	}
	if prepared.track.file != nil {
		t.Fatal("the prepared index took ownership of the playback handle")
	}
}

// A Next gesture early in a long track must use the already chosen track
// and its prepared index, including in shuffle.
func TestPocketPrepareEarlyNext(t *testing.T) {
	s := shelfDesktopFixture(t)
	p := &s.pocket
	a := pocketLocalTrack(pocketLongSilence(t, ".mp3"))
	b := pocketLocalTrack(pocketSilentTrack(t, ".mp3"))
	p.current, p.tracks, p.duration, p.position, p.playing, p.mode = a, []pocketTrack{a, b}, 180000, 1200, true, pocketShuffle
	p.audio = &pocketPlayback{}
	if err := p.audio.Open(a.Path); err != nil {
		t.Fatal(err)
	}
	s.window = &mygo.Window{}
	defer func() { s.window = nil }()
	s.prepareNextMusic()
	next, ok := p.nextSong(1, false)
	if !ok || next != b || p.warm == nil {
		t.Fatal("early skip wasn't prepared", next)
	}
	file := p.takeBuffer(b.ID).resolve(t.Context(), b)
	if file.err != nil || file.prepared == nil {
		t.Fatal("missing index", file.err)
	}
	if file.cleanup != nil {
		defer file.cleanup()
	}
	when := time.Now()
	if err := p.audio.openAt(file.path, 0, file.prepared); err != nil {
		t.Fatal(err)
	}
	elapsed := time.Since(when)
	if playing, _, length := p.audio.Status(); !playing || length != file.prepared.track.duration {
		t.Fatal("did not switch")
	}
	t.Log("prepared MP3 device handoff", elapsed)
}

func TestPocketShuffleRecentIsNotPlayNext(t *testing.T) {
	s := shelfDesktopFixture(t)
	p := &s.pocket
	a := pocketProviderTrack(pocketNetease, "1001", "One", "")
	b := pocketProviderTrack(pocketNetease, "1002", "Two", "")
	p.current, p.tracks, p.recentID = b, []pocketTrack{a, b}, a.ID
	p.playing, p.mode, p.audio = true, pocketShuffle, &pocketPlayback{}
	s.window = &mygo.Window{}
	defer func() { s.window = nil }()
	s.prepareNextMusic()
	if next, ok := p.nextSong(1, false); !ok || next != a || p.warm != nil || p.nextID != "" {
		t.Fatal("shuffle must reuse the recent file without scheduling Play Next")
	}
	p.discardBuffer()
	p.mode = pocketSequence
	if _, ok := p.nextSong(1, true); ok {
		t.Fatal("shuffle choice survived a switch to sequential playback")
	}
	p.playNext(a)
	p.discardBuffer()
	if next, ok := p.nextSong(1, true); !ok || next != a {
		t.Fatal("explicit Play Next was discarded")
	}
}

func TestPocketPrepareAudioOpenAt(t *testing.T) {
	for _, ext := range []string{".wav", ".mp3"} {
		t.Run(ext, func(t *testing.T) {
			path := pocketSilentTrack(t, ext)
			prepared := preparePocketAudio(path)
			if prepared == nil || prepared.info == nil || prepared.track.file != nil || prepared.track.duration < 4000 {
				t.Fatal("preparation did not leave a detached seek index")
			}
			checkPocketPreparedStart(t, path, prepared, prepared.track.duration, true)
		})
	}
}

func TestPocketPrepareAudioFileChanged(t *testing.T) {
	for _, ext := range []string{".wav", ".mp3"} {
		t.Run(ext, func(t *testing.T) {
			path := pocketSilentTrack(t, ext)
			stale := preparePocketAudio(path)
			if stale == nil {
				t.Fatal("preparation failed")
			}
			var duration int
			if ext == ".wav" {
				// Preserve size and modification time while changing the file
				// identity. The same number of samples now spans two seconds.
				data, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				binary.LittleEndian.PutUint32(data[24:], 16000)
				binary.LittleEndian.PutUint32(data[28:], 32000)
				if err := os.Rename(path, path+".previous"); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, data, 0600); err != nil {
					t.Fatal(err)
				}
				duration = 2000
			} else {
				// Keep the same file identity but shorten the stream in place.
				const frames = 120
				if err := os.Truncate(path, frames*417); err != nil {
					t.Fatal(err)
				}
				duration = frames * 1152 * 1000 / 44100
			}
			stamp := stale.info.ModTime()
			if err := os.Chtimes(path, stamp, stamp); err != nil {
				t.Fatal(err)
			}
			checkPocketPreparedStart(t, path, stale, duration, false)
			fresh := preparePocketAudio(path)
			if fresh == nil || fresh.track.duration != duration || stale.track.duration == duration {
				t.Fatal("replacement index was missing, stale, or mutated the original")
			}
			checkPocketPreparedStart(t, path, fresh, duration, true)
		})
	}
}

func TestPocketPrepareRecentOwnership(t *testing.T) {
	first := pocketProviderTrack(pocketNetease, "111", "First", "Artist")
	second := pocketProviderTrack(pocketNetease, "222", "Second", "Artist")
	alternate := pocketProviderTrack(pocketQQ, "0048yONg1OiVyU", "First", "Artist")

	t.Run("take transfers cleanup by queue identity", func(t *testing.T) {
		var p pocketPlayerState
		path := pocketSilentTrack(t, ".mp3")
		removed := 0
		p.current, p.media, p.path = first, alternate, path
		p.cleanup = func() {
			removed++
			if err := os.Remove(path); err != nil {
				t.Error(err)
			}
		}
		p.retireRecording(second.ID)
		if p.cleanup != nil || p.takeRecent(alternate.ID) != nil || p.takeRecent(second.ID) != nil {
			t.Fatal("unexpected ownership transfer")
		}
		got := p.takeRecent(first.ID)
		if got == nil || got.path != path || got.recording != alternate || got.cleanup == nil || p.takeRecent(first.ID) != nil {
			t.Fatal("lost the matched recording or handed it out twice")
		}
		p.dropRecent()
		if removed != 0 {
			t.Fatal("the player removed a file owned by the next request")
		}
		got.cleanup()
		p.dropRecent()
		if removed != 1 {
			t.Fatalf("file removed %d times", removed)
		}
	})

	t.Run("replace and drop", func(t *testing.T) {
		var p pocketPlayerState
		var a, b int
		p.current, p.path, p.cleanup = first, "a.mp3", func() { a++ }
		p.retireRecording(second.ID)
		p.current, p.path, p.cleanup = second, "b.mp3", func() { b++ }
		p.retireRecording(first.ID)
		if a != 1 || b != 0 || p.takeRecent(first.ID) != nil || p.recentID != second.ID {
			t.Fatal("incorrect eviction", a, b)
		}
		p.dropRecent()
		p.dropRecent()
		if a != 1 || b != 1 || p.recentID != "" || p.recent != nil || p.cleanup != nil {
			t.Fatal("incorrect cleanup", a, b)
		}
	})

	t.Run("same recording and local track", func(t *testing.T) {
		for _, track := range []pocketTrack{first, pocketLocalTrack(pocketSilentTrack(t, ".wav"))} {
			var p pocketPlayerState
			calls := 0
			p.current, p.path, p.cleanup = track, "current.mp3", func() { calls++ }
			if track.Path != "" {
				p.path = track.Path
			}
			p.retireRecording(first.ID)
			if calls != 1 || p.recent != nil || p.cleanup != nil {
				t.Fatal("unnecessary recent entry or cleanup was not transferred")
			}
			p.dropRecent()
			if calls != 1 {
				t.Fatal("duplicate cleanup")
			}
		}
	})
}
