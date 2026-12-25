//go:build windows

package app

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const lyricChild = "MYGO_TEST_LYRIC_CHILD"

// MyGo's native dispatcher must run on the initial goroutine. Keep the
// actual transparent panel and the hidden player in a dedicated process.
func init() {
	if os.Getenv(lyricChild) != "1" {
		return
	}
	mygo.App.SetName("Pocket lyrics fixture")
	mygo.App.OnWindowAllClosed(func() {})
	passed := false
	mygo.App.WhenReady(func() {
		async := false
		defer func() {
			if !async {
				mygo.App.Quit()
			}
		}()
		blank := mygo.WindowOptions{Width: 338, Height: 68, Hidden: true, SkipTaskbar: true, Content: ui.View(func(c *ui.Context) {})}
		root := mygo.NewWindow(blank)
		player := mygo.NewWindow(blank)
		s := &shelfController{app: &desktop{window: root}, window: player, ctx: context.Background()}
		s.protectMusicWindow(player)
		p := &s.pocket
		p.current, p.path, p.playing, p.desktopLyrics = pocketTrack{ID: "fixture"}, "fixture", true, pocketLyricsScroll
		p.album = pocketAlbum{id: "fixture", lines: pocketLyrics("[00:00]    \n[00:01]test\n[00:02]\n[00:05]next")}
		s.syncDesktopLyrics()
		if p.lyricWindow != nil || p.lyricTimer == nil {
			fmt.Println("empty first line opened a surface or lost its wakeup")
			return
		}
		p.position = 1000
		s.syncDesktopLyrics()
		w := p.lyricWindow
		get := syscall.NewLazyDLL("user32.dll").NewProc("GetWindowLongPtrW")
		style, _, _ := get.Call(w.NativeHandle(), ^uintptr(19))
		const required = 0x20 | 0x80000 | 0x8 | 0x80 // transparent, layered, topmost, tool window
		if style&required != required || !w.IsPanel() || !w.IgnoresMouseEvents() || !w.IsVisible() || w.IsFocused() {
			fmt.Printf("wrong lyric overlay style %#x, visible=%v focused=%v\n", style, w.IsVisible(), w.IsFocused())
			return
		}
		p.position = 2000
		s.syncDesktopLyrics()
		if w.IsVisible() || p.lyricTimer == nil {
			fmt.Println("rest left a desktop rectangle")
			return
		}
		p.position = 5000
		s.syncDesktopLyrics()
		p.playing = false
		s.syncDesktopLyrics()
		if w.IsVisible() || p.lyricTimer != nil {
			fmt.Println("pause left a desktop rectangle")
			return
		}
		p.desktopLyrics = pocketLyricsStage
		p.album.lines = pocketLyrics("[00:01]一\n[00:02]二\n[00:02.30]三\n[00:04]")
		p.playing, p.position = true, 2050
		s.syncDesktopLyrics()
		prev := p.lyricScene
		p.position = 2440
		s.syncDesktopLyrics()
		if prev.n != 2 || p.lyricScene.n != 3 || p.lyricScene.rects[1] != prev.rects[0] ||
			p.lyricWindow != w || !w.IsVisible() || w.IsFocused() || !w.IgnoresMouseEvents() {
			fmt.Println("three phrases did not share a stable click-through panel")
			return
		}
		frame, current := w.Bounds(), p.lyricScene.rects[0]
		p.position = 3500
		s.syncDesktopLyrics()
		if p.lyricScene.n != 1 || p.lyricScene.rects[0] != current || w.Bounds() != frame {
			fmt.Println("releasing trailing phrases shifted the active lyric")
			return
		}
		p.position = 5100
		s.syncDesktopLyrics()
		if w.IsVisible() || p.lyricTimer != nil {
			fmt.Println("immersive tails left a surface after a rest")
			return
		}
		p.position = 3500
		p.playing = true
		s.syncDesktopLyrics()
		player.Close()
		if player.IsDestroyed() || !w.IsVisible() || !p.playing {
			fmt.Println("closing player stopped background lyrics")
			return
		}
		s.stopPocketMusic()
		if !w.IsDestroyed() || p.playing {
			fmt.Println("stopping left overlay alive")
			return
		}
		// The native window stays hidden throughout real WinMM changes.
		a := pocketLocalTrack(os.Getenv("MYGO_TEST_QUEUE_A"))
		b := pocketLocalTrack(os.Getenv("MYGO_TEST_QUEUE_B"))
		d := pocketLocalTrack(os.Getenv("MYGO_TEST_QUEUE_D"))
		missing := pocketLocalTrack(filepath.Join(filepath.Dir(a.Path), "removed.mp3"))
		p.tracks = []pocketTrack{a, missing, b, d}
		s.playTrack(a)
		async = true
		go func() {
			defer mygo.RunOnMain(mygo.App.Quit)
			for i, want := range []pocketTrack{a, b, d, b, a} {
				deadline := time.Now().Add(4 * time.Second)
				done := false
				for !done && time.Now().Before(deadline) {
					time.Sleep(20 * time.Millisecond)
					mygo.RunOnMain(func() {
						if !p.loading && p.current == want && p.playing && p.notice == "" {
							done = true
							switch i {
							case 0:
								player.Close()
								s.seekPocketMusic(p.duration - 150)
							case 1:
								p.mode = pocketShuffle
								s.playTrack(d)
							case 2, 3:
								s.stepMusic(-1, false)
							case 4:
								s.stopPocketMusic()
								player.Close()
								passed = player.IsDestroyed()
							}
						}
					})
				}
				if !done {
					mygo.RunOnMain(func() {
						fmt.Printf("queue step %d: got %q, playing=%v, loading=%v, notice=%s\n", i, p.current.ID, p.playing, p.loading, p.notice)
					})
					return
				}
			}
		}()
	})
	if err := mygo.App.Run(); err != nil || !passed {
		fmt.Println("lyric panel failed", err)
		os.Exit(1)
	}
	fmt.Println("PASS: native click-through lyric panel")
	os.Exit(0)
}

func TestPocketNativeLyrics(t *testing.T) {
	if os.Getenv("MYGO_TEST_NATIVE_LYRICS") != "1" {
		t.Skip("opt-in isolated windows")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "-test.run=^$")
	cmd.Env = append(os.Environ(), lyricChild+"=1", "MYGO_TEST_QUEUE_A="+pocketSilentTrack(t, ".wav"), "MYGO_TEST_QUEUE_B="+pocketSilentTrack(t, ".mp3"), "MYGO_TEST_QUEUE_D="+pocketSilentTrack(t, ".wav"))
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "PASS: native click-through lyric panel") {
		t.Fatalf("%v %s", err, out)
	}
	t.Log(string(out))
}
