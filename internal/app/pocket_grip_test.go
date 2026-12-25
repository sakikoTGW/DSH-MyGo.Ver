package app

import (
	"bytes"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestPocketMiniDragKeepsSongAndFace(t *testing.T) {
	for _, label := range []string{"展开随身听", "专辑封面", "暂停", "返回 Pocket"} {
		s := shelfDesktopFixture(t)
		s.launchPocket()
		p := &s.pocket
		track := pocketLocalTrack(filepath.Join(s.app.project.Path, "test.mp3"))
		p.current, p.path, p.playing = track, track.Path, true
		p.tracks, p.duration = []pocketTrack{track}, 90000
		p.album.id = track.ID
		p.album.decodeCover(bytes.NewReader(pocketTestCover(t, 128)))
		s.changePocketFace(facePlayer)
		v := ui.NewTester(s.view, pocketMiniWidth, pocketMiniHeight)
		r, ok := v.Find(label)
		if !ok {
			t.Fatalf("missing %s", label)
		}
		x, y := r.X+r.W/2, r.Y+r.H/2
		v.Press(x, y)
		v.Move(x+9, y)
		v.Release(x, y)
		v.Frame()
		if !p.playing || !p.mini || p.page != "music" {
			t.Fatalf("drag accidentally activated %s", label)
		}
		if label == "展开随身听" || label == "专辑封面" {
			v.Press(x, y)
			v.Release(x+1, y)
			v.Frame()
			if p.mini {
				t.Fatalf("ordinary click on %s stopped working", label)
			}
		}
	}
}

func TestPocketGripKeepsBarAndShortcutBounds(t *testing.T) {
	s := shelfDesktopFixture(t)
	s.launchPocket()
	for n, width := range []int{174, 134, 174, 214, 254, 254} {
		s.compact = n < 5
		keys := s.pocket.layout.Apps
		swap, prefix := "常用栏", ""
		if s.compact {
			keys = keys[:n]
			s.pocket.layout.Dock = keys
			swap, prefix = "所有应用", "常用 · "
		}
		if s.pocketWidth() != width || s.pocketHeight() != 44 {
			t.Fatalf("bar %d changed size to %dx%d", n, s.pocketWidth(), s.pocketHeight())
		}
		v := ui.NewTester(s.view, width, 44)
		grip, ok := v.Find("移动 Pocket")
		if !ok || grip.W < 32 || grip.H != 44 {
			t.Fatalf("bar %d grip %+v", n, grip)
		}
		end := grip.X + grip.W
		for _, key := range keys {
			label := prefix + s.pocketName(key)
			r, found := v.Find(label)
			if !found || r.X < end || r.W < 28 {
				t.Fatalf("bar %d %q bounds %+v after %v", n, label, r, end)
			}
			end = r.X + r.W
		}
		for _, label := range []string{swap, "关闭 Pocket"} {
			r, found := v.Find(label)
			if !found || r.W != 28 || r.X < end || r.X+r.W > float32(width)-7 {
				t.Fatalf("bar %d %q bounds %+v after %v", n, label, r, end)
			}
			end = r.X + r.W
		}
		x := grip.X + grip.W - 2
		v.Move(x, 22)
		if v.Cursor() != ui.CursorGrab {
			t.Fatalf("bar %d missing grip cursor", n)
		}
		v.Press(x, 22)
		v.Move(x+18, 22)
		v.Release(x+18, 22)
		v.Frame()
		if s.pocket.page != "home" || s.compact != (n < 5) {
			t.Fatalf("drag across first shortcut activated it on bar %d", n)
		}
	}
}

func TestPocketGripMiniPlayerMargins(t *testing.T) {
	s := shelfDesktopFixture(t)
	s.launchPocket()
	p := &s.pocket
	p.page, p.mini, p.playing, p.duration = "music", true, true, 90000
	p.current.Title = "黑胶唱片"
	v := ui.NewTester(s.view, pocketMiniWidth, pocketMiniHeight)
	for _, y := range []float32{8, pocketMiniHeight - 8} {
		for x := float32(26); x < pocketMiniWidth-26; x += 18 {
			v.Move(x, y)
			if v.Cursor() != ui.CursorGrab {
				t.Fatalf("player margin at %v,%v is not draggable", x, y)
			}
		}
	}
	for _, label := range []string{"展开随身听", "播放进度", "暂停", "返回 Pocket"} {
		r, ok := v.Find(label)
		if !ok || r.Y <= 8 || r.Y+r.H >= pocketMiniHeight-8 {
			t.Fatalf("%s overlaps the player drag margins: %+v", label, r)
		}
	}
}
