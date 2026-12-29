package app

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"dsh-mygo/internal/core/workspace"
	"dsh-mygo/internal/host/dsh"
)

// sessionStateVersion is the pinned-order format this client writes. Files
// without it are the older pin set: an array with no meaningful order, which
// loadSessionState reads and then lets the current session list order on its
// next sidebar frame.
const sessionStateVersion = 2

// The sidebar keeps four pieces of per-Session state that DSH itself owns
// elsewhere (the Workspace service's pinnedSessionIds/archivedSessionIds, the
// Session display title and its per-Workspace manual order, ui-workspace
// index.ts): this desktop's native session list has no workspace service, so it
// keeps its own replica in the application state directory next to
// workspace.json and client-preferences.json. A DSH upgrade or another client
// never rewrites it. PinnedSessions is an ordered array: the newest pin leads
// the pinned section, as the official workspace service fronts a pinned Session
// in its accounts' saved order (pin-order.ts). SessionOrders is each
// Workspace's drag order, keyed by its path (WorkspaceBrowser.tsx
// sessionOrderByAccount + setSessionOrder).
type sessionStateFile struct {
	Version          int                 `json:"version,omitempty"`
	PinnedSessions   []string            `json:"pinnedSessions"`
	ArchivedSessions []string            `json:"archivedSessions"`
	SessionNames     map[string]string   `json:"sessionNames"`
	SessionOrders    map[string][]string `json:"sessionOrders,omitempty"`
	// WorkspaceSort is read for documents written before orderBy was added.
	WorkspaceSort  string          `json:"workspaceSort,omitempty"`
	GroupBy        string          `json:"groupBy"`
	OrderBy        string          `json:"orderBy"`
	ArchivedFilter string          `json:"archivedFilter"`
	GroupExpansion map[string]bool `json:"groupExpansion,omitempty"`
}

func (a *desktop) sessionStatePath() string {
	return filepath.Join(a.sessionDataRoot(), "session-state.json")
}

// sessionStateDocument snapshots the interaction maps in a deterministic form:
// the pinned array keeps the sidebar's order, every other ID list is sorted and
// encoding/json orders map keys, so an unchanged state always produces the same
// bytes. A pin the order slice does not know yet (a state set by a caller, or
// one loaded from an older file) goes last in sorted order until the next
// sidebar frame adopts it.
func (a *desktop) sessionStateDocument() sessionStateFile {
	document := sessionStateFile{
		Version:          sessionStateVersion,
		PinnedSessions:   make([]string, 0, len(a.pinnedSessions)),
		ArchivedSessions: make([]string, 0, len(a.archivedSessions)),
		SessionNames:     make(map[string]string, len(a.sessionNames)),
	}
	if len(a.sessionOrders) > 0 {
		document.SessionOrders = make(map[string][]string, len(a.sessionOrders))
		for path, order := range a.sessionOrders {
			if path == "" {
				continue
			}
			kept := make([]string, 0, len(order))
			seen := make(map[string]bool, len(order))
			for _, id := range order {
				if id == "" || seen[id] {
					continue
				}
				seen[id] = true
				kept = append(kept, id)
			}
			if len(kept) > 0 {
				document.SessionOrders[path] = kept
			}
		}
	}
	seen := make(map[string]bool, len(a.pinnedSessions))
	for _, id := range a.pinnedOrder {
		if id != "" && a.pinnedSessions[id] && !seen[id] {
			document.PinnedSessions = append(document.PinnedSessions, id)
			seen[id] = true
		}
	}
	var unlisted []string
	for id, pinned := range a.pinnedSessions {
		if pinned && id != "" && !seen[id] {
			unlisted = append(unlisted, id)
		}
	}
	sort.Strings(unlisted)
	document.PinnedSessions = append(document.PinnedSessions, unlisted...)
	for id, archived := range a.archivedSessions {
		if archived && id != "" {
			document.ArchivedSessions = append(document.ArchivedSessions, id)
		}
	}
	for id, name := range a.sessionNames {
		if id != "" && name != "" {
			document.SessionNames[id] = name
		}
	}
	sort.Strings(document.ArchivedSessions)
	document.GroupBy = a.workspaceViewGroupBy()
	document.OrderBy = a.workspaceViewOrderBy()
	document.ArchivedFilter = a.workspaceViewArchivedFilter()
	document.GroupExpansion = a.workspaceViewExpansion()
	return document
}

