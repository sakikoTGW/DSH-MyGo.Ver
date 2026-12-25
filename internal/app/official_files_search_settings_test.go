package app

import (
	"testing"

	"dsh-mygo/internal/features/sidebar/sidebarfiles"
	"github.com/egoist/mygo/ui"
)

// TestFilesSearchSettingsPanelRenders shows the panel with its rules and
// controls once opened.
func TestFilesSearchSettingsPanelRenders(t *testing.T) {
	a := &desktop{}
	files := &sidebarFilesPane{root: "/w", searchSettingsOpen: true}
	preferences := sidebarfiles.DefaultSearchPreferences()
	preferences.Rules = []sidebarfiles.ExclusionRule{{Path: "custom", Enabled: true}}
	a.setFilesSearchPrefs(files, preferences)
	view := ui.NewTester(func(c *ui.Context) {
		a.filesSearchSettingsOverlay(c, files)
	}, 560, 420)
	for _, want := range []string{"搜索设置", "排除规则", "忽略 .gitignore / .ignore 列出的文件", "恢复默认", "添加"} {
		if !view.HasText(want) {
			t.Fatalf("panel missing %q: %v", want, view.Texts())
		}
	}
}

// TestFilesSearchPrefsPersistByWorkspace proves a change is stored by workspace
// and read back by another occurrence of the same workspace.
func TestFilesSearchPrefsPersistByWorkspace(t *testing.T) {
	a := &desktop{}
	files := &sidebarFilesPane{root: "/w"}
	preferences := sidebarfiles.DefaultSearchPreferences()
	preferences.RespectGitignore = false
	a.setFilesSearchPrefs(files, preferences)

	if got := a.sidebarFilesPrefs(files); got.RespectGitignore {
		t.Fatal("the pane did not keep the new preferences")
	}
	other := &sidebarFilesPane{root: "/w"}
	if got := a.sidebarFilesPrefs(other); got.RespectGitignore {
		t.Fatal("a second occurrence of the workspace did not read the saved preferences")
	}
	foreign := &sidebarFilesPane{root: "/other"}
	if got := a.sidebarFilesPrefs(foreign); !got.RespectGitignore {
		t.Fatal("another workspace inherited the preferences")
	}
}

// TestFilesSearchPrefsKeepEnabledRules proves the rule list round-trips through
// the workspace store.
func TestFilesSearchPrefsKeepEnabledRules(t *testing.T) {
	a := &desktop{}
	files := &sidebarFilesPane{root: "/w"}
	preferences := sidebarfiles.DefaultSearchPreferences()
	preferences.Rules = sidebarfiles.SetRuleEnabled(preferences.Rules, preferences.Rules[0].Path, false)
	a.setFilesSearchPrefs(files, preferences)

	got := a.sidebarFilesPrefs(files)
	if got.Rules[0].Enabled {
		t.Fatal("the disabled rule came back enabled")
	}
}
