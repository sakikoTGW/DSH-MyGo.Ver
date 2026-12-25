package genui

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// The official primary tone stays visibly filled while a sibling comparison
// surface owns focus. A generic platform default button intentionally does not.
func TestControlsPrimaryToneStaysFilledWhenInactive(t *testing.T) {
	state := NewState()
	var actions []Action
	tt, _ := controlsTestMount(t, `{"items":[{"type":"button","label":"Primary protocol button","tone":"primary","action":"primary"}]}`, state, &actions)
	for _, active := range []bool{true, false} {
		tt.SetWindowActive(active)
		r, ok := tt.Find("Primary protocol button")
		if !ok || r.W < 20 || r.H < 12 {
			t.Fatalf("active=%v: primary bounds %+v, found %v", active, r, ok)
		}
		// Sample inside the leading padding, away from text and rounded edges.
		pixel := tt.Image().RGBAAt(int(r.X+7), int(r.Y+r.H/2))
		hi, lo := max(pixel.R, pixel.G, pixel.B), min(pixel.R, pixel.G, pixel.B)
		if int(hi)-int(lo) < 45 || pixel.A < 250 {
			t.Fatalf("active=%v: primary tone lost its solid accent fill: %+v", active, pixel)
		}
	}
}

func TestControlsCalendarMonthEndIsReachableInShortWindow(t *testing.T) {
	spec := controlsTestSpec(t, `{"items":[{"type":"date-picker","id":"date","label":"Trip","value":"2026-01-08","min":"2026-01-01","max":"2026-01-31"}]}`)
	for _, width := range []int{390, 648} {
		state := NewState()
		tt := ui.NewTester(func(c *ui.Context) { Render(c, spec, Options{State: state}) }, width, 230)
		tt.SetLocale("en-US")
		controlsTestClick(t, tt, "2026-01-08")
		// Scroll the actual calendar panel, rather than programmatically choosing
		// an offscreen date through its state.
		tt.Scroll(130, 160, 0, 400)
		last, ok := tt.Find("January 31, 2026")
		if !ok || last.Y < 12 || last.Y+last.H > 218 {
			t.Fatalf("width=%d: month end remains clipped after scrolling: %+v, found=%v, texts=%v", width, last, ok, tt.Texts())
		}
		tt.ClickAt(last.X+last.W/2, last.Y+last.H/2)
		if got := state.value("date", nil); got != "2026-01-31" {
			t.Fatalf("width=%d: visible month-end click did not select it: %v", width, got)
		}
	}
}

func TestControlsCalendarContextualClearAndKeyboard(t *testing.T) {
	state := NewState()
	var actions []Action
	tt, _ := controlsTestMount(t, `{"items":[{"type":"date-picker","id":"trip","label":"Trip","value":"2026-12-09","min":"2026-12-01","max":"2026-12-31"},{"type":"submit","label":"Send","action":"send","groups":["trip"]}]}`, state, &actions)
	if _, visible := tt.Find("Trip 清除"); visible {
		t.Fatal("clear date should only appear inside the calendar")
	}
	controlsTestClick(t, tt, "2026-12-09")
	tt.Key(0, ui.KeyEnd)
	tt.Key(0, ui.KeyEnter)
	if state.value("trip", nil) != "2026-12-31" || !tt.Focused("2026-12-31") {
		t.Fatalf("keyboard month end did not commit and return focus: value=%v focused=%v", state.value("trip", nil), tt.Focused("2026-12-31"))
	}
	controlsTestClick(t, tt, "Send")
	if len(actions) != 1 || actions[0].Form["trip"] != "2026-12-31" {
		t.Fatalf("selected date was not submitted: %+v", actions)
	}
	controlsTestClick(t, tt, "2026-12-31")
	controlsTestClick(t, tt, "Trip 清除")
	if state.value("trip", nil) != "" || !tt.Focused("选择日期") {
		t.Fatalf("contextual clear did not empty the date and return focus: value=%v focused=%v", state.value("trip", nil), tt.Focused("选择日期"))
	}
	if _, visible := tt.Find("Trip 清除"); visible {
		t.Fatal("cleared calendar remained open")
	}
	tt.Key(0, ui.KeyEnter)
	if !tt.HasText("December 2026") {
		t.Fatalf("trigger did not reopen from keyboard: %v", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	if !tt.Focused("选择日期") {
		t.Fatal("Escape did not return focus to date trigger")
	}
	controlsTestClick(t, tt, "Send")
	if len(actions) != 1 {
		t.Fatalf("empty required date was submitted: %+v", actions)
	}
}

func TestControlsComputedCheckboxKeepsTemplateIdentity(t *testing.T) {
	state := NewState()
	var actions []Action
	tt, _ := controlsTestMount(t, `{"computed":[{"id":"double","expr":"amount * 2"}],"items":[{"type":"input","id":"amount","inputType":"number","label":"Amount","value":"2"},{"type":"checkbox","group":"offer","label":"Pay {{double}}","checked":true},{"type":"submit","label":"Send offer","action":"offer","groups":["offer"]}]}`, state, &actions)
	if !tt.HasText("Pay 4") {
		t.Fatalf("computed label not rendered: %v", tt.Texts())
	}
	if selected := controlsStrings(state.value("offer", nil)); len(selected) != 1 || selected[0] != "Pay {{double}}" {
		t.Fatalf("selection identity changed to display text: %v", selected)
	}
	controlsTestClick(t, tt, "Amount")
	tt.Key(ui.Ctrl, ui.KeyA)
	tt.Type("3")
	if !tt.HasText("Pay 6") {
		t.Fatalf("input did not update computed label: %v", tt.Texts())
	}
	controlsTestClick(t, tt, "Send offer")
	if len(actions) != 1 {
		t.Fatalf("submit actions: %+v", actions)
	}
	if selected := controlsStrings(actions[0].Form["offer"]); len(selected) != 1 || selected[0] != "Pay {{double}}" {
		t.Fatalf("computed display invalidated checked selection: %+v", actions[0])
	}
	controlsTestClick(t, tt, "Pay 6")
	if selected := controlsStrings(state.value("offer", nil)); len(selected) != 0 {
		t.Fatalf("updated checkbox failed to uncheck: %v", selected)
	}
}
