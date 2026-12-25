package app

import (
	"errors"
	"image/png"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
	"time"

	"dsh-mygo/internal/core/workspace"
	"dsh-mygo/internal/features/sidebar/sidebarfiles"
	"github.com/egoist/mygo/ui"
)

// Pinned alpha2 workspace-files/src/index.ts:395-400 rejects invalid roots.
// Exercise the real nil-Host fallback through the mounted Files search and Retry.
func TestFilesFallbackLinkRootErrorsRetry(t *testing.T) {
	for _, test := range []struct {
		name, code string
		fileRoot   bool
		deny       string
	}{
		{name: "missing-root", code: "workspace-file/not-found"},
		{name: "regular-file-root", code: "workspace-file/not-directory", fileRoot: true},
		{name: "root-stat-denied", code: "FS_PERMISSION_DENIED", deny: "stat"},
		{name: "root-list-denied", code: "FS_PERMISSION_DENIED", deny: "list"},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := filepath.Join(filesRepositoryTempDir(t), "workspace")
			if test.fileRoot {
				if err := os.WriteFile(root, []byte("not a directory"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			var restore func()
			if test.deny != "" {
				writeFiles(t, root, map[string]string{"root-recovered.txt": "Recovered workspace file."})
				restore = denyFilesLinkRootErrorsRead(t, root, test.deny)
				if _, err := os.Stat(root); test.deny == "stat" {
					if !os.IsPermission(err) {
						t.Skipf("OS metadata denial could not be enforced: stat error=%v", err)
					}
				} else if err != nil {
					t.Fatalf("list-only denial must leave root metadata readable: %v", err)
				}
				if test.deny == "list" {
					if _, err := os.ReadDir(root); !os.IsPermission(err) {
						t.Skipf("OS directory-read denial could not be enforced: readdir error=%v", err)
					}
				}
				t.Logf("real OS %s denial enforced for owned root %s", test.deny, root)
			}
			a := &desktop{
				sessionID: "files-link-root-errors-" + test.name,
				project:   workspace.Project{Path: root, Name: "Root recovery"},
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
			view := renderRightbar(a)
			view.SetLocale("zh-CN")
			var files *sidebarFilesPane
			for _, candidate := range a.sidebarFiles {
				files = candidate
			}
			if files == nil || files.controller == nil || a.client != nil {
				t.Fatal("actual nil-Host Files page did not mount")
			}
			t.Cleanup(files.controller.Close)
			clickNativeWorkspace(t, view, "搜索文件")
			const query = "root-recovered"
			typeFilesRepositoryQuery(t, view, query)
			result := waitFilesLinkRootErrorsSearch(t, view, files, query)
			saveFilesLinkRootErrorsImage(t, view, test.name+"-before-retry")
			if result.Kind != sidebarfiles.SearchFailed || result.Failure == nil || result.Failure.Code != test.code {
				t.Fatalf("invalid root must settle as SearchFailed (%s), got result=%+v; visible=%v", test.code, result, view.Texts())
			}
			line := sidebarfiles.Zh(sidebarfiles.KeySearchFailed, sidebarfiles.KV{
				Name: "message", Value: sidebarfiles.FailureLine(*result.Failure, nil),
			})
			requireNativeWorkspaceText(t, view, line, true)
			requireNativeWorkspaceText(t, view, sidebarfiles.Zh(sidebarfiles.KeySearchEmpty), false)
			retry, ok := view.AccessByRole(ui.RoleButton, sidebarfiles.Zh(sidebarfiles.KeySearchRetry))
			if !ok || retry.Disabled || retry.Bounds.W <= 0 || retry.Bounds.H <= 0 ||
				retry.Bounds.X < 0 || retry.Bounds.Y < 0 ||
				retry.Bounds.X+retry.Bounds.W > 1400 || retry.Bounds.Y+retry.Bounds.H > 700 {
				t.Fatalf("failed Files search must offer an actionable Retry: found=%t retry=%+v", ok, retry)
			}
			t.Logf("actual nil-Host Files UI: SearchFailed code=%s, enabled Retry bounds=%+v", result.Failure.Code, retry.Bounds)

			// This is the owned regular-file fixture, replaced in place by its directory.
			if test.fileRoot {
				if err := os.Remove(root); err != nil {
					t.Fatal(err)
				}
			}
			if restore != nil {
				restore()
			}
			writeFiles(t, root, map[string]string{query + ".txt": "Recovered workspace file."})
			view.ClickAt(retry.Bounds.X+retry.Bounds.W/2, retry.Bounds.Y+retry.Bounds.H/2)
			result = waitFilesLinkRootErrorsSearch(t, view, files, query)
			if result.Kind != sidebarfiles.SearchFound || result.Failure != nil || result.Count != 1 || result.Incomplete || result.Truncated {
				t.Fatalf("Retry after restoring the root must find the real file, got %+v", result)
			}
			requireFilesRepositoryRow(t, view, query+".txt", true)
			if _, ok := view.AccessByRole(ui.RoleButton, sidebarfiles.Zh(sidebarfiles.KeySearchRetry)); ok {
				t.Fatal("Retry remains after the search recovered")
			}
			requireNativeWorkspaceText(t, view, line, false)
			saveFilesLinkRootErrorsImage(t, view, test.name+"-recovered")
			t.Logf("Retry restored real Files result: query=%q count=%d", result.Query, result.Count)
		})
	}
}

// Pinned alpha2 search.ts:44-53 and search-rg.spec.ts:100-117 omit links.
// Attempt both kinds even on Windows; skip only a denied OS symlink capability.
func TestFilesFallbackLinkRootErrorsOmitsSymlinks(t *testing.T) {
	for _, test := range []struct {
		name, target string
	}{
		{name: "file-symlink", target: "target.txt"},
		{name: "dangling-symlink", target: "missing.txt"},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := filesRepositoryTempDir(t)
			writeFiles(t, root, map[string]string{"target.txt": "real target", "link-control.txt": "regular file"})
			link := filepath.Join(root, test.name)
			if err := os.Symlink(filepath.Join(root, test.target), link); err != nil {
				if errors.Is(err, fs.ErrPermission) || errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.Errno(1314)) {
					t.Skipf("attempted real %s creation; OS denied symlink capability: %v", test.name, err)
				}
				t.Fatalf("create real %s: %v", test.name, err)
			}
			info, err := os.Lstat(link)
			if err != nil || info.Mode()&fs.ModeSymlink == 0 {
				t.Fatalf("fixture must be a real symlink: info=%v error=%v", info, err)
			}
			answer, failure := (&desktop{}).workspaceFilesSearch(root)("files-links", sidebarfiles.WorkspaceSearchRequest{
				Query: "link", IncludeHidden: true, RespectGitignore: true,
			}, nil)
			if failure != nil || answer.Incomplete || answer.Truncated || len(answer.Matches) != 1 ||
				answer.Matches[0].Path != "link-control.txt" || answer.Matches[0].Kind != sidebarfiles.KindFile {
				t.Fatalf("real nil-Host Files search must omit %s and retain regular files: answer=%+v failure=%+v", test.name, answer, failure)
			}
			t.Logf("created real %s; fallback omitted it and retained %s", test.name, answer.Matches[0].Path)
		})
	}
}

