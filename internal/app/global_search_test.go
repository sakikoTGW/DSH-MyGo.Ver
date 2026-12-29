//go:build !dsh_reference

package app

import (
	"context"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"dsh-mygo/internal/plugins/shared/slots"
	mygoui "dsh-mygo/packages/mygo-ui"
	"github.com/egoist/mygo/ui"
)

func TestGlobalSearchActionsKeepLiveShortcuts(t *testing.T) {
	a := sidebarSearchFixture()
	a.stateDir = t.TempDir()
	state := a.shortcutState()
	lookup := func(id string) string {
		t.Helper()
		for _, action := range slots.ShortcutActions(a) {
			if action.ID == id {
				return action.Shortcut
			}
		}
		t.Fatalf("missing action %s", id)
		return ""
	}
	original := lookup(mygoui.CommandOpenSettings)
	if original == "" {
		t.Fatal("no default settings binding")
	}
	if saved := a.editShortcut("set", "settings.open", nil, state.revision); saved.Status != "saved" {
		t.Fatal(saved)
	}
	if lookup(mygoui.CommandOpenSettings) != "" {
		t.Fatal("search showed an obsolete shortcut after unbinding")
	}
	if saved := a.editShortcut("reset", "settings.open", nil, state.revision); saved.Status != "saved" {
		t.Fatal(saved)
	}
	if lookup(mygoui.CommandOpenSettings) != original {
		t.Fatal("search did not follow the reset")
	}
	for _, cmd := range slots.ShortcutActions(a) {
		if cmd.ID == mygoui.CommandSelectSession+":title-match" || cmd.ID == mygoui.CommandSelectWorkspace+":project-b" {
			t.Fatal("navigation target enumerated twice")
		}
	}
}

func TestGlobalSearchCloseButton(t *testing.T) {
	for _, tc := range []struct {
		theme string
		w, h  int
	}{{"light", 1266, 812}, {"dark", 560, 440}} {
		t.Run(tc.theme, func(t *testing.T) {
			a := nativeViewFixture()
			a.loadClientPreferences()
			a.settings.theme = tc.theme
			a.openGlobalSearch()
			s := &a.globalSearch
			s.tab = searchFiles
			v := ui.NewTester(a.view, tc.w, tc.h)
			v.SetLocale("zh-CN")
			v.Frame()
			v.Frame()
			readingShot(t, v, "search-files-"+tc.theme)
			closeButton := func() ui.Rect {
				t.Helper()
				b, ok := v.AccessByRole(ui.RoleButton, "关闭搜索")
				if !ok || b.Offscreen || b.Disabled || b.Bounds.W < 36 || b.Bounds.H < 32 || !v.HasText("Esc") {
					t.Fatalf("missing Esc button: %+v, %v", b, v.Texts())
				}
				return b.Bounds
			}
			b := closeButton()
			v.ClickAt(b.X+b.W/2, b.Y+b.H/2)
			v.Frame()
			if s.open {
				t.Fatal("clicking Esc did not close the empty search")
			}
			a.openGlobalSearch()
			s.tab = searchActions
			v.Frame()
			v.Type("设置")
			v.Frame()
			readingShot(t, v, "search-results-"+tc.theme)
			if got := closeButton(); got != b {
				t.Fatalf("Esc moved after typing: %+v -> %+v", b, got)
			}
			if err := v.Click("清除关键词"); err != nil || !s.open || s.query != "" || !v.Focused("搜索内容") {
				t.Fatal("clear should only reset the query", err, v.Texts())
			}
			v.Type("设置")
			if s.query == "" {
				t.Fatal("no query before dismissal")
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			s.tab = searchFiles
			s.files = &searchFilePage{root: a.project.Path, session: a.sessionID, query: s.query, loading: true, cancel: cancel}
			v.Frame()
			if ctx.Err() != nil || !v.HasText("正在搜索…") {
				t.Fatal("expected a pending file search")
			}
			v.ClickAt(b.X+4, b.Y+b.H/2)
			v.Frame()
			if s.open || s.query != "" || s.files != nil || ctx.Err() == nil {
				t.Fatal("closing a nonempty search did not release its state")
			}
		})
	}
}

func TestGlobalSearchFrostedSurface(t *testing.T) {
	// A sharp black/white boundary behind the palette must be diffused.
	// Reduced transparency and high contrast must hide it completely.
	for _, prefs := range []ui.Preferences{{}, {ReduceTransparency: true}, {HighContrast: true}} {
		v := ui.NewTester(func(c *ui.Context) {
			c.SetTheme(ui.LightTheme())
			c.Root().Background(ui.Hex("#ffffff"))
			ui.Box(c).Size(200, 300).Background(ui.Hex("#000000"))
			open := true
			ui.DialogBase(c, &open, func(back, panel ui.Element) {
				panel.Size(300, 200)
				searchPanelSurface(c, back, panel)
			})
		}, 400, 300)
		v.SetPreferences(prefs)
		v.Frame()
		img := v.Image()
		level := func(x int) int { return int(img.RGBAAt(x, 150).R) }
		if prefs.HighContrast || prefs.ReduceTransparency {
			if level(120) != level(280) {
				t.Fatal("accessible surface leaked the backdrop")
			}
		} else if level(280)-level(120) < 40 || level(201)-level(199) > 18 {
			t.Fatalf("expected a translucent, blurred panel: %d %d %d %d", level(120), level(199), level(201), level(280))
		}
	}
}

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
