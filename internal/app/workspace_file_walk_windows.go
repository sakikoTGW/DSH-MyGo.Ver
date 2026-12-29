package app

import (
	"cmp"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"

	"dsh-mygo/internal/features/sidebar/sidebarfiles"
	"dsh-mygo/internal/platform/dirnames"
)

func indexedHidden(info os.FileInfo) bool {
	if info == nil {
		return false
	}
	attr, ok := info.Sys().(*syscall.Win32FileAttributeData)
	return ok && attr.FileAttributes&syscall.FILE_ATTRIBUTE_HIDDEN != 0
}

func indexedEntryHidden(entry os.DirEntry) bool {
	// On Windows the attributes are part of the directory record.
	info, _ := entry.Info()
	return indexedHidden(info)
}

type directoryListing struct {
	dir     *indexedDirectory
	entries []dirnames.Entry
	ok      bool
}

// seedLocal reads directories in parallel, but only the owner updates the
// catalog and ignore matchers. Pending work is a depth-first stack, not an
// unbounded goroutine per directory. No partial table escapes on failure.
func (t *workspaceFileTable) seedLocal(parent context.Context, root *os.Root) bool {
	base := t.dirs["."]
	f, err := root.Open(".")
	if err != nil {
		return false
	}
	defer f.Close()
	ctx, cancel := context.WithCancel(parent)
	var wg sync.WaitGroup
	defer func() { cancel(); wg.Wait() }()
	work := make(chan *indexedDirectory)
	results := make(chan directoryListing)
	for range min(runtime.GOMAXPROCS(0), 6) {
		wg.Go(func() {
			var buf dirnames.Buffer
			for {
				select {
				case <-ctx.Done():
					return
				case d := <-work:
					rel := strings.TrimSuffix(d.prefix, "/")
					if rel == "" {
						rel = "."
					}
					rows, ok := buf.Read(ctx, f, rel, fileIndexLimit)
					select {
					case results <- directoryListing{d, rows, ok}:
					case <-ctx.Done():
						return
					}
				}
			}
		})
	}
	stack := []*indexedDirectory{base}
	for active := 0; len(stack) != 0 || active != 0; {
		var send chan *indexedDirectory
		var next *indexedDirectory
		if len(stack) > 0 {
			send, next = work, stack[len(stack)-1]
		}
		select {
		case <-ctx.Done():
			return false
		case send <- next:
			stack = stack[:len(stack)-1]
			active++
		case res := <-results:
			active--
			if !res.ok || !t.mergeDirectory(ctx, res, &stack) {
				return false
			}
		}
	}
	return true
}

func (t *workspaceFileTable) mergeDirectory(ctx context.Context, listing directoryListing, pending *[]*indexedDirectory) bool {
	d := listing.dir
	if t.opts.ignore {
		var git, dot bool
		for _, e := range listing.entries {
			switch {
			case strings.EqualFold(e.Name, ".rgignore"), d.parent != nil && strings.EqualFold(e.Name, ".git"):
				return false // rg-specific precedence and nested repository boundaries
			case strings.EqualFold(e.Name, ".gitignore"):
				git = true
			case strings.EqualFold(e.Name, ".ignore"):
				dot = true
			}
		}
		base := strings.TrimSuffix(d.prefix, "/")
		t.dot.PrepareDirectory(base, git, dot)
		if d.repo != "" {
			if d.repo != t.opts.root {
				rel, err := filepath.Rel(d.repo, filepath.Join(t.opts.root, filepath.FromSlash(base)))
				if err != nil || !filepath.IsLocal(rel) {
					return false
				}
				base = filepath.ToSlash(rel)
			}
			m := t.repos[d.repo]
			if m == nil {
				m = sidebarfiles.NewGitIgnoreMatcher(d.repo)
				t.repos[d.repo] = m
			}
			m.PrepareDirectory(base, git, dot)
		}
	}
	// Compact the worker's listing in place before allocating permanent rows.
	// This avoids both retaining excluded entries and growing wide folders
	// through a succession of larger backing arrays.
	visible := listing.entries[:0]
	for _, e := range listing.entries {
		if ctx.Err() != nil {
			return false
		}
		rel := d.prefix + e.Name
		if t.skip(rel) || !validIndexPath(e.Name) || !t.visibleEntry(rel, d.repo, e.Dir, e.Hidden) {
			continue
		}
		e.Name = rel
		visible = append(visible, e)
	}
	d.rows = make([]indexedFileRow, len(visible))
	for i, e := range visible {
		if ctx.Err() != nil || t.dirs["."].files >= fileIndexLimit || len(t.dirs) >= fileIndexLimit || d.depth >= 256 {
			return false
		}
		rel := e.Name
		row := d.row(rel)
		if e.Dir {
			row.child = d.subdir(rel, d.repo)
			t.dirs[rel] = row.child
			*pending = append(*pending, row.child)
		} else {
			d.count(1)
		}
		d.rows[i] = row
	}
	slices.SortFunc(d.rows, func(a, b indexedFileRow) int { return cmp.Compare(a.rel, b.rel) })
	return true
}
