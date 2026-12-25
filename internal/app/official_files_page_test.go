package app

import (
	"context"
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"dsh-mygo/internal/features/rightbar/dockkit"
	"dsh-mygo/internal/features/sidebar/sidebarfiles"
	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

// TestFilesNavigatorFloatSurvivesSweepAndWatchReentry models the main window
// repainting while a floating tree's WatchFiles initialization pumps messages.
// Toggle holds the controller lock then; cleanup must not close that live tree.
func TestFilesNavigatorFloatSurvivesSweepAndWatchReentry(t *testing.T) {
	a := rightbarFixture(t)
	owner := a.rightbarPanelOwner()
	tab := owner.tabs[0]
	float, err := owner.dock.FloatTab(dockkit.TabID(tab.id), nil)
	if err != nil {
		t.Fatal(err)
	}
	files, watch := newSidebarFilesSweepPane(a.project.Path, a.sessionID, tab.id)
	a.sidebarFiles = map[string]*sidebarFilesPane{"floating": files}
	w := &rightbarNativeWindow{app: a, owner: owner, pane: float, tab: tab}
	w.host = a.newRightbarWindowHost(w)
	for range 3 {
		a.sweepSidebarFiles(a.sessionID)
		w.host.sweepSidebarFiles(w.host.sessionID)
		// Check before the nested Toggle below so the old cleanup fails with
		// an assertion instead of blocking the test on its own controller.
		if a.sidebarFiles["floating"] != files || watch.stops != 0 {
			t.Fatalf("live float navigator was closed: kept=%t stops=%d", a.sidebarFiles["floating"] == files, watch.stops)
		}
	}
	child := sidebarfiles.ChildPath(files.root, "docs")
	reentered := false
	watch.onWatch = func(dir string) {
		if dir != child {
			return
		}
		reentered = true
		// This is synchronous, just like a second window's WM_PAINT inside
		// WatchFiles.await; running it on another goroutine hides the lock cycle.
		a.sweepSidebarFiles(a.sessionID)
		w.host.sweepSidebarFiles(w.host.sessionID)
	}
	files.controller.Toggle(sidebarfiles.TreeEntry{Path: child, Name: "docs"}, true)
	input := files.controller.TreeInput("")
	found := false
	for _, entry := range input.Entries {
		found = found || entry.Path == sidebarfiles.ChildPath(child, "guide.txt")
	}
	if !reentered || !found || watch.starts != 2 || watch.stops != 0 {
		t.Fatalf("expanding float failed: reentered=%t child=%t starts=%d stops=%d", reentered, found, watch.starts, watch.stops)
	}
	// Docking removes the float pane but retains the same Files occurrence,
	// including its expanded directory and both live directory watches.
	if err := owner.dock.DockPane(float, nil); err != nil {
		t.Fatal(err)
	}
	w.host.sweepSidebarFiles(w.host.sessionID)
	a.sweepSidebarFiles(a.sessionID)
	if a.sidebarFiles["floating"] != files || watch.stops != 0 {
		t.Fatalf("redocked tab lost its navigator: kept=%t stops=%d", a.sidebarFiles["floating"] == files, watch.stops)
	}
	if !a.removeRightbarRecord(owner, tab.id) {
		t.Fatal("could not remove redocked Files tab")
	}
	w.host.sweepSidebarFiles(w.host.sessionID)
	a.sweepSidebarFiles(a.sessionID)
	if a.sidebarFiles["floating"] != nil || watch.stops != 2 {
		t.Fatalf("removed tab retained its navigator or watches: kept=%t stops=%d", a.sidebarFiles["floating"] != nil, watch.stops)
	}
}

func TestFilesNavigatorSweepKeepsOtherSessionsAndProjects(t *testing.T) {
	a := rightbarFixture(t)
	otherProject := t.TempDir()
	a.sidebarFiles = map[string]*sidebarFilesPane{}
	owner := a.rightbarPanelOwner()
	retained := owner.tabs[0].id
	// A retained record is authoritative even without a presentation pane.
	owner.dock = nil
	tests := []struct {
		name, root, session, tab string
		keep                     bool
	}{
		{"closed", a.project.Path, a.sessionID, "removed-tab", false},
		{"other-session", a.project.Path, "another-session", retained, true},
		{"other-project", otherProject, a.sessionID, retained, true},
		{"retained-without-dock", a.project.Path, a.sessionID, retained, true},
	}
	watches := map[string]*sidebarFilesSweepWatch{}
	for _, test := range tests {
		files, watch := newSidebarFilesSweepPane(test.root, test.session, test.tab)
		a.sidebarFiles[test.name], watches[test.name] = files, watch
		t.Cleanup(files.controller.Close)
	}
	a.sweepSidebarFiles(a.sessionID)
	for _, test := range tests {
		kept := a.sidebarFiles[test.name] != nil
		stopped := watches[test.name].stops
		if kept != test.keep || stopped != map[bool]int{true: 0, false: 1}[test.keep] {
			t.Errorf("%s: kept=%t stops=%d, want kept=%t", test.name, kept, stopped, test.keep)
		}
	}
}

type sidebarFilesSweepWatch struct {
	starts, stops int
	onWatch       func(string)
}

func newSidebarFilesSweepPane(root, session, tab string) (*sidebarFilesPane, *sidebarFilesSweepWatch) {
	watch := &sidebarFilesSweepWatch{}
	files := &sidebarFilesPane{root: root, sessionID: session, paneID: tab, homes: map[string]bool{tab: true}, state: sidebarfiles.NewFilesState()}
	deps := sidebarfiles.Deps{
		List: func(dir string) (sidebarfiles.DirLevel, error) {
			entry := sidebarfiles.WorkspaceDirectoryEntry{Name: "guide.txt", Type: sidebarfiles.KindFile}
			if dir == root {
				entry = sidebarfiles.WorkspaceDirectoryEntry{Name: "docs", Type: sidebarfiles.KindDirectory}
			}
			return sidebarfiles.DirLevel{Entries: []sidebarfiles.WorkspaceDirectoryEntry{entry}}, nil
		},
		Watch: func(dir string, changed func()) (func(), error) {
			watch.starts++
			if watch.onWatch != nil {
				watch.onWatch(dir)
			}
			return func() { watch.stops++ }, nil
		},
	}
	files.controller = sidebarfiles.NewController(deps, files.state, session, tab, root)
	files.controller.Start()
	return files, watch
}

func TestFilesHiddenToggleRefreshesCurrentSearch(t *testing.T) {
	a := rightbarFixture(t)
	if err := os.WriteFile(filepath.Join(a.project.Path, ".env"), []byte("secret=value\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	view := renderRightbar(a)
	view.SetLocale("zh-CN")
	if err := view.Click("搜索文件"); err != nil {
		t.Fatalf("open file search: %v; visible=%v", err, view.Texts())
	}
	view.Frame()
	input, ok := view.AccessByRole(ui.RoleTextField, "搜索文件")
	if !ok {
		t.Fatalf("search field was not rendered: %v", view.AccessAll())
	}
	view.ClickAt(input.Bounds.X+input.Bounds.W/2, input.Bounds.Y+input.Bounds.H/2)
	view.Type(".env")

	var files *sidebarFilesPane
	for _, candidate := range a.sidebarFiles {
		files = candidate
	}
	if files == nil || files.controller == nil {
		t.Fatal("files page did not mount its navigator controller")
	}
	waitForSearch := func(want int) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			view.Frame()
			result := files.controller.Snapshot().Search
			if result != nil && !result.Pending && result.Result != nil && result.Result.Count == want {
				return
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatalf("search did not settle with %d results: %+v; visible=%v", want, files.controller.Snapshot().Search, view.Texts())
	}
	waitForSearch(0)
	if hasAccessName(view, ".env") {
		t.Fatal("hidden search result appeared before enabling hidden files")
	}
	if err := view.Click("显示隐藏项"); err != nil {
		t.Fatalf("enable hidden entries: %v; visible=%v", err, view.Texts())
	}
	waitForSearch(1)
	if !hasAccessName(view, ".env") {
		t.Fatalf("toggling hidden entries did not update the same query: %v", view.AccessAll())
	}
	if output := os.Getenv("DSH_AUDIT_SCREENSHOT"); output != "" {
		if err := os.MkdirAll(filepath.Dir(output), 0o755); err != nil {
			t.Fatal(err)
		}
		file, err := os.Create(output)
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
}

func hasAccessName(view interface{ AccessAll() []ui.AccessInfo }, name string) bool {
	for _, item := range view.AccessAll() {
		if item.Name == name && item.Bounds.W > 0 && item.Bounds.H > 0 {
			return true
		}
	}
	return false
}

// TestFilesSearchAppliesGitignore checks the local stand-in for the Host's
// `workspaceFiles.search` against the official ignore-file expectations
// (packages/api/workspace-files/tests/search.spec.ts:113-143): nested
// `.gitignore` files govern their own subtree, negation re-includes a name, a
// trailing `/` is a directory rule, and the root `.git/info/exclude` applies.
//
// A path the walk never enters is left out for good, so an ignored directory
// takes its subtree with it, as ripgrep's `--files` does (search.ts:77-88).
func TestFilesSearchAppliesGitignore(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		".gitignore":          "*.log\n!keep.log\nbuild/\n",
		".git/info/exclude":   "excluded.txt\n",
		"sub/.gitignore":      "secret.txt\n!sub-keep.log\n",
		"debug.log":           "",
		"keep.log":            "",
		"secret.txt":          "",
		"excluded.txt":        "",
		"sub/secret.txt":      "",
		"sub/sub-keep.log":    "",
		"sub/other.log":       "",
		"other/secret.txt":    "",
		"out/build/target.go": "",
		"tools/build":         "",
	})
	search := (&desktop{}).localWorkspaceSearch(root)
	cases := []struct {
		name    string
		request sidebarfiles.WorkspaceSearchRequest
		want    []string
	}{
		{
			name: ".log files, negation and the ignored directory",
			request: sidebarfiles.WorkspaceSearchRequest{
				Query: ".log", RespectGitignore: true,
			},
			want: []string{"keep.log", "sub/sub-keep.log"},
		},
		{
			name: "the same query without ignore files lists every .log",
			request: sidebarfiles.WorkspaceSearchRequest{
				Query: ".log", RespectGitignore: false,
			},
			want: []string{"debug.log", "keep.log", "sub/other.log", "sub/sub-keep.log"},
		},
		{
			name: "an ignored directory is never entered",
			request: sidebarfiles.WorkspaceSearchRequest{
				Query: "target", RespectGitignore: true,
			},
			want: nil,
		},
		{
			name: "the root exclude file applies",
			request: sidebarfiles.WorkspaceSearchRequest{
				Query: "excluded", RespectGitignore: true,
			},
			want: nil,
		},
		{
			name: "a nested ignore file governs its own subtree",
			request: sidebarfiles.WorkspaceSearchRequest{
				Query: "secret", RespectGitignore: true,
			},
			want: []string{"secret.txt", "other/secret.txt"},
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			answer, failure := search("session", test.request, nil)
			if failure != nil {
				t.Fatalf("search failed: %+v", failure)
			}
			got := make([]string, len(answer.Matches))
			for i, match := range answer.Matches {
				got[i] = match.Path
			}
			sort.Strings(got)
			want := append([]string(nil), test.want...)
			sort.Strings(want)
			if len(got) != len(want) {
				t.Fatalf("matches = %v, want %v", got, want)
			}
			for i := range want {
				if got[i] != want[i] {
					t.Fatalf("matches = %v, want %v", got, want)
				}
			}
		})
	}
}

// TestFilesSearchAppliesExcludedPaths covers the request's exclusion rules
// (workspace-files/src/types.ts:136-141): a name excludes that name at any
// depth, and a path excludes that exact workspace-relative path.
func TestFilesSearchAppliesExcludedPaths(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"node_modules/pkg/index.go":     "",
		"app/node_modules/dep/index.go": "",
		"app/index.go":                  "",
		"a/b/target.txt":                "",
		"c/a/b/target.txt":              "",
		"a/target.txt":                  "",
	})
	search := (&desktop{}).localWorkspaceSearch(root)
	cases := []struct {
		name     string
		query    string
		excluded []string
		want     []string
	}{
		{
			name:     "a name at any depth",
			query:    "index",
			excluded: []string{"node_modules"},
			want:     []string{"app/index.go"},
		},
		{
			name:     "one exact relative path",
			query:    "target",
			excluded: []string{"a/b"},
			want:     []string{"a/target.txt", "c/a/b/target.txt"},
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			answer, failure := search("session", sidebarfiles.WorkspaceSearchRequest{
				Query:         test.query,
				ExcludedPaths: test.excluded,
			}, nil)
			if failure != nil {
				t.Fatalf("search failed: %+v", failure)
			}
			got := make([]string, len(answer.Matches))
			for i, match := range answer.Matches {
				got[i] = match.Path
			}
			sort.Strings(got)
			want := append([]string(nil), test.want...)
			sort.Strings(want)
			if len(got) != len(want) {
				t.Fatalf("matches = %v, want %v", got, want)
			}
			for i := range want {
				if got[i] != want[i] {
					t.Fatalf("matches = %v, want %v", got, want)
				}
			}
		})
	}
}

