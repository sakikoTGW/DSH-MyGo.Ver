package sidebarfiles

import (
	"strings"
)

// The navigator's default width before a pane has a preference, in CSS pixels
// (store.ts:18-19).
const DefaultNavigatorWidth float32 = 260

// The navigator's geometry rules (store.ts:21-34).
const (
	// navigatorMinimum is the narrowest navigator, when the row has room for it.
	navigatorMinimum float32 = 180
	// rowRemainder is what a navigator floating over the row leaves uncovered.
	rowRemainder float32 = 120
	// PreviewMinimum is the body width a navigator that takes its width from
	// the body leaves.
	previewMinimum float32 = 320
	// pushMargins is the navigator card's left plus right margin in that
	// layout (FilesBody.module.css `.push`).
	pushMargins float32 = 16
)

// PushFrom is the row width from which a preview's navigator takes its width
// from the body instead of floating over it. Fixed, so resizing the tree never
// moves the navigator between the two layouts (store.ts:25-30).
const PushFrom float32 = 560

// AutoShowFrom leaves the default tree and the preview their full minimum
// room. An explicit request can still open a smaller tree or an overlay.
const AutoShowFrom = previewMinimum + pushMargins + DefaultNavigatorWidth

// FILL_BELOW is the row width below which a preview's navigator covers the
// whole row (navigator-layout.ts:5).
const FILL_BELOW float32 = 400

// FULLSCREEN_QUERY_WIDTH is the viewport width under which every layout fills
// the row (navigator-layout.ts:8, `(width < 768px)`).
const FULLSCREEN_QUERY_WIDTH float32 = 768

// Geometry is a navigator's resize bounds and the width drawn (store.ts:45-49).
type Geometry struct {
	Minimum float32
	Maximum float32
	Width   float32
}

// NavigatorGeometry fits the navigator to the row it shares with the preview
// (store.ts:36-58).
//
// In a row at least PushFrom wide the navigator sits beside the body, so it is
// at most the row less its card's margins and PreviewMinimum; in a narrower
// row it floats over the body and is at most the row less rowRemainder. An
// unmeasured row (`available` nil) draws the preference as asked.
func NavigatorGeometry(available *float32, width float32) Geometry {
	if available == nil {
		drawn := max(navigatorMinimum, width)
		return Geometry{Minimum: navigatorMinimum, Maximum: drawn, Width: drawn}
	}
	room := *available
	reserved := rowRemainder
	if room >= PushFrom {
		reserved = pushMargins + previewMinimum
	}
	maximum := max(0, room-reserved)
	minimum := min(navigatorMinimum, maximum)
	return Geometry{Minimum: minimum, Maximum: maximum, Width: min(max(minimum, width), maximum)}
}

// WorkspaceDirectoryEntry is one entry of a directory listing, as the endpoint
// returns it: its basename and what it is.
type WorkspaceDirectoryEntry struct {
	// Name is the entry's basename.
	Name string
	// Type is whether the entry is a file, a directory, or something else.
	Type EntryKind
}

// DirLevel is one directory's contents, as one expanded level of the tree
// (store.ts:60-71).
type DirLevel struct {
	// Entries are the directory's entries, in the endpoint's order.
	Entries []WorkspaceDirectoryEntry
	// Truncated says the listing hit the endpoint's entry cap, so entries are
	// missing.
	Truncated bool
}

// LevelKind is what one directory level is doing right now (store.ts:73-84).
type LevelKind uint8

const (
	// LevelLoading is a level that is not listed yet.
	LevelLoading LevelKind = iota
	// LevelReady is a listed level, which may carry a failure and may be
	// refreshing.
	LevelReady
	// LevelFailed is a level whose listing failed and has no kept contents.
	LevelFailed
)

// LevelState is what one directory level is doing right now (store.ts:73-84).
//
// A ready level marked Refreshing keeps its last listing until the next one
// settles. A directory whose listing fails also clears the mark on every level
// below it, which it does not list.
type LevelState struct {
	Kind LevelKind
	// Level is the kept listing of a ready level.
	Level DirLevel
	// Failure is why the listing failed, on a failed level or beside a kept one.
	Failure *RemoteFailure
	// Refreshing says a ready level's listing in flight; its entries are the
	// previous ones.
	Refreshing bool
}

