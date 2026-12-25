package genui

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"testing"

	"github.com/egoist/mygo/ui"
)

func mediaAnchorSource(t *testing.T, width, height int, fill color.RGBA) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.SetRGBA(x, y, fill)
		}
	}
	var data bytes.Buffer
	if err := png.Encode(&data, img); err != nil {
		t.Fatal(err)
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(data.Bytes())
}

func mediaAnchorTester(spec Spec, width, height int) *ui.Tester {
	state := NewState()
	tt := ui.NewTester(func(c *ui.Context) {
		theme := *ui.LightTheme()
		theme.Background = ui.Hex("#f8fafc")
		c.SetTheme(&theme)
		ui.Scroll(c).Fill().Children(func() {
			ui.Column(c).FillWidth().Padding(14).Gap(8).Children(func() {
				Render(c, spec, Options{State: state})
			})
		})
	}, width, height)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	tt.Frame()
	return tt
}

// Compute the expected visible source independently of production anchoring.
// These tests inspect native pixels and laid-out labels, rather than accepting
// a helper's answer as evidence that the renderer actually used it.
func mediaAnchorExpected(frame ui.Rect, width, height float32) ui.Rect {
	scale := min(frame.W/width, frame.H/height)
	w, h := width*scale, height*scale
	return ui.Rect{X: frame.X + (frame.W-w)/2, Y: frame.Y + (frame.H-h)/2, W: w, H: h}
}

func TestMediaImageAnchorUsesActualContainedSource(t *testing.T) {
	for _, viewport := range []int{390, 648} {
		for _, source := range []struct {
			name          string
			width, height int
		}{{"landscape", 600, 325}, {"portrait", 120, 240}, {"panorama", 640, 120}} {
			t.Run(fmt.Sprintf("%s-%d", source.name, viewport), func(t *testing.T) {
				node := Node{Type: "image", Fields: map[string]any{"src": mediaAnchorSource(t, source.width, source.height, color.RGBA{30, 60, 90, 255}), "alt": "anchored-image", "caption": "authored caption"}}
				tt := mediaAnchorTester(Spec{Items: []Node{node}}, viewport, 430)
				frame, found := tt.Find("查看图片 anchored-image")
				wantHeight := min(float32(viewport-28)*9/16, 430*.7)
				if !found || math.Abs(float64(frame.W-float32(viewport-28))) > .1 || math.Abs(float64(frame.H-wantHeight)) > .1 {
					t.Fatalf("16:9 protocol frame changed: frame=%+v wanted=%gx%g", frame, float32(viewport-28), wantHeight)
				}
				content := mediaAnchorExpected(frame, float32(source.width), float32(source.height))
				tool := ui.Rect{X: content.X + content.W - 40, Y: content.Y + content.H - 40, W: 32, H: 32}
				pixel := tt.Image().RGBAAt(int(tool.X+16), int(tool.Y+2))
				if pixel.R < 190 || pixel.G < 190 || pixel.B < 190 {
					t.Fatalf("expand affordance is not anchored to the actual image: frame=%+v source=%+v expectedTool=%+v fillPixel=%v", frame, content, tool, pixel)
				}
				// The source keeps its contain size; the center of a letterbox is
				// still an opening target, independent of the smaller visual tool.
				x, y := frame.X+2, frame.Y+frame.H/2
				if content.Y > frame.Y+1 {
					x, y = frame.X+frame.W/2, frame.Y+2
				}
				tt.ClickAt(x, y)
				if !tt.HasText("关闭") {
					t.Fatal("the full image frame no longer opens its lightbox")
				}
				tt.Key(0, ui.KeyEscape)
				if tt.HasText("关闭") || !tt.Focused("查看图片 anchored-image") {
					t.Fatal("Escape did not close the lightbox and restore image focus")
				}
				geometry, _ := json.Marshal(map[string]any{"viewportWidth": viewport, "source": []int{source.width, source.height}, "frame": frame, "image": content, "tool": tool})
				t.Logf("IMAGE_ANCHOR_GEOMETRY %s", geometry)
			})
		}
	}
}

