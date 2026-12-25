package genui

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func mediaTestNode(t *testing.T, text string) Node {
	t.Helper()
	var n Node
	if err := json.Unmarshal([]byte(text), &n); err != nil {
		t.Fatal(err)
	}
	return n
}
func mediaTestImage(t *testing.T, fill color.RGBA) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 32, 24))
	for y := 0; y < 24; y++ {
		for x := 0; x < 32; x++ {
			img.SetRGBA(x, y, fill)
		}
	}
	var data bytes.Buffer
	if err := png.Encode(&data, img); err != nil {
		t.Fatal(err)
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(data.Bytes())
}
func mediaTestUI(t *testing.T, node Node) *ui.Tester {
	t.Helper()
	return mediaTestUIOptions(t, node, Options{})
}
func mediaTestUIOptions(t *testing.T, node Node, opts Options) *ui.Tester {
	t.Helper()
	if opts.State == nil {
		opts.State = NewState()
	}
	visible := true
	tester := ui.NewTester(func(c *ui.Context) {
		if !visible {
			return
		}
		ui.Column(c).FillWidth().Padding(12).Children(func() {
			element, ok := mediaView(c, node, opts)
			if !ok {
				t.Errorf("mediaView did not handle %q", node.Type)
			}
			_ = element
		})
	}, 800, 800)
	t.Cleanup(func() { visible = false; tester.Frame() })
	return tester
}
func mediaSnapshot(t *testing.T, tester *ui.Tester, name string) {
	t.Helper()
	dir := os.Getenv("GENUI_MEDIA_ARTIFACTS")
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := png.Encode(file, tester.Image()); err != nil {
		t.Fatal(err)
	}
}

