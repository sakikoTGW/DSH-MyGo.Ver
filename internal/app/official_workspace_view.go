package app

import (
	"sort"
	"strings"
	"time"

	"dsh-mygo/internal/core/workspace"
	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

const workspaceFlatSessionOrder = "__flat_session_order__"

func (a *desktop) workspaceViewGroupBy() string {
	switch mode := a.nativeWorkspace.sidebar.groupBy; mode {
	case "workspace-tree", "flat":
		return mode
	default:
		return "workspace"
	}
}

func (a *desktop) workspaceViewOrderBy() string {
	if a.workspaceSort == "manual" {
		return "manual"
	}
	return "updated"
}

func (a *desktop) workspaceViewArchivedFilter() string {
	if a.archiveOnly {
		return "only"
	}
	if a.showArchived {
		return "show"
	}
	return "default"
}

func (a *desktop) workspaceViewTitle(c *ui.Context) string {
	if a.workspaceViewGroupBy() == "flat" {
		return officialTextFrom(c, "dsh-client-ui-workspace", "会话")
	}
	return officialTextFrom(c, "dsh-client-ui-workspace", "工作区")
}

func (a *desktop) setWorkspaceViewGroupBy(mode string) {
	a.loadSessionState()
	switch mode {
	case "workspace", "workspace-tree", "flat":
		if a.workspaceViewGroupBy() != mode {
			a.nativeWorkspace.sidebar.groupBy = mode
			a.saveSessionState()
		}
	}
}

func (a *desktop) setWorkspaceViewArchivedFilter(filter string) {
	a.loadSessionState()
	a.showArchived = filter == "show" || filter == "only"
	a.archiveOnly = filter == "only"
	a.saveSessionState()
}

func (a *desktop) workspaceViewExpansion() map[string]bool {
	expansion := make(map[string]bool, len(a.workspaceExpanded)+len(a.workspaceCollapsed))
	for path, expanded := range a.workspaceExpanded {
		expansion[path] = expanded
	}
	for path, collapsed := range a.workspaceCollapsed {
		if collapsed {
			expansion[path] = false
		}
	}
	return expansion
}

func (a *desktop) workspaceViewExpanded(path string, hasChildren bool) bool {
	if a.workspaceCollapsed[path] {
		return false
	}
	if expanded, saved := a.workspaceExpanded[path]; saved {
		return expanded
	}
	return path == a.project.Path || hasChildren
}

func (a *desktop) setWorkspaceViewExpanded(path string, expanded bool) {
	if a.workspaceExpanded == nil {
		a.workspaceExpanded = map[string]bool{}
	}
	a.workspaceExpanded[path] = expanded
	delete(a.workspaceCollapsed, path)
	a.saveSessionState()
}

// The native shell stores one manual-order table. The flat list uses the same
// browser-local account key as the official view store (stores.ts:14).
func (a *desktop) workspaceViewOrderAccount(path string) string {
	if a.workspaceViewGroupBy() == "flat" {
		return workspaceFlatSessionOrder
	}
	return path
}

func (a *desktop) workspaceViewPaths() []string {
	paths := make([]string, 0, len(a.projects)+1)
	seen := map[string]bool{}
	for _, project := range a.projects {
		if project.Path != "" && !seen[project.Path] {
			paths = append(paths, project.Path)
			seen[project.Path] = true
		}
	}
	if a.project.Path != "" && !seen[a.project.Path] {
		paths = append(paths, a.project.Path)
		seen[a.project.Path] = true
	}
	if len(a.projects) == 0 {
		var remaining []string
		for path := range a.workspaceSessions {
			if path != "" && !seen[path] {
				remaining = append(remaining, path)
			}
		}
		sort.Strings(remaining)
		paths = append(paths, remaining...)
	}
	return paths
}

func (a *desktop) workspaceViewFlatMembers() ([]dsh.Session, map[string]string) {
	var sessions []dsh.Session
	paths := map[string]string{}
	for _, path := range a.workspaceViewPaths() {
		for _, session := range a.sidebarProjectSessions(path) {
			if session.ID == "" || session.Origin == subagentOrigin {
				continue
			}
			if _, present := paths[session.ID]; present {
				continue
			}
			paths[session.ID] = path
			sessions = append(sessions, session)
		}
	}
	return sessions, paths
}

func workspaceViewRecencyOrder(sessions []dsh.Session) []string {
	members := append([]dsh.Session(nil), sessions...)
	sort.SliceStable(members, func(i, j int) bool {
		if members[i].UpdatedAt != members[j].UpdatedAt {
			return members[i].UpdatedAt > members[j].UpdatedAt
		}
		return members[i].ID < members[j].ID
	})
	order := make([]string, 0, len(members))
	seen := map[string]bool{}
	for _, session := range members {
		if session.ID != "" && session.Origin != subagentOrigin && !seen[session.ID] {
			order = append(order, session.ID)
			seen[session.ID] = true
		}
	}
	return order
}

func (a *desktop) pinWorkspaceViewOrders(id string) {
	if a.sessionOrders == nil {
		a.sessionOrders = map[string][]string{}
	}
	for account, members := range a.workspaceViewInitialOrders() {
		for _, member := range members {
			if member != id {
				continue
			}
			order := a.manualSessionOrder(account)
			front := make([]string, 1, len(order)+1)
			front[0] = id
			for _, saved := range order {
				if saved != id {
					front = append(front, saved)
				}
			}
			a.sessionOrders[account] = front
			break
		}
	}
}

// Unknown accounts start empty; when their Host list arrives the existing
// manual-order reconciliation appends new members by recency. Hidden archives
// stay in the complete account order so filtering never changes their slots.
func (a *desktop) workspaceViewInitialOrders() map[string][]string {
	orders := make(map[string][]string, len(a.projects)+1)
	for _, path := range a.workspaceViewPaths() {
		orders[path] = workspaceViewRecencyOrder(a.sidebarProjectSessions(path))
	}
	members, _ := a.workspaceViewFlatMembers()
	orders[workspaceFlatSessionOrder] = workspaceViewRecencyOrder(members)
	return orders
}

// Path identity follows the official owningParentFolder: Windows separators
// normalize, complete path components match, and Host spelling is case-sensitive.
func workspaceViewFolderPath(path string) string {
	windows := len(path) >= 3 && path[1] == ':' && (path[2] == '/' || path[2] == '\\') || strings.HasPrefix(path, `\\`)
	if windows {
		path = strings.ReplaceAll(path, `\`, "/")
	}
	return strings.TrimRight(path, "/")
}

func (a *desktop) workspaceViewParents() map[string]string {
	parents := make(map[string]string, len(a.projects))
	if a.workspaceViewGroupBy() != "workspace-tree" {
		return parents
	}
	folders := make([]string, len(a.projects))
	for index, project := range a.projects {
		folders[index] = workspaceViewFolderPath(project.Path)
	}
	for index, project := range a.projects {
		child := folders[index]
		length := -1
		for candidateIndex, candidate := range a.projects {
			root := folders[candidateIndex]
			if len(root) > length && child != root && strings.HasPrefix(child, root+"/") {
				parents[project.Path], length = candidate.Path, len(root)
			}
		}
	}
	return parents
}

func (a *desktop) workspaceViewOptions(c *ui.Context) {
	state := &a.nativeWorkspace.sidebar
	menu := ui.MenuBase(c, &state.viewOptionsOpen)
	trigger := menu.Trigger.Size(28, 28).Center().Shrink(0).Radius(8).
		Label(officialTextFrom(c, "dsh-client-ui-workspace", "视图选项")).Tooltip(officialTextFrom(c, "dsh-client-ui-workspace", "视图选项")).
		Cursor(ui.CursorPointer).TextColor(c.Theme().TextMuted)
	if trigger.Hovered() || state.viewOptionsOpen {
		trigger.Background(c.Theme().SurfaceHover).TextColor(c.Theme().Text)
	}
	trigger.Children(func() { glyph(c, "sliders-two-outline-regular", 16) })
	menu.Popup(func(panel ui.Element) {
		viewport, _ := c.Size()
		panel.AttachTo(trigger, ui.AnchorBottomEnd, ui.AnchorTopEnd).Margin(4, 0, 0).
			MinWidth(min(float32(200), viewport-24)).MaxWidth(min(float32(360), viewport-24)).Padding(4).Gap(0).Radius(12).
			Background(a.adaptiveSurface(c, "#28282b")).Border(.5, accountMenuStroke(c)).
			Shadow(0, 3, 8, 0, ui.RGBA(0, 0, 0, .04)).Label(officialTextFrom(c, "dsh-client-ui-workspace", "视图选项"))
		heading := func(text string) {
			appText(c, officialTextFrom(c, "dsh-client-ui-workspace", text)).Padding(3, 8).FontSize(11).FixedLineHeight(15).TextColor(c.Theme().TextMuted)
		}
		separator := func() { ui.Box(c).FillWidth().Height(.5).Margin(3, 8).Background(c.Theme().Border) }
		item := func(text, icon string, checked bool) bool {
			label := officialTextFrom(c, "dsh-client-ui-workspace", text)
			row := menu.CheckItem(checked).Row().FillWidth().Height(30).Padding(4, 8).Gap(6).Radius(12).
				AlignItems(ui.Center).Cursor(ui.CursorPointer)
			if row.Highlighted() {
				row.Background(c.Theme().SurfaceHover)
			}
			row.Children(func() {
				glyph(c, icon, 14).TextColor(accountMenuIconColor(c))
				appText(c, label).FontSize(13).FixedLineHeight(20).Grow(1).MinWidth(0).SingleLine()
				if checked {
					glyph(c, "check-outline-regular", 14).TextColor(c.Theme().Text)
				} else {
					ui.Box(c).Size(14, 14).Shrink(0)
				}
			})
			return row.Clicked()
		}
		heading("分组方式")
		for _, option := range []struct{ id, label, icon string }{
			{"workspace", "按工作区", "folder-close-regular"}, {"workspace-tree", "按工作区树", "workspace-tree-outline-regular"}, {"flat", "单列表", "flat-list-outline-regular"},
		} {
			if item(option.label, option.icon, a.workspaceViewGroupBy() == option.id) {
				a.setWorkspaceViewGroupBy(option.id)
			}
		}
		separator()
		heading("排序方式")
		for _, option := range []struct{ id, label, icon string }{
			{"manual", "手动排序", "chevrons-up-down-outline-regular"}, {"updated", "最近更新", "clock-outline-regular"},
		} {
			if item(option.label, option.icon, a.workspaceViewOrderBy() == option.id) {
				a.setWorkspaceSort(option.id)
			}
		}
		separator()
		heading("筛选会话")
		for _, option := range []struct{ id, label, icon string }{
			{"default", "隐藏已归档", "archive-off-outline-regular"}, {"show", "全部对话（显示已归档）", "queue-outline-regular"}, {"only", "仅显示已归档", "archive-check-outline-regular"},
		} {
			if item(option.label, option.icon, a.workspaceViewArchivedFilter() == option.id) {
				a.setWorkspaceViewArchivedFilter(option.id)
			}
		}
	})
}

type workspaceViewGroup struct {
	project  workspace.Project
	sessions []dsh.Session
	children []*workspaceViewGroup
}

func (a *desktop) sidebarWorkspaceGroups(c *ui.Context) {
	for _, project := range a.projects {
		if project.Path != a.project.Path && a.sidebarProjectSessions(project.Path) == nil {
			a.requestWorkspaceSessions(project.Path)
		}
	}
	if a.workspaceViewGroupBy() == "flat" {
		members, paths := a.workspaceViewFlatMembers()
		sessions := a.sidebarSessions(workspaceFlatSessionOrder, members, "")
		if len(sessions) == 0 {
			a.workspaceEmptySessions(c)
		}
		for _, session := range sessions {
			a.workspaceSessionAtLevel(c, paths[session.ID], session, 1)
		}
		return
	}
	parents := a.workspaceViewParents()
	groups := make(map[string]*workspaceViewGroup, len(a.projects))
	for _, project := range a.projects {
		sessions := a.sidebarSessions(project.Path, a.sidebarProjectSessions(project.Path), project.Name)
		if a.archiveOnly && len(sessions) == 0 {
			continue
		}
		groups[project.Path] = &workspaceViewGroup{project: project, sessions: sessions}
	}
	var roots []*workspaceViewGroup
	for _, project := range a.projects {
		group := groups[project.Path]
		if group == nil {
			continue
		}
		owner := parents[project.Path]
		for owner != "" && groups[owner] == nil {
			owner = parents[owner]
		}
		if owner == "" {
			roots = append(roots, group)
		} else {
			groups[owner].children = append(groups[owner].children, group)
		}
	}
	if len(roots) == 0 {
		a.workspaceEmptySessions(c)
	}
	for index, group := range roots {
		a.workspaceViewGroup(c, group, parents, 0, index)
	}
}

// EmptySessions and its recovery action belong to the filtered list, not to
// individual groups; a collapsed workspace still counts as a visible row.
func (a *desktop) workspaceEmptySessions(c *ui.Context) {
	icon, text := "queue-outline-regular", "暂无会话"
	if a.archiveOnly {
		icon, text = "archive-outline-regular", "暂无已归档会话"
	}
	ui.Column(c).Key("workspace-empty").FillWidth().AlignItems(ui.Center).
		Gap(8).Margin(80, 0, 0).Padding(0, 12).Children(func() {
		glyph(c, icon, 24).Margin(0, 0, 4).TextColor(c.Theme().TextMuted)
		appText(c, officialTextFrom(c, "dsh-client-ui-workspace", text)).
			FontSize(13).FixedLineHeight(20).TextColor(c.Theme().TextMuted)
		if a.archiveOnly {
			label := officialTextFrom(c, "dsh-client-ui-workspace", "查看其他会话")
			action := ui.ButtonBase(c).Row().Height(20).Padding(0).
				Label(label).Cursor(ui.CursorPointer).TextColor(c.Theme().Accent)
			action.Children(func() {
				appText(c, label).FontSize(13).FixedLineHeight(20)
			})
			if action.Clicked() {
				a.setWorkspaceViewArchivedFilter("default")
				c.Invalidate()
			}
		}
	})
}

func (a *desktop) workspaceViewGroup(c *ui.Context, group *workspaceViewGroup, parents map[string]string, depth, index int) {
	project := group.project
	selected := project.Path == a.project.Path
	containsCurrent := selected
	for owner := parents[a.project.Path]; owner != ""; owner = parents[owner] {
		containsCurrent = containsCurrent || owner == project.Path
	}
	open := a.workspaceViewExpanded(project.Path, len(group.children) > 0)
	section := ui.Column(c).Key("workspace-group:" + project.Path).FillWidth().Gap(2)
	indent, marginTop := float32(0), float32(0)
	if depth > 0 {
		indent = 12
	}
	if index > 0 {
		marginTop = 2
	}
	section.Margin(marginTop, 0, 0, 0).Padding(0, 0, 0, indent).Transition(a.sidebarPositionTransition())
	section.Children(func() {
		row := a.sidebarAnimatedRow(c, "workspace:"+project.Path).Row().FillWidth().Height(32).Padding(0, 8).Gap(6).Radius(12).
			AlignItems(ui.Center).Justify(ui.Start).Role(ui.RoleTreeItem).Level(depth + 1).Expanded(open).Label(project.Name).Description(project.Path).Cursor(ui.CursorPointer).FocusRingOffset(-2)
		if row.Hovered() || a.nativeWorkspace.sidebar.workspaceMenu == project.Path {
			row.Background(c.Theme().SurfaceHover)
		}
		angle := float32(0)
		if open {
			angle = 90
		}
		if c.Preferences().ReduceMotion {
			angle = row.Jump("expand-arrow", angle)
		} else {
			angle = row.AnimateTo("expand-arrow", angle, ui.Animation{Duration: 150 * time.Millisecond, Ease: sidebarEase})
		}
		row.Children(func() {
			icon := "folder-close-regular"
			if open {
				icon = "folder-open-regular"
			}
			if row.Hovered() {
				icon = "triangle-right-fill"
			}
			color := c.Theme().TextMuted
			if containsCurrent {
				color = c.Theme().Accent
			}
			leading := glyph(c, icon, 16).TextColor(color)
			if row.Hovered() {
				leading.Rotate(angle)
			}
			appText(c, project.Name).FontSize(14).LineHeight(20.0 / 14.0).SingleLine().Grow(1).MinWidth(0)
			a.workspaceRowActions(c, row, project)
		})
		a.workspaceHoverCard(c, row, project.Path, project.Name, project.Path)
		if row.Clicked() {
			a.setWorkspaceViewExpanded(project.Path, !open)
		}
		if !open {
			return
		}
		for childIndex, child := range group.children {
			a.workspaceViewGroup(c, child, parents, depth+1, childIndex)
		}
		for _, session := range group.sessions {
			a.workspaceSessionAtLevel(c, project.Path, session, depth+2)
		}
	})
}
