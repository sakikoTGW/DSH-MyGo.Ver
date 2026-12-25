//go:build windows

package app

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Local synthetic silence only. No external player, downloads or user media.
func pocketSilentTrack(t *testing.T, ext string) string {
	t.Helper()
	var data []byte
	if strings.EqualFold(ext, ".mp3") {
		// 128 kbps MPEG-1 Layer III, 44100 Hz, empty granules.
		frame := make([]byte, 417)
		copy(frame, []byte{0xff, 0xfb, 0x90, 0x64})
		data = bytes.Repeat(frame, 160)
	} else {
		const size = 8000 * 2 * 4
		data = make([]byte, 44+size)
		copy(data, "RIFF")
		copy(data[8:], "WAVEfmt ")
		copy(data[36:], "data")
		for i, n := range map[int]uint32{4: size + 36, 16: 16, 24: 8000, 28: 16000, 40: size} {
			binary.LittleEndian.PutUint32(data[i:], n)
		}
		data[20], data[22], data[32], data[34] = 1, 1, 2, 16
	}
	path := filepath.Join(t.TempDir(), "第一首 轻音乐; close all"+ext)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestPocketAudioRejectsInvalidSources(t *testing.T) {
	var a pocketAudio
	a.Close()
	if !errors.Is(a.Toggle(), errPocketNoAudio) || !errors.Is(a.Seek(0), errPocketNoAudio) {
		t.Fatal("unexpected controls on an empty player")
	}
	dir := t.TempDir()
	bad := filepath.Join(dir, "list.mp3")
	if err := os.WriteFile(bad, []byte("ID3\x04\x00\x00\x00\x00\x00\x00#EXTM3U\nhttps://invalid/"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"", "song.mp3", "https://invalid/song.mp3", `C:track.wav`, `\\server\music\track.mp3`,
		`\\?\C:\music\track.wav`, `\\.\pipe\audio.wav`, `C:\a.mp3:stream.wav`, `C:\NUL.wav`, bad, bad + "\x00.wav", bad + "\".wav"} {
		if err := a.Open(p); err == nil {
			a.Close()
			t.Fatalf("accepted invalid source %q", p)
		}
	}
	if !pocketAudioFile("本地.MP3") || !pocketAudioFile("demo.Wav") || pocketAudioFile("song.mp3.exe") || pocketAudioFile("cloud.ncm") {
		t.Fatal("unexpected audio filter")
	}
}

func TestPocketAudioDevice(t *testing.T) {
	for _, ext := range []string{".WAV", ".MP3"} {
		t.Run(ext, func(t *testing.T) {
			var a pocketAudio
			path := pocketSilentTrack(t, ext)
			defer a.Close()
			if err := a.Open(path); err != nil {
				t.Fatal(err)
			}
			time.Sleep(100 * time.Millisecond)
			playing, pos, duration := a.Status()
			t.Logf("playing=%t position=%d duration=%d", playing, pos, duration)
			if !playing || duration < 3500 || duration > 5000 {
				t.Fatal("unexpected playback status")
			}
			if err := a.Toggle(); err != nil {
				t.Fatal(err)
			}
			if playing, _, _ := a.Status(); playing {
				t.Fatal("still playing after pause")
			}
			if err := a.Open(path + ".invalid"); err == nil {
				t.Fatal("invalid source did not fail")
			}
			if err := a.Seek(1500); err != nil {
				t.Fatal(err)
			}
			if playing, pos, length := a.Status(); playing || pos < 1300 || pos > 1700 || length != duration {
				t.Fatalf("paused seek = %t %d/%d", playing, pos, length)
			}
			if err := a.Toggle(); err != nil {
				t.Fatal(err)
			}
			if err := a.Seek(-1); err != nil {
				t.Fatal(err)
			}
			if playing, pos, _ := a.Status(); !playing || pos > 200 {
				t.Fatalf("playing seek = %t %d", playing, pos)
			}
			if err := a.Seek(duration + 500); err != nil {
				t.Fatal(err)
			}
			if playing, pos, _ := a.Status(); playing || pos < duration-100 {
				t.Fatalf("end seek = %t %d/%d", playing, pos, duration)
			}
			if err := a.Toggle(); err != nil {
				t.Fatal(err)
			}
			if playing, pos, _ := a.Status(); !playing || pos > 200 {
				t.Fatalf("restart = %t %d", playing, pos)
			}
			a.Close()
			a.Close()
			if playing, pos, length := a.Status(); playing || pos != 0 || length != 0 {
				t.Fatal("closed player retained state")
			}
		})
	}
}

func TestPocketAudioIndependentPlayers(t *testing.T) {
	var a, b pocketAudio
	defer a.Close()
	defer b.Close()
	if err := a.Open(pocketSilentTrack(t, ".wav")); err != nil {
		t.Fatal(err)
	}
	if err := b.Open(pocketSilentTrack(t, ".wav")); err != nil {
		t.Fatal(err)
	}
	if a.device == b.device {
		t.Fatal("players shared a device")
	}
	a.Close()
	if playing, _, _ := b.Status(); !playing {
		t.Fatal("closing one player stopped the other")
	}
}

func TestPocketAudioQueue(t *testing.T) {
	var player pocketAudio
	defer player.Close()
	for _, path := range []string{pocketSilentTrack(t, ".wav"), pocketSilentTrack(t, ".mp3")} {
		if err := player.Open(path); err != nil {
			t.Fatal(err)
		}
		if err := player.Toggle(); err != nil {
			t.Fatal(err)
		}
		if err := player.Toggle(); err != nil {
			t.Fatal(err)
		}
		playing, _, duration := player.Status()
		if !playing || duration == 0 {
			t.Fatal("pause/resume lost playback")
		}
		if err := player.Seek(duration - 220); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(2 * time.Second)
		for {
			playing, pos, length := player.Status()
			if !playing {
				t.Logf("%s reached %d / %d ms", filepath.Ext(path), pos, length)
				if duration != length || pos < length-30 {
					t.Fatal("natural end was not detectable")
				}
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("track did not finish")
			}
			time.Sleep(25 * time.Millisecond)
		}
		if err := player.Open(path); err != nil {
			t.Fatal(err)
		}
		if playing, pos, _ := player.Status(); !playing || pos > 300 {
			t.Fatal("could not replay the current file")
		}
	}
	player.Close()
	if player.requests != nil || player.device != 0 {
		t.Fatal("device ownership did not end with Close")
	}
}

func TestPocketAudioVariableBitrateIndex(t *testing.T) {
	// An ID3 tag and a 128 kbps opening frame followed by 32 kbps frames
	// exercise the wave mapper's expansion bound and sparse table rollover.
	file, err := os.CreateTemp(t.TempDir(), "variable-*.mp3")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	out := bufio.NewWriter(file)
	out.WriteString("ID3\x04\x00\x00\x00\x00\x00\x00")
	var opening [417]byte
	copy(opening[:], []byte{0xff, 0xfb, 0x90, 0x64})
	out.Write(opening[:])
	var frame [104]byte
	copy(frame[:], []byte{0xff, 0xfb, 0x10, 0x64})
	for range 5000 {
		out.Write(frame[:])
	}
	if err := out.Flush(); err != nil {
		t.Fatal(err)
	}
	if _, err := file.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	var tr pocketAudioTrack
	if err := tr.load(file, bufio.NewReader(file)); err != nil {
		t.Fatal(err)
	}
	if tr.format.avg != 4000 || tr.frames != 5001 || tr.stride < 2 || tr.peaks != ([48]float32{}) {
		t.Fatal("inconsistent MPEG index or gain preview")
	}
	for _, ms := range []int{100, 67890, 129999} {
		off, err := tr.offset(ms)
		want := int64(10 + 417 + (ms*44100/1000/1152-1)*104)
		if err != nil || off != want {
			t.Fatalf("seek %d: got %d, want %d (%v)", ms, off, want, err)
		}
	}
}

func TestPocketAudioReusesBuffersAndRestartsAfterPause(t *testing.T) {
	var p pocketAudio
	defer p.Close()
	first, second := pocketSilentTrack(t, ".wav"), pocketSilentTrack(t, ".wav")
	if err := p.Open(first); err != nil {
		t.Fatal(err)
	}
	if err := p.Toggle(); err != nil {
		t.Fatal(err)
	}
	device, buffers := p.device, p.buffers
	if err := p.Open(second); err != nil {
		t.Fatal(err)
	}
	if p.device != device || p.buffers != buffers || p.Peaks() != ([48]float32{}) {
		t.Fatal("same-format change did not reuse buffers or reported non-silent levels")
	}
	time.Sleep(700 * time.Millisecond)
	if playing, pos, _ := p.Status(); !playing || pos < 500 {
		t.Fatalf("did not continue past the initial buffers: playing=%t pos=%d", playing, pos)
	}
	p.Close()
	if p.track != nil || p.buffers != nil || p.event != 0 || p.spare != nil || p.reader != nil {
		t.Fatal("player retained streaming resources")
	}
}
