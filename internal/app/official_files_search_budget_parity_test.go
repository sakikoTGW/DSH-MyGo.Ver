package app

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dsh-mygo/internal/features/sidebar/sidebarfiles"
	"github.com/egoist/mygo/ui"
)

// The official search scan is independent of the directory-listing budget:
// workspace-files/src/index.ts:222-225 defaults to 100000 files and 512 results.
func TestFilesFallbackSearchBudgetsAndNativeResults(t *testing.T) {
	a := rightbarFixture(t)
	for i := 0; i < 20000; i++ {
		name := fmt.Sprintf("entry-%05d.txt", i)
		writeNativeWorkspaceFixture(t, a.project.Path, name, "")
	}
	const lateName = "zz-needle.txt"
	writeNativeWorkspaceFixture(t, a.project.Path, lateName, "late search result")
	listing := readNativeWorkspace(a.project.Path, ".", "")
	if listing.err != nil || !listing.truncated || len(listing.entries) != 5000 {
		t.Fatalf("directory listing did not retain its independent cap: entries=%d truncated=%t err=%v", len(listing.entries), listing.truncated, listing.err)
	}
	for _, entry := range listing.entries {
		if entry.name == lateName {
			t.Fatal("fixture's late file must be beyond the bounded directory listing")
		}
	}
	search := a.workspaceFilesSearch(a.project.Path) // nil Host exercises the shipped fallback path.
	t.Run("file after old scan cap", func(t *testing.T) {
		answer, failure := search(a.sessionID, sidebarfiles.WorkspaceSearchRequest{Query: "needle"}, nil)
		if failure != nil || len(answer.Matches) != 1 || answer.Matches[0].Path != lateName || answer.Incomplete || answer.Truncated {
			t.Fatalf("late file omitted or scan falsely incomplete: answer=%+v failure=%+v", answer, failure)
		}
	})
	t.Run("official result cap", func(t *testing.T) {
		answer, failure := search(a.sessionID, sidebarfiles.WorkspaceSearchRequest{Query: "entry-"}, nil)
		if failure != nil || len(answer.Matches) != 512 || !answer.Truncated || answer.Incomplete {
			t.Fatalf("result cap must be independent of scan completeness: count=%d truncated=%t incomplete=%t failure=%+v", len(answer.Matches), answer.Truncated, answer.Incomplete, failure)
		}
		if answer.Matches[0].Path != "entry-00000.txt" || answer.Matches[511].Path != "entry-00511.txt" {
			t.Fatalf("result cap changed sorted selection: first=%+v last=%+v", answer.Matches[0], answer.Matches[511])
		}
	})
	t.Run("exact result boundary", func(t *testing.T) {
		for i := 0; i < 512; i++ {
			writeNativeWorkspaceFixture(t, a.project.Path, fmt.Sprintf("boundary-%03d.txt", i), "")
		}
		for _, count := range []int{512, 513} {
			if count == 513 {
				writeNativeWorkspaceFixture(t, a.project.Path, "boundary-512.txt", "")
			}
			answer, failure := search(a.sessionID, sidebarfiles.WorkspaceSearchRequest{Query: "boundary-"}, nil)
			if failure != nil || len(answer.Matches) != 512 || answer.Truncated != (count > 512) || answer.Incomplete {
				t.Fatalf("%d matches: returned=%d truncated=%t incomplete=%t failure=%+v", count, len(answer.Matches), answer.Truncated, answer.Incomplete, failure)
			}
		}
	})
	if t.Failed() {
		return
	}
	view := renderRightbar(a)
	view.SetLocale("zh-CN")
	var files *sidebarFilesPane
	for _, candidate := range a.sidebarFiles {
		files = candidate
	}
	if files == nil {
		t.Fatal("Files page did not mount its controller")
	}
	t.Cleanup(files.controller.Close)
	if err := view.Click("搜索文件"); err != nil {
		t.Fatal(err)
	}
	field, ok := view.AccessByRole(ui.RoleTextField, "搜索文件")
	if !ok {
		t.Fatal("missing native search field")
	}
	view.ClickAt(field.Bounds.X+field.Bounds.W/2, field.Bounds.Y+field.Bounds.H/2)
	view.Type("needle")
	waitFilesBudgetSearch(t, view, files, 1)
	view.Key(0, ui.KeyDown)
	focused := false
	for _, row := range view.AccessAll() {
		focused = focused || row.Role == ui.RoleButton && row.Focused && strings.ReplaceAll(row.Name, " ", "") == lateName
	}
	if !focused {
		t.Fatalf("late search file is not actionable in native tree: %v", view.AccessAll())
	}
	saveFilesSearchBudgetImage(t, view, "late-file-beyond-directory-and-old-search-caps")
	view.Key(0, ui.KeyUp)
	view.Key(ui.Ctrl, ui.KeyA)
	view.Type("entry-")
	waitFilesBudgetSearch(t, view, files, 512)
	view.Scroll(field.Bounds.X+field.Bounds.W/2, field.Bounds.Y+150, 0, 100000)
	view.Frame()
	if !view.HasText("只显示前 512 个结果，请缩小搜索范围。") || view.HasText(sidebarfiles.Zh(sidebarfiles.KeySearchIncomplete)) {
		t.Fatalf("native search does not distinguish truncation from incomplete scan: %v", view.Texts())
	}
	saveFilesSearchBudgetImage(t, view, "result-cap-512-complete-scan")
}

