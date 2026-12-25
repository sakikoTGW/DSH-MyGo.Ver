package app

import (
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dsh-mygo/internal/core/workspace"
	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

func TestNativeWorkspacePreviewTextReadStopsAtLimit(t *testing.T) {
	reader := &countedWorkspacePreviewReader{available: nativeWorkspacePreviewLimit * 2}
	if _, err := readNativeWorkspacePreviewText(reader); err != errNativeWorkspacePreviewTooLarge {
		t.Fatalf("oversized stream error = %v", err)
	}
	if reader.read != nativeWorkspacePreviewLimit+1 {
		t.Fatalf("oversized stream consumed %d bytes; want at most %d", reader.read, nativeWorkspacePreviewLimit+1)
	}
}

type countedWorkspacePreviewReader struct {
	available int
	read      int
}

func (r *countedWorkspacePreviewReader) Read(buffer []byte) (int, error) {
	if r.read == r.available {
		return 0, io.EOF
	}
	n := min(len(buffer), r.available-r.read)
	for i := 0; i < n; i++ {
		buffer[i] = 'x'
	}
	r.read += n
	return n, nil
}

func TestDocumentPreviewExternalFileHonoursTextSizeLimit(t *testing.T) {
	outside := t.TempDir()
	path := filepath.Join(outside, "linked.txt")
	if err := os.WriteFile(path, []byte(strings.Repeat("x", nativeWorkspacePreviewLimit+1)), 0o600); err != nil {
		t.Fatal(err)
	}
	a := rightbarFixture(t)
	tab := a.openRightbarRecord("text", path, false)
	if tab == nil {
		t.Fatal("external preview tab did not open")
	}
	view := renderRightbar(a)
	view.Frame()
	if tab.document.err != errNativeWorkspacePreviewTooLarge || tab.document.loading || tab.document.text != "" {
		t.Fatalf("external oversized preview = %+v", tab.document)
	}
	if !view.HasText("单页内容超过 256 KiB 上限，无法读取") {
		t.Fatalf("external preview is missing the size-limit notice: %q", view.Texts())
	}
	if output := os.Getenv("DSH_AUDIT_EXTERNAL_PREVIEW_SCREENSHOT"); output != "" {
		if err := os.MkdirAll(filepath.Dir(output), 0o755); err != nil {
			t.Fatal(err)
		}
		file, err := os.Create(output)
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
}

func writeNativeWorkspaceFixture(t *testing.T, dir, name, contents string) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
}

func clickNativeWorkspace(t *testing.T, view *ui.Tester, label string) {
	t.Helper()
	if err := view.Click(label); err != nil {
		t.Fatalf("click %q: %v; visible: %q", label, err, view.Texts())
	}
}

func requireNativeWorkspaceText(t *testing.T, view *ui.Tester, label string, visible bool) {
	t.Helper()
	if _, got := view.Find(label); got != visible {
		t.Fatalf("visible %q = %t, want %t; texts: %q", label, got, visible, view.Texts())
	}
}

func chooseNativeWorkspaceFiles(t *testing.T, view *ui.Tester) {
	t.Helper()
	if view.HasText("工作区文件") {
		clickNativeWorkspace(t, view, "工作区文件")
	}
	requireNativeWorkspaceText(t, view, "文件", true)
}

func TestOfficialNativeWorkspaceMenuBrowsesAndClosesPane(t *testing.T) {
	previous := rightbarWidthPreference
	rightbarWidthPreference = rightbarWidthState{}
	t.Cleanup(func() { rightbarWidthPreference = previous })
	dir := t.TempDir()
	writeNativeWorkspaceFixture(t, dir, "docs/guide.txt", "Native right sidebar fixture")
	writeNativeWorkspaceFixture(t, dir, "root.txt", "Root")
	a := &desktop{project: workspace.Project{Path: dir}, sessionID: "workspace-chat"}
	view := ui.NewTester(a.view, 1280, 768)
	view.SetLocale("zh-CN")
	menuLabel := "显示/隐藏右侧面板"
	chooseOfficialViewMenu(t, view, menuLabel)
	chooseNativeWorkspaceFiles(t, view)
	// The files page is the 文件 tab, the workspace's absolute path and the tree
	// (ui-sidebar-files FilesTitle/FilesBody/FileTree).
	requireNativeWorkspaceText(t, view, "文件", true)
	requireNativeWorkspaceText(t, view, dir, true)
	requireNativeWorkspaceText(t, view, "root.txt", true)
	clickNativeWorkspace(t, view, "docs")
	// Expanding a folder keeps the root level visible: this is a tree, not a
	// one-directory-at-a-time navigator.
	requireNativeWorkspaceText(t, view, "root.txt", true)
	requireNativeWorkspaceText(t, view, "guide.txt", true)
	clickNativeWorkspace(t, view, "guide.txt")
	requireNativeWorkspaceText(t, view, "Native right sidebar fixture", true)

	shot, err := os.Create(filepath.Join(t.ArtifactDir(), "native-workspace-preview.png"))
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(shot, view.Image()); err != nil {
		_ = shot.Close()
		t.Fatal(err)
	}
	if err := shot.Close(); err != nil {
		t.Fatal(err)
	}

	writeNativeWorkspaceFixture(t, dir, "docs/guide.txt", "Updated right sidebar fixture")
	// Refresh in place: the expanded folder must show newly added children
	// without requiring another expand gesture or losing the original file.
	clickNativeWorkspace(t, view, "关闭预览")
	requireNativeWorkspaceText(t, view, "guide.txt", true)
	requireNativeWorkspaceText(t, view, "关闭标签页 · guide.txt", false)
	writeNativeWorkspaceFixture(t, dir, "docs/added.txt", "Added after opening the tree")
	clickNativeWorkspace(t, view, "重新读取")
	requireNativeWorkspaceText(t, view, "root.txt", true)
	requireNativeWorkspaceText(t, view, "added.txt", true)
	clickNativeWorkspace(t, view, "guide.txt")
	requireNativeWorkspaceText(t, view, "Updated right sidebar fixture", true)
	clickNativeWorkspace(t, view, "收起右侧边栏")
	requireNativeWorkspaceText(t, view, "文件", false)
	// A collapsed panel keeps its docked content mounted (ui-sidebar-right
	// SidebarRight.tsx: "Docked content stays mounted while collapsed"), so the
	// shortcut reopens the files tab where it stood: the preview of
	// docs/guide.txt still replaces the tree. Its back control returns to the
	// tree, which still lists the workspace root and the expanded folder.
	view.KeyAt(ui.Cmd|ui.Alt, ui.KeyB)
	requireNativeWorkspaceText(t, view, "关闭预览", true)
	requireNativeWorkspaceText(t, view, "Updated right sidebar fixture", true)
	requireNativeWorkspaceText(t, view, "root.txt", false)
	clickNativeWorkspace(t, view, "关闭预览")
	requireNativeWorkspaceText(t, view, "root.txt", true)
	requireNativeWorkspaceText(t, view, "guide.txt", true)
	chooseOfficialViewMenu(t, view, menuLabel)
	requireNativeWorkspaceText(t, view, "文件", false)
}

func TestOfficialNativeWorkspaceScopesPaneToSessionAndProject(t *testing.T) {
	first, second := t.TempDir(), t.TempDir()
	writeNativeWorkspaceFixture(t, first, "first.txt", "First workspace content")
	writeNativeWorkspaceFixture(t, second, "second.txt", "Second workspace content")
	a := &desktop{project: workspace.Project{Path: first}, sessionID: "first-chat"}
	view := ui.NewTester(a.view, 820, 540)
	view.SetLocale("zh-CN")
	menuLabel := "显示/隐藏右侧面板"
	chooseOfficialViewMenu(t, view, menuLabel)
	chooseNativeWorkspaceFiles(t, view)
	clickNativeWorkspace(t, view, "first.txt")
	requireNativeWorkspaceText(t, view, "First workspace content", true)
	composer, ok := view.Find("消息")
	// AppFrame.tsx:171-195 passes collapsedWidth=0 for Windows. Compact
	// windows need the composer inside the viewport, not beyond a Web-only 56px rail.
	if !ok || composer.X < 0 || composer.W < 100 || composer.X+composer.W > 820 || composer.Y+composer.H > 540 {
		t.Fatalf("right pane leaves the composer outside the compact window: %+v", composer)
	}

	a.sessionID = "second-chat"
	view.Frame()
	requireNativeWorkspaceText(t, view, "文件", false)
	chooseOfficialViewMenu(t, view, menuLabel)
	chooseNativeWorkspaceFiles(t, view)
	requireNativeWorkspaceText(t, view, "first.txt", true)
	requireNativeWorkspaceText(t, view, "First workspace content", false)

	a.sessionID = "first-chat"
	view.Frame()
	requireNativeWorkspaceText(t, view, "First workspace content", true)
	a.project = workspace.Project{Path: second}
	view.Frame()
	requireNativeWorkspaceText(t, view, "文件", false)
	requireNativeWorkspaceText(t, view, "First workspace content", false)
	chooseOfficialViewMenu(t, view, menuLabel)
	chooseNativeWorkspaceFiles(t, view)
	requireNativeWorkspaceText(t, view, "second.txt", true)
	requireNativeWorkspaceText(t, view, "first.txt", false)
}

// The sidebar identity is the official brand artwork: ui-brand-official renders
// FishLogo beside BrandWordmark(includeMark=false), and the development build's
// 「DSH 本地构建」 label is not part of the release client this shell mirrors.
func TestSidebarBrandUsesOfficialWordmark(t *testing.T) {
	a := &desktop{}
	view := ui.NewTester(func(c *ui.Context) {
		c.SetMenuPresentation(ui.PopoverMenus)
		a.sidebar(c)
	}, 1024, 768)
	view.SetLocale("zh-CN")
	for _, text := range view.Texts() {
		if strings.Contains(text, "本地构建") {
			t.Fatalf("sidebar still shows the development build label: %q", view.Texts())
		}
	}
	for _, name := range []string{"fish-logo", "brand-wordmark-name"} {
		if brandVariant(name, 0) == nil {
			t.Fatalf("official brand artwork %q did not load", name)
		}
	}
}

// ui-workspace names the sidebar search 「搜索会话」 and its field
// 「搜索会话名称」.
func TestSidebarSearchUsesOfficialSessionNameCopy(t *testing.T) {
	a := &desktop{projects: []workspace.Project{{Path: t.TempDir(), Name: "默认工作区"}}}
	view := ui.NewTester(func(c *ui.Context) {
		c.SetMenuPresentation(ui.PopoverMenus)
		a.sidebar(c)
	}, 1024, 768)
	view.SetLocale("zh-CN")
	if err := view.Click("搜索会话"); err != nil {
		t.Fatalf("sidebar search control: %v; visible: %q", err, view.Texts())
	}
	view.Frame()
	if !a.workspaceSearching {
		t.Fatal("sidebar search did not open")
	}
	if _, ok := view.Find("搜索会话名称"); !ok {
		t.Fatalf("search field lost its official placeholder: %q", view.Texts())
	}
	if _, ok := view.Find("搜索工作区和会话"); ok {
		t.Fatalf("old search copy is still rendered: %q", view.Texts())
	}
}

// The new-session screen carries the Agent-preset seat beside the workspace
// picker and reports the current mode (ui-agent-preset AgentPresetSeat).
func TestSidebarHeroShowsAgentPresetMode(t *testing.T) {
	a := &desktop{project: workspace.Project{Path: t.TempDir(), Name: "默认工作区"}, sessionID: "hero-chat"}
	view := ui.NewTester(a.view, 1448, 838)
	view.SetLocale("zh-CN")
	if _, ok := view.Find("标准模式"); !ok {
		t.Fatalf("hero lost the agent-preset seat: %q", view.Texts())
	}
	if _, ok := view.Find("默认工作区"); !ok {
		t.Fatalf("hero lost the workspace picker: %q", view.Texts())
	}
}

func TestOfficialNativeWorkspaceCannotPreviewOutsideProject(t *testing.T) {
	parent := t.TempDir()
	writeNativeWorkspaceFixture(t, parent, "unrelated.txt", "Outside workspace")
	writeNativeWorkspaceFixture(t, parent, "project/readme.txt", "Inside workspace")
	project := filepath.Join(parent, "project")
	got := readNativeWorkspace(project, "..", "unrelated.txt")
	if got.err == nil || got.text != "" {
		t.Fatalf("preview escaped the project: %+v", got)
	}
	if err := os.Symlink(filepath.Join(parent, "unrelated.txt"), filepath.Join(project, "link.txt")); err != nil {
		t.Logf("symlink creation unavailable: %v", err)
		return
	}
	got = readNativeWorkspace(project, ".", "link.txt")
	if got.err == nil || got.text != "" {
		t.Fatalf("preview followed a link out of the project: %+v", got)
	}
}

// TestSidebarNewSessionColorsFollowOfficialTokens covers B3: the New Session bar
// uses the official token values, not approximations. SidebarRoot.module.css
// L443-471 names the roles; design-platform.css resolves them to L358/L206
// (elevated fill), L350/L198 (border l3) and L360/L208 (floating hover).
func TestSidebarNewSessionColorsFollowOfficialTokens(t *testing.T) {
	fill, border, hover := newSessionColors(true)
	if fill != ui.Hex("#43454a") { // neutral-bluish-750, design-platform.css:358
		t.Errorf("dark New Session fill = %v, want #43454a (--dsw-alias-button-elevated-fill)", fill)
	}
	if border != ui.RGBA(255, 255, 255, 41.0/255.0) { // rgba(255,255,255,.16), :350
		t.Errorf("dark New Session border = %v, want #ffffff29 (--dsw-alias-border-l3)", border)
	}
	if hover != ui.Hex("#353638") { // neutral-bluish-800, :360
		t.Errorf("dark New Session hover = %v, want #353638 (--dsw-alias-button-floating-hover)", hover)
	}

	fill, border, hover = newSessionColors(false)
	if fill != ui.Hex("#ffffff") { // neutral-bluish-00, design-platform.css:206
		t.Errorf("light New Session fill = %v, want #ffffff (--dsw-alias-button-elevated-fill)", fill)
	}
	if border != ui.RGBA(0, 0, 0, 31.0/255.0) { // rgba(0,0,0,.12), :198
		t.Errorf("light New Session border = %v, want #0000001f (--dsw-alias-border-l3)", border)
	}
	if hover != ui.Hex("#f1f3f5") { // neutral-bluish-75, :208
		t.Errorf("light New Session hover = %v, want #f1f3f5 (--dsw-alias-button-floating-hover)", hover)
	}
}

// TestSidebarCreatorEntriesAppendOfficialDraft checks the region's request is
// appended to a blank Session draft without sending it
// (ui-entry-customization/src/client/index.ts:47-51, locales.ts:18-20).
func TestSidebarCreatorEntriesAppendOfficialDraft(t *testing.T) {
	a := &desktop{}
	a.createPluginDraftFor("conversation")
	if want := "创建一个 DSH 会话视图插件。"; a.draft != want {
		t.Fatalf("conversation draft = %q, want %q", a.draft, want)
	}
	a.draft = "已有草稿"
	a.createPluginDraftFor("sidebar")
	if want := "已有草稿\n\n创建一个带左侧栏入口的 DSH 插件。"; a.draft != want {
		t.Fatalf("sidebar draft after existing text = %q, want %q", a.draft, want)
	}
}

// WorkspaceBrowser.tsx:153-182 owns view options; entry-customization registers
// its Creator only in the panel-list, Conversation View, and rightbar guide menus.
func TestSidebarWorkspaceMenuKeepsViewOptionsOnly(t *testing.T) {
	a := &desktop{projects: []workspace.Project{{Path: t.TempDir(), Name: "默认工作区"}}}
	view := ui.NewTester(func(c *ui.Context) {
		c.SetMenuPresentation(ui.PopoverMenus)
		a.sidebar(c)
	}, 1024, 768)
	view.SetLocale("zh-CN")
	clickNativeWorkspace(t, view, "视图选项")
	view.Frame()
	for _, absent := range []string{"创建你的插件", "刷新会话列表", "展开当前工作区", "收起当前工作区"} {
		requireNativeWorkspaceText(t, view, absent, false)
	}
	clickNativeWorkspace(t, view, "手动排序")
	if a.workspaceSort != "manual" {
		t.Fatal("view options did not select Manual order")
	}
}

// context-menus.tsx:44-85 registers Session actions, not a plugin Creator.
func TestSidebarSessionMenuKeepsSessionActionsOnly(t *testing.T) {
	project := workspace.Project{Path: t.TempDir(), Name: "默认工作区"}
	a := &desktop{project: project, projects: []workspace.Project{project},
		sessions: []dsh.Session{{ID: "creator-chat", Title: "会话", State: "idle"}}}
	view := ui.NewTester(func(c *ui.Context) {
		c.SetMenuPresentation(ui.PopoverMenus)
		a.sidebar(c)
	}, 1024, 768)
	view.SetLocale("zh-CN")
	row, ok := view.Find("会话")
	if !ok {
		t.Fatalf("session row missing: %q", view.Texts())
	}
	view.Move(row.X+row.W/2, row.Y+row.H/2)
	view.Frame()
	clickNativeWorkspace(t, view, "会话选项")
	view.Frame()
	requireNativeWorkspaceText(t, view, "创建你的插件", false)
	for _, present := range []string{"置顶会话", "重命名", "会话 ID", "归档会话"} {
		requireNativeWorkspaceText(t, view, present, true)
	}
	clickNativeWorkspace(t, view, "重命名")
	view.Frame()
	if a.renameSessionID != "creator-chat" || a.renameDraft != "会话" {
		t.Fatal("Session menu did not capture the chosen Session for rename")
	}
}

// SidebarRoot.tsx:124-131 opens More only on click; leaving the pointer does
// not dismiss it. EntryMenuContent.tsx:64-68 dismisses before running Creator.
func TestSidebarMoreClickToggleAndDismiss(t *testing.T) {
	resetSidebarMoreFlyout(t)
	a := &desktop{}
	view := ui.NewTester(func(c *ui.Context) {
		c.SetMenuPresentation(ui.PopoverMenus)
		a.sidebar(c)
	}, 1024, 768)
	view.SetLocale("zh-CN")
	row, ok := view.Find("更多")
	if !ok {
		t.Fatal("More launcher missing")
	}
	view.Move(row.X+row.W/2, row.Y+row.H/2)
	view.Advance(time.Second)
	requireNativeWorkspaceText(t, view, "创建你的插件", false)
	clickNativeWorkspace(t, view, "更多")
	view.Frame()
	requireNativeWorkspaceText(t, view, "创建你的插件", true)
	view.Move(900, 700)
	view.Advance(time.Second)
	view.Frame()
	requireNativeWorkspaceText(t, view, "创建你的插件", true)
	writeSidebarShot(t, view, "sidebar-more-click-menu.png")
	clickNativeWorkspace(t, view, "更多")
	view.Frame()
	requireNativeWorkspaceText(t, view, "创建你的插件", false)
	clickNativeWorkspace(t, view, "更多")
	view.Frame()
	clickNativeWorkspace(t, view, "创建你的插件")
	view.Frame()
	requireNativeWorkspaceText(t, view, "创建你的插件", false)
	if a.draft != "创建一个带左侧栏入口的 DSH 插件。" {
		t.Fatalf("More Creator draft = %q", a.draft)
	}
	clickNativeWorkspace(t, view, "更多")
	view.Frame()
	view.Key(0, ui.KeyEscape)
	view.Frame()
	requireNativeWorkspaceText(t, view, "创建你的插件", false)
	clickNativeWorkspace(t, view, "更多")
	view.Frame()
	view.Press(900, 700)
	view.Release(900, 700)
	view.Frame()
	requireNativeWorkspaceText(t, view, "创建你的插件", false)
}

// Rows.tsx:691 specifies 800ms for Session cards, independently of the
// implementation constant, so a regression back to 300ms fails this test.
func TestSidebarSessionHoverUsesOfficial800msDwell(t *testing.T) {
	resetHoverCardRest()
	t.Cleanup(resetHoverCardRest)
	project := workspace.Project{Path: t.TempDir(), Name: "默认工作区"}
	a := &desktop{project: project, projects: []workspace.Project{project},
		sessions: []dsh.Session{{ID: "dwell-chat", Title: "延迟会话", CWD: "C:\\official-dwell", UpdatedAt: 1700000000000}}}
	view := ui.NewTester(func(c *ui.Context) { a.sidebar(c) }, 1024, 768)
	view.SetLocale("zh-CN")
	row, ok := view.Find("延迟会话")
	if !ok {
		t.Fatal("Session row missing")
	}
	view.Move(row.X+row.W/2, row.Y+row.H/2)
	view.Frame()
	view.Advance(799 * time.Millisecond)
	requireNativeWorkspaceText(t, view, "C:\\official-dwell", false)
	view.Advance(time.Millisecond)
	requireNativeWorkspaceText(t, view, "C:\\official-dwell", true)
	writeSidebarShot(t, view, "sidebar-official-800ms-hover.png")
}

// Rows.tsx:620-648 leaves archived leading slots blank and preserves the title;
// live activity is shown only in the hover card, not painted over the row.
func TestSidebarArchivedRowPreservesTitleAndBlankLeading(t *testing.T) {
	project := workspace.Project{Path: t.TempDir(), Name: "默认工作区"}
	a := &desktop{project: project, projects: []workspace.Project{project}, showArchived: true,
		sessions:          []dsh.Session{{ID: "archived-chat", Title: "原始标题", UpdatedAt: 1700000000000}},
		archivedSessions:  map[string]bool{"archived-chat": true},
		completedSessions: map[string]bool{}, running: map[string]bool{}}
	view := ui.NewTester(func(c *ui.Context) { a.sidebar(c) }, 1024, 768)
	view.SetLocale("zh-CN")
	requireNativeWorkspaceText(t, view, "（已归档）原始标题", false)
	if countText(view.Texts(), "原始标题") != 2 {
		t.Fatalf("archived title should remain verbatim in label and text: %q", view.Texts())
	}
	row, ok := view.Find("原始标题")
	if !ok {
		t.Fatal("archived Session row missing")
	}
	idle := view.Image()
	a.completedSessions["archived-chat"] = true
	view.Frame()
	unread := view.Image()
	a.running["archived-chat"] = true
	view.Frame()
	running := view.Image()
	// The row's 16x20 leading slot is layout-owned, independently of its status.
	for y := int(row.Y + 6); y < int(row.Y+26); y++ {
		for x := int(row.X + 9); x < int(row.X+25); x++ {
			if idle.At(x, y) != unread.At(x, y) || idle.At(x, y) != running.At(x, y) {
				t.Fatalf("archived leading slot changed with unread/running activity at %d,%d", x, y)
			}
		}
	}
	writeSidebarShot(t, view, "sidebar-archived-plain-title.png")
}
