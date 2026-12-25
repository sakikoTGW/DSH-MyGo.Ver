package sidebarfiles

import (
	"errors"
	"sync"
	"testing"
	"time"
)

// fakeFS is a Deps face over an in-memory workspace: listings, failures, and
// the watches a controller opens.
type fakeFS struct {
	mu       sync.Mutex
	listings map[string]DirLevel
	failures map[string]error
	watched  map[string]func()
	stops    []string
}

func newFakeFS() *fakeFS {
	return &fakeFS{listings: map[string]DirLevel{}, failures: map[string]error{}, watched: map[string]func(){}}
}

func (f *fakeFS) list(dir string) (DirLevel, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if failure, failed := f.failures[dir]; failed {
		return DirLevel{}, failure
	}
	level, known := f.listings[dir]
	if !known {
		return DirLevel{}, nil
	}
	return level, nil
}

func (f *fakeFS) watch(dir string, changed func()) (func(), error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.watched[dir] = changed
	return func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		delete(f.watched, dir)
		f.stops = append(f.stops, dir)
	}, nil
}

// set replaces one directory's listing.
func (f *fakeFS) set(dir string, entries ...WorkspaceDirectoryEntry) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.listings[dir] = DirLevel{Entries: entries}
}

// fire reports a change under one watched directory.
func (f *fakeFS) fire(t *testing.T, dir string) {
	t.Helper()
	f.mu.Lock()
	changed, watched := f.watched[dir]
	f.mu.Unlock()
	if !watched {
		t.Fatalf("directory %q is not watched: %+v", dir, f.watched)
	}
	changed()
}

// isWatched reports whether a directory has an open watch.
func (f *fakeFS) isWatched(dir string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, watched := f.watched[dir]
	return watched
}

// controllerFixture returns a controller over a two-level workspace:
// /w holds src (a directory) and README.md; /w/src holds main.go.
func controllerFixture(t *testing.T) (*Controller, *fakeFS) {
	t.Helper()
	fs := newFakeFS()
	fs.set("/w",
		WorkspaceDirectoryEntry{Name: "src", Type: KindDirectory},
		WorkspaceDirectoryEntry{Name: "README.md", Type: KindFile},
	)
	fs.set("/w/src",
		WorkspaceDirectoryEntry{Name: "main.go", Type: KindFile},
	)
	deps := Deps{List: fs.list, Watch: fs.watch, Theme: nil}
	state := NewFilesState()
	controller := NewController(deps, state, "session", "pane", "/w")
	return controller, fs
}

func TestControllerStartListsAndWatchesRoot(t *testing.T) {
	controller, fs := controllerFixture(t)
	controller.Start()
	level, known := controller.State.ByPane["pane"].Tree.Levels["/w"]
	if !known || level.Kind != LevelReady {
		t.Fatalf("root level = %+v, want a ready listing", level)
	}
	if len(level.Level.Entries) != 2 {
		t.Fatalf("root entries = %+v, want two", level.Level.Entries)
	}
	if !fs.isWatched("/w") {
		t.Fatal("the root was listed without a watch")
	}
	input := controller.TreeInput("/w/src/main.go")
	if input == nil || len(input.Entries) != 2 {
		t.Fatalf("tree input = %+v, want the root's two entries", input)
	}
	for _, entry := range input.Entries {
		if entry.Path == "/w/src" && *entry.Meta.Kind != KindDirectory {
			t.Fatalf("src kind = %v, want a directory", *entry.Meta.Kind)
		}
	}
}