func TestMediaFileTreeFoldsAndKeyboardReopens(t *testing.T) {
	tester := mediaTestUI(t, mediaTestNode(t, `{"type":"file-tree","items":[{"name":"src","type":"dir","children":[{"name":"main.go"},{"name":"nested","type":"dir","children":[{"name":"child.go"}]}]}]}`))
	if !tester.HasText("main.go") {
		t.Fatal("tree child missing")
	}
	mediaSnapshot(t, tester, "tree-open")
	if err := tester.Click("src"); err != nil {
		t.Fatal(err)
	}
	if tester.HasText("main.go") {
		t.Fatal("directory did not collapse")
	}
	tester.Key(0, ui.KeyRight)
	if !tester.HasText("main.go") {
		t.Fatal("Right did not reopen native tree")
	}
	mediaSnapshot(t, tester, "tree-reopened")
}
func TestMediaJSONFoldsRealValues(t *testing.T) {
	tester := mediaTestUI(t, mediaTestNode(t, `{"type":"json","value":{"settings":{"enabled":true,"name":"sample"},"count":2}}`))
	if tester.HasText("enabled: true") {
		t.Fatal("nested JSON objects must start collapsed")
	}
	if err := tester.Click("settings: {2}"); err != nil {
		t.Fatal(err)
	}
	if !tester.HasText("enabled: true") {
		t.Fatalf("JSON branch did not expand: %v", tester.Texts())
	}
	tester.Key(0, ui.KeyLeft)
	if tester.HasText("enabled: true") {
		t.Fatal("JSON branch did not collapse with keyboard")
	}
	mediaSnapshot(t, tester, "json-collapsed")
}
func TestMediaCarouselButtonsAndWheelScroll(t *testing.T) {
	tester := mediaTestUI(t, mediaTestNode(t, `{"type":"carousel","itemWidth":300,"items":[{"type":"text","content":"slide-one"},{"type":"text","content":"slide-two"},{"type":"text","content":"slide-three"},{"type":"text","content":"slide-four"}]}`))
	before, ok := tester.Find("slide-two")
	if !ok {
		t.Fatal("first slide not built")
	}
	if err := tester.Click("轮播下一项"); err != nil {
		t.Fatal(err)
	}
	after, _ := tester.Find("slide-two")
	if after.X >= before.X {
		t.Fatalf("next did not scroll: before=%+v after=%+v", before, after)
	}
	if err := tester.Click("轮播上一项"); err != nil {
		t.Fatal(err)
	}
	restored, _ := tester.Find("slide-two")
	if restored.X != before.X {
		t.Fatalf("previous did not return: %v != %v", restored.X, before.X)
	}
	tester.Wheel(restored.X+20, restored.Y+restored.H/2, 120, 0)
	tester.Advance(time.Second)
	wheeled, _ := tester.Find("slide-two")
	if wheeled.X >= restored.X {
		t.Fatalf("wheel did not scroll: before=%+v after=%+v", restored, wheeled)
	}
	mediaSnapshot(t, tester, "carousel")
}
func TestMediaCodeCopiesExactContentAndDiffSwitches(t *testing.T) {
	code := "package main\n\nfunc main() { println(\"actual\") }\n"
	tester := mediaTestUI(t, Node{Type: "code", Fields: map[string]any{"lang": "go", "code": code}})
	if err := tester.Click("复制代码"); err != nil {
		t.Fatal(err)
	}
	if tester.Clipboard() != code {
		t.Fatalf("copied %q", tester.Clipboard())
	}
	mediaSnapshot(t, tester, "code")
	diff := mediaTestUI(t, mediaTestNode(t, `{"type":"diff","diffs":[{"path":"main.go","oldText":"old line\nshared\n","newText":"new line\nshared\nadded\n"}]}`))
	if err := diff.Click("并排"); err != nil {
		t.Fatal(err)
	}
	if !diff.HasText("合并") {
		t.Fatal("diff did not change to native split mode")
	}
	mediaSnapshot(t, diff, "diff-split")
	if err := diff.Click("合并"); err != nil {
		t.Fatal(err)
	}
	if !diff.HasText("并排") {
		t.Fatal("diff did not return to unified mode")
	}
}
func TestMediaImageLightboxAndGalleryNavigation(t *testing.T) {
	red := mediaTestImage(t, color.RGBA{220, 15, 20, 255})
	blue := mediaTestImage(t, color.RGBA{10, 35, 225, 255})
	tester := mediaTestUIOptions(t, Node{Type: "image", Fields: map[string]any{"src": "assets/photo.png", "alt": "actual-image", "caption": "source caption"}}, Options{MediaURL: func(source string) string {
		if source == "assets/photo.png" {
			return red
		}
		return source
	}})
	imageBox, found := tester.Find("查看图片 actual-image")
	if !found {
		t.Fatal("resolved image was missing")
	}
	pixel := tester.Image().RGBAAt(int(imageBox.X+imageBox.W/2), int(imageBox.Y+imageBox.H/2))
	if pixel.R < 200 || pixel.B > 30 {
		t.Fatalf("resolver did not load real image pixels: %v", pixel)
	}
	if err := tester.Click("查看图片 actual-image"); err != nil {
		t.Fatal(err)
	}
	if !tester.HasText("关闭") {
		t.Fatal("image did not open native lightbox")
	}
	mediaSnapshot(t, tester, "image-lightbox")
	if err := tester.Click("关闭"); err != nil {
		t.Fatal(err)
	}
	if tester.HasText("关闭") {
		t.Fatal("lightbox did not close")
	}
	group := mediaTestUI(t, Node{Type: "image-group", Fields: map[string]any{"items": []any{map[string]any{"src": red, "alt": "red image", "caption": "red-caption"}, map[string]any{"src": blue, "alt": "blue image", "caption": "blue-caption"}}}})
	if err := group.Click("red image"); err != nil {
		t.Fatal(err)
	}
	if !group.HasText("1 / 2") {
		t.Fatal("gallery did not open first image")
	}
	if err := group.Click("下一张"); err != nil {
		t.Fatal(err)
	}
	if !group.HasText("2 / 2") {
		t.Fatal("gallery did not advance")
	}
	mediaSnapshot(t, group, "gallery-next")
}
func TestMediaCompareDragRevealsActualOtherPixels(t *testing.T) {
	red := mediaTestImage(t, color.RGBA{230, 0, 0, 255})
	blue := mediaTestImage(t, color.RGBA{0, 0, 230, 255})
	tester := mediaTestUI(t, Node{Type: "compare", Fields: map[string]any{"mode": "slider", "before": map[string]any{"src": red, "label": "before"}, "after": map[string]any{"src": blue, "label": "after"}}})
	box, ok := tester.Find("拖动前后图片分割线")
	if !ok {
		t.Fatal("compare frame missing")
	}
	// The 4:3 source is narrower than this viewport. Target an actual image
	// position, then verify the split and both sources on either side of it.
	image := mediaAnchorExpected(box, 32, 24)
	mediaSnapshot(t, tester, "compare-before")
	tester.Move(image.X+image.W*.25, image.Y+image.H*.75)
	if tester.Cursor() != ui.CursorResizeEW {
		t.Fatalf("slider must advertise horizontal dragging: %v", tester.Cursor())
	}
	x := image.X + image.W*.8
	y := image.Y + image.H/2
	probe := int(image.Y + image.H*.7)
	before := tester.Image().RGBAAt(int(x)-4, probe)
	tester.Press(image.X+image.W/2, y)
	tester.Move(x, y)
	tester.Release(x, y)
	mediaSnapshot(t, tester, "compare-dragged")
	slider, ok := tester.AccessByRole(ui.RoleSlider, "拖动前后图片分割线")
	left := tester.Image().RGBAAt(int(x)-4, probe)
	right := tester.Image().RGBAAt(int(x)+4, probe)
	if !ok || slider.Now != 80 || before.B <= before.R || left.R <= left.B || right.B <= right.R {
		t.Fatalf("drag at x=%v in %+v: value=%v before=%v left=%v right=%v", x, image, slider.Now, before, left, right)
	}
	t.Logf("80%% at x=%.1f in %+v, left=%v right=%v", x, image, left, right)
}
func TestMediaScheduleActionsAndGanttInferredDates(t *testing.T) {
	var action Action
	node := mediaTestNode(t, `{"type":"schedule","view":"timeline","axis":{"start":"09:00","end":"18:00"},"rows":[{"group":"Monday","items":[{"label":"Design","start":"09:00","end":"11:00","hint":"Review prototype","action":"review"},{"label":"Build","start":"10:00","end":"12:00"}]}]}`)
	tester := ui.NewTester(func(c *ui.Context) { mediaSchedule(c, node, Options{OnAction: func(a Action) { action = a }}) }, 800, 700)
	if err := tester.Click("Design 09:00 – 11:00"); err != nil {
		t.Fatal(err)
	}
	if action.ID != "review" {
		t.Fatalf("event must fire action on its first click: %+v", action)
	}
	payload, ok := action.Value.(map[string]any)
	if !ok || payload["type"] != "schedule" || payload["group"] != "Monday" || payload["label"] != "Design" || payload["start"] != "09:00" || payload["end"] != "11:00" {
		t.Fatalf("schedule action payload=%+v", action.Value)
	}
	if err := tester.Click("Build 10:00 – 12:00"); err != nil {
		t.Fatal(err)
	}
	if !tester.HasText("关闭详情") {
		t.Fatal("non-action event must open its details")
	}
	mediaSnapshot(t, tester, "schedule-details")
	gantt := mediaTestNode(t, `{"type":"gantt","now":"2026-12-07","nowLabel":"Now","rows":[{"label":"Implementation","start":"2026-12-06","end":"2026-12-08","progress":45},{"label":"Launch","start":"2026-12-09","milestone":true}]}`)
	rows := mediaResolveRows(gantt)
	if len(rows) != 2 || !rows[0].Axis.Date || rows[0].Axis.End <= rows[1].Events[0].Start {
		t.Fatalf("invalid inferred inclusive date axis: %+v", rows)
	}
	ganttTester := mediaTestUI(t, gantt)
	if !ganttTester.HasText("Implementation") {
		t.Fatal("gantt task missing")
	}
	mediaSnapshot(t, ganttTester, "gantt")
}
func TestMediaOverlapPartitionAndDateValidation(t *testing.T) {
	events := mediaPositionEvents([]mediaTimeEvent{{Start: 540, End: 660}, {Start: 600, End: 720}, {Start: 720, End: 780}, {Start: 600, End: 630}})
	if events[0].Tracks != 3 || events[1].Tracks != 3 || events[3].Tracks != 1 {
		t.Fatalf("overlapping events do not get independent tracks: %+v", events)
	}
	for _, bad := range []string{"24:01", "08:99", "-1:00", "2026-02-30"} {
		if _, _, ok := mediaTimeValue(bad); ok {
			t.Fatalf("accepted %q", bad)
		}
	}
}
func TestMediaNativePlayerControlsAdvanceFrames(t *testing.T) {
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
	node := Node{Type: "video", Fields: map[string]any{"src": "assets/movie.gif", "loop": true, "alt": "animated-source"}}
	var playback *mediaPlayback
	visible := true
	tester := ui.NewTester(func(c *ui.Context) {
		if !visible {
			return
		}
		root := mediaPlayerView(c, node, Options{MediaURL: func(reference string) string {
			if reference == "assets/movie.gif" {
				return source
			}
			return reference
		}})
		playback = ui.Local(root, "playback:"+source, func() mediaPlayback { t.Error("playback state was missing"); return mediaPlayback{} })
	}, 800, 800)
	t.Cleanup(func() { visible = false; tester.Frame() })
	if err := tester.Click("video 播放"); err != nil {
		t.Fatal(err)
	}
	if !tester.HasText("暂停") {
		t.Fatalf("player failed to start: state=%+v labels=%v", playback, tester.Texts())
	}
	firstPixel := tester.Image().RGBAAt(400, 200)
	if firstPixel.R < 180 || firstPixel.B > 30 {
		t.Fatalf("first actual decoded frame=%v", firstPixel)
	}
	mediaSnapshot(t, tester, "video-playing")
	tester.Advance(250 * time.Millisecond)
	nextPixel := tester.Image().RGBAAt(400, 200)
	if nextPixel.B < 180 || nextPixel.R > 30 {
		t.Fatalf("native animation did not advance: first=%v next=%v", firstPixel, nextPixel)
	}
	if err := tester.Click("暂停"); err != nil {
		t.Fatal(err)
	}
	if !tester.HasText("播放") {
		t.Fatal("native player failed to pause")
	}
	if err := tester.Click("音量"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("静音"); err != nil {
		t.Fatal(err)
	}
	if !tester.HasText("取消静音") {
		t.Fatal("mute toggle failed")
	}
	if err := tester.Click("重新开始"); err != nil {
		t.Fatal(err)
	}
	if !tester.HasText("暂停") {
		t.Fatal("restart did not resume")
	}
	if strings.Contains(strings.Join(tester.Texts(), " "), "播放失败") {
		t.Fatal("real native decoder failed")
	}
}

func TestMediaCarouselViewportPagesAndTrackKeyboard(t *testing.T) {
	node := mediaTestNode(t, `{"type":"carousel","items":[{"type":"text","content":"one"},{"type":"text","content":"two"},{"type":"text","content":"three"},{"type":"text","content":"four"},{"type":"text","content":"five"},{"type":"text","content":"six"}]}`)
	var state *ui.ScrollState
	tester := ui.NewTester(func(c *ui.Context) {
		root := mediaCarousel(c, node, Options{})
		state = ui.Local(root, "carousel-scroll", func() ui.ScrollState { t.Fatal("missing native carousel scroll"); return ui.ScrollState{} })
	}, 800, 500)
	tester.Frame()
	track, _ := tester.Find("轮播轨道")
	if err := tester.Click("轮播下一项"); err != nil {
		t.Fatal(err)
	}
	if delta := state.X - track.W*.85; delta < -1 || delta > 1 {
		t.Fatalf("page must move .85 viewport: x=%g width=%g", state.X, track.W)
	}
	if err := tester.Click("轮播轨道"); err != nil {
		t.Fatal(err)
	}
	tester.Key(0, ui.KeyHome)
	if state.X != 0 {
		t.Fatalf("Home x=%g", state.X)
	}
	tester.Key(0, ui.KeyRight)
	if state.X != 252 {
		t.Fatalf("ArrowRight uses default240 +gap12: x=%g", state.X)
	}
	tester.Key(0, ui.KeyEnd)
	if state.X != state.MaxX {
		t.Fatalf("End x=%g max=%g", state.X, state.MaxX)
	}
}

func TestMediaGalleryKeyboardIdentityBoundariesAndResponsiveGrid(t *testing.T) {
	red := mediaTestImage(t, color.RGBA{230, 0, 0, 255})
	blue := mediaTestImage(t, color.RGBA{0, 0, 230, 255})
	items := []any{map[string]any{"src": red, "alt": "red-tile"}, map[string]any{"src": blue, "alt": "blue-tile"}, map[string]any{"src": red, "alt": "duplicate-red"}}
	node := Node{Type: "image-group", Fields: map[string]any{"title": "Actual gallery", "items": items}}
	tester := ui.NewTester(func(c *ui.Context) { mediaImageGroup(c, node, Options{}) }, 800, 700)
	tester.Frame()
	redBox, _ := tester.Find("red-tile")
	blueBox, _ := tester.Find("blue-tile")
	if redBox.Y != blueBox.Y || blueBox.X <= redBox.X {
		t.Fatalf("wide gallery must form rows: red=%+v blue=%+v", redBox, blueBox)
	}
	if err := tester.Click("blue-tile"); err != nil {
		t.Fatal(err)
	}
	if !tester.HasText("2 / 3") {
		t.Fatal("wrong initial image")
	}
	tester.Key(0, ui.KeyEnd)
	if !tester.HasText("3 / 3") {
		t.Fatalf("End did not select last image: %v", tester.Texts())
	}
	tester.Key(0, ui.KeyRight)
	if !tester.HasText("3 / 3") {
		t.Fatal("last must not wrap")
	}
	// The same source's occurrence stays selected when a different source moves before it.
	node.Fields["items"] = []any{items[0], items[2], items[1]}
	tester.Frame()
	if !tester.HasText("2 / 3") {
		t.Fatal("duplicate image selection lost its source+occurrence identity")
	}
	tester.Key(0, ui.KeyHome)
	if !tester.HasText("1 / 3") {
		t.Fatal("Home did not select first")
	}
	tester.Key(0, ui.KeyLeft)
	if !tester.HasText("1 / 3") {
		t.Fatal("first must not wrap")
	}
	tester.Key(0, ui.KeyEscape)
	tester.SetSize(320, 600)
	tester.Frame()
	tester.Frame()
	redBox, _ = tester.Find("red-tile")
	blueBox, _ = tester.Find("blue-tile")
	if blueBox.Y <= redBox.Y || redBox.W > 320 || blueBox.W > 320 {
		t.Fatalf("narrow gallery must stack within viewport: red=%+v blue=%+v", redBox, blueBox)
	}
}

func TestMediaCompareLetterboxClickAndMixedAspectEndpoints(t *testing.T) {
	before := mediaAnchorSource(t, 120, 240, color.RGBA{220, 20, 30, 255})
	after := mediaAnchorSource(t, 640, 120, color.RGBA{20, 40, 220, 255})
	node := Node{Type: "compare", Fields: map[string]any{
		"mode": "slider", "height": float64(240),
		"before": map[string]any{"src": before, "alt": "portrait-before", "label": "之前"},
		"after":  map[string]any{"src": after, "alt": "panorama-after", "label": "之后"},
	}}
	tt := mediaAnchorTester(Spec{Items: []Node{node}}, 648, 300)
	frame, ok := tt.Find("拖动前后图片分割线")
	if !ok {
		t.Fatal("compare slider is absent")
	}
	beforeRect := mediaAnchorExpected(frame, 120, 240)
	cx, cy := int(beforeRect.X+beforeRect.W/2), int(frame.Y+frame.H/2)
	// A click on letterbox is still the full-frame control, while its value
	// comes from the actual photo inset rather than the padded view width.
	tt.ClickAt(frame.X+frame.W-2, frame.Y+frame.H/2)
	right, ok := tt.AccessByRole(ui.RoleSlider, "拖动前后图片分割线")
	if !ok || right.Now != 100 {
		t.Fatalf("outer letterbox click must reach End without desynchronizing the image: value=%v found=%v", right.Now, ok)
	}
	pixel := tt.Image().RGBAAt(cx, cy)
	if pixel.R < 180 || pixel.B > 70 {
		t.Fatalf("End must show the entire portrait before source: %v", pixel)
	}
	// Past the narrower before source, End must not leave a stripe of the
	// after panorama leaking through the last few pixels of the viewport.
	leak := tt.Image().RGBAAt(int(beforeRect.X+beforeRect.W+20), cy)
	if leak.R < 210 || leak.G < 210 || leak.B < 210 {
		t.Fatalf("End leaked the clipped after source beyond the portrait edge: %v", leak)
	}
	tt.ClickAt(frame.X+2, frame.Y+frame.H/2)
	left, ok := tt.AccessByRole(ui.RoleSlider, "拖动前后图片分割线")
	if !ok || left.Now != 0 {
		t.Fatalf("opposite letterbox click must reach Home: value=%v found=%v", left.Now, ok)
	}
	pixel = tt.Image().RGBAAt(cx, cy)
	if pixel.B < 180 || pixel.R > 70 {
		t.Fatalf("Home must show the entire after panorama: %v", pixel)
	}
}

func TestMediaCompareLongLabels(t *testing.T) {
	left := "封面初稿 · 保留原始构图和深蓝色标题背景"
	right := "coastline-field-notes-cover-revised-2026-12-13.png"
	node := Node{Type: "compare", Fields: map[string]any{
		"mode": "slider", "height": float64(240), "title": "封面调整",
		"before": map[string]any{"src": mediaAnchorSource(t, 160, 90, color.RGBA{24, 45, 70, 255}), "alt": "before-source", "label": left},
		"after":  map[string]any{"src": mediaAnchorSource(t, 160, 90, color.RGBA{235, 176, 118, 255}), "alt": "after-source", "label": right},
	}}
	for _, width := range []int{320, 648} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			tt := mediaAnchorTester(Spec{Items: []Node{node}}, width, 370)
			mediaSnapshot(t, tt, fmt.Sprintf("compare-long-labels-%d", width))
			frame, ok := tt.Find("拖动前后图片分割线")
			l, lok := tt.Find(left)
			r, rok := tt.Find(right)
			if !ok || !lok || !rok || l.X < frame.X || r.X+r.W > frame.X+frame.W || l.X+l.W+8 > r.X || l.H <= 20 || r.H <= 20 {
				t.Fatalf("long labels should wrap in separate columns: frame=%+v left=%+v right=%+v", frame, l, r)
			}
		})
	}
}

