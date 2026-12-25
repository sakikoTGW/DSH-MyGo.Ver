package genui

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// Exercise the real native input widget and the genuine Apache ECharts worker.
// Only the root is spelled out to retrieve its session for completion; input
// dispatch, shared computation, node dispatch, JS option conversion, ECharts
// rendering and native SVG painting are the same production implementations.
func TestComputedNativeEChartsInputChangesOfficialPixels(t *testing.T) {
	spec := computedTestSpec(t, `{"computed":[{"id":"total","expr":"price*3"}],"items":[{"type":"input","id":"price","label":"Chart price","inputType":"number","value":"12"},{"type":"echart","height":320,"option":{"animation":false,"grid":{"left":50,"right":20,"top":30,"bottom":40},"xAxis":{"type":"category","data":["Total"]},"yAxis":{"type":"value","max":100},"series":[{"type":"bar","label":{"show":true},"data":[{"$computed":"total"}]}]}}]}`)
	state := NewState()
	opts := Options{State: state}
	var session *dataEchartsSession
	tt := ui.NewTester(func(c *ui.Context) {
		resolved := ResolveComputedState(spec, state)
		controlsPrepare(resolved.Items, opts)
		ui.Column(c).FillWidth().Gap(16).Background(ui.Hex("#fff")).Children(func() {
			for _, node := range resolved.Items {
				root := nodeView(c, node, opts)
				if node.Type == "echart" {
					session = ui.Local(root, "official-echarts", func() dataEchartsViewState { panic("production ECharts state missing") }).session
				}
			}
		})
	}, 700, 550)
	t.Cleanup(func() { _ = session.Close() })
	initial := dataEchartsTestWait(t, tt, session)
	if !strings.Contains(initial.SVG, ">36<") {
		t.Fatalf("initial computed data did not reach official SVG: %s", initial.SVG)
	}
	before := dataTestClone(tt.Image())
	computedTestScreenshot(t, tt, "computed-native-echarts-initial")
	computedTestClick(t, tt, "Chart price")
	tt.Key(ui.Ctrl, ui.KeyA)
	tt.Type("20")
	updated := dataEchartsTestWait(t, tt, session)
	if !strings.Contains(updated.SVG, ">60<") || strings.Contains(updated.SVG, ">36<") {
		t.Fatalf("input did not reach official ECharts option and SVG: %s", updated.SVG)
	}
	if pixels := dataTestImageDiff(before, tt.Image()); pixels < 2000 {
		t.Fatalf("computed data changed no real native chart pixels: %d", pixels)
	}
	computedTestScreenshot(t, tt, "computed-native-echarts-updated")
}