// loadSessionState reads the saved document once per process. A missing file is
// the empty state; a malformed or unreadable file is reported and ignored
// instead of resetting or rewriting it. The maps being non-nil is the loaded
// marker, so every render path can call this cheaply.
func (a *desktop) loadSessionState() {
	if a.pinnedSessions != nil || a.archivedSessions != nil || a.sessionNames != nil || a.sessionOrders != nil {
		return
	}
	a.pinnedSessions = map[string]bool{}
	a.archivedSessions = map[string]bool{}
	a.sessionNames = map[string]string{}
	a.sessionOrders = map[string][]string{}
	if a.stateDir == "" {
		return
	}
	data, err := os.ReadFile(a.sessionStatePath())
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	if err != nil {
		a.notice = "读取会话状态失败。" + err.Error()
		return
	}
	var saved sessionStateFile
	if err := json.Unmarshal(data, &saved); err != nil {
		a.notice = "会话状态文件格式无效，已忽略。"
		return
	}
	for _, id := range saved.PinnedSessions {
		if id != "" && !a.pinnedSessions[id] {
			a.pinnedSessions[id] = true
			a.pinnedOrder = append(a.pinnedOrder, id)
		}
	}
	// The older file stored the pin set as a sorted array, with no order of its
	// own. Drop that order and let the current session list supply it on the
	// next sidebar frame (ensurePinnedOrder), without losing the membership.
	if saved.Version < sessionStateVersion {
		a.pinnedOrder = a.pinnedOrder[:0]
	}
	for _, id := range saved.ArchivedSessions {
		if id != "" {
			a.archivedSessions[id] = true
		}
	}
	for id, name := range saved.SessionNames {
		if id != "" && name != "" {
			a.sessionNames[id] = name
		}
	}
	a.workspaceSort = "updated"
	if saved.OrderBy == "manual" || saved.OrderBy == "" && saved.WorkspaceSort == "manual" {
		a.workspaceSort = "manual"
	}
	switch saved.GroupBy {
	case "workspace-tree", "flat":
		a.nativeWorkspace.sidebar.groupBy = saved.GroupBy
	}
	a.showArchived = saved.ArchivedFilter == "show" || saved.ArchivedFilter == "only"
	a.archiveOnly = saved.ArchivedFilter == "only"
	if len(saved.GroupExpansion) > 0 {
		if a.workspaceExpanded == nil {
			a.workspaceExpanded = map[string]bool{}
		}
		for path, expanded := range saved.GroupExpansion {
			if path != "" {
				a.workspaceExpanded[path] = expanded
				delete(a.workspaceCollapsed, path)
			}
		}
	}
	for path, order := range saved.SessionOrders {
		if path == "" || len(order) == 0 {
			continue
		}
		kept := make([]string, 0, len(order))
		seen := make(map[string]bool, len(order))
		for _, id := range order {
			if id == "" || seen[id] {
				continue
			}
			seen[id] = true
			kept = append(kept, id)
		}
		if len(kept) > 0 {
			a.sessionOrders[path] = kept
		}
	}
}

// saveSessionState writes the current interaction maps. Callers are the user
// gestures that change them, so a write happens once per change rather than per
// frame.
func (a *desktop) saveSessionState() {
	a.loadSessionState()
	if err := a.writeSessionState(a.sessionStateDocument()); err != nil {
		a.notice = "保存会话状态失败。" + err.Error()
		return
	}
	a.refreshNativeWorkspaces()
}

