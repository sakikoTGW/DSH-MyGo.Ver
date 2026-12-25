package app

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// No real handler is queried or launched. These gestures must be rejected by
// the synchronous filesystem preflight before the bridge can be called.
type directoryActionProbe struct {
	unavailableBridge
	opens atomic.Int32
}

func (p *directoryActionProbe) Open(context.Context, string, string) error {
	p.opens.Add(1)
	return ErrBridgeNotConnected
}

func TestWorkspaceOpenCommandReportsUnavailableDirectory(t *testing.T) {
	for _, kind := range []string{"removed-directory", "replaced-by-file"} {
		t.Run(kind, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, "待打开的工作区")
			if err := os.Mkdir(path, 0o700); err != nil {
				t.Fatal(err)
			}
			probe := &directoryActionProbe{}
			a := &desktop{window: &mygo.Window{}, stateDir: root, bridge: &shellBridge{OpenIn: probe}}
			a.project.Path = path
			a.settings.theme = "light"
			a.settings.openInAppChoice = "explorer"
			state := &fileHeaderDirectoryApps{ready: true, apps: []openApp{{ID: "explorer", Label: "资源管理器"}}}
			a.fileActions.directories = state
			runCommand := false
			view := ui.NewTester(func(c *ui.Context) {
				c.SetTheme(workbenchTheme)
				if runCommand {
					runCommand = false
					a.runOfficialShortcut(c, "workspace.openLocal", 0)
				}
				ui.Column(c).Fill().Padding(12).Children(func() {
					if a.notice != "" {
						a.noticeBanner(c)
					}
					ui.Text(c, "工作区命令回归")
				})
			}, 900, 300)
			// The workspace was available when selected, then disappears before
			// its command handler runs in a view pass. No OS handler is called.
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if kind == "replaced-by-file" {
				if err := os.WriteFile(path, []byte("replacement bytes"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			runCommand = true
			view.Frame()
			if a.notice != "打开失败，请重试" || !view.HasText(a.notice) {
				t.Errorf("unavailable workspace had no visible failure: notice=%q texts=%q", a.notice, view.Texts())
			}
			if probe.opens.Load() != 0 || state.busy || state.openAfterLoad != nil || a.settings.openInAppChoice != "explorer" {
				t.Errorf("failed workspace preflight launched or changed state: opens=%d busy=%v deferred=%v choice=%q", probe.opens.Load(), state.busy, state.openAfterLoad != nil, a.settings.openInAppChoice)
			}
			if _, err := os.Stat(a.preferencesPath()); !os.IsNotExist(err) {
				t.Errorf("failed command wrote preferences: %v", err)
			}
			if kind == "replaced-by-file" {
				if data, err := os.ReadFile(path); err != nil || string(data) != "replacement bytes" {
					t.Errorf("failed preflight changed replacement file: %q, %v", data, err)
				}
			}
		})
	}
}

func TestDirectoryOpenBusyGestureKeepsExistingState(t *testing.T) {
	path := filepath.Join(t.TempDir(), "already-removed")
	probe := &directoryActionProbe{}
	a := &desktop{bridge: &shellBridge{OpenIn: probe}, notice: "已有操作提示"}
	a.settings.openInAppChoice = "explorer"
	state := &fileHeaderDirectoryApps{ready: true, busy: true}
	a.fileLaunchDirectory(fileActionSource{Path: path, DirectoryTarget: true}, openApp{ID: "fixture"}, state, "打开失败，请重试", true)
	if probe.opens.Load() != 0 || !state.busy || a.notice != "已有操作提示" || a.settings.openInAppChoice != "explorer" {
		t.Fatalf("duplicate busy gesture changed state: opens=%d busy=%v notice=%q choice=%q", probe.opens.Load(), state.busy, a.notice, a.settings.openInAppChoice)
	}
}
