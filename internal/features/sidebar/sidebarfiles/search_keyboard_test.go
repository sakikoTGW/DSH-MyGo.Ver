package sidebarfiles

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

// FileNavigator.tsx:100-108 leaves modified arrows in the search field and
// transfers focus along the field and rows only for unmodified arrows.
func TestSearchFieldModifiedArrowsKeepInputFocus(t *testing.T) {
	for _, modifier := range []struct {
		name string
		mods ui.Modifiers
	}{
		{"Shift", ui.Shift},
		{"Ctrl", ui.Ctrl},
		{"Alt", ui.Alt},
		{"Meta", ui.Super},
	} {
		for _, arrow := range []struct {
			name string
			key  ui.Key
		}{
			{"Up", ui.KeyUp},
			{"Down", ui.KeyDown},
		} {
			t.Run(modifier.name+"/"+arrow.name, func(t *testing.T) {
				view := searchKeyboardFixture(t)
				view.Key(modifier.mods, arrow.key)
				view.Frame()
				if !view.Focused("搜索文件") {
					t.Fatalf("%s+%s moved focus out of the search input: %+v", modifier.name, arrow.name, view.AccessAll())
				}
				if view.Focused("README.md") {
					t.Fatalf("%s+%s incorrectly focused the file tree", modifier.name, arrow.name)
				}
				saveSearchKeyboardEvidence(t, view, modifier.name+"-"+arrow.name)
			})
		}
	}
}

func TestSearchFieldUnmodifiedArrowNavigation(t *testing.T) {
	view := searchKeyboardFixture(t)
	view.Key(0, ui.KeyUp)
	view.Frame()
	if !view.Focused("搜索文件") {
		t.Fatalf("Up from the first navigation stop left the search input: %+v", view.AccessAll())
	}
	saveSearchKeyboardEvidence(t, view, "plain-Up-in-input")

	view.Key(0, ui.KeyDown)
	view.Frame()
	if !view.Focused("README.md") {
		t.Fatalf("Down did not enter the first file row: %+v", view.AccessAll())
	}
	saveSearchKeyboardEvidence(t, view, "plain-Down-to-tree")

	view.Key(0, ui.KeyUp)
	view.Frame()
	if !view.Focused("搜索文件") {
		t.Fatalf("Up from the first row did not return to the search input: %+v", view.AccessAll())
	}
	saveSearchKeyboardEvidence(t, view, "plain-Up-to-input")
}

func searchKeyboardFixture(t *testing.T) *ui.Tester {
	t.Helper()
	deps := newTreeDeps()
	query := "needle"
	focusSearch, focusTree := true, false
	deps.FocusTree = func() { focusTree = true }
	deps.FocusSearch = func() { focusSearch = true }
	input := TreeInput{
		Root:     "/w",
		Entries:  []TreeEntry{{Path: "/w/README.md", Name: "README.md"}},
		Expanded: []string{"/w"},
	}
	treeView := NewTreeView()
	view := ui.NewTester(func(c *ui.Context) {
		input.FocusList = focusTree
		Navigator(c, deps.Deps, NavigatorInput{
			Page: true, Query: &query, SearchBarOpen: true, FocusSearch: focusSearch,
			Tree: &input, TreeView: treeView,
		})
		focusSearch, focusTree = false, false
	}, 420, 240)
	if !view.Focused("搜索文件") {
		t.Fatalf("fixture search input did not receive initial focus: %+v", view.AccessAll())
	}
	return view
}

func saveSearchKeyboardEvidence(t *testing.T, view *ui.Tester, name string) {
	t.Helper()
	directory := os.Getenv("DSH_FILES_SEARCH_KEYBOARD_EVIDENCE")
	if directory == "" {
		return
	}
	if err := os.MkdirAll(directory, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(directory, name+".png")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(file, view.Image()); err != nil {
		file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	t.Logf("headless screenshot: %s", path)
}
