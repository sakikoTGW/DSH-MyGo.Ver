package genui

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func basicsTestSpec(t *testing.T, source string) Spec {
	t.Helper()
	var spec Spec
	if err := json.Unmarshal([]byte(source), &spec); err != nil {
		t.Fatal(err)
	}
	return spec
}
func basicsTestView(spec Spec, opts Options) func(*ui.Context) {
	return func(c *ui.Context) {
		ui.Column(c).FillWidth().Background(c.Theme().Background).Children(func() { Render(c, spec, opts) })
	}
}
func basicsRect(t *testing.T, tt *ui.Tester, name string) ui.Rect {
	t.Helper()
	r, ok := tt.Find(name)
	if !ok {
		t.Fatalf("missing %q in %v", name, tt.Texts())
	}
	return r
}
func basicsNear(a, b float32) bool { return math.Abs(float64(a-b)) < 1.5 }

func TestBasicsRingIsCircularAndValueChangesArc(t *testing.T) {
	render := func(value float64) *image.RGBA {
		return ui.Render(func(c *ui.Context) { basicsRing(c, value, Options{}) }, 100, 100, 1)
	}
	zero, quarter, full := render(0), render(25), render(100)
	// The ring lives at cx=cy=46,r=34. Its right/left sides are paint, not a bar.
	if zero.RGBAAt(80, 46).A == 0 || zero.RGBAAt(12, 46).A == 0 {
		t.Fatal("ring sides were not painted")
	}
	if zero.RGBAAt(0, 0) != zero.RGBAAt(95, 95) || zero.RGBAAt(80, 46) == zero.RGBAAt(0, 0) || zero.RGBAAt(12, 46) == zero.RGBAAt(0, 0) {
		t.Fatal("ring sides or clear square corners are wrong")
	}
	if zero.RGBAAt(70, 22) == quarter.RGBAAt(70, 22) {
		t.Fatal("25% did not paint the upper-right circular arc")
	}
	if zero.RGBAAt(22, 70) != quarter.RGBAAt(22, 70) {
		t.Fatal("25% painted the lower-left unfilled arc")
	}
	if full.RGBAAt(22, 70) == zero.RGBAAt(22, 70) {
		t.Fatal("100% did not complete the circular arc")
	}
	spec := basicsTestSpec(t, `{"items":[{"type":"progress","variant":"ring","value":75,"label":"Ring","valueLabel":"3 of 4"}]}`)
	tt := ui.NewTester(basicsTestView(spec, Options{}), 300, 180)
	r := basicsRect(t, tt, "75%")
	if r.W < 80 || r.H < 80 || !basicsNear(r.W, r.H) {
		t.Fatalf("ring is not square: %+v", r)
	}
	basicsRect(t, tt, "3 of 4")
}
func TestBasicsProgressTargetAndZeroHundred(t *testing.T) {
	render := func(value, target float64) *image.RGBA {
		return ui.Render(func(c *ui.Context) {
			basicsProgressTrack(c, Node{Fields: map[string]any{"target": target}}, value, Options{})
		}, 200, 20, 1)
	}
	none, full := render(0, 80), render(100, 80)
	if none.RGBAAt(40, 5) == full.RGBAAt(40, 5) {
		t.Fatal("bar value did not change its fill")
	}
	if none.RGBAAt(160, 1) == none.RGBAAt(120, 1) {
		t.Fatal("target marker missing or at incorrect percentage")
	}
}
func TestBasicsOfficialIconCataloguePaintsVectors(t *testing.T) {
	var icons map[string]basicsIconData
	if err := json.Unmarshal(basicsIconJSON, &icons); err != nil {
		t.Fatal(err)
	}
	if len(icons) != 749 {
		t.Fatalf("got %d official icons", len(icons))
	}
	for name := range icons {
		if basicsIconSVG(name) == nil {
			t.Errorf("official vector %s failed to parse", name)
		}
	}
	spec := basicsTestSpec(t, `{"items":[{"type":"icon","name":"Nodes","size":24,"label":"Network"},{"type":"icon","name":"Check","size":32,"tile":true,"label":"Done"}]}`)
	tt := ui.NewTester(basicsTestView(spec, Options{}), 200, 150)
	if slices.Contains(tt.Texts(), "Nodes") || slices.Contains(tt.Texts(), "Check") {
		t.Fatal("icon rendered its name as text")
	}
	r := basicsRect(t, tt, "Network")
	if !basicsNear(r.W, 24) || !basicsNear(r.H, 24) {
		t.Fatalf("icon size: %+v", r)
	}
	painted := 0
	img := tt.Image()
	bg := img.RGBAAt(int(r.X), int(r.Y))
	for y := int(r.Y); y < int(r.Y+r.H); y++ {
		for x := int(r.X); x < int(r.X+r.W); x++ {
			if img.RGBAAt(x, y) != bg {
				painted++
			}
		}
	}
	if painted < 15 {
		t.Fatalf("vector did not paint recognizable geometry: %d pixels", painted)
	}
	tile := basicsRect(t, tt, "Done")
	if tile.W < 45 || tile.H < 45 {
		t.Fatalf("tile plate missing: %+v", tile)
	}
}
func TestBasicsGridColumnsSpanAndHiddenNodes(t *testing.T) {
	spec := basicsTestSpec(t, `{"items":[{"type":"grid","cols":3,"gap":12,"items":[{"type":"text","content":"Wide","span":2},{"type":"text","content":"Narrow"},{"type":"text","content":"Hidden","when":{"field":"show","op":"eq","value":true}},{"type":"text","content":"Next"}]}]}`)
	tt := ui.NewTester(basicsTestView(spec, Options{State: NewState()}), 720, 220)
	wide, narrow, next := basicsRect(t, tt, "Wide"), basicsRect(t, tt, "Narrow"), basicsRect(t, tt, "Next")
	if !basicsNear(wide.Y, narrow.Y) || wide.W < narrow.W*1.9 || narrow.X < wide.X+wide.W {
		t.Fatalf("grid ignores cols/span: wide=%+v narrow=%+v", wide, narrow)
	}
	if next.Y <= wide.Y || !basicsNear(next.X, wide.X) {
		t.Fatalf("hidden cell occupied grid space: next=%+v wide=%+v", next, wide)
	}
	if _, ok := tt.Find("Hidden"); ok {
		t.Fatal("hidden grid node rendered")
	}
}
func TestBasicsLayoutGapPaddingAlignmentAndColumnPercent(t *testing.T) {
	spec := basicsTestSpec(t, `{"items":[{"type":"row","gap":10,"padding":12,"align":"start","items":[{"type":"col","width":25,"gap":20,"items":[{"type":"text","content":"A"},{"type":"text","content":"B"}]},{"type":"col","width":50,"items":[{"type":"text","content":"C"}]}]},{"type":"row","justify":"end","items":[{"type":"badge","label":"End"}]}]}`)
	tt := ui.NewTester(basicsTestView(spec, Options{}), 800, 200)
	a, b, cr := basicsRect(t, tt, "A"), basicsRect(t, tt, "B"), basicsRect(t, tt, "C")
	if !basicsNear(a.X, 12) || !basicsNear(a.Y, 12) || !basicsNear(a.W, 194) {
		t.Fatalf("column percentage/padding ignored: %+v", a)
	}
	if !basicsNear(cr.X-a.X-a.W, 10) || !basicsNear(b.Y-a.Y-a.H, 20) {
		t.Fatalf("row/column gap ignored: A=%+v B=%+v C=%+v", a, b, cr)
	}
	end := basicsRect(t, tt, "End")
	if end.X < 740 {
		t.Fatalf("justify end ignored: %+v", end)
	}
}
func TestBasicsRowCatalogItemsShareHorizontalLine(t *testing.T) {
	for _, entry := range Catalog() {
		if entry.Type != "row" {
			continue
		}
		tt := ui.NewTester(basicsTestView(entry.Spec, Options{State: NewState()}), 640, 160)
		items := entry.Spec.Items[0].Items
		a, b, cr := basicsRect(t, tt, items[0].String("label")), basicsRect(t, tt, items[1].String("content")), basicsRect(t, tt, items[2].String("label"))
		if !basicsNear(a.Y+a.H/2, b.Y+b.H/2) || !basicsNear(b.Y+b.H/2, cr.Y+cr.H/2) || b.X <= a.X+a.W || cr.X <= b.X+b.W {
			t.Fatalf("row children are not on one horizontal line: badge=%+v text=%+v button=%+v", a, b, cr)
		}
		return
	}
	t.Fatal("row catalogue missing")
}

