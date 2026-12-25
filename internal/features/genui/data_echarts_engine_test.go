package genui

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func dataEchartsTestTheme() map[string]any {
	return map[string]any{"accent": "#4f8ef7", "labelPrimary": "#222222", "labelSecondary": "#555555", "labelTertiary": "#666666", "border": "#d6dbe4", "bgLayer1": "#ffffff", "fontData": 12, "fontMeta": 12.5, "fontDisplay": 28}
}
func dataEchartsTestFrame(t *testing.T, e *dataEchartsRuntime, id uint64, node Node, w, h int, commands ...dataEchartsCommand) dataEchartsFrame {
	t.Helper()
	raw, err := json.Marshal(node)
	if err != nil {
		t.Fatal(err)
	}
	theme := dataEchartsTestTheme()
	frame := e.execute(dataEchartsRequest{ID: id, Key: dataEchartsKey(raw, theme), Node: raw, Theme: theme, Width: w, Height: h, Commands: commands})
	if frame.Err != nil {
		t.Fatal(frame.Err)
	}
	if frame.Image == nil || !strings.Contains(frame.SVG, "<svg") {
		t.Fatal("official engine produced no SVG")
	}
	if unsupported := frame.Image.Unsupported(); len(unsupported) > 0 {
		t.Fatalf("unsupported SVG: %v", unsupported)
	}
	return frame
}
func dataEchartsTestRaster(frame dataEchartsFrame) *ui.Tester {
	return ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Size(float32(frame.Width), float32(frame.Height)).Background(ui.Hex("#fff")).Children(func() { ui.Image(c, frame.Image).Size(float32(frame.Width), float32(frame.Height)) })
	}, frame.Width, frame.Height)
}
func TestDataEchartsOfficialFullOptionsActionsAndResize(t *testing.T) {
	engine, err := newDataEchartsRuntime()
	if err != nil {
		t.Fatal(err)
	}
	candle := dataTestNode(t, `{"type":"echart","option":{"animation":false,"grid":{"left":60,"right":50,"top":60,"bottom":90},"legend":{"data":["Market"]},"xAxis":{"type":"category","data":["1","2","3","4","5","6","7","8"]},"yAxis":{"scale":true},"dataZoom":[{"id":"zoom","type":"slider","start":0,"end":100,"bottom":12},{"type":"inside"}],"series":[{"name":"Market","type":"candlestick","data":[[91,94,89,97],[94,90,88,96],[90,103,87,106],[103,109,101,114],[109,102,99,112],[102,97,95,104],[97,105,94,109],[105,111,102,114]],"markLine":{"data":[{"type":"average","valueDim":"close"}]}}]}}`)
	before := dataEchartsTestFrame(t, engine, 1, candle, 760, 420)
	after := dataEchartsTestFrame(t, engine, 1, candle, 760, 420, dataEchartsCommand{Action: map[string]any{"type": "dataZoom", "dataZoomId": "zoom", "start": 25, "end": 70}})
	zoom := dataArray(after.State["dataZoom"])
	if len(zoom) == 0 || dataN(dataObject(zoom[0])["start"], -1) != 25 {
		t.Fatalf("dataZoom action lost state: %+v", after.State)
	}
	if len(after.Events) == 0 || dataString(after.Events[0]["type"]) != "datazoom" {
		t.Fatalf("no real action event: %v", after.Events)
	}
	b, a := dataEchartsTestRaster(before), dataEchartsTestRaster(after)
	if pixels := dataTestImageDiff(b.Image(), a.Image()); pixels < 1000 {
		t.Fatalf("zoom did not redraw real chart pixels: %d", pixels)
	}
	dataTestShot(t, "official-candlestick-before", b.Image())
	dataTestShot(t, "official-candlestick-after", a.Image())
	resized := dataEchartsTestFrame(t, engine, 1, candle, 430, 360)
	if resized.Width != 430 || resized.Height != 360 || dataN(dataObject(dataArray(resized.State["dataZoom"])[0])["start"], -1) != 25 {
		t.Fatalf("resize lost dimensions/state: %+v", resized)
	}
	dataTestShot(t, "official-candlestick-430", dataEchartsTestRaster(resized).Image())
	sankey := dataTestNode(t, `{"type":"echart","option":{"series":[{"type":"sankey","left":30,"right":95,"top":30,"bottom":30,"emphasis":{"focus":"adjacency"},"blur":{"itemStyle":{"opacity":0.15},"lineStyle":{"opacity":0.05}},"lineStyle":{"color":"gradient","curveness":0.5},"data":[{"name":"Solar"},{"name":"Wind"},{"name":"Grid"},{"name":"Homes"},{"name":"Industry"}],"links":[{"source":"Solar","target":"Grid","value":40},{"source":"Wind","target":"Grid","value":30},{"source":"Grid","target":"Homes","value":30},{"source":"Grid","target":"Industry","value":40}]}]}}`)
	normal := dataEchartsTestFrame(t, engine, 2, sankey, 760, 420)
	high := dataEchartsTestFrame(t, engine, 2, sankey, 760, 420, dataEchartsCommand{Action: map[string]any{"type": "highlight", "seriesIndex": 0, "name": "Solar"}})
	if pixels := dataTestImageDiff(dataEchartsTestRaster(normal).Image(), dataEchartsTestRaster(high).Image()); pixels < 1000 {
		t.Fatalf("highlight did not advance native SVG state: %d", pixels)
	}
	hit := dataEchartsTestFrame(t, engine, 2, sankey, 760, 420, dataEchartsCommand{Type: "mousemove", X: 40, Y: 100, Button: -1}, dataEchartsCommand{Type: "mousedown", X: 40, Y: 100}, dataEchartsCommand{Type: "mouseup", X: 40, Y: 100}, dataEchartsCommand{Type: "click", X: 40, Y: 100})
	click := false
	for _, event := range hit.Events {
		if event["type"] == "click" && event["name"] == "Solar" {
			click = true
		}
	}
	if !click {
		t.Fatalf("native pointer did not use actual ZRender hit testing: events=%v tip=%v", hit.Events, hit.Tip)
	}
	dataTestShot(t, "official-sankey-highlight", dataEchartsTestRaster(high).Image())
}
func TestDataEchartsOfficialPresets(t *testing.T) {
	engine, err := newDataEchartsRuntime()
	if err != nil {
		t.Fatal(err)
	}
	for index, preset := range []string{"bar", "line", "area", "pie", "scatter", "radar", "gauge", "funnel", "treemap", "sankey", "graph", "heatmap", "bigline", "wordCloud"} {
		t.Run(preset, func(t *testing.T) {
			node := dataTestNode(t, `{"type":"echart","data":[{"label":"Alpha","value":20},{"label":"Beta","value":40},{"label":"Gamma","value":30}],"links":[{"from":"Alpha","to":"Beta","value":2},{"from":"Beta","to":"Gamma","value":3}]}`)
			node.Fields["preset"] = preset
			frame := dataEchartsTestFrame(t, engine, uint64(index+100), node, 640, 360)
			if strings.Count(frame.SVG, "<path")+strings.Count(frame.SVG, "<text") < 3 {
				t.Fatalf("empty %s chart: %s", preset, frame.SVG)
			}
			dataTestShot(t, "official-preset-"+preset, dataEchartsTestRaster(frame).Image())
		})
	}
}
func TestDataEchartsOfficialWordcloudCompletesLayout(t *testing.T) {
	engine, err := newDataEchartsRuntime()
	if err != nil {
		t.Fatal(err)
	}
	words := make([]any, 45)
	for i := range words {
		words[i] = map[string]any{"name": fmt.Sprintf("Word%02d", i), "value": 1}
	}
	node := Node{Type: "echart", Fields: map[string]any{"option": map[string]any{"series": []any{map[string]any{"type": "wordCloud", "sizeRange": []any{12, 12}, "rotationRange": []any{0, 0}, "gridSize": 2, "data": words}}}}}
	frame := dataEchartsTestFrame(t, engine, 300, node, 900, 600)
	for i := range words {
		if !strings.Contains(frame.SVG, fmt.Sprintf(">Word%02d<", i)) {
			t.Fatalf("official deferred layout lost word %d of %d", i, len(words))
		}
	}
	dataTestShot(t, "official-wordcloud-complete", dataEchartsTestRaster(frame).Image())
}
func dataEchartsTestWait(t *testing.T, tt *ui.Tester, session *dataEchartsSession) dataEchartsFrame {
	t.Helper()
	deadline := time.NewTimer(time.Minute)
	defer deadline.Stop()
	for {
		tt.Frame()
		session.mu.Lock()
		frame, done, changed := session.frame, session.published == session.revision, session.changed
		session.mu.Unlock()
		if done && frame.Revision > 0 {
			if frame.Err != nil {
				t.Fatal(frame.Err)
			}
			tt.Frame()
			return frame
		}
		select {
		case <-changed:
		case <-deadline.C:
			t.Fatal("native ECharts worker did not publish a frame")
		}
	}
}
func dataEchartsTestUI(t *testing.T, node Node, opts Options, w, h int) (*ui.Tester, *dataEchartsSession) {
	t.Helper()
	var session *dataEchartsSession
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).FillWidth().Background(ui.Hex("#fff")).Children(func() {
			root := dataEchart(c, node, opts)
			session = ui.Local(root, "official-echarts", func() dataEchartsViewState { panic("missing live chart state") }).session
		})
	}, w, h)
	t.Cleanup(func() { _ = session.Close() })
	dataEchartsTestWait(t, tt, session)
	return tt, session
}
func TestDataEchartsNativeLegendHoverAndExplicitAction(t *testing.T) {
	legend := dataTestNode(t, `{"type":"echart","height":320,"option":{"legend":{"left":20,"top":4,"data":["One","Two"]},"grid":{"left":60,"right":30,"top":50,"bottom":50},"xAxis":{"type":"category","data":["A","B"]},"yAxis":{"type":"value"},"series":[{"name":"One","type":"bar","data":[20,30]},{"name":"Two","type":"bar","data":[40,50]}]}}`)
	var implicit []Action
	tt, session := dataEchartsTestUI(t, legend, Options{State: NewState(), OnAction: func(a Action) { implicit = append(implicit, a) }}, 640, 500)
	before := dataTestClone(tt.Image())
	area, _ := tt.Find("ECharts 原生图表")
	tt.ClickAt(area.X+35, area.Y+16)
	frame := dataEchartsTestWait(t, tt, session)
	legends := dataArray(frame.State["legend"])
	if len(legends) == 0 || dataObject(dataObject(legends[0])["selected"])["One"] != false {
		t.Fatalf("native legend click did not change official selection: %v", frame.State)
	}
	if pixels := dataTestImageDiff(before, tt.Image()); pixels < 1000 {
		t.Fatalf("legend selection did not redraw actual bars: %d", pixels)
	}
	if len(implicit) != 0 {
		t.Fatalf("unauthored chart action dispatched: %+v", implicit)
	}
	dataTestShot(t, "official-native-legend", tt.Image())

	sankey := dataTestNode(t, `{"type":"echart","height":420,"action":"choose-energy","option":{"series":[{"type":"sankey","left":30,"right":95,"top":30,"bottom":30,"emphasis":{"focus":"adjacency"},"data":[{"name":"Solar"},{"name":"Wind"},{"name":"Grid"},{"name":"Homes"},{"name":"Industry"}],"links":[{"source":"Solar","target":"Grid","value":40},{"source":"Wind","target":"Grid","value":30},{"source":"Grid","target":"Homes","value":30},{"source":"Grid","target":"Industry","value":40}]}]}}`)
	var actions []Action
	st, ss := dataEchartsTestUI(t, sankey, Options{State: NewState(), OnAction: func(a Action) { actions = append(actions, a) }}, 760, 600)
	hit, _ := st.Find("ECharts 原生图表")
	st.Move(hit.X+40, hit.Y+100)
	hover := dataEchartsTestWait(t, st, ss)
	if hover.Tip["name"] != "Solar" || !strings.Contains(strings.Join(st.Texts(), " "), "Solar") {
		t.Fatalf("native hover lost genuine ECharts data tooltip: %v text=%v", hover.Tip, st.Texts())
	}
	if len(actions) != 0 {
		t.Fatalf("hover dispatched a conversation action: %+v", actions)
	}
	st.ClickAt(hit.X+40, hit.Y+100)
	dataEchartsTestWait(t, st, ss)
	found := false
	for _, action := range actions {
		value := dataObject(action.Value)
		if action.Kind == "chart" && action.ID == "choose-energy" && value["type"] == "click" && value["name"] == "Solar" {
			found = true
		}
	}
	if !found {
		t.Fatalf("explicit action lost official hit-tested event: %+v", actions)
	}
	dataTestShot(t, "official-native-hover-click", st.Image())
}
func TestDataEchartsLegendDoesNotFirePointActions(t *testing.T) {
	node := dataTestNode(t, `{"type":"echart","action":"inspect","height":320,"option":{"legend":{"left":20,"top":4,"data":["One","Two"]},"grid":{"left":60,"right":30,"top":50,"bottom":50},"xAxis":{"type":"category","data":["A","B"]},"yAxis":{"type":"value","max":50},"series":[{"name":"One","type":"bar","selectedMode":"multiple","data":[20,30]},{"name":"Two","type":"bar","data":[40,50]}]}}`)
	var events []map[string]any
	tt, session := dataEchartsTestUI(t, node, Options{State: NewState(), OnAction: func(a Action) {
		events = append(events, dataObject(a.Value))
	}}, 640, 500)
	area, ok := tt.Find("ECharts 原生图表")
	if !ok {
		t.Fatal("missing native chart")
	}
	for _, want := range []bool{false, true} {
		// A legend item's SSR index is not a data index, even after redraw.
		events = nil
		tt.Move(area.X+35, area.Y+16)
		hover := dataEchartsTestWait(t, tt, session)
		if hover.Tip != nil || len(events) != 0 {
			t.Errorf("legend hover leaked a point or action: tip=%v events=%v", hover.Tip, events)
		}
		events = nil
		tt.ClickAt(area.X+35, area.Y+16)
		frame := dataEchartsTestWait(t, tt, session)
		if frame.Tip != nil || len(events) != 1 || events[0]["type"] != "legendselectchanged" || dataObject(events[0]["selected"])["One"] != want {
			t.Errorf("legend toggle should only change visibility to %t: tip=%v events=%v", want, frame.Tip, events)
		}
		tt.Move(area.X+2, area.Y+2)
		dataEchartsTestWait(t, tt, session)
	}
	events = nil
	tt.Move(area.X+136, area.Y+230)
	point := dataEchartsTestWait(t, tt, session)
	if dataEchartsTip(point.Tip) != "One · A · 20" || len(events) != 0 {
		t.Fatalf("real point hover: tip=%v events=%v", point.Tip, events)
	}
	tt.ClickAt(area.X+136, area.Y+230)
	dataEchartsTestWait(t, tt, session)
	for _, event := range events {
		if event["type"] == "click" && dataEchartsTip(event) == "One · A · 20" {
			return
		}
	}
	t.Fatalf("missing genuine data-point action: %v", events)
}

