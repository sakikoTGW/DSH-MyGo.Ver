package app

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"dsh-mygo/internal/host/dsh"
)

// composerBridgeMarker names the fake Host bridge this file's tests start. As
// the feedback suite's fake bridge (official_feedback_bridge_test.go:17-29),
// the one executable a Go test can rely on is the test binary itself; init
// below recognizes the marker as its own single argument and serves the
// line-JSON bridge protocol instead of running the suite again.
const composerBridgeMarker = "composer-fake-bridge"

// composerBridgeLogPath names the file the fake bridge appends every request
// to. The Host bridge starts with a filtered environment
// (internal/dsh/dsh.go:602-618), so the log's path rides on the argument the
// client passes along with the bridge: <bridge>.jsonl.
func composerBridgeLogPath(bridgePath string) string { return bridgePath + ".jsonl" }

func init() {
	if len(os.Args) == 2 && filepath.Base(os.Args[1]) == composerBridgeMarker {
		os.Exit(serveComposerFakeBridge(os.Args[1], os.Stdin, os.Stdout))
	}
}

// serveComposerFakeBridge is the fake DSH bridge for the send path: it accepts
// every request and appends it to the log beside the bridge marker, so a test
// asserts the exact wire arguments of the prompt the composer sent.
func serveComposerFakeBridge(bridgePath string, stdin io.Reader, stdout io.Writer) int {
	enc := json.NewEncoder(stdout)
	emit := func(value any) bool { return enc.Encode(value) == nil }
	if !emit(map[string]any{"kind": "ready"}) {
		return 1
	}
	logPath := composerBridgeLogPath(bridgePath)
	scanner := bufio.NewScanner(stdin)
	scanner.Buffer(make([]byte, 0, 64<<10), 4<<20)
	for scanner.Scan() {
		line := append([]byte(nil), scanner.Bytes()...)
		if file, err := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
			_, _ = file.Write(append(line, '\n'))
			_ = file.Close()
		}
		var request struct {
			ID      string `json:"requestId"`
			Op      string `json:"op"`
			Service string `json:"service"`
			Method  string `json:"method"`
		}
		if json.Unmarshal(line, &request) != nil {
			continue
		}
		if request.Op == "close" {
			emit(map[string]any{"kind": "response", "id": request.ID, "ok": true})
			return 0
		}
		if request.Op == "create" {
			emit(map[string]any{"kind": "response", "id": request.ID, "ok": true, "value": map[string]any{"id": "composer-created"}})
			continue
		}
		if request.Op == "call" && request.Service == "fileUploads" && request.Method == "upload" {
			emit(map[string]any{"kind": "response", "id": request.ID, "ok": true, "value": map[string]any{"receiptId": "bridge-receipt"}})
			continue
		}
		emit(map[string]any{"kind": "response", "id": request.ID, "ok": true})
	}
	return 0
}

// composerWireBridge starts the test binary as the fake Host bridge, logging
// its requests beside the marker file, and returns that log's path.
func composerWireBridge(t *testing.T) (*dsh.Client, string) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("resolve the test binary: %v", err)
	}
	runtimeRoot := t.TempDir()
	// normalizeConfig only proves the installed runtime exists; this test never
	// boots it.
	profile := filepath.Join(runtimeRoot, "node_modules", "@deepseek-ai", "dsh", "lib")
	if err := os.MkdirAll(profile, 0o755); err != nil {
		t.Fatalf("create the runtime directory: %v", err)
	}
	if err := os.WriteFile(filepath.Join(profile, "profile-boot.js"), []byte("// fake\n"), 0o600); err != nil {
		t.Fatalf("write the runtime marker: %v", err)
	}
	bridge := filepath.Join(t.TempDir(), composerBridgeMarker)
	if err := os.WriteFile(bridge, []byte("fake bridge\n"), 0o600); err != nil {
		t.Fatalf("write the bridge marker: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	client, err := dsh.New(ctx, dsh.Config{
		NodePath:         exe,
		RuntimeRoot:      runtimeRoot,
		BridgePath:       bridge,
		StateDir:         t.TempDir(),
		WorkingDirectory: t.TempDir(),
		PermissionMode:   "read-only",
	})
	if err != nil {
		t.Fatalf("start the fake bridge: %v", err)
	}
	t.Cleanup(func() { _ = client.Close() })
	return client, composerBridgeLogPath(bridge)
}

