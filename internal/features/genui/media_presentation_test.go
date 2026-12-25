package genui

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestMediaVideoPosterSurvivesPrefetchAndPauseKeepsFrame(t *testing.T) {
	palette := color.Palette{color.RGBA{220, 0, 0, 255}, color.RGBA{0, 0, 220, 255}}
	animation := gif.GIF{Image: []*image.Paletted{image.NewPaletted(image.Rect(0, 0, 16, 16), palette), image.NewPaletted(image.Rect(0, 0, 16, 16), palette)}, Delay: []int{20, 20}, LoopCount: 0}
	for i := range animation.Image[1].Pix {
		animation.Image[1].Pix[i] = 1
	}
	var data bytes.Buffer
	if err := gif.EncodeAll(&data, &animation); err != nil {
		t.Fatal(err)
	}
	source := "data:image/gif;base64," + base64.StdEncoding.EncodeToString(data.Bytes())
	poster := mediaTestImage(t, color.RGBA{0, 180, 0, 255})
	node := Node{Type: "video", Fields: map[string]any{"src": source, "poster": poster, "alt": "poster lifecycle", "loop": true}}
	var playback *mediaPlayback
	visible := true
	tester := ui.NewTester(func(c *ui.Context) {
		if !visible {
			return
		}
		root := mediaPlayerView(c, node, Options{})
		playback = ui.Local(root, "playback:"+source, func() mediaPlayback { t.Fatal("missing playback state"); return mediaPlayback{} })
	}, 800, 500)
	t.Cleanup(func() { visible = false; tester.Frame() })
	tester.Frame()
	if playback.Player == nil || !playback.Player.Ready() || playback.Player.Duration() == 0 || playback.Player.Playing() {
		t.Fatal("poster must coexist with a ready, paused decoder and prefetched duration")
	}
	frame, ok := tester.AccessByRole(ui.RoleImage, "poster lifecycle")
	if !ok {
		t.Fatal("video frame is absent")
	}
	x, y := int(frame.Bounds.X+frame.Bounds.W/2), int(frame.Bounds.Y+frame.Bounds.H/2)
	pixel := tester.Image().RGBAAt(x, y)
	if pixel.G < 150 || pixel.R > 30 || pixel.B > 30 {
		t.Fatalf("prefetch replaced the authored poster: %v", pixel)
	}
	mediaSnapshot(t, tester, "video-prefetched-poster")
	if err := tester.Click("video 播放"); err != nil {
		t.Fatal(err)
	}
	tester.Advance(250 * time.Millisecond)
	pixel = tester.Image().RGBAAt(x, y)
	if pixel.B < 180 || pixel.R > 30 || pixel.G > 30 {
		t.Fatalf("playback did not replace the poster with its decoded frame: %v", pixel)
	}
	if err := tester.Click("video 暂停"); err != nil {
		t.Fatal(err)
	}
	tester.Advance(time.Second)
	paused := tester.Image().RGBAAt(x, y)
	if paused != pixel || playback.Player.Playing() {
		t.Fatalf("pause must retain the decoded frame: before=%v after=%v playing=%v", pixel, paused, playback.Player.Playing())
	}
	mediaSnapshot(t, tester, "video-paused-decoded-frame")
}

