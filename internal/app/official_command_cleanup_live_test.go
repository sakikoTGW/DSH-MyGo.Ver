package app

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

// This opt-in smoke boots the supported Host composition in fresh state. It
// enters plan mode without a model prompt, then submits /plan off with a real
// uploaded receipt to exercise its keyless, attachment-preserving error.
func TestCommandCleanupLiveIsolatedHost(t *testing.T) {
	root := os.Getenv("DSH_MYGO_RUNTIME_ROOT")
	if root == "" {
		t.Skip("set DSH_MYGO_RUNTIME_ROOT for isolated Host command cleanup smoke")
	}
	manifest, err := os.ReadFile(filepath.Join(root, "node_modules", "@deepseek-ai", "dsh", "package.json"))
	if err != nil {
		t.Fatal(err)
	}
	var runtime struct{ Version string }
	if err := json.Unmarshal(manifest, &runtime); err != nil {
		t.Fatal(err)
	}
	t.Logf("actual Host runtime %s; behavior specification pinned to 0.2.3-alpha.2", runtime.Version)
	node, err := exec.LookPath("node.exe")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	state, working := t.TempDir(), t.TempDir()
	client, err := dsh.New(ctx, dsh.Config{NodePath: node, RuntimeRoot: root, StateDir: state, ManagementStateDir: state, WorkingDirectory: working})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	previous := captureHostCommandCache()
	defer restoreHostCommandCache(previous)
	session, err := client.Create(ctx, working)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Open(ctx, working, session.ID); err != nil {
		t.Fatal(err)
	}
	connection, err := client.RetainSession(ctx, session.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	commands, err := client.ListCommands(ctx, session.ID)
	if err != nil {
		t.Fatal(err)
	}
	var plan *dsh.CommandDescriptor
	for index := range commands {
		if commands[index].DefinitionID == "@deepseek-ai/dsh-plan-mode" {
			plan = &commands[index]
		}
	}
	if plan == nil || plan.Input == nil || !plan.Input.Attachments {
		t.Fatalf("Host plan claim descriptor unavailable: %+v", commands)
	}
	seedHostCommandCache(session.ID, commands)
	hostCommandsCache.Lock()
	hostCommandsCache.source = client
	hostCommandsCache.Unlock()
	a := &desktop{ctx: ctx, client: client, sessionID: session.ID, focusInput: true}
	a.project.Path = working
	a.settings.modelsClient, a.settings.modelsLoaded, a.settings.permissionsLoaded = client, true, true
	view := planCommandParityView(a)
	view.SetLocale("zh-CN")
	view.Frame()
	// Pick a localized claim through the native menu before Enter. Picking the
	// claim must not execute it or consume the draft before submission.
	if err := view.Click("打开命令菜单"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if err := view.Click("计划"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if strings.TrimSpace(a.draft) != "/计划" || !a.composerDraftDocument().CanUndo() {
		t.Fatalf("native Host menu did not retain an editable localized claim: %q", a.draft)
	}
	commandCleanupImage(t, view, "live-before-success")
	view.Key(0, ui.KeyEnter)
	for _, expected := range []string{"success", "error"} {
		settled := false
		for !settled {
			select {
			case event, ok := <-connection.Events():
				if !ok || event.Type == "error" {
					t.Fatalf("real Host stream closed or failed: %+v", event)
				}
				a.sessionMeta.apply(event.Raw)
				if event.Type == "command/done" {
					var done struct{ Data struct{ Kind, Text string } }
					if err := json.Unmarshal(event.Raw, &done); err != nil || done.Data.Kind != expected {
						t.Fatalf("expected real Host %s outcome: %s (%v)", expected, event.Raw, err)
					}
					t.Logf("actual command/done: %s", event.Raw)
					settled = true
				}
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
		}
		commandCleanupWait(t, view, func() bool {
			if expected == "success" {
				return a.draft == "" && !a.composerDraftDocument().CanUndo()
			}
			return a.notice != ""
		})
		view.Frame()
		if expected == "error" {
			if a.draft != "/计划 off" || len(a.composerAttachmentList()) != 1 || !view.HasText("real-receipt.txt") || !a.composerDraftDocument().CanUndo() {
				t.Fatal("real Host handler failure did not preserve the native draft and attachment rail")
			}
			commandCleanupImage(t, view, "live-handler-error-kept")
			break
		}
		if a.draft != "" || a.composerPromptText() != "" || a.composerDraftDocument().CanUndo() || a.composerDraftDocument().CanRedo() || len(a.composerDraftReferences()) != 0 {
			t.Fatal("real Host success retained submitted content or editor history")
		}
		view.Key(ui.Cmd, ui.KeyZ)
		view.Frame()
		if a.draft != "" {
			t.Fatal("native undo resurrected a real Host command")
		}
		commandCleanupImage(t, view, "live-success-cleared")
		path := filepath.Join(working, "real-receipt.txt")
		if err := os.WriteFile(path, []byte("isolated command receipt\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		upload, err := uploadPathForClient(ctx, client, session.ID, path)
		if err != nil || upload.ReceiptID == "" {
			t.Fatalf("real Host file staging failed: %+v (%v)", upload, err)
		}
		t.Logf("real Host upload returned receipt: %s", upload.ReceiptID)
		a.composerFiles = map[string][]*composerAttachment{session.ID: {{Name: "real-receipt.txt", Path: path, ReceiptID: upload.ReceiptID, Size: 25, MediaType: "text/plain"}}}
		a.notice = ""
		view.Frame()
		view.Type("/计划 off")
		view.Key(0, ui.KeyEnter)
	}
}
