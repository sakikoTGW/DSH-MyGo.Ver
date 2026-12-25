package genui

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

type controlsBrowserStep struct {
	Name          string   `json:"name"`
	Kind          string   `json:"kind"`
	X             float32  `json:"x,omitempty"`
	Y             float32  `json:"y,omitempty"`
	Value         string   `json:"value,omitempty"`
	Events        int      `json:"events"`
	Action        *Action  `json:"action,omitempty"`
	CalendarOpen  *bool    `json:"calendarOpen,omitempty"`
	CalendarProbe *ui.Rect `json:"calendarProbe,omitempty"`
	Clipboard     string   `json:"clipboard,omitempty"`
	InkProbe      *ui.Rect `json:"inkProbe,omitempty"`
	InkVisible    *bool    `json:"inkVisible,omitempty"`
	Changed       *bool    `json:"changed,omitempty"`
}

type controlsBrowserCase struct {
	Name   string                `json:"name"`
	Type   string                `json:"type"`
	Width  int                   `json:"width"`
	Height int                   `json:"height"`
	Spec   Spec                  `json:"spec"`
	Steps  []controlsBrowserStep `json:"steps"`
}

// Export actual native hit targets only after the same operations pass their
// semantic assertions. The browser replays them against the WASM canvas and
// reads real host actions; it does not invoke control state or callbacks.
func TestDesignControlsBrowserPlan(t *testing.T) {
	output := os.Getenv("GENUI_CONTROLS_BROWSER_PLAN")
	if output == "" {
		t.Skip("set GENUI_CONTROLS_BROWSER_PLAN to export actual canvas targets")
	}
	var plans []controlsBrowserCase
	for _, width := range []int{390, 648} {
		for _, kind := range []string{"date-picker", "choices"} {
			t.Run(fmt.Sprintf("%s-%d", kind, width), func(t *testing.T) {
				var spec Spec
				for _, entry := range Catalog() {
					if entry.Type == kind {
						spec = entry.Spec
						break
					}
				}
				if len(spec.Items) == 0 {
					t.Fatal("missing catalog fixture")
				}
				if kind == "date-picker" {
					spec.Items = append(spec.Items, Node{Type: "submit", Fields: map[string]any{"type": "submit", "label": "验证日期", "action": "verify_date", "groups": []any{"catalog_review_date"}}})
				}
				wire, err := json.Marshal(spec)
				if err != nil {
					t.Fatal(err)
				}
				if err = json.Unmarshal(wire, &spec); err != nil {
					t.Fatal(err)
				}
				plan := controlsBrowserCase{Name: fmt.Sprintf("%s-%d", kind, width), Type: kind, Width: width, Height: 560, Spec: spec}
				state := NewState()
				var actions []Action
				tt := ui.NewTester(func(c *ui.Context) {
					theme := *ui.LightTheme()
					theme.Background = ui.Hex("#f8fafc")
					c.SetTheme(&theme)
					ui.Scroll(c).Fill().Children(func() {
						ui.Column(c).FillWidth().Padding(14).Gap(8).Children(func() {
							Render(c, spec, Options{State: state, OnAction: func(a Action) { actions = append(actions, a) }})
						})
					})
				}, width, plan.Height)
				tt.SetLocale("en-US")
				settle := func() { tt.Frame(); tt.Advance(300 * time.Millisecond); tt.Frame() }
				settle()
				var calendarProbe ui.Rect
				record := func(step controlsBrowserStep) {
					settle()
					if kind == "date-picker" {
						open := tt.HasText("December 2026")
						step.CalendarOpen = &open
						if open {
							var ok bool
							calendarProbe, ok = tt.Find("December 31, 2026")
							if !ok {
								t.Fatal("calendar month-end probe missing")
							}
						}
						probe := calendarProbe
						step.CalendarProbe = &probe
					}
					step.Events = len(actions)
					if len(actions) > 0 {
						action := actions[len(actions)-1]
						step.Action = &action
					}
					plan.Steps = append(plan.Steps, step)
				}
				click := func(label, name string) {
					r, ok := tt.Find(label)
					if !ok {
						t.Fatalf("missing target %s in %v", label, tt.Texts())
					}
					x, y := r.X+r.W/2, r.Y+r.H/2
					if x < 0 || y < 0 || x >= float32(width) || y >= float32(plan.Height) {
						t.Fatalf("target %s outside canvas: %+v", label, r)
					}
					tt.ClickAt(x, y)
					record(controlsBrowserStep{Name: name, Kind: "click", X: x, Y: y})
				}
				key := func(key ui.Key, value, name string) {
					tt.Key(0, key)
					record(controlsBrowserStep{Name: name, Kind: "key", Value: value})
				}
				if kind == "date-picker" {
					if _, ok := tt.Find("评审日期 清除"); ok {
						t.Fatal("clear must be contextual")
					}
					click("2026-12-09", "open-calendar")
					key(ui.KeyEnd, "End", "keyboard-month-end")
					key(ui.KeyEnter, "Enter", "select-date")
					if state.value("catalog_review_date", nil) != "2026-12-31" || !tt.Focused("2026-12-31") {
						t.Fatal("keyboard selection or focus failed")
					}
					key(ui.KeyEnter, "Enter", "reopen-from-keyboard")
					key(ui.KeyEscape, "Escape", "escape-restores-focus")
					if !tt.Focused("2026-12-31") {
						t.Fatal("Escape lost focus")
					}
					click("验证日期", "submit-selected-date")
					if len(actions) != 1 || actions[0].Form["catalog_review_date"] != "2026-12-31" {
						t.Fatalf("date submission: %+v", actions)
					}
					click("2026-12-31", "open-to-clear")
					click("评审日期 清除", "clear-date")
					if state.value("catalog_review_date", nil) != "" || !tt.Focused("选择日期") {
						t.Fatal("clear did not empty date and restore focus")
					}
					click("验证日期", "empty-date-does-not-submit")
					if len(actions) != 1 {
						t.Fatalf("empty date submitted: %+v", actions)
					}
				} else {
					click("开始阅读", "unselected-does-not-submit")
					if len(actions) != 0 {
						t.Fatal("unselected choice submitted")
					}
					click("沿途浏览", "select-route")
					click("开始阅读", "submit-route")
					if len(actions) != 1 || actions[0].ID != "catalog_verification_choose" || actions[0].Form["catalog_verification"] != "沿途浏览" {
						t.Fatalf("choice submission: %+v", actions)
					}
				}
				plans = append(plans, plan)
			})
		}
	}
	if err := os.MkdirAll(filepath.Dir(output), 0755); err != nil {
		t.Fatal(err)
	}
	data, err := json.MarshalIndent(plans, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(output, data, 0644); err != nil {
		t.Fatal(err)
	}
}
