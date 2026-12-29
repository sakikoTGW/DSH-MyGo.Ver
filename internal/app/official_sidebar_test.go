package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"dsh-mygo/internal/core/workspace"
	"dsh-mygo/internal/host/dsh"
	mygoui "dsh-mygo/packages/mygo-ui"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// workspaceSwitchFixture is the window state just before a workspace switch:
// two known workspaces share the connected Host, with 甲 showing the shell.
// The sidebar has both workspace lists so these UI tests exercise navigation
// without starting a runtime.
func workspaceSwitchFixture(t *testing.T) (a *desktop, current, next workspace.Project) {
	t.Helper()
	root := t.TempDir()
	first := filepath.Join(root, "甲工作区")
	second := filepath.Join(root, "乙工作区")
	for _, dir := range []string{first, second} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	store, err := workspace.Open(filepath.Join(t.TempDir(), "workspace.json"))
	if err != nil {
		t.Fatal(err)
	}
	current, err = store.Select(first)
	if err != nil {
		t.Fatal(err)
	}
	next, err = store.Select(second)
	if err != nil {
		t.Fatal(err)
	}
	client := &dsh.Client{}
	a = &desktop{
		ctx:      context.Background(),
		store:    store,
		stateDir: t.TempDir(),
		projects: store.Snapshot().Projects,
		project:  current,
		client:   client,
		runtimes: map[string]*projectRuntime{
			current.Path: {client: client, active: map[string]struct{}{}},
		},
		sessions: []dsh.Session{{ID: "session-a", Title: "甲会话"}},
		workspaceSessions: map[string][]dsh.Session{
			next.Path: {{ID: "session-b", Title: "乙会话"}},
		},
	}
	// A unit test has no Host behind the client: every catalog the shell would
	// ask for starts loaded, so the frame never launches a Host request.
	a.account.loaded = true
	a.settings.presetsLoaded, a.settings.modelsLoaded, a.settings.permissionsLoaded = true, true, true
	// This placeholder has no native event loop. Cache the initial caption
	// theme before attaching it, as in the workspace navigation list fixture.
	a.syncTitleButtons(surfaceIsDark(railChromeBackground))
	a.window = &mygo.Window{}
	return a, current, next
}

// requireWorkspaceSwitchKeptTheShell checks the visible result of navigation:
// the new workspace is selected, the shell stays visible, and the new workspace's
// known Session rows remain available. Shared-Host connection identity is not a
// UI navigation assertion.
func requireWorkspaceSwitchKeptTheShell(t *testing.T, a *desktop, current, next workspace.Project) {
	t.Helper()
	if a.project.Path != next.Path {
		t.Fatalf("selected workspace = %q, want %q", a.project.Path, next.Path)
	}
	view := ui.NewTester(a.view, 1448, 838)
	view.SetLocale("zh-CN")
	if view.HasText("正在启动 DSH…") {
		t.Fatalf("switching %q -> %q fell back to the startup screen: %q", current.Name, next.Name, view.Texts())
	}
	// Navigation keeps the sidebar and both workspace groups while exposing the
	// Session rows already known for the newly selected workspace.
	for _, visible := range []string{"工作区", "新会话", current.Name, next.Name, "乙会话"} {
		if !view.HasText(visible) {
			t.Fatalf("switched window lost %q: %q", visible, view.Texts())
		}
	}
}

// Official WorkspaceBrowser.onToggle changes only group expansion. Both the
// current group and another group must leave the visible conversation alone.
func TestWorkspaceFoldersToggleWithoutSwitchingConversation(t *testing.T) {
	for _, width := range []int{1448, 820} {
		a, current, next := workspaceSwitchFixture(t)
		a.draft, a.savedDraft = "保留当前草稿", "保留当前草稿"
		client := a.client
		view := ui.NewTester(a.view, width, 838)
		view.SetLocale("zh-CN")
		if width == 820 {
			if err := view.Click("展开侧边栏"); err != nil {
				t.Fatal(err)
			}
			view.Advance(300 * time.Millisecond)
		}
		for _, name := range []string{next.Name, next.Name, next.Name, current.Name, current.Name} {
			if err := view.Click(name); err != nil {
				t.Fatalf("click folder %q: %v", name, err)
			}
			view.Frame()
			if a.project.Path != current.Path || a.client != client || a.draft != "保留当前草稿" {
				t.Fatalf("folder %q changed current conversation: project=%q draft=%q", name, a.project.Path, a.draft)
			}
			if view.HasText("正在启动 DSH…") || view.HasText("正在连接 DSH") {
				t.Fatalf("folder %q interrupted the connected shell: %q", name, view.Texts())
			}
		}
		if !view.HasText("甲会话") || !view.HasText("乙会话") {
			t.Fatalf("expanded folders lost their Sessions: %q", view.Texts())
		}
	}
}

