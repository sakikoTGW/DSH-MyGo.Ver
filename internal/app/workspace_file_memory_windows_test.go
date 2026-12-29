package app

import (
	"fmt"
	"runtime"
	"slices"
	"testing"

	"dsh-mygo/internal/features/sidebar/sidebarfiles"
	"dsh-mygo/internal/platform/dirnames"
)

func TestWorkspaceFileIndexFoldedPrefixAndBlocks(t *testing.T) {
	// The Kelvin sign maps to a one-byte k. Using the byte offset of
	// the original path when searching its lowercase form would be wrong.
	for _, n := range []int{1, 2, 3, 4, 5, 9, 17, 33, 63, 64, 65, 129} {
		table := newWorkspaceFileTable(workspaceFileOptions{})
		table.dirs = map[string]*indexedDirectory{".": {}}
		paths := make([]string, n)
		for i := range paths {
			paths[i] = fmt.Sprintf("Src/MiXKed/文档/Read%03d.TXT", i)
			if !table.seedPath(paths[i], false) {
				t.Fatal("seed")
			}
		}
		table.prepareSmall()
		for _, q := range []string{"src", "mixed", "文档", "txt", "/", "/Read", "rC/miX", "SRC/", "xked/文档/README", "xked/文档/Re", "/文档/", "DOES_NOT_EXIST", fmt.Sprintf("d%03d.", n-1)} {
			got := table.search(q, nil)
			want := sidebarfiles.SearchMatchList(q, paths)
			if !slices.Equal(got.Matches, want) {
				t.Fatalf("n=%d q=%q: %d matches, want %d", n, q, len(got.Matches), len(want))
			}
		}
	}
}

// Isolate index storage from the device, directory enumeration and UI.
// Model both a source tree with small directories and a wide directory.
func BenchmarkWorkspaceFileTableMemory(b *testing.B) {
	for _, tc := range []struct {
		name        string
		dirs, files int
	}{
		{"Tree", 750, 10},
		{"Wide", 1, 7500},
	} {
		b.Run(tc.name, func(b *testing.B) {
			dirs := make([]dirnames.Entry, tc.dirs)
			names := make([]dirnames.Entry, tc.files)
			for i := range dirs {
				dirs[i] = dirnames.Entry{Name: fmt.Sprintf("Parser%04d", i), Dir: true}
			}
			for i := range names {
				names[i] = dirnames.Entry{Name: fmt.Sprintf("read_entry_%04d.go", i)}
			}
			buffer := make([]dirnames.Entry, max(tc.dirs, tc.files))
			workerRows := func(entries []dirnames.Entry) []dirnames.Entry {
				copy(buffer, entries)
				return buffer[:len(entries)]
			}
			build := func() *workspaceFileTable {
				t := newWorkspaceFileTable(workspaceFileOptions{})
				t.dirs = map[string]*indexedDirectory{".": {}}
				parent := t.dirs["."]
				var pending []*indexedDirectory
				for _, part := range []string{"src", "Packages", "TextProcessing", "formatting"} {
					if !t.mergeDirectory(b.Context(), directoryListing{parent, []dirnames.Entry{{Name: part, Dir: true}}, true}, &pending) {
						b.Fatal("parent")
					}
					parent = pending[0]
					pending = pending[:0]
				}
				if !t.mergeDirectory(b.Context(), directoryListing{parent, workerRows(dirs), true}, &pending) {
					b.Fatal("directories")
				}
				for _, d := range pending {
					if !t.mergeDirectory(b.Context(), directoryListing{d, workerRows(names), true}, &pending) {
						b.Fatal("entries")
					}
				}
				t.prepareSmall()
				if t.dirs["."].files != tc.dirs*tc.files {
					b.Fatal("missing files")
				}
				return t
			}
			b.Run("Build", func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					build()
				}
				b.StopTimer()
				clear(buffer)
				var before, after runtime.MemStats
				var keep [4]*workspaceFileTable
				runtime.GC()
				runtime.ReadMemStats(&before)
				for i := range keep {
					keep[i] = build()
				}
				runtime.GC()
				runtime.ReadMemStats(&after)
				b.ReportMetric((float64(after.HeapAlloc)-float64(before.HeapAlloc))/float64(len(keep)), "B/table")
				runtime.KeepAlive(keep)
			})
			t := build()
			for _, q := range []string{"entry_1059", "parser0731/read", ".go", "unknown"} {
				b.Run(q, func(b *testing.B) {
					b.ReportAllocs()
					for b.Loop() {
						t.search(q, nil)
					}
				})
			}
		})
	}
}
