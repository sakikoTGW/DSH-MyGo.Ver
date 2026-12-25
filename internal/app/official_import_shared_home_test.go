package app

import (
	"os"
	"path/filepath"
	"testing"

	"dsh-mygo/internal/host/dsh"
)

// TestEnsureIsolatedHomeAcceptsSharedHome is the import pre-step: before copying
// sessions the importer marks the target home as MyGo-owned. With one shared home
// the target is no longer empty, so the marker must carry it.
func TestEnsureIsolatedHomeAcceptsSharedHome(t *testing.T) {
	state := t.TempDir()
	prepareSharedRuntimeHome(state)
	home := sharedRuntimeHome(state)
	// Existing sessions make the home non-empty, exactly like a real install.
	if err := os.MkdirAll(filepath.Join(home, "sessions", "--E-existing--", "session-1"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := dsh.EnsureIsolatedHome(home); err != nil {
		t.Fatalf("EnsureIsolatedHome rejected the shared home: %v", err)
	}
}
