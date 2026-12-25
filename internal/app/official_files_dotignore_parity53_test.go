package app

import (
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"

	"dsh-mygo/internal/core/workspace"
	"dsh-mygo/internal/features/sidebar/sidebarfiles"
	"github.com/egoist/mygo/ui"
)

// These fixtures are compared with the fixed alpha2 package's rg 15.0.0;
// the full argv and answers are recorded in parity53/files/dotignore-oracle-after.json.
// Go fixtures use R: lexical isolation; rg used a physical Temp fixture because
// rg canonicalizes subst paths and would discover the checkout's ancestor .git.
func TestFilesDotIgnoreFallbackPinnedRules(t *testing.T) {
	type fixture struct {
		name      string
		files     map[string]string
		want      []string
		workspace string
		hidden    bool
		noIgnore  bool
		excluded  []string
	}
	hiddenFiles := map[string]string{".ignore": "!.hidden.txt\n!.secret/\n", ".hidden.txt": "x", ".plain.txt": "x", ".secret/child.txt": "x", "keep.txt": "x"}
	cases := []fixture{
		{name: "no repository dotignore remains active", files: map[string]string{".ignore": "blocked.txt\n", ".gitignore": "git-only.txt\n", "blocked.txt": "x", "git-only.txt": "x", "keep.txt": "x"}, want: []string{"git-only.txt", "keep.txt"}},
		{name: "parent dotignore beats deeper git whitelist", files: map[string]string{".git/config": "", ".ignore": "blocked.txt\n", "sub/.gitignore": "!blocked.txt\n", "sub/blocked.txt": "x", "sub/keep.txt": "x"}, want: []string{"sub/keep.txt"}},
		{name: "parent dotignore whitelist beats deeper git exclusion", files: map[string]string{".git/config": "", ".ignore": "!revived.txt\n", "sub/.gitignore": "*.txt\n", "sub/revived.txt": "x", "sub/blocked.txt": "x"}, want: []string{"sub/revived.txt"}},
		{name: "nested dotignore negates parent", files: map[string]string{".ignore": "*.txt\n", "sub/.ignore": "!keep.txt\n", "sub/keep.txt": "x", "sub/blocked.txt": "x", "blocked.txt": "x"}, want: []string{"sub/keep.txt"}},
		{name: "dotignore crosses nested repository", files: map[string]string{".ignore": "blocked.txt\n", ".gitignore": "outer.txt\n", "repo/.git/config": "", "repo/.gitignore": "inner.txt\n", "repo/blocked.txt": "x", "repo/outer.txt": "x", "repo/inner.txt": "x", "repo/keep.txt": "x"}, want: []string{"repo/keep.txt", "repo/outer.txt"}},
		{name: "repository ancestor dotignore", workspace: "workspace", files: map[string]string{".git/config": "", ".ignore": "ancestor.txt\n", "workspace/ancestor.txt": "x", "workspace/keep.txt": "x", "outside.txt": "outside workspace"}, want: []string{"keep.txt"}},
		{name: "ignored directory prunes child dotignore", files: map[string]string{".ignore": "blocked/\n", "blocked/.ignore": "!keep.txt\n", "blocked/keep.txt": "x", "keep.txt": "x"}, want: []string{"keep.txt"}},
		{name: "higher source restores gitignored directory before pruning", files: map[string]string{".git/config": "", ".gitignore": "blocked/\n", ".ignore": "!blocked/\n", "blocked/keep.txt": "x"}, want: []string{"blocked/keep.txt"}},
		{name: "same file last match and anchor", files: map[string]string{".ignore": "*.txt\n!keep.txt\nkeep.txt\n!/root.txt\n", "keep.txt": "x", "root.txt": "x", "sub/root.txt": "x"}, want: []string{"root.txt"}},
		{name: "hidden whitelist API answer", files: hiddenFiles, want: []string{".hidden.txt", ".secret/child.txt", "keep.txt"}},
		{name: "respect false retains hidden filter", files: hiddenFiles, noIgnore: true, want: []string{"keep.txt"}},
		{name: "respect false includes hidden when requested", files: hiddenFiles, hidden: true, noIgnore: true, want: []string{".hidden.txt", ".plain.txt", ".secret/child.txt", "keep.txt"}},
		{name: "hidden true still respects dotignore", files: map[string]string{".ignore": ".blocked.txt\n", ".blocked.txt": "x", ".keep.txt": "x", "keep.txt": "x"}, hidden: true, want: []string{".keep.txt", "keep.txt"}},
		{name: "explicit exclusions beat dotignore whitelist", files: map[string]string{".ignore": "!excluded.txt\n", "excluded.txt": "x", "keep.txt": "x"}, excluded: []string{"excluded.txt"}, want: []string{"keep.txt"}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			root := filesRepositoryTempDir(t)
			writeFiles(t, root, test.files)
			workspaceRoot := filepath.Join(root, filepath.FromSlash(test.workspace))
			request := sidebarfiles.WorkspaceSearchRequest{Query: ".txt", IncludeHidden: test.hidden, RespectGitignore: !test.noIgnore, ExcludedPaths: test.excluded}
			for _, route := range []string{"nil Host", "Host failure"} {
				t.Run(route, func(t *testing.T) {
					search := (&desktop{}).workspaceFilesSearch(workspaceRoot)
					var client *fakeWorkspaceFilesSearchClient
					if route == "Host failure" {
						client = &fakeWorkspaceFilesSearchClient{err: errors.New("workspace-file/search-failed: dotignore fixture")}
						search = workspaceFilesSearchWithClient(client, (&desktop{}).localWorkspaceSearch(workspaceRoot))
					}
					answer, failure := search("dotignore-parity53", request, nil)
					if failure != nil || answer.Incomplete || answer.Truncated {
						t.Fatalf("real fallback did not complete: answer=%+v failure=%+v", answer, failure)
					}
					if client != nil && (client.calls != 1 || client.sessionID != "dotignore-parity53" || client.request.IncludeHidden != request.IncludeHidden || client.request.RespectGitignore != request.RespectGitignore) {
						t.Fatalf("Host failure route not exercised: %+v", client)
					}
					got := make([]string, 0, len(answer.Matches))
					for _, match := range answer.Matches {
						if match.Kind != sidebarfiles.KindFile {
							t.Errorf("expected file-only .txt fixture, got %+v", match)
						}
						got = append(got, match.Path)
					}
					sort.Strings(got)
					want := append([]string(nil), test.want...)
					sort.Strings(want)
					if !reflect.DeepEqual(got, want) {
						t.Errorf("fallback matches=%v, want pinned-rg matches=%v", got, want)
					}
				})
			}
		})
	}
}

