package app

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestNativeWorkspaceDirectoryListingLimit(t *testing.T) {
	for _, test := range []struct {
		name      string
		count     int
		limit     int
		wantCount int
		truncated bool
	}{
		{name: "empty", limit: 3},
		{name: "below limit", count: 2, limit: 3, wantCount: 2},
		{name: "exact limit", count: 3, limit: 3, wantCount: 3},
		{name: "above limit", count: 7, limit: 3, wantCount: 3, truncated: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			for i := 0; i < test.count; i++ {
				name := fmt.Sprintf("entry-%02d.txt", i)
				if err := os.WriteFile(filepath.Join(root, name), nil, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			contents := readNativeWorkspaceWithLimit(root, ".", "", test.limit)
			if contents.err != nil {
				t.Fatal(contents.err)
			}
			if len(contents.entries) != test.wantCount || contents.truncated != test.truncated {
				t.Fatalf("listing entries=%d truncated=%v; want entries=%d truncated=%v", len(contents.entries), contents.truncated, test.wantCount, test.truncated)
			}
			for i, entry := range contents.entries {
				if _, err := os.Stat(filepath.Join(root, entry.name)); err != nil {
					t.Fatalf("listed file %q: %v", entry.name, err)
				}
				if i > 0 && contents.entries[i-1].name >= entry.name {
					t.Fatalf("bounded listing is not sorted: %+v", contents.entries)
				}
			}
		})
	}
}

func TestNativeWorkspaceDirectoryLimitDoesNotTruncatePreview(t *testing.T) {
	root := t.TempDir()
	writeNativeWorkspaceFixture(t, root, "preview.txt", "complete preview text")
	contents := readNativeWorkspaceWithLimit(root, ".", "preview.txt", 1)
	if contents.err != nil || contents.truncated || contents.text != "complete preview text" {
		t.Fatalf("preview with a directory cap = %+v", contents)
	}
}