func TestMediaPlayerSlidersReachPlayback(t *testing.T) {
	palette := color.Palette{color.RGBA{220, 0, 0, 255}, color.RGBA{0, 0, 220, 255}}
	animation := gif.GIF{Image: []*image.Paletted{image.NewPaletted(image.Rect(0, 0, 16, 16), palette), image.NewPaletted(image.Rect(0, 0, 16, 16), palette)}, Delay: []int{100, 100}}
	for i := range animation.Image[1].Pix {
		animation.Image[1].Pix[i] = 1
	}
	var data bytes.Buffer
	if err := gif.EncodeAll(&data, &animation); err != nil {
		t.Fatal(err)
	}
	source := "data:image/gif;base64," + base64.StdEncoding.EncodeToString(data.Bytes())
	for _, kind := range []string{"audio", "video"} {
		for _, width := range []int{390, 900} {
			t.Run(fmt.Sprintf("%s/%d", kind, width), func(t *testing.T) {
				var playback *mediaPlayback
				visible := true
				tester := ui.NewTester(func(c *ui.Context) {
					if !visible {
						return
					}
					c.SetTheme(ui.LightTheme())
					ui.Scroll(c).Fill().Children(func() {
						ui.Column(c).FillWidth().Padding(14).Gap(8).Children(func() {
							root := mediaPlayerView(c, Node{Type: kind, Fields: map[string]any{"src": source, "alt": "slider playback"}}, Options{})
							playback = ui.Local(root, "playback:"+source, func() mediaPlayback { t.Fatal("missing playback"); return mediaPlayback{} })
						})
					})
				}, width, 500)
				t.Cleanup(func() { visible = false; tester.Frame() })
				tester.Frame()
				tester.Frame()
				if playback.Player == nil || playback.Player.Playing() || playback.Player.Duration() != 2*time.Second {
					t.Fatalf("fixture must be a real paused two-second decoder: %+v", playback)
				}
				if _, ok := tester.Find("重新开始"); ok {
					t.Fatal("a player that never started must not offer replay")
				}
				if _, ok := tester.AccessByRole(ui.RoleSlider, "音量"); ok {
					t.Fatal("volume slider must stay collapsed until its control opens")
				}
				slider := func(name string) ui.AccessInfo {
					t.Helper()
					a, ok := tester.AccessByRole(ui.RoleSlider, name)
					if !ok || a.Disabled || a.Bounds.W <= 0 {
						t.Fatalf("missing enabled native slider %s: %+v", name, a)
					}
					return a
				}
				point := func(a ui.AccessInfo, fraction float32) (float32, float32) {
					return a.Bounds.X + a.Bounds.W*fraction, a.Bounds.Y + a.Bounds.H/2
				}
				seek := func(gesture string, lo, hi time.Duration) {
					t.Helper()
					tester.Frame()
					if pos := playback.Player.Position(); pos < lo || pos > hi {
						t.Errorf("%s did not seek the decoder: position=%v want=%v..%v slider=%+v", gesture, pos, lo, hi, slider("播放进度"))
					}
					if playback.Player.Playing() {
						t.Errorf("%s resumed paused media", gesture)
					}
				}
				progress := slider("播放进度")
				x, y := point(progress, .7)
				tester.ClickAt(x, y)
				if !slider("播放进度").Focused {
					t.Fatal("native progress click missed the slider")
				}
				seek("click", 1300*time.Millisecond, 1600*time.Millisecond)
				x, y = point(progress, .7)
				tester.Press(x, y)
				x, y = point(progress, .25)
				tester.Move(x, y)
				tester.Release(x, y)
				seek("drag", 200*time.Millisecond, 800*time.Millisecond)
				tester.Key(0, ui.KeyEnd)
				seek("End", 2*time.Second, 2*time.Second)
				if kind == "video" {
					frame, ok := tester.AccessByRole(ui.RoleImage, "slider playback")
					if !ok {
						t.Fatal("video frame missing")
					}
					pixel := tester.Image().RGBAAt(int(frame.Bounds.X+frame.Bounds.W/2), int(frame.Bounds.Y+frame.Bounds.H/2))
					if pixel.B < 180 || pixel.R > 30 {
						t.Errorf("End did not show the actual last blue frame: %v", pixel)
					}
				}
				tester.Key(0, ui.KeyHome)
				seek("Home", 0, 0)
				tester.Key(0, ui.KeyPageUp)
				seek("PageUp", 200*time.Millisecond, 200*time.Millisecond)

				if err := tester.Click("音量"); err != nil {
					t.Fatal(err)
				}
				volume := slider("音量")
				x, y = point(volume, .25)
				tester.ClickAt(x, y)
				checkVolume := func(gesture string, lo, hi float64) {
					t.Helper()
					tester.Frame()
					value := playback.Player.Volume()
					a := slider("音量")
					if !a.Focused || value < lo || value > hi || value != a.Now {
						t.Errorf("%s did not commit volume to player: volume=%v want=%v..%v slider=%+v", gesture, value, lo, hi, a)
					}
				}
				checkVolume("click", .1, .4)
				tester.Press(x, y)
				x, y = point(volume, .8)
				tester.Move(x, y)
				tester.Release(x, y)
				checkVolume("drag", .8, 1)
				tester.Key(0, ui.KeyHome)
				checkVolume("Home", 0, 0)
				tester.Key(0, ui.KeyEnd)
				checkVolume("End", 1, 1)
				tester.Key(0, ui.KeyLeft)
				checkVolume("ArrowLeft", .99, .99)
				t.Logf("real pointer/keyboard seek and volume passed with seek bounds=%+v, volume bounds=%+v", progress.Bounds, volume.Bounds)
				mediaSnapshot(t, tester, fmt.Sprintf("%s-%d-native-slider-input", kind, width))
			})
		}
	}
}