func TestControllerToggleExpandsAndCollapses(t *testing.T) {
	controller, fs := controllerFixture(t)
	controller.Start()
	controller.Toggle(TreeEntry{Path: "/w/src", Name: "src"}, true)
	if !containsPath(controller.State.ByPane["pane"].Tree.Expanded, "/w/src") {
		t.Fatal("toggle did not expand src")
	}
	if level, known := controller.State.ByPane["pane"].Tree.Levels["/w/src"]; !known || level.Kind != LevelReady {
		t.Fatalf("src level = %+v, want it listed on expand", level)
	}
	if !fs.isWatched("/w/src") {
		t.Fatal("the expanded directory was not watched")
	}
	input := controller.TreeInput("")
	rows := VisibleRows(*input, nil)
	if got := rowNames(rows); len(got) != 3 || got[1] != "main.go" {
		t.Fatalf("rows = %v, want src expanded above main.go and README.md", got)
	}
	controller.Toggle(TreeEntry{Path: "/w/src", Name: "src"}, false)
	if containsPath(controller.State.ByPane["pane"].Tree.Expanded, "/w/src") {
		t.Fatal("toggle did not collapse src")
	}
	if fs.isWatched("/w/src") {
		t.Fatal("the collapsed directory kept its watch")
	}
}

func TestControllerWatchChangeRelists(t *testing.T) {
	controller, fs := controllerFixture(t)
	controller.Start()
	fs.set("/w", WorkspaceDirectoryEntry{Name: "README.md", Type: KindFile})
	fs.fire(t, "/w")
	level := controller.State.ByPane["pane"].Tree.Levels["/w"]
	if len(level.Level.Entries) != 1 || level.Level.Entries[0].Name != "README.md" {
		t.Fatalf("root entries after the change = %+v, want only README.md", level.Level.Entries)
	}
}

func TestControllerHonoursAutoRefresh(t *testing.T) {
	controller, fs := controllerFixture(t)
	controller.Start()
	controller.SetAutoRefresh(false)
	if controller.State.ByPane["pane"].Tree.AutoRefresh {
		t.Fatal("the automatic-refresh setting was not recorded")
	}
	fs.set("/w", WorkspaceDirectoryEntry{Name: "README.md", Type: KindFile})
	fs.fire(t, "/w")
	level := controller.State.ByPane["pane"].Tree.Levels["/w"]
	if len(level.Level.Entries) != 2 {
		t.Fatalf("root entries = %+v, want them kept while automatic refresh is off", level.Level.Entries)
	}
	// Turning it back on and firing again rereads the kept listing.
	controller.SetAutoRefresh(true)
	fs.fire(t, "/w")
	level = controller.State.ByPane["pane"].Tree.Levels["/w"]
	if len(level.Level.Entries) != 1 {
		t.Fatalf("root entries = %+v, want the reread listing", level.Level.Entries)
	}
}

func TestControllerReloadAndFailure(t *testing.T) {
	controller, fs := controllerFixture(t)
	controller.Start()
	controller.Toggle(TreeEntry{Path: "/w/src", Name: "src"}, true)
	fs.mu.Lock()
	fs.failures["/w/src"] = errors.New("permission denied")
	fs.mu.Unlock()
	controller.Reload()
	level := controller.State.ByPane["pane"].Tree.Levels["/w/src"]
	if level.Kind != LevelReady || level.Failure == nil || level.Failure.Message != "permission denied" {
		t.Fatalf("src level after a failed reload = %+v, want the kept listing with its failure", level)
	}
	// Reloading the root again clears the failure once the listing works.
	fs.mu.Lock()
	delete(fs.failures, "/w/src")
	fs.mu.Unlock()
	controller.Reload()
	if level := controller.State.ByPane["pane"].Tree.Levels["/w/src"]; level.Failure != nil {
		t.Fatalf("src level = %+v, want the failure gone", level)
	}
}

func TestControllerCloseForgetsThePane(t *testing.T) {
	controller, fs := controllerFixture(t)
	controller.Start()
	controller.Toggle(TreeEntry{Path: "/w/src", Name: "src"}, true)
	controller.Close()
	if _, known := controller.State.ByPane["pane"]; known {
		t.Fatal("close kept the pane's record")
	}
	if fs.isWatched("/w") || fs.isWatched("/w/src") {
		t.Fatalf("close left watches open: %+v", fs.watched)
	}
}

