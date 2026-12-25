package genui

// DemoSpec is the showcase surface: one component of every implemented type,
// in the order the plugin's compare window reads them. The browser
// implementation (omdsh-dev/dsh-genui) renders the same JSON.
func DemoSpec() Spec {
	return Spec{
		Title: "订单结构 · 本期",
		Items: []Node{
			demoNode("hero", map[string]any{
				"eyebrow": "availability", "value": "99.96%", "label": "过去 30 天",
				"delta": "+0.02%", "subtitle": "全区域 · 每分钟采样",
			}),
			demoNode("row", map[string]any{
				"items": []any{
					demoNode("col", map[string]any{"items": []any{
						demoNode("stat", map[string]any{"label": "本月营收", "value": "¥128,430", "delta": "+12.4%"}),
					}}),
					demoNode("col", map[string]any{"items": []any{
						demoNode("stat", map[string]any{"label": "完成订单", "value": "1,024", "delta": "-3.1%"}),
					}}),
				},
			}),
			demoNode("row", map[string]any{
				"items": []any{
					demoNode("badge", map[string]any{"label": "已发布", "tone": "success"}),
					demoNode("badge", map[string]any{"label": "待审核", "tone": "warning"}),
					demoNode("badge", map[string]any{"label": "失败", "tone": "danger"}),
				},
			}),
			demoNode("progress", map[string]any{"label": "季度目标", "value": 82.0}),
			demoNode("divider", map[string]any{"label": "渠道明细"}),
			demoNode("card", map[string]any{
				"title": "直营占比 60%",
				"items": []any{
					demoNode("list", map[string]any{"items": []any{"直营 612 单", "分销 301 单", "线下 111 单"}}),
				},
			}),
			demoNode("keyvalue", map[string]any{
				"pairs": []any{
					map[string]any{"key": "负责人", "value": "林舟"},
					map[string]any{"key": "上线时间", "value": "2026-12-01"},
					map[string]any{"key": "版本", "value": "v2.4.0"},
				},
			}),
			demoNode("callout", map[string]any{"tone": "warning", "title": "口径已变更", "content": "分销自 12 月起并入直营统计。"}),
			demoNode("steps", map[string]any{"current": 2.0, "steps": []any{"设计", "开发", "灰度", "全量"}}),
			demoNode("timeline", map[string]any{
				"items": []any{
					map[string]any{"title": "需求确认", "time": "12-01 10:20", "desc": "三个渠道口径对齐"},
					map[string]any{"title": "灰度发布", "time": "12-03 18:00", "desc": "华东 10% 流量"},
				},
			}),
			demoNode("blocks", map[string]any{
				"rows": []any{
					map[string]any{"cells": []any{"0", "1", "2", "3"}},
					map[string]any{"cells": []any{"4", "5"}},
				},
				"caption": "每格代表一次合并",
			}),
		},
	}
}

// demoNode builds one node from author fields, lifting "items" into Children.
func demoNode(kind string, fields map[string]any) Node {
	if fields == nil {
		fields = map[string]any{}
	}
	fields["type"] = kind
	items, _ := fields["items"].([]any)
	children := make([]Node, 0, len(items))
	for _, item := range items {
		switch value := item.(type) {
		case Node:
			children = append(children, value)
		case map[string]any:
			children = append(children, demoNodeFromMap(value))
		}
	}
	return Node{Type: kind, Fields: fields, Items: children}
}

func demoNodeFromMap(fields map[string]any) Node {
	kind, _ := fields["type"].(string)
	return demoNode(kind, fields)
}