func TestMediaCompareSliderInput(t *testing.T) {
	const name = "拖动前后图片分割线"
	node := Node{Type: "compare", Fields: map[string]any{
		"mode": "slider", "height": float64(180),
		"before": map[string]any{"src": mediaAnchorSource(t, 200, 90, color.RGBA{255, 255, 255, 255}), "label": "原稿"},
		"after":  map[string]any{"src": mediaAnchorSource(t, 200, 90, color.RGBA{37, 99, 217, 255}), "label": "终稿"},
	}}
	tt := mediaAnchorTester(Spec{Items: []Node{node}}, 428, 208)
	frame, ok := tt.Find(name)
	if !ok {
		t.Fatal("slider missing")
	}
	mediaSnapshot(t, tt, "compare-light-blue")
	cx, cy := int(frame.X+frame.W/2), int(frame.Y+frame.H/2)
	core := tt.Image().RGBAAt(cx-8, cy+8)
	rim := tt.Image().RGBAAt(cx+15, cy)
	if core.B < 160 || core.R > 100 || rim.R < 210 || rim.G < 210 || rim.B < 210 {
		t.Fatalf("divider must contrast with both source colors: core=%v rim=%v", core, rim)
	}
	tt.Key(0, ui.KeyTab)
	tt.Key(0, ui.KeyRight)
	moved, ok := tt.AccessByRole(ui.RoleSlider, name)
	mediaSnapshot(t, tt, "compare-keyboard")
	if !ok || !strings.Contains(moved.Description, "原稿 / 终稿") || !strings.Contains(moved.Description, "Home / End") {
		t.Fatalf("slider description should name both images and keyboard controls: %+v", moved)
	}
	tt.Key(0, ui.KeyHome)
	mediaSnapshot(t, tt, "compare-home")
	tt.Key(0, ui.KeyEnd)
	mediaSnapshot(t, tt, "compare-end")
	x, y := frame.X+frame.W*.23, frame.Y+24
	tt.Press(x, y)
	tt.Move(frame.X+frame.W*.73, y)
	tt.Release(frame.X+frame.W*.73, y)
	mediaSnapshot(t, tt, "compare-73")
	drag, _ := tt.AccessByRole(ui.RoleSlider, name)
	if !ok || !moved.Focused || moved.Now != 51 || moved.Step != 1 || drag.Now != 73 {
		t.Fatalf("expected Tab, Right to 51 and drag to 73: focus=%v step=%v key=%v drag=%v", moved.Focused, moved.Step, moved.Now, drag.Now)
	}
}