func TestControllerTreeInputCurrentAndCanOpen(t *testing.T) {
	controller, _ := controllerFixture(t)
	controller.Start()
	input := controller.TreeInput("/w/README.md")
	rows := VisibleRows(*input, nil)
	for _, row := range rows {
		if row.Kind != RowEntry {
			continue
		}
		if row.Node.Entry.Path == "/w/README.md" && !row.Current {
			t.Fatalf("the tab's file is not current: %+v", row)
		}
	}
	controller.CanOpen = func(entry TreeEntry) bool { return false }
	input = controller.TreeInput("")
	for _, row := range VisibleRows(*input, nil) {
		if row.Kind == RowEntry && row.Node.Kind == KindFile && !row.Inactive {
			t.Fatalf("a refused file was drawn openable: %+v", row)
		}
	}
}

func TestControllerSearch(t *testing.T) {
	controller, _ := controllerFixture(t)
	controller.Start()
	answer := WorkspaceSearchAnswer{Matches: []SearchMatch{{Path: "src/main.go", Kind: KindFile}}}
	search := func(sessionID string, request WorkspaceSearchRequest, canceled <-chan struct{}) (WorkspaceSearchAnswer, *RemoteFailure) {
		if sessionID != "session" || request.Query != "main" {
			return WorkspaceSearchAnswer{}, &RemoteFailure{Code: "gateway/internal", Message: "unexpected request"}
		}
		return answer, nil
	}
	controller.State.Pane("pane").Query = "  main  "
	controller.Search(search, DefaultSearchPreferences())
	waitFor(t, func() bool {
		search := controller.Snapshot().Search
		return search != nil && !search.Pending && search.Result != nil
	})
	settled := controller.Snapshot().Search.Result
	if settled.Kind != SearchFound || settled.Count != 1 || settled.Query != "main" {
		t.Fatalf("settled result = %+v, want the one match for main", settled)
	}
	searchTree := controller.SearchTreeInput("")
	if searchTree == nil || searchTree.Highlight != "main" {
		t.Fatalf("search tree input = %+v, want it highlighted with the query", searchTree)
	}
	// A blank query ends the search and its result.
	controller.State.Pane("pane").Query = ""
	controller.Search(search, DefaultSearchPreferences())
	if controller.Snapshot().Search != nil {
		t.Fatal("a blank query kept the search")
	}
}

func TestControllerShowHiddenUpdatesTreeAndRepeatsTheCurrentSearch(t *testing.T) {
	controller, fs := controllerFixture(t)
	fs.set("/w",
		WorkspaceDirectoryEntry{Name: ".env", Type: KindFile},
		WorkspaceDirectoryEntry{Name: "README.md", Type: KindFile},
	)
	controller.Start()
	if input := controller.TreeInput(""); len(VisibleRows(*input, nil)) != 1 {
		t.Fatalf("hidden entry appeared before enabling it: %+v", VisibleRows(*input, nil))
	}

	query := ".env"
	controller.State.Pane("pane").Query = query
	preferences := DefaultSearchPreferences()
	searchCalls := make(chan bool, 2)
	search := func(_ string, request WorkspaceSearchRequest, _ <-chan struct{}) (WorkspaceSearchAnswer, *RemoteFailure) {
		searchCalls <- request.IncludeHidden
		if request.IncludeHidden {
			return WorkspaceSearchAnswer{Matches: []SearchMatch{{Path: ".env", Kind: KindFile}}}, nil
		}
		return WorkspaceSearchAnswer{}, nil
	}
	controller.Search(search, preferences)
	if includeHidden := <-searchCalls; includeHidden {
		t.Fatal("initial search unexpectedly included hidden entries")
	}
	waitFor(t, func() bool {
		result := controller.Snapshot().Search
		return result != nil && !result.Pending && result.Result != nil
	})

	controller.SetShowHidden(true)
	preferences.ShowHidden = true
	controller.RetrySearch(search, preferences)
	if includeHidden := <-searchCalls; !includeHidden {
		t.Fatal("same-query refresh did not apply the hidden-entry preference")
	}
	waitFor(t, func() bool {
		result := controller.Snapshot().Search
		return result != nil && !result.Pending && result.Result != nil && result.Result.Count == 1
	})
	if input := controller.TreeInput(""); len(VisibleRows(*input, nil)) != 2 {
		t.Fatalf("enabling hidden entries did not update the workspace tree: %+v", VisibleRows(*input, nil))
	}
	if input := controller.SearchTreeInput(""); input == nil || len(VisibleRows(*input, nil)) != 1 || VisibleRows(*input, nil)[0].Node.Entry.Name != ".env" {
		t.Fatalf("same query did not reveal the hidden match: %+v", input)
	}
}