// fs-local/src/fsio.ts:243-254 rejects metadata errors other than absence;
// fs/src/errno.ts:25-31 classifies permission and other I/O failures.
func TestFilesFallbackLinkRootErrorsInvalidPath(t *testing.T) {
	root := filepath.Join(filesRepositoryTempDir(t), "invalid\x00root")
	if _, err := os.Stat(root); err == nil || os.IsNotExist(err) || os.IsPermission(err) {
		t.Fatalf("invalid-path fixture must cause a real non-absence I/O failure: %v", err)
	}
	answer, failure := (&desktop{}).workspaceFilesSearch(root)("files-invalid-root", sidebarfiles.WorkspaceSearchRequest{Query: "needle"}, nil)
	if failure == nil || failure.Code != "FS_IO_ERROR" || len(answer.Matches) != 0 || answer.Incomplete {
		t.Fatalf("root metadata I/O error must fail search, not return incomplete success: answer=%+v failure=%+v", answer, failure)
	}
	t.Logf("actual invalid-path root stat failure: code=%s message=%q", failure.Code, failure.Message)
}

// search-rg.spec.ts:148-158 keeps readable files when a descendant cannot be read.
func TestFilesFallbackLinkRootErrorsUnreadableDescendant(t *testing.T) {
	root := filesRepositoryTempDir(t)
	writeFiles(t, root, map[string]string{"needle.txt": "readable", "blocked/needle.txt": "blocked"})
	blocked := filepath.Join(root, "blocked")
	restore := denyFilesLinkRootErrorsRead(t, blocked, "list")
	if _, err := os.ReadDir(blocked); !os.IsPermission(err) {
		t.Skipf("OS descendant directory-read denial could not be enforced: %v", err)
	}
	search := (&desktop{}).workspaceFilesSearch(root)
	request := sidebarfiles.WorkspaceSearchRequest{Query: "needle", IncludeHidden: true}
	answer, failure := search("files-partial-root", request, nil)
	if failure != nil || !answer.Incomplete || answer.Truncated || len(answer.Matches) != 1 || answer.Matches[0].Path != "needle.txt" {
		t.Fatalf("unreadable descendant must preserve readable matches and mark incomplete: answer=%+v failure=%+v", answer, failure)
	}
	restore()
	answer, failure = search("files-partial-root", request, nil)
	if failure != nil || answer.Incomplete || answer.Truncated || len(answer.Matches) != 2 {
		t.Fatalf("restored descendant must be searchable again: answer=%+v failure=%+v", answer, failure)
	}
	t.Log("real unreadable descendant retained the readable file with Incomplete=true; restoring access returned both files")
}

