package app

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestStartupRecoveryOnlyForMissingComponents(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want startupIssue
	}{
		{runtimeMissingError{}, startupMissingKernel},
		{runtimeMissingError{provisioning: true}, 0},
		{&os.PathError{Op: "stat", Path: filepath.Join("x", "node_modules", "@deepseek-ai", "dsh", "lib", "profile-boot.js"), Err: os.ErrNotExist}, startupMissingKernel},
		{&exec.Error{Name: "node", Err: exec.ErrNotFound}, startupMissingNode},
		{&os.PathError{Op: "fork/exec", Path: "node", Err: os.ErrPermission}, startupMissingNode},
		{&os.PathError{Op: "open", Path: "history.json", Err: os.ErrNotExist}, 0},
		{errors.New("plugin failed to start Node bridge"), 0},
	} {
		h := startupRecoveryFor(fmt.Errorf("wrap: %w", tc.err), "", "example")
		if tc.want == 0 && h != nil || tc.want != 0 && (h == nil || h.kind != tc.want) {
			t.Errorf("%v => %+v", tc.err, h)
		}
	}
}

func TestStartupRecoveryFolder(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "runtime")
	if startupRuntimeFolder(root) != "" || startupRuntimeFolder("") != "" {
		t.Fatal("invalid selection accepted")
	}
	writeTestRuntime(t, dir, runtimeTarget(), "0.3.0-rc.4")
	runtimeDependencyVerdict.Store(dir, false)
	t.Cleanup(func() { runtimeDependencyVerdict.Delete(dir) })
	for _, selected := range []string{root, dir, filepath.Join(dir, "node_modules"), filepath.Join(dir, "node_modules", "@deepseek-ai", "dsh")} {
		if got := startupRuntimeFolder(selected); got != dir {
			t.Fatalf("%s resolved as %s", selected, got)
		}
	}
	if err := os.Remove(runtimeNodeFor(dir)); err != nil {
		t.Fatal(err)
	}
	if startupRuntimeFolder(dir) != "" {
		t.Fatal("incomplete bundle accepted")
	}
}

func TestStartupRecoveryRemembersOnlyConfirmedLocation(t *testing.T) {
	a := &desktop{stateDir: t.TempDir(), runtimeDir: "chosen"}
	a.saveRuntimePreference("previous")
	a.startupHelp = &startupRecovery{chosen: "other"}
	a.finishStartupRecovery()
	if a.settings.runtimeDirPreference != "previous" || a.startupHelp != nil {
		t.Fatal("stale connection overwrote the preference")
	}
	a.startupHelp = &startupRecovery{chosen: a.runtimeDir}
	a.finishStartupRecovery()
	check := &desktop{stateDir: a.stateDir}
	check.loadClientPreferences()
	if check.settings.runtimeDirPreference != "chosen" {
		t.Fatal("successful connection not remembered")
	}
}

func TestStartupRecoveryLayout(t *testing.T) {
	for _, tc := range []struct {
		name, lang, heading, button string
		width, height               int
		dark                        bool
		issue                       startupIssue
	}{
		{"missing", "zh-CN", "找不到 DSH 运行时", "选择文件夹", 1280, 820, false, startupMissingKernel},
		{"download", "zh-CN", "无法下载 DSH 运行时", "重试", 520, 600, true, startupDownloadFailed},
		{"node", "en", "Couldn’t start Node.js", "Choose folder", 320, 480, false, startupMissingNode},
		{"compact", "zh-CN", "无法下载 DSH 运行时", "重试", 320, 400, true, startupDownloadFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := &desktop{notice: "下载 DSH 内核失败，无法连接到更新服务器，请检查网络连接。"}
			prefs := ui.Preferences{ReduceMotion: true}
			if tc.name == "compact" {
				prefs.HighContrast = true
				a.notice = "下载 DSH 内核失败：Get https://example.invalid/releases/download/latest/runtime-index.json: context deadline exceeded (Client.Timeout exceeded while awaiting headers)"
			}
			a.startupHelp = &startupRecovery{kind: tc.issue, notice: a.notice}
			v := ui.NewTesterWith(func(c *ui.Context) {
				c.Root().Background(c.Theme().Background)
				a.startupView(c)
			}, tc.width, tc.height, ui.TesterOptions{Dark: tc.dark, Preferences: prefs})
			v.SetLocale(tc.lang)
			v.Frame()
			b, ok := v.AccessByRole(ui.RoleButton, tc.button)
			if !ok || b.Offscreen || b.Bounds.X < 0 || b.Bounds.Y < 0 || b.Bounds.X+b.Bounds.W > float32(tc.width) || b.Bounds.Y+b.Bounds.H > float32(tc.height) || !v.HasText(tc.heading) {
				t.Fatalf("primary %+v, text %v", b, v.Texts())
			}
			saveInteractionParityImage(t, "recovery-"+tc.name+".png", v)
			a.startupHelp.busy = true
			v.Frame()
			if b, ok := v.AccessByRole(ui.RoleButton, tc.button); !ok || !b.Disabled {
				t.Fatal("concurrent action allowed")
			}
			a.notice = "Plugin failed"
			v.Frame()
			if v.HasText(tc.heading) || !v.HasText(a.notice) {
				t.Fatal("unrelated error hidden", v.Texts())
			}
		})
	}
}