// LoadingLevel returns a level that is not listed yet.
func LoadingLevel() LevelState { return LevelState{Kind: LevelLoading} }

// ReadyLevel returns a listed level.
func ReadyLevel(level DirLevel) LevelState { return LevelState{Kind: LevelReady, Level: level} }

// FailedLevel returns a level whose listing failed with no kept contents.
func FailedLevel(failure RemoteFailure) LevelState {
	return LevelState{Kind: LevelFailed, Failure: &failure}
}

// FilesTreeState is one pane's tree: its root, the levels it has asked for,
// and what is open (store.ts:86-100). Every path is absolute: the root is the
// session's working directory as the Host reports it, and a child is the
// parent joined with the entry name.
type FilesTreeState struct {
	AutoRefresh bool
	// Root is the absolute path of the workspace root this tree is rooted at.
	Root string
	// Levels holds the level state by absolute directory path; a path absent
	// from it was never asked for.
	Levels map[string]LevelState
	// Expanded holds the expanded absolute directory paths, root included.
	Expanded []string
}

// NewFilesTreeState returns a tree rooted at root with the root expanded, as
// the store's `start` action seeds it (store.ts:316-324).
func NewFilesTreeState(root string) *FilesTreeState {
	return &FilesTreeState{Root: root, Levels: map[string]LevelState{}, Expanded: []string{root}, AutoRefresh: true}
}

// SearchResultKind is which branch a settled search holds
// (store.ts:102-135).
type SearchResultKind uint8

const (
	// SearchFound is a search that answered with matches.
	SearchFound SearchResultKind = iota
	// SearchFailed is a search the Host could not run.
	SearchFailed
)

// FilesSearchResult is one settled search, as the pane draws it instead of the
// tree: the matches, or why the Host could not search (store.ts:102-135).
type FilesSearchResult struct {
	Kind SearchResultKind
	// Query is the trimmed query the search answered, which the rows highlight.
	Query string
	// Tree is the matches as a tree; its Expanded is the search's own and starts
	// with every level.
	Tree *FilesTreeState
	// Count is how many entries the search returned.
	Count int
	// Truncated says more entries matched than the Host returns, so only its
	// first Count are drawn.
	Truncated bool
	// Incomplete says part of the workspace was not searched: the Host's search
	// passed its file limit, or a directory could not be read.
	Incomplete bool
	// HiddenLeftOut says the search was asked to leave out hidden entries; it
	// does not say that any were.
	HiddenLeftOut bool
	// Excluded says the search was given at least one enabled exclusion rule; it
	// does not say that a rule matched.
	Excluded bool
	// Ignored says the search was asked to respect ignore files; it does not say
	// that one ignored anything.
	Ignored bool
	// Failure is why the Host could not search, on a failed result.
	Failure *RemoteFailure
}

// FilesSearchState is one pane's search while its query is not blank
// (store.ts:137-143).
type FilesSearchState struct {
	// Pending says a search is running; the last settled result stays drawn
	// until its answer replaces it.
	Pending bool
	// Result is the last settled search; nil until the pane's first search
	// settles.
	Result *FilesSearchResult
}

// FilesPaneState is one pane's navigator: whether and how wide it is shown, its
// tree once started, and its search (store.ts:145-162).
type FilesPaneState struct {
	// Open says whether a preview's navigator is shown; nil, hidden, until the
	// pane's first choice. The files page shows its tree regardless.
	Open *bool
	// Width is the reader's width preference in CSS pixels; the navigator clamps
	// it to the room it has.
	Width float32
	// Tree is the tree, listed once the navigator is first shown.
	Tree *FilesTreeState
	// Query is the search field's text, as typed; not persisted.
	Query string
	// SearchBarOpen says whether the files page draws its search bar; hiding it
	// retains the query and results.
	SearchBarOpen bool
	// Search is the pane's search, which the navigator draws instead of the
	// tree; nil while the query is blank.
	Search *FilesSearchState
}

