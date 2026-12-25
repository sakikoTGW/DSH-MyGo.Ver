package app

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// sharedRuntimeHome is the one DSH data directory the shell uses: every
// workspace shares it, and DSH keeps their sessions apart under
// sessions/--<cwd>--. Per-workspace directories are the opt-in isolation
// feature, not the default.
func sharedRuntimeHome(state string) string {
	return filepath.Join(state, "home")
}

// runtimeStateDir keeps its signature for the callers that name a project, but
// every project resolves to the shared home. Isolation is a feature flag, so the
// project argument no longer selects a directory.
func runtimeStateDir(state, _ string) string {
	return sharedRuntimeHome(state)
}

// discoverRuntime looks only for the installed package, never for credentials or
// the old client's DSH_HOME. An explicit --runtime always takes precedence.
func discoverRuntime() string {
	var candidates []string
	if base := os.Getenv("DSH_TAURI_USER_DATA"); base != "" {
		candidates = append(candidates, filepath.Join(base, "dependencies", "dsh"))
	}
	var dependencies []string
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		candidates = append(candidates, filepath.Join(dir, "runtime"), filepath.Join(dir, "..", "Resources", "runtime"))
		if drive := filepath.VolumeName(exe); drive != "" {
			dependencies = append(dependencies, filepath.Join(drive+string(os.PathSeparator), "DSH-Tauri-data", "dependencies"))
		}
	}
	if base := os.Getenv("DSH_TAURI_USER_DATA"); base != "" {
		dependencies = append(dependencies, filepath.Join(base, "dependencies"))
	}
	// The installed package keeps versioned siblings next to the plain "dsh"
	// entry, which may itself be an archive rather than a directory.
	for _, dir := range dependencies {
		candidates = append(candidates, dir, filepath.Join(dir, "dsh"))
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if entry.IsDir() && strings.HasPrefix(entry.Name(), "dsh-") {
				candidates = append(candidates, filepath.Join(dir, entry.Name()))
			}
		}
	}
	candidates = append(candidates, npmGlobalRuntimeRoots()...)
	return firstInstalledRuntime(candidates)
}

// firstInstalledRuntime returns the first candidate holding the kernel's
// node_modules/@deepseek-ai/dsh, or "" when none does.
func firstInstalledRuntime(candidates []string) string {
	for _, dir := range candidates {
		if usableRuntimeDir(dir, runtimeTarget()) {
			return dir
		}
	}
	return ""
}

// npmGlobalRuntimeRoots lists where `npm install -g @deepseek-ai/dsh` puts the
// kernel: the configured prefix (NPM_CONFIG_PREFIX, then the user's .npmrc),
// npm's default, then every PATH directory, since a global install only works
// from the command line once its bin directory is on PATH. Windows keeps global
// packages in <prefix>\node_modules beside the bin shims, other systems in
// <prefix>/lib/node_modules with the shims in <prefix>/bin.
func npmGlobalRuntimeRoots() []string {
	var prefixes []string
	for _, name := range []string{"NPM_CONFIG_PREFIX", "npm_config_prefix"} {
		if value := strings.TrimSpace(os.Getenv(name)); value != "" {
			prefixes = append(prefixes, value)
		}
	}
	userConfig := strings.TrimSpace(os.Getenv("NPM_CONFIG_USERCONFIG"))
	if userConfig == "" {
		if home, err := os.UserHomeDir(); err == nil {
			userConfig = filepath.Join(home, ".npmrc")
		}
	}
	if prefix := npmrcPrefix(userConfig); prefix != "" {
		prefixes = append(prefixes, prefix)
	}
	if runtime.GOOS == "windows" {
		if appData := os.Getenv("APPDATA"); appData != "" {
			prefixes = append(prefixes, filepath.Join(appData, "npm"))
		}
	} else {
		prefixes = append(prefixes, "/usr/local", "/opt/homebrew")
	}
	roots := make([]string, 0, len(prefixes))
	for _, prefix := range prefixes {
		if runtime.GOOS == "windows" {
			roots = append(roots, prefix)
		} else {
			roots = append(roots, filepath.Join(prefix, "lib"))
		}
	}
	for _, bin := range filepath.SplitList(os.Getenv("PATH")) {
		bin = strings.Trim(strings.TrimSpace(bin), `"`)
		// A network share on PATH can stall a stat for seconds when its host is
		// unreachable, and a global npm prefix there is not worth a slow launch.
		if bin == "" || !filepath.IsAbs(bin) || strings.HasPrefix(bin, `\\`) || strings.HasPrefix(bin, "//") {
			continue
		}
		if runtime.GOOS == "windows" {
			roots = append(roots, bin)
		} else {
			roots = append(roots, filepath.Join(filepath.Dir(bin), "lib"))
		}
	}
	return roots
}

// npmrcPrefix reads the prefix setting of one npmrc file and expands the
// ${NAME} references npm expands there.
func npmrcPrefix(path string) string {
	if path == "" {
		return ""
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok || strings.TrimSpace(key) != "prefix" {
			continue
		}
		value = strings.Trim(strings.TrimSpace(value), `"'`)
		return strings.TrimSpace(os.Expand(value, os.Getenv))
	}
	return ""
}

// startupRuntimeDir picks a complete runtime when neither -runtime nor
// DSH_MYGO_RUNTIME names one: the packaged copy, a verified download, a saved
// preference, then another installed DSH. Broken copies never mask a usable one.
func (a *desktop) startupRuntimeDir(exeDir string) string {
	// A kernel packed beside the executable wins: that install shipped one.
	if dir := packagedRuntimeFor(exeDir); dir != "" {
		return dir
	}
	target := runtimeTarget()
	// A kernel this shell downloaded earlier is reused before anything else.
	if dir := newestInstalledRuntimeSlot(a.stateDir, target); dir != "" {
		return dir
	}
	a.loadClientPreferences()
	if preferred := a.settings.runtimeDirPreference; preferred != "" && usableRuntimeDir(preferred, target) {
		return preferred
	}
	// Any kernel already installed on the machine is reused as-is; only a shell
	// that finds none asks the channel for one.
	return discoverRuntime()
}

// packagedRuntimeFor reports the runtime a release bundle ships beside its
// executable. Only a directory carrying the packager's mygo-runtime.json and
// holding every package its modules import counts; a partial copy is skipped so
// the shell falls through to a complete runtime instead of dying in the plugin
// phase.
func packagedRuntimeFor(exeDir string) string {
	if exeDir == "" {
		return ""
	}
	for _, dir := range []string{filepath.Join(exeDir, "runtime"), filepath.Join(exeDir, "..", "Resources", "runtime")} {
		if usableRuntimeDir(dir, runtimeTarget()) {
			return filepath.Clean(dir)
		}
	}
	return ""
}

// runtimeNodeFor returns the Node a staged kernel ships. A desktop-only install
// keeps its runtime outside the installation, so discoverNode cannot see it and
// would fall back to a system Node or none at all.
func runtimeNodeFor(runtimeDir string) string {
	if runtimeDir == "" {
		return ""
	}
	candidates := []string{filepath.Join(runtimeDir, "node", "bin", "node.exe")}
	if runtime.GOOS != "windows" {
		candidates = append(candidates, filepath.Join(runtimeDir, "node", "bin", "node"))
	}
	for _, candidate := range candidates {
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate
		}
	}
	return ""
}

func (a *desktop) activate() {
	if a.window.IsMinimized() {
		a.window.Restore()
	}
	a.window.Show()
	a.window.Focus()
}
