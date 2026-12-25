package app

import (
	"bufio"
	"context"
	"encoding/json"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"dsh-mygo/internal/host/dsh"
	"dsh-mygo/internal/plugins/nativeplugin"
	"dsh-mygo/internal/ui/commandui"
	"github.com/egoist/mygo/ui"
)

const commandCleanupBridgeMarker = "command-cleanup-bridge"

func init() {
	if len(os.Args) == 2 && filepath.Base(os.Args[1]) == commandCleanupBridgeMarker {
		os.Exit(serveCommandCleanupBridge(os.Args[1]))
	}
}

// Only the remote command boundary is replaced. The real composer, richtext
// document, session draft store, attachment rail and settlement run unchanged.
func serveCommandCleanupBridge(path string) int {
	encoder := json.NewEncoder(os.Stdout)
	_ = encoder.Encode(map[string]any{"kind": "ready"})
	scanner := bufio.NewScanner(os.Stdin)
	for scanner.Scan() {
		line := append([]byte(nil), scanner.Bytes()...)
		file, err := os.OpenFile(path+".jsonl", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			return 1
		}
		_, _ = file.Write(append(line, '\n'))
		_ = file.Close()
		var request struct {
			ID      string `json:"requestId"`
			Op      string `json:"op"`
			Service string `json:"service"`
			Method  string `json:"method"`
		}
		if json.Unmarshal(line, &request) != nil {
			return 1
		}
		response := map[string]any{"kind": "response", "id": request.ID, "ok": true}
		if request.Op == "close" {
			_ = encoder.Encode(response)
			return 0
		}
		if request.Service == "commands" && request.Method == "list" {
			if _, err := os.Stat(path + ".catalog-hold"); err == nil {
				deadline := time.Now().Add(30 * time.Second)
				for {
					if _, err := os.Stat(path + ".catalog-release"); err == nil {
						break
					}
					if time.Now().After(deadline) {
						return 1
					}
					time.Sleep(time.Millisecond)
				}
			}
			if failure, err := os.ReadFile(path + ".catalog-error"); err == nil {
				response["ok"] = false
				response["error"] = map[string]any{"code": "test/catalog", "message": string(failure)}
			} else if _, err := os.Stat(path + ".catalog-empty"); err == nil {
				response["value"] = []dsh.CommandDescriptor{}
			} else {
				response["value"] = []dsh.CommandDescriptor{{DefinitionID: "@deepseek-ai/dsh-plan-mode", Name: "plan", Input: &dsh.CommandInput{Hint: "[off|message]", Attachments: true}}}
			}
		}
		if request.Service == "commands" && request.Method == "execute" {
			deadline := time.Now().Add(30 * time.Second)
			var outcome []byte
			for time.Now().Before(deadline) {
				outcome, err = os.ReadFile(path + ".settle")
				if err == nil {
					switch string(outcome) {
					case "success", "handler-error", "transport-error", "unmatched":
						break
					default:
						outcome = nil // Ignore a transient empty or partial file write.
					}
					if len(outcome) > 0 {
						break
					}
				}
				time.Sleep(time.Millisecond)
			}
			switch string(outcome) {
			case "success":
				response["value"] = dsh.CommandExecution{CommandID: "accepted", Result: dsh.CommandResult{Kind: "success", Text: "command accepted"}}
			case "handler-error":
				response["value"] = dsh.CommandExecution{CommandID: "failed", Result: dsh.CommandResult{Kind: "error", Text: "command rejected"}}
			case "transport-error":
				response["ok"] = false
				response["error"] = map[string]any{"code": "test/transport", "message": "command transport refused"}
			case "unmatched":
				response["value"] = nil
			default:
				response["ok"] = false
				response["error"] = map[string]any{"code": "test/invalid-settlement", "message": "command settlement marker was missing or invalid"}
			}
		}
		if request.Op == "send" {
			if _, err := os.Stat(path + ".send-hold"); err == nil {
				deadline := time.Now().Add(30 * time.Second)
				for {
					if _, err := os.Stat(path + ".send-release"); err == nil {
						break
					}
					if time.Now().After(deadline) {
						return 1
					}
					time.Sleep(time.Millisecond)
				}
			}
		}
		if encoder.Encode(response) != nil {
			return 1
		}
	}
	return 0
}