// FilesState is every pane's navigator, keyed by pane id (store.ts:164-167).
type FilesState struct {
	ByPane map[string]*FilesPaneState
}

// NewFilesState returns an empty store state, as the store's `init` does
// (store.ts:313).
func NewFilesState() *FilesState { return &FilesState{ByPane: map[string]*FilesPaneState{}} }

// Pane returns one pane's record, created by its first write (store.ts:262-271).
func (s *FilesState) Pane(pane string) *FilesPaneState {
	record, known := s.ByPane[pane]
	if !known {
		record = &FilesPaneState{Width: DefaultNavigatorWidth}
		s.ByPane[pane] = record
	}
	return record
}

// Tree returns one pane's started tree. It returns false when the pane has no
// tree, which the official store throws on (store.ts:273-284); every action
// below then leaves the pane alone.
func (s *FilesState) Tree(pane string) (*FilesTreeState, bool) {
	record, known := s.ByPane[pane]
	if !known || record.Tree == nil {
		return nil, false
	}
	return record.Tree, true
}

// AutoRefresh records whether the pane's tree rereads a directory when it
// changes (store.ts:315).
func (s *FilesState) AutoRefresh(pane string, enabled bool) {
	if tree, ok := s.Tree(pane); ok {
		tree.AutoRefresh = enabled
	}
}

// Start seeds one pane's tree at its workspace root, with the root expanded
// (store.ts:316-324).
func (s *FilesState) Start(pane, root string) {
	s.Pane(pane).Tree = NewFilesTreeState(root)
}

// Loading marks one directory as being listed; a listed level keeps its
// entries and is marked refreshing (store.ts:325-336).
func (s *FilesState) Loading(pane, path string) {
	tree, ok := s.Tree(pane)
	if !ok {
		return
	}
	level, known := tree.Levels[path]
	switch {
	case !known || level.Kind != LevelReady:
		tree.Levels[path] = LoadingLevel()
	case !level.Refreshing:
		level.Refreshing = true
		tree.Levels[path] = level
	}
}

// Loaded records one directory's contents, dropping the expansion and the kept
// levels of the directories that disappeared from it (store.ts:337-358).
func (s *FilesState) Loaded(pane, path string, level DirLevel) {
	tree, ok := s.Tree(pane)
	if !ok {
		return
	}
	if previous, known := tree.Levels[path]; known && previous.Kind == LevelReady {
		folders := make(map[string]bool, len(level.Entries))
		for _, entry := range level.Entries {
			if entry.Type == KindDirectory {
				folders[entry.Name] = true
			}
		}
		for _, entry := range previous.Level.Entries {
			if entry.Type != KindDirectory || folders[entry.Name] {
				continue
			}
			removed := ChildPath(path, entry.Name)
			tree.Expanded = filterPaths(tree.Expanded, func(value string) bool {
				return value != removed && !strings.HasPrefix(value, removed+"/")
			})
			for _, key := range SortedLevelPaths(tree.Levels) {
				if key == removed || strings.HasPrefix(key, removed+"/") {
					delete(tree.Levels, key)
				}
			}
		}
	}
	tree.Levels[path] = ReadyLevel(level)
}