func TestControllerSearchFailureAndRetry(t *testing.T) {
	controller, _ := controllerFixture(t)
	controller.Start()
	calls := 0
	search := func(string, WorkspaceSearchRequest, <-chan struct{}) (WorkspaceSearchAnswer, *RemoteFailure) {
		calls++
		if calls == 1 {
			return WorkspaceSearchAnswer{}, &RemoteFailure{Code: "gateway/internal", Message: "boom"}
		}
		return WorkspaceSearchAnswer{Matches: []SearchMatch{{Path: "main.go", Kind: KindFile}}}, nil
	}
	controller.State.Pane("pane").Query = "main"
	controller.Search(search, DefaultSearchPreferences())
	waitFor(t, func() bool {
		result := controller.Snapshot().Search
		return result != nil && !result.Pending && result.Result != nil
	})
	if failed := controller.Snapshot().Search.Result; failed.Kind != SearchFailed {
		t.Fatalf("result = %+v, want the failed branch", failed)
	}
	controller.RetrySearch(search, DefaultSearchPreferences())
	waitFor(t, func() bool {
		result := controller.Snapshot().Search
		return result != nil && !result.Pending && result.Result != nil && result.Result.Kind == SearchFound
	})
	if got := controller.Snapshot().Search.Result.Count; got != 1 {
		t.Fatalf("retried result count = %d, want 1", got)
	}
	if calls != 2 {
		t.Fatalf("search calls = %d, want 2", calls)
	}
}

func TestControllerRestartsWatchAfterDirectoryRemovalAndRecreation(t *testing.T) {
	controller, fs := controllerFixture(t)
	t.Cleanup(controller.Close)
	const child, grandchild = "/w/src", "/w/src/util"
	fs.set(child,
		WorkspaceDirectoryEntry{Name: "main.go", Type: KindFile},
		WorkspaceDirectoryEntry{Name: "util", Type: KindDirectory},
	)
	fs.set(grandchild, WorkspaceDirectoryEntry{Name: "path.go", Type: KindFile})
	watchStarts := map[string]int{}
	controller.Deps.Watch = func(dir string, changed func()) (func(), error) {
		watchStarts[dir]++
		return fs.watch(dir, changed)
	}
	controller.Start()
	controller.Toggle(TreeEntry{Path: child, Name: "src"}, true)
	controller.Toggle(TreeEntry{Path: grandchild, Name: "util"}, true)
	if watchStarts[child] != 1 || watchStarts[grandchild] != 1 {
		t.Fatalf("initial child/grandchild watch starts = %d/%d, want 1/1", watchStarts[child], watchStarts[grandchild])
	}

	// The child watch reports its directory loss, then its stream ends.
	fs.mu.Lock()
	fs.failures[child] = errors.New("directory removed")
	fs.mu.Unlock()
	fs.fire(t, child)
	fs.set("/w", WorkspaceDirectoryEntry{Name: "README.md", Type: KindFile})
	fs.fire(t, "/w")
	if fs.isWatched(child) || fs.isWatched(grandchild) {
		t.Fatal("parent reconciliation left a removed directory subtree watched")
	}

	// The same paths appear again and are expanded as new directories.
	fs.mu.Lock()
	delete(fs.failures, child)
	fs.mu.Unlock()
	fs.set("/w",
		WorkspaceDirectoryEntry{Name: "src", Type: KindDirectory},
		WorkspaceDirectoryEntry{Name: "README.md", Type: KindFile},
	)
	fs.set(child,
		WorkspaceDirectoryEntry{Name: "main.go", Type: KindFile},
		WorkspaceDirectoryEntry{Name: "util", Type: KindDirectory},
	)
	fs.fire(t, "/w")
	controller.Toggle(TreeEntry{Path: child, Name: "src"}, true)
	controller.Toggle(TreeEntry{Path: grandchild, Name: "util"}, true)
	if watchStarts[child] != 2 || watchStarts[grandchild] != 2 || !fs.isWatched(child) || !fs.isWatched(grandchild) {
		t.Fatalf("child/grandchild starts=%d/%d active=%t/%t, want two fresh watches", watchStarts[child], watchStarts[grandchild], fs.isWatched(child), fs.isWatched(grandchild))
	}
}

