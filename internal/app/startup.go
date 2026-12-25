package app

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// dataDirName names the explicit portable layout. Installed applications keep
// mutable data in the user config directory, outside the installation tree.
const dataDirName = editionName + "-data"

// Existing portable data remains in place; a new portable installation opts in
// with dsh-mygo-portable beside the executable.
func defaultDataDir() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("无法确定程序位置：%w", err)
	}
	return defaultDataDirForExecutable(exe)
}

func defaultDataDirForExecutable(exe string) (string, error) {
	portable := filepath.Join(filepath.Dir(exe), dataDirName)
	if info, err := os.Stat(portable); err == nil && info.IsDir() {
		return portable, nil
	}
	if info, err := os.Stat(filepath.Join(filepath.Dir(exe), "dsh-mygo-portable")); err == nil && info.Mode().IsRegular() {
		return portable, nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("cannot resolve application data directory: %w", err)
	}
	return filepath.Join(base, editionName), nil
}

// ensureDefaultWorkspace creates the workspace this build opens on first launch
// so the window starts with a connected kernel instead of an empty shell.
func ensureDefaultWorkspace(stateDir string) (string, error) {
	dir := filepath.Join(stateDir, "默认工作区")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("无法创建默认工作区 %s：%w", dir, err)
	}
	return dir, nil
}

// appLogDir keeps logs inside the same application directory.
func appLogDir(dataDir string) string {
	return filepath.Join(dataDir, "logs")
}

// resolveStateDir returns the single data directory: the -state flag, then
// DSH_MYGO_DATA, then the per-user default (or explicit portable layout).
func resolveStateDir(requested string) (string, error) {
	dir := strings.TrimSpace(requested)
	source := "-state"
	if dir == "" {
		dir = strings.TrimSpace(os.Getenv(envDataDir))
		source = envDataDir
	}
	if dir == "" {
		var err error
		dir, err = defaultDataDir()
		if err != nil {
			return "", err
		}
		source = "默认用户数据位置"
	}
	absolute, err := filepath.Abs(dir)
	if err != nil {
		return "", fmt.Errorf("数据目录路径无效（来自%s）：%w", source, err)
	}
	if err := os.MkdirAll(absolute, 0o700); err != nil {
		return "", fmt.Errorf("无法创建数据目录 %s（来自%s）：%w（可用 -state 或 %s 指定其他位置）",
			absolute, source, err, envDataDir)
	}
	probe, err := os.CreateTemp(absolute, ".write-check-*")
	if err != nil {
		return "", fmt.Errorf("data directory is not writable (%s): %w", absolute, err)
	}
	probePath := probe.Name()
	closeErr := probe.Close()
	removeErr := os.Remove(probePath)
	if closeErr != nil {
		return "", closeErr
	}
	if removeErr != nil {
		return "", removeErr
	}
	return absolute, nil
}

// discoverNode finds the Node executable the SDK runtime runs on. A packaged
// build has no console and no guarantee of PATH, so the common install
// locations are checked as well.
func discoverNode() string {
	var candidates []string
	if exe, err := os.Executable(); err == nil {
		candidates = packagedNodeCandidates(filepath.Dir(exe))
	}
	for _, candidate := range candidates {
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate
		}
	}
	if path, err := exec.LookPath("node"); err == nil && path != "" {
		return path
	}
	candidates = nil
	for _, env := range []string{"ProgramFiles", "ProgramFiles(x86)", "LOCALAPPDATA"} {
		if dir := os.Getenv(env); dir != "" {
			candidates = append(candidates, filepath.Join(dir, "nodejs", "node.exe"))
			candidates = append(candidates, filepath.Join(dir, "Programs", "nodejs", "node.exe"))
		}
	}
	if exe, err := os.Executable(); err == nil {
		candidates = append(candidates, filepath.Join(filepath.Dir(exe), "node.exe"))
	}
	for _, candidate := range candidates {
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate
		}
	}
	return ""
}

func packagedNodeCandidates(exeDir string) []string {
	return []string{
		filepath.Join(exeDir, "runtime", "node", "bin", "node.exe"),
		filepath.Join(exeDir, "runtime", "node", "bin", "node"),
		filepath.Join(exeDir, "..", "Resources", "runtime", "node", "bin", "node"),
		filepath.Join(exeDir, "resources", "runtime", "primary-runtime", "dependencies", "node", "bin", "node.exe"),
	}
}

// startupLogPath names the diagnostics file written when startup fails before
// the first window exists.
func startupLogPath(stateDir string) string {
	if stateDir == "" {
		return ""
	}
	return filepath.Join(appLogDir(stateDir), "startup-error.log")
}

// reportStartupError makes a pre-window failure visible: a GUI build has no
// console, so "nothing happens" becomes a dialog plus a log line.
func reportStartupError(err error) {
	locale := startupDesktopLocale()
	message := nativeDesktopText(locale, "startupFailed") + ": " + err.Error()
	fmt.Fprintln(os.Stderr, message)
	stateDir := startupReportStateDir()
	logPath, writeErr := writeStartupDiagnostic(stateDir, message)
	reportLine := nativeDesktopText(locale, "reportUnavailable")
	if writeErr == nil {
		reportLine = strings.ReplaceAll(nativeDesktopText(locale, "reportWrittenTo"), "{path}", logPath)
	}
	showMessageBox(desktopProductName, message+"\n\n"+reportLine)
}

func startupReportStateDir() string {
	dir := ""
	if state := flag.Lookup("state"); state != nil {
		dir = strings.TrimSpace(state.Value.String())
	}
	if dir == "" {
		dir = strings.TrimSpace(os.Getenv(envDataDir))
	}
	if dir == "" {
		dir, _ = defaultDataDir()
	}
	if dir == "" {
		return ""
	}
	absolute, err := filepath.Abs(dir)
	if err != nil {
		return ""
	}
	return absolute
}

func writeStartupDiagnostic(stateDir, message string) (string, error) {
	path := startupLogPath(stateDir)
	if path == "" {
		return "", fmt.Errorf("no startup diagnostics directory")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return "", err
	}
	if err := os.WriteFile(path, []byte(message+"\n"), 0600); err != nil {
		return "", err
	}
	return path, nil
}
