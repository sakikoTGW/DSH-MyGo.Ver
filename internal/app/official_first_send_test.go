package app

import (
	"strings"
	"testing"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

// Delay the create RPC while the native editor receives the next draft.
// The mock carrier exposes the actual outbound prompt in the observed op.
func TestFirstSendKeepsClickSnapshot(t *testing.T) {
	carrier := strings.Replace(workspaceListsCarrier56, "if(q.op==='list'", "if(q.op==='send'||q.op==='list'", 1)
	carrier = strings.Replace(carrier, "op:q.op,", "op:q.op==='send'?'send/'+q.prompt:q.op,", 1)
	f := newWorkspaceListsFixtureWithCarrier56(t, carrier)
	a := f.a
	a.runtimes = map[string]*projectRuntime{f.first.Path: {client: f.client}}
	a.sending = map[string]bool{}
	if err := a.store.SetSession(f.first.Path, ""); err != nil {
		t.Fatal(err)
	}
	a.sessionID, a.project.SessionID = "", ""
	a.restoreProjectComposerDraft(a.project)
	t.Cleanup(func() {
		if a.draftTimer != nil {
			a.draftTimer.Stop()
		}
	})
	a.setComposerDraftText("第一条")
	f.view.Frame()
	if err := f.view.Click("发送消息 · Ctrl+Enter"); err != nil {
		t.Fatal(err)
	}
	list := nextWorkspaceNavigation56(t, f, "list")
	f.release(t, list, []dsh.Session{}, "")
	create := nextWorkspaceNavigation56(t, f, "create")
	f.view.Frame()
	if editor, ok := f.view.AccessByRole(ui.RoleTextField, "消息"); ok {
		f.view.ClickAt(editor.Bounds.X+20, editor.Bounds.Y+8)
	} else if err := f.view.Click("第一条"); err != nil {
		t.Fatal("composer is gone", err, f.view.Texts())
	}
	f.view.Key(ui.Cmd, ui.KeyA)
	f.view.Type("未发送的新草稿")
	f.view.Frame()
	if a.composerDraftText() != "未发送的新草稿" {
		t.Fatal("typing did not reach editor", a.composerDraftText())
	}
	f.release(t, create, dsh.Session{ID: "created", CWD: f.first.Path}, "")
	settleWorkspaceNavigation56(t, f, func() bool { return !a.opening })
	req := f.nextSessionAsync56(t, "send/第一条")
	f.release(t, req, map[string]any{"accepted": true}, "")
	settleWorkspaceNavigation56(t, f, func() bool { return !a.sending["created"] })
	if a.composerDraftText() != "未发送的新草稿" {
		t.Fatal("newer draft disappeared", a.composerDraftText())
	}
}
