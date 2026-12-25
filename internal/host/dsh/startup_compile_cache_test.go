package dsh

import (
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func environmentValue(env []string, name string) (string, bool) {
	for _, item := range env {
		key, value, ok := strings.Cut(item, "=")
		if ok && strings.EqualFold(key, name) {
			return value, true
		}
	}
	return "", false
}

// TestChildEnvironmentSetsNodeCompileCache pins the cache location the child
// gets: the state home owns it when no management home exists.
func TestChildEnvironmentSetsNodeCompileCache(t *testing.T) {
	state := t.TempDir()
	env := childEnvironment(Config{StateDir: state})
	value, ok := environmentValue(env, "NODE_COMPILE_CACHE")
	if !ok {
		t.Fatal("NODE_COMPILE_CACHE is missing from the child environment")
	}
	want := filepath.Join(state, "cache", "node-compile")
	if value != want {
		t.Fatalf("NODE_COMPILE_CACHE = %q, want %q", value, want)
	}
	if info, err := os.Stat(want); err != nil || !info.IsDir() {
		t.Fatalf("compile cache directory was not created: %v", err)
	}
}

// TestChildEnvironmentPrefersManagementCompileCache covers the desktop layout:
// both planes booted on the same machine share one management cache directory.
func TestChildEnvironmentPrefersManagementCompileCache(t *testing.T) {
	state, management := t.TempDir(), t.TempDir()
	env := childEnvironment(Config{StateDir: state, ManagementStateDir: management})
	want := filepath.Join(management, "cache", "node-compile")
	if value, _ := environmentValue(env, "NODE_COMPILE_CACHE"); value != want {
		t.Fatalf("NODE_COMPILE_CACHE = %q, want the management path %q", value, want)
	}
	if _, ok := environmentValue(env, "NODE_DISABLE_COMPILE_CACHE"); ok {
		t.Fatal("NODE_DISABLE_COMPILE_CACHE must not be set")
	}
}

// TestChildEnvironmentDropsAmbientCompileCache keeps the shell's own Node cache
// out of the runtime: the child only ever sees the directory this process chose.
func TestChildEnvironmentDropsAmbientCompileCache(t *testing.T) {
	t.Setenv("NODE_COMPILE_CACHE", filepath.Join(t.TempDir(), "ambient"))
	t.Setenv("NODE_DISABLE_COMPILE_CACHE", "1")
	state := t.TempDir()
	env := childEnvironment(Config{StateDir: state})
	value, ok := environmentValue(env, "NODE_COMPILE_CACHE")
	want := filepath.Join(state, "cache", "node-compile")
	if !ok || value != want {
		t.Fatalf("NODE_COMPILE_CACHE = %q (present=%v), want %q", value, ok, want)
	}
	if _, ok := environmentValue(env, "NODE_DISABLE_COMPILE_CACHE"); ok {
		t.Fatal("NODE_DISABLE_COMPILE_CACHE must not be inherited")
	}
}

func TestChildEnvironmentUnifiedWindowsSkipsNodeCompileCache(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows unified desktop cache policy")
	}
	cfg := Config{Unified: true, StateDir: t.TempDir(), ManagementStateDir: t.TempDir()}
	cache := filepath.Join(cfg.ManagementStateDir, "cache", "node-compile")
	checkEnvironment := func() {
		t.Helper()
		env := childEnvironment(cfg)
		for _, name := range []string{"NODE_COMPILE_CACHE", "NODE_DISABLE_COMPILE_CACHE"} {
			if value, ok := environmentValue(env, name); ok {
				t.Errorf("unified Host must omit %s, got %q", name, value)
			}
		}
	}

	checkEnvironment()
	for _, dir := range []string{cache, filepath.Join(cfg.StateDir, "cache", "node-compile")} {
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Fatalf("expected no compile cache at %s, stat error = %v", dir, err)
		}
	}

	// A previous desktop version may have left a cache in the shared home.
	if err := os.MkdirAll(cache, 0o700); err != nil {
		t.Fatal(err)
	}
	entry := filepath.Join(cache, "existing-entry")
	if err := os.WriteFile(entry, []byte("preserve"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NODE_COMPILE_CACHE", filepath.Join(t.TempDir(), "ambient"))
	t.Setenv("NODE_DISABLE_COMPILE_CACHE", "1")
	checkEnvironment()
	if got, err := os.ReadFile(entry); err != nil || string(got) != "preserve" {
		t.Fatalf("existing compile cache entry changed: contents = %q, err = %v", got, err)
	}
}

// TestNodeCompileCacheSurvivesRestart runs the real Node child twice with the
// environment this package builds: the first run must write compile artifacts,
// the second must read the module again without failing, and a changed fixture
// must be recompiled rather than served from a stale entry.
func TestNodeCompileCacheSurvivesRestart(t *testing.T) {
	node := findNodeBinary()
	if node == "" {
		t.Skip("node is not available on PATH or in the usual install locations")
	}
	state, fixture := t.TempDir(), t.TempDir()
	writeFixture := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(fixture, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeFixture("mod.mjs", "export const value = 41 + 1\n")
	writeFixture("main.mjs", "import { value } from './mod.mjs'\nconsole.log('value', value)\n")
	env := childEnvironment(Config{
		StateDir:         state,
		NodePath:         node,
		RuntimeRoot:      fixture,
		WorkingDirectory: fixture,
	})
	run := func() string {
		t.Helper()
		cmd := exec.Command(node, filepath.Join(fixture, "main.mjs"))
		cmd.Dir = fixture
		cmd.Env = env
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("node run failed: %v\n%s", err, out)
		}
		return strings.TrimSpace(string(out))
	}

	if got := run(); got != "value 42" {
		t.Fatalf("first run = %q, want value 42", got)
	}
	cacheDir := filepath.Join(state, "cache", "node-compile")
	if files := countCacheFiles(t, cacheDir); files == 0 {
		t.Fatalf("the first run wrote no compile cache files under %s", cacheDir)
	}
	if got := run(); got != "value 42" {
		t.Fatalf("second run = %q, want the same output from the cached build", got)
	}
	writeFixture("mod.mjs", "export const value = 7\n")
	if got := run(); got != "value 7" {
		t.Fatalf("changed fixture = %q, want value 7 (a stale cache entry was served)", got)
	}
}

func countCacheFiles(t *testing.T, dir string) int {
	t.Helper()
	count := 0
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if !entry.IsDir() {
			count++
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", dir, err)
	}
	return count
}

// TestNodeFlushCompileCacheWritesWhileWarm proves the API the bridge relies on:
// with NODE_COMPILE_CACHE set, flushing inside a live process writes cache
// entries before exit instead of leaving them to teardown.
func TestNodeFlushCompileCacheWritesWhileWarm(t *testing.T) {
	node := findNodeBinary()
	if node == "" {
		t.Skip("node is not available")
	}
	dir := startupTestDir(t)
	fixture := filepath.Join(dir, "mod.mjs")
	if err := os.WriteFile(fixture, []byte("export const value = 42\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cacheDir := filepath.Join(dir, "cache")
	script := filepath.Join(dir, "flush.mjs")
	body := `import { flushCompileCache } from "node:module";
import { readdirSync } from "node:fs";
await import("./mod.mjs");
if (typeof flushCompileCache !== "function") { console.log("flush-api-missing"); process.exit(0); }
flushCompileCache();
const entries = readdirSync(process.env.NODE_COMPILE_CACHE, { recursive: true, withFileTypes: true })
  .filter(entry => entry.isFile()).length;
console.log("cache-entries", entries);
`
	if err := os.WriteFile(script, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(node, script)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "NODE_COMPILE_CACHE="+cacheDir)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node flush run: %v\n%s", err, out)
	}
	text := string(out)
	if strings.Contains(text, "flush-api-missing") {
		t.Skip("this Node has no flushCompileCache")
	}
	if !strings.Contains(text, "cache-entries") {
		t.Fatalf("flush run printed %q, want a cache-entries line", text)
	}
	var entries int
	if _, err := fmt.Sscanf(strings.TrimSpace(strings.Split(text, "\n")[0]), "cache-entries %d", &entries); err != nil || entries == 0 {
		t.Fatalf("flushing while warm wrote no cache entries: %q", text)
	}
}

// findNodeBinary locates the Node the runtime would use: PATH first, then the
// Windows and Unix install locations a developer machine has.
func findNodeBinary() string {
	if node, err := exec.LookPath("node"); err == nil {
		return node
	}
	candidates := []string{
		`C:\Program Files\nodejs\node.exe`,
		`C:\Program Files (x86)\nodejs\node.exe`,
		"/usr/local/bin/node",
		"/usr/bin/node",
		"/opt/homebrew/bin/node",
	}
	for _, candidate := range candidates {
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate
		}
	}
	return ""
}
