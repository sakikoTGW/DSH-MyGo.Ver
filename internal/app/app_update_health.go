package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo"
)

const appUpdateHealthEnv = "DSH_MYGO_UPDATE_HEALTH_PATH"
const appUpdateHealthVersionEnv = "DSH_MYGO_UPDATE_HEALTH_VERSION"
const appUpdateRecoveryEnv = "DSH_MYGO_UPDATE_RECOVERY"

type appUpdateHealth struct {
	Version string `json:"version"`
	PID     int    `json:"pid"`
}

// Take the handshake out of the environment before starting any Hosts. Only the
// replacement application's first usable window may acknowledge this update.
func captureAppUpdateReady() func(context.Context, *mygo.Window) {
	path, version := os.Getenv(appUpdateHealthEnv), os.Getenv(appUpdateHealthVersionEnv)
	_ = os.Unsetenv(appUpdateHealthEnv)
	_ = os.Unsetenv(appUpdateHealthVersionEnv)
	return func(ctx context.Context, window *mygo.Window) {
		if !filepath.IsAbs(path) || version != appVersion || window == nil {
			return
		}
		go func() {
			// A short grace period catches failures immediately after window creation.
			timer := time.NewTimer(2 * time.Second)
			defer timer.Stop()
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
			}
			window.Update(func() {
				if ctx.Err() != nil {
					return
				}
				data, err := json.Marshal(appUpdateHealth{Version: appVersion, PID: os.Getpid()})
				if err == nil {
					if err = os.WriteFile(path+".writing", data, 0600); err == nil {
						_ = os.Rename(path+".writing", path)
					}
				}
			})
		}()
	}
}

func appUpdateChildEnv(healthPath, version, recovery string) []string {
	var env []string
	for _, item := range os.Environ() {
		key, _, _ := strings.Cut(item, "=")
		if strings.EqualFold(key, appUpdateHealthEnv) || strings.EqualFold(key, appUpdateHealthVersionEnv) || strings.EqualFold(key, appUpdateRecoveryEnv) {
			continue
		}
		env = append(env, item)
	}
	if healthPath != "" {
		env = append(env, appUpdateHealthEnv+"="+healthPath, appUpdateHealthVersionEnv+"="+version)
	}
	if recovery != "" {
		env = append(env, appUpdateRecoveryEnv+"="+recovery)
	}
	return env
}

func launchUpdatedAppAndWait(plan *appBundleUpdatePlan, timeout time.Duration) error {
	if !plan.RequireReady {
		return launchAppBundle(plan)
	}
	executable, _ := appBundlePaths(runtime.GOOS)
	command := exec.Command(filepath.Join(plan.Root, executable), plan.Args...)
	if info, err := os.Stat(plan.WorkingDirectory); err == nil && info.IsDir() {
		command.Dir = plan.WorkingDirectory
	} else {
		command.Dir = filepath.Dir(plan.Root)
	}
	command.SysProcAttr = hiddenCommandAttr()
	return startAndConfirmUpdatedApp(command, plan.ResultPath+".healthy", plan.Version, timeout)
}

