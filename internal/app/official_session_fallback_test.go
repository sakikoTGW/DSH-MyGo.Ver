package app

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dsh-mygo/internal/host/dsh"
	"dsh-mygo/internal/importer"
	"dsh-mygo/internal/sessionlog"
	"github.com/klauspost/compress/zstd"
)

// A log written by a newer release keeps every committed row, but the installed
// kernel refuses its catalog fact version. The shell must show the history
// read-only instead of an empty conversation.
func TestNewerCatalogFactFallsBackToReadOnlyHistory(t *testing.T) {
	state := t.TempDir()
	sessionDir := filepath.Join(sharedRuntimeHome(state), "sessions", "--E-work--", "session-1")
	if err := os.MkdirAll(sessionDir, 0o700); err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(sessionDir, "session.v4.jsonl.zstd")
	writeFrames(t, logPath,
		`{"type":"session","version":4,"id":"session-1","createdAt":1,"cwd":"E:\\work","isSeeded":false,"delegationDepth":0}`,
		`{"type":"user/message","seq":0,"time":10,"data":{"id":"m1","role":"user","source":{"kind":"user"},"content":[{"type":"text","text":"请检查权限同步"}]}}`,
		`{"type":"assistant/message","seq":1,"time":20,"data":{"turn":1,"message":{"role":"assistant","content":[{"type":"text","text":"已经检查过"}]}}}`,
		`{"type":"subagent/catalog","seq":2,"time":30,"data":{"version":3,"childId":"child-1","childCreatedAt":5,"mode":"continuable","label":"检查","name":"review"}}`,
	)
	a := &desktop{
		stateDir: state,
		sessions: []dsh.Session{{ID: "session-1", Title: "导入的会话"}},
	}
	cause := &dsh.RequestError{
		Code:    "SESSION_QUERY_CORRUPT_SESSION",
		Message: fmt.Sprintf("stored log is corrupt: SessionFormatError: subagent/catalog requires a supported versioned catalog fact (raw log: %s)", logPath),
	}
	session, ok := a.readOnlyHistory("session-1", cause)
	if !ok {
		t.Fatal("an intact log with a newer catalog fact was not recovered")
	}
	if !session.ReadOnly || session.ID != "session-1" || session.CWD != `E:\work` || session.Title != "导入的会话" {
		t.Fatalf("wrong recovered session: %+v", session)
	}
	if len(session.Messages) != 3 {
		t.Fatalf("messages = %d, want the three committed events: %+v", len(session.Messages), session.Messages)
	}
	if session.Messages[0].Role != "user" || !strings.Contains(session.Messages[0].Text, "请检查权限同步") {
		t.Fatalf("first message lost: %+v", session.Messages[0])
	}
	var transcript transcript
	for _, message := range session.Messages {
		transcript.applyHistory(message)
	}
	if len(transcript.rows) == 0 {
		t.Fatal("the recovered history rendered nothing")
	}
	rendered := fmt.Sprint(transcript.rows)
	if !strings.Contains(rendered, "请检查权限同步") || !strings.Contains(rendered, "已经检查过") {
		t.Fatalf("recovered history did not reach the transcript: %s", rendered)
	}
}

// A genuinely corrupt log keeps its original failure: the fallback must never
// turn real damage into a silent, partial history.
func TestUnrelatedCorruptionKeepsItsError(t *testing.T) {
	a := &desktop{stateDir: t.TempDir()}
	for _, cause := range []*dsh.RequestError{
		{Code: "SESSION_QUERY_CORRUPT_SESSION", Message: "stored log is corrupt: SessionFormatError: format v4 header has unexpected field origin"},
		{Code: "SESSION_QUERY_SESSION_NOT_FOUND", Message: "session \"x\" not found"},
	} {
		if _, ok := a.readOnlyHistory("session-1", cause); ok {
			t.Fatalf("unrelated failure was masked: %v", cause)
		}
	}
}

// The kernel never attached a read-only history, so a command line must be
// refused with the shell's own reason instead of the kernel's format error.
func TestReadOnlySessionRefusesCommands(t *testing.T) {
	a := &desktop{sessionID: "session-1", client: &dsh.Client{}, readOnlySession: true}
	a.executeHostCommandLine("/plan", "plan", nil)
	if !strings.Contains(a.notice, "只读") || !strings.Contains(a.notice, "/plan") {
		t.Fatalf("composer command notice = %q", a.notice)
	}
	a.notice = ""
	a.runPlanCommand("/plan off")
	if !strings.Contains(a.notice, "只读") || !strings.Contains(a.notice, "/plan off") {
		t.Fatalf("plan chip notice = %q", a.notice)
	}
}

// The compatibility rewrite must never touch the home a Session was imported
// from: only the shell's own copy may be migrated.
func TestMigrationRefusesLogsOutsideTheShellHome(t *testing.T) {
	state := t.TempDir()
	outside := filepath.Join(t.TempDir(), "session-1", "session.v4.jsonl.zstd")
	if err := os.MkdirAll(filepath.Dir(outside), 0o700); err != nil {
		t.Fatal(err)
	}
	writeFrames(t, outside,
		`{"type":"session","version":4,"id":"session-1","createdAt":1,"cwd":"E:\\work","isSeeded":false,"delegationDepth":0}`,
		`{"type":"subagent/catalog","seq":0,"time":2,"data":{"version":3,"childId":"child-1","childCreatedAt":3,"mode":"continuable","label":"检查"}}`,
	)
	a := &desktop{stateDir: state}
	cause := &dsh.RequestError{
		Code:    "SESSION_QUERY_CORRUPT_SESSION",
		Message: fmt.Sprintf("subagent/catalog requires a supported versioned catalog fact (raw log: %s)", outside),
	}
	if a.migrateImportedLog("session-1", cause) {
		t.Fatal("a log outside the shell home was migrated")
	}
	if _, err := os.Stat(outside + ".before-mygo"); err == nil {
		t.Fatal("a backup was written outside the shell home")
	}
}

// Importing from a newer release must leave Sessions this kernel can open, not
// a log that only fails on the first click.
func TestImportMigrationLowersCopiedCatalogFacts(t *testing.T) {
	state := t.TempDir()
	home := sharedRuntimeHome(state)
	sessionDir := filepath.Join(home, "sessions", "--E-work--", "session-9")
	if err := os.MkdirAll(sessionDir, 0o700); err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(sessionDir, "session.v4.jsonl.zstd")
	writeFrames(t, logPath,
		`{"type":"session","version":4,"id":"session-9","createdAt":1,"cwd":"E:\\work","isSeeded":false,"delegationDepth":0}`,
		`{"type":"subagent/catalog","seq":0,"time":2,"data":{"version":3,"childId":"child-1","childCreatedAt":3,"mode":"continuable","label":"检查"}}`,
	)
	if migrated := importer.MakeReadable(home, []string{"session-9"}); migrated != 1 {
		t.Fatalf("migrated = %d, want the copied Session", migrated)
	}
	log, err := sessionlog.Read(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(log.Rows[0]), `"version":1`) {
		t.Fatalf("catalog fact still carries the newer version: %s", log.Rows[0])
	}
	if _, err := os.Stat(logPath + ".before-mygo"); err != nil {
		t.Fatalf("original copied log was not preserved: %v", err)
	}
}

// writeFrames writes one zstd frame per row, the way DSH appends a log.
func writeFrames(t *testing.T, path string, rows ...string) {
	t.Helper()
	var compressed bytes.Buffer
	for _, row := range rows {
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
	if _, err := sessionlog.Read(path); err != nil {
		t.Fatalf("fixture is not a readable log: %v", err)
	}
}