func TestStartupRecoveryRecheckDoesNotChangeDraft(t *testing.T) {
	const issue = "missing"
	owner := make(chan func(), 1)
	a := &desktop{runtimeUI: func(job func()) { owner <- job }, runtimeDir: t.TempDir(), notice: issue, draft: "尚未发送的消息"}
	a.project.Path = t.TempDir()
	a.startupHelp = &startupRecovery{kind: startupMissingKernel, notice: issue}
	v := ui.NewTester(a.startupView, 520, 600)
	v.SetLocale("zh-CN")
	if err := v.Click("重新检测"); err != nil {
		t.Fatal(err)
	}
	select {
	case done := <-owner:
		done()
	case <-time.After(3 * time.Second):
		t.Fatal("recheck did not complete")
	}
	if a.startupHelp.busy || a.startupHelp.problem == "" || a.connecting || a.draft != "尚未发送的消息" || a.settings.runtimeDirPreference != "" {
		t.Fatal("failed check changed live state")
	}
}

func TestStartupRecoveryRecheckAfterRepair(t *testing.T) {
	for _, changed := range []bool{false, true} {
		t.Run(fmt.Sprintf("workspaceChanged=%v", changed), func(t *testing.T) {
			dir, project := t.TempDir(), t.TempDir()
			owner := make(chan func(), 1)
			a := &desktop{
				stateDir: t.TempDir(), notice: "missing", draft: "未发送",
				runtimeUI: func(job func()) { owner <- job },
				node:      filepath.Join(dir, "old", "node.exe"),
				// Reuse a pending connection. The fixture is never executed.
				runtimes: map[string]*projectRuntime{project: {}},
			}
			a.project.Path = project
			a.saveRuntimePreference(dir)
			a.startupHelp = &startupRecovery{kind: startupMissingKernel, notice: a.notice}
			runtimeDependencyVerdict.Store(dir, false)
			t.Cleanup(func() { runtimeDependencyVerdict.Delete(dir) })
			writeTestRuntime(t, dir, runtimeTarget(), "0.3.0-rc.4")
			v := ui.NewTester(a.startupView, 520, 600)
			v.SetLocale("zh-CN")
			if err := v.Click("重新检测"); err != nil {
				t.Fatal(err)
			}
			if changed {
				a.project.Path = t.TempDir()
			}
			select {
			case done := <-owner:
				done()
			case <-time.After(3 * time.Second):
				t.Fatal("recheck did not complete")
			}
			if a.draft != "未发送" || a.startupHelp.busy {
				t.Fatal("recheck disturbed the draft or remained busy")
			}
			if changed {
				if a.runtimeDir != "" || a.connecting || a.notice != "missing" {
					t.Fatal("late result changed a different workspace")
				}
			} else if a.runtimeDir != dir || a.node != runtimeNodeFor(dir) || !a.connecting || a.notice != "" {
				t.Fatalf("repair did not resume startup: %q %q %+v", a.runtimeDir, a.node, a.startupHelp)
			}
		})
	}
}
