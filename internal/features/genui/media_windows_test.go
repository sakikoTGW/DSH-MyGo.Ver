package genui

import (
	"encoding/base64"
	"encoding/binary"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// Poll a real operating-system media event, with a one-minute hang guard.
// Assertions depend on decoded frames/engine events, never on a timed sleep.
func mediaSystemUntil(t *testing.T, description string, condition func() bool) {
	t.Helper()
	guard := time.NewTimer(time.Minute)
	defer guard.Stop()
	for !condition() {
		select {
		case <-guard.C:
			t.Fatal("waiting for " + description)
		default:
			runtime.Gosched()
		}
	}
}
func TestMediaWindowsRealMP4DecodesAndSeeks(t *testing.T) {
	source := filepath.Join("..", "..", "..", "third_party", "mygo", "ui", "video", "testdata", "rgb.mp4")
	if _, err := os.Stat(source); err != nil {
		t.Fatal(err)
	}
	player, err := mediaOpenPlayer(source)
	if err != nil {
		t.Fatal(err)
	}
	defer player.Close()
	player.SetMuted(true)
	tester := ui.NewTester(func(c *ui.Context) { ui.Video(c, player).Size(64, 48) }, 64, 48)
	mediaSystemUntil(t, "Media Foundation decoded frame", func() bool {
		tester.Frame()
		if err := player.Err(); err != nil {
			t.Fatal(err)
		}
		return player.Ready()
	})
	if width, height := player.Size(); width != 64 || height != 48 {
		t.Fatalf("decoded %dx%d, expected actual fixture 64x48", width, height)
	}
	if duration := player.Duration(); duration < time.Second || duration > 2*time.Second {
		t.Fatalf("wrong real duration: %v", duration)
	}
	player.Pause()
	player.Seek(900 * time.Millisecond)
	mediaSystemUntil(t, "blue frame after real seek", func() bool {
		tester.Frame()
		pixel := tester.Image().RGBAAt(32, 24)
		return pixel.B > 180 && pixel.R < 60 && pixel.G < 60
	})
	if player.Playing() {
		t.Fatal("paused seek unexpectedly started playing")
	}
	if pos := player.Position(); pos < 800*time.Millisecond || pos > time.Second {
		t.Fatalf("actual seek position %v", pos)
	}
	mediaSnapshot(t, tester, "windows-mp4-real-blue-frame")
	t.Logf("Media Foundation decoded H264 64x48, duration=%v, seek position=%v, pixel=%v", player.Duration(), player.Position(), tester.Image().RGBAAt(32, 24))
}
func TestMediaWindowsRealAudioOnlyPlayback(t *testing.T) {
	// A valid one-second PCM WAV uses the same production engine as MP3/AAC.
	const rate = 8000
	const samples = rate
	wav := make([]byte, 44+samples*2)
	copy(wav, "RIFF")
	binary.LittleEndian.PutUint32(wav[4:], uint32(len(wav)-8))
	copy(wav[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(wav[16:], 16)
	binary.LittleEndian.PutUint16(wav[20:], 1)
	binary.LittleEndian.PutUint16(wav[22:], 1)
	binary.LittleEndian.PutUint32(wav[24:], rate)
	binary.LittleEndian.PutUint32(wav[28:], rate*2)
	binary.LittleEndian.PutUint16(wav[32:], 2)
	binary.LittleEndian.PutUint16(wav[34:], 16)
	copy(wav[36:], "data")
	binary.LittleEndian.PutUint32(wav[40:], samples*2)
	// Nonzero alternating samples ensure this is an audio stream, not empty data.
	for i := 0; i < samples; i++ {
		value := int16(2000)
		if i%20 < 10 {
			value = -2000
		}
		binary.LittleEndian.PutUint16(wav[44+i*2:], uint16(value))
	}
	source := "data:audio/wav;base64," + base64.StdEncoding.EncodeToString(wav)
	var playback *mediaPlayback
	visible := true
	node := Node{Type: "audio", Fields: map[string]any{"src": "assets/actual-audio.wav", "muted": true}}
	tester := ui.NewTester(func(c *ui.Context) {
		if !visible {
			return
		}
		root := mediaPlayerView(c, node, Options{MediaURL: func(reference string) string {
			if reference == "assets/actual-audio.wav" {
				return source
			}
			return reference
		}})
		playback = ui.Local(root, "playback:"+source, func() mediaPlayback { t.Error("audio state missing"); return mediaPlayback{} })
	}, 800, 300)
	t.Cleanup(func() { visible = false; tester.Frame() })
	if err := tester.Click("audio 播放"); err != nil {
		t.Fatal(err)
	}
	player := playback.Player
	if player == nil {
		t.Fatalf("audio play control failed: %+v", playback)
	}
	mediaSystemUntil(t, "audio-only engine duration", func() bool {
		tester.Frame()
		if err := player.Err(); err != nil {
			t.Fatal(err)
		}
		return player.Duration() > 0
	})
	mediaSystemUntil(t, "audio-only playhead advances", func() bool { tester.Frame(); return player.Position() > 50*time.Millisecond })
	if err := tester.Click("audio 暂停"); err != nil {
		t.Fatal(err)
	}
	player.Seek(500 * time.Millisecond)
	tester.Frame()
	if player.Playing() {
		t.Fatal("audio pause failed")
	}
	if position := player.Position(); position < 400*time.Millisecond || position > 600*time.Millisecond {
		t.Fatalf("audio-only seek=%v", position)
	}
	player.SetVolume(.25).SetMuted(false).SetLoop(true)
	if player.Volume() != .25 || player.Muted() || !player.Loop() {
		t.Fatal("audio volume/mute/loop controls did not reach player")
	}
	t.Logf("Media Foundation audio-only WAV duration=%v, actual seek=%v, volume=%v", player.Duration(), player.Position(), player.Volume())
}