// composerWireRequest waits for the fake bridge's log to hold a request of op
// and returns its line.
func composerWireRequest(t *testing.T, logPath, op string) []byte {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for {
		if data, err := os.ReadFile(logPath); err == nil {
			for _, line := range bytes.Split(data, []byte("\n")) {
				var request struct {
					Op string `json:"op"`
				}
				if len(bytes.TrimSpace(line)) == 0 || json.Unmarshal(line, &request) != nil {
					continue
				}
				if request.Op == op {
					return line
				}
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("the fake bridge logged no %q request", op)
		}
		time.Sleep(time.Millisecond)
	}
}

// A send with staged receipts reaches the Host as an attachment-only prompt:
// readyComposerReceipts carries each settled receipt into SendWithAttachments'
// `{type:"file", receiptId}` parts (dsh.go:1214-1226), with no draft text.
func TestComposerSendPassesStagedReceipts(t *testing.T) {
	client, logPath := composerWireBridge(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "a.pdf")
	if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	a := &desktop{sessionID: "s1", client: client, sending: map[string]bool{}, ctx: context.Background()}
	a.project.Path = dir
	a.composerFiles = map[string][]*composerAttachment{
		"s1": {{Path: path, Name: "a.pdf", Size: 1, ReceiptID: "receipt-1"}},
	}
	a.sendWithGesture(false)

	var sent struct {
		SessionID   string `json:"sessionId"`
		Prompt      string `json:"prompt"`
		Mode        string `json:"mode"`
		Attachments []struct {
			Type      string `json:"type"`
			ReceiptID string `json:"receiptId"`
		} `json:"attachments"`
	}
	if err := json.Unmarshal(composerWireRequest(t, logPath, "send"), &sent); err != nil {
		t.Fatalf("decode the send request: %v", err)
	}
	if sent.SessionID != "s1" || sent.Prompt != "" {
		t.Fatalf("send addressed %q with prompt %q; want session s1 and no text", sent.SessionID, sent.Prompt)
	}
	if len(sent.Attachments) != 1 || sent.Attachments[0].Type != "file" || sent.Attachments[0].ReceiptID != "receipt-1" {
		t.Fatalf("send carried attachments %+v; want one file receipt-1", sent.Attachments)
	}
	if sent.Mode != "queue" {
		t.Fatalf("send mode = %q; want queue for an idle session", sent.Mode)
	}
	// The rail clears in the window's update after the Host accepted the prompt
	// (desktop.go:431), which needs the application's main loop; the clearing
	// itself is covered by TestComposerAttachmentRailAddsDedupesRemovesAndClears.
}

func TestComposerUploadUsesCapturedWorkspaceClientAfterSwitch(t *testing.T) {
	clientA, clientB := &dsh.Client{}, &dsh.Client{}
	dir := t.TempDir()
	path := filepath.Join(dir, "shot.png")
	if err := os.WriteFile(path, []byte("png payload"), 0o600); err != nil {
		t.Fatal(err)
	}
	oldRun, oldStage := composerRunUpload, composerStageUpload
	t.Cleanup(func() { composerRunUpload, composerStageUpload = oldRun, oldStage })
	var queued []func()
	composerRunUpload = func(run func()) { queued = append(queued, run) }
	var gotClient *dsh.Client
	var gotSession, gotPath string
	composerStageUpload = func(_ context.Context, client *dsh.Client, session, file string) (composerUpload, error) {
		gotClient, gotSession, gotPath = client, session, file
		return composerUpload{ReceiptID: "captured-host-receipt"}, nil
	}

	a := &desktop{ctx: context.Background(), client: clientA, sessionID: "session-a"}
	a.addComposerFiles(nil, []string{path})
	items := a.composerFiles["session-a"]
	if len(items) != 1 || len(queued) != 1 || !items[0].Uploading {
		t.Fatalf("intake did not queue one upload: items=%+v queued=%d", items, len(queued))
	}

	// The user can switch workspace/session before the queued worker runs. Its
	// receipt must still be requested from the Host that owns session-a.
	a.client, a.sessionID = clientB, "session-b"
	queued[0]()
	if gotClient != clientA || gotSession != "session-a" || gotPath != path {
		t.Fatalf("upload used client=%p session=%q path=%q; want captured client=%p session-a path=%q", gotClient, gotSession, gotPath, clientA, path)
	}
	if items[0].ReceiptID != "captured-host-receipt" || items[0].Uploading || items[0].Err != "" {
		t.Fatalf("captured Host did not settle the staged receipt: %+v", items[0])
	}
}

func TestUploadPathForClientCallsExactSessionHost(t *testing.T) {
	client, logPath := composerWireBridge(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "shot.png")
	payload := []byte("png payload")
	if err := os.WriteFile(path, payload, 0o600); err != nil {
		t.Fatal(err)
	}
	answer, err := uploadPathForClient(context.Background(), client, "session-a", path)
	if err != nil || answer.ReceiptID != "bridge-receipt" {
		t.Fatalf("upload result=%+v err=%v", answer, err)
	}
	var request struct {
		Service string            `json:"service"`
		Method  string            `json:"method"`
		Args    []json.RawMessage `json:"args"`
	}
	if err := json.Unmarshal(composerWireRequest(t, logPath, "call"), &request); err != nil {
		t.Fatal(err)
	}
	var session, encoded, name string
	if len(request.Args) != 3 || json.Unmarshal(request.Args[0], &session) != nil ||
		json.Unmarshal(request.Args[1], &encoded) != nil || json.Unmarshal(request.Args[2], &name) != nil {
		t.Fatalf("upload request args=%s", request.Args)
	}
	decoded, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || !bytes.Equal(decoded, payload) {
		t.Fatalf("upload bytes changed: %q err=%v", decoded, err)
	}
	if request.Service != "fileUploads" || request.Method != "upload" || session != "session-a" || name != "shot.png" {
		t.Fatalf("upload routed to %s.%s session=%q name=%q", request.Service, request.Method, session, name)
	}
}

// Exercise intake -> prompt serialization -> SDK bridge request. This is a
// fake-bridge wire regression, not a real Host upload or a desktop screenshot.
func TestComposerSendSerializesDesktopFileReferencesWithoutReceipts(t *testing.T) {
	client, logPath := composerWireBridge(t)
	dir, paths := writeComposerTestFiles(t, "a note.txt")
	folder := filepath.Join(dir, "my project")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	stubComposerAttachments(t, nil, "must-not-upload")
	a := &desktop{sessionID: "s1", client: client, sending: map[string]bool{}, ctx: context.Background()}
	a.project.Path = dir
	a.addComposerFiles(nil, []string{paths[0], folder})
	want := "@\"" + paths[0] + "\" @\"" + folder + "/\""
	a.sendWithGesture(false)
	var sent struct {
		SessionID   string            `json:"sessionId"`
		Prompt      string            `json:"prompt"`
		Mode        string            `json:"mode"`
		Attachments []json.RawMessage `json:"attachments"`
	}
	if err := json.Unmarshal(composerWireRequest(t, logPath, "send"), &sent); err != nil {
		t.Fatal(err)
	}
	if sent.SessionID != "s1" || sent.Mode != "queue" || sent.Prompt != want || len(sent.Attachments) != 0 {
		t.Fatalf("desktop references sent as %+v; want canonical absolute @paths and no receipts", sent)
	}
}

// Outer whitespace is normalized by prompt.ts:76-79, not by the SDK bridge.
func TestComposerSendTrimsOnlyOuterECMAScriptWhitespace(t *testing.T) {
	client, logPath := composerWireBridge(t)
	a := &desktop{sessionID: "s1", client: client, sending: map[string]bool{}, ctx: context.Background()}
	a.setComposerDraftText("\ufeff \tfirst line\n  inner  spaces\n\ufeff")
	a.sendWithGesture(false)
	var sent struct {
		Prompt string `json:"prompt"`
	}
	if err := json.Unmarshal(composerWireRequest(t, logPath, "send"), &sent); err != nil {
		t.Fatal(err)
	}
	if sent.Prompt != "first line\n  inner  spaces" {
		t.Fatalf("prompt=%q; outer BOM/whitespace must be removed but inner spacing retained", sent.Prompt)
	}
	if composerWhitespace('\u0085') || !composerWhitespace('\ufeff') {
		t.Fatal("ECMAScript whitespace excludes NEL and includes BOM")
	}
}
