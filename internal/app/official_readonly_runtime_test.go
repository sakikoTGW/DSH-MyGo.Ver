package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"dsh-mygo/internal/host/dsh"
)

// Opt-in proof against the installed kernel and a real Session log:
//
//	DSH_MYGO_RUNTIME_ROOT=<installed runtime> \
//	DSH_MYGO_READONLY_LOG=<session.v4.jsonl.zstd> \
//	DSH_MYGO_READONLY_CWD=<workspace> \
//	go test ./internal/app -run '^TestInstalledKernelReadOnlyHistory$' -count=1 -v
//
// It never writes to the user's home: the log is copied into a temporary one.
func TestInstalledKernelReadOnlyHistory(t *testing.T) {
	runtimeRoot := os.Getenv("DSH_MYGO_RUNTIME_ROOT")
	logPath := os.Getenv("DSH_MYGO_READONLY_LOG")
	cwd := os.Getenv("DSH_MYGO_READONLY_CWD")
	if runtimeRoot == "" || logPath == "" || cwd == "" {
		t.Skip("set DSH_MYGO_RUNTIME_ROOT, DSH_MYGO_READONLY_LOG and DSH_MYGO_READONLY_CWD")
	}
	const id = "session-6775f85f-82f4-4935-9142-be204dc96e11"
	state := t.TempDir()
	sessionDir := filepath.Join(sharedRuntimeHome(state), "sessions", "--E-mygo-desktop-dsh--", id)
	if err := dsh.EnsureIsolatedHome(sharedRuntimeHome(state)); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(sessionDir, 0o700); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sessionDir, "session.v4.jsonl.zstd"), data, 0o600); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	client, err := dsh.New(ctx, dsh.Config{
		RuntimeRoot:      runtimeRoot,
		StateDir:         sharedRuntimeHome(state),
		WorkingDirectory: cwd,
	})
	if err != nil {
		t.Fatalf("start kernel: %v", err)
	}
	defer client.Close()

	openCtx, stop := context.WithTimeout(ctx, 30*time.Second)
	_, openErr := client.Open(openCtx, cwd, id)
	stop()
	if openErr == nil {
		t.Fatal("the installed kernel opened this log; the read-only fallback is not needed")
	}
	a := &desktop{stateDir: state}
	session, ok := a.readOnlyHistory(id, openErr)
	if !ok {
		t.Fatalf("read-only fallback did not recover the history: %v", openErr)
	}
	if !session.ReadOnly || len(session.Messages) < 1000 {
		t.Fatalf("recovered session = %d messages, readOnly=%v", len(session.Messages), session.ReadOnly)
	}
	var transcript transcript
	for _, message := range session.Messages {
		transcript.applyHistory(message)
	}
	if len(transcript.rows) == 0 {
		t.Fatal("recovered history rendered no rows")
	}
	fmt.Printf("recovered messages=%d rows=%d readOnly=%v\n", len(session.Messages), len(transcript.rows), session.ReadOnly)
}

// Opt-in proof that the compatibility rewrite makes the installed kernel open
// the Session normally, which is what continuing the conversation needs:
//
//	DSH_MYGO_RUNTIME_ROOT=<installed runtime> \
//	DSH_MYGO_READONLY_LOG=<session.v4.jsonl.zstd> \
//	DSH_MYGO_READONLY_CWD=<workspace> \
//	go test ./internal/app -run '^TestInstalledKernelMigrationUnlocksHistory$' -count=1 -v
func TestInstalledKernelMigrationUnlocksHistory(t *testing.T) {
	runtimeRoot := os.Getenv("DSH_MYGO_RUNTIME_ROOT")
	logPath := os.Getenv("DSH_MYGO_READONLY_LOG")
	cwd := os.Getenv("DSH_MYGO_READONLY_CWD")
	if runtimeRoot == "" || logPath == "" || cwd == "" {
		t.Skip("set DSH_MYGO_RUNTIME_ROOT, DSH_MYGO_READONLY_LOG and DSH_MYGO_READONLY_CWD")
	}
	const id = "session-6775f85f-82f4-4935-9142-be204dc96e11"
	state := t.TempDir()
	if err := dsh.EnsureIsolatedHome(sharedRuntimeHome(state)); err != nil {
		t.Fatal(err)
	}
	sessionDir := filepath.Join(sharedRuntimeHome(state), "sessions", "--E-mygo-desktop-dsh--", id)
	if err := os.MkdirAll(sessionDir, 0o700); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	destination := filepath.Join(sessionDir, "session.v4.jsonl.zstd")
	if err := os.WriteFile(destination, data, 0o600); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	client, err := dsh.New(ctx, dsh.Config{
		RuntimeRoot:      runtimeRoot,
		StateDir:         sharedRuntimeHome(state),
		WorkingDirectory: cwd,
	})
	if err != nil {
		t.Fatalf("start kernel: %v", err)
	}
	defer client.Close()

	openCtx, stop := context.WithTimeout(ctx, 30*time.Second)
	_, openErr := client.Open(openCtx, cwd, id)
	stop()
	if openErr == nil {
		t.Fatal("this fixture already opens; it does not exercise the migration")
	}
	a := &desktop{stateDir: state}
	if !a.migrateImportedLog(id, openErr) {
		t.Fatalf("migration refused: %v", openErr)
	}
	retryCtx, retryStop := context.WithTimeout(ctx, 60*time.Second)
	session, retryErr := client.Open(retryCtx, cwd, id)
	retryStop()
	if retryErr != nil {
		t.Fatalf("the installed kernel still refuses the migrated log: %v", retryErr)
	}
	if session.ID != id || len(session.Messages) < 1000 || session.ReadOnly {
		t.Fatalf("migrated Session = id %q, %d messages, readOnly=%v", session.ID, len(session.Messages), session.ReadOnly)
	}
	backup := destination + ".before-mygo"
	if _, err := os.Stat(backup); err != nil {
		t.Fatalf("original log was not preserved: %v", err)
	}
	fmt.Printf("migrated and opened messages=%d\n", len(session.Messages))
}
