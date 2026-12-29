package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	"dsh-mygo/internal/features/sidebar/sidebarfiles"
)

func TestWorkspaceFileIndexTrySearch(t *testing.T) {
	root := t.TempDir()
	writeIndexedFixture(t, root, "a.txt", "")
	opts := workspaceFileOptions{root: root}
	req := sidebarfiles.WorkspaceSearchRequest{Query: ".txt"}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	c := &workspaceFileCatalog{opts: opts, ctx: ctx, cancel: cancel}
	idx := workspaceFileIndex{current: c}
	redraws := 0
	read := func(want bool) {
		t.Helper()
		result, ok := idx.trySearch(opts, req, ctx.Done(), func() { redraws++ })
		if ok != want || ok && len(result.Matches) != 1 {
			t.Fatal(ok, result)
		}
	}
	read(false)
	c.table = newWorkspaceFileTable(opts)
	if !c.table.apply(ctx, map[string]bool{".": true}) {
		t.Fatal("initial listing")
	}
	c.table.prepareSmall()
	read(true)
	c.tableMu.Lock()
	read(false)
	c.tableMu.Unlock()
	c.mu.Lock()
	read(false)
	c.mu.Unlock()
	idx.mu.Lock()
	read(false)
	idx.mu.Unlock()
	req.IncludeHidden = true
	read(false)
	req.IncludeHidden = false
	c.table.dirs["."].files = 100000
	read(false)
	c.table.dirs["."].files = 1
	if err := os.Remove(filepath.Join(root, "a.txt")); err != nil {
		t.Fatal(err)
	}
	read(true) // No disk access until the notification is applied.
	c.notify([]string{"a.txt"}, false)
	read(false)
	if !c.refresh(&idx.version) || redraws != 1 || idx.revision() != 1 {
		t.Fatal(redraws, idx.revision())
	}
	if res, ok := idx.trySearch(opts, req, ctx.Done(), nil); !ok || len(res.Matches) != 0 {
		t.Fatal(res, ok)
	}
	cancel()
	read(false)
}

func TestWorkspaceFileIndexSeedAndNewDescendant(t *testing.T) {
	root := t.TempDir()
	writeIndexedFixture(t, root, "foo/bar/readme.md", "")
	writeIndexedFixture(t, root, "empty/tree/nested.txt", "")
	table := newWorkspaceFileTable(workspaceFileOptions{root: root})
	// Set up the root as apply does before invoking the file enumerator.
	table.dirs = map[string]*indexedDirectory{".": {}}
	table.changed = true
	if !table.seedPath("foo/bar/readme.md", false) {
		t.Fatal("seed failed")
	}
	if table.dirs["."].files != 1 || len(table.search("readme", nil).Matches) != 1 {
		t.Fatal("missing seeded file")
	}
	if !table.apply(t.Context(), map[string]bool{"empty/tree/nested.txt": true}) || len(table.search("nested.txt", nil).Matches) != 1 {
		t.Fatal("first file in an unlisted directory not indexed")
	}
}

