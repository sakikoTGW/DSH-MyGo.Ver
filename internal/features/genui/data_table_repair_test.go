package genui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestDataTableOfficialAliasObjectRowsAndExports(t *testing.T) {
	// Official schema.ts aliases + table-details.ts prepareTableRows:
	// descriptors choose their authored key order, headers choose title first.
	node := dataTestNode(t, `{"type":"table","headers":[{"title":"Name","key":"name"},{"label":"Value","dataIndex":"amount"}],"data":[{"amount":3,"name":"Beta"},{"name":"Alpha","amount":1}],"export":true}`)
	tt := ui.NewTester(dataTestView(node, Options{State: NewState()}), 620, 550)
	if !tt.HasText("Beta") || !tt.HasText("Alpha") {
		t.Fatalf("object alias rows did not reach native cells: %v", tt.Texts())
	}
	dataTestClick(t, tt, "排序 Value")
	a, aok := tt.Find("Alpha")
	b, bok := tt.Find("Beta")
	if !aok || !bok || a.Y >= b.Y {
		t.Fatalf("object row key mapping did not support real numeric sort: %v", tt.Texts())
	}
	dataTestClick(t, tt, "表格选项")
	dataTestClick(t, tt, "复制 CSV")
	if got := tt.Clipboard(); got != "Beta,3\nAlpha,1" {
		t.Fatalf("CSV must contain original rows only with official escaping: %q", got)
	}
	if len(tt.Menu()) != 0 {
		t.Fatal("CSV export did not close the table options menu")
	}
	dataTestClick(t, tt, "表格选项")
	dataTestClick(t, tt, "复制 Markdown")
	if got := tt.Clipboard(); got != "| Name | Value |\n| --- | --- |\n| Beta | 3 |\n| Alpha | 1 |" {
		t.Fatalf("Markdown differs from official tableToMarkdown: %q", got)
	}
	if len(tt.Menu()) != 0 {
		t.Fatal("Markdown export did not close the table options menu")
	}
	dataTestOpenTableSearch(t, tt)
	tt.Type("Alpha")
	if !tt.HasText("Alpha") || tt.HasText("Beta") {
		t.Fatal("repaired object cells could not be filtered")
	}
	dataTestShot(t, "table-alias-object-filter", tt.Image())

	// A canonical field, including an empty value, wins over its aliases.
	canonical := dataTestNode(t, `{"type":"table","columns":["Keep"],"headers":["Wrong"],"rows":[["Chosen"]],"data":[["Ignored"]],"items":[["Ignored too"]]}`)
	if got := dataTableCSV(canonical); got != "Chosen" {
		t.Fatalf("aliases overwrote a canonical table field: %q", got)
	}
	items := dataTestNode(t, `{"type":"table","headers":["Name"],"items":[["item alias"]]}`)
	if got := dataTableCSV(items); got != "item alias" {
		t.Fatalf("items row alias was lost: %q", got)
	}
	quoted := Node{Type: "table", Fields: map[string]any{"columns": []any{"A"}, "rows": []any{[]any{"x,\"y\"", "line\nbreak"}}}}
	if got := dataTableCSV(quoted); got != "\"x,\"\"y\"\"\",\"line\nbreak\"" {
		t.Fatalf("CSV padded/truncated cells to headers or changed web escaping: %q", got)
	}
}

func TestDataTableOfficialRepairDerivationAndValidLimits(t *testing.T) {
	for _, fixture := range []struct{ source, csv, headers string }{
		{`{"type":"table","rows":[["Name","Score"],["Ada",3],["Lin",2]]}`, "Ada,3\nLin,2", "Name|Score"},
		{`{"type":"table","rows":[["A","B"],["single"]]}`, "A,B\nsingle", "列1|列2"},
		{`{"type":"table","rows":[["Only header"]]}`, "", "Only header"},
		// Object.keys follows authored JSON key order, not Go map order.
		{`{"type":"table","columns":["Second","First"],"rows":[{"b":"B","a":"A"}]}`, "B,A", "Second|First"},
	} {
		node := dataTestNode(t, fixture.source)
		repaired := dataTableBound(node)
		if got := strings.Join(repaired.Strings("columns"), "|"); got != fixture.headers {
			t.Fatalf("table header repair: %s => %q, want %q", fixture.source, got, fixture.headers)
		}
		if got := dataTableCSV(node); got != fixture.csv {
			t.Fatalf("table row repair: %s => %q, want %q", fixture.source, got, fixture.csv)
		}
	}
	rows := []any{nil, true, []any{nil, false}, []any{strings.Repeat("x", 270), nil, true, 7.0}}
	for i := 0; i < 55; i++ {
		rows = append(rows, []any{fmt.Sprintf("valid%02d", i), float64(i)})
	}
	node := Node{Type: "table", Fields: map[string]any{"columns": []any{strings.Repeat("c", 140), "Value"}, "rows": rows, "types": []any{"unknown", "num"}, "export": true}}
	repaired := dataTableBound(node)
	if got := repaired.Strings("columns"); len(got) != 2 || len(got[0]) != 128 {
		t.Fatalf("column repair failed its 128 UTF-16 unit limit: %#v", got)
	}
	valid := dataArray(repaired.Any("rows"))
	if len(valid) != 50 || len(dataArray(valid[0])) != 2 || dataArray(valid[0])[1] != 7.0 || len(dataTableText(dataArray(valid[0])[0])) != 256 {
		t.Fatalf("valid row/cell compaction or 256 unit limit differs: first=%#v count=%d", valid[0], len(valid))
	}
	tt := ui.NewTester(dataTestView(node, Options{State: NewState()}), 650, 600)
	dataTestOpenTableSearch(t, tt)
	tt.Type("valid48")
	if !tt.HasText("valid48") {
		t.Fatal("invalid source rows incorrectly consumed the published 50-row limit")
	}
	tt.Key(ui.Ctrl, ui.KeyA)
	tt.Type("valid49")
	if !tt.HasText("无匹配数据") {
		t.Fatal("filter reached a valid row beyond the repaired limit")
	}
}

func TestDataTableOfficialPerRowGroupFilter(t *testing.T) {
	node := dataTestNode(t, `{"type":"table","columns":["Name","Value"],"types":["group","num"],"rows":[["Research",""],["Ada",3],["Lin",2]]}`)
	tt := ui.NewTester(dataTestView(node, Options{State: NewState()}), 620, 550)
	dataTestOpenTableSearch(t, tt)
	tt.Type("Ada")
	if !tt.HasText("Ada") || tt.HasText("Research") || tt.HasText("Lin") {
		t.Fatalf("filter must run before group construction: %v", tt.Texts())
	}
	tt.Key(ui.Ctrl, ui.KeyA)
	tt.Type("Research")
	if !tt.HasText("Research") || tt.HasText("Ada") || tt.HasText("Lin") {
		t.Fatalf("matching group rows must remain even without matching children: %v", tt.Texts())
	}
}
