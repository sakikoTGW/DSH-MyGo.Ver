package genui

import (
	"math"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestDataMapRejectWholeInvalidRouteAndPolarData(t *testing.T) {
	node := dataTestNode(t, `{"type":"map","id":"place","selected":"polar","height":10,"locations":[{"id":"polar","label":"North Pole","coordinates":[10,89]},{"id":"string","label":"String coordinate","coordinates":["12",10]},{"id":"ok","label":"Usable","coordinates":[0,0]}],"routes":[{"id":"bad","label":"Invented shortcut","coordinates":[[0,0],[181,2],[1,1]]},{"id":"polar","label":"Polar shortcut","coordinates":[[0,0],[0,89],[1,1]]},{"id":"valid","label":"Valid route","coordinates":[[0,0],[1,1]]},{"id":"valid","label":"Duplicate route","coordinates":[[0,0],[1,1]]}]}`)
	locations, routes, invalid := dataMapLocations(node)
	if len(locations) != 1 || locations[0].id != "ok" || len(routes) != 1 || routes[0].id != "valid" || invalid != 5 {
		t.Fatalf("invalid data invented geography: locations=%v routes=%v invalid=%d", locations, routes, invalid)
	}
	state := NewState()
	state.set("place", "polar")
	tt := ui.NewTester(dataTestView(node, Options{State: state}), 660, 900)
	dataTestClick(t, tt, "地图选项")
	if tt.HasText("North Pole") || tt.HasText("Invented shortcut") || tt.HasText("Duplicate route") || !tt.HasText("Valid route") {
		t.Fatalf("invalid geography appeared in the native picker: %v", tt.Texts())
	}
	dataTestShot(t, "map-valid-route-information", tt.Image())
	if state.value("place", "missing") != "" {
		t.Fatal("unprojectable selection remained eligible for submission")
	}
	area, ok := tt.Find("地图画布")
	if !ok || area.H != 200 {
		t.Fatalf("map height did not enforce protocol minimum: %+v", area)
	}
}

func TestDataMapNativeDatelineFitLatestResetAndWheel(t *testing.T) {
	node := dataTestNode(t, `{"type":"map","locations":[],"routes":[{"id":"cross","label":"Date-line route","coordinates":[[179,10],[-179,10]]}]}`)
	tt := ui.NewTester(dataTestView(node, Options{State: NewState()}), 660, 800)
	area, ok := tt.Find("地图画布")
	if !ok {
		t.Fatal("map area missing")
	}
	dataTestClick(t, tt, "地图选项")
	if !tt.HasText("中心 -180.00000, 10.00000") && !tt.HasText("中心 180.00000, 10.00000") {
		t.Fatalf("route-only fit took the long way around the globe: %v", tt.Texts())
	}
	if !tt.HasText("Date-line route") || !tt.HasText("2 个坐标") {
		t.Fatalf("route information was lost from the map options panel: %v", tt.Texts())
	}
	original := strings.Join(tt.Texts(), "\n")
	tt.Key(0, ui.KeyEscape)
	if tt.HasText("地图信息") {
		t.Fatal("Escape did not close map information before wheel input")
	}
	tt.Wheel(area.X+area.W/2, area.Y+area.H/2, 0, 100)
	dataTestClick(t, tt, "地图选项")
	if strings.Join(tt.Texts(), "\n") != original {
		t.Fatal("normal wheel unexpectedly consumed scrolling to zoom the map")
	}
	tt.Key(0, ui.KeyEscape)
	// Tester.Wheel sends an event with zero Mods, even after HoldModifiers.
	// Exercise the modifier branch directly, then route a real native pinch
	// through the view to prove camera input changes the rendered surface.
	wheelState := dataMapState{cx: .5, cy: .5, zoom: 4, width: area.W, height: area.H}
	if !dataMapWheel(&wheelState, ui.InputEvent{Kind: ui.InputScroll, Mods: ui.Ctrl, DY: -120, X: area.W / 2, Y: area.H / 2}) || wheelState.zoom <= 4 {
		t.Fatal("Ctrl-wheel was not accepted by the map input handler")
	}
	tt.Pinch(area.X+area.W/2, area.Y+area.H/2, 2)
	dataTestClick(t, tt, "地图选项")
	if strings.Join(tt.Texts(), "\n") == original {
		t.Fatal("native pinch did not change the map camera")
	}
	node.Fields["center"] = []any{20.0, 30.0}
	node.Fields["zoom"] = 20.0
	tt.Frame()
	if tt.HasText("中心 20.00000, 30.00000") {
		t.Fatal("node data update reset the reader's camera without requesting reset")
	}
	dataTestClick(t, tt, "重置地图")
	if tt.HasText("地图信息") {
		t.Fatal("reset did not dismiss the map options panel")
	}
	dataTestClick(t, tt, "地图选项")
	if !tt.HasText("中心 20.00000, 30.00000 · 缩放 20.00") {
		t.Fatalf("reset restored stale initial props or capped valid zoom: %v", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	dataTestClick(t, tt, "放大")
	dataTestClick(t, tt, "地图选项")
	if !tt.HasText("缩放 20.00") {
		t.Fatal("zoom escaped protocol maximum")
	}
	dataTestShot(t, "map-latest-reset-information", tt.Image())
	tt.Key(0, ui.KeyEscape)
	dataTestShot(t, "map-latest-reset", tt.Image())

	_, routes, _ := dataMapLocations(dataTestNode(t, `{"type":"map","locations":[],"routes":[{"id":"cross","label":"Cross","coordinates":[[179,10],[-179,10]]}]}`))
	st := dataMapState{width: 660, height: 320}
	dataMapReset(&st, Node{Type: "map", Fields: map[string]any{}}, nil, routes)
	points := dataMapRoutePixels(&st, routes[0])
	if st.zoom < 5 || len(points) != 2 || points[1][0]-points[0][0] > st.width-79 || points[1][0] < points[0][0] {
		t.Fatalf("dateline route disconnected or crossed world: zoom=%g points=%v", st.zoom, points)
	}
	if math.Abs(float64(points[0][1]-points[1][1])) > .001 {
		t.Fatal("equal-latitude line changed its projected latitude")
	}
}