func writeIndexedFixture(t testing.TB, root, rel, value string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(value), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestWorkspaceFileIndexParity(t *testing.T) {
	root := t.TempDir()
	a := &desktop{stateDir: t.TempDir()}
	for p, body := range map[string]string{
		".git/config": "", ".git/info/exclude": "private.txt\n", ".gitignore": "*.log\n!keep.log\n.research/\n",
		"sub/.gitignore": "blocked.txt\n", "sub/.ignore": "!blocked.txt\n", "sub/blocked.txt": "",
		".research/hidden.txt": "", ".hidden.txt": "", ".hg/private.txt": "", "private.txt": "",
		"node_modules/p.txt": "", "extra/build/bad.txt": "", "a/deep/中文.txt": "", "a-b/Txt.txt": "",
		"sub/keep.log": "", "sub/bad.log": "", "a/empty/.hidden": "", "excluded/hello.txt": "",
	} {
		writeIndexedFixture(t, root, p, body)
	}
	for _, hidden := range []bool{true, false} {
		for _, ignore := range []bool{true, false} {
			req := sidebarfiles.WorkspaceSearchRequest{IncludeHidden: hidden, RespectGitignore: ignore, ExcludedPaths: []string{"build", "node_modules", "excluded/hello.txt"}}
			opts := a.workspaceFileOptions(root)
			opts.hidden, opts.ignore, opts.excludes = hidden, ignore, req.ExcludedPaths
			table := newWorkspaceFileTable(opts)
			if !table.apply(t.Context(), map[string]bool{".": true}) {
				t.Fatal("initial build failed")
			}
			for _, q := range []string{"txt", "a", "a/", ".log", "Sub/", "中文", "blo", "empty", "dee", "a/deep/中"} {
				req.Query = q
				want, fail := a.localWorkspaceSearch(root)("", req, nil)
				got := table.search(q, nil)
				if fail != nil || !slices.Equal(got.Matches, want.Matches) || got.Incomplete != want.Incomplete || got.Truncated != want.Truncated {
					t.Fatalf("query=%q hidden=%v ignore=%v got=%+v want=%+v failure=%v", q, hidden, ignore, got, want, fail)
				}
			}
		}
	}
}

func TestWorkspaceFileIndexIncremental(t *testing.T) {
	root := t.TempDir()
	for _, p := range []string{"old/a.txt", "old/deep/b.txt", "untouched/keep.txt", "empty/.hidden"} {
		writeIndexedFixture(t, root, p, "")
	}
	table := newWorkspaceFileTable(workspaceFileOptions{root: root, ignore: true, home: t.TempDir()})
	apply := func(paths ...string) {
		t.Helper()
		dirty := map[string]bool{}
		for _, p := range paths {
			dirty[p] = true
		}
		if !table.apply(t.Context(), dirty) {
			t.Fatal("apply failed")
		}
	}
	check := func(expected ...string) {
		t.Helper()
		if got, want := table.search("txt", nil).Matches, sidebarfiles.SearchMatchList("txt", expected); !slices.Equal(got, want) {
			t.Fatalf("got=%v want=%v", got, want)
		}
	}
	apply(".")
	check("old/a.txt", "old/deep/b.txt", "untouched/keep.txt")
	untouched := table.dirs["untouched"]
	block := &untouched.blocks[0]
	writeIndexedFixture(t, root, "old/.ignore", "a.txt\n")
	apply("old/.ignore")
	check("old/deep/b.txt", "untouched/keep.txt")
	if err := os.Rename(filepath.Join(root, "old"), filepath.Join(root, "new")); err != nil {
		t.Fatal(err)
	}
	apply("new", "old", "new/deep/b.txt")
	check("new/deep/b.txt", "untouched/keep.txt")
	writeIndexedFixture(t, root, "empty/one.txt", "")
	apply("empty/one.txt")
	check("new/deep/b.txt", "untouched/keep.txt", "empty/one.txt")
	if len(table.search("empty", nil).Matches) != 1 {
		t.Fatal("missing nonempty directory")
	}
	if err := os.Remove(filepath.Join(root, "empty", "one.txt")); err != nil {
		t.Fatal(err)
	}
	apply("empty/one.txt", "../outside", "/bad", "a/../bad", "bad:link", "bad\x00")
	if len(table.search("empty", nil).Matches) != 0 {
		t.Fatal("retained empty directory")
	}
	if table.dirs["untouched"] != untouched || &untouched.blocks[0] != block {
		t.Fatal("rebuilt unchanged directory")
	}
}

func TestWorkspaceFileIndexLimit(t *testing.T) {
	dir := &indexedDirectory{files: fileResultLimit + 1}
	for i := range dir.files {
		s := fmt.Sprintf("item-%03d", i)
		dir.rows = append(dir.rows, indexedFileRow{rel: s, folded: s})
	}
	table := &workspaceFileTable{dirs: map[string]*indexedDirectory{".": dir}}
	result := table.search("ITEM", nil)
	if !result.Truncated || len(result.Matches) != fileResultLimit || result.Matches[fileResultLimit-1].Path != "item-511" {
		t.Fatalf("result %#v", result)
	}
}

func TestWorkspaceFileIndexWatch(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows directory watch")
	}
	root := t.TempDir()
	a := &desktop{ctx: t.Context(), stateDir: t.TempDir()}
	defer a.fileIndex.close()
	writeIndexedFixture(t, root, "sub/a.txt", "a")
	find := a.indexedWorkspaceFilesSearch(root)
	req := sidebarfiles.WorkspaceSearchRequest{Query: "txt", RespectGitignore: true}
	read := func() []string {
		t.Helper()
		ans, fail := find("", req, nil)
		if fail != nil {
			t.Fatal(fail)
		}
		var got []string
		for _, m := range ans.Matches {
			got = append(got, m.Path)
		}
		return got
	}
	if got := read(); !slices.Equal(got, []string{"sub/a.txt"}) {
		t.Fatal(got)
	}
	owner := a.fileIndex.current
	version := a.fileIndex.revision()
	wait := func(paths ...string) {
		t.Helper()
		until := time.Now().Add(3 * time.Second)
		for time.Now().Before(until) {
			if a.fileIndex.revision() != version {
				got := read()
				if slices.Equal(got, paths) {
					version = a.fileIndex.revision()
					if a.fileIndex.current != owner {
						t.Fatal("watch replaced")
					}
					return
				}
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatalf("got=%v want=%v", read(), paths)
	}
	writeIndexedFixture(t, root, "sub/b.txt", "b")
	wait("sub/a.txt", "sub/b.txt")
	if err := os.Rename(filepath.Join(root, "sub", "b.txt"), filepath.Join(root, "c.txt")); err != nil {
		t.Fatal(err)
	}
	wait("c.txt", "sub/a.txt")
	if err := os.Rename(filepath.Join(root, "c.txt"), filepath.Join(root, "C.txt")); err != nil {
		t.Fatal(err)
	}
	wait("C.txt", "sub/a.txt")
	writeIndexedFixture(t, root, "sub/.ignore", "*.txt\n")
	wait("C.txt")
	writeIndexedFixture(t, root, "sub/.ignore", "*.tmp\n")
	wait("C.txt", "sub/a.txt")
	if err := os.Remove(filepath.Join(root, "C.txt")); err != nil {
		t.Fatal(err)
	}
	wait("sub/a.txt")
	req.ExcludedPaths = []string{"sub"}
	if got := read(); len(got) > 0 || owner.ctx.Err() == nil {
		t.Fatal("stale preferences", got)
	}
}

func BenchmarkWorkspaceFileIndex(b *testing.B) {
	if runtime.GOOS != "windows" {
		b.Skip("Windows directory watch")
	}
	root := b.TempDir()
	a := &desktop{ctx: b.Context(), stateDir: b.TempDir()}
	defer a.fileIndex.close()
	writeIndexedFixture(b, root, ".git/config", "")
	writeIndexedFixture(b, root, ".gitignore", "*.tmp\n")
	for i := range 500 {
		writeIndexedFixture(b, root, fmt.Sprintf("dir%02d/sample-%03d.go", i/25, i), "")
	}
	req := sidebarfiles.SearchRequestOf("sample-40", sidebarfiles.DefaultSearchPreferences())
	indexed := a.indexedWorkspaceFilesSearch(root)
	if res, fail := indexed("", req, nil); fail != nil || len(res.Matches) != 10 {
		b.Fatal(len(res.Matches), fail)
	}
	for _, tc := range []struct {
		name string
		find sidebarfiles.SearchWorkspace
	}{{"Walk", a.localWorkspaceSearch(root)}, {"Indexed", indexed}} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				req.Query = []string{"sample-40", "sample-41", "sample-42"}[i%3]
				if res, fail := tc.find("", req, nil); fail != nil || len(res.Matches) != 10 {
					b.Fatal(len(res.Matches), fail)
				}
			}
		})
	}
}
