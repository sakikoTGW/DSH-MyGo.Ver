package importer

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"
)

// Import owns the compatibility conversion, so its boundary is tested here: a
// log outside the target home is refused instead of rewritten.
func TestLowerCatalogFactsStaysInsideTheTargetHome(t *testing.T) {
	home := t.TempDir()
	outside := filepath.Join(t.TempDir(), "session-1", "session.v4.jsonl.zstd")
	writeCompatLog(t, outside)
	if _, err := LowerCatalogFacts(home, outside); err == nil {
		t.Fatal("a log outside the home was accepted")
	}
	if _, err := os.Stat(outside + ".before-mygo"); err == nil {
		t.Fatal("a backup was written outside the home")
	}
	if !strings.Contains(readFile(t, outside), "version") {
		t.Fatal("the outside log changed")
	}
}

// MakeReadable converts only the Sessions present in the home and reports how
// many logs it changed.
func TestMakeReadableConvertsCopiedSessions(t *testing.T) {
	home := t.TempDir()
	sessionDir := filepath.Join(home, "sessions", "--E-work--", "session-7")
	if err := os.MkdirAll(sessionDir, 0o700); err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(sessionDir, "session.v4.jsonl.zstd")
	writeCompatLog(t, logPath)
	if changed := MakeReadable(home, []string{"session-7", "session-missing"}); changed != 1 {
		t.Fatalf("changed = %d, want the one copied Session", changed)
	}
	if _, err := os.Stat(logPath + ".before-mygo"); err != nil {
		t.Fatalf("original log was not preserved: %v", err)
	}
	if second := MakeReadable(home, []string{"session-7"}); second != 0 {
		t.Fatalf("a second pass changed %d logs, want none", second)
	}
}

func TestMakeReadableConvertsPlainCopiedSessions(t *testing.T) {
	home := t.TempDir()
	sessionDir := filepath.Join(home, "sessions", "--E-work--", "session-plain")
	if err := os.MkdirAll(sessionDir, 0o700); err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(sessionDir, "session.v4.jsonl")
	original := []byte(strings.Join([]string{
		`{"type":"session","version":4,"id":"session-plain","createdAt":1,"cwd":"E:\\work","isSeeded":false,"delegationDepth":0}`,
		`{"type":"user/message","seq":0,"time":2,"data":{"id":"m1","role":"user","source":{"kind":"user"},"content":[{"type":"text","text":"保留历史"}]}}`,
		`{"type":"subagent/catalog","seq":1,"time":3,"data":{"version":3,"childId":"child-1","childCreatedAt":4,"mode":"continuable","label":"子任务","name":"lead"}}`,
	}, "\n") + "\n")
	if err := os.WriteFile(logPath, original, 0o600); err != nil {
		t.Fatal(err)
	}

	if changed := MakeReadable(home, []string{"session-plain"}); changed != 1 {
		t.Fatalf("changed = %d, want the uncompressed copied Session", changed)
	}
	backup, err := os.ReadFile(logPath + ".before-mygo")
	if err != nil {
		t.Fatalf("original JSONL backup missing: %v", err)
	}
	if !bytes.Equal(backup, original) {
		t.Fatal("the original uncompressed log was not preserved byte-for-byte")
	}
	migrated, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(migrated, []byte(`{"type":"session"`)) || !bytes.Contains(migrated, []byte(`"version":1`)) {
		t.Fatalf("migrated log is not readable plain JSONL: %q", migrated)
	}
}

func writeCompatLog(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	var compressed bytes.Buffer
	for _, row := range []string{
		`{"type":"session","version":4,"id":"session-7","createdAt":1,"cwd":"E:\\work","isSeeded":false,"delegationDepth":0}`,
		`{"type":"subagent/catalog","seq":0,"time":2,"data":{"version":3,"childId":"c1","childCreatedAt":3,"mode":"continuable","label":"检查"}}`,
	} {
		writer, err := zstd.NewWriter(&compressed)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := writer.Write([]byte(row + "\n")); err != nil {
			t.Fatal(err)
		}
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(path, compressed.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
