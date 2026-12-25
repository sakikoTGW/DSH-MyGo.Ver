package genui

import (
	"encoding/json"
)

// MergePanelSpecs follows the official shared/panel-merge.ts contract. Two
// single-tabs roots merge by label; every other combination appends root items.
// It never mutates either input (Node.Fields is otherwise a shared map).
func MergePanelSpecs(previous *Spec, next Spec) Spec {
	if previous == nil || len(previous.Items) == 0 && len(previous.Computed) == 0 {
		return clonePanelSpec(next)
	}
	base := clonePanelSpec(*previous)
	next = clonePanelSpec(next)
	if base.Title == "" {
		base.Title = next.Title
	}
	base.Computed = append(base.Computed, next.Computed...)
	previousTabs, previousIsTabs := panelTabs(base)
	nextTabs, nextIsTabs := panelTabs(next)
	if previousIsTabs && nextIsTabs {
		tabs := make([]any, 0, len(previousTabs)+len(nextTabs))
		indices := make(map[string]int, len(previousTabs)+len(nextTabs))
		add := func(tab Node) {
			label := tab.String("label")
			children := controlsChildren(tab)
			if index, exists := indices[label]; exists {
				record := tabs[index].(map[string]any)
				record["items"] = append(record["items"].([]Node), children...)
				return
			}
			indices[label] = len(tabs)
			tabs = append(tabs, map[string]any{"label": label, "items": append([]Node{}, children...)})
		}
		for _, tab := range previousTabs {
			label := tab.String("label")
			items := append([]Node{}, controlsChildren(tab)...)
			if index, exists := indices[label]; exists {
				tabs[index] = map[string]any{"label": label, "items": items}
			} else {
				indices[label] = len(tabs)
				tabs = append(tabs, map[string]any{"label": label, "items": items})
			}
		}
		for _, tab := range nextTabs {
			add(tab)
		}
		base.Items = []Node{{Type: "tabs", Fields: map[string]any{"type": "tabs", "tabs": tabs}}}
		return base
	}
	base.Items = append(base.Items, next.Items...)
	return base
}

func panelTabs(spec Spec) ([]Node, bool) {
	if len(spec.Items) != 1 || spec.Items[0].Type != "tabs" {
		return nil, false
	}
	node := spec.Items[0]
	switch node.Fields["tabs"].(type) {
	case []any, []Node:
		return node.Objects("tabs"), true
	default:
		return nil, false
	}
}

func clonePanelSpec(spec Spec) Spec {
	// Use the existing Node JSON boundary so Fields, nested tab records, Raw,
	// computed formats and typed child lists cannot alias the author's source.
	data, err := json.Marshal(spec)
	if err != nil {
		return Spec{}
	}
	var copy Spec
	if json.Unmarshal(data, &copy) != nil {
		return Spec{}
	}
	return copy
}

// CountPanelNodes counts the same rendered nodes as the official panel budget:
// layout children, tabs, accordion panels, typed list items and reachable table
// details count; file-tree and other component data records do not. A positive
// cap bounds traversal, so callers can stop after discovering the first excess.
func CountPanelNodes(spec Spec, cap int) int {
	count := 0
	var walk func([]Node)
	walk = func(nodes []Node) {
		for _, node := range nodes {
			if cap > 0 && count >= cap {
				return
			}
			count++
			switch node.Type {
			case "tabs":
				for _, tab := range node.Objects("tabs") {
					walk(controlsChildren(tab))
				}
			case "accordion":
				for _, section := range controlsRecords(node) {
					walk(controlsChildren(section))
				}
			case "row", "col", "grid", "card", "carousel", "popover":
				walk(node.Items)
			case "list":
				for _, child := range controlsRecords(node) {
					if child.Type != "" {
						walk([]Node{child})
					}
				}
			case "table":
				if details, ok := node.Any("details").([]any); ok {
					for _, row := range dataTableRows(node, "", -1, 0, nil) {
						if !row.group && row.index >= 0 && row.index < len(details) {
							walk(controlsNodes(details[row.index]))
						}
					}
				}
			}
		}
	}
	walk(spec.Items)
	return count
}
