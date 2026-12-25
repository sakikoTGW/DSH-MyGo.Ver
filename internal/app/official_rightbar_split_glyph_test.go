package app

import (
	"image"
	"image/draw"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestRightbarSplitControlUsesTheCenteredOfficialGlyph(t *testing.T) {
	if icon := officialIcon("rightbar-split"); icon == nil {
		t.Fatal("official split glyph is not embedded")
	} else if width, height := icon.Size(); width != 16 || height != 16 {
		t.Fatalf("official split glyph size = %vx%v, want 16x16", width, height)
	}
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Background(c.Theme().Background).Padding(10).Children(func() {
			rightbarSplitButton(c, "分割面板", false)
		})
	}, 48, 48)
	view.SetLocale("zh-CN")
	view.Move(47, 47)
	view.Frame()
	button, ok := view.Find("分割面板")
	if !ok {
		t.Fatalf("split control missing: %q", view.Texts())
	}

	// The official SplitGlyph uses a centre divider. Check its vector path and
	// confirm MyGo's native renderer paints the production split-control helper.
	const iconSize = 16
	imageX := int(math.Round(float64(button.X + (button.W-iconSize)/2)))
	imageY := int(math.Round(float64(button.Y + (button.H-iconSize)/2)))
	painted := view.Image()
	if output := os.Getenv("DSH_RIGHTBAR_SPLIT_GLYPH_CAPTURE"); output != "" {
		crop := image.Rect(int(button.X)-8, int(button.Y)-8, int(button.X+button.W)+8, int(button.Y+button.H)+8).Intersect(painted.Bounds())
		capture := image.NewRGBA(image.Rect(0, 0, crop.Dx(), crop.Dy()))
		draw.Draw(capture, capture.Bounds(), painted, crop.Min, draw.Src)
		if err := os.MkdirAll(filepath.Dir(output), 0o700); err != nil {
			t.Fatal(err)
		}
		file, err := os.Create(output)
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(file, capture); err != nil {
			_ = file.Close()
			t.Fatal(err)
		}
		if err := file.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if !strings.Contains(string(mustReadArtwork("official/rightbar-split.svg")), `d="M8 1.5V14.5"`) {
		t.Fatal("split glyph has no centered divider path")
	}
	background := painted.At(imageX+3, imageY+8)
	backgroundR, backgroundG, backgroundB, _ := background.RGBA()
	visible := false
	for y := 0; y < iconSize && !visible; y++ {
		for x := 0; x < iconSize; x++ {
			r, g, b, _ := painted.At(imageX+x, imageY+y).RGBA()
			if r != backgroundR || g != backgroundG || b != backgroundB {
				visible = true
				break
			}
		}
	}
	if !visible {
		t.Fatal("split glyph did not render visible pixels")
	}
}
