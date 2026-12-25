package app

import (
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dsh-mygo/internal/core/workspace"
	"dsh-mygo/internal/features/sidebar/sidebarfiles"
	"github.com/egoist/mygo/ui"
)

// This drives the actual Files page, its search/settings events and its text
// preview reader. The filesystem, search and preview I/O are all real.
func TestFilesNativeRepositoryIgnoreLifecycleAndPreview(t *testing.T) {
	root := filesRepositoryTempDir(t)
	a := &desktop{
		sessionID: "files-repository-native",
		project:   workspace.Project{Path: root, Name: "工作区"},
	}
	a.nativeWorkspace = nativeWorkspaceState{
		project: root,
		sessions: map[string]*nativeWorkspaceSession{
			a.sessionID: {id: a.sessionID, open: true},
		},
	}
	a.openRightbarRecord("files", "", false)
	a.rightbarPanel().selectTab(a.rightbarPanel().tabs[0].id)
	rightbarWidthPreference = rightbarWidthState{}
	rightbarDragState = rightbarDrag{}
	const name = "repo-visible.txt"
	const contents = "Repository detection file preview from real filesystem."
	writeFiles(t, a.project.Path, map[string]string{
		".gitignore": name + "\n",
		name:         contents,
	})
	view := renderRightbar(a)
	view.SetLocale("zh-CN")
	var files *sidebarFilesPane
	for _, candidate := range a.sidebarFiles {
		files = candidate
	}
	if files == nil {
		t.Fatal("actual Files page did not mount")
	}
	t.Cleanup(files.controller.Close)
	if !a.sidebarFilesPrefs(files).RespectGitignore {
		t.Fatal("fixture must start with the real default ignore preference enabled")
	}
	clickNativeWorkspace(t, view, "搜索文件")
	typeFilesRepositoryQuery(t, view, "repo-visible")
	waitFilesRepositoryResult(t, view, files, "repo-visible", 1, true)
	requireFilesRepositoryRow(t, view, name, true)
	saveFilesRepositoryImage(t, view, "no-repository-visible-result")
	clickFilesRepositoryRow(t, view, name)
	requireNativeWorkspaceText(t, view, contents, true)
	clickNativeWorkspace(t, view, "关闭标签页 · "+name)

	if err := os.Mkdir(filepath.Join(a.project.Path, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	// Changing the query through the field starts a fresh real search, without
	// relying on the directory watcher to notice a repository marker.
	typeFilesRepositoryQuery(t, view, name)
	waitFilesRepositoryResult(t, view, files, name, 0, true)
	requireFilesRepositoryRow(t, view, name, false)
	requireNativeWorkspaceText(t, view, sidebarfiles.Zh(sidebarfiles.KeySearchEmpty), true)
	saveFilesRepositoryImage(t, view, "repository-rule-hides-result")

	clickNativeWorkspace(t, view, "搜索设置")
	view.Frame()
	saveFilesRepositoryImage(t, view, "repository-search-settings-before-toggle")
	box, ok := view.AccessByRole(ui.RoleCheckBox, "忽略文件")
	if !ok || !box.Checked {
		t.Fatalf("real settings ignore checkbox is not enabled: found=%t checkbox=%+v", ok, box)
	}
	if box.Bounds.W <= 0 || box.Bounds.H <= 0 || box.Bounds.X < 0 || box.Bounds.Y < 0 ||
		box.Bounds.X+box.Bounds.W > 1400 || box.Bounds.Y+box.Bounds.H > 700 {
		dialog, found := view.AccessByRole(ui.RoleDialog, "搜索设置")
		if !found || dialog.Bounds.W <= 0 || dialog.Bounds.H <= 0 {
			t.Fatalf("settings scroll container is not visible: found=%t dialog=%+v checkbox=%+v", found, dialog, box)
		}
		scrolled := false
		for _, area := range view.AccessAll() {
			if area.Role == ui.RoleScroll && area.Bounds.W > 0 && area.Bounds.H > 0 &&
				area.Bounds.X >= dialog.Bounds.X && area.Bounds.Y >= dialog.Bounds.Y &&
				area.Bounds.X+area.Bounds.W <= dialog.Bounds.X+dialog.Bounds.W &&
				area.Bounds.Y+area.Bounds.H <= dialog.Bounds.Y+dialog.Bounds.H {
				view.Scroll(area.Bounds.X+area.Bounds.W/2, area.Bounds.Y+area.Bounds.H/2, 0, -10000)
				scrolled = true
				break
			}
		}
		if !scrolled {
			t.Fatalf("settings has no visible native scroll element: dialog=%+v checkbox=%+v", dialog, box)
		}
		view.Frame()
		saveFilesRepositoryImage(t, view, "repository-search-settings-after-scroll")
		box, ok = view.AccessByRole(ui.RoleCheckBox, "忽略文件")
	}
	if !ok || box.Bounds.W <= 0 || box.Bounds.H <= 0 || box.Bounds.X < 0 || box.Bounds.Y < 0 ||
		box.Bounds.X+box.Bounds.W > 1400 || box.Bounds.Y+box.Bounds.H > 700 {
		t.Fatalf("real settings ignore checkbox is outside native viewport: found=%t checkbox=%+v", ok, box)
	}
	view.ClickAt(box.Bounds.X+box.Bounds.W/2, box.Bounds.Y+box.Bounds.H/2)
	view.Frame()
	if a.sidebarFilesPrefs(files).RespectGitignore {
		t.Fatalf("clicking the real settings checkbox did not disable the ignore preference: checkbox=%+v", box)
	}
	view.Key(0, ui.KeyEscape)
	if files.searchSettingsOpen || a.sidebarFilesPrefs(files).RespectGitignore {
		t.Fatal("settings event did not disable ignore and close the panel")
	}
	waitFilesRepositoryResult(t, view, files, name, 1, false)
	requireFilesRepositoryRow(t, view, name, true)
	saveFilesRepositoryImage(t, view, "ignore-disabled-result-visible")
	clickFilesRepositoryRow(t, view, name)
	requireNativeWorkspaceText(t, view, contents, true)
	saveFilesRepositoryImage(t, view, "restored-result-real-text-preview")
}

func typeFilesRepositoryQuery(t *testing.T, view *ui.Tester, query string) {
	t.Helper()
	field, ok := view.AccessByRole(ui.RoleTextField, "搜索文件")
	if !ok {
		t.Fatal("actual Files search field is missing")
	}
	view.ClickAt(field.Bounds.X+field.Bounds.W/2, field.Bounds.Y+field.Bounds.H/2)
	view.Key(ui.Ctrl, ui.KeyA)
	view.Type(query)
}

func waitFilesRepositoryResult(t *testing.T, view *ui.Tester, files *sidebarFilesPane, query string, count int, ignored bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		view.Frame()
		search := files.controller.Snapshot().Search
		if search != nil && !search.Pending && search.Result != nil &&
			search.Result.Query == query && search.Result.Count == count && search.Result.Ignored == ignored {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("actual Files search did not settle: query=%q count=%d ignored=%t search=%+v", query, count, ignored, files.controller.Snapshot().Search)
}

func requireFilesRepositoryRow(t *testing.T, view *ui.Tester, name string, visible bool) {
	t.Helper()
	found := false
	for _, row := range view.AccessAll() {
		if row.Role == ui.RoleButton && strings.ReplaceAll(row.Name, " ", "") == name {
			if row.Bounds.W <= 0 || row.Bounds.H <= 0 || row.Bounds.X < 0 || row.Bounds.Y < 0 ||
				row.Bounds.X+row.Bounds.W > 1400 || row.Bounds.Y+row.Bounds.H > 700 {
				t.Fatalf("Files result is outside native viewport: %+v", row)
			}
			found = true
		}
	}
	if found != visible {
		t.Fatalf("visible actionable result %q=%t, want %t; texts=%v", name, found, visible, view.Texts())
	}
}

func clickFilesRepositoryRow(t *testing.T, view *ui.Tester, name string) {
	t.Helper()
	requireFilesRepositoryRow(t, view, name, true)
	for _, row := range view.AccessAll() {
		if row.Role == ui.RoleButton && strings.ReplaceAll(row.Name, " ", "") == name {
			view.ClickAt(row.Bounds.X+row.Bounds.W/2, row.Bounds.Y+row.Bounds.H/2)
			view.Frame()
			return
		}
	}
	t.Fatalf("missing clickable Files result %q", name)
}

func saveFilesRepositoryImage(t *testing.T, view *ui.Tester, name string) {
	t.Helper()
	directory := os.Getenv("DSH_FILES_REPOSITORY_EVIDENCE")
	if directory == "" {
		return
	}
	if err := os.MkdirAll(directory, 0o755); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(filepath.Join(directory, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := png.Encode(file, view.Image()); err != nil {
		t.Fatal(err)
	}
}
