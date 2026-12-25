package app

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
)

// todoItem is the argument-owned plan entry. Official:
// .research/official-022/dsh-client-ui-tool/src/client/tool/toolviews/
// todo-row.tsx:16-18,39-44. Content identifies an item because todo_write has no id.
type todoItem struct{ Content, Status string }

// todoToolItems reads a complete call's args. Malformed/partial input returns
// nil for generic fallback (todo-row.tsx:30-43); a valid empty plan is non-nil so
// details can still show removals when the call clears the previous plan.
func todoToolItems(tool *toolRecord) []todoItem {
	if tool == nil {
		return nil
	}
	var args struct {
		Todos []todoItem `json:"todos"`
	}
	if json.Unmarshal(tool.Args, &args) != nil || args.Todos == nil {
		return nil
	}
	for _, item := range args.Todos {
		if strings.TrimSpace(item.Content) == "" {
			return nil
		}
		switch item.Status {
		case "completed", "in_progress", "pending":
		default:
			return nil
		}
	}
	return args.Todos
}

// todoToolPlanSummary mirrors todo-row.tsx:44-49,67-69: completed/total, the
// first active task, and +N for other parallel active tasks, in argument order.
func todoToolPlanSummary(items []todoItem) string {
	done, active := 0, 0
	current := ""
	for _, item := range items {
		switch item.Status {
		case "completed":
			done++
		case "in_progress":
			if active == 0 {
				current = item.Content
			}
			active++
		}
	}
	summary := strconv.Itoa(done) + "/" + strconv.Itoa(len(items))
	if active > 0 {
		summary += " · " + current
	}
	if active > 1 {
		summary += " · +" + strconv.Itoa(active-1)
	}
	return summary
}

// todoToolChange is one visible update, not an item in the complete plan.
// todo-row.tsx:54-56,68,72 passes a call-specific historical diff into ToolRow.
type todoToolChange struct {
	Kind string
	Item todoItem
}

// todoToolChanges compares against the previous call, preserving current order
// and appending removals in baseline order. Match unchanged occurrences first
// so repeated content and a pure reorder do not invent completion/reopen pairs.
// Status-only progress changes remain visible as in_progress/pending updates.
func todoToolChanges(items, baseline []todoItem) []todoToolChange {
	matches := make([]int, len(items))
	used := make([]bool, len(baseline))
	for i, item := range items {
		matches[i] = -1
		for j, previous := range baseline {
			if !used[j] && item == previous {
				matches[i], used[j] = j, true
				break
			}
		}
	}
	var changes []todoToolChange
	for i, item := range items {
		if matches[i] >= 0 {
			continue
		}
		match := -1
		for j, previous := range baseline {
			if !used[j] && item.Content == previous.Content {
				match, used[j] = j, true
				break
			}
		}
		kind := "added"
		if match >= 0 {
			switch {
			case item.Status == "completed":
				kind = "completed"
			case baseline[match].Status == "completed":
				kind = "reopened"
			default:
				kind = item.Status
			}
		}
		changes = append(changes, todoToolChange{Kind: kind, Item: item})
	}
	for i, item := range baseline {
		if !used[i] {
			changes = append(changes, todoToolChange{Kind: "removed", Item: item})
		}
	}
	return changes
}

// todoToolDetails receives the historical baseline from its caller, as
// todo-row.tsx:54-56 does. It draws only changed entries (:72), never the current
// full plan, and declines malformed or unchanged calls without adding UI nodes.
func (a *desktop) todoToolDetails(c *ui.Context, tool *toolRecord, baseline []todoItem) bool {
	items := todoToolItems(tool)
	if items == nil {
		return false
	}
	changes := todoToolChanges(items, baseline)
	if len(changes) == 0 {
		return false
	}
	dark := c.Theme().Dark
	card := ui.Column(c).FillWidth().Margin(4, 0, 4, 4).Clip().
		Border(0.5, officialBorderL1(dark)).Radius(toolCardRadius).
		Background(officialCodeBlockSurface(dark)).TextColor(toolCardSecondary(dark))
	card.Children(func() {
		for i, change := range changes {
			if i > 0 {
				ui.Box(c).FillWidth().Height(0.5).Shrink(0).Background(officialBorderL2(dark))
			}
			ui.Row(c).FillWidth().Padding(10, 14).Gap(10).AlignItems(ui.Start).Children(func() {
				label, color := "", toolCardSecondary(dark)
				switch change.Kind {
				case "added":
					label = officialStreamText(c, "新增", "Added")
				case "completed":
					label, color = officialStreamText(c, "完成", "Completed"), c.Theme().Success
				case "reopened":
					label = officialStreamText(c, "重新打开", "Reopened")
				case "removed":
					label, color = officialStreamText(c, "移除", "Removed"), c.Theme().Danger
				case "in_progress":
					label = officialStreamText(c, "进行中", "In progress")
				case "pending":
					label = officialStreamText(c, "待开始", "Pending")
				}
				appText(c, label).FontSize(12).FixedLineHeight(18).TextColor(color).Shrink(0)
				appText(c, change.Item.Content).FontSize(12).FixedLineHeight(18).
					TextColor(c.Theme().Text).Selectable().Wrap().Grow(1).MinWidth(0)
			})
		}
	})
	return true
}
