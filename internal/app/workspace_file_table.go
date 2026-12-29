package app

import (
	"cmp"
	"context"
	"io"
	"io/fs"
	"math/bits"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"dsh-mygo/internal/features/sidebar/sidebarfiles"
)

const (
	fileIndexLimit  = 100000
	fileResultLimit = 512
	fileBlockSize   = 64
)

// Sorted siblings in directories ordered by depth and parent prefix give
// exactly SearchMatchList order. Empty directories have no listed descendant
// and are kept only to recognize new children from the watch.
type workspaceFileTable struct {
	opts                      workspaceFileOptions
	dirs                      map[string]*indexedDirectory
	order                     []*indexedDirectory
	excluded                  map[string]bool
	dot, global               *sidebarfiles.IgnoreMatcher
	repos                     map[string]*sidebarfiles.IgnoreMatcher
	changed, incomplete, full bool
}

type indexedDirectory struct {
	prefix, foldedPrefix, repo string
	parent                     *indexedDirectory
	depth, files               int
	rows                       []indexedFileRow
	blocks                     []uint64
}

type indexedFileRow struct {
	rel, folded string
	child       *indexedDirectory
}

// Keep the original path for allocation-free results. Its directory prefix
// is folded only once, even when thousands of names share it. Lowercase
// basenames reuse the bytes in rel.
func (d *indexedDirectory) row(rel string) indexedFileRow {
	return indexedFileRow{rel: rel, folded: strings.ToLower(rel[len(d.prefix):])}
}

func (d *indexedDirectory) subdir(rel, repo string) *indexedDirectory {
	prefix := rel + "/"
	return &indexedDirectory{prefix: prefix, foldedPrefix: strings.ToLower(prefix), repo: repo, parent: d, depth: d.depth + 1}
}

func newWorkspaceFileTable(opts workspaceFileOptions) *workspaceFileTable {
	t := &workspaceFileTable{opts: opts, excluded: make(map[string]bool)}
	for _, p := range opts.excludes {
		t.excluded[strings.Trim(p, "/")] = true
	}
	return t
}

func indexPathOrder(a, b string) int {
	if byDepth := strings.Count(a, "/") - strings.Count(b, "/"); byDepth != 0 {
		return byDepth
	}
	return cmp.Compare(a, b)
}

