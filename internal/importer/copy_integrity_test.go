package importer

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dsh-mygo/internal/sessionlog"
)

// Real persisted logs and files: copying must repair history the user has
// continued here, while a stale source must never replace that history.
func TestReimportRepairsTargetHistoryWithoutReplacingIt(t *testing.T) {
	source, target := t.TempDir(), t.TempDir()
	hash := strings.Repeat("9a", 32)
	dir := filepath.Join(source, "sessions", ProjectKey(`E:\work`), sessionA)
	log := filepath.Join(dir, "session.v4.jsonl")
	writeFile(t, log, 0)
	if err := os.WriteFile(log, []byte(`{"type":"session","version":4}`+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	item := Item{Home: source, CWD: `E:\work`, Session: Session{ID: sessionA, Dir: dir, Log: log}}
	targetLog := filepath.Join(sessionDir(item, target), "session.v4.jsonl")
	if err := os.MkdirAll(filepath.Dir(targetLog), 0o700); err != nil {
		t.Fatal(err)
	}
	body := `{"type":"session","version":4}` + "\n" + `{"type":"user/message","data":{"content":[{"type":"image","attachment":{"attachmentId":"sha256:` + hash + `"}}]}}` + "\n"
	if err := os.WriteFile(targetLog, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	object := filepath.Join("attachments", "v1", "objects", hash[:2], hash)
	writeFile(t, filepath.Join(source, object), 7)
	result, err := Copy(context.Background(), []Item{item}, target)
	if err != nil || result.Skipped != 1 || result.Attachments != 1 {
		t.Fatalf("repair = %+v, %v", result, err)
	}
	targetLog += ".zstd"
	if _, err := os.Stat(targetLog); err != nil {
		t.Fatalf("existing plain session was not reencoded: %v", err)
	}
	if _, err := os.Stat(strings.TrimSuffix(targetLog, ".zstd")); !os.IsNotExist(err) {
		t.Fatalf("legacy plain generation remains: %v", err)
	}
	decoded, err := sessionlog.Read(targetLog)
	if err != nil || len(decoded.Rows) != 1 || string(decoded.Header)+"\n"+string(decoded.Rows[0])+"\n" != body {
		t.Fatalf("target history changed: %+v, %v", decoded, err)
	}
	if got, err := os.ReadFile(filepath.Join(target, object)); err != nil || string(got) != readFile(t, filepath.Join(source, object)) {
		t.Fatalf("wrong attachment bytes: %q, %v", got, err)
	}
	if err := os.Remove(filepath.Join(source, object)); err != nil {
		t.Fatal(err)
	}
	result, err = Copy(context.Background(), []Item{item}, target)
	if err != nil || result.MissingAttachments != 0 {
		t.Fatalf("existing target object should suffice: %+v, %v", result, err)
	}
}

func TestImportNeverRewritesItsSourceOrAmbiguousHistory(t *testing.T) {
	home := t.TempDir()
	item := Item{Home: home, CWD: `E:\first`, Session: Session{ID: "review/1"}}
	item.Dir = sessionDir(item, home)
	item.Log = filepath.Join(item.Dir, "session.v4.jsonl")
	writeFile(t, item.Log, 0)
	original := `{"type":"session","version":4,"id":"review/1","cwd":"E:\\first"}` + "\n"
	if err := os.WriteFile(item.Log, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Copy(t.Context(), []Item{item}, home); err == nil {
		t.Fatal("self-import accepted")
	}
	if readFile(t, item.Log) != original {
		t.Fatal("source changed")
	}
	other := item
	other.TargetCWD = `E:\other`
	otherPath := filepath.Join(sessionDir(other, home), "session.v4.jsonl.zstd")
	writeCompatLog(t, otherPath)
	if SessionLogIn(home, item.ID) != "" || MakeReadable(home, []string{item.ID}) != 0 {
		t.Fatal("ambiguous lookup chose one workspace")
	}
	if SessionLogInWorkspace(home, item) != item.Log || SessionLogInWorkspace(home, other) != otherPath {
		t.Fatal("workspace-specific lookup failed")
	}
}

func TestCopyIgnoresHashMentionedOnlyInConversationText(t *testing.T) {
	source, target := t.TempDir(), t.TempDir()
	dir := filepath.Join(source, "sessions", ProjectKey(`E:\work`), sessionA)
	log := filepath.Join(dir, "session.v4.jsonl")
	writeFile(t, log, 0)
	body := `{"type":"session","version":4}` + "\n" + `{"type":"user/message","data":{"content":[{"type":"text","text":"example sha256:` + strings.Repeat("aa", 32) + `"}]}}` + "\n"
	if err := os.WriteFile(log, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	// A backup has no authority over the imported session's active attachments.
	if err := os.WriteFile(log+".before-mygo", []byte(`{"attachmentId":"sha256:`+strings.Repeat("bb", 32)+`"}`), 0600); err != nil {
		t.Fatal(err)
	}
	result, err := Copy(context.Background(), []Item{{Home: source, CWD: `E:\work`, Session: Session{ID: sessionA, Dir: dir, Log: log}}}, target)
	if err != nil || result.Copied != 1 || result.MissingAttachments != 0 {
		t.Fatalf("text hash blocked import: %+v, %v", result, err)
	}
}

func TestImportLargeEventVerifiesTrailingAttachment(t *testing.T) {
	source, target := t.TempDir(), t.TempDir()
	hash := strings.Repeat("c8", 32)
	item := Item{Home: source, CWD: `E:\work`, Session: Session{ID: sessionA}}
	item.Dir = sessionDir(item, source)
	item.Log = filepath.Join(item.Dir, "session.v4.jsonl.zstd")
	writeZstd(t, item.Log, `{"type":"session","version":4}`+"\n"+
		`{"type":"user/message","data":{"text":"`+strings.Repeat("x", 8<<20)+`","attachments":["sha256:`+hash+`"]}}`+"\n"+
		`{"type":"subagent/catalog","data":{"version":1,"mode":"one-shot","childId":"child","childCreatedAt":1}}`+"\n")
	result, err := Copy(t.Context(), []Item{item}, target)
	if err == nil || result.MissingAttachments != 1 || SessionLogIn(target, item.ID) != "" {
		t.Fatalf("missing object at end of large row: %+v, %v", result, err)
	}
	object := filepath.Join("attachments", "v1", "objects", hash[:2], hash)
	writeFile(t, filepath.Join(source, object), 12)
	result, err = Copy(t.Context(), []Item{item}, target)
	if err != nil || result.Copied != 1 || result.Attachments != 1 || readFile(t, filepath.Join(target, object)) != readFile(t, filepath.Join(source, object)) {
		t.Fatalf("retry with trailing object: %+v, %v", result, err)
	}
	versions, err := ProbeVersions(t.Context(), SessionLogIn(target, item.ID))
	if err != nil || !versions.Complete || versions.Catalog != 1 {
		t.Fatalf("probe after large event: %+v, %v", versions, err)
	}
}

func TestCopyReadsAttachmentsFromEveryZstdFrame(t *testing.T) {
	source, target := t.TempDir(), t.TempDir()
	hash := strings.Repeat("e9", 32)
	dir := filepath.Join(source, "sessions", ProjectKey(`E:\work`), sessionA)
	log := filepath.Join(dir, "session.v4.jsonl.zstd")
	writeZstd(t, log, `{"type":"session","version":4}`+"\n")
	later := filepath.Join(t.TempDir(), "tail.zstd")
	writeZstd(t, later, `{"type":"user/message","data":{"content":[{"type":"image","attachment":{"attachmentId":"sha256:`+hash+`"}}]}}`+"\n")
	bytes, err := os.ReadFile(later)
	if err != nil {
		t.Fatal(err)
	}
	file, err := os.OpenFile(log, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = file.Write(bytes); err != nil {
		t.Fatal(err)
	}
	if err = file.Close(); err != nil {
		t.Fatal(err)
	}
	object := filepath.Join("attachments", "v1", "objects", hash[:2], hash)
	writeFile(t, filepath.Join(source, object), 11)
	result, err := Copy(context.Background(), []Item{{Home: source, CWD: `E:\work`, Session: Session{ID: sessionA, Dir: dir, Log: log}}}, target)
	if err != nil || result.Copied != 1 || result.Attachments != 1 {
		t.Fatalf("later-frame attachment omitted: %+v, %v", result, err)
	}
	if _, err := os.Stat(filepath.Join(target, object)); err != nil {
		t.Fatal(err)
	}
}
