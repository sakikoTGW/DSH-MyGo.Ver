package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func sandboxForTest(t *testing.T) *sandbox {
	t.Helper()
	modules := `E:\mygo-debug-state\react-probe\node_modules`
	if configured := os.Getenv("REACTHOST_MODULES"); configured != "" {
		modules = configured
	}
	if _, err := os.Stat(filepath.Join(modules, "react")); err != nil {
		t.Skip("React probe dependencies unavailable")
	}
	s := newSandbox(modules, defaultProfile(), t.TempDir())
	t.Cleanup(func() {
		if s.bundle != nil {
			if err := s.bundle.Close(); err != nil {
				t.Errorf("plugin cleanup failed: %v", err)
			}
		}
	})
	return s
}

func TestSandboxDemoAppliesPluginState(t *testing.T) {
	s := sandboxForTest(t)
	s.selectPackage(0)
	if s.problem != "" {
		t.Fatal(s.problem)
	}
	view := ui.NewTester(s.view, 1180, 800)
	view.Frame()
	if !view.HasText("已应用 0 次") {
		t.Fatalf("plugin did not render: %v", view.Texts())
	}
	if err := view.Click("执行前再次确认"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if err := view.Click("应用选项"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if !view.HasText("已应用 1 次") || !view.HasText("原生插件 · 操作开启 · 需要确认") {
		t.Fatalf("plugin state did not reach native controls: %v", view.Texts())
	}
	if err := view.Click("重置"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if !view.HasText("已应用 0 次") {
		t.Fatalf("reset did not reach plugin state: %v", view.Texts())
	}
}

func TestSandboxLoadsUnmodifiedThirdPartyClient(t *testing.T) {
	s := sandboxForTest(t)
	path := filepath.Join(s.profile, "node_modules", "dsh-branch-continue", "client.js")
	if _, err := os.Stat(path); err != nil {
		t.Skip("installed third-party Client unavailable")
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	s.loadFile(path)
	if s.problem != "" {
		t.Fatal(s.problem)
	}
	view := ui.NewTester(s.view, 1180, 800)
	view.Frame()
	if !view.HasText("压缩继续") {
		t.Fatalf("original plugin not rendered: %v", view.Texts())
	}
	if err := view.Click("压缩当前会话的上下文（不新建对话），压缩后可继续对话"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if !view.HasText("压缩失败") {
		t.Fatalf("original plugin did not show the disconnected-Host failure: %v", view.Texts())
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("sandbox changed the original plugin file")
	}
	if !strings.Contains(strings.Join(s.events, "\n"), "remote.commands.execute") {
		t.Fatal("the plugin did not reach the command boundary")
	}
}

func TestSandboxReportsUnsupportedAPIs(t *testing.T) {
	s := sandboxForTest(t)
	s.loadSource([]byte(`window.__ModuleLoader__.load({id:'unsupported-api',factory(){return {apply(ctx){ctx.unsupportedFeature.run()}}}})`))
	if !strings.Contains(s.problem, "unsupported API ctx.unsupportedFeature") {
		t.Fatalf("unsupported API was hidden: %s", s.problem)
	}
	view := ui.NewTester(s.view, 1180, 800)
	view.Frame()
	if !view.HasText("加载未完成") {
		t.Fatalf("failure missing from native UI: %v", view.Texts())
	}
}
