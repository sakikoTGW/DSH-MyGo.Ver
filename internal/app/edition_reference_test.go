//go:build dsh_reference

package app

import (
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestCrychicDesktop(t *testing.T) {
	t.Setenv("DSH_MYGO_APP_NAME", "")
	dir, err := defaultDataDirForExecutable(filepath.Join(t.TempDir(), "DSH-CRYCHIC.exe"))
	if err != nil || filepath.Base(dir) != "DSH-CRYCHIC" || appName() != "DSH-CRYCHIC" {
		t.Fatal(appName(), dir, err)
	}
	a := nativeViewFixture()
	a.stateDir = t.TempDir()
	v := ui.NewTester(a.view, 1200, 800)
	v.SetLocale("zh-CN")
	v.Frame()
	if _, ok := v.Find("全局搜索"); ok || v.HasText("Pocket") || a.shelf != nil || a.shelfEnabled() {
		t.Fatal("unexpected MyGo controls", v.Texts())
	}
	for _, command := range officialShortcutDefinitions("windows") {
		if command.ID == "mygo.search" || command.ID == "mygo.shelf" {
			t.Fatal(command.ID)
		}
	}
}
