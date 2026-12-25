package dsh

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// writeBridgeFixture writes a Node bridge stand-in whose body drives the
// protocol directly.
func writeBridgeFixture(t *testing.T, body string) string {
	t.Helper()
	dir := startupTestDir(t)
	script := filepath.Join(dir, "bridge-fixture.mjs")
	header := "function emit(value) { process.stdout.write(JSON.stringify(value) + \"\\n\"); }\n"
	if err := os.WriteFile(script, []byte(header+body), 0o644); err != nil {
		t.Fatal(err)
	}
	return script
}

// startupTestConfig builds a Config with a fake installed runtime and an
// explicit bridge path, so New() runs the real process/protocol path without a
// full DSH install.
func startupTestConfig(t *testing.T, script string) Config {
	t.Helper()
	runtimeRoot := startupTestDir(t)
	libDir := filepath.Join(runtimeRoot, "node_modules", "@deepseek-ai", "dsh", "lib")
	if err := os.MkdirAll(libDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(libDir, "profile-boot.js"), []byte(""), 0o600); err != nil {
		t.Fatal(err)
	}
	return Config{
		NodePath:         findNodeBinary(),
		RuntimeRoot:      runtimeRoot,
		BridgePath:       script,
		StateDir:         startupTestDir(t),
		WorkingDirectory: startupTestDir(t),
	}
}

func readStartupSummary(t *testing.T, stateDir string) startupSummary {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(stateDir, "adapter", "startup.json"))
	if err != nil {
		t.Fatalf("read startup.json: %v", err)
	}
	var summary startupSummary
	if err := json.Unmarshal(data, &summary); err != nil {
		t.Fatalf("decode startup.json: %v", err)
	}
	return summary
}

// TestNewStartupProgressCancel covers the diagnostic path end to end: a real
// Node fixture reports a phase, the progress callback cancels the context (no
// sleep), and the returned error keeps errors.Is(context.Canceled) while naming
// the phase, the elapsed time, and the bridge's stderr tail.
func TestNewStartupProgressCancel(t *testing.T) {
	node := findNodeBinary()
	if node == "" {
		t.Skip("node is not available")
	}
	script := writeBridgeFixture(t, `
emit({ kind: "startup", phase: "bootstrap" });
process.stderr.write("fixture-holding-in-profile\n");
emit({ kind: "startup", phase: "profile" });
setInterval(() => {}, 1000);
`)
	cfg := startupTestConfig(t, script)
	cfg.NodePath = node
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var mu sync.Mutex
	var phases []string
	cfg.OnStartup = func(progress StartupProgress) {
		mu.Lock()
		phases = append(phases, progress.Phase)
		mu.Unlock()
		if progress.Phase == "profile" {
			cancel()
		}
	}
	client, err := New(ctx, cfg)
	if client != nil {
		t.Fatalf("New returned a client after cancellation: %+v", client)
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("errors.Is(err, context.Canceled) = false: %v", err)
	}
	for _, want := range []string{"profile", "fixture-holding-in-profile"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error %q does not mention %q", err, want)
		}
	}
	mu.Lock()
	got := append([]string(nil), phases...)
	mu.Unlock()
	if len(got) < 2 || got[0] != "bootstrap" || got[1] != "profile" {
		t.Fatalf("phases = %v, want bootstrap then profile", got)
	}
	summary := readStartupSummary(t, cfg.StateDir)
	if summary.Success {
		t.Fatalf("summary = %+v, want a failed startup", summary)
	}
	if summary.Phase != "profile" || summary.Error == "" {
		t.Fatalf("summary = %+v, want phase profile with an error", summary)
	}
}