func TestDataEchartsCanonicalCatalogNativeRangeAndDrag(t *testing.T) {
	// The exact catalog example that previously produced empty 0..1 axes.
	node := dataTestNode(t, `{"type":"echart","title":"每日完成量 · 拖动底部范围缩放","height":320,"option":{"animation":false,"color":["#4f7ee8","#d18a28"],"tooltip":{"trigger":"axis","renderMode":"richText"},"legend":{"data":["完成","目标"],"top":0},"grid":{"left":44,"right":20,"top":40,"bottom":68,"containLabel":true},"xAxis":{"type":"category","boundaryGap":false,"data":["周一","周二","周三","周四","周五","周六","周日"]},"yAxis":{"type":"value","min":0,"name":"任务数"},"dataZoom":[{"type":"inside","start":0,"end":100},{"type":"slider","bottom":4,"height":24,"start":0,"end":100}],"series":[{"name":"完成","type":"line","smooth":false,"showSymbol":true,"data":[12,18,15,24,21,28,32]},{"name":"目标","type":"line","lineStyle":{"type":"dashed"},"data":[16,16,18,20,24,26,30]}]}}`)
	var session *dataEchartsSession
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).FillWidth().Background(ui.Hex("#fff")).Children(func() {
			root := dataEchartsNative(c, node, Options{State: NewState()})
			session = ui.Local(root, "official-echarts", func() dataEchartsViewState { panic("missing live chart state") }).session
		})
	}, 660, 600)
	defer session.Close()
	frame := dataEchartsTestWait(t, tt, session)
	extents := dataArray(frame.State["yExtents"])
	if len(extents) == 0 || len(dataArray(extents[0])) != 2 || dataN(dataArray(extents[0])[0], -1) != 0 || dataN(dataArray(extents[0])[1], 0) != 35 {
		t.Fatalf("catalog line axis lost actual data range: %v", frame.State)
	}
	before := dataTestClone(tt.Image())
	dataTestShot(t, "official-catalog-before", before)
	area, ok := tt.Find("ECharts 原生图表")
	if !ok {
		t.Fatal("native chart missing")
	}
	// This is the real SVG range handle, hit-tested by the retained ZRender scene.
	t.Logf("native chart area=%+v frame=%dx%d", area, frame.Width, frame.Height)
	tt.Press(area.X+68, area.Y+area.H-10)
	dataEchartsTestWait(t, tt, session)
	tt.Move(area.X+220, area.Y+area.H-10)
	dataEchartsTestWait(t, tt, session)
	tt.Release(area.X+220, area.Y+area.H-10)
	after := dataEchartsTestWait(t, tt, session)
	changed := false
	for _, zoom := range dataArray(after.State["dataZoom"]) {
		if dataN(dataObject(zoom)["start"], 0) > 0 {
			changed = true
		}
	}
	if !changed {
		t.Fatalf("real range drag did not update ECharts state: %v events=%v", after.State, after.Events)
	}
	if pixels := dataTestImageDiff(before, tt.Image()); pixels < 500 {
		t.Fatalf("range drag state changed without native redraw: %d", pixels)
	}
	dataTestShot(t, "official-catalog-after-drag", tt.Image())
}
