package app

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type startupIssue uint8

const (
	startupMissingKernel startupIssue = iota + 1
	startupMissingNode
	startupDownloadFailed
)

// Only the failed first connection uses this state. Never probe working
// installations or guess from translated Host, plugin or account errors.
type startupRecovery struct {
	kind                    startupIssue
	notice, problem, chosen string
	busy                    bool
}

func startupRecoveryFor(err error, node, notice string) *startupRecovery {
	var missing runtimeMissingError
	var path *os.PathError
	var lookup *exec.Error
	if node == "" {
		node = "node"
	} else if !filepath.IsAbs(node) && filepath.Base(node) != node {
		// Mirror the Host's resolution of an explicit relative executable.
		if absolute, err := filepath.Abs(node); err == nil {
			node = absolute
		}
	}
	switch {
	case errors.As(err, &missing) && !missing.provisioning:
		return &startupRecovery{kind: startupMissingKernel, notice: notice}
	case errors.As(err, &path) && strings.HasSuffix(filepath.ToSlash(path.Path), "/@deepseek-ai/dsh/lib/profile-boot.js"):
		return &startupRecovery{kind: startupMissingKernel, notice: notice}
	case errors.As(err, &lookup) && lookup.Name == node,
		errors.As(err, &path) && path.Path == node && path.Op == "fork/exec":
		return &startupRecovery{kind: startupMissingNode, notice: notice}
	}
	return nil
}

// Accept the full extracted folder as well as the runtime or npm package
// itself. Recheck only the user's selection, which may have been repaired
// in place since startup. Keep the updater's target and dependency checks.
func startupRuntimeFolder(folder string) string {
	if folder == "" || !filepath.IsAbs(folder) {
		return ""
	}
	for _, dir := range []string{dsh.InstalledRuntimeRoot(folder), filepath.Join(folder, "runtime")} {
		runtimeDependencyVerdict.Delete(dir)
		if usableRuntimeDir(dir, runtimeTarget()) {
			return dir
		}
	}
	return ""
}

func recheckStartupRuntime(dir, stateDir string) string {
	if dir != "" {
		// Preserve explicit -runtime paths, including relative ones.
		absolute, err := filepath.Abs(dir)
		if err != nil {
			return ""
		}
		return startupRuntimeFolder(absolute)
	}
	// A package repaired in place may have failed the dependency check on
	// first launch. Retry those checks only on the user's explicit request.
	runtimeDependencyVerdict.Range(func(key, value any) bool {
		if value == false {
			runtimeDependencyVerdict.CompareAndDelete(key, false)
		}
		return true
	})
	exeDir := ""
	if exe, err := os.Executable(); err == nil {
		exeDir = filepath.Dir(exe)
	}
	// The worker must not load preferences into the live desktop.
	probe := &desktop{stateDir: stateDir}
	return probe.startupRuntimeDir(exeDir)
}

func recoveryNodeFor(dir, node string, preferBundled bool) string {
	_, err := exec.LookPath(node)
	if preferBundled || err != nil {
		if bundled := runtimeNodeFor(dir); bundled != "" {
			return bundled
		}
	}
	if err != nil {
		return discoverNode()
	}
	return node
}

func (a *desktop) findStartupRuntime(c *ui.Context, help *startupRecovery, pick bool) {
	if help.busy || a.connecting || a.runtimeProvisioning || a.client != nil || help != a.startupHelp {
		return
	}
	w, project := a.window, a.project.Path
	if pick && w == nil {
		return
	}
	title := localizedText(c, "选择可信的 DSH 运行时文件夹", "Select a trusted DSH runtime folder")
	badFolder := localizedText(c, "没有找到可用的内核。请选择完整解压后的文件夹或其中的 runtime 文件夹。", "Select the fully extracted bundle or its runtime folder.")
	badNode := localizedText(c, "这里没有可用的 Node.js。请选择包含 Node.js 的完整包。", "No Node.js was found. Choose a complete bundle that includes Node.js.")
	dir, node, stateDir := a.runtimeDir, a.node, a.stateDir
	help.busy = true
	go func() {
		problem := ""
		if pick {
			paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: w, Directory: true, Title: title})
			if err != nil {
				problem = err.Error()
			} else if len(paths) == 0 {
				a.updateRuntimeUI(func() { help.busy = false })
				return
			} else {
				dir = startupRuntimeFolder(paths[0])
			}
		} else {
			dir = recheckStartupRuntime(dir, stateDir)
		}
		if problem == "" {
			if dir == "" {
				problem = badFolder
			} else {
				node = recoveryNodeFor(dir, node, pick || help.kind == startupMissingNode)
				if node == "" {
					problem = badNode
				}
			}
		}
		a.updateRuntimeUI(func() {
			help.busy = false
			if a.startupHelp != help || a.notice != help.notice || a.project.Path != project || a.connecting || a.runtimeProvisioning ||
				a.client != nil || a.shellEstablished || a.hostsAreClosing() || a.appContext().Err() != nil {
				return
			}
			if problem != "" {
				help.problem = problem
				return
			}
			if pick {
				help.chosen = dir
			}
			a.runtimeDir, a.node = dir, node
			a.reconnect()
		})
	}()
}

// Do not remember a folder just because it looked like a runtime. Wait
// until a real Host inside it has accepted the connection.
func (a *desktop) finishStartupRecovery() {
	help := a.startupHelp
	a.startupHelp = nil
	if help == nil || help.chosen == "" || help.chosen != a.runtimeDir {
		return
	}
	a.loadClientPreferences()
	previous := a.settings.runtimeDirPreference
	a.settings.runtimeDirPreference = help.chosen
	if err := a.saveClientPreferences(); err != nil {
		a.settings.runtimeDirPreference = previous
		a.notice = localizedTextForLanguage(a.nativeLocale(), "已连接 DSH，但无法保存运行时位置。", "Connected to DSH, but the runtime location could not be saved.")
	}
}
