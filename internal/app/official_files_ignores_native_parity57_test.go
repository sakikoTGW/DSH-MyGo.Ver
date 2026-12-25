package app

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"dsh-mygo/internal/core/workspace"
	"github.com/egoist/mygo/ui"
)

func TestFilesGlobalAncestorNativeSettingsAndPreviewParity57(t *testing.T) {
	for _, source := range []string{"global", "ancestor-dotignore"} {
		t.Run(source, func(t *testing.T) {
			base := filesRepositoryTempDir(t)
			project := filepath.Join(base, "tree", "workspace")
			const name = "ignores-preview.txt"
			const contents = "Global and ancestor ignore preview read from the real filesystem."
			writeFiles(t, project, map[string]string{name: contents})
			a := &desktop{
				stateDir:  filepath.Join(base, "state"),
				sessionID: "files-ignores-parity57",
				project:   workspace.Project{Path: project, Name: "工作区"},
			}
			if source == "global" {
				writeFiles(t, project, map[string]string{".git/config": ""})
				writeFiles(t, runtimeStateDir(a.stateDir, project), map[string]string{
					".gitconfig": "[core]\nexcludesFile = ~/files.ignore\n", "files.ignore": name + "\n",
				})
			} else {
				writeFiles(t, filepath.Dir(project), map[string]string{".ignore": name + "\n"})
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
			clickNativeWorkspace(t, view, "搜索文件")
			typeFilesRepositoryQuery(t, view, name)
			count := waitParentIgnoreNativeSearch(t, view, files, name, true)
			saveFilesIgnoreImageParity57(t, view, source+"-01-enabled")
			if count != 0 || parentIgnoreNativeHasRow(view, name) {
				t.Errorf("enabled %s ignore left result visible: count=%d", source, count)
			}
			clickParentIgnoreNativePreference(t, view, true)
			count = waitParentIgnoreNativeSearch(t, view, files, name, false)
			if a.sidebarFilesPrefs(files).RespectGitignore || count != 1 {
				t.Fatalf("actual settings did not restore ignored file: count=%d", count)
			}
			requireFilesRepositoryRow(t, view, name, true)
			saveFilesIgnoreImageParity57(t, view, source+"-02-disabled")
			clickFilesRepositoryRow(t, view, name)
			requireNativeWorkspaceText(t, view, contents, true)
			saveFilesIgnoreImageParity57(t, view, source+"-03-preview")
			clickNativeWorkspace(t, view, "关闭标签页 · "+name)
			clickParentIgnoreNativePreference(t, view, false)
			count = waitParentIgnoreNativeSearch(t, view, files, name, true)
			saveFilesIgnoreImageParity57(t, view, source+"-04-reenabled")
			if !a.sidebarFilesPrefs(files).RespectGitignore || count != 0 || parentIgnoreNativeHasRow(view, name) {
				t.Errorf("reenabling %s ignore left result visible: count=%d", source, count)
			}
		})
	}
}

func saveFilesIgnoreImageParity57(t *testing.T, view *ui.Tester, name string) {
	t.Helper()
	directory := os.Getenv("DSH_MYGO_FILES_IGNORE_EVIDENCE")
	if directory == "" {
		directory = t.ArtifactDir()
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
