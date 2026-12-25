package dsh

import (
	"os"
	"path/filepath"
	"testing"
)

// TestEnsureIsolatedHomeMarksAnEmptyDirectory covers the case that broke the
// import end to end: a caller created the home itself and wrote sessions into
// it, and the Host then refused to start because the directory was non-empty
// and unmarked. The exported helper exists so a caller never has to.
func TestEnsureIsolatedHomeMarksAnEmptyDirectory(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "project-home")
	if err := EnsureIsolatedHome(dir); err != nil {
		t.Fatalf("EnsureIsolatedHome: %v", err)
	}
	marker, err := os.ReadFile(filepath.Join(dir, ".dsh-mygo-owned"))
	if err != nil {
		t.Fatalf("read marker: %v", err)
	}
	if got, want := string(marker), "dsh-mygo-isolated-state-v1\n"; got != want {
		t.Fatalf("marker = %q, want %q", got, want)
	}
	for _, child := range []string{"appdata", "config", "data", "cache", "agents"} {
		if info, err := os.Stat(filepath.Join(dir, child)); err != nil || !info.IsDir() {
			t.Fatalf("child %q: %v", child, err)
		}
	}
	// Idempotent: the Host runs the same preparation when it starts.
	if err := EnsureIsolatedHome(dir); err != nil {
		t.Fatalf("second EnsureIsolatedHome: %v", err)
	}
}

func TestEnsureIsolatedHomeStillRefusesAForeignDirectory(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "stranger.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := EnsureIsolatedHome(dir); err == nil {
		t.Fatal("an unmarked non-empty directory must be refused")
	}
}
