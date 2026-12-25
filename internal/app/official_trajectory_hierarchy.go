package app

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
)

const trajectorySubtoolIndent = float32(26)

// The stream's existing tree resolver owns parent-edge selection, including
// missing parents, duplicate call IDs and cycle breaking. Trajectory only adds
// presentation metadata to those resolved edges; ParentCallID alone never
// produces an indentation when the corresponding parent was not loaded.
type trajectoryToolHierarchy struct {
	depth       int
	parent      string
	ancestors   []string
	descendants []string
}

func trajectoryEventKey(event trajectoryEvent) string {
	if event.message.ID != "" {
		return "event:" + event.message.ID
	}
	return "event:" + strconv.Itoa(event.index)
}

func trajectoryToolHierarchies(groups []trajectoryGroup) map[*toolRecord]trajectoryToolHierarchy {
	var messages []transcriptMessage
	keys := map[*toolRecord]string{}
	for _, group := range groups {
		for _, event := range group.events {
			if event.message.Tool != nil {
				messages = append(messages, event.message)
				keys[event.message.Tool] = trajectoryEventKey(event)
			}
		}
	}
	result := make(map[*toolRecord]trajectoryToolHierarchy, len(messages))
	var visit func(*toolTreeNode, int, string, []string) []string
	visit = func(node *toolTreeNode, depth int, parent string, ancestors []string) []string {
		tool := node.message.Tool
		key := keys[tool]
		info := trajectoryToolHierarchy{depth: depth, parent: parent, ancestors: ancestors}
		for _, child := range node.children {
			childAncestors := append(append([]string{}, ancestors...), key)
			info.descendants = append(info.descendants, visit(child, depth+1, tool.CallID, childAncestors)...)
		}
		result[tool] = info
		return append([]string{firstNonempty(shortToolName(tool.Name), "tool")}, info.descendants...)
	}
	for _, root := range toolTreeRoots(messages) {
		visit(root, 0, "", nil)
	}
	return result
}

func trajectoryToolAncestorCollapsed(info trajectoryToolHierarchy, state *trajectoryViewState) bool {
	for _, ancestor := range info.ancestors {
		if state.collapsedCalls[ancestor] {
			return true
		}
	}
	return false
}

// Preserve the source ledger's order. A turn transition closes the current
// section; unknown-turn records can only share their immediately adjacent run.
// Independent compaction requests also delimit their own between-turn section.
func trajectorySections(events []trajectoryEvent) []trajectoryGroup {
	var groups []trajectoryGroup
	for _, event := range events {
		appendToLast := len(groups) > 0 && groups[len(groups)-1].turn == event.turn
		if appendToLast && event.turn <= 0 {
			previous := groups[len(groups)-1].events
			appendToLast = trajectoryCompactionKey(previous[len(previous)-1]) == trajectoryCompactionKey(event)
		}
		if !appendToLast {
			groups = append(groups, trajectoryGroup{turn: event.turn})
		}
		last := &groups[len(groups)-1]
		last.events = append(last.events, event)
	}
	return groups
}

func trajectoryCompactionKey(event trajectoryEvent) string {
	if event.request != nil && event.request.purpose == "compaction" {
		return event.request.key
	}
	return ""
}

func trajectorySubcallSummary(c *ui.Context, names []string) string {
	if len(names) == 0 {
		return ""
	}
	counts := map[string]int{}
	var ordered []string
	for _, name := range names {
		if counts[name] == 0 {
			ordered = append(ordered, name)
		}
		counts[name]++
	}
	for i, name := range ordered {
		if counts[name] > 1 {
			ordered[i] = fmt.Sprintf("%s ×%d", name, counts[name])
		}
	}
	return fmt.Sprintf(officialStreamText(c, "%d 个子调用：%s", "%d subcalls: %s"), len(names), strings.Join(ordered, ", "))
}
