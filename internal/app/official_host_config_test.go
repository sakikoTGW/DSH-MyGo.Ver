package app

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dsh-mygo/internal/core/workspace"
	"github.com/egoist/mygo/ui"
)

func TestHostConfigModalCentersInViewportAndEscapeRestoresConversation(t *testing.T) {
	a := &desktop{panel: "runtime-config", runtimeConfigTab: "application"}
	view := ui.NewTester(func(c *ui.Context) {
		ui.Row(c).Fill().Children(func() {
			ui.Box(c).Width(420).FillHeight()
			ui.Column(c).Grow(1).FillHeight().Children(func() { ui.Text(c, "原会话") })
		})
		if a.panel == "runtime-config" {
			a.runtimeConfigView(c)
		}
	}, 1440, 900)
	view.Frame()
	dialog, ok := view.AccessByRole(ui.RoleDialog, "运行配置")
	if !ok {
		t.Fatal("runtime configuration is not a real modal dialog")
	}
	if box := dialog.Bounds; math.Abs(float64(box.X-300)) > 1 || math.Abs(float64(box.Y-90)) > 1 || box.W != 840 || box.H != 720 {
		t.Fatalf("dialog centered in a pane rather than the whole viewport: %+v", box)
	}
	if !view.HasText("原会话") {
		t.Fatal("opening the modal removed the underlying conversation")
	}
	view.Key(0, ui.KeyEscape)
	view.Frame()
	if a.panel != "" || !view.HasText("原会话") {
		t.Fatal("Escape did not close the modal and retain the conversation")
	}
}

func TestHostConfigReadsActualCorePackageVersion(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "node_modules", "@deepseek-ai", "dsh", "package.json")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"name":"@deepseek-ai/dsh","version":"0.2.1-test"}`), 0600); err != nil {
		t.Fatal(err)
	}
	a := &desktop{runtimeDir: root, runtimeConfigTab: "harness"}
	view := ui.NewTester(func(c *ui.Context) { ui.Column(c).Fill().Children(func() { a.runtimeConfigPanel(c) }) }, 900, 600)
	view.Frame()
	if !view.HasText("0.2.1-test") || !view.HasText(root) {
		t.Fatalf("actual runtime facts missing: %q", view.Texts())
	}
	if err := os.WriteFile(path, []byte(`{"version":"0.2.2-test"}`), 0600); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if !view.HasText("0.2.2-test") {
		t.Fatal("version display was hard-coded or stale")
	}
}

func TestHostConfigProfileOpensActualReadOnlyYAMLAndPresets(t *testing.T) {
	a := &desktop{stateDir: t.TempDir(), runtimeConfigTab: "profiles"}
	path := filepath.Join(a.stateDir, "admin", "profiles", "native-desktop", "cordis.patch.yml")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	content := "- insert:\n    - id: fixture-native-profile\n      name: '@deepseek-ai/example'\n"
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	view := ui.NewTester(func(c *ui.Context) { ui.Column(c).Fill().Children(func() { a.runtimeConfigPanel(c) }) }, 900, 700)
	view.Frame()
	if !view.HasText(path) {
		t.Fatal("displayed profile did not use the actual SDK-owned directory")
	}
	if err := view.Click("查看档案 YAML"); err != nil {
		t.Fatal(err)
	}
	if !a.previewOpen || a.previewText != content {
		t.Fatalf("YAML action did not open the actual profile: %q", a.previewText)
	}
	if err := view.Click("管理 Agent 预设"); err != nil {
		t.Fatal(err)
	}
	if a.panel != "settings" || a.settings.active != "agent-presets" {
		t.Fatal("preset action did not open real preset management")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != content {
		t.Fatal("read-only profile actions modified YAML")
	}
}

func TestHostConfigRestartFlushesDraftAndRefusesBusyRuntime(t *testing.T) {
	root := t.TempDir()
	storePath := filepath.Join(root, "workspace.json")
	store, err := workspace.Open(storePath)
	if err != nil {
		t.Fatal(err)
	}
	project, err := store.Select(root)
	if err != nil {
		t.Fatal(err)
	}
	a := &desktop{store: store, project: project, draft: "unsent message", running: map[string]bool{"busy": true}, runtimeConfigTab: "application"}
	view := ui.NewTester(func(c *ui.Context) { ui.Column(c).Fill().Children(func() { a.runtimeConfigPanel(c) }) }, 900, 700)
	view.Frame()
	if err := view.Click("重启核心"); err != nil {
		t.Fatal(err)
	}
	if !a.running["busy"] || !strings.Contains(a.notice, "任务正在运行") {
		t.Fatalf("busy restart did not refuse explicitly: %s", a.notice)
	}
	reopened, err := workspace.Open(storePath)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot := reopened.Snapshot(); len(snapshot.Projects) != 1 || snapshot.Projects[0].Draft != "unsent message" {
		t.Fatalf("draft was not persisted before refusing restart: %+v", snapshot)
	}
}

func TestHostConfigRestartRejectsPendingAndSending(t *testing.T) {
	a := &desktop{project: workspace.Project{Path: t.TempDir()}, sending: map[string]bool{"s": true}}
	a.restartHostRuntime()
	if !strings.Contains(a.notice, "消息正在发送") {
		t.Fatalf("sending session was not protected: %s", a.notice)
	}
	a.sending = nil
	a.pending = map[string]*interaction{"approval": {}}
	a.restartHostRuntime()
	if !strings.Contains(a.notice, "待确认") {
		t.Fatalf("pending interaction was not protected: %s", a.notice)
	}
}