type commandCleanupFixture struct {
	a      *desktop
	view   *ui.Tester
	bridge string
}

func newCommandCleanupFixture(t *testing.T) commandCleanupFixture {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	lib := filepath.Join(root, "node_modules", "@deepseek-ai", "dsh", "lib")
	if err := os.MkdirAll(lib, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(lib, "profile-boot.js"), []byte("// test transport only\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	bridge := filepath.Join(t.TempDir(), commandCleanupBridgeMarker)
	if err := os.WriteFile(bridge, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	t.Cleanup(cancel)
	client, err := dsh.New(ctx, dsh.Config{NodePath: exe, RuntimeRoot: root, BridgePath: bridge, StateDir: t.TempDir(), WorkingDirectory: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	a, _ := composerPersistenceFixture(t)
	a.ctx, a.client, a.focusInput = ctx, client, true
	a.sessions = []dsh.Session{{ID: "reference-1", Title: "参考会话"}}
	a.settings.modelsClient, a.settings.modelsLoaded, a.settings.permissionsLoaded = client, true, true
	previous := captureHostCommandCache()
	t.Cleanup(func() { restoreHostCommandCache(previous) })
	seedHostCommandCache(a.sessionID, []dsh.CommandDescriptor{{DefinitionID: "@deepseek-ai/dsh-plan-mode", Name: "plan", Input: &dsh.CommandInput{Hint: "[off|message]", Attachments: true}}})
	hostCommandsCache.Lock()
	hostCommandsCache.source = client
	hostCommandsCache.Unlock()
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Padding(24).Children(func() {
			if ui.Button(c, "切换会话").Clicked() {
				id := "two"
				if a.sessionID == "two" {
					id = "one"
				}
				if a.activateComposerSession(id, false) {
					a.sessionID = id
					a.focusInput = true
				}
			}
			ui.Column(c.Key("command-flow")).FillWidth().Children(func() {
				for _, message := range a.transcript.rows {
					if message.Command != nil {
						a.commandView(c, message)
					}
				}
			})
			if a.notice != "" {
				appText(c, a.notice)
			}
			ui.Spacer(c)
			a.composerCard(c)
		})
	}, 1000, 620)
	view.SetLocale("zh-CN")
	view.Frame()
	return commandCleanupFixture{a, view, bridge}
}

func (f commandCleanupFixture) staged(name, receipt string) *composerAttachment {
	item := &composerAttachment{Name: name, Path: filepath.Join(f.a.project.Path, name), ReceiptID: receipt, Size: 7, MediaType: "application/pdf"}
	if f.a.composerFiles == nil {
		f.a.composerFiles = make(map[string][]*composerAttachment)
	}
	f.a.composerFiles[f.a.sessionID] = append(f.a.composerFiles[f.a.sessionID], item)
	return item
}

func commandCleanupWait(t *testing.T, view *ui.Tester, ready func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		view.Frame()
		if ready() {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("command settlement did not reach the native composer; visible text=%q", view.Texts())
		}
		time.Sleep(time.Millisecond)
	}
}

func (f commandCleanupFixture) submitted(t *testing.T) []json.RawMessage {
	t.Helper()
	var args []json.RawMessage
	commandCleanupWait(t, f.view, func() bool {
		data, _ := os.ReadFile(f.bridge + ".jsonl")
		for _, line := range strings.Split(string(data), "\n") {
			var request struct {
				Service, Method string
				Args            []json.RawMessage
			}
			if json.Unmarshal([]byte(line), &request) == nil && request.Service == "commands" && request.Method == "execute" {
				args = request.Args
				return true
			}
		}
		return false
	})
	return args
}

func (f commandCleanupFixture) settle(t *testing.T, outcome string) {
	t.Helper()
	args := f.submitted(t)
	var attachments []dsh.AttachmentRef
	if len(args) != 3 || json.Unmarshal(args[2], &attachments) != nil {
		t.Fatalf("invalid command envelope: %s", args)
	}
	commits := outcome == "success" || outcome == "handler-error" && len(attachments) == 0
	if err := os.WriteFile(f.bridge+".settle", []byte(outcome), 0o600); err != nil {
		t.Fatal(err)
	}
	commandCleanupWait(t, f.view, func() bool {
		if commits {
			doc := f.a.composerDraftDocument()
			return !doc.CanUndo() && !doc.CanRedo()
		}
		return f.a.notice != ""
	})
	f.view.Frame()
}

func (f commandCleanupFixture) commandFlow(t *testing.T, outcome string) {
	t.Helper()
	kind, text := "success", "command accepted"
	if outcome == "handler-error" {
		kind, text = "error", "command rejected"
	}
	for _, event := range []map[string]any{
		{"seq": 1, "type": "command/run", "data": map[string]any{"commandId": "flow-command", "name": "plan", "args": "Review"}},
		{"seq": 2, "type": "command/done", "data": map[string]any{"commandId": "flow-command", "kind": kind, "text": text}},
	} {
		raw, err := json.Marshal(event)
		if err != nil {
			t.Fatal(err)
		}
		f.a.transcript.applyDurable(raw)
	}
	f.view.Frame()
}

func commandCleanupImage(t *testing.T, view *ui.Tester, name string) {
	t.Helper()
	dir := os.Getenv("DSH_MYGO_COMMAND_CLEANUP_EVIDENCE")
	if dir == "" {
		dir = t.ArtifactDir()
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(filepath.Join(dir, strings.NewReplacer("/", "_", "\\", "_").Replace(name)+".png"))
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(file, view.Image()); err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestCommandCleanupNativeSuccessAliasCanonical(t *testing.T) {
	for _, token := range []string{"/计划", "/plan"} {
		t.Run(token, func(t *testing.T) {
			f := newCommandCleanupFixture(t)
			f.staged("submitted.pdf", "receipt-submitted")
			f.view.Frame()
			f.view.Type(token + " Review @参考")
			f.view.Frame()
			if err := f.view.Click("参考会话"); err != nil {
				t.Fatal(err)
			}
			f.view.Type("temporary")
			f.view.Key(ui.Cmd, ui.KeyZ)
			f.view.Frame()
			doc := f.a.composerDraftDocument()
			if len(f.a.composerDraftReferences()) != 1 || !doc.CanUndo() || !doc.CanRedo() {
				t.Fatal("fixture must expose a native reference atom and both undo/redo histories")
			}
			commandCleanupImage(t, f.view, "before-"+strings.TrimPrefix(token, "/"))
			f.view.Key(0, ui.KeyEnter)
			args := f.submitted(t)
			var line string
			var attachments []dsh.AttachmentRef
			if len(args) != 3 || json.Unmarshal(args[1], &line) != nil || !strings.HasPrefix(line, "/plan ") || json.Unmarshal(args[2], &attachments) != nil || len(attachments) != 1 || attachments[0].ReceiptID != "receipt-submitted" {
				t.Fatalf("wrong canonical command envelope: %s", args)
			}
			f.commandFlow(t, "success")
			f.settle(t, "success")
			if f.a.notice != "" || strings.Count(strings.Join(f.view.Texts(), "\n"), "command accepted") != 1 {
				t.Fatalf("admitted success was echoed outside its durable command flow: notice=%q texts=%v", f.a.notice, f.view.Texts())
			}
			if f.a.draft != "" || f.a.composerPromptText() != "" || doc.Text().Len() != 0 || len(f.a.composerDraftReferences()) != 0 || doc.CanUndo() || doc.CanRedo() || len(f.a.composerAttachmentList()) != 0 || f.view.HasText("submitted.pdf") {
				t.Fatal("successful command retained submitted text, atoms, history or attachment rail")
			}
			f.view.Key(ui.Cmd, ui.KeyZ)
			f.view.Frame()
			if f.a.draft != "" || len(f.a.composerDraftReferences()) != 0 {
				t.Fatal("native undo resurrected a submitted command")
			}
			commandCleanupImage(t, f.view, "success-"+strings.TrimPrefix(token, "/"))
			if !f.view.Focused("消息") {
				t.Fatal("successful command settlement did not return focus to the composer")
			}
			f.view.Type("new draft after settlement")
			fresh := f.staged("after-settlement.pdf", "receipt-after")
			f.view.Frame()
			f.view.Frame()
			if f.a.draft != "new draft after settlement" || !reflect.DeepEqual(f.a.composerAttachmentList(), []*composerAttachment{fresh}) || !doc.CanUndo() {
				t.Fatalf("post-settlement edit was lost: draft=%q attachments=%+v want=%+v undo=%v", f.a.draft, f.a.composerAttachmentList(), fresh, doc.CanUndo())
			}
		})
	}
}

func TestCommandCleanupNativeHandlerErrorWithoutAttachmentsCommitsDraft(t *testing.T) {
	f := newCommandCleanupFixture(t)
	f.view.Type("/计划 Review @参考")
	f.view.Frame()
	if err := f.view.Click("参考会话"); err != nil {
		t.Fatal(err)
	}
	f.view.Type("temporary")
	f.view.Key(ui.Cmd, ui.KeyZ)
	f.view.Frame()
	doc := f.a.composerDraftDocument()
	if len(f.a.composerDraftReferences()) != 1 || !doc.CanUndo() || !doc.CanRedo() {
		t.Fatal("fixture must expose a native reference atom and both undo/redo histories")
	}
	f.view.Key(0, ui.KeyEnter)
	args := f.submitted(t)
	var attachments []dsh.AttachmentRef
	if len(args) != 3 || json.Unmarshal(args[2], &attachments) != nil || len(attachments) != 0 {
		t.Fatalf("attachment-free command envelope = %s", args)
	}
	f.commandFlow(t, "handler-error")
	f.settle(t, "handler-error")
	commandCleanupImage(t, f.view, "handler-error-no-attachments")
	if f.a.notice != "" || strings.Count(strings.Join(f.view.Texts(), "\n"), "command rejected") != 1 {
		t.Fatalf("admitted handler error was hidden or echoed outside its durable command flow: notice=%q texts=%v", f.a.notice, f.view.Texts())
	}
	if f.a.draft != "" || f.a.composerPromptText() != "" || doc.Text().Len() != 0 || len(f.a.composerDraftReferences()) != 0 || doc.CanUndo() || doc.CanRedo() {
		t.Fatal("admitted attachment-free handler error retained submitted text, atoms or history")
	}
	f.view.Key(ui.Cmd, ui.KeyZ)
	f.view.Frame()
	if f.a.draft != "" || len(f.a.composerDraftReferences()) != 0 {
		t.Fatal("native undo resurrected a committed command after its handler error")
	}
}

func TestCommandCleanupNativeHandlerErrorWithoutAttachmentsKeepsConcurrentEdits(t *testing.T) {
	f := newCommandCleanupFixture(t)
	f.view.Type("/计划 Review ")
	f.view.Key(0, ui.KeyEnter)
	f.submitted(t)
	f.view.Type("下一条 @参考")
	f.view.Frame()
	if err := f.view.Click("参考会话"); err != nil {
		t.Fatal(err)
	}
	fresh := f.staged("next.pdf", "receipt-next")
	f.view.Frame()
	f.commandFlow(t, "handler-error")
	f.settle(t, "handler-error")
	if f.a.notice != "" || !strings.HasPrefix(f.a.draft, "下一条 ") || len(f.a.composerDraftReferences()) != 1 || f.a.composerDraftReferences()[0].ID != "reference-1" || !reflect.DeepEqual(f.a.composerAttachmentList(), []*composerAttachment{fresh}) || !f.view.HasText("next.pdf") {
		t.Fatalf("attachment-free handler error lost concurrent edits or attachments: notice=%q draft=%q refs=%+v files=%+v", f.a.notice, f.a.draft, f.a.composerDraftReferences(), f.a.composerAttachmentList())
	}
	if strings.Count(strings.Join(f.view.Texts(), "\n"), "command rejected") != 1 {
		t.Fatalf("handler outcome must appear once in its persistent command row: %v", f.view.Texts())
	}
	f.view.Key(ui.Cmd, ui.KeyZ)
	f.view.Frame()
	if strings.HasPrefix(f.a.draft, "/计划") || len(f.a.composerDraftReferences()) != 1 {
		t.Fatal("undo restored the committed command or lost the new reference")
	}
	commandCleanupImage(t, f.view, "handler-error-concurrent-new-draft")
}

func TestCommandCleanupNativeFailureKeepsDraftAndRail(t *testing.T) {
	for _, tc := range []struct {
		name, outcome string
		attached      bool
	}{
		{"handler-error", "handler-error", true},
		{"transport-error", "transport-error", true},
		{"unmatched", "unmatched", true},
		{"transport-error-no-attachments", "transport-error", false},
		{"unmatched-no-attachments", "unmatched", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newCommandCleanupFixture(t)
			var files []*composerAttachment
			if tc.attached {
				files = append(files, f.staged("retry.pdf", "receipt-retry"))
			}
			f.view.Frame()
			f.view.Type("/计划 correct me")
			f.view.Frame()
			expected := f.a.composerDraftSnapshot()
			f.view.Key(0, ui.KeyEnter)
			f.submitted(t)
			f.settle(t, tc.outcome)
			if !composerSnapshotsEqual(expected, f.a.composerDraftSnapshot()) || !reflect.DeepEqual(f.a.composerAttachmentList(), files) || !f.a.composerDraftDocument().CanUndo() || tc.attached && !f.view.HasText("retry.pdf") {
				t.Fatal("command failure changed the editable draft, history or retry attachment")
			}
			if tc.outcome == "handler-error" && (f.a.notice != "command rejected" || !f.view.HasText("command rejected")) {
				t.Fatal("attached handler error notification was hidden")
			}
			commandCleanupImage(t, f.view, tc.name)
		})
	}
}

func (f commandCleanupFixture) commands(commands ...dsh.CommandDescriptor) {
	seedHostCommandCache(f.a.sessionID, commands)
	hostCommandsCache.Lock()
	hostCommandsCache.source = f.a.client
	hostCommandsCache.Unlock()
}

func commandDirectorySendCalls(t *testing.T, bridge string) int {
	t.Helper()
	data, err := os.ReadFile(bridge + ".jsonl")
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	calls := 0
	for _, line := range strings.Split(string(data), "\n") {
		var request struct{ Op string }
		if json.Unmarshal([]byte(line), &request) == nil && request.Op == "send" {
			calls++
		}
	}
	return calls
}

func commandCleanupExecuteCalls(t *testing.T, bridge string) int {
	t.Helper()
	data, err := os.ReadFile(bridge + ".jsonl")
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	calls := 0
	for _, line := range strings.Split(string(data), "\n") {
		var request struct{ Service, Method string }
		if json.Unmarshal([]byte(line), &request) == nil && request.Service == "commands" && request.Method == "execute" {
			calls++
		}
	}
	return calls
}

func TestCommandCleanupNativeUnsupportedEnterKeepsEnvelopeWithoutHostCall(t *testing.T) {
	for _, tc := range []struct {
		name, line string
		input      *dsh.CommandInput
	}{
		{"bare", "/status-test", nil},
		{"claim-with-arguments", "/status-test details", &dsh.CommandInput{}},
		{"claim-with-attachment-only", "/status-test", &dsh.CommandInput{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newCommandCleanupFixture(t)
			f.commands(dsh.CommandDescriptor{Name: "status-test", Input: tc.input})
			file := f.staged("keep.pdf", "receipt-keep")
			if err := os.WriteFile(f.bridge+".settle", []byte("success"), 0o600); err != nil {
				t.Fatal(err)
			}
			f.view.Frame()
			f.view.Type(tc.line)
			f.view.Key(0, ui.KeyEscape)
			f.view.Frame()
			expected := f.a.composerDraftSnapshot()
			f.view.Key(0, ui.KeyEnter)
			commandCleanupWait(t, f.view, func() bool { return f.a.notice != "" })
			f.view.Frame()
			commandCleanupImage(t, f.view, "unsupported-enter-"+tc.name)
			if calls := commandCleanupExecuteCalls(t, f.bridge); calls != 0 {
				t.Fatalf("unsupported Enter called Host %d times instead of refusing locally", calls)
			}
			if f.a.notice != "/status-test 不接受附件，请先移除附件" || !composerSnapshotsEqual(expected, f.a.composerDraftSnapshot()) || !reflect.DeepEqual(f.a.composerAttachmentList(), []*composerAttachment{file}) || !f.view.HasText("keep.pdf") || !f.a.composerDraftDocument().CanUndo() {
				t.Fatalf("unsupported Enter lost its local refusal or editable envelope: notice=%q draft=%q", f.a.notice, f.a.draft)
			}
		})
	}
}

func TestCommandCleanupNativeBareMenuRunsWithoutComposerAttachments(t *testing.T) {
	for _, state := range []string{"ready", "uploading", "failed"} {
		t.Run(state, func(t *testing.T) {
			f := newCommandCleanupFixture(t)
			f.commands(dsh.CommandDescriptor{Name: "status-test"})
			file := f.staged("keep.pdf", "receipt-keep")
			if state == "uploading" {
				file.Uploading, file.ReceiptID = true, ""
			} else if state == "failed" {
				file.Err, file.ReceiptID = "upload failed", ""
			}
			if err := os.WriteFile(f.bridge+".settle", []byte("success"), 0o600); err != nil {
				t.Fatal(err)
			}
			f.view.Frame()
			f.view.Type("keep /status-test")
			f.view.Frame()
			if err := f.view.Click("status-test"); err != nil {
				t.Fatal(err)
			}
			args := f.submitted(t)
			var line string
			var attachments []dsh.AttachmentRef
			if len(args) != 3 || json.Unmarshal(args[1], &line) != nil || line != "/status-test" || json.Unmarshal(args[2], &attachments) != nil || len(attachments) != 0 {
				t.Fatalf("detached menu execution carried the composer envelope: %s", args)
			}
			f.view.Frame()
			commandCleanupImage(t, f.view, "bare-menu-"+state)
			if f.a.draft != "keep " || !reflect.DeepEqual(f.a.composerAttachmentList(), []*composerAttachment{file}) || !f.view.HasText("keep.pdf") {
				t.Fatalf("detached menu execution consumed unrelated draft or attachments: draft=%q attachments=%+v", f.a.draft, f.a.composerAttachmentList())
			}
		})
	}
}

func TestCommandCleanupNativeAttachmentOnlyAcceptingClaimExecutes(t *testing.T) {
	f := newCommandCleanupFixture(t)
	f.staged("only.pdf", "receipt-only")
	f.view.Frame()
	f.view.Type("/计划")
	f.view.Key(0, ui.KeyEscape)
	f.view.Frame()
	f.view.Key(0, ui.KeyEnter)
	args := f.submitted(t)
	var line string
	var attachments []dsh.AttachmentRef
	if len(args) != 3 || json.Unmarshal(args[1], &line) != nil || strings.TrimSpace(line) != "/plan" || json.Unmarshal(args[2], &attachments) != nil || len(attachments) != 1 || attachments[0].ReceiptID != "receipt-only" {
		t.Fatalf("attachment-only accepting claim envelope = %s", args)
	}
	f.settle(t, "success")
	if f.a.draft != "" || len(f.a.composerAttachmentList()) != 0 || f.view.HasText("only.pdf") {
		t.Fatal("accepted attachment-only command did not commit its envelope")
	}
	commandCleanupImage(t, f.view, "attachment-only-accepting-claim")
}

func commandCleanupNativeUI(t *testing.T, f commandCleanupFixture, decoration, action bool) *nativeplugin.Runtime {
	t.Helper()
	ir, err := nativeplugin.ParseIR([]byte(nativeFileContextDocument))
	if err != nil {
		t.Fatal(err)
	}
	options := nativeplugin.Options{Session: nativeplugin.BoundCommandSession(f.a.sessionID), Host: nativeplugin.HostServices{Sessions: f.a.nativeSessionsCatalog(), ConsumeCommandToken: f.a.consumeNativeCommandToken, FocusCommandComposer: f.a.focusNativeCommandComposer}}
	register := "register"
	if decoration {
		register = "decorate"
		options.Commands = []commandui.HostCommand{{Name: "native-test", Label: "Native test"}}
	}
	spec := "{kind:'popupSelect',options:async()=>[{id:'one',label:'One'}],onSelect:async()=>{}}"
	if action {
		spec = "{kind:'action',run:session=>ctx.log('action:'+session.sessionId)}"
	}
	runtime, err := nativeplugin.New(ir, []byte("globalThis.__np={apply:function(ctx){ctx.commandUi."+register+"({name:'native-test',ui:"+spec+"})}}"), options)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = runtime.Close() })
	f.a.nativePlugins.Runtimes = []*nativeplugin.Runtime{runtime}
	if len(runtime.Problems()) != 0 {
		t.Fatalf("native command load problems=%v", runtime.Problems())
	}
	return runtime
}

func TestCommandCleanupNativeUIEnterAttachmentPolicy(t *testing.T) {
	for _, tc := range []struct {
		name       string
		decoration bool
		action     bool
	}{
		{"contribution-popup", false, false},
		{"decoration-popup", true, false},
		{"contribution-action", false, true},
		{"decoration-action", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newCommandCleanupFixture(t)
			f.commands(dsh.CommandDescriptor{Name: "native-test", Input: &dsh.CommandInput{Attachments: true}})
			runtime := commandCleanupNativeUI(t, f, tc.decoration, tc.action)
			file := f.staged("keep.pdf", "receipt-keep")
			f.view.Frame()
			f.view.Type("/native-test")
			f.view.Key(0, ui.KeyEscape)
			f.view.Frame()
			f.view.Key(0, ui.KeyEnter)
			f.view.Frame()
			popup, err := runtime.CommandPopup(f.a.sessionID)
			if err != nil {
				t.Fatal(err)
			}
			ran := false
			for _, problem := range runtime.Problems() {
				if problem.Code == "plugin_log" && problem.Message == "action:one" {
					ran = true
				}
			}
			commandCleanupImage(t, f.view, "native-enter-"+tc.name)
			if popup.Open || ran != tc.action || commandCleanupExecuteCalls(t, f.bridge) != 0 || !reflect.DeepEqual(f.a.composerAttachmentList(), []*composerAttachment{file}) || !f.view.HasText("keep.pdf") {
				t.Fatalf("native attachment Enter policy: popup=%+v action=%v attachments=%+v", popup, ran, f.a.composerAttachmentList())
			}
			if tc.action {
				if f.a.draft != "" {
					t.Fatalf("native action did not consume its bare token: %q", f.a.draft)
				}
			} else if f.a.draft != "/native-test" || f.a.notice != "/native-test 不接受附件，请先移除附件" || !f.a.composerDraftDocument().CanUndo() {
				t.Fatalf("native popup Enter lost its local refusal or editable draft: notice=%q draft=%q", f.a.notice, f.a.draft)
			}
		})
	}
}

