package app

import (
	"os"
	"path/filepath"
	"testing"

	"dsh-mygo/internal/core/workspace"
	"dsh-mygo/internal/plugins/shared/slotsapi"
	"github.com/egoist/mygo/ui"
)

// rightbarFixture builds a desktop with a workspace project, an open right
// sidebar and a Markdown file to preview, and clears the rightbar's process
// state so a test starts from the defaults.
func rightbarFixture(t *testing.T) *desktop {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "notes.md"), []byte("# 标题\n\n正文段落。\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	a := &desktop{
		sessionID:    "rightbar-check",
		sessionTitle: "右侧栏",
		expanded:     map[string]bool{},
		project:      workspace.Project{Path: dir, Name: "工作区"},
	}
	a.nativeWorkspace = nativeWorkspaceState{
		project: dir,
		sessions: map[string]*nativeWorkspaceSession{
			a.sessionID: {id: a.sessionID, open: true},
		},
	}
	// The rightbar state is keyed by project and Session: seed both so a test can
	// select a tab before the first frame.
	for _, kind := range []string{"files", "terminal", "browser", "text"} {
		a.openRightbarRecord(kind, "", false)
	}
	a.rightbarPanel().selectTab(a.rightbarPanel().tabs[0].id)
	// The saved width and any running divider gesture are process state too
	// (official_rightbar_layout.go): a test starts on the 45% first-open width.
	rightbarWidthPreference = rightbarWidthState{}
	rightbarDragState = rightbarDrag{}
	a.jobsPanels = nil
	rightbarJobSource = nil
	t.Cleanup(func() { rightbarJobSource = nil })
	return a
}

// TestRightbarTabRegistryDeclaresOfficialSlots proves the tab registry is the
// official `rightbar` domain and its tab seats, not a private list
// (ui-sidebar-right/src/client/index.ts:233-263).
func TestRightbarTabRegistryDeclaresOfficialSlots(t *testing.T) {
	if spec, ok := rightbarTabRegistry.Spec(rightbarSlotKey); !ok || spec.Kind != slotsapi.KindSingle || spec.Scope != slotsapi.ScopeRoot {
		t.Fatalf("rightbar slot = %+v ok=%v, want single/root", spec, ok)
	}
	if spec, ok := rightbarTabRegistry.Spec(rightbarSessionSlotKey); !ok || spec.Kind != slotsapi.KindSingle || spec.Scope != slotsapi.ScopeSession {
		t.Fatalf("rightbar.session = %+v ok=%v, want single/session", spec, ok)
	}
	if spec, ok := rightbarTabRegistry.Spec(rightbarPaneTabSlotKey); !ok || spec.Kind != slotsapi.KindKeyed || spec.Scope != slotsapi.ScopeSession {
		t.Fatalf("sidebar.right.pane.tab = %+v ok=%v, want keyed/session", spec, ok)
	}
	kinds := map[string]int{}
	for _, def := range rightbarTabs() {
		kinds[def.Kind] = def.Order
	}
	for kind, order := range map[string]int{"files": 10, "terminal": 20, "browser": 30, "text": 40} {
		if got, ok := kinds[kind]; !ok || got != order {
			t.Fatalf("tab %q order = %d ok=%v, want %d (all: %v)", kind, got, ok, order, kinds)
		}
	}
}

