package app

import (
	"os"
	"path/filepath"
	"testing"
)

// TestRuntimeStateDirIsShared pins the default: every workspace resolves to one
// DSH data directory, so switching workspaces never restarts the kernel.
func TestRuntimeStateDirIsShared(t *testing.T) {
	state := t.TempDir()
	first := runtimeStateDir(state, `E:\project-one`)
	second := runtimeStateDir(state, `E:\project-two`)
	if first != second {
		t.Fatalf("workspaces resolved to different homes:\n  %s\n  %s", first, second)
	}
	if want := filepath.Join(state, "home"); first != want {
		t.Fatalf("shared home = %q, want %q", first, want)
	}
}

// TestPrepareSharedRuntimeHomeMovesLegacySessions proves the one-time move: the
// sessions of an old per-workspace home become visible in the shared home, the
// directory is marked as Host-owned, and a second launch does not move anything
// again.
func TestPrepareSharedRuntimeHomeMovesLegacySessions(t *testing.T) {
	state := t.TempDir()
	log := filepath.Join(state, "runtimes", "0123456789abcdef", "sessions", "--E-legacy-project--", "session-1", "session.v4.jsonl.zstd")
	if err := os.MkdirAll(filepath.Dir(log), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(log, []byte("log body"), 0o600); err != nil {
		t.Fatal(err)
	}

	prepareSharedRuntimeHome(state)

	moved := filepath.Join(sharedRuntimeHome(state), "sessions", "--E-legacy-project--", "session-1", "session.v4.jsonl.zstd")
	body, err := os.ReadFile(moved)
	if err != nil {
		t.Fatalf("legacy session did not reach the shared home: %v", err)
	}
	if string(body) != "log body" {
		t.Fatalf("moved session body = %q", body)
	}
	if _, err := os.Stat(filepath.Join(sharedRuntimeHome(state), ownedMarker)); err != nil {
		t.Fatalf("shared home is not marked as Host-owned: %v", err)
	}
	if _, err := os.Stat(filepath.Join(sharedRuntimeHome(state), sharedHomeMarker)); err != nil {
		t.Fatalf("migration marker is missing: %v", err)
	}

	// A second launch must leave the shared copy alone.
	prepareSharedRuntimeHome(state)
	if body, err := os.ReadFile(moved); err != nil || string(body) != "log body" {
		t.Fatalf("second launch changed the migrated session: %v", err)
	}
}

// TestPrepareSharedRuntimeHomeKeepsExistingCopy covers a shared home that already
// holds a workspace: the legacy directory must not overwrite it.
func TestPrepareSharedRuntimeHomeKeepsExistingCopy(t *testing.T) {
	state := t.TempDir()
	shared := filepath.Join(sharedRuntimeHome(state), "sessions", "--E-project--", "session-1", "session.v4.jsonl.zstd")
	if err := os.MkdirAll(filepath.Dir(shared), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(shared, []byte("shared copy"), 0o600); err != nil {
		t.Fatal(err)
	}
	legacy := filepath.Join(state, "runtimes", "abcdef", "sessions", "--E-project--", "session-1", "session.v4.jsonl.zstd")
	if err := os.MkdirAll(filepath.Dir(legacy), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(legacy, []byte("legacy copy"), 0o600); err != nil {
		t.Fatal(err)
	}

	prepareSharedRuntimeHome(state)

	body, err := os.ReadFile(shared)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "shared copy" {
		t.Fatalf("migration replaced the shared copy: %q", body)
	}
}