func TestCommandCleanupNativeDecoratedArguedEnterUsesHostAttachmentClaim(t *testing.T) {
	f := newCommandCleanupFixture(t)
	f.commands(dsh.CommandDescriptor{Name: "native-test", Input: &dsh.CommandInput{Attachments: true}})
	runtime := commandCleanupNativeUI(t, f, true, false)
	f.staged("host.pdf", "receipt-host")
	f.view.Frame()
	f.view.Type("/native-test details")
	f.view.Frame()
	f.view.Key(0, ui.KeyEnter)
	args := f.submitted(t)
	var line string
	var attachments []dsh.AttachmentRef
	if len(args) != 3 || json.Unmarshal(args[1], &line) != nil || line != "/native-test details" || json.Unmarshal(args[2], &attachments) != nil || len(attachments) != 1 || attachments[0].ReceiptID != "receipt-host" {
		t.Fatalf("decorated argued command envelope=%s", args)
	}
	f.settle(t, "success")
	popup, err := runtime.CommandPopup(f.a.sessionID)
	if err != nil || popup.Open || f.a.draft != "" || len(f.a.composerAttachmentList()) != 0 {
		t.Fatalf("argued Enter did not bypass bare decoration: popup=%+v error=%v draft=%q", popup, err, f.a.draft)
	}
	commandCleanupImage(t, f.view, "decorated-argued-host-claim")
}

