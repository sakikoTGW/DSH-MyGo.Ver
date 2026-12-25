package app

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

func TestCommandBareEnterLocalRefusalKeepsDraft(t *testing.T) {
	for _, state := range []string{"disconnected", "read-only"} {
		t.Run(state, func(t *testing.T) {
			f := newCommandCleanupFixture(t)
			f.commands(dsh.CommandDescriptor{Name: "compact"})
			f.view.Frame()
			f.view.Type("/compact")
			f.view.Key(0, ui.KeyEscape)
			f.view.Frame()
			expected := f.a.composerDraftSnapshot()
			wantNotice := "只读"
			if state == "disconnected" {
				f.a.client = nil
				wantNotice = "未连接"
			} else {
				f.a.readOnlySession = true
			}
			f.view.Key(0, ui.KeyEnter)
			f.view.Frame()
			if !composerSnapshotsEqual(expected, f.a.composerDraftSnapshot()) || !strings.Contains(f.a.notice, wantNotice) {
				t.Fatalf("%s bare Enter lost its refused draft or notice: draft=%q notice=%q", state, f.a.draft, f.a.notice)
			}
			if calls := commandCleanupExecuteCalls(t, f.bridge); calls != 0 {
				t.Fatalf("%s bare Enter reached the Host %d times", state, calls)
			}
			commandCleanupImage(t, f.view, "bare-enter-"+state)
		})
	}
}

// The alpha.2 bare-Enter path consumes its token before the detached RPC,
// unlike an input claim whose failed submission keeps its editable draft.
func TestCommandBareEnterConsumesBeforeDetachedResponse(t *testing.T) {
	for _, outcome := range []string{"success", "handler-error", "transport-error", "unmatched"} {
		t.Run(outcome, func(t *testing.T) {
			f := newCommandCleanupFixture(t)
			t.Cleanup(func() { _ = os.WriteFile(f.bridge+".settle", []byte("success"), 0o600) })
			f.commands(dsh.CommandDescriptor{Name: "bare-enter-test"})
			f.view.Frame()
			f.view.Type("/bare-enter-test")
			f.view.Key(0, ui.KeyEscape)
			f.view.Frame()
			f.view.Key(0, ui.KeyEnter)
			f.view.Frame()

			// No settlement marker exists yet: removal must be caused by Enter,
			// not an accepted command response or the automatic slash menu.
			if got := f.a.composerDraftSnapshot(); got.Text != "" || len(got.References) != 0 {
				t.Fatalf("bare Enter waited for its RPC before consuming the token: %+v", got)
			}
			args := f.submitted(t)
			var line string
			var attachments []dsh.AttachmentRef
			if len(args) != 3 || json.Unmarshal(args[1], &line) != nil || line != "/bare-enter-test" || json.Unmarshal(args[2], &attachments) != nil || len(attachments) != 0 {
				t.Fatalf("bare Enter did not use the detached command envelope: %s", args)
			}
			commandCleanupImage(t, f.view, "bare-enter-"+outcome+"-pending")

			f.view.Type("new ordinary prompt")
			f.view.Frame()
			later := f.staged("later.pdf", "receipt-later")
			f.view.Frame()
			if err := os.WriteFile(f.bridge+".settle", []byte(outcome), 0o600); err != nil {
				t.Fatal(err)
			}
			// The fixture bridge processes requests in order. A following catalog
			// read confirms it returned the detached command response.
			if _, err := f.a.client.ListCommands(f.a.ctx, f.a.sessionID); err != nil {
				t.Fatal(err)
			}
			f.view.Frame()
			if f.a.draft != "new ordinary prompt" || !reflect.DeepEqual(f.a.composerAttachmentList(), []*composerAttachment{later}) || !f.view.HasText("later.pdf") {
				t.Fatalf("detached %s consumed newer input: draft=%q attachments=%+v", outcome, f.a.draft, f.a.composerAttachmentList())
			}
			if calls := commandCleanupExecuteCalls(t, f.bridge); calls != 1 {
				t.Fatalf("bare Enter executed %d times, want one detached execution", calls)
			}
			commandCleanupImage(t, f.view, "bare-enter-"+outcome+"-new-draft")
		})
	}
}
