package app

import (
	"context"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"dsh-mygo/internal/core/directorywatch"
	"dsh-mygo/internal/features/sidebar/sidebarfiles"
)

// Keep only the active workspace. The desktop owns the watch and initial
// listing, so a canceled keystroke never cancels a subsequent query's work.
type workspaceFileIndex struct {
	mu      sync.Mutex
	current *workspaceFileCatalog
	version atomic.Uint64
}

type workspaceFileOptions struct {
	runtimeDir         string
	root, home, config string
	hidden, ignore     bool
	excludes           []string
}

type workspaceFileCatalog struct {
	opts     workspaceFileOptions
	ctx      context.Context
	cancel   context.CancelFunc
	requests chan workspaceFileQuery
	changes  chan struct{}
	mu       sync.Mutex
	dirty    map[string]bool
	lost     bool
	tableMu  sync.Mutex
	table    *workspaceFileTable
	active   workspaceFileQuery
}

type workspaceFileQuery struct {
	text     string
	canceled <-chan struct{}
	reply    chan sidebarfiles.WorkspaceSearchAnswer
	redraw   func()
}

func (idx *workspaceFileIndex) revision() uint64 { return idx.version.Load() }

func (c *workspaceFileCatalog) matches(opts workspaceFileOptions, req sidebarfiles.WorkspaceSearchRequest) bool {
	o := c.opts
	return o.root == opts.root && o.home == opts.home && o.config == opts.config && o.runtimeDir == opts.runtimeDir &&
		o.hidden == req.IncludeHidden && o.ignore == req.RespectGitignore &&
		slices.Equal(o.excludes, req.ExcludedPaths) && c.ctx.Err() == nil
}

// The UI never waits for a worker, opens files, or builds a table. A busy,
// dirty or large catalog takes the same asynchronous path as a cold search.
func (idx *workspaceFileIndex) trySearch(opts workspaceFileOptions, req sidebarfiles.WorkspaceSearchRequest, canceled <-chan struct{}, redraw func()) (sidebarfiles.WorkspaceSearchAnswer, bool) {
	var empty sidebarfiles.WorkspaceSearchAnswer
	if searchWasCanceled(canceled) || !idx.mu.TryLock() {
		return empty, false
	}
	defer idx.mu.Unlock()
	c := idx.current
	if c == nil || !c.matches(opts, req) || !c.tableMu.TryLock() {
		return empty, false
	}
	defer c.tableMu.Unlock()
	if c.table == nil || !c.table.small() || c.table.order == nil || !c.mu.TryLock() {
		return empty, false
	}
	pending := c.lost || len(c.dirty) != 0
	c.mu.Unlock()
	if pending {
		return empty, false
	}
	return c.searchLocked(workspaceFileQuery{text: req.Query, canceled: canceled, redraw: redraw}), true
}

func (c *workspaceFileCatalog) searchLocked(q workspaceFileQuery) sidebarfiles.WorkspaceSearchAnswer {
	if q.redraw != nil {
		c.active = workspaceFileQuery{canceled: q.canceled, redraw: q.redraw}
	}
	return c.table.search(q.text, q.canceled)
}

func (idx *workspaceFileIndex) close() {
	idx.mu.Lock()
	defer idx.mu.Unlock()
	if idx.current != nil {
		idx.current.cancel()
		idx.current = nil
		idx.version.Add(1)
	}
}

func (a *desktop) workspaceFileOptions(root string) workspaceFileOptions {
	home, _ := os.UserHomeDir()
	config := os.Getenv("XDG_CONFIG_HOME")
	if a.stateDir != "" {
		home = a.workspaceHome(root)
		config = filepath.Join(home, "config")
	}
	return workspaceFileOptions{root: root, home: home, config: config, runtimeDir: a.runtimeDir}
}

func (a *desktop) indexedWorkspaceFilesSearch(root string) sidebarfiles.SearchWorkspace {
	opts, parent, win := a.workspaceFileOptions(root), a.ctx, a.window
	fallback := a.workspaceFilesSearch(root)
	return func(id string, req sidebarfiles.WorkspaceSearchRequest, canceled <-chan struct{}) (sidebarfiles.WorkspaceSearchAnswer, *sidebarfiles.RemoteFailure) {
		if strings.TrimSpace(req.Query) == "" || searchWasCanceled(canceled) {
			return sidebarfiles.WorkspaceSearchAnswer{}, nil
		}
		if c := a.fileIndex.acquire(parent, opts, req); c != nil {
			q := workspaceFileQuery{text: req.Query, canceled: canceled, reply: make(chan sidebarfiles.WorkspaceSearchAnswer, 1)}
			if win != nil && canceled != nil {
				q.redraw = win.Invalidate
			}
			select {
			case c.requests <- q:
				select {
				case res := <-q.reply:
					return res, nil
				case <-canceled:
					return sidebarfiles.WorkspaceSearchAnswer{}, nil
				case <-c.ctx.Done():
				}
			case <-canceled:
				return sidebarfiles.WorkspaceSearchAnswer{}, nil
			case <-c.ctx.Done():
			}
		}
		return fallback(id, req, canceled)
	}
}

