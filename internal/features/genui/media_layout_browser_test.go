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

type mediaLayoutBrowserCase struct {
	controlsBrowserCase
	RoundedSurface *ui.Rect `json:"roundedSurface,omitempty"`
	Radius         float32  `json:"radius,omitempty"`
}

// Replay the catalog's real cards in the WASM host, including a tail card
// action after keyboard navigation. Statistics also export their actual
// outer bounds for a GPU pixel check outside the rounded clip.
func TestMediaLayoutBrowserPlan(t *testing.T) {
	output := os.Getenv("GENUI_MEDIA_LAYOUT_PLAN")
	if output == "" {
		t.Skip("set GENUI_MEDIA_LAYOUT_PLAN to export browser hit targets")
	}
	var plans []mediaLayoutBrowserCase
	for _, width := range []int{390, 648} {
		for _, kind := range []string{"carousel", "stat"} {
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
				plan := mediaLayoutBrowserCase{controlsBrowserCase: controlsBrowserCase{Name: fmt.Sprintf("%s-%d", kind, width), Type: kind, Width: width, Height: 420, Spec: spec, Steps: []controlsBrowserStep{}}}
				state := NewState()
				var actions []Action
				var bounds ui.Rect
				tt := ui.NewTester(func(c *ui.Context) {
					theme := *ui.LightTheme()
					theme.Background = ui.Hex("#f8fafc")
					c.SetTheme(&theme)
					ui.Scroll(c).Fill().Children(func() {
						ui.Column(c).FillWidth().Padding(14).Gap(8).Children(func() {
							bounds = Render(c, spec, Options{State: state, OnAction: func(a Action) { actions = append(actions, a) }}).Bounds()
						})
					})
				}, width, plan.Height)
				tt.SetLocale("en-US")
				settle := func() { tt.Frame(); tt.Advance(300 * time.Millisecond); tt.Frame() }
				settle()
				record := func(step controlsBrowserStep) {
					settle()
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
						t.Fatalf("missing %s: %v", label, tt.Texts())
					}
					x, y := r.X+r.W/2, r.Y+r.H/2
					tt.ClickAt(x, y)
					record(controlsBrowserStep{Name: name, Kind: "click", X: x, Y: y})
				}
				key := func(key ui.Key, value, name string) {
					tt.Key(0, key)
					record(controlsBrowserStep{Name: name, Kind: "key", Value: value})
				}
				if kind == "carousel" {
					first, last := "1 / 3", "3 / 3"
					if width == 648 {
						first, last = "1–2 / 3", "2–3 / 3"
					}
					if !tt.HasText(first) {
						t.Fatalf("wrong first range: %v", tt.Texts())
					}
					click("轮播下一项", "next-cards")
					if width == 390 {
						click("轮播下一项", "reach-end")
					}
					if !tt.HasText(last) {
						t.Fatalf("wrong end range: %v", tt.Texts())
					}
					tail, ok := tt.Find("等一场日落")
					if !ok || tail.X < 14 || tail.X+tail.W > float32(width-14) {
						t.Fatalf("tail not fully reachable: %+v", tail)
					}
					x, y := tail.X+40, tail.Y+72
					tt.ClickAt(x, y)
					record(controlsBrowserStep{Name: "last-card-action", Kind: "click", X: x, Y: y})
					if len(actions) != 1 || actions[0].ID != "catalog_carousel_review" {
						t.Fatalf("tail card action mismatch: %+v", actions)
					}
					click("轮播轨道", "focus-track")
					if !tt.Focused("轮播轨道") {
						t.Fatal("track did not receive focus")
					}
					key(ui.KeyHome, "Home", "keyboard-home")
					if !tt.HasText(first) {
						t.Fatalf("Home range: %v", tt.Texts())
					}
					key(ui.KeyEnd, "End", "keyboard-end")
					if !tt.HasText(last) {
						t.Fatalf("End range: %v", tt.Texts())
					}
				} else {
					plan.RoundedSurface = &bounds
					plan.Radius = 14
					if !tt.HasText("128") || !tt.HasText("+16%") || !tt.HasText("趋势") {
						t.Fatalf("stat lost data: %v", tt.Texts())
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