func TestMediaCompareAnchorLabelsAndCaptionsToSource(t *testing.T) {
	for _, viewport := range []int{390, 648} {
		for _, source := range []struct {
			name          string
			width, height int
		}{{"landscape", 600, 325}, {"portrait", 120, 240}, {"panorama", 640, 120}} {
			t.Run(fmt.Sprintf("%s-%d", source.name, viewport), func(t *testing.T) {
				before := mediaAnchorSource(t, source.width, source.height, color.RGBA{220, 20, 30, 255})
				after := mediaAnchorSource(t, source.width, source.height, color.RGBA{20, 40, 220, 255})
				node := Node{Type: "compare", Fields: map[string]any{"title": "Authored compare", "mode": "slider", "height": float64(240), "before": map[string]any{"src": before, "alt": "before-source", "label": "之前", "caption": "封面 A"}, "after": map[string]any{"src": after, "alt": "after-source", "label": "之后", "caption": "封面 B"}}}
				tt := mediaAnchorTester(Spec{Items: []Node{node}}, viewport, 560)
				frame, found := tt.Find("拖动前后图片分割线")
				if !found || frame.H != 240 {
					t.Fatalf("compare protocol frame changed: %+v", frame)
				}
				content := mediaAnchorExpected(frame, float32(source.width), float32(source.height))
				left, lok := tt.Find("之前")
				right, rok := tt.Find("之后")
				captionLeft, clok := tt.Find("封面 A")
				captionRight, crok := tt.Find("封面 B")
				if !lok || !rok || !clok || !crok {
					t.Fatalf("authored compare labels/captions missing: %v", tt.Texts())
				}
				if left.X < content.X+9 || left.Y < content.Y+9 || right.X+right.W > content.X+content.W-9 || right.Y < content.Y+9 {
					t.Fatalf("badges remain anchored to letterbox: image=%+v left=%+v right=%+v", content, left, right)
				}
				if math.Abs(float64(captionLeft.X-content.X)) > 1 || math.Abs(float64(captionRight.X+captionRight.W-content.X-content.W)) > 1 {
					t.Fatalf("captions remain anchored to outer frame: image=%+v left=%+v right=%+v", content, captionLeft, captionRight)
				}
				// A pointer can grab the broad outer frame, and keyboard endpoint
				// input must still reveal the complete before/after source.
				tt.ClickAt(frame.X+frame.W/2, frame.Y+frame.H-4)
				tt.Key(0, ui.KeyEnd)
				x, y := int(content.X+content.W*.35), int(content.Y+content.H*.65)
				pixel := tt.Image().RGBAAt(x, y)
				if pixel.R < 180 || pixel.B > 70 {
					t.Fatalf("End did not reveal the complete before source: %v", pixel)
				}
				tt.Key(0, ui.KeyHome)
				pixel = tt.Image().RGBAAt(x, y)
				if pixel.B < 180 || pixel.R > 70 || !tt.Focused("拖动前后图片分割线") {
					t.Fatalf("Home lost the after source or slider focus: %v", pixel)
				}
				geometry, _ := json.Marshal(map[string]any{"viewportWidth": viewport, "source": []int{source.width, source.height}, "frame": frame, "image": content, "beforeLabel": left, "afterLabel": right, "beforeCaption": captionLeft, "afterCaption": captionRight})
				t.Logf("COMPARE_ANCHOR_GEOMETRY %s", geometry)
			})
		}
	}
}

func TestMediaImageAnchorCoverKeepsVisibleFrame(t *testing.T) {
	for _, viewport := range []int{390, 648} {
		source := mediaAnchorSource(t, 120, 240, color.RGBA{30, 60, 90, 255})
		tt := ui.NewTester(func(c *ui.Context) {
			theme := *ui.LightTheme()
			c.SetTheme(&theme)
			ui.Column(c).FillWidth().Padding(14).Children(func() {
				picture, geometry, _ := mediaPictureSource(c, source, "covered source", 180, ui.Cover, Options{})
				mediaImageAffordance(c, picture, geometry, Options{})
			})
		}, viewport, 260)
		tt.SetPreferences(ui.Preferences{ReduceMotion: true})
		frame, ok := tt.Find("covered source")
		if !ok {
			t.Fatal("cover frame missing")
		}
		for _, offset := range []float32{4, frame.W - 4} {
			pixel := tt.Image().RGBAAt(int(frame.X+offset), int(frame.Y+20))
			if pixel != (color.RGBA{30, 60, 90, 255}) {
				t.Fatalf("Cover unexpectedly gained contain letterboxing: frame=%+v pixel=%v", frame, pixel)
			}
		}
		pixel := tt.Image().RGBAAt(int(frame.X+frame.W-24), int(frame.Y+frame.H-38))
		if pixel.R < 190 || pixel.G < 190 || pixel.B < 190 {
			t.Fatalf("Cover affordance left its visible frame: %+v %v", frame, pixel)
		}
	}
}

