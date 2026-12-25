package app

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestFilesWorkspaceShortcutFocusesExistingDocumentParity64(t *testing.T) {
	a := rightbarFixture(t)
	tab := a.openRightbarRecord("text", "notes.md", false)
	if tab == nil {
		t.Fatal("could not open the document tab")
	}
	owner := a.rightbarPanelOwner()
	before := len(owner.tabs)
	runCommand := false
	view := ui.NewTester(func(c *ui.Context) {
		if runCommand {
			runCommand = false
			a.runOfficialShortcut(c, "workspace.files", 0)
		}
		ui.Column(c).Fill().Children(func() { a.rightbarPane(c) })
	}, 1800, 700)
	view.SetLocale("zh-CN")
	t.Cleanup(func() { filesParity64Close(a) })
	if err := view.Click("重新读取文件"); err != nil {
		t.Fatalf("focus the active document tab: %v; visible=%v", err, view.Texts())
	}
	view.Frame()
	runCommand = true
	view.Frame()
	if current := a.rightbarCurrentTab(); current != tab {
		t.Fatalf("workspace.files replaced the active document tab: current=%v want=%v", current, tab)
	}
	if len(owner.tabs) != before {
		t.Fatalf("workspace.files added a tab: got %d want %d", len(owner.tabs), before)
	}
	input, ok := view.AccessByRole(ui.RoleTextField, "搜索文件")
	if !ok || !input.Focused {
		t.Fatalf("workspace.files did not focus the pane search field: found=%t input=%+v access=%v", ok, input, view.AccessAll())
	}
	filesParity64SavePNG(t, view, "files-command-search.png")
}

func TestFilesPreviewTabsSharePaneSearchAndTreeParity64(t *testing.T) {
	a := rightbarFixture(t)
	fixtures := map[string]string{
		"src/first-match.go":  "package first\n",
		"src/second-match.go": "package second\n",
	}
	for i := 0; i < 80; i++ {
		fixtures[fmt.Sprintf("src/item-%02d.txt", i)] = "scroll fixture"
	}
	writeFiles(t, a.project.Path, fixtures)
	owner := a.rightbarPanelOwner()
	filesTab := owner.tabs[0]
	view := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() { a.rightbarPane(c) })
	}, 2000, 700)
	view.SetLocale("zh-CN")
	t.Cleanup(func() { filesParity64Close(a) })
	view.Frame()
	filesParity64ClickRow(t, view, "src")
	view.Frame()
	if err := view.Click("搜索文件"); err != nil {
		t.Fatalf("open Files search: %v; visible=%v", err, view.Texts())
	}
	view.Frame()
	input, ok := view.AccessByRole(ui.RoleTextField, "搜索文件")
	if !ok {
		t.Fatalf("Files search input did not open: %v", view.AccessAll())
	}
	var shared *sidebarFilesPane
	for _, candidate := range a.sidebarFiles {
		shared = candidate
	}
	if shared == nil || shared.controller == nil {
		t.Fatal("Files page did not mount its pane navigator")
	}
	changed := make(chan struct{}, 1)
	shared.redraw.Store(func() {
		select {
		case changed <- struct{}{}:
		default:
		}
	})
	view.ClickAt(input.Bounds.X+input.Bounds.W/2, input.Bounds.Y+input.Bounds.H/2)
	view.Type("match")
	filesParity64WaitSearch(t, view, shared, changed, 2)
	filesParity64ClickRow(t, view, "first-match.go")
	view.Frame()
	first := a.rightbarCurrentTab()
	if first == nil || first.kind != "text" || !view.HasText("package first") {
		t.Fatalf("Files page did not open the first preview resource: tab=%v visible=%v", first, view.Texts())
	}
	firstSearch, ok := view.AccessByRole(ui.RoleTextField, "搜索文件")
	if !ok || firstSearch.Value != "match" {
		t.Fatalf("first preview lost the pane query: input=%+v found=%t access=%v", firstSearch, ok, view.AccessAll())
	}
	if _, ok := view.AccessByRole(ui.RoleGroup, "文件导航"); !ok {
		t.Fatalf("Files page opened a preview without its pane navigator: %v", view.AccessAll())
	}

	if !owner.selectTab(filesTab.id) {
		t.Fatal("could not return to the Files page")
	}
	view.Frame()
	secondSearch, ok := view.AccessByRole(ui.RoleTextField, "搜索文件")
	if !ok || secondSearch.Value != "match" || !filesParity64HasRow(view, "second-match.go") {
		t.Fatalf("Files page did not retain its search before opening another preview: input=%+v visible=%v", secondSearch, view.Texts())
	}
	filesParity64ClickRow(t, view, "second-match.go")
	view.Frame()
	second := a.rightbarCurrentTab()
	if second == nil || second.kind != "text" || second.id == first.id || !view.HasText("package second") {
		t.Fatalf("Files page did not open a distinct second preview tab: first=%v second=%v visible=%v", first, second, view.Texts())
	}
	secondSearch, ok = view.AccessByRole(ui.RoleTextField, "搜索文件")
	if !ok || secondSearch.Value != "match" || !filesParity64HasRow(view, "first-match.go") || !filesParity64HasRow(view, "second-match.go") {
		t.Fatalf("second preview did not retain the shared query and results: input=%+v visible=%v", secondSearch, view.Texts())
	}
	if !owner.selectTab(first.id) {
		t.Fatal("could not reselect the first preview tab")
	}
	view.Frame()
	firstSearch, ok = view.AccessByRole(ui.RoleTextField, "搜索文件")
	if !ok || firstSearch.Value != "match" || !view.HasText("package first") || !filesParity64HasRow(view, "second-match.go") {
		t.Fatalf("first preview did not recover shared search/tree state: input=%+v visible=%v", firstSearch, view.Texts())
	}
	filesParity64SavePNG(t, view, "files-preview-shared-tabs.png")

	clickNativeWorkspace(t, view, "收起文件树")
	view.Frame()
	if view.HasText("文件导航") || !view.HasText("package first") {
		t.Fatal("dismissing the tree should leave the current document visible")
	}
	clickNativeWorkspace(t, view, "显示文件树")
	view.Frame()
	firstSearch, ok = view.AccessByRole(ui.RoleTextField, "搜索文件")
	if !ok || firstSearch.Value != "match" || !filesParity64HasRow(view, "first-match.go") || !filesParity64HasRow(view, "second-match.go") {
		t.Fatal("closing the tree cleared the search or its results")
	}
	if err := view.Click("清空搜索"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if !filesParity64HasRow(view, "item-00.txt") {
		t.Fatalf("preview lost the Files page's expanded src directory: %v", view.Texts())
	}
	navigator, ok := view.AccessByRole(ui.RoleGroup, "文件导航")
	if !ok {
		t.Fatal("missing preview navigator")
	}
	view.Scroll(navigator.Bounds.X+navigator.Bounds.W/2, navigator.Bounds.Y+navigator.Bounds.H/2, 0, 360)
	view.Frame()
	row := filesParity64FirstVisibleItem(view, navigator.Bounds)
	if row == "" || row == "item-00.txt" {
		t.Fatalf("tree did not scroll to a later item: row=%q access=%v", row, view.AccessAll())
	}
	if !owner.selectTab(second.id) {
		t.Fatal("could not select the second preview for scroll verification")
	}
	view.Frame()
	navigator, _ = view.AccessByRole(ui.RoleGroup, "文件导航")
	currentRow := filesParity64FirstVisibleItem(view, navigator.Bounds)
	if currentRow != row {
		t.Fatalf("same-pane preview lost tree scroll position: got %q want %q", currentRow, row)
	}
	if !owner.selectTab(filesTab.id) {
		t.Fatal("could not select the Files page for scroll verification")
	}
	view.Frame()
	var listBounds ui.Rect
	for _, access := range view.AccessAll() {
		if access.Role == ui.RoleList && access.Bounds.W < 1000 {
			listBounds = access.Bounds
		}
	}
	if listBounds.H == 0 {
		t.Fatal("Files page list viewport is missing")
	}
	pageRow := filesParity64FirstVisibleItem(view, listBounds)
	filesParity64SavePNG(t, view, "files-page-scroll.png")
	if pageRow != row {
		t.Fatalf("Files page lost preview tree scroll position: got %q want %q", pageRow, row)
	}
}

