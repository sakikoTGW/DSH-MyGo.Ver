package dsh

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestProxyRedactionPreservesOrdinaryEventsAndExactNumbers(t *testing.T) {
	client := &Client{proxyRedactions: newProxyRedactions("https://proxy-user:proxy-pass@proxy.example.test")}
	ordinaryRaw := json.RawMessage(`{"content":"https://proxy-user:proxy-pass@proxy.example.test/path","count":9007199254740993}`)
	ordinary := Event{Type: "message", Text: "https://proxy-user:proxy-pass@proxy.example.test/path", Raw: append(json.RawMessage(nil), ordinaryRaw...)}
	got := client.redactEventDiagnostics(ordinary)
	if got.Text != ordinary.Text || string(got.Raw) != string(ordinaryRaw) {
		t.Fatalf("ordinary event was rewritten: text=%q raw=%s", got.Text, got.Raw)
	}

	diagnostic := Event{Type: "error", Status: "error", Raw: json.RawMessage(`{"content":"https://proxy-user:proxy-pass@proxy.example.test/path","count":9007199254740993}`)}
	got = client.redactEventDiagnostics(diagnostic)
	if strings.Contains(string(got.Raw), "proxy-user") || strings.Contains(string(got.Raw), "proxy-pass") {
		t.Fatalf("error diagnostics leaked proxy credentials: %s", got.Raw)
	}
	if !strings.Contains(string(got.Raw), `"count":9007199254740993`) {
		t.Fatalf("error diagnostic changed an exact integer: %s", got.Raw)
	}
}

func TestRedactURLCredentialsUsesByteStableASCIIMatching(t *testing.T) {
	const input = "K https://proxy-user:proxy-pass@example.test/path and http://proxy-user:proxy-pass@second.example.test/next"
	const want = "K https://[credentials redacted]@example.test/path and http://[credentials redacted]@second.example.test/next"
	if got := redactURLCredentials(input); got != want {
		t.Fatalf("redactURLCredentials(%q) = %q, want %q", input, got, want)
	}
}

func TestChildEnvironmentRemovesProviderCredentialsByDefault(t *testing.T) {
	t.Setenv("DEEPSEEK_API_KEY", "not-forwarded")
	t.Setenv("OPENAI_API_KEY", "not-forwarded")
	t.Setenv("PATH", "preserved")

	env := childEnvironment(Config{
		RuntimeRoot:      `C:\dsh`,
		StateDir:         `C:\isolated`,
		AgentsDir:        `C:\isolated\agents`,
		WorkingDirectory: `C:\project`,
		PermissionMode:   "workspace-write",
	})
	values := make(map[string]string, len(env))
	for _, item := range env {
		name, value, ok := strings.Cut(item, "=")
		if ok {
			values[strings.ToUpper(name)] = value
		}
	}
	if _, ok := values["DEEPSEEK_API_KEY"]; ok {
		t.Fatal("DEEPSEEK_API_KEY leaked into the child environment")
	}
	if _, ok := values["OPENAI_API_KEY"]; ok {
		t.Fatal("OPENAI_API_KEY leaked into the child environment")
	}
	if values["PATH"] != "preserved" {
		t.Fatalf("PATH not preserved: %q", values["PATH"])
	}
	if values["DSH_HOME"] != `C:\isolated` {
		t.Fatalf("DSH_HOME = %q", values["DSH_HOME"])
	}
}

func TestChildEnvironmentCredentialOptIn(t *testing.T) {
	t.Setenv("DEEPSEEK_API_KEY", "opted-in")
	env := childEnvironment(Config{InheritProviderCredentials: true})
	for _, item := range env {
		if strings.EqualFold(item, "DEEPSEEK_API_KEY=opted-in") {
			return
		}
	}
	t.Fatal("explicit provider credential opt-in was not forwarded")
}

