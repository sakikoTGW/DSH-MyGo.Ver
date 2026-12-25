package app

import (
	"encoding/json"
	"os"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"dsh-mygo/internal/features/sidebar/sidebarfiles"
)

func TestFilesSearchPreferencesSurviveRestartAndSettingsSave(t *testing.T) {
	root := t.TempDir()
	a := &desktop{stateDir: t.TempDir()}
	files := &sidebarFilesPane{root: root}
	preferences := sidebarfiles.DefaultSearchPreferences()
	preferences.Rules = []sidebarfiles.ExclusionRule{{Path: "cache", Enabled: false}, {Path: "private", Enabled: true}}
	preferences.ShowHidden = true
	preferences.RespectGitignore = false
	a.setFilesSearchPrefs(files, preferences)
	if a.settings.error != "" {
		t.Fatal(a.settings.error)
	}

	// A normal appearance save must retain the plugin-owned workspace book.
	a.settings.theme = "light"
	a.saveClientPreferences()
	floating := &desktop{stateDir: a.stateDir, settings: a.settings, detachedRightbar: &rightbarNativeWindow{app: a}}
	floating.saveClientPreferences()
	restarted := &desktop{stateDir: a.stateDir}
	if got := restarted.sidebarFilesPrefs(files); !reflect.DeepEqual(got, preferences) {
		t.Fatalf("restart lost workspace preferences: got %+v want %+v", got, preferences)
	}
	if restarted.settings.theme != "light" {
		t.Fatal("appearance save was not read back")
	}
	foreign := &sidebarFilesPane{root: t.TempDir()}
	if got := restarted.sidebarFilesPrefs(foreign); !reflect.DeepEqual(got, sidebarfiles.DefaultSearchPreferences()) {
		t.Fatalf("unrelated workspace inherited preferences: %+v", got)
	}

	// Restoring defaults removes stored overrides, retaining future defaults.
	restarted.setFilesSearchPrefs(files, sidebarfiles.DefaultSearchPreferences())
	data, err := os.ReadFile(restarted.preferencesPath())
	if err != nil {
		t.Fatal(err)
	}
	var stored map[string]any
	if err := json.Unmarshal(data, &stored); err != nil {
		t.Fatal(err)
	}
	if _, exists := stored["sidebarFilesSearch"]; exists {
		t.Fatalf("default override not pruned: %s", data)
	}
}

func TestFilesSearchPreferencesUpdateRetainedAndFloatingOccurrences(t *testing.T) {
	a := rightbarFixture(t)
	a.stateDir = t.TempDir()
	first, _ := newSidebarFilesSweepPane(a.project.Path, a.sessionID, "first")
	second, _ := newSidebarFilesSweepPane(a.project.Path, "another-session", "second")
	foreign, _ := newSidebarFilesSweepPane(t.TempDir(), a.sessionID, "foreign")
	for _, pane := range []*sidebarFilesPane{first, second, foreign} {
		t.Cleanup(pane.controller.Close)
	}
	a.sidebarFiles = map[string]*sidebarFilesPane{"first": first, "second": second, "foreign": foreign}
	// Read first to expose the old retained-pane cache bug.
	_ = a.sidebarFilesPrefs(second)
	second.query = "guide"
	second.state.Queried(second.paneID, second.query)
	var redraws atomic.Int32
	second.redraw.Store(func() { redraws.Add(1) })
	floating := &desktop{detachedRightbar: &rightbarNativeWindow{app: a}}
	preferences := sidebarfiles.DefaultSearchPreferences()
	preferences.ShowHidden = true
	preferences.RespectGitignore = false
	preferences.Rules = nil
	floating.setFilesSearchPrefs(first, preferences)
	if got := a.sidebarFilesPrefs(second); !got.ShowHidden || got.RespectGitignore || len(got.Rules) != 0 {
		t.Fatalf("retained same-root pane did not observe floating-window update: %+v", got)
	}
	if !first.controller.ShowHidden || !second.controller.ShowHidden || foreign.controller.ShowHidden || redraws.Load() == 0 {
		t.Fatalf("retained controllers were not selectively refreshed: first=%t second=%t foreign=%t redraws=%d", first.controller.ShowHidden, second.controller.ShowHidden, foreign.controller.ShowHidden, redraws.Load())
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		search := second.controller.Snapshot().Search
		if search != nil && !search.Pending && search.Result != nil {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("retained live query was not rerun: %+v", second.controller.Snapshot().Search)
}
