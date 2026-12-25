package sidebarfiles

import (
	"strings"
	"sync"
)

// Controller keeps one pane's tree listed and watched through Deps, the native
// stand-in for the face's directory half (face.ts:609-638, `open`, and
// directory-node.ts). It owns the pane's FilesState record and the
// DirectoryNode shape; the shell owns drawing and the goroutine that calls
// Deps.Redraw.
//
// One Controller serves one pane of one Session. Its methods may be called
// from the drawing goroutine and from a watch callback at once; state writes
// are serialized.
type Controller struct {
	// Deps is the shell's listing, watch, and open face.
	Deps Deps
	// State is the Session's store instance.
	State *FilesState
	// Pane is the right-Sidebar pane this controller draws.
	Pane string
	// SessionID is the Session whose workspace is listed and searched.
	SessionID string
	// ShowHidden says whether hidden entries are drawn, from the workspace's
	// search preferences (FileNavigator.tsx:189).
	ShowHidden bool
	// CanOpen reports whether a file opens; nil opens every file
	// (FileNavigator.tsx:181,259).
	CanOpen func(entry TreeEntry) bool

	mu         sync.Mutex
	root       *DirectoryNode
	stops      map[string]func()
	searched   string
	cancel     chan struct{}
	generation uint64
}

// NewController returns a controller for one pane, with its store record
// created and its tree rooted at root.
func NewController(deps Deps, state *FilesState, sessionID, pane, root string) *Controller {
	if state == nil {
		state = NewFilesState()
	}
	controller := &Controller{Deps: deps, State: state, Pane: pane, SessionID: sessionID, stops: map[string]func(){}}
	controller.State.Pane(pane)
	// A tree the store keeps at that root is kept, as the face's open does
	// (face.ts:609-619).
	if tree, known := controller.State.Tree(pane); !known || tree.Root != root {
		controller.State.Start(pane, root)
	}
	controller.root = NewDirectoryNode(root)
	return controller
}

// Start lists the tree's root and opens its watch, as the face's hold does
// (face.ts:704-721). A tree already listed at this root is left as it is.
func (c *Controller) Start() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.listLocked(c.treeRootLocked())
}

// Reload rereads every expanded directory in place, preserving the user's open
// folders as the official workspace README requires (README.md:67).
func (c *Controller) Reload() {
	c.mu.Lock()
	defer c.mu.Unlock()
	tree, ok := c.State.Tree(c.Pane)
	if !ok {
		return
	}
	if c.root != nil {
		c.root.MarkTreeDirty()
	}
	c.listLocked(tree.Root)
	if c.root != nil {
		for _, path := range c.root.OpenPaths() {
			c.listLocked(path)
		}
	}
}

// Toggle opens or collapses one directory and lists it the first time it
// opens, as the face's expand does (face.ts:482-504). An opening directory is
// expanded before it is listed, so its rows draw a loading line once.
func (c *Controller) Toggle(entry TreeEntry, expand bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	tree, ok := c.State.Tree(c.Pane)
	if !ok {
		return
	}
	open := containsPath(tree.Expanded, entry.Path)
	if open == expand {
		return
	}
	c.State.Toggled(c.Pane, entry.Path)
	if !expand {
		if c.root != nil {
			c.root.Collapse(entry.Path)
		}
		// Closing a directory drops its whole active subtree (directory-node.ts:76-86,111-116).
		c.stopSubtreeWatchesLocked(entry.Path)
		return
	}
	if c.root != nil {
		parent := StoreParentOf(*tree, entry.Path)
		node := c.root.Find(parent)
		if node == nil {
			node = c.root
		}
		node.Expand(entry.Path, nil)
	}
	c.listLocked(entry.Path)
}

// Open opens one file through Deps, as the tree's onOpen does
// (FileNavigator.tsx:258).
func (c *Controller) Open(entry TreeEntry) {
	if c.Deps.Open != nil {
		c.Deps.Open(entry)
	}
}