func TestIsolatedStateRejectsUnmarkedExistingDirectory(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "user-data"), []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ensureIsolatedState(dir, filepath.Join(dir, "agents")); err == nil {
		t.Fatal("expected existing unmarked state to be rejected")
	}
	if _, err := os.Stat(filepath.Join(dir, "user-data")); err != nil {
		t.Fatalf("existing user file was not preserved: %v", err)
	}
}

// Set DSH_MYGO_RUNTIME_ROOT to the installed @deepseek-ai/dsh project to
// exercise genuine DSH startup and session service calls. This never sends a
// prompt and uses fresh isolated home and project directories.
func TestInstalledRuntimeKeylessSessionSmoke(t *testing.T) {
	runtimeRoot := os.Getenv("DSH_MYGO_RUNTIME_ROOT")
	if runtimeRoot == "" {
		t.Skip("set DSH_MYGO_RUNTIME_ROOT to run the real DSH smoke test")
	}
	cwd := t.TempDir()
	state := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	client, err := New(ctx, Config{
		RuntimeRoot:      runtimeRoot,
		StateDir:         state,
		WorkingDirectory: cwd,
	})
	if err != nil {
		t.Fatalf("boot actual DSH runtime: %v", err)
	}
	defer func() {
		if err := client.Close(); err != nil {
			t.Errorf("close actual DSH runtime: %v", err)
		}
	}()

	listed, err := client.List(ctx, cwd)
	if err != nil {
		t.Fatalf("list DSH sessions: %v", err)
	}
	created, err := client.Create(ctx, cwd)
	if err != nil {
		t.Fatalf("create DSH session: %v", err)
	}
	if created.ID == "" {
		t.Fatal("DSH create returned an empty session id")
	}
	opened, err := client.Open(ctx, cwd, created.ID)
	if err != nil {
		t.Fatalf("open exact DSH session: %v", err)
	}
	if opened.ID != created.ID || filepath.Clean(opened.CWD) != filepath.Clean(cwd) {
		t.Fatalf("opened unexpected session: %#v", opened)
	}
	if len(listed) != 0 {
		t.Fatalf("new isolated state should start empty; got %d sessions", len(listed))
	}
	window, err := client.OpenWindow(ctx, cwd, created.ID, "", "")
	if err != nil || window.ID != created.ID || window.HistoryBefore != 0 {
		t.Fatalf("opening a new session on its live history cut: id=%q cursor=%d err=%v", window.ID, window.HistoryBefore, err)
	}
	if _, err := client.OpenWindow(ctx, t.TempDir(), created.ID, "", ""); err == nil {
		t.Fatal("windowed open accepted a different workspace")
	}
	if _, err := client.PageHistory(ctx, created.ID, 0, 24); err != nil {
		t.Fatalf("failed navigation interrupted the original follower: %v", err)
	}

	// The slash menu's Host catalog and its execute transaction ride the same
	// official Remote surface (packages/interaction/commands/lib/
	// typert.remote-client.js:61-176). /permission is a harmless read of the
	// current preset and proves the acknowledged execution shape.
	commands, err := client.ListCommands(ctx, created.ID)
	if err != nil {
		t.Fatalf("list Host commands: %v", err)
	}
	names := make(map[string]CommandDescriptor, len(commands))
	for _, command := range commands {
		names[command.Name] = command
	}
	for _, name := range []string{"compact", "goal", "permission", "plan"} {
		if _, ok := names[name]; !ok {
			t.Fatalf("commands/list is missing /%s: %#v", name, commands)
		}
	}
	if permission := names["permission"]; permission.Input == nil {
		t.Fatalf("/permission has no argued input descriptor: %#v", permission)
	}
	execution, err := client.ExecuteCommand(ctx, created.ID, "/permission", nil)
	if err != nil {
		t.Fatalf("execute Host command: %v", err)
	}
	if execution == nil || execution.Result.Kind != "success" {
		t.Fatalf("/permission execution = %#v; want a success settlement", execution)
	}
}