// Deny reads only on owned temporary fixtures and restore access even after RED.
func denyFilesLinkRootErrorsRead(t *testing.T, path, operation string) func() {
	t.Helper()
	if runtime.GOOS == "windows" {
		tool, err := exec.LookPath("icacls.exe")
		if err != nil {
			t.Skipf("cannot make owned fixture unreadable without OS ACL tool: %v", err)
		}
		restored := false
		restore := func() {
			if restored {
				return
			}
			output, err := exec.Command(tool, path, "/remove:d", "*S-1-1-0").CombinedOutput()
			if err != nil {
				t.Fatalf("restore owned fixture ACL %s: %v; output=%s", path, err, output)
			}
			restored = true
			t.Logf("owned fixture ACL restored: %s; output=%s", path, output)
		}
		t.Cleanup(restore)
		rights := "(RD)"
		if operation == "stat" {
			rights = "(RD,RA)"
		}
		output, err := exec.Command(tool, path, "/deny", "*S-1-1-0:"+rights).CombinedOutput()
		if err != nil {
			t.Skipf("OS could not make owned fixture unreadable: %v; output=%s", err, output)
		}
		t.Logf("owned fixture ACL applied: %s /deny *S-1-1-0:%s; output=%s", path, rights, output)
		return restore
	}
	denied := path
	if operation == "stat" {
		// POSIX stat needs traversal of the parent, not read access to the target.
		denied = filepath.Dir(path)
	}
	info, err := os.Stat(denied)
	if err != nil {
		t.Fatal(err)
	}
	restore := func() {
		if err := os.Chmod(denied, info.Mode().Perm()); err != nil {
			t.Fatalf("restore owned fixture permissions: %v", err)
		}
	}
	t.Cleanup(restore)
	if err := os.Chmod(denied, 0); err != nil {
		t.Skipf("OS could not make owned fixture unreadable: %v", err)
	}
	return restore
}

func waitFilesLinkRootErrorsSearch(t *testing.T, view *ui.Tester, files *sidebarFilesPane, query string) sidebarfiles.FilesSearchResult {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		view.Frame()
		search := files.controller.Snapshot().Search
		if search != nil && !search.Pending && search.Result != nil && search.Result.Query == query {
			view.Frame()
			return *search.Result
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("actual Files fallback search did not settle: %+v", files.controller.Snapshot().Search)
	return sidebarfiles.FilesSearchResult{}
}

func saveFilesLinkRootErrorsImage(t *testing.T, view *ui.Tester, name string) {
	t.Helper()
	directory := os.Getenv("DSH_FILES_LINK_ROOT_ERRORS_EVIDENCE")
	if directory == "" {
		return
	}
	if err := os.MkdirAll(directory, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(directory, name+".png")
	file, err := os.Create(path)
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
	t.Logf("headless real Files UI screenshot: %s", path)
}