// SetAutoRefresh records the pane's automatic reread setting and applies it to
// the open directories (face.ts:727-730).
func (c *Controller) SetAutoRefresh(enabled bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.State.AutoRefresh(c.Pane, enabled)
	if c.root != nil {
		c.root.SetAutomatic(enabled)
	}
}

// Close stops every watch and forgets the pane's records, as the face's forget
// does (face.ts:427-435).
func (c *Controller) Close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, stop := range c.stops {
		stop()
	}
	c.stops = map[string]func(){}
	if c.root != nil {
		c.root.Close()
		c.root = nil
	}
	c.cancelLocked()
	c.State.Forget(c.Pane)
}

// PaneState returns the pane's store record, for a drawing that reads it
// directly.
func (c *Controller) PaneState() *FilesPaneState { return c.State.Pane(c.Pane) }

// Snapshot returns a copy of the pane's record taken under the controller's
// lock, for a caller outside the drawing goroutine.
func (c *Controller) Snapshot() FilesPaneState {
	c.mu.Lock()
	defer c.mu.Unlock()
	return *c.State.Pane(c.Pane)
}

// SetShowHidden changes whether hidden entries are included in tree inputs.
// It shares the controller lock with rendering and watch/search callbacks.
func (c *Controller) SetShowHidden(show bool) {
	c.mu.Lock()
	c.ShowHidden = show
	c.mu.Unlock()
}

// TreeInput returns the tree's input for the drawing, or nil before the tree is
// started. Current is the file a tab shows, as LocateFile finds it
// (FileNavigator.tsx:225-249).
func (c *Controller) TreeInput(current string) *TreeInput {
	c.mu.Lock()
	defer c.mu.Unlock()
	tree, ok := c.State.Tree(c.Pane)
	if !ok {
		return nil
	}
	input := WorkspaceTreeInput(*tree, c.ShowHidden, current, c.Deps.Text)
	input.CanOpen = c.canOpen
	return &input
}

// SearchTreeInput returns the input for a settled search's matches, or nil
// when no search settled with matches (FileNavigator.tsx:240-249, 411-418).
func (c *Controller) SearchTreeInput(current string) *TreeInput {
	c.mu.Lock()
	defer c.mu.Unlock()
	pane, known := c.State.ByPane[c.Pane]
	if !known || pane.Search == nil || pane.Search.Result == nil || pane.Search.Result.Kind != SearchFound {
		return nil
	}
	result := pane.Search.Result
	if result.Tree == nil || result.Count == 0 {
		return nil
	}
	input := SearchTreeInput(*result.Tree, result.Query, current, c.ShowHidden)
	input.CanOpen = c.canOpen
	return &input
}

// Search runs the pane's search when its trimmed query changed, as the face
// does when the field changes (face.ts:764-778). A blank query ends the
// search; a newer query aborts the running one and drops its answer.
//
// The search itself runs on its own goroutine, and the result is written under
// the controller's lock; Deps.Redraw is called once it lands.
func (c *Controller) Search(search SearchWorkspace, preferences SearchPreferences) {
	if search == nil {
		return
	}
	c.mu.Lock()
	pane, known := c.State.ByPane[c.Pane]
	if !known {
		c.mu.Unlock()
		return
	}
	query := strings.TrimSpace(pane.Query)
	if query == c.searched {
		c.mu.Unlock()
		return
	}
	// Recording the text ends a blank search, as the face's setQuery does
	// (face.ts:764-778).
	c.State.Queried(c.Pane, pane.Query)
	c.searched = query
	c.cancelLocked()
	if query == "" {
		c.mu.Unlock()
		return
	}
	tree, _ := c.State.Tree(c.Pane)
	root := ""
	if tree != nil {
		root = tree.Root
	}
	request := SearchRequestOf(query, preferences)
	done := make(chan struct{})
	c.cancel = done
	c.generation++
	generation := c.generation
	c.State.Searching(c.Pane)
	c.mu.Unlock()

	go func() {
		answer, failure := search(c.SessionID, request, done)
		c.mu.Lock()
		if generation != c.generation || c.cancel != done {
			c.mu.Unlock()
			return
		}
		c.cancel = nil
		var result FilesSearchResult
		if failure != nil {
			result = SearchFailureOf(query, *failure)
		} else {
			result = SearchResultOf(query, root, answer, preferences)
		}
		c.State.Searched(c.Pane, result)
		c.mu.Unlock()
		if c.Deps.Redraw != nil {
			c.Deps.Redraw()
		}
	}()
}

