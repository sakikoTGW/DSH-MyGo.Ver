package app

import (
	"encoding/json"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"dsh-mygo/internal/core/workspace"
	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

// Exercises the native Workspace browser through its actual menu, renderer and
// saved state. Only Host-owned list input is supplied by the fixture.
type workspaceViewFixture56 struct {
	a                    *desktop
	view                 *ui.Tester
	parent, child, other workspace.Project
	menuLabelWidth       float32
}

func newWorkspaceViewFixture56(t *testing.T) *workspaceViewFixture56 {
	t.Helper()
	root := t.TempDir()
	parent := workspace.Project{Path: filepath.Join(root, "工程"), Name: "工程"}
	child := workspace.Project{Path: filepath.Join(parent.Path, "子工程"), Name: "子工程"}
	other := workspace.Project{Path: filepath.Join(root, "独立工程"), Name: "独立工程"}
	a := &desktop{stateDir: filepath.Join(root, "state"), project: parent,
		projects: []workspace.Project{parent, other, child},
		workspaceSessions: map[string][]dsh.Session{
			parent.Path: {{ID: "view-a", Title: "父会话甲", UpdatedAt: 40}, {ID: "view-b", Title: "父会话乙", UpdatedAt: 20}},
			child.Path:  {{ID: "view-c", Title: "子会话甲", UpdatedAt: 30}, {ID: "view-d", Title: "子会话乙", UpdatedAt: 10}},
			other.Path:  {{ID: "view-e", Title: "独立会话", UpdatedAt: 50}, {ID: "view-archive", Title: "归档会话", UpdatedAt: 5}},
		}, workspaceExpanded: map[string]bool{parent.Path: true, child.Path: true, other.Path: true},
	}
	for _, rows := range a.workspaceSessions {
		for index := range rows {
			rows[index].UpdatedAt = time.Now().UnixMilli() - (60-rows[index].UpdatedAt)*60_000
		}
	}
	a.admin.connecting = true
	a.loadSessionState()
	a.archivedSessions["view-archive"] = true
	f := &workspaceViewFixture56{a: a, parent: parent, child: child, other: other}
	f.render(t)
	return f
}

func (f *workspaceViewFixture56) render(t *testing.T) {
	t.Helper()
	f.view = ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		c.SetMenuPresentation(ui.PopoverMenus)
		f.menuLabelWidth, _ = c.MeasureText(0, ui.Span{Text: "全部对话（显示已归档）", Font: c.Theme().Font, Size: 13})
		f.a.sidebar(c)
	}, 1024, 768)
	f.view.SetLocale("zh-CN")
	f.view.Frame()
}

func (f *workspaceViewFixture56) choose(t *testing.T, label string) {
	t.Helper()
	clickNativeWorkspace(t, f.view, "视图选项")
	f.view.Frame()
	clickNativeWorkspace(t, f.view, label)
	f.view.Frame()
	requireNativeWorkspaceText(t, f.view, "分组方式", false)
}

func (f *workspaceViewFixture56) checked(t *testing.T, labels ...string) {
	t.Helper()
	clickNativeWorkspace(t, f.view, "视图选项")
	f.view.Frame()
	for _, label := range labels {
		item, ok := f.view.AccessByRole(ui.RoleMenuItemCheckBox, label)
		if !ok || !item.Checked {
			t.Fatalf("menu choice %q = %+v, exists %v; want checked", label, item, ok)
		}
	}
	f.view.Key(0, ui.KeyEscape)
	f.view.Frame()
}

func workspaceViewRows56(view *ui.Tester) []string {
	var names []string
	for _, item := range view.AccessAll() {
		if item.Role == ui.RoleTreeItem {
			names = append(names, item.Name)
		}
	}
	return names
}

func requireWorkspaceViewRows56(t *testing.T, view *ui.Tester, want ...string) {
	t.Helper()
	if got := workspaceViewRows56(view); !slices.Equal(got, want) {
		t.Fatalf("native rows = %q, want %q", got, want)
	}
}