func filesParity64WaitSearch(t *testing.T, view *ui.Tester, files *sidebarFilesPane, changed <-chan struct{}, count int) {
	t.Helper()
	guard := time.NewTimer(time.Minute)
	defer guard.Stop()
	for {
		result := files.controller.Snapshot().Search
		if result != nil && !result.Pending && result.Result != nil {
			if result.Result.Count != count {
				t.Fatalf("search settled with %d results, want %d: %+v", result.Result.Count, count, result)
			}
			view.Frame()
			return
		}
		select {
		case <-changed:
		case <-guard.C:
			t.Fatal("file search did not settle")
		}
	}
}

func filesParity64HasRow(view *ui.Tester, name string) bool {
	for _, row := range view.AccessAll() {
		if row.Role == ui.RoleButton && strings.ReplaceAll(row.Name, " ", "") == name {
			return true
		}
	}
	return false
}

func filesParity64ClickRow(t *testing.T, view *ui.Tester, name string) {
	t.Helper()
	for _, row := range view.AccessAll() {
		if row.Role == ui.RoleButton && strings.ReplaceAll(row.Name, " ", "") == name && row.Bounds.W > 0 && row.Bounds.H > 0 {
			view.ClickAt(row.Bounds.X+row.Bounds.W/2, row.Bounds.Y+row.Bounds.H/2)
			return
		}
	}
	t.Fatalf("missing visible tree row %q: %v", name, view.AccessAll())
}

func filesParity64FirstVisibleItem(view *ui.Tester, bounds ui.Rect) string {
	name := ""
	top := bounds.Y + bounds.H
	for _, row := range view.AccessAll() {
		if row.Role == ui.RoleButton && strings.HasPrefix(row.Name, "item-") && !row.Offscreen &&
			row.Bounds.X >= bounds.X && row.Bounds.X < bounds.X+bounds.W && row.Bounds.H > 0 &&
			row.Bounds.Y >= bounds.Y && row.Bounds.Y < top {
			name, top = row.Name, row.Bounds.Y
		}
	}
	return name
}

func filesParity64Close(a *desktop) {
	for _, files := range a.sidebarFiles {
		if files.controller != nil {
			files.controller.Close()
		}
	}
}

func filesParity64SavePNG(t *testing.T, view *ui.Tester, name string) {
	t.Helper()
	dir := os.Getenv("DSH_FILES64_EVIDENCE")
	if dir == "" {
		dir = t.ArtifactDir()
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name)
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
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