// Explicit workspace selection keeps the shell while using the shared Host.
func TestWorkspaceSwitchesFromEveryEntryKeepTheShell(t *testing.T) {
	entries := []struct {
		name string
		pick func(t *testing.T, a *desktop, next workspace.Project)
	}{
		{
			name: "hero workspace picker",
			pick: func(t *testing.T, a *desktop, next workspace.Project) {
				// The new-session hero's picker lists the known workspaces and adds a
				// folder; it is the only picker when no Session is open yet.
				if a.sessionID != "" {
					t.Fatalf("hero picker needs the empty Session screen, got %q", a.sessionID)
				}
				hero := ui.NewTester(func(c *ui.Context) {
					c.SetMenuPresentation(ui.PopoverMenus)
					c.SetTheme(workbenchTheme)
					a.heroView(c)
				}, 1448, 838)
				hero.SetLocale("zh-CN")
				if err := hero.Click("选择工作区"); err != nil {
					t.Fatalf("hero workspace picker: %v; visible: %q", err, hero.Texts())
				}
				hero.Frame()
				if err := hero.Click(next.Name); err != nil {
					t.Fatalf("hero workspace entry %q: %v; visible: %q", next.Name, err, hero.Texts())
				}
			},
		},
		{
			name: "command palette",
			pick: func(t *testing.T, a *desktop, next workspace.Project) {
				// The palette runs the same host command the 工作区 rows expose.
				a.HostRunCommand(mygoui.CommandSelectWorkspace, next.Path)
			},
		},
	}
	for _, entry := range entries {
		t.Run(entry.name, func(t *testing.T) {
			a, current, next := workspaceSwitchFixture(t)
			// Observe the synchronous switch with cached rows. A zero-value Host
			// cannot supply a later refresh or post to a native application loop.
			a.ctx = t.Context()
			a.runtimeUI = func(func()) {}
			entry.pick(t, a, next)
			requireWorkspaceSwitchKeptTheShell(t, a, current, next)
		})
	}
}

func TestNewSessionInAnotherConnectedWorkspaceStartsDuringSwitch(t *testing.T) {
	a, current, next := workspaceSwitchFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // Prevent the zero-value fixture client from issuing runtime I/O.
	a.ctx = ctx

	view := ui.NewTester(a.view, 1024, 768)
	view.SetLocale("zh-CN")
	row, ok := view.Find(next.Name)
	if !ok {
		t.Fatalf("target workspace row %q is missing: %q", next.Name, view.Texts())
	}
	view.Move(row.X+row.W/2, row.Y+row.H/2)
	view.Frame()
	if err := view.Click("在工作区中新建会话"); err != nil {
		t.Fatalf("click target workspace new-session action: %v; visible: %q", err, view.Texts())
	}
	view.Frame()

	// A pending creation must not displace the current editor before DSH
	// returns a session. The cancelled fixture never completes this request.
	if a.project.Path != current.Path {
		t.Fatalf("switched to %q before creation completed", a.project.Path)
	}
	if n := a.sessionNavigation; n == nil || !n.create || n.path != next.Path || n.client != a.client {
		t.Fatalf("new-session request did not target %q on the connected Host", next.Path)
	}
	if a.nativeWorkspace.sidebar.createIn != "" {
		t.Fatalf("new-session intent was left pending for a future workspace switch: %q", a.nativeWorkspace.sidebar.createIn)
	}
	if !a.opening {
		t.Fatal("the new Session did not enter its opening state during the workspace switch")
	}
	if !view.HasText("正在连接 DSH") {
		t.Fatalf("the Shell did not show the new Session's connecting state: %q", view.Texts())
	}
	saveSidebarEvidence(t, view, "workspace-new-session-action.png")
	if button, ok := view.AccessByRole(ui.RoleButton, "在工作区中新建会话"); !ok || !button.Disabled {
		t.Fatalf("the target workspace action was not disabled while its new Session opens: %+v, found=%v", button, ok)
	}
}

// The startup screen keeps its job: before this window has ever shown a
// connected shell, a selected project without a connection is what the user
// sees, including its retry and 打开项目文件夹 actions (view.go startupView).
func TestFirstConnectionStillShowsTheStartupScreen(t *testing.T) {
	a := &desktop{
		project:    workspace.Project{Path: `C:\工作区\甲工作区`, Name: "甲工作区"},
		connecting: true,
	}
	// As in workspaceSwitchFixture, no native event loop owns this placeholder.
	a.syncTitleButtons(surfaceIsDark(railChromeBackground))
	a.window = &mygo.Window{}
	view := ui.NewTester(a.view, 1448, 838)
	view.SetLocale("zh-CN")
	if !view.HasText("正在启动 DSH…") {
		t.Fatalf("first connection is missing the startup screen: %q", view.Texts())
	}
	r := &projectRuntime{startupPhase: "plugins"}
	a.runtimes = map[string]*projectRuntime{a.project.Path: r}
	view.Frame()
	if !view.HasText("正在加载 DSH 插件…") {
		t.Fatalf("plugin startup phase is hidden: %q", view.Texts())
	}
	r.startupPhase = "administration"
	view.Frame()
	if !view.HasText("正在连接工作区…") || view.HasText("正在加载 DSH 插件…") {
		t.Fatalf("stale plugin startup phase: %q", view.Texts())
	}
}

func TestFirstConnectionOnlyOffersTheConversationComposer(t *testing.T) {
	a, _, _ := workspaceSwitchFixture(t)
	client := a.client
	a.client, a.connecting, a.launchedWithProject = nil, true, true
	a.project.Draft = "已有草稿"
	a.restoreProjectComposerDraft(a.project)
	t.Cleanup(func() { a.flushDraft() })
	view := ui.NewTester(a.view, 1180, 800)
	view.SetLocale("zh-CN")
	view.Frame()
	if _, found := view.Find("消息"); found {
		t.Fatal("the startup screen exposed an editor")
	}
	if active, _ := view.TextInputActive(); active {
		t.Fatal("the startup screen took keyboard input")
	}
	view.Type("启动期间")
	view.Key(0, ui.KeyEnter)
	if a.draft != "已有草稿" || a.sendAfterOpen || a.enterAttempt != nil {
		t.Fatal("startup input changed or submitted the saved draft")
	}
	a.client, a.connecting = client, false
	view.Frame()
	view.Type("续写")
	if a.draft != "已有草稿续写" {
		t.Fatalf("the connected composer did not resume the saved draft: %q", a.draft)
	}
}
