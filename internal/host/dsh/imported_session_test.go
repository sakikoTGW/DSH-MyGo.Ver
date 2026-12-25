package dsh

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dsh-mygo/internal/importer"
	"dsh-mygo/internal/sessionlog"
)

// Both homes and workspaces are disposable. Only the model response comes from
// a test double. The SDK owns the original turn, persistence and continuation.
func TestInstalledSDKContinuesRelocatedImport(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Minute)
	t.Cleanup(cancel)
	// sdkTestConfig initializes a separate repository so the change tracker
	// never walks the surrounding development checkout.
	_, source := sdkTestConfig(t)
	_, target := sdkTestConfig(t)
	for _, cfg := range []*Config{&source, &target} {
		cfg.NodePath = os.Getenv("DSH_MYGO_TEST_NODE")
		cfg.Administration = false
		cfg.InheritProviderCredentials = true
	}
	localConversationModel(t)
	start := func(stage string, cfg Config) *Client {
		t.Helper()
		began := time.Now()
		client := sdkTestClient(t, ctx, cfg)
		t.Logf("%s Host ready after %s", stage, time.Since(began).Round(time.Millisecond))
		return client
	}
	first := start("source", source)
	created, err := first.Create(ctx, source.WorkingDirectory)
	if err != nil {
		t.Fatal(err)
	}
	id := created.ID
	sdkCall[json.RawMessage](t, ctx, first, "session", "selectModel", map[string]string{"sessionId": id, "provider": "deepseek-official", "model": "deepseek-flash"})
	turn := func(client *Client, text string) {
		t.Helper()
		ends := turnEnd(t, client, id)
		if err := client.Send(ctx, id, text); err != nil {
			t.Fatal(err)
		}
		select {
		case <-ends:
			t.Logf("completed %s", text)
		case <-ctx.Done():
			t.Fatalf("turn %q: %v", text, ctx.Err())
		}
	}
	turn(first, "original-import-turn")
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	logPath := importer.SessionLogIn(source.StateDir, id)
	log, err := sessionlog.Read(logPath)
	if err != nil {
		t.Fatal(err)
	}
	var plain bytes.Buffer
	plain.Write(log.Header)
	plain.WriteByte('\n')
	for _, row := range log.Rows {
		plain.Write(row)
		plain.WriteByte('\n')
	}
	if !strings.Contains(plain.String(), "native-export-answer") {
		t.Fatal("source Host did not persist the local model answer")
	}
	home := t.TempDir()
	dir := filepath.Join(home, "sessions", importer.ProjectKey(source.WorkingDirectory), importer.EncodeSegment(id))
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, strings.TrimSuffix(filepath.Base(logPath), ".zstd"))
	if err := os.WriteFile(path, plain.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	items := []importer.Item{{Home: home, CWD: source.WorkingDirectory, TargetCWD: target.WorkingDirectory, Session: importer.Session{ID: id, Log: path, Dir: dir}}}
	if err := EnsureIsolatedHome(target.StateDir); err != nil {
		t.Fatal(err)
	}
	second := start("live target", target)
	if before, err := second.List(ctx, target.WorkingDirectory); err != nil || len(before) != 0 {
		t.Fatalf("expected an initially empty target: %v, %v", before, err)
	}
	if result, err := importer.Copy(ctx, items, target.StateDir); err != nil || result.Copied != 1 {
		t.Fatalf("import: %+v, %v", result, err)
	}
	listed, err := second.List(ctx, target.WorkingDirectory)
	if err != nil || len(listed) != 1 || listed[0].ID != id {
		t.Fatalf("list after import: %v, %v", listed, err)
	}
	opened, err := second.Open(ctx, target.WorkingDirectory, id)
	if err != nil || opened.ReadOnly || opened.CWD != target.WorkingDirectory {
		t.Fatalf("open: cwd=%q readOnly=%v err=%v", opened.CWD, opened.ReadOnly, err)
	}
	if title, err := second.RenameSession(ctx, id, "Imported conversation"); err != nil || title != "Imported conversation" {
		t.Fatalf("rename: %s, %v", title, err)
	}
	if command, err := second.ExecuteCommand(ctx, id, "/permission", nil); err != nil || command == nil || command.Result.Kind != "success" {
		t.Fatalf("command: %+v, %v", command, err)
	}
	turn(second, "continued-import-turn")
	if err := second.Close(); err != nil {
		t.Fatal(err)
	}
	if result, err := importer.Copy(ctx, items, target.StateDir); err != nil || result.Skipped != 1 {
		t.Fatalf("repeat import: %+v, %v", result, err)
	}
	third := start("cold reopen", target)
	if _, err := third.Open(ctx, target.WorkingDirectory, id); err != nil {
		t.Fatalf("cold reopen: %v", err)
	}
	md, err := third.CopySessionMarkdown(ctx, id)
	if err != nil || !strings.Contains(md, "original-import-turn") || !strings.Contains(md, "continued-import-turn") || strings.Count(md, "native-export-answer") < 2 {
		t.Fatalf("replayed history: %s, %v", md, err)
	}
	if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, plain.Bytes()) {
		t.Fatal("source changed")
	}
	t.Log("listed, opened, renamed, ran /permission, continued, reimported and replayed both turns from a cold Host")
}