type fakeWorkspaceFilesSearchClient struct {
	sessionID string
	request   dsh.WorkspaceFilesSearchRequest
	result    dsh.WorkspaceFilesSearchResult
	err       error
	calls     int
}

func (f *fakeWorkspaceFilesSearchClient) SearchWorkspaceFiles(_ context.Context, sessionID string, request dsh.WorkspaceFilesSearchRequest) (dsh.WorkspaceFilesSearchResult, error) {
	f.calls++
	f.sessionID = sessionID
	f.request = request
	return f.result, f.err
}

func TestFilesSearchPrefersHostAndForwardsRequest(t *testing.T) {
	client := &fakeWorkspaceFilesSearchClient{result: dsh.WorkspaceFilesSearchResult{
		Matches: []dsh.WorkspaceFilesSearchMatch{
			{Path: "src/needle.go", Kind: "file"},
			{Path: "src", Kind: "directory"},
		},
		Truncated:  true,
		Incomplete: true,
	}}
	local := func(string, sidebarfiles.WorkspaceSearchRequest, <-chan struct{}) (sidebarfiles.WorkspaceSearchAnswer, *sidebarfiles.RemoteFailure) {
		t.Fatal("local search ran despite a successful Host result")
		return sidebarfiles.WorkspaceSearchAnswer{}, nil
	}
	search := workspaceFilesSearchWithClient(client, local)
	request := sidebarfiles.WorkspaceSearchRequest{
		Query:            "needle",
		ExcludedPaths:    []string{"node_modules", "dist/cache"},
		IncludeHidden:    true,
		RespectGitignore: false,
	}
	answer, failure := search("session-7", request, nil)
	if failure != nil {
		t.Fatalf("Host search failed: %+v", failure)
	}
	if client.calls != 1 || client.sessionID != "session-7" {
		t.Fatalf("Host call = %d for session %q, want one call for session-7", client.calls, client.sessionID)
	}
	if got, want := client.request, (dsh.WorkspaceFilesSearchRequest{
		Query:            "needle",
		ExcludedPaths:    []string{"node_modules", "dist/cache"},
		IncludeHidden:    true,
		RespectGitignore: false,
	}); got.Query != want.Query || got.IncludeHidden != want.IncludeHidden || got.RespectGitignore != want.RespectGitignore || strings.Join(got.ExcludedPaths, "|") != strings.Join(want.ExcludedPaths, "|") {
		t.Fatalf("Host request = %+v, want %+v", got, want)
	}
	wantMatches := []sidebarfiles.SearchMatch{
		{Path: "src/needle.go", Kind: sidebarfiles.KindFile},
		{Path: "src", Kind: sidebarfiles.KindDirectory},
	}
	if len(answer.Matches) != len(wantMatches) || answer.Truncated != true || answer.Incomplete != true {
		t.Fatalf("Host answer = %+v, want matches %+v and both bounds set", answer, wantMatches)
	}
	for i := range wantMatches {
		if answer.Matches[i] != wantMatches[i] {
			t.Fatalf("Host matches = %+v, want %+v", answer.Matches, wantMatches)
		}
	}
}