// Normal file edits require no listing. Name changes examine the individual
// changed entries. Moving a tree or rewriting its rules replaces that subtree.
func (t *workspaceFileTable) apply(ctx context.Context, dirty map[string]bool) bool {
	t.changed, t.full = false, false
	var changed []string
	for p := range dirty {
		// Validate before walking parents. An absolute root is its own
		// parent and would never reach the relative root ".".
		if p != "." && !validIndexPath(p) {
			continue
		}
		if t.opts.ignore && fileIgnoreSource(p) {
			if path.Base(p) == "exclude" {
				p = path.Dir(path.Dir(p)) // .git/info/exclude -> .git
			}
			p = path.Dir(p)
		}
		if p == "." {
			changed = []string{"."}
			break
		}
		// rg --files omits empty directories. On their first child,
		// reconcile from the nearest ancestor already in the index.
		for p != "." && t.dirs[path.Dir(p)] == nil {
			p = path.Dir(p)
		}
		if p == "." || t.skip(p) {
			continue
		}
		changed = append(changed, p)
	}
	if len(changed) == 0 {
		return true
	}
	root, err := os.OpenRoot(t.opts.root)
	if err != nil {
		return false
	}
	defer root.Close()
	if t.opts.ignore {
		// Ignore matchers cache parsed rules. One set per batch also handles
		// replacing an entire subtree that contains previously cached rules.
		t.dot = sidebarfiles.NewDotIgnoreMatcher(t.opts.root)
		t.global = sidebarfiles.NewGlobalGitIgnoreMatcher(t.opts.root, t.opts.home, t.opts.config)
		t.repos = make(map[string]*sidebarfiles.IgnoreMatcher)
		// The next batch needs fresh rules. Do not pin one map entry per
		// directory (including negative lookups) for the workspace lifetime.
		defer func() { t.dot, t.global, t.repos = nil, nil, nil }()
	}
	if changed[0] == "." {
		t.incomplete, t.full, t.changed = false, false, true
		t.dirs = make(map[string]*indexedDirectory)
		t.order = nil
		d := &indexedDirectory{}
		if t.opts.ignore {
			for dir := t.opts.root; ; dir = filepath.Dir(dir) {
				if indexGitRoot(dir) {
					d.repo = dir
					break
				}
				if filepath.Dir(dir) == dir {
					break
				}
			}
		}
		t.dirs["."] = d
		if t.seedLocal(ctx, root) {
			return true
		}
		if ctx.Err() != nil {
			return false
		}
		t.dirs = map[string]*indexedDirectory{".": d}
		d.rows, d.files = nil, 0
		if t.seed(ctx) {
			return true
		}
		// An interrupted or unavailable helper must not publish a partial
		// tree or duplicate any names in the portable reader.
		t.dirs = map[string]*indexedDirectory{".": d}
		d.rows, d.files = nil, 0
		return t.readDir(ctx, root, ".", d) && ctx.Err() == nil
	}
	slices.SortFunc(changed, indexPathOrder)
	refreshed := make(map[string]bool)
	for _, p := range changed {
		if ctx.Err() != nil {
			return false
		}
		parent := t.dirs[path.Dir(p)]
		if parent == nil || refreshed[p] {
			continue
		}
		// Earlier entries have already read any changed ancestor.
		covered := false
		for dir := path.Dir(p); dir != "."; dir = path.Dir(dir) {
			if refreshed[dir] {
				covered = true
				break
			}
		}
		if covered {
			continue
		}
		refreshed[p] = true
		info, err := root.Lstat(filepath.FromSlash(p))
		if err != nil && !os.IsNotExist(err) {
			t.incomplete = true
		}
		at, exists := slices.BinarySearchFunc(parent.rows, p, func(row indexedFileRow, p string) int {
			return cmp.Compare(row.rel, p)
		})
		if exists {
			// On case-insensitive volumes Lstat also resolves the former
			// spelling after a case-only rename. Check the actual names only
			// for ambiguous notifications, keeping ordinary edits O(1) I/O.
			if err == nil && slices.ContainsFunc(changed, func(other string) bool {
				return p != other && strings.EqualFold(p, other)
			}) && !exactIndexName(root, p) {
				err = os.ErrNotExist
			}
			row := parent.rows[at]
			if row.child == nil && err == nil && info.Mode().IsRegular() {
				continue
			}
			if row.child == nil {
				parent.count(-1)
			} else {
				parent.count(-row.child.files)
				t.drop(p, row.child)
			}
			parent.rows = slices.Delete(parent.rows, at, at+1)
			parent.blocks = nil
			t.changed = true
		}
		if err == nil {
			t.add(ctx, root, parent, at, p, info.Mode(), !t.opts.hidden && indexedHidden(info))
		}
	}
	return ctx.Err() == nil
}

func exactIndexName(root *os.Root, p string) bool {
	f, err := root.Open(filepath.FromSlash(path.Dir(p)))
	if err != nil {
		return false
	}
	defer f.Close()
	for {
		names, err := f.Readdirnames(256)
		if slices.Contains(names, path.Base(p)) {
			return true
		}
		if err != nil {
			return false
		}
	}
}

func validIndexPath(p string) bool {
	return p != "." && fs.ValidPath(p) && filepath.IsLocal(p) && !strings.ContainsAny(p, "\\:\x00\r\n")
}

func (t *workspaceFileTable) skip(rel string) bool {
	name := path.Base(rel)
	return vcsMetadataNames[name] || t.excluded[name] || t.excluded[rel]
}

func (d *indexedDirectory) count(n int) {
	for ; d != nil; d = d.parent {
		d.files += n
	}
}

func (t *workspaceFileTable) drop(p string, d *indexedDirectory) {
	delete(t.dirs, p)
	t.order = nil
	for _, row := range d.rows {
		if row.child != nil {
			t.drop(row.rel, row.child)
		}
	}
}

