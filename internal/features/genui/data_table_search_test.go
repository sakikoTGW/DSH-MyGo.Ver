package genui

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
)

func dataTestOpenTableSearch(t *testing.T, tt *ui.Tester) {
	t.Helper()
	dataTestClick(t, tt, "表格选项")
	dataTestClick(t, tt, "搜索表格")
	dataTestClick(t, tt, "筛选表格")
}

func TestDataTableSearchDisclosure(t *testing.T) {
	for _, width := range []int{390, 900} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			node := dataTestNode(t, `{"type":"table","columns":["Name","Value"],"rows":[["Alpha",1],["Beta",2]],"export":true}`)
			tt := ui.NewTester(dataTestView(node, Options{State: NewState()}), width, 560)
			if _, found := tt.Find("筛选表格"); found {
				t.Fatal("unused search must be collapsed by default")
			}
			dataTestShot(t, fmt.Sprintf("table-search-%d-default", width), tt.Image())
			dataTestClick(t, tt, "表格选项")
			dataTestClick(t, tt, "搜索表格")
			// Type without clicking the field: opening search must move focus.
			tt.Type("Alpha")
			if !tt.HasText("Alpha") || tt.HasText("Beta") {
				t.Fatalf("opening search did not focus and filter: %v", tt.Texts())
			}
			dataTestShot(t, fmt.Sprintf("table-search-%d-filtered", width), tt.Image())
			dataTestClick(t, tt, "收起表格搜索")
			if _, found := tt.Find("筛选表格"); found || !tt.HasText("Beta") {
				t.Fatalf("closing search left a hidden active filter: %v", tt.Texts())
			}
			dataTestClick(t, tt, "表格选项")
			dataTestClick(t, tt, "搜索表格")
			tt.Type("Beta")
			if tt.HasText("Alpha") {
				t.Fatal("reopened search did not filter")
			}
			tt.Key(0, ui.KeyEscape)
			if _, found := tt.Find("筛选表格"); found || !tt.HasText("Alpha") {
				t.Fatalf("Escape did not collapse search and restore rows: %v", tt.Texts())
			}
			dataTestShot(t, fmt.Sprintf("table-search-%d-closed", width), tt.Image())
		})
	}
}

func TestDataTableSearchRespectsExternalBindingAndDisabled(t *testing.T) {
	node := dataTestNode(t, `{"type":"table","columns":["Name","Value"],"rows":[["Alpha",1],["Beta",2]],"filter":"search"}`)
	state := NewState()
	state.set("search", "Alpha")
	tt := ui.NewTester(dataTestView(node, Options{State: state}), 600, 560)
	dataTestClick(t, tt, "表格选项")
	for _, item := range tt.Menu() {
		if item == "搜索表格" {
			t.Fatal("local search must not override the authored external filter")
		}
	}
	if !tt.HasText("Alpha") || tt.HasText("Beta") {
		t.Fatal("external filter changed when opening options")
	}
	delete(node.Fields, "filter")
	disabled := ui.NewTester(dataTestView(node, Options{State: NewState(), Disabled: true}), 600, 560)
	if rect, found := disabled.Find("表格选项"); found {
		disabled.ClickAt(rect.X+rect.W/2, rect.Y+rect.H/2)
	}
	if len(disabled.Menu()) != 0 {
		t.Fatal("disabled table opened its options")
	}
}
