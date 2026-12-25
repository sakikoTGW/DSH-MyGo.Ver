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

type disclosureBrowserSnapshot struct {
	Rows       []string           `json:"rows"`
	SearchOpen bool               `json:"searchOpen"`
	Menu       []string           `json:"menu,omitempty"`
	Text       []string           `json:"text"`
	Rects      map[string]ui.Rect `json:"rects"`
}

type disclosureBrowserStep struct {
	Name    string                    `json:"name"`
	Kind    string                    `json:"kind"`
	X       float32                   `json:"x,omitempty"`
	Y       float32                   `json:"y,omitempty"`
	Value   string                    `json:"value,omitempty"`
	Changed bool                      `json:"changed"`
	After   disclosureBrowserSnapshot `json:"after"`
}

type disclosureBrowserCase struct {
	Name    string                    `json:"name"`
	Width   int                       `json:"width"`
	Height  int                       `json:"height"`
	Spec    Spec                      `json:"spec"`
	Initial disclosureBrowserSnapshot `json:"initial"`
	Steps   []disclosureBrowserStep   `json:"steps"`
}

// This optional exporter records real native hit coordinates and semantic
// oracles for the existing browser WASM host. Edge consumes the plan without
// replacing the renderer, reading its internal state, or guessing hit points.
func TestDesignDisclosureBrowserPlan(t *testing.T) {
	output := os.Getenv("GENUI_DISCLOSURE_BROWSER_PLAN")
	if output == "" {
		t.Skip("set GENUI_DISCLOSURE_BROWSER_PLAN to export browser coordinates")
	}
	var recorded []disclosureBrowserCase
	for _, width := range []int{900, 390} {
		node := dataTestNode(t, `{"type":"table","columns":["Name","Value"],"rows":[["Alpha",1],["Beta",2]],"export":true}`)
		current := disclosureBrowserCase{Name: fmt.Sprintf("table-search-%d", width), Width: width, Height: 560, Spec: Spec{Items: []Node{node}}}
		state := NewState()
		tt := ui.NewTester(func(c *ui.Context) {
			theme := *ui.LightTheme()
			theme.Background = ui.Hex("#f8fafc")
			c.SetTheme(&theme)
			ui.Scroll(c).Fill().Children(func() {
				ui.Column(c).FillWidth().Padding(14).Gap(8).Children(func() {
					Render(c, current.Spec, Options{State: state, OnAction: func(Action) {}})
				})
			})
		}, width, current.Height)
		settle := func() {
			tt.Frame()
			tt.Advance(300 * time.Millisecond)
			tt.Frame()
		}
		settle()
		snapshot := func() disclosureBrowserSnapshot {
			result := disclosureBrowserSnapshot{Text: tt.Texts(), Menu: tt.Menu(), Rects: map[string]ui.Rect{}}
			for _, label := range []string{"Alpha", "Beta", "筛选表格", "表格选项", "搜索表格", "收起表格搜索", "1 行", "2 行"} {
				if box, ok := tt.Find(label); ok {
					result.Rects[label] = box
				}
			}
			_, result.SearchOpen = tt.Find("筛选表格")
			for _, label := range []string{"Alpha", "Beta"} {
				if tt.HasText(label) {
					result.Rows = append(result.Rows, label)
				}
			}
			return result
		}
		expect := func(search bool, rows ...string) {
			got := snapshot()
			if got.SearchOpen != search || fmt.Sprint(got.Rows) != fmt.Sprint(rows) {
				t.Fatalf("%s semantic oracle failed: search=%v rows=%v; want search=%v rows=%v; text=%v", current.Name, got.SearchOpen, got.Rows, search, rows, got.Text)
			}
		}
		click := func(label, name string) {
			box, ok := tt.Find(label)
			if !ok || box.W <= 0 || box.H <= 0 {
				t.Fatalf("%s missing target %s: %v", current.Name, label, tt.Texts())
			}
			step := disclosureBrowserStep{Name: name, Kind: "click", X: box.X + box.W/2, Y: box.Y + box.H/2, Changed: true}
			if step.X < 0 || step.X > float32(width) || step.Y < 0 || step.Y > float32(current.Height) {
				t.Fatalf("%s target outside viewport: %+v", current.Name, step)
			}
			// Use the same center that Edge will click, including menu targets.
			tt.ClickAt(step.X, step.Y)
			settle()
			step.After = snapshot()
			current.Steps = append(current.Steps, step)
		}
		typeText := func(value, name string) {
			// Do not click the text field: opening search must focus it.
			tt.Type(value)
			settle()
			current.Steps = append(current.Steps, disclosureBrowserStep{Name: name, Kind: "type", Value: value, Changed: true, After: snapshot()})
		}
		expect(false, "Alpha", "Beta")
		current.Initial = snapshot()
		click("表格选项", "more")
		if _, ok := tt.Find("搜索表格"); !ok {
			t.Fatalf("%s search item absent from actual native menu", current.Name)
		}
		click("搜索表格", "open-search")
		expect(true, "Alpha", "Beta")
		typeText("Alpha", "filter-alpha")
		expect(true, "Alpha")
		click("收起表格搜索", "collapse-search")
		expect(false, "Alpha", "Beta")
		click("表格选项", "more-again")
		click("搜索表格", "reopen-search")
		expect(true, "Alpha", "Beta")
		typeText("Beta", "filter-beta")
		expect(true, "Beta")
		tt.Key(0, ui.KeyEscape)
		settle()
		expect(false, "Alpha", "Beta")
		current.Steps = append(current.Steps, disclosureBrowserStep{Name: "escape-restores-rows", Kind: "key", Value: "Escape", Changed: true, After: snapshot()})
		recorded = append(recorded, current)
	}
	data, err := json.MarshalIndent(recorded, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(filepath.Dir(output), 0755); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(output, data, 0644); err != nil {
		t.Fatal(err)
	}
	t.Logf("exported %d semantic native/browser coordinate plans to %s", len(recorded), output)
}
