package app

import (
	"os"
	"path/filepath"
	"testing"

	"dsh-mygo/internal/plugins/nativeplugin"
	"github.com/egoist/mygo/ui"
)

func TestMemoryPluginStartupAndToggle(t *testing.T) {
	root := t.TempDir()
	if memoryPluginEnabled(root) {
		t.Fatal("memory policy enabled without installation")
	}
	launch := func() *desktop {
		installBundledNativePlugins(root)
		a := nativePluginPageTestDesktop()
		a.stateDir = root
		a.memoryPlugin = memoryPluginEnabled(root)
		runtimes, failures, index, err := loadNativePluginsIn(root, a.nativePluginHostServices())
		if err != nil || len(failures) > 0 {
			t.Fatal(err, failures)
		}
		a.adoptNativePlugins(runtimes, failures, index, nil, 0)
		return a
	}
	for i, enabled := range []bool{true, false, true} {
		a := launch()
		if a.searchMemoryEnabled() != enabled || a.workspaceHostConfig(root, false).CompactYoungGeneration != enabled ||
			a.workspaceHostConfig(root, true).CompactYoungGeneration || a.isolateWorkspaces {
			t.Fatalf("incorrect launch state, expected %t", enabled)
		}
		func() {
			defer a.closeNativePlugins()
			v := nativePluginTestView(a, []int{960, 720, 890}[i], 650)
			v.SetLocale("zh-CN")
			v.Frame()
			const toggle = "启用 内存优化"
			const pending = "重启应用后生效"
			sw, ok := v.AccessByRole(ui.RoleSwitch, toggle)
			if !ok || sw.Disabled || sw.Checked != enabled || v.HasText(pending) {
				t.Fatalf("bad state %+v %v", sw, v.Texts())
			}
			if i == 2 {
				return
			}
			if i == 1 {
				if err := v.Click("查看 内存优化"); err != nil {
					t.Fatal(err)
				}
				v.Frame()
			}
			if err := v.Click(toggle); err != nil {
				t.Fatal(err)
			}
			v.Frame()
			sw, ok = v.AccessByRole(ui.RoleSwitch, toggle)
			if !ok || sw.Checked == enabled || !v.HasText(pending) || a.searchMemoryEnabled() != enabled || memoryPluginEnabled(root) == enabled {
				t.Fatalf("activation not staged for next launch %+v %v", sw, v.Texts())
			}
		}()
	}
}

func TestMemoryPluginBrokenPackageKeepsDefaults(t *testing.T) {
	root := t.TempDir()
	installBundledNativePlugins(root)
	dir := filepath.Join(nativePluginStateDir(root), memoryPluginDir)
	file := filepath.Join(dir, nativeplugin.IRFileName)
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []string{"{}", "not-json", `{"version":0,"plugin":{"name":"mygo.memory","entry":"logic.js","root":"r0"},"nodes":{"r0":{"kind":"element","tag":"div"}},"mygoStartup":{"host":"--expose-gc","fileResults":"visible-rows"}}`} {
		if err := os.WriteFile(file, []byte(invalid), 0600); err != nil {
			t.Fatal(err)
		}
		if memoryPluginEnabled(root) {
			t.Fatal("malformed startup contribution accepted")
		}
	}
	if err := os.WriteFile(file, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, nativeplugin.LogicFileName)); err != nil {
		t.Fatal(err)
	}
	if memoryPluginEnabled(root) {
		t.Fatal("incomplete installation enabled")
	}
}
