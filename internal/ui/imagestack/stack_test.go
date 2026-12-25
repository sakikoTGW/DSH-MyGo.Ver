package imagestack

import (
	"fmt"
	"image"
	"image/color"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func stackTestItems(n int) []Item {
	items := make([]Item, n)
	for i := range items {
		pixels := image.NewRGBA(image.Rect(0, 0, 320, 240))
		for y := 0; y < 240; y++ {
			for x := 0; x < 320; x++ {
				pixels.SetRGBA(x, y, color.RGBA{uint8(40 + i*50), uint8(80 + y/3), uint8(100 + x/4), 255})
			}
		}
		items[i] = Item{ID: fmt.Sprint(i), Name: fmt.Sprintf("photo-%d.png", i), Image: ui.NewBitmap(pixels), Width: 320, Height: 240}
	}
	return items
}

func TestStackDisclosureOpensOriginalAndRestoresDeck(t *testing.T) {
	for _, width := range []int{360, 900} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			items := stackTestItems(5)
			opened := -1
			tt := ui.NewTester(func(c *ui.Context) {
				ui.Column(c).Fill().Padding(20).Children(func() {
					View(c, items, Options{OnOpen: func(i int) { opened = i }})
				})
			}, width, 520)
			tt.Frame()
			tt.Frame()
			if !tt.HasText("展开 5 张") {
				t.Fatalf("missing disclosure: %v", tt.Texts())
			}
			initial, ok := tt.Find("展开 5 张图片")
			if !ok {
				t.Fatal("front card is not an expansion control")
			}
			if err := tt.Click("展开 5 张图片"); err != nil {
				t.Fatal(err)
			}
			if opened != -1 {
				t.Fatal("expansion incorrectly opened the lightbox")
			}
			tt.Advance(80 * time.Millisecond)
			middle, ok := tt.Find("查看图片 · photo-1.png")
			if !ok {
				t.Fatal("second card missing during spread")
			}
			tt.Advance(400 * time.Millisecond)
			first, _ := tt.Find("查看图片 · photo-0.png")
			second, _ := tt.Find("查看图片 · photo-1.png")
			if second.X <= first.X+first.W || second.Y != first.Y {
				t.Fatalf("cards did not form a horizontal strip: %v %v", first, second)
			}
			if middle.X == second.X {
				t.Fatal("spread did not have an intermediate frame")
			}
			if first.X < 0 || first.X+first.W > float32(width) {
				t.Fatalf("first image escaped viewport: %v", first)
			}
			if err := tt.Click("查看图片 · photo-0.png"); err != nil {
				t.Fatal(err)
			}
			if opened != 0 {
				t.Fatalf("wrong original requested: %d", opened)
			}
			if err := tt.Click("收起 5 张"); err != nil {
				t.Fatal(err)
			}
			tt.Advance(400 * time.Millisecond)
			closed, ok := tt.Find("展开 5 张图片")
			if !ok || closed != initial {
				t.Fatalf("deck did not restore its position: got %v want %v", closed, initial)
			}
			// Repeated interruption must end in the latest requested state.
			if err := tt.Click("展开 5 张"); err != nil {
				t.Fatal(err)
			}
			tt.Advance(60 * time.Millisecond)
			if err := tt.Click("收起 5 张"); err != nil {
				t.Fatal(err)
			}
			tt.Advance(60 * time.Millisecond)
			if err := tt.Click("展开 5 张"); err != nil {
				t.Fatal(err)
			}
			tt.Advance(400 * time.Millisecond)
			if !tt.HasText("收起 5 张") {
				t.Fatal("interrupted spread ended in a stale state")
			}
			// Escape is available from a card as well as the disclosure.
			if err := tt.Click("查看图片 · photo-0.png"); err != nil {
				t.Fatal(err)
			}
			tt.Key(0, ui.KeyEscape)
			tt.Advance(400 * time.Millisecond)
			if !tt.HasText("展开 5 张") || !tt.Focused("展开 5 张") {
				t.Fatal("Escape did not collapse and restore disclosure focus")
			}
		})
	}
}

func TestStackReducedMotionRetryAndHorizontalScroll(t *testing.T) {
	items := stackTestItems(8)
	items[1].Image, items[1].Failed = nil, true
	retried := -1
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Padding(12).Children(func() {
			View(c, items, Options{English: true, OnRetry: func(i int) { retried = i }})
		})
	}, 380, 480)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	tt.Frame()
	if err := tt.Click("Expand 8"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	first, _ := tt.Find("View image · photo-0.png")
	second, _ := tt.Find("View image · photo-1.png")
	if second.X <= first.X+first.W {
		t.Fatal("reduced motion left cards partway through their transition")
	}
	tt.Scroll(180, 100, 245, 0)
	tt.Frame()
	shifted, _ := tt.Find("View image · photo-1.png")
	if shifted.X >= second.X {
		t.Fatalf("strip did not scroll: %v -> %v", second, shifted)
	}
	if err := tt.Click("View image · photo-1.png"); err != nil {
		t.Fatal(err)
	}
	if retried != 1 {
		t.Fatalf("failed image did not offer retry: %d", retried)
	}
	if err := tt.Click("Collapse 8"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	closed, ok := tt.Find("Expand 8 images")
	if !ok || closed.X < 0 || closed.X+closed.W > 380 {
		t.Fatalf("scrolled deck closed outside viewport: %v", closed)
	}
}
