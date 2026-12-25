package dsh

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The pipe substitutes transport only, to protect MyGo's single-object Call API.
// Search results and their entry types are checked against the installed Host below.
func TestSearchWorkspaceFilesKeepsSingleRequestArgument(t *testing.T) {
	bridgeInput, clientOutput := io.Pipe()
	defer bridgeInput.Close()
	defer clientOutput.Close()
	client := &Client{stdin: clientOutput, done: make(chan struct{}), pending: make(map[string]chan response)}
	result := make(chan error, 1)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	go func() {
		_, err := client.SearchWorkspaceFiles(ctx, "session-9", WorkspaceFilesSearchRequest{
			Query: "needle", ExcludedPaths: []string{"node_modules", "dist/cache"}, IncludeHidden: true,
		})
		result <- err
	}()
	var wire struct {
		RequestID string            `json:"requestId"`
		Op        string            `json:"op"`
		Service   string            `json:"service"`
		Method    string            `json:"method"`
		Args      []json.RawMessage `json:"args"`
	}
	if err := json.NewDecoder(bridgeInput).Decode(&wire); err != nil {
		t.Fatalf("read request: %v", err)
	}
	if wire.Op != "call" || wire.Service != "workspaceFiles" || wire.Method != "search" || len(wire.Args) != 1 {
		t.Fatalf("wire request = %+v, want workspaceFiles/search with one request argument", wire)
	}
	var request struct {
		SessionID        string   `json:"sessionId"`
		Query            string   `json:"query"`
		ExcludedPaths    []string `json:"excludedPaths"`
		IncludeHidden    bool     `json:"includeHidden"`
		RespectGitignore bool     `json:"respectGitignore"`
	}
	if err := json.Unmarshal(wire.Args[0], &request); err != nil {
		t.Fatalf("decode request: %v", err)
	}
	if request.SessionID != "session-9" || request.Query != "needle" || !request.IncludeHidden || request.RespectGitignore || len(request.ExcludedPaths) != 2 || request.ExcludedPaths[0] != "node_modules" || request.ExcludedPaths[1] != "dist/cache" {
		t.Fatalf("request = %+v", request)
	}
	client.pendingMu.Lock()
	reply := client.pending[wire.RequestID]
	delete(client.pending, wire.RequestID)
	client.pendingMu.Unlock()
	if reply == nil {
		t.Fatalf("pending reply %q was not registered", wire.RequestID)
	}
	reply <- response{Kind: "response", ID: wire.RequestID, OK: true, Value: json.RawMessage(`{"matches":[],"truncated":false,"incomplete":false}`)}
	if err := <-result; err != nil {
		t.Fatalf("request transport returned error: %v", err)
	}
}

func TestSearchWorkspaceFilesRejectsInvalidAndCancelledRequests(t *testing.T) {
	var client *Client
	for _, test := range []struct{ name, session, query string }{
		{"missing Session", "", "needle"},
		{"missing query", "session", ""},
		{"blank query", "session", " \t\n "},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := client.SearchWorkspaceFiles(context.Background(), test.session, WorkspaceFilesSearchRequest{Query: test.query})
			sdkRequestError(t, err, "native/bad-request")
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := client.SearchWorkspaceFiles(ctx, "session", WorkspaceFilesSearchRequest{Query: "needle"})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled search = %v, want context.Canceled before transport access", err)
	}
}

func TestSearchWorkspaceFilesInstalledHostResultTypes(t *testing.T) {
	ctx, cfg := sdkTestConfig(t)
	cfg.Administration = false
	startupCtx, stopStartup := context.WithTimeout(ctx, 45*time.Second)
	t.Log("boot one isolated installed runtime for real Files search")
	client, err := New(startupCtx, cfg)
	stopStartup()
	if err != nil {
		if evidence, readErr := os.ReadFile(filepath.Join(cfg.StateDir, "adapter", "startup.json")); readErr == nil {
			t.Logf("startup evidence: %s", evidence)
		}
		t.Fatalf("start installed Files Host: %v", err)
	}
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("SDK stderr: %s", client.stderrSummary())
		}
		if err := client.Close(); err != nil {
			t.Errorf("close installed Files Host: %v", err)
		}
	})
	if err := os.Mkdir(filepath.Join(cfg.WorkingDirectory, "needle-dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	for path, content := range map[string]string{"needle-dir/one.txt": "one\n", "needle-file.txt": "file\n"} {
		if err := os.WriteFile(filepath.Join(cfg.WorkingDirectory, filepath.FromSlash(path)), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	session, err := client.Create(ctx, cfg.WorkingDirectory)
	if err != nil {
		t.Fatalf("create real Files Session: %v", err)
	}
	request := WorkspaceFilesSearchRequest{Query: "needle", ExcludedPaths: []string{}}
	t.Run("official type maps to MyGo Kind", func(t *testing.T) {
		raw, err := client.Call(ctx, "workspaceFiles", "search", workspaceFilesSearchWireRequest{SessionID: session.ID, WorkspaceFilesSearchRequest: request})
		if err != nil {
			t.Fatalf("real Host search: %v", err)
		}
		t.Logf("actual installed Host result: %s", raw)
		var official struct {
			Matches []struct{ Path, Type string }
		}
		if err := json.Unmarshal(raw, &official); err != nil {
			t.Fatal(err)
		}
		if len(official.Matches) != 2 || official.Matches[0].Path != "needle-dir" || official.Matches[0].Type != "directory" || official.Matches[1].Path != "needle-file.txt" || official.Matches[1].Type != "file" {
			t.Fatalf("real Host did not return the directory and file: %s", raw)
		}
		got, err := client.SearchWorkspaceFiles(ctx, session.ID, request)
		if err != nil {
			t.Fatalf("typed Host search: %v", err)
		}
		if len(got.Matches) != 2 || got.Matches[0] != (WorkspaceFilesSearchMatch{Path: "needle-dir", Kind: "directory"}) || got.Matches[1] != (WorkspaceFilesSearchMatch{Path: "needle-file.txt", Kind: "file"}) || got.Truncated || got.Incomplete {
			t.Fatalf("decoded Host result lost official type: %+v", got)
		}
	})
	t.Run("Host validation", func(t *testing.T) {
		_, err := client.Call(ctx, "workspaceFiles", "search", map[string]any{
			"sessionId": session.ID, "query": "needle", "excludedPaths": "not-an-array", "includeHidden": false, "respectGitignore": false,
		})
		sdkRequestError(t, err, "native/bad-request")
	})
	t.Run("cancelled request leaves Host usable", func(t *testing.T) {
		cancelled, cancel := context.WithCancel(ctx)
		cancel()
		_, err := client.SearchWorkspaceFiles(cancelled, session.ID, request)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancelled installed search: %v", err)
		}
		if _, err := client.SearchWorkspaceFiles(ctx, session.ID, request); err != nil {
			t.Fatalf("search after cancellation: %v", err)
		}
	})
}
