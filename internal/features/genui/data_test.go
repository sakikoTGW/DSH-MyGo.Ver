package genui

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func dataTestNode(t *testing.T, raw string) Node {
	t.Helper()
	var n Node
	if err := json.Unmarshal([]byte(raw), &n); err != nil {
		t.Fatal(err)
	}
	return n
}
func dataTestView(node Node, opts Options) func(*ui.Context) {
	return func(c *ui.Context) {
		ui.Column(c).FillWidth().Padding(12).Background(c.Theme().Background).Children(func() { dataView(c, node, opts) })
	}
}
func dataTestShot(t *testing.T, name string, img image.Image) {
	t.Helper()
	dir := os.Getenv("GENUI_DATA_PREVIEW")
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name+".png")
	f, e := os.Create(path)
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	if e = png.Encode(f, img); e != nil {
		t.Fatal(e)
	}
	t.Log("native screenshot:", path)
}
func dataTestImageDiff(a, b *image.RGBA) int {
	count := 0
	for y := a.Bounds().Min.Y; y < a.Bounds().Max.Y && y < b.Bounds().Max.Y; y++ {
		for x := a.Bounds().Min.X; x < a.Bounds().Max.X && x < b.Bounds().Max.X; x++ {
			if a.RGBAAt(x, y) != b.RGBAAt(x, y) {
				count++
			}
		}
	}
	return count
}
func dataTestClone(img *image.RGBA) *image.RGBA {
	copy := image.NewRGBA(img.Bounds())
	copy.Pix = append(copy.Pix[:0], img.Pix...)
	return copy
}
func dataTestClick(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
}

