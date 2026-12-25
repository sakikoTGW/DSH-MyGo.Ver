package app

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	uilocale "dsh-mygo/internal/ui/locale"
)

// A global `npm install -g @deepseek-ai/dsh` under a custom prefix, the layout
// a user reported as "RuntimeRoot must name the installed DSH project".
func TestDiscoveryFindsAGlobalNpmInstallUnderACustomPrefix(t *testing.T) {
	base := t.TempDir()
	prefix := filepath.Join(base, "npm_modules")
	root := prefix
	if runtime.GOOS != "windows" {
		root = filepath.Join(prefix, "lib")
	}
	writeTestFile(t, filepath.Join(root, "node_modules", "@deepseek-ai", "dsh", "lib", "profile-boot.js"), "")
	writeTestFile(t, filepath.Join(root, "node_modules", "@deepseek-ai", "dsh", "node_modules", "@deepseek-ai", "dsh-app-boot", "package.json"), "{}")
	npmrc := filepath.Join(base, ".npmrc")
	writeTestFile(t, npmrc, "registry=https://registry.npmmirror.com\nprefix=${MYGO_TEST_NPM_BASE}"+string(os.PathSeparator)+"npm_modules\n")
	t.Setenv("MYGO_TEST_NPM_BASE", base)
	t.Setenv("NPM_CONFIG_PREFIX", "")
	t.Setenv("npm_config_prefix", "")
	t.Setenv("NPM_CONFIG_USERCONFIG", npmrc)
	t.Setenv("APPDATA", filepath.Join(base, "appdata")) // keeps this machine's own npm out
	t.Setenv("PATH", "")

	roots := npmGlobalRuntimeRoots()
	if !slices.Contains(roots, root) {
		t.Fatalf("npm roots %q miss the .npmrc prefix %q", roots, root)
	}
	if got := firstInstalledRuntime(roots); got != root {
		t.Fatalf("firstInstalledRuntime = %q, want %q", got, root)
	}

	// The same install found through PATH when no npmrc names it.
	t.Setenv("NPM_CONFIG_USERCONFIG", filepath.Join(base, "missing-npmrc"))
	bin := prefix
	if runtime.GOOS != "windows" {
		bin = filepath.Join(prefix, "bin")
	}
	t.Setenv("PATH", strings.Join([]string{"relative-entry", `\\unreachable-host\share\bin`, bin}, string(os.PathListSeparator)))
	roots = npmGlobalRuntimeRoots()
	if !slices.Contains(roots, root) {
		t.Fatalf("npm roots %q miss the PATH install %q", roots, root)
	}
	for _, candidate := range roots {
		if strings.HasPrefix(candidate, `\\`) || strings.Contains(candidate, "relative-entry") {
			t.Fatalf("npm roots probe %q; a network share or relative PATH entry must be skipped", candidate)
		}
	}
	if runtime.GOOS == "windows" {
		if got := firstInstalledRuntime(roots); got != root {
			t.Fatalf("PATH discovery = %q, want %q", got, root)
		}
	}
}

func TestNpmrcPrefixReadsOnlyThePrefixKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".npmrc")
	writeTestFile(t, path, "; comment\nprefix-other=nope\n  prefix = \"D:\\npm-global\"  \r\ncache=x\n")
	if got := npmrcPrefix(path); got != `D:\npm-global` {
		t.Fatalf("npmrcPrefix = %q", got)
	}
	if got := npmrcPrefix(filepath.Join(t.TempDir(), "absent")); got != "" {
		t.Fatalf("missing npmrc gave %q", got)
	}
}

func TestMissingRuntimeTellsTheUserWhatToDownload(t *testing.T) {
	a := &desktop{}
	a.settings.locale = "zh"
	err := a.runtimeMissing()
	if err == nil {
		t.Fatal("a shell without a runtime reported none missing")
	}
	want := uilocale.DesktopText("zh", "runtimeMissing", desktopProductName)
	if got := hostStartFailureNotice(err); got != want {
		t.Fatalf("notice = %q, want %q", got, want)
	}
	if strings.Contains(hostStartFailureNotice(err), "RuntimeRoot") {
		t.Fatal("the notice still shows the developer error")
	}
	if got := hostStartFailureNotice(errors.New("dsh: boom")); got != "DSH 启动失败。dsh: boom" {
		t.Fatalf("other failures changed: %q", got)
	}
	a.runtimeDir = t.TempDir()
	if err := a.runtimeMissing(); err != nil {
		t.Fatalf("a configured runtime reported missing: %v", err)
	}
}
