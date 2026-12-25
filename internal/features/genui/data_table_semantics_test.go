package genui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestDataTableDecoratedNumbersAndComputedCells(t *testing.T) {
	for input, want := range map[string]float64{"$1,200": 1200, "3.5万": 35000, "2亿": 2e8, "0.3%": .3, "€12.5k": 12500, "1，234": 1234, "3M": 3e6} {
		if got, ok := dataTableNumber(input); !ok || got != want {
			t.Fatalf("%q parsed %g,%v, want %g", input, got, ok, want)
		}
	}
	rows := []any{}
	for i := 0; i < 12; i++ {
		rows = append(rows, []any{fmt.Sprintf("row%02d", i), fmt.Sprintf("$%d", 1200-i*100), "N/A"})
	}
	rows[0] = []any{"computed", DataComputedCell{Value: 12, Formatted: "twelve units"}, "10"}
	node := Node{Type: "table", Fields: map[string]any{"columns": []any{"Name", "Value", "Mixed"}, "rows": rows, "total": true, "export": true}}
	tt := ui.NewTester(dataTestView(node, Options{State: NewState()}), 700, 850)
	if !tt.HasText("twelve units") {
		t.Fatalf("computed display leaked raw numeric voice: %v", tt.Texts())
	}
	before := dataTestClone(tt.Image())
	dataTestClick(t, tt, "排序 Value")
	if !tt.HasText("row11") || tt.HasText("row01") {
		t.Fatalf("decorated values sorted as text instead of numbers: %v", tt.Texts())
	}
	if dataTestImageDiff(before, tt.Image()) < 100 {
		t.Fatal("sorting did not redraw the native rows")
	}
	dataTestClick(t, tt, "表格选项")
	dataTestClick(t, tt, "复制 CSV")
	if !strings.Contains(tt.Clipboard(), "twelve units") || strings.Contains(tt.Clipboard(), "Formatted") {
		t.Fatalf("computed CSV lost display formatting: %s", tt.Clipboard())
	}
	dataTestOpenTableSearch(t, tt)
	tt.Type("twelve units")
	if !tt.HasText("computed") || tt.HasText("row11") {
		t.Fatalf("filter ignored formatted text: %v", tt.Texts())
	}
	dataTestShot(t, "table-computed-filter", tt.Image())
	numeric := dataTableNumeric(dataTableRows(node, "", -1, 0, nil), 3)
	if numeric[0] || !numeric[1] || numeric[2] {
		t.Fatalf("mixed columns incorrectly total/align as numeric: %v", numeric)
	}
	if n, ok := dataTableNumber(&DataComputedCell{Value: 5, Formatted: "500%"}); !ok || n != 5 {
		t.Fatal("pointer computed cell sorted its formatted display")
	}
}

func TestDataTablePublishedPrefixMatchesFilterAndExport(t *testing.T) {
	columns := make([]any, 13)
	for j := range columns {
		columns[j] = fmt.Sprintf("col%02d", j)
	}
	columns[12] = "Unpublished column"
	rows := make([]any, 55)
	for i := range rows {
		cells := make([]any, 13)
		for j := range cells {
			cells[j] = ""
		}
		cells[0], cells[12] = fmt.Sprintf("row%02d", i), "Unpublished cell"
		if i >= 50 {
			cells[0] = "Unpublished row"
		}
		rows[i] = cells
	}
	node := Node{Type: "table", Fields: map[string]any{"columns": columns, "rows": rows, "export": true}}
	tt := ui.NewTester(dataTestView(node, Options{State: NewState()}), 700, 900)
	if tt.HasText("Unpublished column") || !tt.HasText("50 行") {
		t.Fatalf("renderer exceeded the official table prefix: %v", tt.Texts())
	}
	dataTestClick(t, tt, "表格选项")
	dataTestClick(t, tt, "复制 CSV")
	if strings.Contains(tt.Clipboard(), "Unpublished") {
		t.Fatal("export leaked cells outside the displayed protocol prefix")
	}
	dataTestOpenTableSearch(t, tt)
	tt.Type("Unpublished")
	if !tt.HasText("无匹配数据") {
		t.Fatal("filter reached unpublished rows or columns")
	}
	if len(node.Fields["rows"].([]any)) != 55 || len(node.Fields["columns"].([]any)) != 13 {
		t.Fatal("rendering mutated the caller's source table")
	}
}

