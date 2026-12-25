package app

import (
	"fmt"
	"sort"
	"strings"

	"dsh-mygo/internal/importer"
)

// The import picker's sort modes. The mode decides the order of the session
// rows and of the workspaces above them, and which fact the row's right column
// shows: the name mode shows how large the session is, the two time modes show
// the time they name.
const (
	importSortName       = "name"
	importSortCreated    = "created"
	importSortInteracted = "interacted"
)

// importSortModes lists the modes in the order the picker offers them.
var importSortModes = []string{importSortName, importSortCreated, importSortInteracted}

// importSizeLabel renders a log's size the way a picker reader compares it: one
// decimal above a megabyte, whole kilobytes below it.
func importSizeLabel(bytes int64) string {
	switch {
	case bytes <= 0:
		return "0 KB"
	case bytes >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(bytes)/(1<<20))
	default:
		return fmt.Sprintf("%d KB", (bytes+(1<<10)-1)/(1<<10))
	}
}

// importSessionRow is one session as the picker draws it: the session, what its
// header said when that is known, where it sits in the agent hierarchy, and the
// sessions it spawned. A spawned session is never ticked on its own: selecting
// the row it belongs to selects it too.
type importSessionRow struct {
	Session     importer.Session
	Info        importer.SessionInfo
	Known       bool
	Depth       int
	Children    int
	Collapsed   bool
	Descendants []string
}

// sessionTitleLabel is the label a row shows: the session's own title, else the
// short id.
func importSessionLabel(session importer.Session, info importer.SessionInfo, known bool) string {
	if known && info.Title != "" {
		return info.Title
	}
	if len(session.ID) > 8 {
		return session.ID[:8]
	}
	return session.ID
}

// importSessionDetail is the row's right column in the given mode.
func importSessionDetail(session importer.Session, info importer.SessionInfo, known bool, mode string) string {
	switch mode {
	case importSortName:
		return importSizeLabel(session.Bytes)
	case importSortCreated:
		if known && !info.Header.CreatedAt.IsZero() {
			return info.Header.CreatedAt.Format("01-02 15:04")
		}
		return session.Modified.Format("01-02 15:04")
	default:
		return session.Modified.Format("01-02 15:04")
	}
}

// importSessionRank orders two sessions of one workspace in the mode. Ties fall
// back to the label so a re-render never reshuffles equal rows.
func importSessionRank(left, right importer.Session, leftInfo, rightInfo importer.SessionInfo, leftKnown, rightKnown bool, mode string) bool {
	switch mode {
	case importSortName:
		leftLabel := strings.ToLower(importSessionLabel(left, leftInfo, leftKnown))
		rightLabel := strings.ToLower(importSessionLabel(right, rightInfo, rightKnown))
		if leftLabel != rightLabel {
			return leftLabel < rightLabel
		}
	case importSortCreated:
		leftAt := leftInfo.Header.CreatedAt
		if !leftKnown || leftAt.IsZero() {
			leftAt = left.Modified
		}
		rightAt := rightInfo.Header.CreatedAt
		if !rightKnown || rightAt.IsZero() {
			rightAt = right.Modified
		}
		if !leftAt.Equal(rightAt) {
			return leftAt.After(rightAt)
		}
	default:
		if !left.Modified.Equal(right.Modified) {
			return left.Modified.After(right.Modified)
		}
	}
	return left.ID < right.ID
}

// sessionParent is the parent id a session declares, when that parent is in the
// same workspace. A parent elsewhere cannot be drawn above the row, so the
// session stays a root instead of vanishing under a row nobody shows.
func sessionParent(session importer.Session, info importer.SessionInfo, known bool, byID map[string]importer.Session) string {
	if !known {
		return ""
	}
	parent := strings.TrimSpace(info.Header.Parent)
	if parent == "" || parent == session.ID {
		return ""
	}
	if _, ok := byID[parent]; !ok {
		return ""
	}
	return parent
}

// sessionParentLoops reports whether following the declared parents from id
// comes back to id. Two sessions that name each other are drawn as roots rather
// than dropped from a walk that would never reach them.
func sessionParentLoops(id string, parentOf map[string]string) bool {
	seen := map[string]bool{}
	for current := parentOf[id]; current != ""; current = parentOf[current] {
		if current == id || seen[current] {
			return true
		}
		seen[current] = true
	}
	return false
}