// RetrySearch runs the pane's search again with its current text
// (face.ts:546-551).
func (c *Controller) RetrySearch(search SearchWorkspace, preferences SearchPreferences) {
	c.mu.Lock()
	c.searched = ""
	c.mu.Unlock()
	c.Search(search, preferences)
}

// CancelSearch aborts a running search and drops its answer, as ending the
// search does (face.ts:505-514).
func (c *Controller) CancelSearch() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.cancelLocked()
	c.searched = ""
}

// canOpen settles one entry's openability through CanOpen.
func (c *Controller) canOpen(entry TreeEntry) bool {
	if c.CanOpen == nil {
		return true
	}
	return c.CanOpen(entry)
}

// treeRootLocked returns the tree's root, or the empty string without a tree.
func (c *Controller) treeRootLocked() string {
	tree, ok := c.State.Tree(c.Pane)
	if !ok {
		return ""
	}
	return tree.Root
}

// listLocked marks one directory loading, lists it through Deps.List, records
// the answer, and opens its watch, as the face's load does (face.ts:447-457).
func (c *Controller) listLocked(path string) {
	if path == "" || c.Deps.List == nil {
		return
	}
	c.State.Loading(c.Pane, path)
	level, err := c.Deps.List(path)
	if err != nil {
		c.State.Failed(c.Pane, path, RemoteFailure{Code: "workspace-file/unavailable", Message: err.Error()})
		return
	}
	c.State.Loaded(c.Pane, path, level)
	if c.root != nil {
		if node := c.root.Find(path); node != nil {
			closed, _ := node.Reconcile(level)
			for _, closedPath := range closed {
				c.stopSubtreeWatchesLocked(closedPath)
			}
		}
	}
	c.watchLocked(path)
}

// watchLocked opens one directory's watch the first time it is listed
// (face.ts:51-80; DirectoryNode.follow, directory-node.ts:118-132).
func (c *Controller) watchLocked(path string) {
	if c.Deps.Watch == nil {
		return
	}
	if _, watching := c.stops[path]; watching {
		return
	}
	stop, err := c.Deps.Watch(path, func() { c.changed(path) })
	if err != nil || stop == nil {
		return
	}
	c.stops[path] = stop
}

// stopWatchLocked ends one directory's watch, as collapsing it does
// (face.ts:497).
func (c *Controller) stopWatchLocked(path string) {
	stop, watching := c.stops[path]
	if !watching {
		return
	}
	delete(c.stops, path)
	stop()
}

func (c *Controller) stopSubtreeWatchesLocked(path string) {
	for watched := range c.stops {
		if watched == path || hasPathPrefix(watched, path) {
			c.stopWatchLocked(watched)
		}
	}
}

// changed is one directory's change notification: it rereads the directory
// when automatic refresh is on, and marks it dirty otherwise
// (directory-node.ts:118-132).
func (c *Controller) changed(path string) {
	c.mu.Lock()
	tree, ok := c.State.Tree(c.Pane)
	if !ok {
		c.mu.Unlock()
		return
	}
	automatic := tree.AutoRefresh
	if c.root != nil {
		if node := c.root.Find(path); node != nil {
			node.MarkDirty()
			if !node.Automatic {
				automatic = false
			}
		}
	}
	if automatic {
		c.listLocked(path)
	}
	c.mu.Unlock()
	if automatic && c.Deps.Redraw != nil {
		c.Deps.Redraw()
	}
}

// cancelLocked aborts the running search, if any, and drops its generation.
func (c *Controller) cancelLocked() {
	if c.cancel != nil {
		close(c.cancel)
		c.cancel = nil
	}
	c.generation++
}
