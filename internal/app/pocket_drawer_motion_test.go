package app

import (
	"image"
	"testing"
	"time"

	"dsh-mygo/internal/features/shelf"
	"github.com/egoist/mygo/ui"
)

// Measure the glass itself. A correctly placed row of shortcuts can still
// leave a full window of glass painted behind it until SetBounds arrives.
func pocketDrawerGlassBounds(v *ui.Tester) image.Rectangle {
	img := v.Image()
	r := img.Bounds()
	left, top, right, bottom := r.Max.X, r.Max.Y, r.Min.X, r.Min.Y
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if img.RGBAAt(x, y).A >= 128 {
				left, top = min(left, x), min(top, y)
				right, bottom = max(right, x+1), max(bottom, y+1)
			}
		}
	}
	return image.Rectangle{Min: image.Pt(left, top), Max: image.Pt(right, bottom)}
}

func TestPocketDrawerFoldKeepsBarUntilNativeResize(t *testing.T) {
	for _, tc := range []struct {
		name             string
		top, right, dock bool
	}{
		{"bottom-left", false, false, false},
		{"bottom-right", false, true, false},
		{"caption", true, false, false},
		{"compact-bottom-right", false, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := shelfDesktopFixture(t)
			s.initPocket()
			p := &s.pocket
			p.layout.Detached, p.layout.Folded = !tc.top, tc.dock
			p.barTop, p.alignRight = tc.top, tc.right
			s.selectPocketPage("shelf")
			s.editItem(shelf.Item{Kind: shelf.Text, Text: "原文"})
			s.entry.Text = "尚未保存的便签"
			p.motion.start("fold")
			const w, h = shelfWidth + 88, shelfHeight + 64
			v := ui.NewTester(s.view, w, h)
			width, music, launch := pocketBarWidth, "音乐", "暂存板"
			if tc.dock {
				width, music, launch = pocketBarControls+3*pocketCellWidth, "常用 · 音乐", "常用 · 暂存板"
			}
			want := image.Rect(0, 0, width, shelfBarHeight)
			var offset image.Point
			if tc.right {
				offset.X = w - width
			}
			if !tc.top {
				offset.Y = h - shelfBarHeight
			}
			check := func(stage string, origin image.Point) image.Point {
				t.Helper()
				if got := pocketDrawerGlassBounds(v); got != want.Add(origin) {
					t.Fatalf("%s: painted %v, want %v", stage, got, want.Add(origin))
				}
				button, ok := v.Find(music)
				if !ok || button.W < 30 || button.H < 30 {
					t.Fatalf("%s: missing or clipped %q shortcut: %+v", stage, music, button)
				}
				center := image.Pt(int(button.X+button.W/2+.5), int(button.Y+button.H/2+.5))
				if !center.In(want.Add(origin)) {
					t.Fatalf("%s: shortcut %+v outside the glass", stage, button)
				}
				return center.Sub(origin)
			}
			// At 60 Hz the 220 ms transition ends between frames 13 and 14.
			v.Advance(217 * time.Millisecond)
			if p.motion.kind != "fold" || s.entry == nil {
				t.Fatal("editor was discarded before the last fold frame")
			}
			before := check("last moving frame", offset)
			v.Advance(20 * time.Millisecond)
			if p.motion.kind != "" || p.page != "home" || s.entry != nil ||
				s.pocketWidth() != width || s.pocketHeight() != shelfBarHeight {
				t.Fatal("fold did not commit to the single bar")
			}
			if got := check("commit", offset); got != before {
				t.Fatalf("shortcut jumped at commit: %+v -> %+v", before, got)
			}
			v.Frame()
			if got := check("waiting for resize", offset); got != before {
				t.Fatalf("shortcut jumped before resize: %+v -> %+v", before, got)
			}
			v.SetSize(width, shelfBarHeight)
			if got := check("resized", image.Point{}); got != before {
				t.Fatalf("shortcut jumped across resize: %+v -> %+v", before, got)
			}
			shelfClick(t, v, launch)
			if s.entry == nil || s.entry.Text != "尚未保存的便签" || s.entryOriginal.Text != "原文" {
				t.Fatal("reopening the shelf lost the draft or its original text")
			}
		})
	}
}

func TestPocketDrawerReversePartialExpansion(t *testing.T) {
	s := shelfDesktopFixture(t)
	s.initPocket()
	p := &s.pocket
	p.layout.Detached, p.barTop, p.alignRight = true, false, true
	p.motion.start("expand")
	s.selectPocketPage("shelf")
	v := ui.NewTester(s.view, pocketBarWidth, shelfBarHeight)
	v.Advance(100 * time.Millisecond)
	if !p.motion.startAt.IsZero() {
		t.Fatal("expansion started before the larger canvas arrived")
	}
	v.SetSize(shelfWidth, shelfHeight)
	v.Advance(70 * time.Millisecond)
	progress, bounds := p.motion.drawer, pocketDrawerGlassBounds(v)
	if progress <= 0 || progress >= 1 || bounds.Dy() <= shelfBarHeight || bounds.Dy() >= shelfHeight {
		t.Fatalf("expected a partially expanded drawer, got %v at %v", bounds, progress)
	}
	p.motion.start("fold")
	v.Frame()
	if got := pocketDrawerGlassBounds(v); got != bounds || p.motion.drawer != progress {
		t.Fatalf("reversing jumped from %v at %v to %v at %v", bounds, progress, got, p.motion.drawer)
	}
	v.Advance(50 * time.Millisecond)
	if p.motion.drawer >= progress || p.motion.drawer <= 0 {
		t.Fatalf("reverse did not retract from %v: %v", progress, p.motion.drawer)
	}
	v.Advance(180 * time.Millisecond)
	want := image.Rect(shelfWidth-pocketBarWidth, shelfHeight-shelfBarHeight, shelfWidth, shelfHeight)
	if got := pocketDrawerGlassBounds(v); p.page != "home" || p.motion.kind != "" || got != want {
		t.Fatalf("reversed drawer settled at %v, want %v", got, want)
	}
}