func TestMediaCompareCatalogSample(t *testing.T) {
	base := os.Getenv("GENUI_COMPARE_SAMPLE")
	if base == "" {
		t.Skip()
	}
	for _, variant := range []string{"cover", "portrait", "fine"} {
		before, after := filepath.Join(base, "cover-a.png"), filepath.Join(base, "cover-b.png")
		if variant == "portrait" {
			before = mediaAnchorSource(t, 60, 240, color.RGBA{21, 51, 67, 255})
			after = mediaAnchorSource(t, 60, 240, color.RGBA{215, 145, 97, 255})
		}
		node := Node{Type: "compare", Fields: map[string]any{
			"mode": "slider", "height": float64(240), "title": "封面调整",
			"before": map[string]any{"src": before, "caption": "封面 A"},
			"after":  map[string]any{"src": after, "caption": "封面 B"},
		}}
		tt := mediaAnchorTester(Spec{Items: []Node{node}}, 648, 350)
		if variant == "fine" {
			frame, _ := tt.Find("拖动前后图片分割线")
			tt.ClickAt(frame.X+frame.W*.21, frame.Y+24)
		}
		mediaSnapshot(t, tt, "compare-"+variant)
	}
}

func TestMediaCompareFallbackLabelsResponsiveAndModal(t *testing.T) {
	source := mediaTestImage(t, color.RGBA{10, 150, 90, 255})
	node := Node{Type: "compare", Fields: map[string]any{"before": map[string]any{"src": source}, "after": map[string]any{"src": source}}}
	tester := ui.NewTester(func(c *ui.Context) { mediaCompare(c, node, Options{}) }, 800, 1000)
	tester.Frame()
	before, _ := tester.Find("查看对比图片 改动前")
	after, _ := tester.Find("查看对比图片 改动后")
	if before.Y != after.Y || after.X <= before.X {
		t.Fatalf("wide side layout=%+v %+v", before, after)
	}
	if err := tester.Click("查看对比图片 改动后"); err != nil {
		t.Fatal(err)
	}
	if !tester.HasText("关闭") {
		t.Fatal("compare panel must open real modal")
	}
	tester.Key(0, ui.KeyEscape)
	tester.SetSize(350, 1000)
	tester.Frame()
	tester.Frame()
	before, _ = tester.Find("查看对比图片 改动前")
	after, _ = tester.Find("查看对比图片 改动后")
	if after.Y <= before.Y || before.W > 350 {
		t.Fatalf("narrow side must stack: %+v %+v", before, after)
	}
}