func (idx *workspaceFileIndex) acquire(parent context.Context, opts workspaceFileOptions, req sidebarfiles.WorkspaceSearchRequest) *workspaceFileCatalog {
	if !filepath.IsAbs(opts.root) || strings.HasPrefix(filepath.ToSlash(opts.root), "//") {
		return nil // Host-resolved roots and remote shares keep the original search.
	}
	opts.hidden, opts.ignore = req.IncludeHidden, req.RespectGitignore
	idx.mu.Lock()
	defer idx.mu.Unlock()
	if old := idx.current; old != nil {
		if old.matches(opts, req) {
			return old
		}
		old.cancel()
	}
	opts.excludes = slices.Clone(req.ExcludedPaths)
	c := &workspaceFileCatalog{opts: opts, requests: make(chan workspaceFileQuery), changes: make(chan struct{}, 1)}
	if parent == nil {
		// Headless previews have no desktop shutdown context.
		c.ctx, c.cancel = context.WithTimeout(context.Background(), time.Minute)
	} else {
		c.ctx, c.cancel = context.WithCancel(parent)
	}
	idx.current = c
	go c.run(&idx.version)
	return c
}

// The reader of the native notification queue must never wait for a scan.
// Coalesce saves and rename pairs while the single catalog owner is busy.
func (c *workspaceFileCatalog) notify(paths []string, overflow bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.lost = c.lost || overflow
	for _, p := range paths {
		if c.dirty["."] {
			break
		}
		if len(c.dirty) >= 4096 {
			// A build can create thousands of files under a single
			// excluded directory. Collapse that burst to its subtree.
			subtrees := make(map[string]bool)
			for rel := range c.dirty {
				top, _, _ := strings.Cut(rel, "/")
				subtrees[top] = true
			}
			if len(subtrees) >= 4096 {
				c.dirty = map[string]bool{".": true}
				break
			}
			c.dirty = subtrees
		}
		if c.dirty == nil {
			c.dirty = make(map[string]bool)
		}
		c.dirty[p] = true
	}
	select {
	case c.changes <- struct{}{}:
	default:
	}
}

func (c *workspaceFileCatalog) run(version *atomic.Uint64) {
	defer c.cancel()
	info, err := os.Lstat(c.opts.root)
	if err != nil || !info.IsDir() {
		return
	}
	w, err := directorywatch.WatchNames(c.ctx, c.opts.root, c.notify, func(p string) bool {
		return c.opts.ignore && fileIgnoreSource(p)
	})
	if err != nil {
		return
	}
	defer w.Close()
	table := newWorkspaceFileTable(c.opts)
	if !table.apply(c.ctx, map[string]bool{".": true}) {
		return
	}
	table.prepareSmall()
	c.tableMu.Lock()
	c.table = table
	c.tableMu.Unlock()
	var flush <-chan time.Time
	for {
		select {
		case <-c.ctx.Done():
			return
		case q := <-c.requests:
			if !searchWasCanceled(q.canceled) {
				c.tableMu.Lock()
				q.reply <- c.searchLocked(q)
				c.tableMu.Unlock()
			}
		case <-c.changes:
			if flush == nil {
				flush = time.After(25 * time.Millisecond)
			}
		case <-flush:
			flush = nil
			if !c.refresh(version) {
				return
			}
		}
	}
}

func (c *workspaceFileCatalog) refresh(version *atomic.Uint64) bool {
	c.tableMu.Lock()
	c.mu.Lock()
	dirty, lost := c.dirty, c.lost
	c.dirty = nil
	c.mu.Unlock()
	if !lost && !c.table.apply(c.ctx, dirty) {
		lost = true
	}
	if lost {
		c.cancel()
	} else if c.table.changed {
		c.table.prepareSmall()
	} else {
		c.tableMu.Unlock()
		return true
	}
	version.Add(1)
	active := c.active
	c.tableMu.Unlock()
	if active.redraw != nil && !searchWasCanceled(active.canceled) {
		active.redraw()
	}
	return !lost
}

func fileIgnoreSource(p string) bool {
	switch path.Base(p) {
	case ".ignore", ".gitignore", ".git":
		return true
	}
	return p == ".git/info/exclude" || strings.HasSuffix(p, "/.git/info/exclude")
}