func TestFilesFallbackSearchTruncationNoticeVisible(t *testing.T) {
	a := rightbarFixture(t)
	for i := 0; i < 513; i++ {
		writeNativeWorkspaceFixture(t, a.project.Path, fmt.Sprintf("results/match-%03d.txt", i), "")
	}
	view := renderRightbar(a)
	view.SetLocale("zh-CN")
	var files *sidebarFilesPane
	for _, candidate := range a.sidebarFiles {
		files = candidate
	}
	if files == nil {
		t.Fatal("Files page did not mount its controller")
	}
	t.Cleanup(files.controller.Close)
	if err := view.Click("搜索文件"); err != nil {
		t.Fatal(err)
	}
	field, ok := view.AccessByRole(ui.RoleTextField, "搜索文件")
	if !ok {
		t.Fatal("missing native search field")
	}
	view.ClickAt(field.Bounds.X+field.Bounds.W/2, field.Bounds.Y+field.Bounds.H/2)
	view.Type("match-")
	waitFilesBudgetSearch(t, view, files, 512)
	if err := view.Click("results"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	const note = "只显示前 512 个结果，请缩小搜索范围。"
	bounds, ok := view.Find(note)
	if !ok || bounds.Y < 0 || bounds.Y+bounds.H > 700 || bounds.W <= 0 {
		t.Fatalf("truncation notice is not visible: found=%t bounds=%+v", ok, bounds)
	}
	if view.HasText(sidebarfiles.Zh(sidebarfiles.KeySearchIncomplete)) {
		t.Fatal("complete scan is incorrectly shown as incomplete")
	}
	saveFilesSearchBudgetImage(t, view, "truncation-notice-visible-collapsed-results")
}

func waitFilesBudgetSearch(t *testing.T, view *ui.Tester, files *sidebarFilesPane, count int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		view.Frame()
		search := files.controller.Snapshot().Search
		if search != nil && !search.Pending && search.Result != nil && search.Result.Count == count {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("native search did not settle with %d matches: %+v", count, files.controller.Snapshot().Search)
}

func saveFilesSearchBudgetImage(t *testing.T, view *ui.Tester, name string) {
	t.Helper()
	directory := os.Getenv("DSH_FILES_SEARCH_BUDGET_EVIDENCE")
	if directory == "" {
		return
	}
	if err := os.MkdirAll(directory, 0o755); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(filepath.Join(directory, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := png.Encode(file, view.Image()); err != nil {
		t.Fatal(err)
	}
}