func (t *workspaceFileTable) readDir(ctx context.Context, root *os.Root, rel string, dir *indexedDirectory) bool {
	f, err := root.Open(filepath.FromSlash(rel))
	if err != nil {
		t.incomplete = true
		return false
	}
	defer f.Close()
	for ctx.Err() == nil && !t.full {
		entries, err := f.ReadDir(256)
		for _, e := range entries {
			if ctx.Err() != nil || t.full {
				break
			}
			p := dir.prefix + e.Name()
			if !t.skip(p) && validIndexPath(p) {
				t.add(ctx, root, dir, len(dir.rows), p, e.Type(), !t.opts.hidden && indexedEntryHidden(e))
			}
		}
		if err != nil {
			if err != io.EOF {
				t.incomplete = true
			}
			break
		}
	}
	slices.SortFunc(dir.rows, func(a, b indexedFileRow) int { return cmp.Compare(a.rel, b.rel) })
	return true
}

func (t *workspaceFileTable) add(ctx context.Context, root *os.Root, parent *indexedDirectory, at int, rel string, mode fs.FileMode, hidden bool) {
	if !mode.IsRegular() && !mode.IsDir() {
		return // Links, junctions, devices and other non-files.
	}
	repo := parent.repo
	if t.opts.ignore && repo == "" && mode.IsDir() {
		if dir := filepath.Join(t.opts.root, filepath.FromSlash(rel)); indexGitRoot(dir) {
			repo = dir
		}
	}
	if !t.visibleEntry(rel, repo, mode.IsDir(), hidden) {
		return
	}
	if t.dirs["."].files >= fileIndexLimit || len(t.dirs) >= fileIndexLimit {
		t.full, t.incomplete = true, true
		return
	}
	row := parent.row(rel)
	if mode.IsDir() {
		if parent.depth >= 256 {
			t.incomplete = true
			return
		}
		row.child = parent.subdir(rel, repo)
		t.dirs[rel] = row.child
		t.order = nil
		t.readDir(ctx, root, rel, row.child)
	} else {
		parent.count(1)
	}
	parent.rows = slices.Insert(parent.rows, at, row)
	parent.blocks = nil
	t.changed = true
}

func indexGitRoot(dir string) bool {
	info, err := os.Stat(filepath.Join(dir, ".git"))
	return err == nil && (info.IsDir() || info.Mode().IsRegular())
}

// Parents have already passed these checks. A .ignore whitelist has priority
// over Git rules, and an explicit whitelist may admit a dot entry.
func (t *workspaceFileTable) visibleEntry(rel, repo string, dir, hidden bool) bool {
	match := sidebarfiles.IgnoreMatchNone
	if t.opts.ignore {
		match = t.dot.Match(rel, dir)
		if match == sidebarfiles.IgnoreMatchNone && repo != "" {
			matcher := t.repos[repo]
			if matcher == nil {
				matcher = sidebarfiles.NewGitIgnoreMatcher(repo)
				t.repos[repo] = matcher
			}
			repoPath := rel
			if repo != t.opts.root {
				p, err := filepath.Rel(repo, filepath.Join(t.opts.root, filepath.FromSlash(rel)))
				if err == nil && filepath.IsLocal(p) {
					repoPath = filepath.ToSlash(p)
				} else {
					repoPath = ""
				}
			}
			match = matcher.Match(repoPath, dir)
			if match == sidebarfiles.IgnoreMatchNone {
				match = t.global.Match(rel, dir)
			}
		}
	}
	return match != sidebarfiles.IgnoreMatchIgnored &&
		(t.opts.hidden || match == sidebarfiles.IgnoreMatchWhitelisted || !hidden && !sidebarfiles.IsHiddenEntry(path.Base(rel)))
}

// A small filter per 64 entries prunes whole groups by byte trigrams.
// Collisions only add candidates, which always undergo exact substring checks.
const fileBlockWords = 32

