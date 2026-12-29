package app

import (
	"image"
	"math"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

func TestMarkdownRenderedInlineAndFenceUseIndependentCodeSizes(t *testing.T) {
	a := &desktop{}
	a.settings.drafts = map[string]map[string]any{"ui-theme": {"codeFontSize": float64(11)}}
	inline, fence := strings.Repeat("I", 32), strings.Repeat("M", 32)
	codeSize := float32(11)
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Padding(12).Children(func() {
			markdown.View(c, "`"+inline+"`\n\n```text\n"+fence+"\n```", a.markdownStyle())
			ui.Text(c, inline).Font("Consolas").FontSize(codeSize + 1).TextColor(markdownTheme.Text).Label("inline size reference")
			// Use the same grayscale rasterization as the bounded code body.
			// ClearType and grayscale cross the pixel threshold at different
			// edges even for the same font size.
			appText(c, fence).Font("Consolas").FontSize(codeSize).TextColor(markdownTheme.Text).Label("fence size reference")
		})
	}, 700, 400)
	check := func() {
		t.Helper()
		view.Frame() // The code layer reads its measured bounds on the next frame.
		view.Frame()
		pixels := view.Image()
		for _, pair := range [][2]string{{inline, "inline size reference"}, {fence, "fence size reference"}} {
			actual, ok := view.Find(pair[0])
			if !ok {
				t.Fatalf("rendered code missing: %s; texts=%q", pair[0], view.Texts())
			}
			reference, ok := view.Find(pair[1])
			if !ok {
				t.Fatalf("reference text missing: %s", pair[1])
			}
			got, want := markdownGlyphWidth(pixels, actual), markdownGlyphWidth(pixels, reference)
			if got == 0 || want == 0 || math.Abs(float64(got-want)) > 1 {
				t.Errorf("code size %v, %s: painted glyph width=%d, reference=%d; boxes=%+v/%+v", codeSize, pair[1], got, want, actual, reference)
			}
		}
		if !view.HasText("text") {
			t.Error("the native code language header was lost")
		}
	}
	check()
	codeSize = 15
	a.settings.drafts["ui-theme"]["codeFontSize"] = float64(codeSize)
	check()
}

// Compare actual rasterized glyphs against an independently sized native text
// reference. Layout boxes may stretch, so their widths alone cannot prove size.
func markdownGlyphWidth(pixels *image.RGBA, box ui.Rect) int {
	bounds := image.Rect(int(math.Ceil(float64(box.X))), int(math.Ceil(float64(box.Y))), int(math.Ceil(float64(box.X+box.W))), int(math.Ceil(float64(box.Y+box.H)))).Intersect(pixels.Bounds())
	left, right := bounds.Max.X, bounds.Min.X-1
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			pixel := pixels.RGBAAt(x, y)
			if pixel.R > 170 && pixel.G > 170 && pixel.B > 170 {
				left, right = min(left, x), max(right, x)
			}
		}
	}
	return max(0, right-left+1)
}
