package genui

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func dataPlotDomainText(t *testing.T, tt *ui.Tester) string {
	t.Helper()
	for _, text := range tt.Texts() {
		if strings.HasPrefix(text, "横轴 ") {
			return text
		}
	}
	t.Fatalf("plot domain readout missing: %v", tt.Texts())
	return ""
}

func TestDataPlotNativeDomainGesturesAndParameterReset(t *testing.T) {
	node := dataTestNode(t, `{"type":"plot","series":[{"expr":"a*x","params":[{"name":"a","value":1}]}]}`)
	tt := ui.NewTester(dataTestView(node, Options{}), 680, 740)
	dataTestClick(t, tt, "函数视图选项")
	original := dataPlotDomainText(t, tt)
	if original != "横轴 -5 … 5 · 纵轴 -5.8 … 5.8" {
		t.Fatalf("default domain or initial Y fitting is wrong: %s", original)
	}
	dataTestShot(t, "plot-domain-menu", tt.Image())
	tt.Key(0, ui.KeyEscape)
	if tt.HasText("横轴 ") {
		t.Fatal("Escape did not close the plot view menu")
	}
	before := dataTestClone(tt.Image())
	slider, ok := tt.Find("参数 a")
	if !ok {
		t.Fatal("native parameter slider missing")
	}
	tt.ClickAt(slider.X+slider.W*.8, slider.Y+slider.H/2)
	if tt.HasText("a = 1") || dataTestImageDiff(before, tt.Image()) < 100 {
		t.Fatal("default-range slider did not change the actual function curve")
	}
	dataTestClick(t, tt, "函数视图选项")
	if got := dataPlotDomainText(t, tt); got != original {
		t.Fatalf("parameter change rescaled the locked Y axis: %s", got)
	}
	tt.Key(0, ui.KeyEscape)
	dataTestClick(t, tt, "重置参数")
	if !tt.HasText("a = 1") {
		t.Fatal("parameter reset did not restore declared value")
	}
	area, ok := tt.Find("原生数据图")
	if !ok {
		t.Fatal("native plot surface missing")
	}
	x, y := area.X+area.W/2, area.Y+area.H/2
	tt.Press(x, y)
	tt.Move(x+80, y+30)
	tt.Release(x+80, y+30)
	dataTestClick(t, tt, "函数视图选项")
	panned := dataPlotDomainText(t, tt)
	if panned == original || !strings.HasSuffix(panned, "纵轴 -5.8 … 5.8") {
		t.Fatalf("drag did not pan X independently: %s", panned)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Wheel(x, y, 0, 120)
	dataTestClick(t, tt, "函数视图选项")
	if dataPlotDomainText(t, tt) != panned {
		t.Fatal("ordinary scroll incorrectly zoomed plot")
	}
	tt.Key(0, ui.KeyEscape)
	// Tester.Wheel has no modifier argument. Verify that branch on the real
	// input handler, and use the Tester's native pinch for end-to-end routing.
	wheelState := dataPlotState{xMin: -5, xMax: 5, width: area.W}
	if !dataPlotInput(&wheelState, ui.InputEvent{Kind: ui.InputScroll, Mods: ui.Ctrl, DY: -120, X: area.W / 2}) || wheelState.xMax-wheelState.xMin >= 10 {
		t.Fatal("Ctrl-wheel did not zoom the plot input domain")
	}
	tt.Pinch(x, y, 1.15)
	dataTestClick(t, tt, "函数视图选项")
	zoomed := dataPlotDomainText(t, tt)
	if zoomed == panned || !strings.HasSuffix(zoomed, "纵轴 -5.8 … 5.8") {
		t.Fatalf("native pinch did not zoom only X: %s", zoomed)
	}
	dataTestClick(t, tt, "重置视图")
	if tt.HasText("横轴 ") {
		t.Fatal("reset did not close the plot view menu")
	}
	dataTestClick(t, tt, "函数视图选项")
	if dataPlotDomainText(t, tt) != original {
		t.Fatal("reset view did not restore initial domain")
	}
	tt.Key(0, ui.KeyEscape)
	dataTestShot(t, "plot-domain-and-reset", tt.Image())
}

func TestDataPlotNativeOfficialAnimationPauseRestartAndExactTarget(t *testing.T) {
	// PlotBlock.tsx starts paused, animates only the first animateTo with
	// easeOutCubic, and resets that parameter to its declared value on Play.
	node := dataTestNode(t, `{"type":"plot","series":[{"expr":"a*x+b","params":[{"name":"a","value":1,"animateTo":3,"durationMs":1000},{"name":"b","value":4,"animateTo":9,"durationMs":1000}]}]}`)
	tt := ui.NewTester(dataTestView(node, Options{}), 660, 720)
	assertText := func(want string) {
		t.Helper()
		for _, text := range tt.Texts() {
			if text == want {
				return
			}
		}
		t.Fatalf("missing exact text %q: %v", want, tt.Texts())
	}
	tt.Advance(500 * time.Millisecond)
	assertText("a = 1")
	assertText("播放动画")
	if _, ok := tt.Find("动画进度"); ok {
		t.Fatal("paused plot displayed the playing-only animation track")
	}
	dataTestClick(t, tt, "播放动画")
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	assertText("a = 2.16") // 1 + 2*(1-(1-.25)^3), rounded to two decimals.
	assertText("b = 4")
	if _, ok := tt.Find("动画进度"); !ok {
		t.Fatal("playing plot omitted the native animation progress track")
	}
	dataTestShot(t, "plot-official-animation", tt.Image())
	dataTestClick(t, tt, "暂停动画")
	tt.Advance(500 * time.Millisecond)
	assertText("a = 2.16")
	assertText("播放动画")
	dataTestClick(t, tt, "播放动画")
	assertText("a = 1")
	tt.Advance(500 * time.Millisecond)
	tt.Frame()
	assertText("a = 2.75")
	assertText("b = 4")
	// A native range change must not pause or restart the existing cycle.
	slider, ok := tt.Find("参数 a")
	if !ok {
		t.Fatal("animated native parameter slider missing")
	}
	tt.ClickAt(slider.X+slider.W*.8, slider.Y+slider.H/2)
	assertText("暂停动画")
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	assertText("a = 2.97")
	assertText("b = 4")
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	assertText("a = 3")
	assertText("播放动画")
	if _, ok := tt.Find("动画进度"); ok {
		t.Fatal("finished animation retained its playing-only progress track")
	}
	dataTestClick(t, tt, "重置参数")
	assertText("a = 1")
	assertText("b = 4")
	assertText("播放动画")
	zero := dataTestNode(t, `{"type":"plot","series":[{"expr":"a*x","params":[{"name":"a","value":1,"animateTo":25,"durationMs":0}]}]}`)
	zt := ui.NewTester(dataTestView(zero, Options{}), 660, 720)
	if !zt.HasText("a = 1") || !zt.HasText("播放动画") {
		t.Fatal("zero-duration animation did not start paused")
	}
	dataTestClick(t, zt, "播放动画")
	if !zt.HasText("a = 25") || !zt.HasText("播放动画") {
		t.Fatalf("zero-duration target was clamped to slider default bounds: %v", zt.Texts())
	}
}

func TestDataPlotNativeOfficialLoopReturnsToDeclaredStart(t *testing.T) {
	node := dataTestNode(t, `{"type":"plot","series":[{"expr":"a*x","params":[{"name":"a","value":1,"animateTo":3,"durationMs":1000,"loop":true}]}]}`)
	tt := ui.NewTester(dataTestView(node, Options{}), 660, 720)
	dataTestClick(t, tt, "播放动画")
	tt.Advance(1000 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("a = 1") || !tt.HasText("暂停动画") {
		t.Fatalf("loop did not return to the declared start while staying active: %v", tt.Texts())
	}
	tt.Advance(500 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("a = 2.75") {
		t.Fatalf("second loop did not reuse easeOutCubic from the declared start: %v", tt.Texts())
	}
}

func TestDataPlotNativeParameterDisplayUsesJavaScriptRounding(t *testing.T) {
	// Official Math.round rounds negative half values toward positive infinity.
	node := dataTestNode(t, `{"type":"plot","series":[{"expr":"a*x","params":[{"name":"a","value":-1.125,"min":-2,"max":0}]}]}`)
	tt := ui.NewTester(dataTestView(node, Options{}), 660, 720)
	for _, text := range tt.Texts() {
		if text == "a = -1.12" {
			return
		}
	}
	t.Fatalf("parameter display differed from Math.round(value*100)/100: %v", tt.Texts())
}

func TestDataPlotPartialYBoundFitsOtherSide(t *testing.T) {
	node := dataTestNode(t, `{"type":"plot","yMin":0,"series":[{"expr":"x^2"}]}`)
	st := dataPlotState{values: map[string]float64{}, from: map[string]float64{}}
	dataPlotInitialize(&st, node, nil)
	if st.yMin != 0 || st.yMax != 27 {
		t.Fatalf("one explicit Y bound replaced auto-fit on other side: %g..%g", st.yMin, st.yMax)
	}
}