// importSessionRows lays a workspace out in display order: top-level sessions
// sorted by the mode, then the sessions each one spawned, indented under it.
func (a *desktop) importSessionRows(workspace importer.Workspace, infos map[string]importer.SessionInfo) []importSessionRow {
	byID := make(map[string]importer.Session, len(workspace.Sessions))
	for _, session := range workspace.Sessions {
		byID[session.ID] = session
	}
	parentOf := make(map[string]string, len(workspace.Sessions))
	for _, session := range workspace.Sessions {
		info, known := infos[session.Log]
		if parent := sessionParent(session, info, known, byID); parent != "" {
			parentOf[session.ID] = parent
		}
	}
	children := make(map[string][]importer.Session, len(workspace.Sessions))
	roots := make([]importer.Session, 0, len(workspace.Sessions))
	for _, session := range workspace.Sessions {
		parent := parentOf[session.ID]
		if parent != "" && sessionParentLoops(session.ID, parentOf) {
			parent = ""
		}
		if parent == "" {
			roots = append(roots, session)
			continue
		}
		children[parent] = append(children[parent], session)
	}
	mode := a.importSortMode()
	rank := func(list []importer.Session) {
		sort.SliceStable(list, func(i, j int) bool {
			leftInfo, leftKnown := infos[list[i].Log]
			rightInfo, rightKnown := infos[list[j].Log]
			return importSessionRank(list[i], list[j], leftInfo, rightInfo, leftKnown, rightKnown, mode)
		})
	}
	rank(roots)
	for id := range children {
		rank(children[id])
	}

	// allLogs is every session a row owns, collapsed or not: selecting a parent
	// imports the sessions it spawned even when they are hidden under it.
	var allLogs func(list []importer.Session) []string
	allLogs = func(list []importer.Session) []string {
		var logs []string
		for _, session := range list {
			logs = append(logs, session.Log)
			logs = append(logs, allLogs(children[session.ID])...)
		}
		return logs
	}

	rows := make([]importSessionRow, 0, len(workspace.Sessions))
	var walk func(list []importer.Session, depth int)
	walk = func(list []importer.Session, depth int) {
		for _, session := range list {
			info, known := infos[session.Log]
			kids := children[session.ID]
			collapsed := len(kids) > 0 && a.importExpanded[importChildrenKey(session.ID)]
			rows = append(rows, importSessionRow{
				Session: session, Info: info, Known: known,
				Depth: depth, Children: len(kids), Collapsed: collapsed,
				Descendants: allLogs(kids),
			})
			if len(kids) > 0 && !collapsed {
				walk(kids, depth+1)
			}
		}
	}
	walk(roots, 0)
	return rows
}

// importRowSelection is the set of logs one row's checkbox speaks for: the
// session and every session it spawned. The row shows that set's state, so a
// parent reads as all / some / none of its tree, and ticking a subagent on its
// own selects only that subagent and whatever it spawned.
func importRowSelection(row importSessionRow) []string {
	logs := make([]string, 0, 1+len(row.Descendants))
	logs = append(logs, row.Session.Log)
	return append(logs, row.Descendants...)
}

// importChildrenKey keys the open state of one session's spawned children in the
// picker's expansion map. Closed unless the user opened it.
func importChildrenKey(id string) string { return "children:" + id }

// importSortMode is the picker's current mode, defaulting to interaction time:
// the session someone is most likely to want is the one they used last.
func (a *desktop) importSortMode() string {
	switch a.importSort {
	case importSortName, importSortCreated, importSortInteracted:
		return a.importSort
	default:
		return importSortInteracted
	}
}

// importWorkspaceOrder sorts the workspaces of a home in the picker's mode. A
// workspace's own time is the newest among the sessions it holds, so the mode
// means the same thing one level up.
func importWorkspaceOrder(workspaces []importer.Workspace, infos map[string]map[string]importer.SessionInfo, home string, mode string) []importer.Workspace {
	ordered := make([]importer.Workspace, len(workspaces))
	copy(ordered, workspaces)
	newest := func(workspace importer.Workspace, created bool) (newest int64) {
		known := infos[importWorkspaceKey(home, workspace.Key)]
		for _, session := range workspace.Sessions {
			var value int64
			if info, ok := known[session.Log]; ok && created && !info.Header.CreatedAt.IsZero() {
				value = info.Header.CreatedAt.UnixMilli()
			} else {
				value = session.Modified.UnixMilli()
			}
			if value > newest {
				newest = value
			}
		}
		return newest
	}
	sort.SliceStable(ordered, func(i, j int) bool {
		switch mode {
		case importSortName:
			if ordered[i].Label != ordered[j].Label {
				return strings.ToLower(ordered[i].Label) < strings.ToLower(ordered[j].Label)
			}
		case importSortCreated:
			left, right := newest(ordered[i], true), newest(ordered[j], true)
			if left != right {
				return left > right
			}
		default:
			left, right := newest(ordered[i], false), newest(ordered[j], false)
			if left != right {
				return left > right
			}
		}
		return ordered[i].Key < ordered[j].Key
	})
	return ordered
}
