package app

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestSaveSessionExportAtomicallyCopiesAndReplacesDestination(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "source.zip")
	destination := filepath.Join(dir, "chosen.zip")
	if err := os.WriteFile(source, []byte("new complete archive"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(destination, []byte("previous archive"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := saveExportAtomically(source, destination, io.Copy, replaceOfficialShortcutFile); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(destination)
	if err != nil || string(got) != "new complete archive" {
		t.Fatalf("destination = %q, err=%v", got, err)
	}
	assertNoExportTemps(t, dir)
}

func TestSaveSessionExportAtomicallyLeavesDestinationUntouchedOnCopyFailure(t *testing.T) {
	for _, existing := range []bool{false, true} {
		name := "new destination"
		if existing {
			name = "existing destination"
		}
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			source := filepath.Join(dir, "source.zip")
			destination := filepath.Join(dir, "chosen.zip")
			if err := os.WriteFile(source, []byte("complete archive"), 0o600); err != nil {
				t.Fatal(err)
			}
			if existing {
				if err := os.WriteFile(destination, []byte("previous archive"), 0o600); err != nil {
					t.Fatal(err)
				}
			}

			copyFailure := errors.New("simulated disk write failure")
			partialCopy := func(dst io.Writer, src io.Reader) (int64, error) {
				_, _ = io.CopyN(dst, src, 3)
				return 3, copyFailure
			}
			err := saveExportAtomically(source, destination, partialCopy, replaceOfficialShortcutFile)
			if !errors.Is(err, copyFailure) {
				t.Fatalf("copy failure = %v", err)
			}
			if existing {
				got, readErr := os.ReadFile(destination)
				if readErr != nil || string(got) != "previous archive" {
					t.Fatalf("previous destination = %q, err=%v", got, readErr)
				}
			} else if _, statErr := os.Stat(destination); !os.IsNotExist(statErr) {
				t.Fatalf("failed export left a destination: %v", statErr)
			}
			assertNoExportTemps(t, dir)
		})
	}
}

func TestSaveSessionExportAtomicallyLeavesDestinationUntouchedOnReplaceFailure(t *testing.T) {
	for _, existing := range []bool{false, true} {
		name := "new destination"
		if existing {
			name = "existing destination"
		}
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			source := filepath.Join(dir, "source.zip")
			destination := filepath.Join(dir, "chosen.zip")
			if err := os.WriteFile(source, []byte("complete archive"), 0o600); err != nil {
				t.Fatal(err)
			}
			if existing {
				if err := os.WriteFile(destination, []byte("previous archive"), 0o600); err != nil {
					t.Fatal(err)
				}
			}

			replaceFailure := errors.New("simulated replacement failure")
			err := saveExportAtomically(source, destination, io.Copy, func(string, string) error { return replaceFailure })
			if !errors.Is(err, replaceFailure) {
				t.Fatalf("replace failure = %v", err)
			}
			if existing {
				got, readErr := os.ReadFile(destination)
				if readErr != nil || string(got) != "previous archive" {
					t.Fatalf("previous destination = %q, err=%v", got, readErr)
				}
			} else if _, statErr := os.Stat(destination); !os.IsNotExist(statErr) {
				t.Fatalf("failed export left a destination: %v", statErr)
			}
			assertNoExportTemps(t, dir)
		})
	}
}

func assertNoExportTemps(t *testing.T, dir string) {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(dir, ".dsh-export-*.tmp"))
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != 0 {
		t.Fatalf("temporary export files remain: %v", matches)
	}
}

func TestSaveSessionExportAtomicallyPreservesChosenSourceFile(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "session-export.zip")
	contents := []byte("complete archive")
	if err := os.WriteFile(source, contents, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := saveExportAtomically(source, source, io.Copy, replaceOfficialShortcutFile); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(source)
	if err != nil || string(got) != string(contents) {
		t.Fatalf("chosen source = %q, err=%v", got, err)
	}
}

func TestRemoveStagedSessionExportPreservesChosenSameFile(t *testing.T) {
	dir := t.TempDir()
	staged := filepath.Join(dir, "session-export.zip")
	contents := []byte("session log archive")
	if err := os.WriteFile(staged, contents, 0o600); err != nil {
		t.Fatal(err)
	}

	removeStagedSessionExport(staged, staged)

	got, err := os.ReadFile(staged)
	if err != nil {
		t.Fatalf("chosen export was removed: %v", err)
	}
	if string(got) != string(contents) {
		t.Fatalf("chosen export contents = %q, want %q", got, contents)
	}
}

func TestRemoveStagedSessionExportRemovesTemporaryAfterSeparateSave(t *testing.T) {
	dir := t.TempDir()
	staged := filepath.Join(dir, "session-export.zip")
	saved := filepath.Join(dir, "saved-session.zip")
	if err := os.WriteFile(staged, []byte("archive"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(saved, []byte("archive"), 0o600); err != nil {
		t.Fatal(err)
	}

	removeStagedSessionExport(staged, saved)

	if _, err := os.Stat(staged); !os.IsNotExist(err) {
		t.Fatalf("temporary export still exists: %v", err)
	}
	if _, err := os.Stat(saved); err != nil {
		t.Fatalf("saved export was removed: %v", err)
	}
}