func TestCommandCleanupNativeSettlementKeepsNewEditsAndAttachments(t *testing.T) {
	for _, edit := range []string{"suffix", "replacement", "same-label-reference"} {
		t.Run(edit, func(t *testing.T) {
			f := newCommandCleanupFixture(t)
			sent := f.staged("submitted.pdf", "receipt-submitted")
			f.view.Frame()
			f.view.Type("/计划 Review ")
			f.a.insertComposerReference(composerReference{Kind: composerReferenceSession, ID: "old", Title: "同名"})
			f.view.Frame()
			f.view.Key(0, ui.KeyEnter)
			f.submitted(t)
			if edit == "suffix" {
				f.view.Type("下一条 @参考")
				if err := f.view.Click("参考会话"); err != nil {
					t.Fatal(err)
				}
			} else {
				f.view.Key(ui.Cmd, ui.KeyA)
				f.view.Key(0, ui.KeyBackspace)
				if edit == "replacement" {
					f.view.Type("全新草稿")
				} else {
					f.view.Type("/计划 Review ")
					f.a.insertComposerReference(composerReference{Kind: composerReferenceSession, ID: "new", Title: "同名"})
				}
			}
			fresh := f.staged("new.pdf", "receipt-new")
			uploading := f.staged("pending.pdf", "")
			uploading.Uploading = true
			failed := f.staged("failed.pdf", "")
			failed.Err = "retry"
			f.view.Frame()
			current := f.a.composerDraftSnapshot()
			f.settle(t, "success")
			if edit == "suffix" {
				if !strings.HasPrefix(f.a.draft, "下一条 ") || len(f.a.composerDraftReferences()) != 1 || f.a.composerDraftReferences()[0].ID != "reference-1" || f.a.composerDraftDocument().CanUndo() || f.a.composerDraftDocument().CanRedo() {
					t.Fatalf("submitted prefix was not removed without losing suffix semantics: %q %+v", f.a.draft, f.a.composerDraftReferences())
				}
			} else if !composerSnapshotsEqual(current, f.a.composerDraftSnapshot()) {
				t.Fatal("old success deleted a newer replacement or same-label reference")
			}
			if f.a.composerDraftDocument().CanUndo() || f.a.composerDraftDocument().CanRedo() {
				t.Fatal("old success left undo history that can resurrect its submitted content")
			}
			if !reflect.DeepEqual(f.a.composerAttachmentList(), []*composerAttachment{fresh, uploading, failed}) || sent.uploadRevision != 1 || f.view.HasText("submitted.pdf") {
				t.Fatalf("success did not release only submitted attachment identities: %+v", f.a.composerAttachmentList())
			}
			commandCleanupImage(t, f.view, "concurrent-"+edit)
		})
	}
}