func TestBasicsBlocksObjectNullCaptionAndActions(t *testing.T) {
	spec := basicsTestSpec(t, `{"items":[{"type":"blocks","id":"bits","columns":4,"title":"Bits","caption":"Legend","rows":[{"label":"row","variant":"plain","cells":[{"id":"sign","text":"1","sub":"SF","tone":"danger","action":"pick","value":7},null,"0",{"text":"last","color":"#00aa00"}]},{"label":"lower","variant":"outline","cells":["A","B"]}]}]}`)
	state := NewState()
	var actions []Action
	tt := ui.NewTester(basicsTestView(spec, Options{State: state, OnAction: func(a Action) { actions = append(actions, a) }}), 420, 260)
	for _, text := range []string{"Bits", "Legend", "row", "SF", "last", "lower", "A", "B"} {
		basicsRect(t, tt, text)
	}
	first, third := basicsRect(t, tt, "1"), basicsRect(t, tt, "0")
	if third.X-first.X < 130 {
		t.Fatalf("null did not preserve its blank slot: first=%+v third=%+v", first, third)
	}
	if err := tt.Click("1 SF"); err != nil {
		t.Fatal(err)
	}
	if state.value("bits", nil) != "sign" || len(actions) != 1 || actions[0].ID != "pick" || actions[0].Value != float64(7) {
		t.Fatalf("selection/action wrong: state=%v actions=%+v", state.values, actions)
	}
	// A disabled surface neither changes selection nor emits actions.
	state = NewState()
	actions = nil
	tt = ui.NewTester(basicsTestView(spec, Options{State: state, Disabled: true, OnAction: func(a Action) { actions = append(actions, a) }}), 420, 260)
	_ = tt.Click("1 SF")
	if len(actions) != 0 || state.value("bits", nil) != nil {
		t.Fatal("disabled blocks accepted a click")
	}
}
func TestBasicsStepsObjectsAndListNodeFilter(t *testing.T) {
	spec := basicsTestSpec(t, `{"items":[{"type":"steps","current":1,"steps":[{"title":"Start","desc":"Started"},{"title":"Now","desc":"Working"},"Legacy"]},{"type":"list","filter":"query","items":["alpha",{"title":"beta","desc":"detail"},{"type":"text","content":"alpha nested"}]}]}`)
	state := NewState()
	state.set("query", "alpha")
	tt := ui.NewTester(basicsTestView(spec, Options{State: state}), 400, 400)
	for _, name := range []string{"Start", "Started", "Now", "Working", "Legacy", "alpha", "alpha nested"} {
		basicsRect(t, tt, name)
	}
	if _, ok := tt.Find("beta"); ok {
		t.Fatal("list filter ignored bound state")
	}
	if _, ok := tt.Find("detail"); ok {
		t.Fatal("filtered description still rendered")
	}
}
func TestBasicsAvatarLoadsAndCropsSource(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 40, 20))
	for y := 0; y < 20; y++ {
		for x := 0; x < 40; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 245, G: 20, B: 10, A: 255})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	source := "data:image/png;base64," + base64.StdEncoding.EncodeToString(b.Bytes())
	spec := basicsTestSpec(t, `{"items":[{"type":"avatar","name":"Ada","src":"avatar://ada","color":"#123456"}]}`)
	tt := ui.NewTester(basicsTestView(spec, Options{MediaURL: func(s string) string {
		if s != "avatar://ada" {
			t.Fatalf("unexpected source %q", s)
		}
		return source
	}}), 80, 80)
	r := basicsRect(t, tt, "Ada")
	pixel := tt.Image().RGBAAt(int(r.X+r.W/2), int(r.Y+r.H/2))
	if pixel.R < 200 || pixel.G > 60 {
		t.Fatalf("avatar did not decode/load its real source: %v", pixel)
	}
	if slices.Contains(tt.Texts(), "A") {
		t.Fatal("initial rendered over a loaded source")
	}
}
func TestBasicsHeroStatSparkTimelineAndArrow(t *testing.T) {
	spec := basicsTestSpec(t, `{"items":[{"type":"hero","label":"official label","title":"Hero","subtitle":"Sub","value":"42","delta":"+8","tone":"success","spark":[1,4,2,6]},{"type":"stat","label":"Stat","value":"9","spark":[5,1,4]},{"type":"timeline","items":[{"title":"Event","time":"12:00","desc":"Event description"},{"title":"Next event"}]},{"type":"arrow","dir":"right","length":72,"label":"Continue"}]}`)
	tt := ui.NewTesterWith(basicsTestView(spec, Options{}), 450, 600, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	label, value := basicsRect(t, tt, "official label"), basicsRect(t, tt, "42")
	if label.Y >= value.Y {
		t.Fatal("hero label is not its eyebrow")
	}
	for _, name := range []string{"Hero", "Sub", "+8", "Stat", "Event", "12:00", "Event description", "Next event", "Continue"} {
		basicsRect(t, tt, name)
	}
	if slices.Contains(tt.Texts(), "↓") {
		t.Fatal("arrow still uses a text glyph")
	}
	// Both spark data series must produce actual changing ink, not text labels.
	plain := spec
	data, _ := json.Marshal(spec)
	_ = json.Unmarshal(data, &plain)
	delete(plain.Items[0].Fields, "spark")
	delete(plain.Items[1].Fields, "spark")
	if bytes.Equal(tt.Image().Pix, ui.NewTesterWith(basicsTestView(plain, Options{}), 450, 600, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}}).Image().Pix) {
		t.Fatal("spark values did not change rendered pixels")
	}
}
func TestBasicsLegacyDemoStillRenders(t *testing.T) {
	tt := ui.NewTester(basicsTestView(DemoSpec(), Options{State: NewState()}), 620, 1200)
	if len(tt.Texts()) < 20 {
		t.Fatalf("legacy demo lost content: %v", tt.Texts())
	}
}
func TestBasicsPreview(t *testing.T) {
	out := os.Getenv("GENUI_BASICS_PREVIEW")
	if out == "" {
		t.Skip("set GENUI_BASICS_PREVIEW for native preview")
	}
	spec := basicsTestSpec(t, `{"title":"Native basic components","items":[{"type":"grid","cols":3,"items":[{"type":"progress","variant":"ring","value":75,"label":"True ring","valueLabel":"3 of 4 complete"},{"type":"icon","name":"Nodes","size":32,"tile":true,"label":"Nodes"},{"type":"stat","label":"Requests","value":"749","delta":"+18%","spark":[2,4,1,7,6,9]}]},{"type":"hero","label":"System status","title":"Vector geometry and native layout","subtitle":"A real ring, grid spans, record cells, and trend lines","value":"99.96%","tone":"success","spark":[1,3,2,6,5,8]},{"type":"blocks","title":"Bit fields","columns":8,"rows":[{"label":"value","variant":"plain","cells":[{"text":"1","sub":"SF","tone":"danger"},"0","1",null,"0","1","0","0"]},{"label":"mask","variant":"outline","cells":["A","B","C","D","E","F","G","H"]}]},{"type":"steps","current":1,"steps":[{"title":"Parse","desc":"Record objects preserved"},{"title":"Render","desc":"Native geometry and pictures"},{"title":"Verify","desc":"Behavior and pixels"}]},{"type":"timeline","items":[{"title":"Catalogue embedded","time":"749 SVG icons","desc":"OpenAI MIT licence included"},{"title":"Protocol fields checked","desc":"Legacy demo remains compatible"}]}]}`)
	preview := ui.NewTesterWith(basicsTestView(spec, Options{State: NewState()}), 700, 850, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	preview.SetScale(1.5)
	img := preview.Image()
	if err := os.MkdirAll(filepath.Dir(out), 0755); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := png.Encode(file, img); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(out, ".png") {
		t.Fatal("preview needs PNG output")
	}
}