func TestMediaImageAnchorUnknownAndSmallGeometryIsSafe(t *testing.T) {
	frame := ui.Rect{X: 14, Y: 30, W: 362, H: 203.625}
	for _, geometry := range []mediaImageGeometry{
		{},
		{width: -1, height: 20},
		{width: 20, height: 0},
		{width: float32(math.NaN()), height: 20},
		{width: 20, height: float32(math.Inf(1))},
		{width: 120, height: 240, fit: ui.Cover},
	} {
		if got := geometry.rect(frame); got != frame {
			t.Fatalf("unavailable dimensions or Cover need the safe visible frame: geometry=%+v got=%+v", geometry, got)
		}
	}
	for _, content := range []ui.Rect{{X: 80, Y: 60, W: 12, H: 4}, {X: 14, Y: 20}, frame} {
		tool := mediaImageToolRect(content, 1)
		if tool.W < 0 || tool.H < 0 || tool.X < content.X || tool.Y < content.Y || tool.X+tool.W > content.X+content.W || tool.Y+tool.H > content.Y+content.H {
			t.Fatalf("tool escaped a small image rectangle: content=%+v tool=%+v", content, tool)
		}
	}
	broken := Node{Type: "image", Fields: map[string]any{"src": "data:image/png;base64,not-image-data", "alt": "broken source"}}
	tt := mediaAnchorTester(Spec{Items: []Node{broken}}, 390, 430)
	if !tt.HasText("图片加载失败") {
		t.Fatal("invalid source lost its visible error")
	}
	if err := tt.Click("查看图片 broken source"); err == nil && tt.HasText("关闭") {
		t.Fatal("an invalid source opened a lightbox")
	}
}

func TestMediaCompareAnchorUsesEachSourceDimensions(t *testing.T) {
	before := mediaAnchorSource(t, 120, 240, color.RGBA{220, 20, 30, 255})
	after := mediaAnchorSource(t, 640, 120, color.RGBA{20, 40, 220, 255})
	node := Node{Type: "compare", Fields: map[string]any{"mode": "slider", "height": float64(240), "before": map[string]any{"src": before, "alt": "portrait before", "label": "纵向", "caption": "前图"}, "after": map[string]any{"src": after, "alt": "panorama after", "label": "全景", "caption": "后图"}}}
	tt := mediaAnchorTester(Spec{Items: []Node{node}}, 648, 560)
	frame, _ := tt.Find("拖动前后图片分割线")
	beforeRect, afterRect := mediaAnchorExpected(frame, 120, 240), mediaAnchorExpected(frame, 640, 120)
	left, _ := tt.Find("纵向")
	right, _ := tt.Find("全景")
	captionLeft, _ := tt.Find("前图")
	captionRight, _ := tt.Find("后图")
	if math.Abs(float64(left.X-beforeRect.X-18)) > 1 || math.Abs(float64(left.Y-beforeRect.Y-15)) > 1 || math.Abs(float64(right.X+right.W-afterRect.X-afterRect.W+18)) > 1 || math.Abs(float64(right.Y-afterRect.Y-15)) > 1 {
		t.Fatalf("different sources shared one guessed aspect: before=%+v after=%+v left=%+v right=%+v", beforeRect, afterRect, left, right)
	}
	if math.Abs(float64(captionLeft.X-beforeRect.X)) > 1 || math.Abs(float64(captionRight.X+captionRight.W-afterRect.X-afterRect.W)) > 1 {
		t.Fatalf("mixed source captions missed their source edges: before=%+v after=%+v left=%+v right=%+v", beforeRect, afterRect, captionLeft, captionRight)
	}
}