// TestRightbarTabRegistrationIsDisposable proves a later provider can add a kind
// and remove it again without touching the strip.
func TestRightbarTabRegistrationIsDisposable(t *testing.T) {
	before := len(rightbarTabs())
	dispose, err := registerRightbarTab(rightbarTabDefinition{
		Kind: "probe", ID: "probe", Title: "探针", Order: 50,
		Body: func(*desktop, *ui.Context) {},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := len(rightbarTabs()); got != before+1 {
		t.Fatalf("tabs after register = %d, want %d", got, before+1)
	}
	if _, ok := rightbarTab("probe"); !ok {
		t.Fatal("registered kind is missing")
	}
	dispose()
	if got := len(rightbarTabs()); got != before {
		t.Fatalf("tabs after dispose = %d, want %d", got, before)
	}
	if _, ok := rightbarTab("probe"); ok {
		t.Fatal("disposed kind is still registered")
	}
}

// TestRightbarStripOpensRegisteredTabs drives the strip: every registered type
// has a chip and selects its own body. The frame is wide enough for all four
// 100px chips and their slots, which the kit's chip box scrolls rather than
// shrinking (dockkit.module.css:252-275).
func TestRightbarStripOpensRegisteredTabs(t *testing.T) {
	a := rightbarFixture(t)
	view := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() { a.rightbarPane(c) })
	}, 1400, 620)
	for _, title := range []string{"文件", "终端", "浏览器", "文档预览"} {
		if _, ok := view.Find(title); !ok {
			t.Fatalf("strip has no %q chip: %v", title, view.Texts())
		}
	}
	// The files tab is selected first, so the navigator's path row is what the
	// body shows.
	if !view.HasText(a.project.Path) {
		t.Fatalf("files body did not show the workspace path: %v", view.Texts())
	}
	if err := view.Click("终端"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if !view.HasText("新建终端") || !view.HasText("选择 Shell") {
		t.Fatalf("terminal tab did not show its real shell launch controls: %v", view.Texts())
	}
	if !view.HasText("在会话工作区运行命令") {
		t.Fatal("terminal tab lost the official guide description")
	}
	if err := view.Click("浏览器"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if !view.HasText("输入 HTTP(S) 地址开始浏览") {
		t.Fatalf("browser tab lost the official start copy: %v", view.Texts())
	}
	if view.HasText("没有内嵌浏览器内核") {
		t.Fatal("browser tab retained the obsolete engine limitation")
	}
	if err := view.Click("文档预览"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if !view.HasText("在「文件」标签页里选择一个文件") {
		t.Fatalf("document tab did not explain its source: %v", view.Texts())
	}
}

// TestRightbarPanelGeometry pins the column to the ui-layout right track rather
// than a literal: at least 300px, at most 70% of the frame, and closed when the
// centre column would fall under 400px.
func TestRightbarPanelGeometry(t *testing.T) {
	a := rightbarFixture(t)
	var width float32
	view := ui.NewTester(func(c *ui.Context) { width = a.nativeWorkspaceWidth(c) }, 1000, 700)
	view.Frame()
	if width < 300 || width > 1000*.7 {
		t.Fatalf("rightbar width at 1000px = %v, want 300..700", width)
	}
	narrow := ui.NewTester(func(c *ui.Context) { width = a.nativeWorkspaceWidth(c) }, 560, 600)
	narrow.Frame()
	if width != 0 {
		t.Fatalf("rightbar width at 560px = %v, want 0 (no room for the centre column)", width)
	}
}

// TestSessionPanelDockAndOverlayGeometry pins the official metrics: a docked
// panel is 300..360px wide, and a frame that cannot hold it beside the transcript
// falls back to the 280px overlay (ui-session-panel/README.zh.md:33,39).
func TestSessionPanelDockAndOverlayGeometry(t *testing.T) {
	a := rightbarFixture(t)
	var panel sessionPanelPlacement
	a.nativeWorkspace.sessions[a.sessionID].open = false
	wide := ui.NewTester(func(c *ui.Context) { panel = a.sessionPanelLayout(c) }, 1920, 900)
	wide.Frame()
	if panel.overlay || panel.width < sessionPanelMinWidth || panel.width > sessionPanelMaxWidth {
		t.Fatalf("panel at 1920px = %+v, want docked 300..360", panel)
	}
	a.nativeWorkspace.sessions[a.sessionID].open = true
	wide.Frame()
	if !panel.overlay || panel.width != sessionPanelOverlayW {
		t.Fatalf("open rightbar must count against the available space: %+v", panel)
	}
	narrow := ui.NewTester(func(c *ui.Context) { panel = a.sessionPanelLayout(c) }, 1448, 838)
	narrow.Frame()
	if !panel.overlay || panel.width != sessionPanelOverlayW {
		t.Fatalf("panel at 1448px = %+v, want 280px overlay", panel)
	}
}

// TestSessionPanelToggleShowsEnvironmentSection drives the header entry: the
// panel is hidden first, shows the built-in 「环境」 section with the working
// folder row, and hides again (ui-session-panel/README.zh.md:12,53,55).
func TestSessionPanelToggleShowsEnvironmentSection(t *testing.T) {
	a := rightbarFixture(t)
	a.transcript.set([]transcriptMessage{{ID: "message", Role: "user", Text: "hello"}})
	a.nativeWorkspace.sessions[a.sessionID].open = false
	view := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() {
			a.sessionPanelToggle(c)
			a.sessionPanelView(c)
		})
	}, 1920, 900)
	if !view.HasText("显示会话面板") {
		t.Fatalf("toggle is not labelled for showing the panel: %v", view.Texts())
	}
	if view.HasText("环境") {
		t.Fatal("the panel rendered while closed")
	}
	if err := view.Click("显示会话面板"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if !view.HasText("环境") {
		t.Fatalf("environment section missing after opening the panel: %v", view.Texts())
	}
	if !view.HasText(filepath.Base(a.project.Path)) {
		t.Fatalf("working directory row missing: %v", view.Texts())
	}
	if err := view.Click("隐藏会话面板"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if view.HasText("环境") {
		t.Fatal("the panel stayed after hiding it")
	}
}

// TestBackgroundJobsOrderAndFold checks the official order: running rows on top,
// the ended rows folded under 「已结束 {count}」 until it is unfolded
// (ui-jobs/README.zh.md:12,30).
func TestBackgroundJobsOrderAndFold(t *testing.T) {
	a := rightbarFixture(t)
	rightbarJobSource = func(*desktop) ([]rightbarJob, bool) {
		return []rightbarJob{
			{ID: "1", Command: "go test ./...", Status: "running", Type: "shell"},
			{ID: "2", Command: "npm run build", Status: "completed", ExitCode: 0},
			{ID: "3", Command: "go vet ./...", Status: "killed", ExitCode: 1},
		}, true
	}
	view := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() { a.sessionPanelSections(c, 420) })
	}, 320, 600)
	if !view.HasText("go test ./...") {
		t.Fatalf("running row missing: %v", view.Texts())
	}
	if !view.HasText("已结束 2") {
		t.Fatalf("ended count missing: %v", view.Texts())
	}
	if view.HasText("npm run build") {
		t.Fatal("ended rows must stay folded while a job is running")
	}
	if err := view.Click("已结束 2"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if !view.HasText("npm run build") || !view.HasText("go vet ./...") {
		t.Fatalf("unfolded ended rows missing: %v", view.Texts())
	}
}

