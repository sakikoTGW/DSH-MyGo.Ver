package genui

import (
	"math"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestDataChartRepeatedLabelsRetainOccurrenceAndLocalOrder(t *testing.T) {
	node := dataTestNode(t, `{"type":"chart","kind":"line","series":[{"label":"East","data":[{"label":"A","value":1},{"label":"B","value":2},{"label":"A","value":3},{"label":"C","value":4}]},{"label":"West","data":[{"label":"A","value":10},{"label":"A","value":30},{"label":"D","value":50},{"label":"C","value":40}]}]}`)
	model := dataChartModel{series: dataSimpleSeries(node, "line", "")}
	dataAlign(&model)
	if len(model.categories) != 5 || model.categories[2] != "A" || model.categories[3] != "D" || model.categories[4] != "C" {
		t.Fatalf("duplicate occurrence or neighboring order lost: %v", model.categories)
	}
	if model.series[0].points[2].value != 3 || model.series[0].points[3].valid || model.series[1].points[1].valid || model.series[1].points[2].value != 30 {
		t.Fatalf("series alignment merged repeated observations or fabricated missing data: %+v", model.series)
	}
	tt := ui.NewTester(dataTestView(node, Options{}), 680, 620)
	if !tt.HasText("East / A: 3") || !tt.HasText("West / A: 30") || !tt.HasText("West / D: 50") {
		t.Fatalf("native chart lost duplicate observations: %v", tt.Texts())
	}
	before := dataTestClone(tt.Image())
	dataTestClick(t, tt, "● West")
	if tt.HasText("West / A: 30") || dataTestImageDiff(before, tt.Image()) < 100 {
		t.Fatal("aligned duplicate-series geometry did not respond to native legend click")
	}
	dataTestShot(t, "chart-repeated-categories", before)
}

func TestDataChartDonutUsesDataWhenSeriesConflicts(t *testing.T) {
	// charts.tsx DonutChart consumes chart.data; series belongs to bars/line.
	node := dataTestNode(t, `{"type":"chart","kind":"donut","filter":"needle","data":[{"label":"Actual small","value":1},{"label":"Actual large","value":3}],"series":[{"label":"Wrong series","data":[{"label":"Wrong datum","value":99}]}]}`)
	state := NewState()
	tt := ui.NewTester(dataTestView(node, Options{State: state}), 640, 560)
	if !tt.HasText("Actual small: 1 · 25%") || !tt.HasText("Actual large: 3 · 75%") || tt.HasText("Wrong datum") || tt.HasText("Wrong series") {
		t.Fatalf("donut consumed cartesian series instead of its data: %v", tt.Texts())
	}
	before := dataTestClone(tt.Image())
	state.set("needle", "large")
	tt.Frame()
	if tt.HasText("Actual small") || !tt.HasText("Actual large: 3 · 100%") || dataTestImageDiff(before, tt.Image()) < 100 {
		t.Fatalf("bound filter did not redraw the data-only donut: %v", tt.Texts())
	}
	area, ok := tt.Find("原生数据图")
	if !ok {
		t.Fatal("donut surface missing")
	}
	rad := min(area.W*.34, area.H*.43)
	tt.Move(area.X+area.W/2+rad*.85, area.Y+area.H/2)
	if !tt.HasText("Actual large: 3 (100%)") {
		t.Fatalf("filtered data-only ring did not retain native hit testing: %v", tt.Texts())
	}
	dataTestShot(t, "chart-donut-data-over-series", tt.Image())
}

func TestDataChartDonutFullArcHitAndPercentageLegend(t *testing.T) {
	node := dataTestNode(t, `{"type":"chart","kind":"donut","data":[{"label":"Small","value":1},{"label":"Large","value":3}]}`)
	tt := ui.NewTester(dataTestView(node, Options{}), 640, 560)
	if !tt.HasText("Small: 1 · 25%") || !tt.HasText("Large: 3 · 75%") {
		t.Fatalf("donut legend omitted value or composition: %v", tt.Texts())
	}
	area, ok := tt.Find("原生数据图")
	if !ok {
		t.Fatal("donut canvas missing")
	}
	rad := min(area.W*.34, area.H*.43)
	angle := -math.Pi/2 + .15
	x := area.X + area.W/2 + rad*.94*float32(math.Cos(angle))
	y := area.Y + area.H/2 + rad*.94*float32(math.Sin(angle))
	tt.Move(x, y)
	if !tt.HasText("Small: 1 (25%)") {
		t.Fatalf("visible arc edge is not hoverable: %v", tt.Texts())
	}
	dataTestShot(t, "chart-donut-arc-hover", tt.Image())
	tt.Move(area.X+area.W/2, area.Y+area.H/2)
	if tt.HasText("Small: 1 (25%)") || tt.HasText("Large: 3 (75%)") {
		t.Fatal("donut hole incorrectly picked a slice")
	}
}