// TestNewReadyFromFixture keeps the handshake meaning: only a real ready line
// completes New, and the summary records success.
func TestNewReadyFromFixture(t *testing.T) {
	node := findNodeBinary()
	if node == "" {
		t.Skip("node is not available")
	}
	script := writeBridgeFixture(t, `
emit({ kind: "startup", phase: "bootstrap" });
emit({ kind: "ready", moduleRelease: { version: "fixture", commit: "test" } });
process.stdin.resume();
process.stdin.on("data", () => process.exit(0));
`)
	cfg := startupTestConfig(t, script)
	cfg.NodePath = node
	client, err := New(context.Background(), cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if client == nil {
		t.Fatal("New returned no client after ready")
	}
	summary := readStartupSummary(t, cfg.StateDir)
	if !summary.Success || summary.Phase != "ready" {
		t.Fatalf("summary = %+v, want success in ready", summary)
	}
	if err := client.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}

func TestNewReadyPersistsOnlyKnownStartupTimings(t *testing.T) {
	script := writeBridgeFixture(t, `
emit({
  kind: "ready",
  moduleRelease: { version: "fixture", commit: "test" },
  startupMs: {
    bootstrap: 3, profile: 8, plugins: 17, history: 32, administration: 33,
    services: 36, extensions: 41, flush: 42, unknown: 44, ready: 45
  }
});
process.stdin.resume();
process.stdin.on("data", () => process.exit(0));
`)
	cfg := startupTestConfig(t, script)
	if cfg.NodePath == "" {
		t.Skip("node is not available")
	}
	client, err := New(context.Background(), cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if client == nil {
		t.Fatal("New returned no client after ready")
	}
	t.Cleanup(func() {
		if err := client.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})
	summary := readStartupSummary(t, cfg.StateDir)
	want := map[string]int64{
		"bootstrap": 3, "profile": 8, "plugins": 17, "history": 32, "administration": 33,
		"services": 36, "extensions": 41, "flush": 42, "ready": 45,
	}
	if !maps.Equal(summary.StartupMs, want) {
		t.Fatalf("startupMs = %v, want only %v", summary.StartupMs, want)
	}
}

// TestNewUnknownEventDoesNotReady proves an unrecognized protocol line is not a
// handshake: the fixture never sends ready, so New must fail once the progress
// callback cancels, and the last phase stays at the reported startup phase.
func TestNewUnknownEventDoesNotReady(t *testing.T) {
	node := findNodeBinary()
	if node == "" {
		t.Skip("node is not available")
	}
	script := writeBridgeFixture(t, `
emit({ kind: "noise", phase: "plugins" });
emit({ kind: "startup", phase: "bootstrap" });
process.stderr.write("unknown-event-hold\n");
setInterval(() => {}, 1000);
`)
	cfg := startupTestConfig(t, script)
	cfg.NodePath = node
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cfg.OnStartup = func(progress StartupProgress) {
		if progress.Phase == "bootstrap" {
			cancel()
		}
	}
	client, err := New(ctx, cfg)
	if client != nil {
		t.Fatal("an unknown event completed the handshake")
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("errors.Is(err, context.Canceled) = false: %v", err)
	}
	if !strings.Contains(err.Error(), "bootstrap") {
		t.Fatalf("error %q does not name the last phase", err)
	}
	if strings.Contains(err.Error(), "phase plugins") {
		t.Fatalf("the unknown event advanced the phase: %v", err)
	}
}

// TestStartupSummaryPersistenceFailureDoesNotBlock makes the adapter path a file
// so the summary cannot be written, and asserts the runtime still starts.
func TestStartupSummaryPersistenceFailureDoesNotBlock(t *testing.T) {
	node := findNodeBinary()
	if node == "" {
		t.Skip("node is not available")
	}
	script := writeBridgeFixture(t, `
emit({ kind: "ready", moduleRelease: { version: "fixture", commit: "test" } });
process.stdin.resume();
process.stdin.on("data", () => process.exit(0));
`)
	cfg := startupTestConfig(t, script)
	cfg.NodePath = node
	marker := filepath.Join(cfg.StateDir, ".dsh-mygo-owned")
	if err := os.WriteFile(marker, []byte("dsh-mygo-isolated-state-v1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfg.StateDir, "adapter"), []byte("not a directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	client, err := New(context.Background(), cfg)
	if err != nil {
		t.Fatalf("a summary write failure blocked startup: %v", err)
	}
	if client == nil {
		t.Fatal("New returned no client")
	}
	_ = client.Close()
	if _, err := os.Stat(filepath.Join(cfg.StateDir, "adapter", "startup.json")); !os.IsNotExist(err) {
		t.Fatalf("startup.json unexpectedly exists: %v", err)
	}
}

// startupTestDir creates a directory whose cleanup tolerates a killed Node still
// holding a handle for a moment; t.TempDir fails the test when that happens.
func startupTestDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "dsh-startup-test-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}
