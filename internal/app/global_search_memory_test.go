//go:build !dsh_reference

package app

import (
	"bytes"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// Use a settled page and no Host. The fixture exercises the real result
// assembly, virtual list and file preview entirely inside the test process.
func memorySearchFixture(root string, paths []string, tab searchCategory, enabled bool) *desktop {
	a := sidebarSearchFixture()
	a.memoryPlugin = enabled
	a.project.Path, a.project.Name = root, "Needle 项目"
	a.projects = append(a.projects[:0], a.project)
	a.openGlobalSearch()
	s := &a.globalSearch
	s.tab, s.query = tab, "needle"
	s.files = &searchFilePage{root: root, query: s.query, paths: paths, cancel: func() {}}
	return a
}

func TestGlobalSearchMemoryPluginPageOrder(t *testing.T) {
	root := t.TempDir()
	paths := []string{"needle.txt", "source/needle.go", "目录/needle.go"}
	for _, tab := range []searchCategory{searchFiles, searchAll} {
		a := memorySearchFixture(root, paths, tab, false)
		var rows searchRows
		v := ui.NewTester(func(c *ui.Context) { rows, _, _ = a.searchEntries(c) }, 820, 540)
		v.Frame()
		want := rows
		if len(a.globalSearch.files.entries) != len(paths) {
			t.Fatal("missing original page cache")
		}
		a.memoryPlugin = true
		v.Frame()
		if rows.len() != want.len() || len(rows.paths) != len(paths) || a.globalSearch.files.entries != nil {
			t.Fatal("lazy page lost results or kept the materialized page")
		}
		if tab == searchAll && (rows.start == 0 || rows.start == len(rows.fixed)) {
			t.Fatal("expected file results between matching chats and workspaces")
		}
		for i := range want.len() {
			got, old := rows.at(i), want.at(i)
			if got.key != old.key || got.title != old.title || got.hint != old.hint || got.group != old.group ||
				!rows.matches(i, old.key) || rows.startsGroup(i, got.group) != want.startsGroup(i, old.group) ||
				rows.action(a, i) == nil {
				t.Fatalf("different item %d with plugin enabled: %+v, want %+v", i, got, old)
			}
		}
		// A deferred action must stay bound to its original workspace.
		run := rows.action(a, rows.start)
		a.project.Path = t.TempDir()
		run()
		if a.previewOpen || a.notice != "" {
			t.Fatal("stale action crossed workspaces")
		}
	}
}

func TestGlobalSearchMemoryPluginNavigation(t *testing.T) {
	root := t.TempDir()
	paths := make([]string, 512)
	for i := range paths {
		paths[i] = fmt.Sprintf("src/needle-%03d.go", i)
	}
	for _, i := range []int{1, len(paths) - 1} {
		writeIndexedFixture(t, root, paths[i], paths[i])
	}
	for _, click := range []bool{true, false} {
		a := memorySearchFixture(root, paths, searchFiles, true)
		v := ui.NewTester(a.globalSearchView, 580, 400)
		v.Frame()
		want := paths[1]
		if click {
			if err := v.Click(filepath.Base(want)); err != nil {
				t.Fatal(err)
			}
		} else {
			want = paths[len(paths)-1]
			v.Key(0, ui.KeyUp)
			v.Frame()
			if a.globalSearch.selected != "file/"+want || !v.HasText(filepath.Base(want)) {
				t.Fatal("wrap-around did not bring the last item into the viewport")
			}
			v.Key(0, ui.KeyEnter)
		}
		v.Frame()
		if a.globalSearch.open || !a.previewOpen || a.previewText != want {
			t.Fatalf("click=%v: preview %q, expected %q", click, a.previewText, want)
		}
	}
}

func TestGlobalSearchMemoryPluginSelectionFollowsFile(t *testing.T) {
	a := memorySearchFixture(t.TempDir(), []string{"a/needle.go", "b/needle.go"}, searchAll, true)
	s := &a.globalSearch
	s.selected = "file/b/needle.go"
	v := ui.NewTester(a.globalSearchView, 820, 540)
	v.Frame()
	before := s.index
	// The chat group above the two identically named files disappears.
	a.sessions = nil
	v.Frame()
	if s.index >= before || s.selected != "file/b/needle.go" {
		t.Fatalf("selection did not follow the file: %d to %d, %q", before, s.index, s.selected)
	}
}

func TestGlobalSearchMemoryPluginPixels(t *testing.T) {
	root := t.TempDir()
	paths := []string{"needle.go", "src/needle_中文.go", "other/" + strings.Repeat("needle-长标题", 20) + ".md"}
	for _, dark := range []bool{false, true} {
		for _, scale := range []float32{1, 1.25, 1.5, 2} {
			a := memorySearchFixture(root, paths, searchFiles, false)
			v := ui.NewTester(func(c *ui.Context) {
				if dark {
					c.SetTheme(ui.DarkTheme())
				} else {
					c.SetTheme(ui.LightTheme())
				}
				c.Root().Background(c.Theme().Surface)
				a.globalSearchView(c)
			}, 550, 370)
			v.SetLocale("zh-CN")
			v.SetScale(scale)
			v.Frame()
			if b, ok := v.Find(filepath.Base(paths[2])); !ok || b.W > 550 {
				t.Fatalf("long title is absent or overflows at %g", scale)
			}
			before := bytes.Clone(v.Image().Pix)
			a.memoryPlugin = true
			v.Frame()
			if !bytes.Equal(before, v.Image().Pix) {
				t.Fatalf("changed pixels: dark=%v scale=%g", dark, scale)
			}
			runtime.KeepAlive(v)
		}
	}
}
