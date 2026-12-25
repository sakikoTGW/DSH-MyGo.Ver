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

type filesWorktreeCaseParity55 struct {
	name                           string
	mode                           string
	rules, privateRules, workspace string
	files                          map[string]string
	want                           []string
	absolute, noIgnore             bool
}

// Fixture contents and expected paths mirror the 16 independent pinned-rg
// observations in parity55/files/commondir-oracle.json. Only Host transport is
// faked: both routes search real files through the production fallback.
func TestFilesWorktreeFallbackPinnedRulesParity55(t *testing.T) {
	for _, test := range []filesWorktreeCaseParity55{
		{name: "worktree_relative", rules: "blocked.txt\n", files: map[string]string{"blocked.txt": "blocked", "keep.txt": "keep"}, want: []string{"keep.txt"}},
		{name: "worktree_absolute", absolute: true, rules: "blocked.txt\n", files: map[string]string{"blocked.txt": "blocked", "keep.txt": "keep"}, want: []string{"keep.txt"}},
		{name: "worktree_anchor", rules: "/blocked.txt\n", files: map[string]string{"blocked.txt": "root", "keep.txt": "keep", "sub/blocked.txt": "nested"}, want: []string{"keep.txt", "sub/blocked.txt"}},
		{name: "worktree_pruning", rules: "pruned/\n!pruned/visible.txt\n", files: map[string]string{"keep.txt": "keep", "pruned/visible.txt": "child", "pruned/.gitignore": "!visible.txt\n"}, want: []string{"keep.txt"}},
		{name: "worktree_negation", rules: "*.txt\n!keep.txt\n", files: map[string]string{"blocked.txt": "blocked", "keep.txt": "keep", "sub/blocked.txt": "nested"}, want: []string{"keep.txt"}},
		{name: "worktree_gitignore_override", rules: "blocked.txt\n", files: map[string]string{"blocked.txt": "restored", "keep.txt": "keep", ".gitignore": "!blocked.txt\n"}, want: []string{"blocked.txt", "keep.txt"}},
		{name: "worktree_nested_gitignore_override", rules: "blocked.txt\n", files: map[string]string{"blocked.txt": "blocked", "keep.txt": "keep", "sub/blocked.txt": "restored", "sub/.gitignore": "!blocked.txt\n"}, want: []string{"keep.txt", "sub/blocked.txt"}},
		{name: "worktree_dotignore_override", rules: "blocked.txt\n", files: map[string]string{"blocked.txt": "restored", "keep.txt": "keep", ".gitignore": "blocked.txt\n", ".ignore": "!blocked.txt\n"}, want: []string{"blocked.txt", "keep.txt"}},
		{name: "worktree_dotignore_parent_restore", rules: "pruned/\n", files: map[string]string{"keep.txt": "keep", "pruned/visible.txt": "restored", ".ignore": "!pruned/\n"}, want: []string{"keep.txt", "pruned/visible.txt"}},
		{name: "worktree_respect_false", noIgnore: true, rules: "blocked.txt\npruned/\n", files: map[string]string{"blocked.txt": "blocked", "keep.txt": "keep", "pruned/visible.txt": "child", "dot.txt": "dot", ".ignore": "dot.txt\n", "git.txt": "git", ".gitignore": "git.txt\n"}, want: []string{"blocked.txt", "dot.txt", "git.txt", "keep.txt", "pruned/visible.txt"}},
		{name: "worktree_uses_common_not_private", rules: "blocked.txt\n", privateRules: "private.txt\n", files: map[string]string{"blocked.txt": "blocked", "keep.txt": "keep", "private.txt": "private"}, want: []string{"keep.txt", "private.txt"}},
		{name: "plain_gitdir_does_not_read_private_exclude", mode: "plain", privateRules: "blocked.txt\n", files: map[string]string{"blocked.txt": "visible", "keep.txt": "keep"}, want: []string{"blocked.txt", "keep.txt"}},
		{name: "worktree_missing_commondir_target", mode: "broken", privateRules: "blocked.txt\n", files: map[string]string{"blocked.txt": "visible", "keep.txt": "keep"}, want: []string{"blocked.txt", "keep.txt"}},
		{name: "ordinary_repository", mode: "ordinary", rules: "blocked.txt\n", files: map[string]string{"blocked.txt": "blocked", "keep.txt": "keep"}, want: []string{"keep.txt"}},
		{name: "ordinary_dotignore_override", mode: "ordinary", rules: "blocked.txt\n", files: map[string]string{"blocked.txt": "restored", "keep.txt": "keep", ".gitignore": "blocked.txt\n", ".ignore": "!blocked.txt\n"}, want: []string{"blocked.txt", "keep.txt"}},
		{name: "worktree_subworkspace_anchor", workspace: "sub", rules: "/blocked.txt\n", files: map[string]string{"blocked.txt": "root", "sub/blocked.txt": "nested", "sub/keep.txt": "keep"}, want: []string{"blocked.txt", "keep.txt"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := filesWorktreeFixtureParity55(t, test)
			request := sidebarfiles.WorkspaceSearchRequest{Query: ".txt", RespectGitignore: !test.noIgnore}
			for _, route := range []string{"nil_Host", "Host_failure"} {
				t.Run(route, func(t *testing.T) {
					search := (&desktop{}).workspaceFilesSearch(root)
					var client *fakeWorkspaceFilesSearchClient
					if route == "Host_failure" {
						client = &fakeWorkspaceFilesSearchClient{err: errors.New("workspace-file/search-failed: worktree fixture")}
						search = workspaceFilesSearchWithClient(client, (&desktop{}).localWorkspaceSearch(root))
					}
					answer, failure := search("worktree-parity55", request, nil)
					if failure != nil || answer.Incomplete || answer.Truncated {
						t.Fatalf("real fallback did not complete: answer=%+v failure=%+v", answer, failure)
					}
					if client != nil && (client.calls != 1 || client.sessionID != "worktree-parity55" || client.request.RespectGitignore != request.RespectGitignore) {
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

func filesWorktreeFixtureParity55(t *testing.T, test filesWorktreeCaseParity55) string {
	t.Helper()
	fixture := filesRepositoryTempDir(t)
	root := filepath.Join(fixture, "workspace")
	metadata := filepath.Join(fixture, "metadata")
	common := filepath.Join(fixture, "common")
	if test.mode == "ordinary" {
		writeFiles(t, root, map[string]string{".git/info/exclude": test.rules})
	} else {
		gitdir, commondir := "../metadata", "../common"
		if test.absolute {
			gitdir, commondir = metadata, common
		}
		writeFiles(t, root, map[string]string{".git": "gitdir: " + gitdir + "\n"})
		switch test.mode {
		case "plain":
		case "broken":
			writeFiles(t, metadata, map[string]string{"commondir": "../missing-common\n"})
		default:
			writeFiles(t, metadata, map[string]string{"commondir": commondir + "\n"})
			writeFiles(t, common, map[string]string{"info/exclude": test.rules})
		}
		if test.privateRules != "" {
			writeFiles(t, metadata, map[string]string{"info/exclude": test.privateRules})
		}
	}
	writeFiles(t, root, test.files)
	return filepath.Join(root, filepath.FromSlash(test.workspace))
}

func TestFilesWorktreeNativeSettingsAndPreviewParity55(t *testing.T) {
	const name = "worktree-preview.txt"
	const contents = "Worktree common exclude preview loaded from the real filesystem."
	root := filesWorktreeFixtureParity55(t, filesWorktreeCaseParity55{
		rules: name + "\n", files: map[string]string{name: contents},
	})
	a := &desktop{sessionID: "worktree-native-parity55", project: workspace.Project{Path: root, Name: "工作区"}}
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
	if !a.sidebarFilesPrefs(files).RespectGitignore {
		t.Fatal("fixture must use the real default ignore preference")
	}
	clickNativeWorkspace(t, view, "搜索文件")
	typeFilesRepositoryQuery(t, view, name)
	count := waitParentIgnoreNativeSearch(t, view, files, name, true)
	saveFilesWorktreeImageParity55(t, view, "01-ignore-enabled")
	if count != 0 || parentIgnoreNativeHasRow(view, name) {
		t.Errorf("common exclude did not hide the result: count=%d texts=%v", count, view.Texts())
	}
	clickParentIgnoreNativePreference(t, view, true)
	if a.sidebarFilesPrefs(files).RespectGitignore {
		t.Fatal("actual checkbox did not disable ignore")
	}
	if count = waitParentIgnoreNativeSearch(t, view, files, name, false); count != 1 {
		t.Fatalf("ignore disabled count=%d, want 1", count)
	}
	requireFilesRepositoryRow(t, view, name, true)
	saveFilesWorktreeImageParity55(t, view, "02-ignore-disabled")
	clickFilesRepositoryRow(t, view, name)
	requireNativeWorkspaceText(t, view, contents, true)
	saveFilesWorktreeImageParity55(t, view, "03-real-text-preview")
	clickNativeWorkspace(t, view, "关闭标签页 · "+name)
	clickParentIgnoreNativePreference(t, view, false)
	if !a.sidebarFilesPrefs(files).RespectGitignore {
		t.Fatal("actual checkbox did not enable ignore")
	}
	count = waitParentIgnoreNativeSearch(t, view, files, name, true)
	saveFilesWorktreeImageParity55(t, view, "04-ignore-reenabled")
	if count != 0 || parentIgnoreNativeHasRow(view, name) {
		t.Errorf("reenabling common exclude did not hide the result: count=%d texts=%v", count, view.Texts())
	}
}

func saveFilesWorktreeImageParity55(t *testing.T, view *ui.Tester, name string) {
	t.Helper()
	directory := os.Getenv("DSH_MYGO_FILES_WORKTREE_EVIDENCE")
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