// TestBackgroundJobsWithoutRosterReportsGap: no job.list stream must show the
// gap, never an empty section or invented rows.
func TestBackgroundJobsWithoutRosterReportsGap(t *testing.T) {
	a := rightbarFixture(t)
	view := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() { a.sessionPanelSections(c, 420) })
	}, 320, 600)
	if !view.HasText("未连接到 DSH，暂时无法查看后台任务。") || !view.HasText("技术详情") || view.HasText("job/list") {
		t.Fatalf("the jobs section did not state the missing roster: %v", view.Texts())
	}
}

// TestDocumentPreviewRendersMarkdownFile renders the selected workspace file with
// the shared Markdown renderer, and the tab chip carries its basename
// (ui-sidebar-documentpreview/src/client/definition.ts:20-46).
func TestDocumentPreviewRendersMarkdownFile(t *testing.T) {
	a := rightbarFixture(t)
	pane := a.nativeWorkspace.sessions[a.sessionID]
	pane.file = "notes.md"
	a.rightbarPanel().selectTab(a.rightbarPanel().tabs[3].id)
	view := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() { a.rightbarPane(c) })
	}, 900, 620)
	if !view.HasText("notes.md") {
		t.Fatalf("document tab chip did not take the file's basename: %v", view.Texts())
	}
	if !view.HasText("标题") || !view.HasText("正文段落。") {
		t.Fatalf("markdown body missing: %v", view.Texts())
	}
}

// TestDocumentPreviewBinarySuffixStartsNoRead: a container suffix with no
// renderer shows the official notice without reading the file
// (ui-sidebar-documentpreview/README.zh.md:36).
func TestDocumentPreviewBinarySuffixStartsNoRead(t *testing.T) {
	a := rightbarFixture(t)
	if err := os.WriteFile(filepath.Join(a.project.Path, "report.pdf"), []byte("%PDF-1.7"), 0o600); err != nil {
		t.Fatal(err)
	}
	pane := a.nativeWorkspace.sessions[a.sessionID]
	pane.file = "report.pdf"
	a.rightbarPanel().selectTab(a.rightbarPanel().tabs[3].id)
	view := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() { a.rightbarPane(c) })
	}, 900, 620)
	if !view.HasText("该格式文件暂时无法预览") {
		t.Fatalf("binary suffix notice missing: %v", view.Texts())
	}
	if a.rightbarDocument().text != "" {
		t.Fatalf("a binary suffix must not be read, got %q", a.rightbarDocument().text)
	}
}

// TestBrowserPanelURLCopy pins the official address rules
// (ui-sidebar-browser/README.zh.md:28,59 and locales.ts error.*).
func TestBrowserPanelURLCopy(t *testing.T) {
	cases := []struct{ input, want, problem string }{
		{"example.com", "https://example.com/", ""},
		{"http://127.0.0.1:5173/app", "http://127.0.0.1:5173/app", ""},
		{"", "", "请输入地址。"},
		{"file:///C:/notes.md", "", "只支持 HTTP 和 HTTPS 地址；本地文件请使用文档预览。"},
		{"about:blank", "", "只支持 HTTP 和 HTTPS 地址；本地文件请使用文档预览。"},
		{"https://user:pass@example.com", "", "地址不能包含用户名或密码。"},
	}
	for _, tc := range cases {
		got, problem := browserPanelURL(tc.input)
		if problem != tc.problem {
			t.Fatalf("browserPanelURL(%q) problem = %q, want %q", tc.input, problem, tc.problem)
		}
		if problem == "" && got != tc.want {
			t.Fatalf("browserPanelURL(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
}

// TestSessionPanelPathParts keeps the row's two-part reading: the folder's own
// name last, its parent before it, a filesystem root kept whole
// (ui-session-panel/src/client/ProjectRow.tsx:9,32-33).
func TestSessionPanelPathParts(t *testing.T) {
	cases := []struct{ path, parent, name string }{
		{`~/work/project`, `~/work`, "project"},
		{`C:\work`, `C:\`, "work"},
		{"/srv/app", "/srv", "app"},
	}
	for _, tc := range cases {
		parent, name := rightbarPathParts(tc.path)
		if parent != tc.parent || name != tc.name {
			t.Fatalf("rightbarPathParts(%q) = (%q, %q), want (%q, %q)", tc.path, parent, name, tc.parent, tc.name)
		}
	}
}