func workspaceViewShot56(t *testing.T, view *ui.Tester, name string) {
	t.Helper()
	root := os.Getenv("DSH_MYGO_VIEW56_EVIDENCE")
	if root == "" {
		return
	}
	view.Move(800, 100)
	view.Advance(200 * time.Millisecond)
	workspaceViewCapture56(t, view, name)
}

func workspaceViewCapture56(t *testing.T, view *ui.Tester, name string) {
	t.Helper()
	root := os.Getenv("DSH_MYGO_VIEW56_EVIDENCE")
	if root == "" {
		return
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(filepath.Join(root, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(file, view.Image()); err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestWorkspaceViewOptionsMenuNativeParity56(t *testing.T) {
	f := newWorkspaceViewFixture56(t)
	workspaceViewCapture56(t, f.view, "brand-first-frame")
	f.view.Move(800, 100)
	workspaceViewCapture56(t, f.view, "brand-after-pointer")
	workspaceViewCapture56(t, f.view, "brand-repeat-image")
	workspaceViewShot56(t, f.view, "before-view-options")
	clickNativeWorkspace(t, f.view, "视图选项")
	f.view.Frame()
	for _, label := range []string{"分组方式", "按工作区", "按工作区树", "单列表", "排序方式", "手动排序", "最近更新", "筛选会话", "隐藏已归档", "全部对话（显示已归档）", "仅显示已归档"} {
		requireNativeWorkspaceText(t, f.view, label, true)
	}
	for _, label := range []string{"创建你的插件", "刷新会话列表", "展开当前工作区", "收起当前工作区", "按最近交互排序", "按手动顺序排序"} {
		requireNativeWorkspaceText(t, f.view, label, false)
	}
	text, ok := f.view.Find("全部对话（显示已归档）")
	if !ok || text.W+.1 < f.menuLabelWidth {
		t.Fatalf("menu label has %g DIPs, needs %g without ellipsis; found %v", text.W, f.menuLabelWidth, ok)
	}
	workspaceViewShot56(t, f.view, "view-options-menu")
	f.view.Key(0, ui.KeyEscape)
	f.view.Frame()
	requireNativeWorkspaceText(t, f.view, "分组方式", false)
	f.checked(t, "按工作区", "最近更新", "隐藏已归档")
	clickNativeWorkspace(t, f.view, "视图选项")
	f.view.Key(0, ui.KeyHome)
	f.view.Key(0, ui.KeyDown)
	f.view.Key(0, ui.KeyEnter)
	f.view.Frame()
	if f.a.workspaceViewGroupBy() != "workspace-tree" || !f.view.Focused("视图选项") {
		t.Fatalf("keyboard selection = %q, trigger focused %v", f.a.workspaceViewGroupBy(), f.view.Focused("视图选项"))
	}
	requireNativeWorkspaceText(t, f.view, "分组方式", false)
}

func TestWorkspaceViewGroupingNativeParity56(t *testing.T) {
	f := newWorkspaceViewFixture56(t)
	workspaceViewShot56(t, f.view, "workspace-groups")
	requireWorkspaceViewRows56(t, f.view, "工程", "父会话甲", "父会话乙", "独立工程", "独立会话", "子工程", "子会话甲", "子会话乙")
	f.choose(t, "按工作区树")
	requireWorkspaceViewRows56(t, f.view, "工程", "子工程", "子会话甲", "子会话乙", "父会话甲", "父会话乙", "独立工程", "独立会话")
	parent, _ := f.view.AccessByRole(ui.RoleTreeItem, "工程")
	child, _ := f.view.AccessByRole(ui.RoleTreeItem, "子工程")
	childSession, _ := f.view.AccessByRole(ui.RoleTreeItem, "子会话甲")
	if child.Level != parent.Level+1 || childSession.Level != child.Level+1 || child.Bounds.X != parent.Bounds.X+12 {
		t.Fatalf("tree nesting = parent %+v, child %+v, Session %+v", parent, child, childSession)
	}
	workspaceViewShot56(t, f.view, "workspace-tree")
	clickNativeWorkspace(t, f.view, "工程")
	f.view.Frame()
	requireWorkspaceViewRows56(t, f.view, "工程", "独立工程", "独立会话")
	clickNativeWorkspace(t, f.view, "工程")
	f.view.Frame()
	f.choose(t, "单列表")
	requireWorkspaceViewRows56(t, f.view, "独立会话", "父会话甲", "子会话甲", "父会话乙", "子会话乙")
	for _, item := range f.view.AccessAll() {
		if item.Role == ui.RoleTreeItem && item.Level != 1 {
			t.Fatalf("flat row %q has tree level %d, want 1", item.Name, item.Level)
		}
	}
	workspaceViewShot56(t, f.view, "flat-sessions")
	f.choose(t, "按工作区")
	requireWorkspaceViewRows56(t, f.view, "工程", "父会话甲", "父会话乙", "独立工程", "独立会话", "子工程", "子会话甲", "子会话乙")
}

func TestWorkspaceViewSortAllAccountsNativeParity56(t *testing.T) {
	f := newWorkspaceViewFixture56(t)
	f.choose(t, "手动排序")
	for _, project := range f.a.projects {
		rows := f.a.workspaceSessions[project.Path]
		for i := range rows {
			rows[i].UpdatedAt = int64(i+1) * 100
		}
	}
	f.view.Frame()
	requireWorkspaceViewRows56(t, f.view, "工程", "父会话甲", "父会话乙", "独立工程", "独立会话", "子工程", "子会话甲", "子会话乙")
	if !slices.Equal(f.a.sessionOrders[f.child.Path], []string{"view-c", "view-d"}) || !slices.Equal(f.a.sessionOrders[f.other.Path], []string{"view-e", "view-archive"}) {
		t.Fatalf("Manual did not freeze all accounts: %v", f.a.sessionOrders)
	}
	f.choose(t, "单列表")
	requireWorkspaceViewRows56(t, f.view, "独立会话", "父会话甲", "子会话甲", "父会话乙", "子会话乙")
	f.choose(t, "手动排序")
	requireWorkspaceViewRows56(t, f.view, "独立会话", "父会话甲", "子会话甲", "父会话乙", "子会话乙")
	f.choose(t, "最近更新")
	if len(f.a.sessionOrders) != 0 {
		t.Fatalf("Updated kept manual accounts: %v", f.a.sessionOrders)
	}
	requireWorkspaceViewRows56(t, f.view, "父会话乙", "子会话乙", "父会话甲", "子会话甲", "独立会话")
}

func TestWorkspaceViewFilterAndRestartNativeParity56(t *testing.T) {
	f := newWorkspaceViewFixture56(t)
	f.choose(t, "全部对话（显示已归档）")
	requireNativeWorkspaceText(t, f.view, "归档会话", true)
	f.a = &desktop{stateDir: f.a.stateDir, project: f.parent, projects: f.a.projects, workspaceSessions: f.a.workspaceSessions}
	f.a.admin.connecting = true
	f.render(t)
	f.checked(t, "按工作区", "最近更新", "全部对话（显示已归档）")
	requireNativeWorkspaceText(t, f.view, "归档会话", true)
	f.choose(t, "仅显示已归档")
	f.a = &desktop{stateDir: f.a.stateDir, project: f.parent, projects: f.a.projects, workspaceSessions: f.a.workspaceSessions}
	f.a.admin.connecting = true
	f.render(t)
	f.checked(t, "按工作区", "最近更新", "仅显示已归档")
	requireWorkspaceViewRows56(t, f.view, "独立工程", "归档会话")
	f.choose(t, "按工作区树")
	f.choose(t, "手动排序")
	data, err := os.ReadFile(f.a.sessionStatePath())
	if err != nil {
		t.Fatal(err)
	}
	var saved map[string]json.RawMessage
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{"groupBy": "\"workspace-tree\"", "orderBy": "\"manual\"", "archivedFilter": "\"only\""} {
		if string(saved[key]) != want {
			t.Fatalf("saved %s = %s, want %s", key, saved[key], want)
		}
	}
	var expansion map[string]bool
	if err := json.Unmarshal(saved["groupExpansion"], &expansion); err != nil {
		t.Fatal(err)
	}
	if !expansion[f.other.Path] {
		t.Fatalf("saved expansion lost the open archive group: %v", expansion)
	}
	f.a = &desktop{stateDir: f.a.stateDir, project: f.parent, projects: f.a.projects, workspaceSessions: f.a.workspaceSessions}
	f.a.admin.connecting = true
	f.render(t)
	f.checked(t, "按工作区树", "手动排序", "仅显示已归档")
	requireWorkspaceViewRows56(t, f.view, "独立工程", "归档会话")
	clickNativeWorkspace(t, f.view, "独立工程")
	f.view.Frame()
	requireWorkspaceViewRows56(t, f.view, "独立工程")
	clickNativeWorkspace(t, f.view, "独立工程")
	f.view.Frame()
	requireWorkspaceViewRows56(t, f.view, "独立工程", "归档会话")
	workspaceViewShot56(t, f.view, "archive-only-after-restart")
	f.choose(t, "隐藏已归档")
	requireWorkspaceViewRows56(t, f.view, "工程", "子工程", "子会话甲", "子会话乙", "父会话甲", "父会话乙", "独立工程", "独立会话")
}

func TestWorkspaceViewFlatDragNativeParity56(t *testing.T) {
	f := newWorkspaceViewFixture56(t)
	f.choose(t, "单列表")
	dragSidebarSession(t, f.view, "子会话甲", "独立会话", true)
	requireWorkspaceViewRows56(t, f.view, "子会话甲", "独立会话", "父会话甲", "父会话乙", "子会话乙")
	if f.a.workspaceSort != "manual" || !slices.Equal(f.a.sessionOrders[workspaceFlatSessionOrder], []string{"view-c", "view-e", "view-a", "view-b", "view-d", "view-archive"}) {
		t.Fatalf("flat drop did not save the cross-workspace order: %v", f.a.sessionOrders)
	}
	f.choose(t, "按工作区")
	requireWorkspaceViewRows56(t, f.view, "工程", "父会话甲", "父会话乙", "独立工程", "独立会话", "子工程", "子会话甲", "子会话乙")
	f.choose(t, "单列表")
	requireWorkspaceViewRows56(t, f.view, "子会话甲", "独立会话", "父会话甲", "父会话乙", "子会话乙")
	f.a = &desktop{stateDir: f.a.stateDir, project: f.parent, projects: f.a.projects, workspaceSessions: f.a.workspaceSessions}
	f.a.admin.connecting = true
	f.render(t)
	requireWorkspaceViewRows56(t, f.view, "子会话甲", "独立会话", "父会话甲", "父会话乙", "子会话乙")
	f.checked(t, "单列表", "手动排序", "隐藏已归档")
}

func TestWorkspaceViewLateMembersNativeParity56(t *testing.T) {
	f := newWorkspaceViewFixture56(t)
	f.a.workspaceSessions[f.child.Path] = nil
	f.view.Frame()
	f.choose(t, "手动排序")
	f.choose(t, "单列表")
	requireWorkspaceViewRows56(t, f.view, "独立会话", "父会话甲", "父会话乙")
	f.a.workspaceSessions[f.child.Path] = []dsh.Session{{ID: "view-c", Title: "子会话甲", UpdatedAt: 1000}, {ID: "view-d", Title: "子会话乙", UpdatedAt: 500}}
	f.view.Frame()
	requireWorkspaceViewRows56(t, f.view, "独立会话", "父会话甲", "父会话乙", "子会话甲", "子会话乙")
	f.choose(t, "按工作区")
	requireWorkspaceViewRows56(t, f.view, "工程", "父会话甲", "父会话乙", "独立工程", "独立会话", "子工程", "子会话甲", "子会话乙")
}

func TestWorkspaceViewTreePathBoundariesNativeParity56(t *testing.T) {
	f := newWorkspaceViewFixture56(t)
	tests := []struct {
		path, name string
		level      int
	}{
		{`C:\工程`, "根工程", 1},
		{`C:/工程/子`, "子工程", 2},
		{`C:\工程\子\深`, "深工程", 3},
		{`C:\工程副本`, "同名前缀", 1},
		{`D:\工程\子`, "另一卷", 1},
		{`c:\工程\另`, "Host大小写不同", 1},
		{`\\server\share\根`, "UNC根", 1},
		{`\\server\share\根\子`, "UNC子", 2},
		{`\\server\shared\根\子`, "UNC同名前缀", 1},
	}
	f.a.projects = nil
	f.a.workspaceSessions = map[string][]dsh.Session{}
	f.a.workspaceExpanded = map[string]bool{}
	for _, test := range tests {
		f.a.projects = append(f.a.projects, workspace.Project{Path: test.path, Name: test.name})
		f.a.workspaceSessions[test.path] = []dsh.Session{{ID: test.name, Title: test.name + "会话"}}
		f.a.workspaceExpanded[test.path] = true
	}
	f.a.project = f.a.projects[0]
	f.render(t)
	f.choose(t, "按工作区树")
	rootGroup, _ := f.view.AccessByRole(ui.RoleTreeItem, "根工程")
	right := rootGroup.Bounds.X + rootGroup.Bounds.W
	for _, test := range tests {
		group, ok := f.view.AccessByRole(ui.RoleTreeItem, test.name)
		if !ok || group.Level != test.level {
			t.Fatalf("tree group %q = %+v, exists %v; want level %d", test.name, group, ok, test.level)
		}
		session, ok := f.view.AccessByRole(ui.RoleTreeItem, test.name+"会话")
		if !ok || session.Level != test.level+1 {
			t.Fatalf("registered workspace lost its own Session: %q %+v, exists %v", test.path, session, ok)
		}
		if group.Bounds.X+group.Bounds.W > right+.1 || session.Bounds.X+session.Bounds.W > right+.1 {
			t.Fatalf("nested group or Session extends past sidebar edge %g: group %+v, Session %+v", right, group.Bounds, session.Bounds)
		}
	}
	deep, _ := f.view.AccessByRole(ui.RoleTreeItem, "深工程会话")
	f.view.Move(deep.Bounds.X+deep.Bounds.W/2, deep.Bounds.Y+deep.Bounds.H/2)
	f.view.Frame()
	for _, label := range []string{"会话选项", "归档会话", "置顶会话"} {
		button, ok := f.view.AccessByRole(ui.RoleButton, label)
		if !ok || button.Bounds.W < 23.9 || button.Bounds.X+button.Bounds.W > right+.1 {
			t.Fatalf("deep row action %q is clipped: %+v, exists %v; sidebar right %g", label, button, ok, right)
		}
	}
}

func TestWorkspaceViewLegacyDefaultsNativeParity56(t *testing.T) {
	for _, test := range []struct {
		name, json string
		manual     bool
	}{
		{"old-manual", `{"version":2,"workspaceSort":"manual","sessionOrders":{"/legacy":["kept"]}}`, true},
		{"old-default", `{"version":2,"pinnedSessions":["kept"]}`, false},
		{"unknown-values", `{"version":2,"groupBy":"unknown","orderBy":"unknown","archivedFilter":"unknown"}`, false},
		{"explicit-updated", `{"version":2,"workspaceSort":"manual","orderBy":"updated"}`, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newWorkspaceViewFixture56(t)
			if err := os.MkdirAll(f.a.stateDir, 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(f.a.sessionStatePath(), []byte(test.json), 0600); err != nil {
				t.Fatal(err)
			}
			f.a = &desktop{stateDir: f.a.stateDir, project: f.parent, projects: f.a.projects, workspaceSessions: f.a.workspaceSessions}
			f.a.admin.connecting = true
			f.render(t)
			order := "最近更新"
			if test.manual {
				order = "手动排序"
			}
			f.checked(t, "按工作区", order, "隐藏已归档")
			if test.name == "old-manual" && !slices.Equal(f.a.sessionOrders["/legacy"], []string{"kept"}) {
				t.Fatalf("legacy manual positions lost: %v", f.a.sessionOrders)
			}
			if test.name == "old-default" && !f.a.pinnedSessions["kept"] {
				t.Fatal("legacy pins lost")
			}
		})
	}
}
