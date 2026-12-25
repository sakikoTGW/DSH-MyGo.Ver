package app

import (
	"strings"
	"testing"
)

// An empty native installation contributes neither a heading nor DSH packages.
func TestMygoSectionListsOnlyLoadedNativePlugins(t *testing.T) {
	a := nativePluginPageTestDesktop()
	a.nativePlugins.Started = true
	a.nativePlugins.Loaded = true
	a.nativePlugins.Dir = "C:/state/native-plugins"
	page := nativePluginTestView(a, 960, 640)
	page.Frame()
	if page.HasText("MyGo 插件") || page.HasText("已安装插件") || page.HasText("还没有安装原生插件") {
		t.Fatalf("empty MyGo runtime list rendered an empty section or placeholder; text:\n%s", strings.Join(page.Texts(), "\n"))
	}
	for _, forbidden := range []string{"GenUI", "DSH-MyGo", "内置", "dsh-ui 围栏", "@changfenhuang/dsh-genui", "MyGo 插件"} {
		if page.HasText(forbidden) {
			t.Fatalf("MyGo section lists %q although the loader loaded nothing; text:\n%s", forbidden, strings.Join(page.Texts(), "\n"))
		}
	}
}