func TestCommandCleanupNativeSettlementStaysWithSubmittedSession(t *testing.T) {
	f := newCommandCleanupFixture(t)
	f.staged("one-sent.pdf", "receipt-one")
	f.view.Frame()
	f.view.Type("/计划 one")
	f.view.Key(0, ui.KeyEnter)
	f.submitted(t)
	if err := f.view.Click("切换会话"); err != nil {
		t.Fatal(err)
	}
	f.view.Type("two remains")
	other := f.staged("two-new.pdf", "receipt-two")
	f.view.Frame()
	if err := os.WriteFile(f.bridge+".settle", []byte("success"), 0o600); err != nil {
		t.Fatal(err)
	}
	commandCleanupWait(t, f.view, func() bool { return len(f.a.composerFiles["one"]) == 0 })
	if f.a.sessionID != "two" || f.a.draft != "two remains" || !reflect.DeepEqual(f.a.composerAttachmentList(), []*composerAttachment{other}) || f.a.store.Snapshot().Projects[0].ComposerDraft("one").Text != "" {
		t.Fatal("late command settlement changed the selected session or kept the submitted stored draft")
	}
	if err := f.view.Click("切换会话"); err != nil {
		t.Fatal(err)
	}
	f.view.Frame()
	if f.a.draft != "" || len(f.a.composerAttachmentList()) != 0 || f.a.composerDraftDocument().CanUndo() || f.a.composerDraftDocument().CanRedo() {
		t.Fatal("returning to the submitted session resurrected draft/history/rail")
	}
	commandCleanupImage(t, f.view, "session-one-returned")
}

func TestCommandCleanupNativePendingUploadsKeepEnvelope(t *testing.T) {
	for _, state := range []string{"uploading", "failed"} {
		t.Run(state, func(t *testing.T) {
			f := newCommandCleanupFixture(t)
			f.staged("ready.pdf", "receipt-ready")
			pending := f.staged("pending.pdf", "")
			pending.Uploading = state == "uploading"
			if state == "failed" {
				pending.Err = "upload failed"
			}
			f.view.Frame()
			f.view.Type("/计划 wait for all files")
			f.view.Key(0, ui.KeyEnter)
			f.view.Frame()
			if f.a.notice == "" || len(f.a.composerAttachmentList()) != 2 || f.a.draft != "/计划 wait for all files" {
				t.Fatal("pending command uploads were silently omitted rather than held for correction")
			}
		})
	}
}