// Failed records why one directory could not be listed, and ends the refresh
// of the levels below it (store.ts:359-380).
func (s *FilesState) Failed(pane, path string, failure RemoteFailure) {
	tree, ok := s.Tree(pane)
	if !ok {
		return
	}
	if level, known := tree.Levels[path]; known && level.Kind == LevelReady {
		tree.Levels[path] = LevelState{Kind: LevelReady, Level: level.Level, Failure: &failure}
	} else {
		tree.Levels[path] = FailedLevel(failure)
	}
	// A directory that failed to list lists none below it, so their kept
	// listings are the latest known.
	below := strings.TrimRight(strings.ReplaceAll(path, `\`, "/"), "/") + "/"
	for _, key := range SortedLevelPaths(tree.Levels) {
		kept, known := tree.Levels[key]
		if !known || !strings.HasPrefix(key, below) || kept.Kind != LevelReady || !kept.Refreshing {
			continue
		}
		kept.Refreshing = false
		tree.Levels[key] = kept
	}
}

// Toggled opens a collapsed directory, or collapses an open one. A collapsed
// level keeps what it loaded, so reopening it draws at once
// (store.ts:381-394).
// Collapsed folds the tree back to its root while keeping every listed level,
// as a remounted navigator does after a refresh: the folders' new contents are
// already in the store, and opening one reveals them.
func (s *FilesState) Collapsed(pane, root string) {
	tree, ok := s.Tree(pane)
	if !ok {
		return
	}
	tree.Expanded = []string{root}
}
func (s *FilesState) Toggled(pane, path string) {
	tree, ok := s.Tree(pane)
	if !ok {
		return
	}
	for i, expanded := range tree.Expanded {
		if expanded == path {
			tree.Expanded = append(tree.Expanded[:i], tree.Expanded[i+1:]...)
			return
		}
	}
	tree.Expanded = append(tree.Expanded, path)
}

// Shown shows or hides one pane's navigator (store.ts:395-401).
func (s *FilesState) Shown(pane string, open bool) { s.Pane(pane).Open = &open }

// SearchBarShown shows or hides the files page's search bar without changing
// its search (store.ts:402-408).
func (s *FilesState) SearchBarShown(pane string, open bool) { s.Pane(pane).SearchBarOpen = open }

// Resized records one pane's navigator width preference (store.ts:409-415).
func (s *FilesState) Resized(pane string, width float32) { s.Pane(pane).Width = width }

// Forget forgets one pane's navigator and tree (store.ts:416-423).
func (s *FilesState) Forget(pane string) { delete(s.ByPane, pane) }

// Queried records the search field's text. A blank query ends the search, and
// the pane draws its tree again; otherwise the last result stays drawn until
// the next is recorded (store.ts:424-436).
func (s *FilesState) Queried(pane, query string) {
	record := s.Pane(pane)
	record.Query = query
	if strings.TrimSpace(query) == "" {
		record.Search = nil
	}
}

// Searching records that a search started, keeping the last result drawn;
// ignored while the query is blank (store.ts:437-448).
func (s *FilesState) Searching(pane string) {
	record, known := s.ByPane[pane]
	if !known || strings.TrimSpace(record.Query) == "" {
		return
	}
	var kept *FilesSearchResult
	if record.Search != nil && record.Search.Result != nil && record.Search.Result.Kind != SearchFailed {
		kept = record.Search.Result
	}
	record.Search = &FilesSearchState{Pending: true, Result: kept}
}

// Searched records a search's result, ending the pending search; ignored while
// the query is blank (store.ts:449-458).
func (s *FilesState) Searched(pane string, result FilesSearchResult) {
	record, known := s.ByPane[pane]
	if !known || strings.TrimSpace(record.Query) == "" {
		return
	}
	record.Search = &FilesSearchState{Pending: false, Result: &result}
}

// SearchToggled opens a collapsed directory of the search's tree, or collapses
// an open one; the listed tree's expansion stays as it was (store.ts:459-472).
func (s *FilesState) SearchToggled(pane, path string) {
	search, known := s.ByPane[pane]
	if !known || search.Search == nil || search.Search.Result == nil || search.Search.Result.Kind != SearchFound {
		return
	}
	tree := search.Search.Result.Tree
	if tree == nil {
		return
	}
	expanded := tree.Expanded
	for i, value := range expanded {
		if value == path {
			tree.Expanded = append(expanded[:i], expanded[i+1:]...)
			return
		}
	}
	tree.Expanded = append(expanded, path)
}

// ChildPath returns the absolute path of one child entry, joined with `/`
// whatever the parent's separators: the Host resolves mixed separators, and
// the tree only needs a stable key (store.ts:169-180).
func ChildPath(parent, name string) string {
	return strings.TrimRight(parent, `/\`) + "/" + name
}

// TreeFileLocation is where a file sits in the listed tree (store.ts:182-190).
type TreeFileLocation struct {
	// Ancestors are the listed ancestor directories, outermost first, with the
	// parent each is listed under.
	Ancestors []TreeAncestor
	// Current is the file's tree key, once every level on the way is listed and
	// holds it.
	Current string
}

// TreeAncestor is one listed ancestor directory and the parent it is listed
// under.
type TreeAncestor struct {
	Parent string
	Path   string
}

// LocateFile walks the listed levels to a workspace-relative file, keeping the
// listing's spelling of each name; a Windows root also matches names
// regardless of case (store.ts:203-228).
//
// Pending reports that a level on the way is still being listed, or is listed
// again and lacks the next name, so the file may yet appear.
func LocateFile(tree FilesTreeState, relativePath string) (location TreeFileLocation, pending bool) {
	if relativePath == "" {
		return location, false
	}
	parts := strings.Split(relativePath, "/")
	caseless := windowsRoot(tree.Root)
	parent := tree.Root
	for index, part := range parts {
		level, known := tree.Levels[parent]
		if !known || level.Kind != LevelReady {
			return location, !known || level.Kind == LevelLoading
		}
		want := KindFile
		if index != len(parts)-1 {
			want = KindDirectory
		}
		var entry WorkspaceDirectoryEntry
		found := false
		for _, candidate := range level.Level.Entries {
			if candidate.Type == want && candidate.Name == part {
				entry, found = candidate, true
				break
			}
		}
		if !found && caseless {
			for _, candidate := range level.Level.Entries {
				if candidate.Type == want && strings.EqualFold(candidate.Name, part) {
					entry, found = candidate, true
					break
				}
			}
		}
		if !found {
			return location, level.Refreshing
		}
		path := ChildPath(parent, entry.Name)
		if want == KindDirectory {
			location.Ancestors = append(location.Ancestors, TreeAncestor{Parent: parent, Path: path})
		}
		parent = path
	}
	location.Current = parent
	return location, false
}

// RelativeFileOf returns the workspace-relative path of the file a tab shows,
// when it is a file of this Session under the tree's root; dot segments are
// not resolved here (store.ts:230-247).
//
// An absolute path is under a Windows drive or UNC root regardless of case and
// separator spelling, and under a POSIX root only with the root's exact case.
func RelativeFileOf(address, sessionID, root string) (string, bool) {
	file, ok := ParseFileAddress(address)
	if !ok || file.Scope != FileScopeSession || file.SessionID != sessionID {
		return "", false
	}
	path := strings.ReplaceAll(file.Path, `\`, "/")
	if relative, ok := UnderRoot(path, root); ok {
		path = relative
	} else if IsAbsoluteWorkspacePath(path) {
		return "", false
	}
	if path == "" || IsAbsoluteWorkspacePath(path) {
		return "", false
	}
	for _, part := range strings.Split(path, "/") {
		if part == "" || part == "." || part == ".." {
			return "", false
		}
	}
	return path, true
}

// UnderRoot returns an absolute `/`-separated path relative to a tree's root,
// or false when it is outside it (store.ts:249-260).
func UnderRoot(path, root string) (string, bool) {
	prefix := strings.TrimRight(strings.ReplaceAll(root, `\`, "/"), "/") + "/"
	if len(path) < len(prefix) {
		return "", false
	}
	head := path[:len(prefix)]
	matches := head == prefix
	if !matches && windowsRoot(prefix) {
		matches = strings.EqualFold(head, prefix)
	}
	if !matches {
		return "", false
	}
	return path[len(prefix):], true
}

// windowsRoot reports whether a root is a Windows drive or UNC path, in either
// separator spelling, where names compare regardless of case
// (store.ts:192-201).
func windowsRoot(root string) bool {
	path := strings.ReplaceAll(root, `\`, "/")
	if len(path) >= 3 && isASCIILetter(path[0]) && path[1] == ':' && path[2] == '/' {
		return true
	}
	return strings.HasPrefix(path, "//")
}

// filterPaths returns paths without those keep rejects, in order.
func filterPaths(paths []string, keep func(string) bool) []string {
	kept := make([]string, 0, len(paths))
	for _, path := range paths {
		if keep(path) {
			kept = append(kept, path)
		}
	}
	return kept
}