func fileGram(s string) (int, uint64) {
	h := uint32(s[0])*65599*65599 + uint32(s[1])*65599 + uint32(s[2])
	h ^= h >> 11
	return int(h >> 6 & (fileBlockWords - 1)), uint64(1) << (h & 63)
}

func (d *indexedDirectory) indexBlocks() {
	// Small directories need only a fraction of a full 256-byte filter.
	// Use a power of two so lookup can fold the hash with a single mask.
	words := fileBlockWords
	if n := len(d.rows); n > 0 && n < fileBlockSize {
		words = 1 << max(1, bits.Len(uint(n-1))-1)
	}
	d.blocks = make([]uint64, words*((len(d.rows)+fileBlockSize-1)/fileBlockSize))
	for i, row := range d.rows {
		b := d.blocks[i/fileBlockSize*words:]
		for s := row.folded; len(s) >= 3; s = s[1:] {
			slot, mask := fileGram(s)
			b[slot&(words-1)] |= mask
		}
	}
}

func (t *workspaceFileTable) small() bool {
	return len(t.dirs)+t.dirs["."].files <= 20000
}

func (t *workspaceFileTable) prepareSmall() {
	if !t.small() {
		return
	}
	t.ensureOrder()
	for _, d := range t.order {
		if d.files != 0 && d.blocks == nil {
			d.indexBlocks()
		}
	}
}

func (t *workspaceFileTable) ensureOrder() {
	if t.order == nil {
		t.order = make([]*indexedDirectory, 0, len(t.dirs))
		for _, d := range t.dirs {
			t.order = append(t.order, d)
		}
		slices.SortFunc(t.order, func(a, b *indexedDirectory) int {
			if a.depth != b.depth {
				return a.depth - b.depth
			}
			return cmp.Compare(a.prefix, b.prefix)
		})
	}
}

func (t *workspaceFileTable) search(query string, canceled <-chan struct{}) sidebarfiles.WorkspaceSearchAnswer {
	ans := sidebarfiles.WorkspaceSearchAnswer{Incomplete: t.incomplete}
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return ans
	}
	t.ensureOrder()
	dirPart, namePart := path.Split(q)
	var a, b int
	var x, y uint64
	if len(namePart) >= 3 {
		a, x = fileGram(namePart)
		b, y = fileGram(namePart[len(namePart)-3:])
	}
	for _, d := range t.order {
		if d.files == 0 {
			continue
		}
		// A path match either lies entirely in the common prefix, or its
		// last slash aligns with the slash preceding the basename.
		if dirPart != "" && searchWasCanceled(canceled) {
			return sidebarfiles.WorkspaceSearchAnswer{}
		}
		all := dirPart != "" && strings.Contains(d.foldedPrefix, q)
		if dirPart != "" && !all && !strings.HasSuffix(d.foldedPrefix, dirPart) {
			continue
		}
		filter := !all && len(namePart) >= 3
		if d.blocks == nil && filter {
			d.indexBlocks()
		}
		words := min(len(d.blocks), fileBlockWords)
		for start := 0; start < len(d.rows); start += fileBlockSize {
			if searchWasCanceled(canceled) {
				return sidebarfiles.WorkspaceSearchAnswer{}
			}
			if filter {
				block := d.blocks[start/fileBlockSize*words:]
				if block[a&(words-1)]&x == 0 || block[b&(words-1)]&y == 0 {
					continue
				}
			}
			for _, row := range d.rows[start:min(start+fileBlockSize, len(d.rows))] {
				if dirPart == "" {
					if !strings.Contains(row.folded, namePart) {
						continue
					}
				} else if !all && !strings.HasPrefix(row.folded, namePart) {
					continue
				}
				kind := sidebarfiles.KindFile
				if row.child != nil {
					if row.child.files == 0 {
						continue
					}
					kind = sidebarfiles.KindDirectory
				}
				if len(ans.Matches) == fileResultLimit {
					ans.Truncated = true
					return ans
				}
				ans.Matches = append(ans.Matches, sidebarfiles.SearchMatch{Path: row.rel, Kind: kind})
			}
		}
	}
	return ans
}
