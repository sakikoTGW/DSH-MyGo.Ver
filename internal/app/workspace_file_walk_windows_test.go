package app

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestWorkspaceFileIndexNativeHiddenAndAncestor(t *testing.T) {
	repo := t.TempDir()
	writeIndexedFixture(t, repo, ".git/config", "")
	writeIndexedFixture(t, repo, ".gitignore", "/dir/child/*.log\n*.secret\n")
	root := filepath.Join(repo, "dir")
	writeIndexedFixture(t, root, "child/blocked.log", "")
	writeIndexedFixture(t, root, "child/a.secret", "")
	writeIndexedFixture(t, root, "child/.ignore", "!a.secret\n")
	writeIndexedFixture(t, root, "other/visible.log", "")
	hide := func(name string) {
		t.Helper()
		writeIndexedFixture(t, root, name, "")
		p, err := syscall.UTF16PtrFromString(filepath.Join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		if err = syscall.SetFileAttributes(p, syscall.FILE_ATTRIBUTE_HIDDEN); err != nil {
			t.Fatal(err)
		}
	}
	hide("child/hidden.txt")
	check := func(table *workspaceFileTable, query string, n int) {
		t.Helper()
		if got := table.search(query, nil); len(got.Matches) != n || got.Incomplete {
			t.Fatalf("query=%s %+v", query, got)
		}
	}
	for _, include := range []bool{false, true} {
		table := newWorkspaceFileTable(workspaceFileOptions{root: root, ignore: true, home: t.TempDir(), hidden: include})
		if !table.apply(t.Context(), map[string]bool{".": true}) {
			t.Fatal("initial listing")
		}
		check(table, "blocked.log", 0)
		check(table, "visible.log", 1)
		check(table, "a.secret", 1)
		want := 0
		if include {
			want = 1
		}
		check(table, "hidden.txt", want)
		if !include {
			hide("new.txt")
			hide("sub/new2.txt")
			if !table.apply(t.Context(), map[string]bool{"new.txt": true, "sub": true}) {
				t.Fatal("incremental listing")
			}
			check(table, "new", 0)
			if _, err := os.Stat(filepath.Join(root, "new.txt")); err != nil {
				t.Fatal(err)
			}
		} else {
			check(table, "new.txt", 1)
			check(table, "new2.txt", 1)
		}
	}
}