func TestDataTableNativeSortFilterPageSelectExport(t *testing.T) {
	rows := []any{}
	for i := 0; i < 12; i++ {
		rows = append(rows, []any{fmt.Sprintf("item%02d", i), float64(12 - i)})
	}
	rows[0] = []any{"quoted, \"row\"", 12.0}
	node := Node{Type: "table", Fields: map[string]any{"columns": []any{"Name", "Value"}, "rows": rows, "export": true, "total": true}}
	tt := ui.NewTester(dataTestView(node, Options{State: NewState()}), 700, 780)
	if tt.HasText("item10") {
		t.Fatal("page 2 row visible before next page")
	}
	dataTestClick(t, tt, "下一页")
	if !tt.HasText("item10") {
		t.Fatal("pagination did not expose actual second-page data")
	}
	dataTestClick(t, tt, "上一页")
	dataTestClick(t, tt, "排序 Value")
	if !tt.HasText("item11") || tt.HasText("quoted, \"row\"") {
		t.Fatalf("ascending numeric sort did not reorder actual page: %v", tt.Texts())
	}
	dataTestClick(t, tt, "选择第 12 行")
	if !tt.HasText("已选 1") {
		t.Fatalf("row selection not visible: %v", tt.Texts())
	}
	dataTestClick(t, tt, "表格选项")
	dataTestShot(t, "table-export-menu", tt.Image())
	dataTestClick(t, tt, "复制 CSV")
	records, e := csv.NewReader(strings.NewReader(tt.Clipboard())).ReadAll()
	if e != nil || len(records) != 12 || records[0][0] != "quoted, \"row\"" {
		t.Fatalf("CSV lost rows or quoting: %q, %v", tt.Clipboard(), e)
	}
	dataTestOpenTableSearch(t, tt)
	tt.Type("item04")
	if !tt.HasText("item04") || tt.HasText("item11") {
		t.Fatalf("filter did not change visible rows: %v", tt.Texts())
	}
	if !tt.HasText("合计") {
		t.Fatal("filtered totals missing")
	}
	dataTestShot(t, "table-filtered", tt.Image())
}
func TestDataTableBindingGroupingAndIdentity(t *testing.T) {
	node := dataTestNode(t, `{"type":"table","columns":["Name","Value"],"types":["group","num"],"filterColumn":0,"rows":[["Group A",""],["B","20"],["A","3"],["Group B",""],["C","10"]]}`)
	got := dataTableRows(node, "", 1, 1, nil)
	if len(got) != 5 || dataString(got[0].cells[0]) != "Group A" || got[1].index != 2 || got[2].index != 1 || got[3].index != 3 {
		t.Fatalf("sort scrambled group boundaries or identity: %+v", got)
	}
	got = dataTableRows(node, "C", 1, -1, nil)
	// The official renderer filters each original row before forming groups.
	if len(got) != 1 || got[0].index != 4 || got[0].group {
		t.Fatalf("filter retained an unmatched group row: %+v", got)
	}
	state := NewState()
	state.set("search", "A")
	state.set("order", "Value")
	node.Fields["filter"] = "search"
	node.Fields["sortField"] = "order"
	tt := ui.NewTester(dataTestView(node, Options{State: state}), 600, 600)
	if !tt.HasText("A") || tt.HasText("C") {
		t.Fatalf("bound filter was ignored: %v", tt.Texts())
	}
}
func TestDataExpressionProtocolAndSafety(t *testing.T) {
	cases := []struct {
		expr    string
		x, want float64
	}{{"a*sin(x)+pow(2,3)", math.Pi / 2, 10}, {"-2^2", 0, -4}, {"2^3^2", 0, 512}, {"log(100)+ln(e)+cbrt(27)", 0, 6}, {"max(2, min(9,4))+round(2.5)", 0, 7}, {"sqrt(abs(-9))+floor(2.8)+ceil(1.1)", 0, 7}, {"tau/pi + 7%4", 0, 5}, {"x^2", 3, 9}}
	for _, tc := range cases {
		got, e := dataEval(tc.expr, tc.x, map[string]float64{"a": 2})
		if e != nil || math.Abs(got-tc.want) > 1e-9 {
			t.Errorf("%s: got %g,%v want %g", tc.expr, got, e, tc.want)
		}
	}
	for _, expr := range []string{"os.Exit(0)", "Math.sin(x)", "constructor(1)", "foo+x", "pow(1)", strings.Repeat("(", 40) + "x" + strings.Repeat(")", 40), strings.Repeat("x", 513)} {
		if _, e := dataCompile(expr, nil); e == nil {
			t.Errorf("unsafe or invalid expression accepted: %s", expr)
		}
	}
}
func TestDataPlotNativeSliderAndAnimation(t *testing.T) {
	node := dataTestNode(t, `{"type":"plot","title":"Live function","xMin":0,"xMax":4,"yMin":0,"yMax":16,"series":[{"expr":"a*x","params":[{"name":"a","value":1,"min":0,"max":4,"step":0.5}]}]}`)
	tt := ui.NewTester(dataTestView(node, Options{State: NewState()}), 660, 560)
	before := dataTestClone(tt.Image())
	if !tt.HasText("a = 1") {
		t.Fatal("plot parameter missing")
	}
	r, ok := tt.Find("参数 a")
	if !ok {
		t.Fatal("native slider missing")
	}
	tt.ClickAt(r.X+r.W*.8, r.Y+r.H/2)
	if tt.HasText("a = 1") {
		t.Fatal("slider did not change parameter")
	}
	if dataTestImageDiff(before, tt.Image()) < 80 {
		t.Fatal("parameter value changed without redrawing curve")
	}
	dataTestShot(t, "plot-adjusted", tt.Image())
	animated := dataTestNode(t, `{"type":"plot","xMin":0,"xMax":2,"yMin":0,"yMax":6,"series":[{"expr":"a*x","params":[{"name":"a","value":1,"min":0,"max":3,"animateTo":3,"durationMs":1000}]}]}`)
	at := ui.NewTester(dataTestView(animated, Options{}), 600, 500)
	at.Advance(500 * time.Millisecond)
	if !at.HasText("a = 1") {
		t.Fatalf("official plot must begin paused: %v", at.Texts())
	}
	dataTestClick(t, at, "播放动画")
	at.Advance(500 * time.Millisecond)
	at.Frame()
	if !at.HasText("a = 2.75") {
		t.Fatalf("native easeOutCubic animation failed: %v", at.Texts())
	}
}
func TestDataChartNativeMarksAndLegend(t *testing.T) {
	node := dataTestNode(t, `{"type":"chart","kind":"bars","series":[{"label":"East","data":[{"label":"A","value":4},{"label":"B","value":-2}]},{"label":"West","data":[{"label":"A","value":2},{"label":"B","value":7}]}],"stacked":true}`)
	tt := ui.NewTester(dataTestView(node, Options{}), 640, 500)
	before := dataTestClone(tt.Image())
	if !tt.HasText("West / B: 7") {
		t.Fatal("real data labels absent")
	}
	dataTestClick(t, tt, "● West")
	if tt.HasText("West / B: 7") {
		t.Fatal("legend click did not hide series data")
	}
	if dataTestImageDiff(before, tt.Image()) < 200 {
		t.Fatal("legend click did not change native marks")
	}
	dataTestShot(t, "chart-stacked", before)
}
func TestDataMapNativeCoordinatesSelectionZoomPan(t *testing.T) {
	node := dataTestNode(t, `{"type":"map","id":"site","center":[121.4737,31.2304],"zoom":9,"locations":[{"id":"sh","label":"Shanghai","coordinates":[121.4737,31.2304]},{"id":"sz","label":"Suzhou","coordinates":[120.5853,31.2989]}],"routes":[{"id":"r","label":"Route","coordinates":[[121.4737,31.2304],[120.5853,31.2989]]}]}`)
	state := NewState()
	events := []Action{}
	tt := ui.NewTester(dataTestView(node, Options{State: state, OnAction: func(a Action) { events = append(events, a) }}), 700, 700)
	area, ok := tt.Find("地图画布")
	if !ok {
		t.Fatal("map native canvas missing")
	}
	tt.ClickAt(area.X+area.W/2, area.Y+area.H/2)
	if state.value("site", "") != "sh" || len(events) == 0 || events[0].Value != "sh" {
		t.Fatalf("map picked label or wrong coordinate: state %v events %+v", state.values, events)
	}
	before := dataTestClone(tt.Image())
	dataTestClick(t, tt, "放大")
	zoomed := dataTestClone(tt.Image())
	dataTestClick(t, tt, "地图选项")
	if !tt.HasText("缩放 10.00") {
		t.Fatalf("zoom did not change camera: %v", tt.Texts())
	}
	if dataTestImageDiff(before, zoomed) < 200 {
		t.Fatal("zoom did not move coordinate marks/grid")
	}
	dataTestShot(t, "map-camera-information", tt.Image())
	tt.Key(0, ui.KeyEscape)
	if tt.HasText("地图信息") {
		t.Fatal("Escape did not close map information before panning")
	}
	tt.Press(area.X+area.W/2, area.Y+area.H/2)
	tt.Move(area.X+area.W/2+60, area.Y+area.H/2+20)
	tt.Release(area.X+area.W/2+60, area.Y+area.H/2+20)
	dataTestClick(t, tt, "地图选项")
	if !tt.HasText("中心 ") {
		t.Fatalf("panned camera information missing: %v", tt.Texts())
	}
	if tt.HasText("中心 121.47370, 31.23040") {
		t.Fatal("drag did not pan geographic center")
	}
	tt.Key(0, ui.KeyEscape)
	dataTestClick(t, tt, "选择地点 Suzhou")
	if state.value("site", "") != "sz" {
		t.Fatal("map location list did not store stable id")
	}
	dataTestClick(t, tt, "地图选项")
	dataTestClick(t, tt, "清除地点")
	if state.value("site", "x") != "" {
		t.Fatal("clear did not clear submission value")
	}
	if len(events) != 3 || events[1].Value != "sz" || events[2].Value != "" {
		t.Fatalf("location selection or menu clear lost genuine change actions: %+v", events)
	}
	if tt.HasText("地图信息") {
		t.Fatal("clear did not dismiss the map options panel")
	}
	dataTestShot(t, "map-interactive", tt.Image())
}
func TestDataMapProjectionRoundTripAndZoomAnchor(t *testing.T) {
	for _, coord := range [][2]float64{{0, 0}, {121.4737, 31.2304}, {-74.006, 40.7128}, {179.9, -35}} {
		x, y := dataMercator(coord[0], coord[1])
		lon, lat := dataUnproject(x, y)
		if math.Abs(lon-coord[0])+math.Abs(lat-coord[1]) > 1e-7 {
			t.Fatalf("projection changed coordinate %v -> %g,%g", coord, lon, lat)
		}
	}
	st := dataMapState{cx: .6, cy: .4, zoom: 3, width: 600, height: 320}
	x, y := dataMapWorld(&st, 50, 20)
	dataMapZoom(&st, 2, x, y)
	xx, yy := dataMapWorld(&st, 50, 20)
	if abs32(xx-x)+abs32(yy-y) > .001 {
		t.Fatal("zoom changed geographic anchor")
	}
}
func TestDataEchartAllPresetsAndOptionData(t *testing.T) {
	presets := []string{"bar", "line", "area", "pie", "scatter", "radar", "gauge", "funnel", "treemap", "sankey", "graph", "heatmap", "bigline", "wordCloud"}
	for _, preset := range presets {
		t.Run(preset, func(t *testing.T) {
			node := dataTestNode(t, `{"type":"echart","title":"Native EChart","data":[{"label":"A","value":20},{"label":"B","value":40},{"label":"C","value":30}],"links":[{"from":"A","to":"B","value":2},{"from":"B","to":"C","value":3}]}`)
			node.Fields["preset"] = preset
			tt, session := dataEchartsTestUI(t, node, Options{}, 640, 520)
			frame, _, _ := session.peek()
			if !strings.Contains(frame.SVG, ">A<") {
				t.Fatalf("official preset lost real data labels: %s", frame.SVG)
			}
			dataTestShot(t, "echart-"+preset, tt.Image())
		})
	}
}
func TestDataEchartVisibleNativeGeometry(t *testing.T) {
	node := dataTestNode(t, `{"type":"echart","data":[{"label":"A","value":20},{"label":"B","value":40},{"label":"C","value":30}]}`)
	node.Fields["preset"] = "bar"
	bar, _ := dataEchartsTestUI(t, node, Options{}, 640, 500)
	barImage := dataTestClone(bar.Image())
	for _, preset := range []string{"pie", "scatter", "radar", "gauge", "funnel", "treemap", "heatmap", "wordCloud"} {
		node.Fields["preset"] = preset
		tt, _ := dataEchartsTestUI(t, node, Options{}, 640, 500)
		if difference := dataTestImageDiff(barImage, tt.Image()); difference < 500 {
			t.Errorf("%s was not visibly its own native geometry (changed pixels %d)", preset, difference)
		}
	}
	node.Fields["preset"] = "pie"
	pie, _ := dataEchartsTestUI(t, node, Options{}, 640, 500)
	area, ok := pie.Find("ECharts 原生图表")
	if !ok {
		t.Fatal("pie plot not mounted")
	}
	pixel := pie.Image().RGBAAt(int(area.X+area.W/2+8), int(area.Y+area.H/2+8))
	if int(pixel.R)-int(pixel.G) > 25 || int(pixel.B)-int(pixel.R) > 25 {
		t.Fatal("pie preset donut hole filled; native ring geometry missing")
	}
}
func TestDataEchartFullOptionCoordinatesAndDataset(t *testing.T) {
	engine, err := newDataEchartsRuntime()
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name, raw string
		axes      int
		labels    []string
	}{
		{"log", `{"type":"echart","option":{"xAxis":{"type":"log","min":1},"yAxis":{"type":"value"},"series":[{"type":"scatter","data":[[1,2],[10,7],[100,3]]}]}}`, 1, []string{"100"}},
		{"polar", `{"type":"echart","option":{"polar":{},"radiusAxis":{},"angleAxis":{"type":"category","data":["A","B","C"]},"series":[{"type":"bar","coordinateSystem":"polar","data":[1,2,3]}]}}`, 0, []string{"A", "B", "C"}},
		{"multiple-axis", `{"type":"echart","option":{"xAxis":{"type":"category","data":["A","B"]},"yAxis":[{"type":"value","min":0,"max":40},{"type":"value","min":0,"max":100}],"series":[{"type":"bar","data":[10,20]},{"type":"line","yAxisIndex":1,"data":[60,80]}]}}`, 2, []string{"100"}},
		{"dataset", `{"type":"echart","option":{"dataset":{"source":[["Month","A","B"],["Jan",10,5],["Feb",20,8]]},"xAxis":{"type":"category"},"yAxis":{},"series":[{"type":"bar"},{"type":"line"}]}}`, 1, []string{"Jan", "Feb"}},
	}
	for index, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			frame := dataEchartsTestFrame(t, engine, uint64(400+index), dataTestNode(t, tc.raw), 640, 360)
			if len(dataArray(frame.State["yExtents"])) != tc.axes || strings.Count(frame.SVG, "<path") < 3 {
				t.Fatalf("official %s geometry missing: state=%v", tc.name, frame.State)
			}
			for _, label := range tc.labels {
				if !strings.Contains(frame.SVG, ">"+label+"<") {
					t.Fatalf("official %s lost label %s", tc.name, label)
				}
			}
			dataTestShot(t, "official-option-"+tc.name, dataEchartsTestRaster(frame).Image())
		})
	}
}