// Native searches/settings/preview are driven through their actual UI events.
// The hidden whitelist API case above deliberately makes no UI-visibility claim.
func TestFilesDotIgnoreNativeSettingsAndPreview(t *testing.T) {
	root := filesRepositoryTempDir(t)
	const name = "dotignore-preview.txt"
	const contents = "Dotignore preview loaded from the real filesystem."
	writeFiles(t, root, map[string]string{".ignore": name + "\n", name: contents, ".hidden-preview.txt": "hidden fixture"})
	a := &desktop{sessionID: "dotignore-native-parity53", project: workspace.Project{Path: root, Name: "工作区"}}
	a.nativeWorkspace = nativeWorkspaceState{project: root, sessions: map[string]*nativeWorkspaceSession{a.sessionID: {id: a.sessionID, open: true}}}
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
	if !a.sidebarFilesPrefs(files).RespectGitignore || a.sidebarFilesPrefs(files).ShowHidden {
		t.Fatal("fixture must use real default ignore and hidden settings")
	}
	clickNativeWorkspace(t, view, "搜索文件")
	typeFilesRepositoryQuery(t, view, name)
	count := waitParentIgnoreNativeSearch(t, view, files, name, true)
	saveFilesDotIgnoreImage(t, view, "ignore-enabled")
	if count != 0 || parentIgnoreNativeHasRow(view, name) {
		t.Errorf("no-repository dotignore did not hide file: count=%d texts=%v", count, view.Texts())
	}
	clickParentIgnoreNativePreference(t, view, true)
	if a.sidebarFilesPrefs(files).RespectGitignore {
		t.Fatal("actual checkbox did not disable ignore")
	}
	if count = waitParentIgnoreNativeSearch(t, view, files, name, false); count != 1 {
		t.Fatalf("ignore disabled count=%d, want 1", count)
	}
	requireFilesRepositoryRow(t, view, name, true)
	saveFilesDotIgnoreImage(t, view, "ignore-disabled")
	clickFilesRepositoryRow(t, view, name)
	requireNativeWorkspaceText(t, view, contents, true)
	saveFilesDotIgnoreImage(t, view, "real-text-preview")
	clickNativeWorkspace(t, view, "关闭标签页 · "+name)
	typeFilesRepositoryQuery(t, view, ".hidden-preview.txt")
	if count = waitParentIgnoreNativeSearch(t, view, files, ".hidden-preview.txt", false); count != 0 {
		t.Errorf("respect false unexpectedly exposed hidden file: count=%d", count)
	}
	clickNativeWorkspace(t, view, "显示隐藏项")
	if !a.sidebarFilesPrefs(files).ShowHidden {
		t.Fatal("actual hidden button did not enable hidden results")
	}
	if count = waitParentIgnoreNativeSearch(t, view, files, ".hidden-preview.txt", false); count != 1 {
		t.Fatalf("hidden toggle count=%d, want 1", count)
	}
	requireFilesRepositoryRow(t, view, ".hidden-preview.txt", true)
	saveFilesDotIgnoreImage(t, view, "respect-false-hidden-enabled")
	clickNativeWorkspace(t, view, "显示隐藏项")
	typeFilesRepositoryQuery(t, view, name)
	if count = waitParentIgnoreNativeSearch(t, view, files, name, false); count != 1 {
		t.Fatalf("return to plain file count=%d, want 1", count)
	}
	clickParentIgnoreNativePreference(t, view, false)
	if !a.sidebarFilesPrefs(files).RespectGitignore {
		t.Fatal("actual checkbox did not enable ignore")
	}
	count = waitParentIgnoreNativeSearch(t, view, files, name, true)
	saveFilesDotIgnoreImage(t, view, "ignore-reenabled")
	if count != 0 || parentIgnoreNativeHasRow(view, name) {
		t.Errorf("reenabling dotignore did not hide file: count=%d texts=%v", count, view.Texts())
	}
}

func saveFilesDotIgnoreImage(t *testing.T, view *ui.Tester, name string) {
	t.Helper()
	directory := os.Getenv("DSH_MYGO_FILES_DOTIGNORE_EVIDENCE")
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
