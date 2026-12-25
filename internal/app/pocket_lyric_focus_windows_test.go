//go:build windows

package app

import (
	"testing"
	"time"
	"unsafe"

	"github.com/egoist/mygo"
)

// The monitor starts at a negative pixel origin and has a different scale
// from the main display. Pixel positions cannot be divided by DPI directly.
func TestPocketLyricFocusCoordinates(t *testing.T) {
	panel := lyricPixels{-1800, 450, -600, 648}
	bounds := mygo.Rectangle{X: -1920, Y: 300, Width: 800, Height: 132}
	for _, tc := range []struct {
		name  string
		box   lyricPixels
		caret bool
		want  mygo.Rectangle
	}{
		{"edit", lyricPixels{-1650, 465, -900, 540}, false, mygo.Rectangle{X: -1820, Y: 310, Width: 500, Height: 50}},
		{"crossing", lyricPixels{-900, 600, 0, 750}, false, mygo.Rectangle{X: -1320, Y: 400, Width: 200, Height: 32}},
		{"whole", lyricPixels{-2000, 100, 100, 900}, false, bounds},
		{"caret", lyricPixels{-1500, 510, -1499, 540}, true, mygo.Rectangle{X: -1816, Y: 330, Width: 193, Height: 40}},
		{"outside", lyricPixels{0, 450, 200, 600}, false, mygo.Rectangle{}},
		{"touching", lyricPixels{-1900, 450, -1800, 600}, false, mygo.Rectangle{}},
		{"hidden", lyricPixels{}, false, mygo.Rectangle{}},
	} {
		got, ok := lyricInputDIP(panel, bounds, tc.box, tc.caret)
		if got != tc.want || ok != (tc.want.Width > 0) {
			t.Fatalf("%s: %v,%v", tc.name, got, ok)
		}
	}
}

func TestPocketLyricFocusWindowClasses(t *testing.T) {
	if unsafe.Sizeof(lyricThreadInfo{}) != 24+6*unsafe.Sizeof(uintptr(0)) {
		t.Fatal("invalid GUITHREADINFO size")
	}
	for _, name := range []string{"Edit", "RICHEDIT50W", "RichEditD2DPT", "WindowsForms10.EDIT.app.0.1"} {
		if !lyricNativeEditor(name) {
			t.Fatal(name)
		}
	}
	for _, name := range []string{"Chrome_RenderWidgetHostHWND", "Button", "", "TextBlock", "Static"} {
		if lyricNativeEditor(name) {
			t.Fatal("would dim entire window", name)
		}
	}
}

func TestPocketLyricFocusCache(t *testing.T) {
	// A fake consumer leaves one job pending like a busy accessibility
	// provider. A render must never block or use another window's box.
	pending := make(chan struct{}, 1)
	box := lyricPixels{1, 2, 30, 40}
	q := lyricFocusCache{focus: 1, updated: time.Now(), box: box, request: pending}
	if q.query(1) != box {
		t.Fatal("lost fresh region")
	}
	q.updated = time.Now().Add(-time.Second)
	if q.query(1).valid() || len(pending) != 1 {
		t.Fatal("accepted stale geometry")
	}
	q.updated = time.Now()
	if q.query(2).valid() || len(pending) != 1 {
		t.Fatal("region leaked across windows")
	}
}