func TestMediaGanttCollapseSummaryJumpAndDirectPayload(t *testing.T) {
	node := mediaTestNode(t, `{"type":"gantt","axis":{"start":"2026-12-01","end":"2026-12-30"},"rows":[{"group":"Team","items":[{"label":"Early","start":"2026-12-01","end":"2026-12-02","progress":45},{"label":"Late","start":"2026-12-29","end":"2026-12-30","action":"open-late"}]}]}`)
	var actions []Action
	tester := ui.NewTester(func(c *ui.Context) {
		mediaSchedule(c, node, Options{OnAction: func(a Action) { actions = append(actions, a) }})
	}, 800, 700)
	tester.Frame()
	if _, ok := tester.Find("分组摘要 Team"); !ok {
		t.Fatal("group summary missing")
	}
	if err := tester.Click("跳转到任务 Late"); err != nil {
		t.Fatal(err)
	}
	late, ok := tester.Find("Late 2026-12-29 – 2026-12-30")
	if !ok || late.W <= 0 || late.X < 0 || late.X >= 800 {
		t.Fatalf("jump failed to reveal actual task: %+v", late)
	}
	if err := tester.Click("Late 2026-12-29 – 2026-12-30"); err != nil {
		t.Fatal(err)
	}
	if len(actions) != 1 {
		t.Fatalf("first click must fire once: %v", actions)
	}
	payload := actions[0].Value.(map[string]any)
	if payload["type"] != "gantt" || payload["group"] != "Team" || payload["label"] != "Late" {
		t.Fatalf("gantt payload=%v", payload)
	}
	metadata, ok := tester.Find("任务信息 Late")
	if !ok || metadata.X < 0 || metadata.X+metadata.W > 800 {
		t.Fatalf("task metadata must remain pinned after horizontal jump: %+v", metadata)
	}
	// The group control must remain clickable at the far end of the timeline.
	if err := tester.Click("切换分组 Team"); err != nil {
		t.Fatal(err)
	}
	if tester.HasText("Early") || tester.HasText("Late") {
		t.Fatal("collapsed group still renders tasks")
	}
	if _, ok := tester.Find("分组摘要 Team"); !ok {
		t.Fatal("collapsed summary missing")
	}
	if err := tester.Click("切换分组 Team"); err != nil {
		t.Fatal(err)
	}
	if !tester.HasText("Early") {
		t.Fatal("group failed to reopen")
	}
}

func TestMediaUngroupedActionOmitsGroup(t *testing.T) {
	var action Action
	var selected *mediaTimeEvent
	mediaActivateEvent("gantt", mediaTimeEvent{Node: mediaTestNode(t, `{"label":"Task","start":"09:00","end":"10:00","action":"go"}`)}, Options{OnAction: func(a Action) { action = a }}, &selected)
	payload := action.Value.(map[string]any)
	if _, ok := payload["group"]; ok {
		t.Fatalf("ungrouped payload must omit group: %v", payload)
	}
}
