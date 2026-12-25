package app

import (
	"os"
	"path/filepath"
	"testing"

	"dsh-mygo/internal/core/workspace"
)

// Pinned alpha.2 packages/client/ui-sidebar-files/src/client/face.ts:722-725
// refreshes the tree and calls searchAgain for the pane's active query.
// Reload therefore refreshes both views of the real workspace, not just its tree.
func TestFilesReloadRefreshesActiveSearchAndPreview(t *testing.T) {
	root := filesRepositoryTempDir(t)
	a := &desktop{
		sessionID: "files-reload-search",
		project:   workspace.Project{Path: root, Name: "Reload fixture"},
	}
	a.nativeWorkspace = nativeWorkspaceState{
		project: root,
		sessions: map[string]*nativeWorkspaceSession{
			a.sessionID: {id: a.sessionID, open: true},
		},
	}
	a.openRightbarRecord("files", "", false)
	a.rightbarPanel().selectTab(a.rightbarPanel().tabs[0].id)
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
	clickNativeWorkspace(t, view, "搜索文件")
	typeFilesRepositoryQuery(t, view, "reload-needle")
	waitFilesRepositoryResult(t, view, files, "reload-needle", 0, true)
	requireFilesRepositoryRow(t, view, "reload-needle.txt", false)
	saveFilesRepositoryImage(t, view, "reload-search-before-file")

	const contents = "Reload refreshes the actual searched file and its preview."
	if err := os.WriteFile(filepath.Join(root, "reload-needle.txt"), []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	clickNativeWorkspace(t, view, "重新读取")
	waitFilesRepositoryResult(t, view, files, "reload-needle", 1, true)
	requireFilesRepositoryRow(t, view, "reload-needle.txt", true)
	saveFilesRepositoryImage(t, view, "reload-search-after-file")
	clickFilesRepositoryRow(t, view, "reload-needle.txt")
	requireNativeWorkspaceText(t, view, contents, true)
	saveFilesRepositoryImage(t, view, "reload-search-real-preview")
}
