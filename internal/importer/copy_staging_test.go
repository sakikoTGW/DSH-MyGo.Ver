package importer

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCopyPreservesAttachmentAliasNamedLikeStaging(t *testing.T) {
	for _, kind := range []string{"file", "directory", "hardlink"} {
		t.Run(kind, func(t *testing.T) {
			source := t.TempDir()
			target := t.TempDir()
			hash := strings.Repeat("b7", 32)
			sessionPath := filepath.Join(source, "sessions", "--E-Anonbot--", sessionA)
			logPath := filepath.Join(sessionPath, "session.v4.jsonl")
			writeFile(t, logPath, 0)
			log := `{"type":"session","version":4,"id":"` + sessionA + `","cwd":"E:\\Anonbot"}` + "\n" +
				`{"type":"user/message","data":{"attachments":["sha256:` + hash + `"]}}` + "\n"
			if err := os.WriteFile(logPath, []byte(log), 0o644); err != nil {
				t.Fatal(err)
			}

			alias := filepath.Join("attachments", "v1", "files", hash[:2], hash, "report.txt")
			writeFile(t, filepath.Join(source, alias), 0)
			if err := os.WriteFile(filepath.Join(source, alias), []byte("imported attachment"), 0o644); err != nil {
				t.Fatal(err)
			}
			destination := filepath.Join(target, alias)
			if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
				t.Fatal(err)
			}
			neighbour := destination + ".partial"
			var linked string
			switch kind {
			case "directory":
				if err := os.Mkdir(neighbour, 0o755); err != nil {
					t.Fatal(err)
				}
			case "hardlink":
				linked = filepath.Join(t.TempDir(), "keep.txt")
				if err := os.WriteFile(linked, []byte("existing attachment"), 0o644); err != nil {
					t.Fatal(err)
				}
				if err := os.Link(linked, neighbour); err != nil {
					t.Skipf("hardlink creation unavailable: %v", err)
				}
			default:
				if err := os.WriteFile(neighbour, []byte("existing attachment"), 0o644); err != nil {
					t.Fatal(err)
				}
			}

			item := Item{Home: source, CWD: `E:\Anonbot`, Session: Session{ID: sessionA, Dir: sessionPath, Log: logPath}}
			result, err := Copy(context.Background(), []Item{item}, target)
			if err != nil {
				t.Errorf("Copy failed because of an unrelated neighbour: %v", err)
			} else if result.Copied != 1 || result.MissingAttachments != 0 {
				t.Errorf("Copy result = %+v, want one session and an available attachment", result)
			}
			if kind == "directory" {
				if info, err := os.Stat(neighbour); err != nil || !info.IsDir() {
					t.Errorf("existing neighbouring directory was removed: info=%v err=%v", info, err)
				}
			} else if got, err := os.ReadFile(neighbour); err != nil || string(got) != "existing attachment" {
				t.Errorf("existing neighbouring attachment changed: got=%q err=%v", got, err)
			}
			if linked != "" {
				if got, err := os.ReadFile(linked); err != nil || string(got) != "existing attachment" {
					t.Errorf("hardlink target changed: got=%q err=%v", got, err)
				}
			}
			if got, err := os.ReadFile(destination); err != nil || string(got) != "imported attachment" {
				t.Errorf("imported attachment = %q, err=%v", got, err)
			}
			entries, err := os.ReadDir(filepath.Dir(destination))
			if err != nil {
				t.Fatal(err)
			}
			if len(entries) != 2 {
				t.Errorf("attachment directory has %d entries, want only the imported file and preserved neighbour", len(entries))
			}
		})
	}
}

func TestCopyFilePublishFailurePreservesExistingDirectory(t *testing.T) {
	source := filepath.Join(t.TempDir(), "source.txt")
	if err := os.WriteFile(source, []byte("imported attachment"), 0o644); err != nil {
		t.Fatal(err)
	}
	target := t.TempDir()
	destination := filepath.Join(target, "report.txt")
	marker := filepath.Join(destination, "keep.txt")
	writeFile(t, marker, 0)
	if err := os.WriteFile(marker, []byte("existing data"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := copyFile(source, destination); err == nil {
		t.Fatal("copying a file over an existing nonempty directory must fail")
	}
	if got, err := os.ReadFile(marker); err != nil || string(got) != "existing data" {
		t.Fatalf("existing target data changed: got=%q err=%v", got, err)
	}
	entries, err := os.ReadDir(target)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != filepath.Base(destination) {
		t.Fatalf("failed copy left unexpected entries: %v", entries)
	}
}
