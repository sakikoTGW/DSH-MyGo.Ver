package sessionlog

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"
)

// A DSH log appends each commit as its own zstd frame. Reading only the first
// frame is exactly the bug this package exists to avoid.
func TestReadJoinsEveryAppendedFrame(t *testing.T) {
	var compressed bytes.Buffer
	for _, frame := range []string{
		"{\"type\":\"session\",\"version\":4,\"id\":\"session-1\",\"cwd\":\"E:\\\\work\"}\n",
		"{\"type\":\"user/message\",\"seq\":0,\"time\":1,\"data\":{\"text\":\"第一帧\"}}\n",
		"{\"type\":\"assistant/message\",\"seq\":1,\"time\":2,\"data\":{\"message\":{\"text\":\"第二帧\"}}}\n",
	} {
		writer, err := zstd.NewWriter(&compressed)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := writer.Write([]byte(frame)); err != nil {
			t.Fatal(err)
		}
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(t.TempDir(), "session.v4.jsonl.zstd")
	if err := os.WriteFile(path, compressed.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	log, err := Read(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(log.Rows) != 2 {
		t.Fatalf("rows = %d, want both appended frames (2): %s", len(log.Rows), log.Rows)
	}
	if !strings.Contains(string(log.Header), "session-1") {
		t.Fatalf("header not decoded: %s", log.Header)
	}
	if !strings.Contains(string(log.Rows[1]), "第二帧") {
		t.Fatalf("second frame lost: %s", log.Rows[1])
	}
}

func TestReadRejectsAFileThatIsNotASessionLog(t *testing.T) {
	var compressed bytes.Buffer
	writer, err := zstd.NewWriter(&compressed)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Write([]byte("{\"type\":\"user/message\",\"seq\":0}\n")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "not-a-session.zstd")
	if err := os.WriteFile(path, compressed.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Read(path); err == nil {
		t.Fatal("a file without a session header was accepted")
	}
}