// TestControllerReloadPreservesExpandedDirectories checks the official
// workspace README.md:67 behavior: refresh in place without folding open folders.
func TestControllerReloadPreservesExpandedDirectories(t *testing.T) {
	controller, fs := controllerFixture(t)
	t.Cleanup(controller.Close)
	controller.Start()
	controller.Toggle(TreeEntry{Path: "/w/src", Name: "src"}, true)
	controller.Reload()
	tree, ok := controller.State.Tree("pane")
	if !ok {
		t.Fatal("reload removed the pane tree")
	}
	for _, path := range []string{"/w", "/w/src"} {
		if !containsPath(tree.Expanded, path) {
			t.Errorf("expanded paths after reload = %v, missing %q", tree.Expanded, path)
		}
	}
	if !fs.isWatched("/w") || !fs.isWatched("/w/src") {
		t.Fatalf("reload lost watches for still-open directories: %+v", fs.watched)
	}
}

// TestControllerCollapseReleasesSubtreeWatches checks closing a parent drops
// the watches of its descendants too (directory-node.ts:76-86,111-116).
func TestControllerCollapseReleasesSubtreeWatches(t *testing.T) {
	controller, fs := controllerFixture(t)
	t.Cleanup(controller.Close)
	const child, grandchild = "/w/src", "/w/src/util"
	fs.set(child, WorkspaceDirectoryEntry{Name: "util", Type: KindDirectory})
	fs.set(grandchild, WorkspaceDirectoryEntry{Name: "main.go", Type: KindFile})
	controller.Start()
	controller.Toggle(TreeEntry{Path: child, Name: "src"}, true)
	controller.Toggle(TreeEntry{Path: grandchild, Name: "util"}, true)
	if !fs.isWatched(child) || !fs.isWatched(grandchild) {
		t.Fatalf("setup did not watch subtree: child=%t grandchild=%t", fs.isWatched(child), fs.isWatched(grandchild))
	}

	controller.Toggle(TreeEntry{Path: child, Name: "src"}, false)
	if fs.isWatched(child) || fs.isWatched(grandchild) {
		t.Fatalf("collapsing parent kept descendant watch: child=%t grandchild=%t", fs.isWatched(child), fs.isWatched(grandchild))
	}
}

func TestFileTreeControllerTruncatedListingNote(t *testing.T) {
	controller, fs := controllerFixture(t)
	t.Cleanup(controller.Close)
	fs.listings["/w"] = DirLevel{
		Entries:   []WorkspaceDirectoryEntry{{Name: "README.md", Type: KindFile}},
		Truncated: true,
	}
	controller.Start()
	input := controller.TreeInput("")
	if input == nil || !input.Directories["/w"].Truncated {
		t.Fatalf("truncated listing lost its tree flag: %+v", input)
	}
	rows := VisibleRows(*input, nil)
	if len(rows) != 2 || rows[0].Kind != RowEntry || rows[1].Note != NoteTruncated {
		t.Fatalf("truncated listing rows = %+v; want file then truncation note", rows)
	}

	fs.set("/w", WorkspaceDirectoryEntry{Name: "README.md", Type: KindFile})
	controller.Reload()
	input = controller.TreeInput("")
	if input == nil || input.Directories["/w"].Truncated {
		t.Fatalf("complete reload kept its truncation flag: %+v", input)
	}
	for _, row := range VisibleRows(*input, nil) {
		if row.Note == NoteTruncated {
			t.Fatalf("complete reload kept its truncation note: %+v", row)
		}
	}
}

// waitFor polls a condition until it holds, failing the test after a second.
func waitFor(t *testing.T, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("condition was not met in time")
}
