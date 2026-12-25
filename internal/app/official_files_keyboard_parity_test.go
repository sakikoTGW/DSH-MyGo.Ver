package app

import (
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// The full native Files page must route Down into whichever tree is drawn.
// Checking the focused row and Enter catches both discarded result-tree requests
// and focus on the list container instead of an actionable file button.
func TestFilesSearchKeyboardEntersVisibleTreeAndReturnsToField(t *testing.T) {
	for _, query := range []string{"", "notes"} {
		t.Run(map[bool]string{true: "search-results", false: "workspace-tree"}[query != ""], func(t *testing.T) {
			a := rightbarFixture(t)
			captureArrow := false
			view := ui.NewTester(func(c *ui.Context) {
				c.SetKeyboardCapture(func(input ui.InputEvent) bool {
					return captureArrow && input.Kind == ui.InputKeyDown && (input.Key == ui.KeyUp || input.Key == ui.KeyDown)
				})
				ui.Column(c).Fill().Children(func() { a.rightbarPane(c) })
			}, 1400, 700)
			view.SetLocale("zh-CN")
			if err := view.Click("搜索文件"); err != nil {
				t.Fatal(err)
			}
			view.Frame()
			input, ok := view.AccessByRole(ui.RoleTextField, "搜索文件")
			if !ok {
				t.Fatalf("missing search input: %v", view.AccessAll())
			}
			view.ClickAt(input.Bounds.X+input.Bounds.W/2, input.Bounds.Y+input.Bounds.H/2)
			var files *sidebarFilesPane
			for _, pane := range a.sidebarFiles {
				files = pane
			}
			if files == nil {
				t.Fatal("navigator was not retained")
			}
			t.Cleanup(files.controller.Close)
			if query != "" {
				view.Type(query)
				deadline := time.Now().Add(3 * time.Second)
				for time.Now().Before(deadline) {
					view.Frame()
					search := files.controller.Snapshot().Search
					if search != nil && !search.Pending && search.Result != nil && search.Result.Count == 1 {
						break
					}
					time.Sleep(time.Millisecond)
				}
				search := files.controller.Snapshot().Search
				if search == nil || search.Pending || search.Result == nil || search.Result.Count != 1 {
					t.Fatalf("search did not settle: %+v", search)
				}
			}
			for _, modifier := range filesKeyboardModifiers() {
				for _, key := range []ui.Key{ui.KeyUp, ui.KeyDown} {
					view.Key(modifier.mods, key)
					if !view.Focused("搜索文件") {
						t.Fatalf("%s+%v stole search focus: %v", modifier.name, key, view.AccessAll())
					}
				}
			}
			captureArrow = true
			view.Key(0, ui.KeyDown)
			if !view.Focused("搜索文件") {
				t.Fatal("Files moved focus for an already consumed Down event")
			}
			captureArrow = false
			view.Compose("中", 1)
			for _, key := range []ui.Key{ui.KeyUp, ui.KeyDown} {
				view.Key(0, key)
				if !view.Focused("搜索文件") || files.query != query {
					t.Fatalf("IME arrow changed focus or committed text: query=%q access=%v", files.query, view.AccessAll())
				}
			}
			view.Compose("", 0)
			view.Key(0, ui.KeyDown)
			view.Frame()
			if !filesKeyboardRowFocused(view) {
				t.Fatalf("Down failed to focus visible file row; input=%t, access=%v", view.Focused("搜索文件"), view.AccessAll())
			}
			for _, modifier := range filesKeyboardModifiers() {
				for _, key := range []ui.Key{ui.KeyUp, ui.KeyDown} {
					view.Key(modifier.mods, key)
					if !filesKeyboardRowFocused(view) {
						t.Fatalf("%s+%v stole first-row focus: %v", modifier.name, key, view.AccessAll())
					}
				}
			}
			captureArrow = true
			view.Key(0, ui.KeyUp)
			if !filesKeyboardRowFocused(view) {
				t.Fatal("Files moved focus for an already consumed Up event")
			}
			captureArrow = false
			if output := os.Getenv("DSH_FILES_KEYBOARD_SCREENSHOT"); output != "" && query != "" {
				if err := os.MkdirAll(filepath.Dir(output), 0o755); err != nil {
					t.Fatal(err)
				}
				file, err := os.Create(output)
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
			}
			view.Key(0, ui.KeyUp)
			view.Frame()
			if !view.Focused("搜索文件") {
				t.Fatalf("Up on first result did not focus input: %v", view.AccessAll())
			}
			view.Key(0, ui.KeyDown)
			view.Frame()
			view.Key(0, ui.KeyEnter)
			view.Frame()
			if filepath.Clean(filepath.FromSlash(files.currentFile)) != filepath.Join(a.project.Path, "notes.md") {
				t.Fatalf("Enter did not activate focused file: %q", files.currentFile)
			}
		})
	}
}

func filesKeyboardModifiers() []struct {
	name string
	mods ui.Modifiers
} {
	return []struct {
		name string
		mods ui.Modifiers
	}{{"Shift", ui.Shift}, {"Ctrl", ui.Ctrl}, {"Alt", ui.Alt}, {"Meta", ui.Super}}
}

func filesKeyboardRowFocused(view *ui.Tester) bool {
	for _, row := range view.AccessAll() {
		// Highlighted name fragments get spaces in the native access tree.
		if row.Role == ui.RoleButton && strings.ReplaceAll(row.Name, " ", "") == "notes.md" && row.Focused {
			return true
		}
	}
	return false
}
