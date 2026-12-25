package sidebarfiles

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestTreeDirectoryExpandsWithRightKey proves a focused closed directory opens
// from the keyboard (sidebar-files README:88).
func TestTreeDirectoryExpandsWithRightKey(t *testing.T) {
	deps := newTreeDeps()
	var toggles []string
	deps.Toggle = func(entry TreeEntry, expand bool) {
		state := "close"
		if expand {
			state = "open"
		}
		toggles = append(toggles, entry.Path+":"+state)
	}
	input := TreeInput{
		Root:     "/w",
		Entries:  []TreeEntry{{Path: "/w/src", Name: "src", Meta: DirectoryKind()}},
		Expanded: []string{"/w"},
	}
	view := renderTree(t, deps, input, 320, 240)
	if err := view.Click("src"); err != nil {
		t.Fatalf("focusing the directory: %v", err)
	}
	view.Frame()
	// The click itself toggles the directory; the keyboard press is what this
	// test asserts, so start its record clean.
	toggles = nil
	view.Key(0, ui.KeyRight)
	view.Frame()
	if len(toggles) != 1 || toggles[0] != "/w/src:open" {
		t.Fatalf("toggles = %v, want the directory opened once", toggles)
	}
}

// TestTreeDirectoryCollapsesWithLeftKey proves a focused open directory closes
// from the keyboard.
func TestTreeDirectoryCollapsesWithLeftKey(t *testing.T) {
	deps := newTreeDeps()
	var toggles []string
	deps.Toggle = func(entry TreeEntry, expand bool) {
		state := "close"
		if expand {
			state = "open"
		}
		toggles = append(toggles, entry.Path+":"+state)
	}
	input := TreeInput{
		Root:     "/w",
		Entries:  []TreeEntry{{Path: "/w/src", Name: "src", Meta: DirectoryKind()}},
		Expanded: []string{"/w", "/w/src"},
	}
	view := renderTree(t, deps, input, 320, 240)
	if err := view.Click("src"); err != nil {
		t.Fatalf("focusing the directory: %v", err)
	}
	view.Frame()
	toggles = nil
	view.Key(0, ui.KeyLeft)
	view.Frame()
	if len(toggles) != 1 || toggles[0] != "/w/src:close" {
		t.Fatalf("toggles = %v, want the directory closed once", toggles)
	}
}