func TestMediaTimelineNowLabelFollowsFinalAxisWidth(t *testing.T) {
	node := mediaTestNode(t, `{"type":"gantt","title":"项目进度","axis":{"start":"09:00","end":"18:00"},"now":"13:30","nowLabel":"当前","rows":[{"label":"完整任务","start":"09:00","end":"18:00","progress":45}]}`)
	for _, width := range []int{390, 900} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			state := NewState()
			var labelWidth float32
			tester := ui.NewTester(func(c *ui.Context) {
				c.SetTheme(ui.LightTheme())
				labelWidth, _ = c.MeasureText(0, ui.Span{Text: "当前 13:30", Size: 12, Features: "tnum"})
				ui.Scroll(c).Fill().Children(func() {
					ui.Column(c).FillWidth().Padding(14).Gap(8).Children(func() { Render(c, Spec{Items: []Node{node}}, Options{State: state}) })
				})
			}, width, 410)
			check := func(stage string) {
				t.Helper()
				bar, ok := tester.Find("完整任务 09:00 – 18:00")
				if !ok {
					t.Fatal("full-axis task is missing")
				}
				label, ok := tester.Find("当前 13:30")
				if !ok {
					t.Fatal("current time label is missing")
				}
				// Find's task box is clipped by the horizontal viewport. Locate
				// the actual accent line below its bar instead of inferring it
				// from that partial width, just as the browser screenshot shows it.
				lineX := float32(-1)
				img := tester.Image()
				for x := int(bar.X); x < int(bar.X+bar.W); x++ {
					pixel := img.RGBAAt(x, int(bar.Y+bar.H+3))
					if int(pixel.B) > int(pixel.R)+20 && int(pixel.B) > int(pixel.G)+20 {
						lineX = float32(x)
						break
					}
				}
				if lineX < 0 {
					t.Fatal("current time line is absent from the actual lane pixels")
				}
				if lineX < label.X-1 || lineX > label.X+label.W+1 || label.W < labelWidth-.5 {
					t.Errorf("%s: now label does not follow final axis width: label=%+v lineX=%g fullLabelWidth=%g", stage, label, lineX, labelWidth)
				}
				if label.Y+label.H > bar.Y {
					t.Errorf("%s: now label overlaps task data: label=%+v task=%+v", stage, label, bar)
				}
			}
			check("first settled view")
			mediaSnapshot(t, tester, fmt.Sprintf("gantt-%d-now-initial", width))
			tester.SetSize(1290-width, 410)
			tester.Frame()
			check("resized view")
			tester.SetSize(width, 410)
			tester.Frame()
			check("restored view")
		})
	}
}

