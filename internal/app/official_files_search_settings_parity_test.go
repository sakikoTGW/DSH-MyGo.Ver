package app

import (
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"dsh-mygo/internal/features/sidebar/sidebarfiles"
	"github.com/egoist/mygo/ui"
)

func filesSettingsParityFixture(t *testing.T) (*desktop, *sidebarFilesPane, *ui.Tester) {
	t.Helper()
	a := &desktop{stateDir: t.TempDir()}
	files := &sidebarFilesPane{root: t.TempDir(), searchSettingsOpen: true}
	preferences := sidebarfiles.DefaultSearchPreferences()
	preferences.Rules = []sidebarfiles.ExclusionRule{{Path: "custom", Enabled: true}, {Path: "keep", Enabled: true}}
	a.setFilesSearchPrefs(files, preferences)
	view := ui.NewTester(func(c *ui.Context) { a.filesSearchSettingsOverlay(c, files) }, 700, 700)
	view.SetLocale("zh-CN")
	return a, files, view
}

func TestFilesSearchSettingsDraftCommitsOnCloseAndPreservesOptions(t *testing.T) {
	a, files, view := filesSettingsParityFixture(t)
	original := a.sidebarFilesPrefs(files)
	if err := view.Click("custom"); err != nil {
		t.Fatal(err)
	}
	if got := a.sidebarFilesPrefs(files); !reflect.DeepEqual(got, original) {
		t.Fatalf("rule draft was published before close: %+v", got)
	}
	if err := view.Click("忽略文件"); err != nil {
		t.Fatal(err)
	}
	got := a.sidebarFilesPrefs(files)
	if got.RespectGitignore || !reflect.DeepEqual(got.Rules, original.Rules) {
		t.Fatalf("immediate ignore choice committed pending rule draft: %+v", got)
	}
	// Another occurrence can change hidden entries while this draft is open.
	other := &sidebarFilesPane{root: files.root}
	got.ShowHidden = true
	a.setFilesSearchPrefs(other, got)
	view.Frame()
	if err := view.Click("恢复默认"); err != nil {
		t.Fatal(err)
	}
	if got := a.sidebarFilesPrefs(files); !got.ShowHidden || got.RespectGitignore || !reflect.DeepEqual(got.Rules, original.Rules) {
		t.Fatalf("restore published rules or reset immediate choices: %+v", got)
	}
	saveFilesSettingsParityImage(t, view, "restore-draft-options-preserved")
	view.Key(0, ui.KeyEscape)
	if files.searchSettingsOpen {
		t.Fatal("Escape did not close settings")
	}
	got = a.sidebarFilesPrefs(files)
	if !sidebarfiles.IsDefaultRules(got.Rules) || !got.ShowHidden || got.RespectGitignore {
		t.Fatalf("close did not commit only rules: %+v", got)
	}
	restarted := &desktop{stateDir: a.stateDir}
	if restored := restarted.sidebarFilesPrefs(files); !reflect.DeepEqual(restored, got) {
		t.Fatalf("closed rules were not persisted: %+v", restored)
	}
}

func TestFilesSearchSettingsEnterValidationAndIME(t *testing.T) {
	a, files, view := filesSettingsParityFixture(t)
	if !view.Focused("添加排除规则") {
		t.Fatal("add-rule input did not receive opening focus")
	}
	original := a.sidebarFilesPrefs(files)
	view.Compose("中", 1)
	view.Key(0, ui.KeyEnter)
	if files.searchRuleDraft != "" || !reflect.DeepEqual(a.sidebarFilesPrefs(files), original) {
		t.Fatal("composing Enter added or committed a rule")
	}
	view.Compose("", 0)
	view.Type("cache")
	view.Key(0, ui.KeyEnter)
	if files.searchRuleDraft != "" || !view.HasText("cache") || !reflect.DeepEqual(a.sidebarFilesPrefs(files), original) {
		t.Fatalf("Enter failed to add only to the draft: input=%q texts=%v", files.searchRuleDraft, view.Texts())
	}
	view.Type("/outside")
	view.Key(0, ui.KeyEnter)
	message := sidebarfiles.Zh(sidebarfiles.KeySettingsInvalidAbsolute)
	if !view.HasText(message) {
		t.Fatalf("missing localized error: %v", view.Texts())
	}
	field, ok := view.AccessByRole(ui.RoleTextField, "添加排除规则")
	if !ok || !field.Invalid {
		t.Fatalf("invalid input has no accessible error state: %+v", field)
	}
	if _, ok := view.AccessByRole(ui.RoleAlert, message); !ok {
		t.Fatal("error is not exposed as an alert")
	}
	saveFilesSettingsParityImage(t, view, "invalid-rule-localized")
	view.Type("x")
	if view.HasText(message) {
		t.Fatal("editing did not clear the old error")
	}
	field, _ = view.AccessByRole(ui.RoleTextField, "添加排除规则")
	if field.Invalid {
		t.Fatal("editing did not clear accessible invalid state")
	}
	saveFilesSettingsParityImage(t, view, "invalid-cleared-on-edit")
	view.Key(ui.Ctrl, ui.KeyA)
	view.Type("cache")
	view.Key(0, ui.KeyEnter)
	view.ClickAt(5, 5)
	got := a.sidebarFilesPrefs(files)
	if files.searchSettingsOpen || len(got.Rules) != 3 || got.Rules[0].Path != "cache" {
		t.Fatalf("backdrop close lost Enter draft or duplicated rule: %+v", got)
	}
}

func TestFilesSearchSettingsEmptyRulesAndReopen(t *testing.T) {
	a, files, view := filesSettingsParityFixture(t)
	for i := 0; i < 2; i++ {
		if err := view.Click("删除规则"); err != nil {
			t.Fatal(err)
		}
	}
	view.Frame()
	if view.HasText("custom") || view.HasText("keep") {
		t.Fatal("empty draft was reinitialized")
	}
	view.Key(0, ui.KeyEscape)
	if got := a.sidebarFilesPrefs(files); len(got.Rules) != 0 {
		t.Fatalf("empty draft not saved: %+v", got)
	}
	files.searchSettingsOpen = true
	view.Frame()
	if !view.Focused("添加排除规则") || view.HasText("custom") {
		t.Fatal("reopen did not initialize from saved empty rules")
	}
	saveFilesSettingsParityImage(t, view, "reopened-empty-rules")
}

func TestFilesSearchSettingsErrorUsesCurrentLocale(t *testing.T) {
	_, _, view := filesSettingsParityFixture(t)
	view.SetLocale("en-US")
	field, ok := view.AccessByRole(ui.RoleTextField, officialTextForLanguage("en-US", "", "添加排除规则"))
	if !ok {
		t.Fatal("missing localized rule input")
	}
	view.ClickAt(field.Bounds.X+field.Bounds.W/2, field.Bounds.Y+field.Bounds.H/2)
	view.Type("../outside")
	view.Key(0, ui.KeyEnter)
	message := "The path cannot contain . or .. segments."
	if !view.HasText(message) {
		t.Fatalf("error did not use current locale: want=%q texts=%v", message, view.Texts())
	}
	saveFilesSettingsParityImage(t, view, "invalid-rule-english")
}

func saveFilesSettingsParityImage(t *testing.T, view *ui.Tester, name string) {
	t.Helper()
	directory := os.Getenv("DSH_FILES_SETTINGS_EVIDENCE")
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