// Starting a process alone is not an installation success. Keep the backup
// until the replacement has opened its window and answered this handshake.
func startAndConfirmUpdatedApp(command *exec.Cmd, healthPath, version string, timeout time.Duration) error {
	if err := os.Remove(healthPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	command.Env = append(appUpdateChildEnv(healthPath, version, ""), command.Env...)
	if err := command.Start(); err != nil {
		return err
	}
	exited := make(chan error, 1)
	go func() { exited <- command.Wait() }()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for {
		if data, err := os.ReadFile(healthPath); err == nil {
			var health appUpdateHealth
			if json.Unmarshal(data, &health) == nil && health.Version == version && health.PID == command.Process.Pid {
				select {
				case err := <-exited:
					return fmt.Errorf("updated application exited before becoming ready: %v", err)
				default:
					return nil
				}
			}
		}
		select {
		case err := <-exited:
			return fmt.Errorf("updated application exited before becoming ready: %v", err)
		case <-timer.C:
			_ = command.Process.Kill()
			<-exited
			return errors.New("updated application did not become ready; the previous version will be restored")
		case <-tick.C:
		}
	}
}

type appShellReplacedFile struct {
	Name        string
	HadOriginal bool
}

func shellBackupPath(targetDir, backupDir, name string) string {
	if backupDir == "" {
		return filepath.Join(targetDir, name) + ".old"
	}
	return filepath.Join(backupDir, name)
}

func restoreAppShellFiles(targetDir, backupDir string, files []appShellReplacedFile) error {
	var failure error
	for i := len(files) - 1; i >= 0; i-- {
		file := files[i]
		target := filepath.Join(targetDir, file.Name)
		if err := os.Remove(target); err != nil && !errors.Is(err, os.ErrNotExist) {
			failure = errors.Join(failure, err)
			continue
		}
		if file.HadOriginal {
			failure = errors.Join(failure, os.Rename(shellBackupPath(targetDir, backupDir, file.Name), target))
		}
	}
	return failure
}

func replaceAppShellFiles(payload, targetDir, backupDir string) (_ []appShellReplacedFile, failure error) {
	entries, err := os.ReadDir(payload)
	if err != nil {
		return nil, err
	}
	if backupDir != "" {
		if err := os.Mkdir(backupDir, 0700); err != nil {
			return nil, err
		}
	}
	var done []appShellReplacedFile
	defer func() {
		if failure != nil {
			failure = errors.Join(failure, restoreAppShellFiles(targetDir, backupDir, done))
		}
	}()
	for _, entry := range entries {
		if entry.IsDir() {
			return nil, fmt.Errorf("shell update contains a directory: %s", entry.Name())
		}
		name := entry.Name()
		destination := filepath.Join(targetDir, name)
		info, statErr := os.Lstat(destination)
		if statErr != nil && !errors.Is(statErr, os.ErrNotExist) {
			return nil, statErr
		}
		if statErr == nil && !info.Mode().IsRegular() {
			return nil, fmt.Errorf("cannot replace a directory or link with shell file %s", name)
		}
		temp, err := os.CreateTemp(targetDir, ".dsh-mygo-update-*")
		if err != nil {
			return nil, err
		}
		staged := temp.Name()
		if err := temp.Close(); err != nil {
			_ = os.Remove(staged)
			return nil, err
		}
		if err := copyFileContents(filepath.Join(payload, name), staged); err != nil {
			_ = os.Remove(staged)
			return nil, err
		}
		backup := shellBackupPath(targetDir, backupDir, name)
		if err := os.Remove(backup); err != nil && !errors.Is(err, os.ErrNotExist) {
			_ = os.Remove(staged)
			return nil, err
		}
		if statErr == nil {
			if err := os.Rename(destination, backup); err != nil {
				_ = os.Remove(staged)
				return nil, fmt.Errorf("cannot back up %s: %w", name, err)
			}
		}
		done = append(done, appShellReplacedFile{Name: name, HadOriginal: statErr == nil})
		if err := os.Rename(staged, destination); err != nil {
			_ = os.Remove(staged)
			return nil, fmt.Errorf("cannot install %s: %w", name, err)
		}
	}
	return done, nil
}

// Keep this list in sync with scripts/build-desktop.ps1. Older packages
// contain only the executable and renderer. License files are optional.
func validAppShellEntry(entry os.DirEntry) bool {
	if !entry.Type().IsRegular() {
		return false
	}
	switch entry.Name() {
	case "DSH-MyGo.exe", "ghostty-vt.dll", "THIRD-PARTY-NOTICES.txt", "THIRD-PARTY-LICENSES.json":
		return true
	}
	return false
}

func validateAppShellPayload(payload string) error {
	if runtime.GOOS != "windows" {
		return errors.New("shell-only archive updates are not supported on this platform")
	}
	entries, err := os.ReadDir(payload)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !validAppShellEntry(entry) {
			return fmt.Errorf("unexpected shell update entry: %s", entry.Name())
		}
	}
	if err := validateAppShell(filepath.Join(payload, "DSH-MyGo.exe"), runtime.GOOS, runtime.GOARCH); err != nil {
		return err
	}
	info, err := os.Stat(filepath.Join(payload, "ghostty-vt.dll"))
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return errors.New("shell update is missing its terminal renderer")
	}
	return nil
}

func prepareAppShellUpdate(staged, current string, manifest appUpdateManifest) (_ *appBundleUpdatePlan, failure error) {
	if manifest.Target != runtime.GOOS+"-"+runtime.GOARCH || !strings.EqualFold(filepath.Base(current), "DSH-MyGo.exe") {
		return nil, errors.New("shell update target mismatch")
	}
	if err := validateAppShell(current, runtime.GOOS, runtime.GOARCH); err != nil {
		return nil, err
	}
	root := filepath.Dir(current)
	stage, err := os.MkdirTemp(filepath.Dir(root), ".DSH-MyGo-update-")
	if err != nil {
		return nil, err
	}
	defer func() {
		if failure != nil {
			_ = os.RemoveAll(stage)
		}
	}()
	if err := extractAppBundle(staged, stage); err != nil {
		return nil, err
	}
	if err := validateAppShellPayload(stage); err != nil {
		return nil, err
	}
	cwd, _ := os.Getwd()
	return &appBundleUpdatePlan{Product: desktopProductName, Format: "app", Target: manifest.Target, Version: manifest.Version, ParentPID: os.Getpid(), Root: root, Stage: stage, Prepared: stage, Backup: root + ".previous-" + filepath.Base(stage), Args: append([]string(nil), os.Args[1:]...), WorkingDirectory: cwd, RequireReady: true}, nil
}