func TestMediaGanttEndKeepsStickyHeaderAndProgressWhole(t *testing.T) {
	node := mediaTestNode(t, `{"type":"gantt","title":"手记发布计划","axis":{"start":"09:00","end":"18:00"},"now":"13:30","nowLabel":"当前","rows":[{"label":"照片整理","start":"09:00","end":"11:00"},{"label":"正文编辑","start":"11:00","end":"15:00","progress":60},{"label":"正式发布","start":"17:00","end":"17:00","milestone":true}]}`)
	state := NewState()
	tester := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(ui.LightTheme())
		ui.Scroll(c).Fill().Children(func() {
			ui.Column(c).FillWidth().Padding(14).Gap(8).Children(func() { Render(c, Spec{Items: []Node{node}}, Options{State: state}) })
		})
	}, 390, 410)
	tester.Frame()
	viewport, ok := tester.Find("时间轴")
	if !ok {
		t.Fatal("timeline is missing")
	}
	tester.ClickAt(viewport.X+2, viewport.Y+viewport.H-2)
	tester.Key(0, ui.KeyEnd)
	tester.Frame()
	mediaSnapshot(t, tester, "gantt-390-end-sticky-whole-labels")
	img := tester.Image()
	leaked := 0
	for y := int(viewport.Y + 2); y < int(viewport.Y+12); y++ {
		for x := int(viewport.X); x < int(viewport.X+148); x++ {
			pixel := img.RGBAAt(x, y)
			if pixel.R < 160 && pixel.G < 180 && pixel.B < 210 {
				leaked++
			}
		}
	}
	if leaked > 0 {
		t.Errorf("horizontal axis leaked %d tick-ink pixels above the sticky task column", leaked)
	}
	bar, ok := tester.Find("正文编辑 11:00 – 15:00")
	if !ok {
		t.Fatal("partly visible task is missing")
	}
	fragments := 0
	for y := int(bar.Y + 6); y < int(bar.Y+bar.H-6); y++ {
		for x := int(viewport.X + 140); x < int(bar.X+bar.W-2); x++ {
			pixel := img.RGBAAt(x, y)
			if pixel.R < 120 && pixel.G < 140 && pixel.B < 190 {
				fragments++
			}
		}
	}
	if fragments > 0 {
		t.Errorf("partly occluded task shows %d dark pixels of a clipped progress label", fragments)
	}
	if label, found := tester.Find("4小时 · 60%"); found && label.W > 0 {
		t.Errorf("progress label must be hidden when its start is behind the sticky column: %+v", label)
	}
	if target, found := tester.Find("跳转到任务 照片整理"); !found || target.X < viewport.X+140 || target.W < 70 || target.X+target.W > viewport.X+viewport.W {
		t.Errorf("fully occluded task needs a complete jump affordance outside the fixed column: %+v found=%v", target, found)
	}
	tester.ClickAt(viewport.X+150, bar.Y+bar.H/2)
	tester.Frame()
	if !tester.HasText("进度 60%") {
		t.Error("hidden bar text must remain available in the task details")
	}
	if err := tester.Click("关闭详情"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	tester.ClickAt(viewport.X+2, viewport.Y+viewport.H-2)
	tester.Key(0, ui.KeyHome)
	tester.Frame()
	if label, found := tester.Find("4小时 · 60%"); !found || label.W < 60 {
		t.Errorf("Home must restore the complete progress label: %+v found=%v", label, found)
	}
	mediaSnapshot(t, tester, "gantt-390-home-whole-labels")
	if err := tester.Click("跳转到任务 正式发布"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if err := tester.Click("跳转到任务 照片整理"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if first, found := tester.Find("照片整理 09:00 – 11:00"); !found || first.X < viewport.X+140 || first.W < 70 {
		t.Errorf("jump must reveal the full early task outside the sticky column: %+v found=%v", first, found)
	}
	tester.SetSize(900, 410)
	tester.Frame()
	if label, found := tester.Find("4小时 · 60%"); !found || label.W < 60 || label.X+label.W > 900 {
		t.Errorf("wide viewport must keep the full progress label: %+v found=%v", label, found)
	}
	mediaSnapshot(t, tester, "gantt-900-whole-labels")
}

func TestMediaJSONStringKeyAndValueHaveDistinctInk(t *testing.T) {
	node := mediaTestNode(t, `{"type":"json","value":{"project":"Mountain","ready":true}}`)
	var keyWidth float32
	tester := ui.NewTester(func(c *ui.Context) {
		mediaJSON(c, node, Options{})
		keyWidth, _ = c.MeasureText(0, ui.Span{Text: "project: ", Font: "Consolas", Size: 13})
	}, 500, 300)
	tester.Frame()
	preview, ok := tester.Find("JSON字符串预览 $.project")
	if !ok {
		t.Fatal("string preview is absent")
	}
	img := tester.Image()
	green := func(x0, x1 int) int {
		n := 0
		for y := int(preview.Y); y < int(preview.Y+preview.H); y++ {
			for x := x0; x < x1; x++ {
				p := img.RGBAAt(x, y)
				if int(p.G) > int(p.R)+10 && int(p.G) > int(p.B)+10 {
					n++
				}
			}
		}
		return n
	}
	boundary := int(preview.X + keyWidth)
	if pixels := green(int(preview.X), boundary); pixels != 0 {
		t.Fatalf("JSON key inherited its string value's green ink: %d pixels", pixels)
	}
	if pixels := green(boundary, int(preview.X+preview.W)); pixels < 10 {
		t.Fatalf("JSON string value lost its semantic ink: %d pixels", pixels)
	}
	mediaSnapshot(t, tester, "json-distinct-key-value")
}
