package genui

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

// previewCase is one component's smallest honest example.
type previewCase struct {
	Type  string
	Label string
	Node  Node
}

// previewCases lists the components the plugin draws today (batch 1): layout
// and readout. The page pairs each with the browser implementation.
func previewCases() []previewCase {
	return []previewCase{
		{"text", "排版文本", demoNode("text", map[string]any{"size": "h1", "content": "季度复盘"})},
		{"row", "横排", demoNode("row", map[string]any{"items": []any{
			demoNode("avatar", map[string]any{"name": "林"}),
			demoNode("text", map[string]any{"content": "横排：头像 + 文字"}),
		}})},
		{"col", "竖排", demoNode("col", map[string]any{"items": []any{
			demoNode("text", map[string]any{"content": "第一行"}),
			demoNode("text", map[string]any{"size": "muted", "content": "第二行"}),
		}})},
		{"grid", "网格", demoNode("grid", map[string]any{"items": []any{
			demoNode("card", map[string]any{"title": "A", "items": []any{}}),
			demoNode("card", map[string]any{"title": "B", "items": []any{}}),
			demoNode("card", map[string]any{"title": "C", "items": []any{}}),
		}})},
		{"card", "卡片", demoNode("card", map[string]any{"title": "直营占比 60%", "eyebrow": "渠道", "items": []any{
			demoNode("text", map[string]any{"size": "muted", "content": "缺口集中在 3 个 SKU。"}),
		}})},
		{"divider", "章节分隔", demoNode("divider", map[string]any{"label": "渠道明细"})},
		{"spacer", "留白", demoNode("spacer", map[string]any{})},
		{"arrow", "箭头", demoNode("arrow", map[string]any{})},
		{"hero", "封面块", demoNode("hero", map[string]any{
			"eyebrow": "availability", "value": "99.96%", "delta": "+0.02%", "label": "过去 30 天",
		})},
		{"stat", "指标卡", demoNode("stat", map[string]any{"label": "本月营收", "value": "¥128,430", "delta": "+12.4%"})},
		{"badge", "标签", demoNode("badge", map[string]any{"label": "已发布", "tone": "success"})},
		{"progress", "进度", demoNode("progress", map[string]any{"label": "季度目标", "value": 82.0})},
		{"list", "列表", demoNode("list", map[string]any{"items": []any{"直营 612 单", "分销 301 单", "线下 111 单"}})},
		{"keyvalue", "键值", demoNode("keyvalue", map[string]any{"pairs": []any{
			map[string]any{"key": "负责人", "value": "林舟"},
			map[string]any{"key": "版本", "value": "v2.4.0"},
		}})},
		{"callout", "强调块", demoNode("callout", map[string]any{"tone": "warning", "title": "口径已变更", "content": "分销自 12 月起并入直营统计。"})},
		{"steps", "步骤", demoNode("steps", map[string]any{"current": 2.0, "steps": []any{"设计", "开发", "灰度", "全量"}})},
		{"timeline", "时间线", demoNode("timeline", map[string]any{"items": []any{
			map[string]any{"title": "需求确认", "time": "12-01 10:20", "desc": "三个渠道口径对齐"},
			map[string]any{"title": "灰度发布", "time": "12-03 18:00"},
		}})},
		{"blocks", "色块图解", demoNode("blocks", map[string]any{"rows": []any{
			map[string]any{"cells": []any{"0", "1", "2", "3"}},
			map[string]any{"cells": []any{"4", "5"}},
		}})},
		{"avatar", "头像", demoNode("avatar", map[string]any{"name": "林舟"})},
		{"icon", "图标", demoNode("icon", map[string]any{"name": "clock"})},
	}
}

// TestComponentPreviews writes one PNG per component for the comparison page.
// It skips unless MYGO_GENUI_PREVIEWS names the output directory.
func TestComponentPreviews(t *testing.T) {
	dir := os.Getenv("MYGO_GENUI_PREVIEWS")
	if dir == "" {
		t.Skip("set MYGO_GENUI_PREVIEWS to write per-component previews")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, testCase := range previewCases() {
		spec := Spec{Title: "", Items: []Node{testCase.Node}}
		img := ui.Render(func(c *ui.Context) {
			ui.Column(c).FillWidth().Padding(12).Background(c.Theme().Background).Children(func() {
				Render(c, spec, Options{})
			})
		}, 360, 150, 2)
		file, err := os.Create(filepath.Join(dir, testCase.Type+".png"))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(file, img); err != nil {
			file.Close()
			t.Fatal(err)
		}
		file.Close()
	}
}
