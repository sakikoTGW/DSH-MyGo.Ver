package app

import (
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

// The view commands the menu bar used to carry still run from their shortcuts,
// and the sidebar toggle is rendered by the sidebar itself.
func chooseOfficialViewMenu(t *testing.T, view *ui.Tester, label string) {
	t.Helper()
	switch label {
	case "显示/隐藏右侧面板":
		view.KeyAt(ui.Cmd|ui.Alt, ui.KeyB)
		view.Frame()
	case "显示/隐藏侧边栏", "查找聊天":
		// Search and the wide sidebar are separate controls now; the commands
		// this helper used to exercise are covered by the sidebar toggle test.
		for _, toggle := range []string{"收起侧边栏", "展开侧边栏"} {
			if _, ok := view.Find(toggle); ok {
				if err := view.Click(toggle); err != nil {
					t.Fatal(err)
				}
				view.Frame()
				return
			}
		}
		t.Fatalf("no sidebar toggle for %q", label)
	default:
		t.Fatalf("menu command %q no longer exists: the official shell has no menu bar", label)
	}
}

func TestSessionRenameShortcutDialogSurvivesCollapsedSidebar(t *testing.T) {
	a := &desktop{
		client:       &dsh.Client{},
		sessionID:    "session-1",
		sessionTitle: "Host title",
		sessionNames: map[string]string{
			"session-1": "Local title",
		},
		sidebarCollapsed: true,
	}
	view := ui.NewTester(func(c *ui.Context) {
		a.runOfficialShortcut(c, "session.rename", 0)
		a.sessionRenameOverlay(c)
	}, 1024, 768)
	view.SetLocale("zh-CN")
	view.Frame()
	field, ok := view.AccessByRole(ui.RoleTextField, "会话名称")
	if !ok {
		t.Fatalf("rename dialog disappeared with collapsed sidebar: %v", view.AccessAll())
	}
	if field.Value != "Local title" {
		t.Fatalf("rename shortcut ignored local display name: got %q", field.Value)
	}
	if output := os.Getenv("DSH_AUDIT_RENAME_SCREENSHOT"); output != "" {
		if err := os.MkdirAll(filepath.Dir(output), 0o755); err != nil {
			t.Fatal(err)
		}
		file, err := os.Create(output)
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(file, view.Image()); err != nil {
			_ = file.Close()
			t.Fatal(err)
		}
		if err := file.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestOfficialShellViewZoomKeyboardShortcutsAndBoundaries(t *testing.T) {
	a := &desktop{stateDir: t.TempDir()}
	var nativeZoom float32
	view := ui.NewTester(func(c *ui.Context) {
		c.SetMenuPresentation(ui.PopoverMenus)
		a.chrome(c)
		ui.Column(c).Fill().Children(func() {
			a.sidebar(c)
		})
		if zoom := c.Zoom(); zoom != 0 {
			nativeZoom = zoom
		}
	}, 1280, 768)
	view.SetLocale("zh-CN")
	for _, action := range []struct {
		key  ui.Key
		zoom float64
	}{{ui.KeyEqual, 1.1}, {ui.KeyMinus, 1}, {ui.KeyEqual, 1.1}, {ui.Key0, 1}} {
		view.Key(ui.Cmd, action.key)
		got, err := loadHostDisplayPreferences(a.stateDir)
		if err != nil || got.Zoom != action.zoom || math.Abs(float64(nativeZoom)-action.zoom) > 1e-6 {
			t.Fatalf("shortcut %v: disk=%+v native=%v error=%v", action.key, got, nativeZoom, err)
		}
	}
	for _, boundary := range []struct {
		zoom float64
		key  ui.Key
	}{{2, ui.KeyEqual}, {0.5, ui.KeyMinus}} {
		p := defaultHostDisplayPreferences()
		p.Zoom = boundary.zoom
		if err := saveHostDisplayPreferences(a.stateDir, p); err != nil {
			t.Fatal(err)
		}
		a.hostDisplay, a.hostDisplayLoaded = p, true
		view.Frame()
		view.Key(ui.Cmd, boundary.key)
		got, err := loadHostDisplayPreferences(a.stateDir)
		if err != nil || got.Zoom != boundary.zoom {
			t.Fatalf("shortcut escaped zoom boundary: %+v, %v", got, err)
		}
	}
}
