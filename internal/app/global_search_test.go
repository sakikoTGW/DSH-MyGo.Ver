//go:build !dsh_reference

package app

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestGlobalSearchEntry(t *testing.T) {
	a := nativeViewFixture()
	a.loadClientPreferences()
	enabled := true
	a.settings.codeView = &enabled
	data := sidebarSearchFixture()
	a.project, a.projects, a.sessions, a.workspaceSessions = data.project, data.projects, data.sessions, data.workspaceSessions
	a.archivedSessions = data.archivedSessions
	v := ui.NewTester(a.view, 1200, 800)
	v.SetLocale("zh-CN")
	v.Frame()
	if err := v.Click("全局搜索"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if !a.globalSearch.open || !v.Focused("搜索内容") {
		t.Fatalf("open=%v focused=%v texts=%v", a.globalSearch.open, v.Focused("搜索内容"), v.Texts())
	}
	if dir := os.Getenv("MYGO_SEARCH_PREVIEW"); dir != "" {
		f, err := os.Create(filepath.Join(dir, "global-search.png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, v.Image()); err != nil {
			t.Fatal(err)
		}
	}
	v.Key(0, ui.KeyEscape)
	v.Frame()
	if a.globalSearch.open {
		t.Fatal("escape failed")
	}
	v.KeyAt(ui.Cmd|ui.Shift, ui.KeyF)
	v.Frame()
	if !a.globalSearch.open || !v.Focused("搜索内容") {
		t.Fatal("shortcut")
	}
	if err := v.Click("操作"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	v.Type("显示轨迹")
	v.Frame()
	if !v.HasText("显示轨迹") || a.globalSearch.query != "显示轨迹" {
		t.Fatal("not filtering", a.globalSearch.query, v.Texts())
	}
	v.Key(0, ui.KeyEnter)
	v.Frame()
	if a.globalSearch.open || a.activeTab != "trajectory" {
		t.Fatal("command", a.globalSearch.open, a.activeTab)
	}
}

func TestGlobalSearchData(t *testing.T) {
	a := sidebarSearchFixture()
	a.openGlobalSearch()
	s := &a.globalSearch
	s.history = a.nativeWorkspace.sidebar.search
	s.tab = searchBody
	s.query = "needle"
	v := ui.NewTester(a.globalSearchView, 850, 625)
	v.SetLocale("zh-CN")
	v.Frame()
	if !v.HasText("needle in another workspace") || v.HasText("Needle archived") || v.HasText("Needle child") {
		t.Fatal("history", v.Texts())
	}
	if err := v.Click("聊天"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if s.query != "needle" || a.workspaceQuery != "needle" {
		t.Fatal("query lost")
	}
	root := t.TempDir()
	a.project.Path = root
	file := filepath.Join(root, "sample_file.go")
	if err := os.WriteFile(file, []byte("package fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	a.rememberSearchFile(file)
	a.rememberSearchFile(filepath.Join(root, "..", "outside.go"))
	a.rememberSearchFile(file)
	if len(s.recent[root]) != 1 {
		t.Fatal(s.recent)
	}
	s.tab = searchFiles
	s.query = ""
	v.Frame()
	if !v.HasText("sample_file.go") {
		t.Fatal(v.Texts())
	}
	s.query = "sample"
	v.Frame()
	if !v.HasText("sample_file.go") || s.files == nil || len(s.files.paths) != 1 {
		t.Fatal("missing file", v.Texts(), s.files)
	}
	s.close()
	if s.files != nil || s.history.projects != nil {
		t.Fatal("retained search")
	}
}
