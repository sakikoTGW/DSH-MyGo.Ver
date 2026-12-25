package genui

import (
	"fmt"
	"math"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestDataTableShortColumnsFitNarrowViewport(t *testing.T) {
	for _, width := range []int{320, 390, 900} {
		for _, fixture := range []struct {
			name, raw, lastColumn, total string
			values                       []string
		}{
			{"two-columns", `{"type":"table","columns":["任务","工时"],"types":["text","num"],"rows":[["整理照片",6.25],["撰写手记",50],["路线标注",400]],"total":true,"export":true}`, "工时", "456.25", []string{"6.25", "50", "400"}},
			{"catalog-three-columns", `{"type":"table","columns":["任务","已完成","工时"],"types":["text","num","num"],"rows":[["整理照片",24,6],["撰写手记",18,5],["路线标注",12,4]],"total":true,"export":true,"details":[[{"type":"text","content":"已整理 24 张照片，按拍摄时间归档。"}],null,null]}`, "工时", "15", []string{"6", "5", "4"}},
		} {
			t.Run(fmt.Sprintf("%s-%d", fixture.name, width), func(t *testing.T) {
				node := dataTestNode(t, fixture.raw)
				tt := ui.NewTester(func(c *ui.Context) {
					ui.Column(c).FillWidth().Padding(14).Children(func() { dataTable(c, node, Options{}).Label("短表内容") })
				}, width, 600)
				viewport, ok := tt.Find("短表内容")
				if !ok {
					t.Fatal("table viewport missing")
				}
				for _, label := range append([]string{"排序 " + fixture.lastColumn, fixture.total}, fixture.values...) {
					r, ok := tt.Find(label)
					if !ok || r.W <= 0 || r.H <= 0 || r.X < viewport.X-.5 || r.X+r.W > viewport.X+viewport.W+.5 {
						t.Fatalf("short table clipped %q at width %d: element=%+v viewport=%+v", label, width, r, viewport)
					}
				}
				first, _ := tt.Find(fixture.values[0])
				for _, value := range fixture.values[1:] {
					r, _ := tt.Find(value)
					if math.Abs(float64((r.X+r.W)-(first.X+first.W))) > .5 {
						t.Fatalf("numeric column lost exact right alignment: first=%+v value %s=%+v", first, value, r)
					}
				}
				if tt.HasText("左右滚动") {
					t.Fatal("short readable table incorrectly requires horizontal scrolling")
				}
				header, _ := tt.Find("排序 " + fixture.lastColumn)
				tt.Scroll(viewport.X+viewport.W/2, viewport.Y+viewport.H/2, 5000, 0)
				after, _ := tt.Find("排序 " + fixture.lastColumn)
				if math.Abs(float64(after.X-header.X)) > .5 {
					t.Fatal("short table still has hidden horizontal overflow")
				}
				dataTestShot(t, fmt.Sprintf("table-%s-%d", fixture.name, width), tt.Image())
				if fixture.name == "catalog-three-columns" {
					dataTestClick(t, tt, "展开详情 1")
					if !tt.HasText("已整理 24 张照片，按拍摄时间归档。") {
						t.Fatal("narrow table lost the row detail action")
					}
				}
			})
		}
	}
}

func TestDataTableWideColumnsScrollToLastColumn(t *testing.T) {
	columns := []any{"任务", "计划数量", "实际数量", "完成比例", "负责人", "所属项目", "交付批次", "最后一列"}
	rows := []any{
		[]any{"第一行", 24, 12, "50%", "陈晓", "项目一", "第二批", 9001},
		[]any{"第二行", 18, 15, "83%", "林青", "项目二", "第一批", 101},
		[]any{"第三行", 12, 9, "75%", "张欣", "项目三", "第三批", 1200},
	}
	node := Node{Type: "table", Fields: map[string]any{"columns": columns, "rows": rows, "total": true, "export": true}}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).FillWidth().Padding(14).Children(func() { dataTable(c, node, Options{}) })
	}, 390, 600)
	viewport, ok := tt.Find("表格横向滚动")
	if !ok || !tt.HasText("左右滚动查看全部列") {
		t.Fatalf("wide table scrolling is not discoverable: %v", tt.Texts())
	}
	if err := tt.Click("排序 最后一列"); err == nil {
		t.Fatal("wide-table fixture did not place its last column offscreen")
	}
	dataTestShot(t, "table-wide-390-start", tt.Image())
	tt.Scroll(viewport.X+viewport.W/2, viewport.Y+viewport.H/2, 5000, 0)
	for _, label := range []string{"排序 最后一列", "9001", "101", "1200", "10302"} {
		r, ok := tt.Find(label)
		if !ok || r.W <= 0 || r.H <= 0 || r.X < viewport.X-.5 || r.X+r.W > viewport.X+viewport.W+.5 {
			t.Fatalf("horizontal gesture did not reveal last-column content %q: element=%+v viewport=%+v", label, r, viewport)
		}
	}
	dataTestClick(t, tt, "排序 最后一列")
	small, _ := tt.Find("101")
	middle, _ := tt.Find("1200")
	large, _ := tt.Find("9001")
	if small.Y >= middle.Y || middle.Y >= large.Y {
		t.Fatalf("visible last-column sort did not reorder actual numeric cells: small=%+v middle=%+v large=%+v", small, middle, large)
	}
	dataTestShot(t, "table-wide-390-end", tt.Image())
}