// Never truncate the last good pin, archive and rename snapshot on a failed write.
func (a *desktop) writeSessionState(document sessionStateFile) error {
	if a.stateDir == "" {
		return nil
	}
	data, err := json.MarshalIndent(document, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(a.stateDir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(a.stateDir, ".session-state-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err = tmp.Write(append(data, '\n')); err == nil {
		err = tmp.Sync()
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), a.sessionStatePath())
}

// setSessionPinned records one pin gesture and saves it. A newly pinned Session
// joins the front of the pinned section, and unpinning removes it; the sidebar
// orders the section by this slice (ensurePinnedOrder), so a restart keeps the
// order the user made. The official workspace service fronts a pinned Session in
// its accounts' saved order in the same way (pin-order.ts), while this client's
// single list keeps one order.
func (a *desktop) setSessionPinned(id string, pinned bool) {
	a.existsOrInitSessionState()
	if id == "" {
		return
	}
	if pinned {
		a.pinnedSessions[id] = true
		a.removePinnedOrder(id)
		a.pinnedOrder = append([]string{id}, a.pinnedOrder...)
		if a.workspaceSort == "manual" {
			a.pinWorkspaceViewOrders(id)
		}
	} else {
		delete(a.pinnedSessions, id)
		a.removePinnedOrder(id)
	}
	a.saveSessionState()
}

// setWorkspaceSort snapshots every browser account when entering Manual and
// clears all saved layouts when returning to Updated (stores.ts setOrderBy).
func (a *desktop) setWorkspaceSort(mode string) {
	a.loadSessionState()
	if mode != "manual" {
		mode = "updated"
	}
	if mode == a.workspaceViewOrderBy() {
		return
	}
	if mode == "manual" {
		a.freezeManualSessionOrder()
	} else {
		a.sessionOrders = map[string][]string{}
	}
	a.workspaceSort = mode
	a.saveSessionState()
}

func (a *desktop) freezeManualSessionOrder() {
	a.sessionOrders = a.workspaceViewInitialOrders()
}

// unpinSession drops a Session's pin without saving; archiving clears the pin
// and unarchiving does not restore it (official workspace README:66).
func (a *desktop) unpinSession(id string) {
	if id == "" {
		return
	}
	if a.pinnedSessions != nil {
		delete(a.pinnedSessions, id)
	}
	a.removePinnedOrder(id)
}

// removePinnedOrder drops id from the saved pin order, keeping the order of the
// rest.
func (a *desktop) removePinnedOrder(id string) {
	if len(a.pinnedOrder) == 0 {
		return
	}
	kept := a.pinnedOrder[:0]
	for _, existing := range a.pinnedOrder {
		if existing != id {
			kept = append(kept, existing)
		}
	}
	a.pinnedOrder = kept
}

// ensurePinnedOrder reconciles the saved order with the pin set and the Session
// list this frame shows: stale ids leave, and a pin the order does not know yet
// (an older file, or a test that set the map directly) joins in list order. The
// pinned section sorts by this slice, so the order survives both reloads and a
// list that arrives after the state file.
func (a *desktop) ensurePinnedOrder(sessions []dsh.Session) {
	seen := make(map[string]bool, len(a.pinnedSessions))
	order := make([]string, 0, len(a.pinnedSessions))
	for _, id := range a.pinnedOrder {
		if id == "" || seen[id] || !a.pinnedSessions[id] {
			continue
		}
		seen[id] = true
		order = append(order, id)
	}
	for _, session := range sessions {
		id := session.ID
		if id == "" || seen[id] || !a.pinnedSessions[id] {
			continue
		}
		seen[id] = true
		order = append(order, id)
	}
	// A pinned Session outside this group (another Workspace, or a row not yet
	// listed) keeps a place after the ones this group knows, sorted so an
	// unchanged state stays deterministic until a later group supplies it.
	var unlisted []string
	for id, pinned := range a.pinnedSessions {
		if pinned && id != "" && !seen[id] {
			unlisted = append(unlisted, id)
		}
	}
	sort.Strings(unlisted)
	a.pinnedOrder = append(order, unlisted...)
}

// An observed idle status is distinct from a row we have never followed.
// Until the first live status, use the Host's catalog state.
func (a *desktop) sessionRowRunning(row dsh.Session) bool {
	if running, observed := a.running[row.ID]; observed {
		return running
	}
	return row.State == "running"
}

func (a *desktop) sessionDisplayTitle(id, title string) string {
	if name := a.sessionNames[id]; name != "" {
		return name
	}
	return sessionTitle(title)
}

// titleNeedsSessionRowFallback reports whether the Host-open title is missing
// or only the untitled placeholder, so the known Session-list title should win.
func titleNeedsSessionRowFallback(title string) bool {
	title = strings.TrimSpace(title)
	return title == "" || title == sessionTitle("")
}

// markSessionRead acknowledges one Session's visible content, which is the
// official rule for clearing the unread completion reminder (Rows.tsx clears it
// once the row's content is opened, not only when the next turn starts).
func (a *desktop) markSessionRead(id string) {
	if id == "" {
		return
	}
	delete(a.completedSessions, id)
	delete(a.failedSessions, id)
	a.sessionAlerts.dismiss(id)
}

// subagentOrigin is the runtime's mark on a Session another Session created
// (dsh.Session.Origin); the official browser never lists such a row at the top
// level (tree.ts sessionVisible filters `origin === 'subagent'`).
const subagentOrigin = "subagent"

// orderedProjects is the sidebar's workspace order. The open project leads
// because it is the one being used now; the rest follow the most recent session
// in each workspace, so the workspace touched last comes next. Manual order
// leaves the saved order alone.
func (a *desktop) orderedProjects() []workspace.Project {
	if a.workspaceSort == "manual" || len(a.projects) < 2 {
		return a.projects
	}
	ordered := append([]workspace.Project(nil), a.projects...)
	lastActive := func(project workspace.Project) int64 {
		sessions := a.workspaceSessions[project.Path]
		if project.Path == a.project.Path && a.sessions != nil {
			sessions = a.sessions
		}
		best := int64(0)
		for _, session := range sessions {
			if session.Origin == subagentOrigin {
				continue
			}
			if session.UpdatedAt > best {
				best = session.UpdatedAt
			}
		}
		return best
	}
	sort.SliceStable(ordered, func(i, j int) bool {
		openI, openJ := ordered[i].Path == a.project.Path, ordered[j].Path == a.project.Path
		if openI != openJ {
			return openI
		}
		return lastActive(ordered[i]) > lastActive(ordered[j])
	})
	return ordered
}

// sidebarSessions is one workspace group's visible rows in the official order.
// Rows hidden: subagent children, archived rows unless the view options show
// them, and rows outside the search query. Order: pinned rows lead the section
// in the saved pin order (newest pin first, as official pin writes front the
// pinned Session), and an archived row never leads (tree.ts sectionMembers,
// sessionNode: pinned is the pin set minus the archive set). In Manual order the
// other rows follow this Workspace's saved drag order, with rows the order does
// not know yet (a Session created since the last drag) after it by recency
// (tree.ts reconcileManualOrder: saved entries keep their relative order, new
// ordinary members follow by recency). The default view orders every row by
// recency instead.
func (a *desktop) sidebarSessions(path string, sessions []dsh.Session, projectTitle string) []dsh.Session {
	query := strings.ToLower(a.workspaceQuery)
	projectMatches := query != "" && strings.Contains(strings.ToLower(projectTitle), query)
	visible := make([]dsh.Session, 0, len(sessions))
	for _, session := range sessions {
		if session.Origin == subagentOrigin {
			continue
		}
		if a.archivedSessions[session.ID] && !a.showArchived {
			continue
		}
		if a.archiveOnly && !a.archivedSessions[session.ID] {
			continue
		}
		if query != "" && !projectMatches && !strings.Contains(strings.ToLower(a.sessionDisplayTitle(session.ID, session.Title)), query) {
			continue
		}
		visible = append(visible, session)
	}
	leads := func(session dsh.Session) bool {
		return a.pinnedSessions[session.ID] && !a.archivedSessions[session.ID]
	}
	// A manual account keeps its saved pinned partition. Older documents that
	// predate per-account pin positions keep the saved global pin order.
	a.ensurePinnedOrder(sessions)
	rank := make(map[string]int, len(a.pinnedOrder))
	for i, id := range a.pinnedOrder {
		rank[id] = i
	}
	var manual map[string]int
	if a.workspaceSort == "manual" {
		manual = a.manualSessionRanks(path, visible, leads)
	}
	sort.SliceStable(visible, func(i, j int) bool {
		pinnedI, pinnedJ := leads(visible[i]), leads(visible[j])
		if pinnedI != pinnedJ {
			return pinnedI
		}
		if pinnedI {
			if a.workspaceSort != "manual" {
				if visible[i].UpdatedAt == visible[j].UpdatedAt {
					return visible[i].ID < visible[j].ID
				}
				return visible[i].UpdatedAt > visible[j].UpdatedAt
			}
			if len(a.sessionOrders[path]) > 0 {
				return manual[visible[i].ID] < manual[visible[j].ID]
			}
			ri, iok := rank[visible[i].ID]
			rj, jok := rank[visible[j].ID]
			switch {
			case iok && jok:
				return ri < rj
			case iok != jok:
				// A pin the order has not adopted yet follows the listed ones.
				return iok
			}
			return false
		}
		if manual != nil {
			ri, iok := manual[visible[i].ID]
			rj, jok := manual[visible[j].ID]
			switch {
			case iok && jok:
				return ri < rj
			case iok != jok:
				return iok
			}
			return false
		}
		// 'updated' orders the whole section by recency before the pinned
		// partition moves, so each partition keeps that recency order.
		if visible[i].UpdatedAt == visible[j].UpdatedAt {
			return visible[i].ID < visible[j].ID
		}
		return visible[i].UpdatedAt > visible[j].UpdatedAt
	})
	return visible
}

// manualSessionRanks keeps saved account positions, prepends previously unknown
// pins, then appends missing ordinary rows and archives by recency.
func (a *desktop) manualSessionRanks(path string, visible []dsh.Session, leads func(dsh.Session) bool) map[string]int {
	ranks := make(map[string]int, len(visible))
	next := 0
	saved := make(map[string]bool, len(a.sessionOrders[path]))
	for _, id := range a.sessionOrders[path] {
		saved[id] = true
	}
	for _, id := range a.pinnedOrder {
		if saved[id] {
			continue
		}
		for _, session := range visible {
			if session.ID == id && leads(session) {
				ranks[id] = next
				next++
				break
			}
		}
	}
	for _, id := range a.sessionOrders[path] {
		if _, known := ranks[id]; known {
			continue
		}
		ranks[id] = next
		next++
	}
	missing := make([]dsh.Session, 0, len(visible))
	for _, session := range visible {
		if leads(session) {
			continue
		}
		if _, known := ranks[session.ID]; !known {
			missing = append(missing, session)
		}
	}
	sort.SliceStable(missing, func(i, j int) bool {
		archivedI, archivedJ := a.archivedSessions[missing[i].ID], a.archivedSessions[missing[j].ID]
		if archivedI != archivedJ {
			return !archivedI
		}
		if missing[i].UpdatedAt == missing[j].UpdatedAt {
			return missing[i].ID < missing[j].ID
		}
		return missing[i].UpdatedAt > missing[j].UpdatedAt
	})
	for _, session := range missing {
		ranks[session.ID] = next
		next++
	}
	return ranks
}

// runningSubagents is the official Rows.tsx runningSubagentCount for one listed
// Session: direct children whose own Agent is running. A Session summary from a
// runtime without the subagent fields reports zero.
func (a *desktop) runningSubagents(session dsh.Session) int {
	return max(0, session.RunningSubagentCount)
}

// displayedSubagentActivity is the running child set whose result the last
// session list already reflected. The window is a singleton, so this render
// cache has no second owner to share it with.
var displayedSubagentActivity string

// lastSubagentBadgeRefresh bounds how often a live child transition asks for a
// fresh session list; starts and stops arrive in bursts during one turn.
var lastSubagentBadgeRefresh time.Time

// subagentActivitySignature names the running Sessions other than the open one.
// A direct child's own status events change this set before the parent's next
// list refresh, and the badge counts come from that list.
func (a *desktop) subagentActivitySignature() string {
	var ids []string
	for id, running := range a.running {
		if running && id != "" && id != a.sessionID {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return ""
	}
	sort.Strings(ids)
	return strings.Join(ids, "\x00")
}

// refreshSubagentBadges reloads the session list when a child's live running
// state moved away from the last list; that is what keeps the badge current
// while a parent turn is still open. It issues at most one list per cooldown.
func (a *desktop) refreshSubagentBadges() {
	if a.client == nil || a.opening {
		return
	}
	signature := a.subagentActivitySignature()
	if signature == displayedSubagentActivity {
		return
	}
	if !lastSubagentBadgeRefresh.IsZero() && time.Since(lastSubagentBadgeRefresh) < 500*time.Millisecond {
		return
	}
	displayedSubagentActivity, lastSubagentBadgeRefresh = signature, time.Now()
	a.refreshSessionList()
}
