package app

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSharedHomeUpgradeRepairsAttachmentsAfterSessionsMoved(t *testing.T) {
	state := t.TempDir()
	shared := sharedRuntimeHome(state)
	legacy := filepath.Join(state, "runtimes", "old-workspace")
	write := func(path, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(shared, sharedHomeMarker), "1\n")
	log := filepath.Join(shared, "sessions", "--E-project--", "existing", "session.v4.jsonl")
	write(log, "shared conversation continued here\n")
	paths := []string{
		filepath.Join("attachments", "v1", "objects", "ab", "image"),
		filepath.Join("attachments", "v1", "file-objects", "cd", "file"),
		filepath.Join("attachments", "v1", "files", "cd", "file", "report.txt"),
	}
	for _, path := range paths {
		write(filepath.Join(legacy, path), "original attachment")
	}
	// An old attachment copy is not allowed to replace a file already here.
	write(filepath.Join(shared, paths[1]), "existing object")
	prepareSharedRuntimeHome(state)
	for _, path := range paths {
		want := "original attachment"
		if path == paths[1] {
			want = "existing object"
		}
		if body, err := os.ReadFile(filepath.Join(shared, path)); err != nil || string(body) != want {
			t.Fatalf("%s: %q, %v", path, body, err)
		}
	}
	if body, err := os.ReadFile(log); err != nil || string(body) != "shared conversation continued here\n" {
		t.Fatalf("live history changed: %q, %v", body, err)
	}
	if body, err := os.ReadFile(filepath.Join(shared, sharedHomeMarker)); err != nil || string(body) != sharedHomeMarkerBody {
		t.Fatalf("upgrade not marked complete: %q, %v", body, err)
	}
	prepareSharedRuntimeHome(state)
	if body, err := os.ReadFile(filepath.Join(shared, paths[1])); err != nil || string(body) != "existing object" {
		t.Fatalf("repeat changed target: %q, %v", body, err)
	}
}

func TestSharedHomeMigrationMergesMissingSessionsInExistingWorkspace(t *testing.T) {
	state := t.TempDir()
	shared := sharedRuntimeHome(state)
	write := func(path, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	current := filepath.Join(shared, "sessions", "--E-project--", "existing", "session.v4.jsonl")
	root := filepath.Join(state, "runtimes", "old-workspace", "sessions", "--E-project--")
	write(current, "current history")
	write(filepath.Join(root, "existing", "session.v4.jsonl"), "old history")
	write(filepath.Join(root, "missing", "session.v4.jsonl"), "missing history")
	prepareSharedRuntimeHome(state)
	if got, err := os.ReadFile(current); err != nil || string(got) != "current history" {
		t.Fatalf("overwrote current session: %q %v", got, err)
	}
	if got, err := os.ReadFile(filepath.Join(shared, "sessions", "--E-project--", "missing", "session.v4.jsonl")); err != nil || string(got) != "missing history" {
		t.Fatalf("missing session omitted: %q %v", got, err)
	}
}

func TestSharedHomeFailedAttachmentCopyLeavesMigrationRetryable(t *testing.T) {
	state := t.TempDir()
	shared := sharedRuntimeHome(state)
	source := filepath.Join(state, "runtimes", "old-workspace", "attachments", "v1", "objects", "ab", "image")
	target := filepath.Join(shared, "attachments", "v1", "objects", "ab", "image")
	if err := os.MkdirAll(filepath.Dir(source), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(source, []byte("original image"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(target, 0700); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(shared, sharedHomeMarker)
	if err := os.WriteFile(marker, []byte("1\n"), 0600); err != nil {
		t.Fatal(err)
	}
	prepareSharedRuntimeHome(state)
	if body, err := os.ReadFile(marker); err != nil || string(body) != "1\n" {
		t.Fatalf("failed copy incorrectly completed migration: %q %v", body, err)
	}
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	prepareSharedRuntimeHome(state)
	if body, err := os.ReadFile(target); err != nil || string(body) != "original image" {
		t.Fatalf("retry did not repair image: %q %v", body, err)
	}
	if body, err := os.ReadFile(marker); err != nil || string(body) != sharedHomeMarkerBody {
		t.Fatalf("retry not completed: %q %v", body, err)
	}
}