func TestDataTableNativeInlineHeadersAndGroups(t *testing.T) {
	const groupLabel = "**Research** · [Open guide](https://example.com/guide)"
	const valueColumn = "[Value](https://example.com/value)"
	node := Node{Type: "table", Fields: map[string]any{
		"columns": []any{"**Project**", valueColumn},
		"types":   []any{"group", "num"},
		"rows": []any{
			[]any{groupLabel, ""},
			[]any{"row beta", "3"},
			[]any{"row alpha", "1"},
		},
	}}
	tt := ui.NewTester(dataTestView(node, Options{State: NewState()}), 620, 550)
	before := dataTestClone(tt.Image())
	dataTestClick(t, tt, "排序 "+valueColumn)
	alpha, aok := tt.Find("row alpha")
	beta, bok := tt.Find("row beta")
	if !aok || !bok || alpha.Y >= beta.Y {
		t.Fatalf("inline header did not sort the native rows: alpha=%+v beta=%+v texts=%v", alpha, beta, tt.Texts())
	}
	if len(tt.OpenedURLs()) != 0 {
		t.Fatal("sorting header followed its inline link")
	}
	link, ok := tt.Find("Open guide")
	if !ok {
		t.Fatalf("group inline link missing: %v", tt.Texts())
	}
	tt.ClickAt(link.X+10, link.Y+link.H/2)
	if urls := tt.OpenedURLs(); len(urls) != 1 || urls[0] != "https://example.com/guide" {
		t.Fatalf("group link did not open its own destination: %v", urls)
	}
	if !tt.HasText("row alpha") || !tt.HasText("row beta") {
		t.Fatal("group link click also collapsed its rows")
	}
	group, ok := tt.Find("▾ " + groupLabel)
	if !ok {
		t.Fatal("group toggle missing")
	}
	tt.ClickAt(group.X+group.W-6, group.Y+group.H/2)
	if tt.HasText("row alpha") || tt.HasText("row beta") {
		t.Fatal("group background did not collapse its native child rows")
	}
	group, ok = tt.Find("▸ " + groupLabel)
	if !ok {
		t.Fatal("collapsed group toggle missing")
	}
	tt.ClickAt(group.X+group.W-6, group.Y+group.H/2)
	if !tt.HasText("row alpha") || !tt.HasText("row beta") {
		t.Fatal("group background did not restore its child rows")
	}
	if dataTestImageDiff(before, tt.Image()) < 100 {
		t.Fatal("inline header and group actions did not redraw the table")
	}
	dataTestShot(t, "table-inline-header-group", tt.Image())
}

func TestDataTableNativeWrapAndInlineLinks(t *testing.T) {
	long := strings.Repeat("A long prose sentence with spaces. ", 6)
	node := Node{Type: "table", Fields: map[string]any{"columns": []any{"Description", "Reference"}, "rows": []any{[]any{long, "[Open details](https://example.com/details)"}}, "wrap": true}}
	tt := ui.NewTester(dataTestView(node, Options{State: NewState()}), 520, 700)
	wrapped, ok := tt.Find(long)
	if !ok {
		t.Fatal("wrapped prose missing")
	}
	dataTestShot(t, "table-wrap-inline", tt.Image())
	link, ok := tt.Find("Open details")
	if !ok {
		t.Fatal("inline link missing from wrapped cell")
	}
	// RichText's label covers the full line; only the actual link glyphs hit.
	tt.ClickAt(link.X+10, link.Y+link.H/2)
	if urls := tt.OpenedURLs(); len(urls) != 1 || urls[0] != "https://example.com/details" {
		t.Fatalf("inline link glyphs did not open their URL: %v", urls)
	}
	node.Fields["wrap"] = false
	tt.Frame()
	whole, ok := tt.Find(long)
	if !ok {
		t.Fatal("nonwrapping prose missing")
	}
	if wrapped.H <= whole.H || whole.W <= wrapped.W {
		t.Fatalf("wrap field did not change real text layout: wrap=%+v nowrap=%+v", wrapped, whole)
	}
}
