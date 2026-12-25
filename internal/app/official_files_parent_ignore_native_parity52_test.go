package app

import (
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dsh-mygo/internal/core/workspace"
	"github.com/egoist/mygo/ui"
)

// Only the initial desktop/session fixture is installed directly. Searches,
// preference changes, result selection and preview use the actual Files UI.
func TestFilesParentIgnoreNativeSearchSettingsAndPreview(t *testing.T) {
	for _, source := range []string{"parent-gitignore", "repository-info-exclude"} {
		t.Run(source, func(t *testing.T) {
			root := filesRepositoryTempDir(t)
			const name = "parent-preview.txt"
			const contents = "Parent ignore fixture preview read from the real filesystem."
			fixture := map[string]string{
				".git/config":       "",
				"workspace/" + name: contents,
			}
			if source == "parent-gitignore" {
				fixture[".gitignore"] = name + "\n"
			} else {
				fixture[".git/info/exclude"] = name + "\n"
			}
			writeFiles(t, root, fixture)
			project := filepath.Join(root, "workspace")
			a := &desktop{
				sessionID: "files-parent-ignore-parity52",
				project:   workspace.Project{Path: project, Name: "工作区"},
			}
			a.nativeWorkspace = nativeWorkspaceState{
				project: project,
				sessions: map[string]*nativeWorkspaceSession{
					a.sessionID: {id: a.sessionID, open: true},
				},
			}
			a.openRightbarRecord("files", "", false)
			a.rightbarPanel().selectTab(a.rightbarPanel().tabs[0].id)
			previousWidth, previousDrag := rightbarWidthPreference, rightbarDragState
			rightbarWidthPreference, rightbarDragState = rightbarWidthState{}, rightbarDrag{}
			t.Cleanup(func() { rightbarWidthPreference, rightbarDragState = previousWidth, previousDrag })
			view := renderRightbar(a)
			view.SetLocale("zh-CN")
			var files *sidebarFilesPane
			for _, candidate := range a.sidebarFiles {
				files = candidate
			}
			if files == nil || files.controller == nil {
				t.Fatal("actual Files page did not mount")
			}
			t.Cleanup(files.controller.Close)
			if !a.sidebarFilesPrefs(files).RespectGitignore {
				t.Fatal("fixture must use the real default enabled ignore preference")
			}
			clickNativeWorkspace(t, view, "搜索文件")
			typeFilesRepositoryQuery(t, view, name)
			count := waitParentIgnoreNativeSearch(t, view, files, name, true)
			saveParentIgnoreNativeImage(t, view, source+"-ignore-enabled")
			if count != 0 || parentIgnoreNativeHasRow(view, name) {
				t.Errorf("parent rule did not hide the visible search result: count=%d texts=%v", count, view.Texts())
			}

			clickParentIgnoreNativePreference(t, view, true)
			if a.sidebarFilesPrefs(files).RespectGitignore {
				t.Fatal("clicking actual settings checkbox did not disable ignore")
			}
			count = waitParentIgnoreNativeSearch(t, view, files, name, false)
			if count != 1 {
				t.Fatalf("disabling ignore did not restore the file: count=%d texts=%v", count, view.Texts())
			}
			requireFilesRepositoryRow(t, view, name, true)
			saveParentIgnoreNativeImage(t, view, source+"-ignore-disabled")
			clickFilesRepositoryRow(t, view, name)
			requireNativeWorkspaceText(t, view, contents, true)
			saveParentIgnoreNativeImage(t, view, source+"-real-text-preview")
			clickNativeWorkspace(t, view, "关闭标签页 · "+name)

			clickParentIgnoreNativePreference(t, view, false)
			if !a.sidebarFilesPrefs(files).RespectGitignore {
				t.Fatal("clicking actual settings checkbox did not enable ignore")
			}
			count = waitParentIgnoreNativeSearch(t, view, files, name, true)
			saveParentIgnoreNativeImage(t, view, source+"-ignore-reenabled")
			if count != 0 || parentIgnoreNativeHasRow(view, name) {
				t.Errorf("reenabling ignore did not hide the file again: count=%d texts=%v", count, view.Texts())
			}
		})
	}
}

func waitParentIgnoreNativeSearch(t *testing.T, view *ui.Tester, files *sidebarFilesPane, query string, ignored bool) int {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		view.Frame()
		search := files.controller.Snapshot().Search
		if search != nil && !search.Pending && search.Result != nil && search.Result.Query == query && search.Result.Ignored == ignored {
			return search.Result.Count
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("actual Files search did not settle: query=%q ignored=%t search=%+v", query, ignored, files.controller.Snapshot().Search)
	return 0
}

func parentIgnoreNativeHasRow(view *ui.Tester, name string) bool {
	for _, row := range view.AccessAll() {
		if row.Role == ui.RoleButton && strings.ReplaceAll(row.Name, " ", "") == name && row.Bounds.W > 0 && row.Bounds.H > 0 {
			return true
		}
	}
	return false
}

func clickParentIgnoreNativePreference(t *testing.T, view *ui.Tester, checked bool) {
	t.Helper()
	clickNativeWorkspace(t, view, "搜索设置")
	view.Frame()
	box, ok := view.AccessByRole(ui.RoleCheckBox, "忽略文件")
	if !ok || box.Checked != checked {
		t.Fatalf("actual ignore checkbox has unexpected state: found=%t checkbox=%+v wantChecked=%t", ok, box, checked)
	}
	inside := func(box ui.AccessInfo) bool {
		return box.Bounds.W > 0 && box.Bounds.H > 0 && box.Bounds.X >= 0 && box.Bounds.Y >= 0 &&
			box.Bounds.X+box.Bounds.W <= 1400 && box.Bounds.Y+box.Bounds.H <= 700
	}
	if !inside(box) {
		dialog, found := view.AccessByRole(ui.RoleDialog, "搜索设置")
		if !found || dialog.Bounds.W <= 0 || dialog.Bounds.H <= 0 {
			t.Fatalf("actual settings dialog is missing: %+v", dialog)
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
			t.Fatal("actual settings dialog has no visible native scroll container")
		}
		view.Frame()
		box, ok = view.AccessByRole(ui.RoleCheckBox, "忽略文件")
	}
	if !ok || !inside(box) || box.Checked != checked {
		t.Fatalf("actual ignore checkbox is not clickable: found=%t checkbox=%+v", ok, box)
	}
	view.ClickAt(box.Bounds.X+box.Bounds.W/2, box.Bounds.Y+box.Bounds.H/2)
	view.Frame()
	view.Key(0, ui.KeyEscape)
	view.Frame()
}

func saveParentIgnoreNativeImage(t *testing.T, view *ui.Tester, name string) {
	t.Helper()
	directory := os.Getenv("DSH_MYGO_FILES_PARENT_IGNORE_EVIDENCE")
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
	if err := png.Encode(file, view.Image()); err != nil {
		file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}