func TestFilesSearchFallsBackWhenHostSearchFailsOrIsUnavailable(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{"src/needle.go": ""})
	local := (&desktop{}).localWorkspaceSearch(root)
	request := sidebarfiles.WorkspaceSearchRequest{Query: "needle", IncludeHidden: true}
	for _, test := range []struct {
		name   string
		client *fakeWorkspaceFilesSearchClient
	}{
		{name: "missing Host method"},
		{name: "Host route failed", client: &fakeWorkspaceFilesSearchClient{err: errors.New("native/method-not-allowed: workspaceFiles/search is not wired")}},
	} {
		t.Run(test.name, func(t *testing.T) {
			var client workspaceFilesSearchClient
			if test.client != nil {
				client = test.client
			}
			search := workspaceFilesSearchWithClient(client, local)
			answer, failure := search("session", request, nil)
			if failure != nil {
				t.Fatalf("fallback search failed: %+v", failure)
			}
			if len(answer.Matches) != 1 || answer.Matches[0].Path != "src/needle.go" {
				t.Fatalf("fallback matches = %+v, want src/needle.go", answer.Matches)
			}
			if test.client != nil && test.client.calls != 1 {
				t.Fatalf("Host call count = %d, want 1", test.client.calls)
			}
		})
	}
}

// writeFiles creates each workspace-relative path under root with its content.
func writeFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("creating %s: %v", name, err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatalf("writing %s: %v", name, err)
		}
	}
}
