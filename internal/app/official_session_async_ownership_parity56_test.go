package app

import (
	"strings"
	"testing"

	"dsh-mygo/internal/core/workspace"
	"dsh-mygo/internal/host/dsh"
)

// Only the external Host is delayed. Prompt admission, the actual Client IPC,
// composer snapshots, transcript, completion dispatch and native rendering run
// through production code. Both workspaces deliberately share one Client.
func newSessionAsyncFixture56(t *testing.T) *workspaceListsFixture56 {
	t.Helper()
	original := "if(q.op==='list'||q.op==='open'||q.op==='create')"
	carrier := strings.Replace(workspaceListsCarrier56, original,
		"if(['list','open','create','send','cancel'].includes(q.op))", 1)
	if carrier == workspaceListsCarrier56 {
		t.Fatal("external Host fixture no longer exposes the expected admission boundary")
	}
	f := newWorkspaceListsFixtureWithCarrier56(t, carrier)
	f.a.sending = map[string]bool{}
	runtime := &projectRuntime{client: f.client, active: map[string]struct{}{}}
	f.a.runtimes = map[string]*projectRuntime{f.first.Path: runtime, f.second.Path: runtime}
	f.a.restoreProjectComposerDraft(f.first)
	t.Cleanup(func() {
		if f.a.draftTimer != nil {
			f.a.draftTimer.Stop()
		}
	})
	return f
}

func (f *workspaceListsFixture56) nextSessionAsync56(t *testing.T, op string) workspaceListRequest56 {
	t.Helper()
	for {
		request := f.next(t, "")
		// Sidebar refresh is outside this ownership boundary. Its real Host
		// request stays delayed; it must not consume a send/cancel/open slot.
		if request.Op == "list" {
			continue
		}
		if request.Op != op {
			t.Fatalf("Host received %q when waiting for %q: %+v", request.Op, op, request)
		}
		return request
	}
}

func (f *workspaceListsFixture56) installLoadedPair56(t *testing.T, project workspace.Project, id string) {
	t.Helper()
	// Apply the real loaded-pair transition; the navigation tests exercise its
	// sidebar/public entry and cancellation. Here the delayed completion is the
	// independent boundary under test.
	if !f.a.flushDraft() {
		t.Fatal(f.a.notice)
	}
	f.a.project = project
	f.a.sessions = copyWorkspaceSessionRows(f.a.workspaceSessions[project.Path])
	if !f.a.activateComposerSession(id, false) {
		t.Fatal(f.a.notice)
	}
	f.a.showSession(dsh.Session{ID: id, CWD: project.Path, Title: "目标会话", State: "running"})
	f.a.stopping = false
	f.view.Frame()
}

func (f *workspaceListsFixture56) sendDraft56(t *testing.T, text string) workspaceListRequest56 {
	t.Helper()
	f.a.restoreComposerDraft(workspace.DraftSnapshot{Text: text})
	f.a.send()
	request := f.nextSessionAsync56(t, "send")
	if request.SessionID != f.a.sessionID {
		t.Fatalf("prompt was addressed to %q, want %q", request.SessionID, f.a.sessionID)
	}
	f.view.Frame()
	return request
}

func transcriptHasText56(a *desktop, text string) bool {
	for _, row := range a.transcript.rows {
		if row.Text == text {
			return true
		}
	}
	return false
}

func TestSessionSendCompletionOwnerParity56(t *testing.T) {
	for _, destination := range []string{"same-workspace", "cross-workspace"} {
		t.Run(destination, func(t *testing.T) {
			f := newSessionAsyncFixture56(t)
			old := f.sendDraft56(t, "甲的延迟发送")
			project := f.first
			if destination == "cross-workspace" {
				project = f.second
			}
			f.installLoadedPair56(t, project, "lists-b")
			current := f.sendDraft56(t, "乙的待确认消息")
			f.a.notice = "乙的已有提示"
			workspaceListsImage56(t, f.view, "before-old-failure")
			f.release(t, old, nil, "甲的发送被拒绝")
			f.apply(t)
			workspaceListsImage56(t, f.view, "after-old-failure")
			if !transcriptHasText56(f.a, "乙的待确认消息") {
				t.Error("old Session failure removed the current Session's optimistic message")
			}
			if f.a.notice != "乙的已有提示" {
				t.Errorf("old Session failure replaced the current notice: %q", f.a.notice)
			}
			if f.a.sending[old.SessionID] || !f.a.sending[current.SessionID] {
				t.Errorf("completion changed another Session's admission: %+v", f.a.sending)
			}
			if got := f.a.composerDraftSnapshot().Text; got != "乙的待确认消息" {
				t.Errorf("old failure changed current draft: %q", got)
			}
			f.release(t, current, map[string]any{"accepted": true}, "")
			f.apply(t)
			if f.a.sending[current.SessionID] {
				t.Error("current Session acceptance did not clear its own admission")
			}
		})
	}
}

func TestSessionSendCurrentFailureParity56(t *testing.T) {
	f := newSessionAsyncFixture56(t)
	request := f.sendDraft56(t, "失败后仍可编辑的原草稿")
	f.release(t, request, nil, "当前发送被拒绝")
	f.apply(t)
	if transcriptHasText56(f.a, "失败后仍可编辑的原草稿") {
		t.Fatal("current Session refusal retained its refused optimistic message")
	}
	if f.a.composerDraftSnapshot().Text != "失败后仍可编辑的原草稿" || f.a.sending[request.SessionID] ||
		!strings.Contains(f.a.notice, "当前发送被拒绝") {
		t.Fatalf("current failure lost draft, admission or error: draft=%q sending=%v notice=%q",
			f.a.draft, f.a.sending, f.a.notice)
	}
}

func TestSessionStopCompletionOwnerParity56(t *testing.T) {
	for _, order := range []string{"old-failure", "old-success", "return-to-original"} {
		t.Run(order, func(t *testing.T) {
			f := newSessionAsyncFixture56(t)
			f.a.running["lists-a"] = true
			f.a.stop()
			old := f.nextSessionAsync56(t, "cancel")
			f.installLoadedPair56(t, f.second, "lists-b")
			if order == "return-to-original" {
				f.installLoadedPair56(t, f.first, "lists-a")
			}
			f.a.stop()
			current := f.nextSessionAsync56(t, "cancel")
			f.a.notice = "当前中断等待确认"
			failure := ""
			if order != "old-success" {
				failure = "旧中断请求失败"
			}
			workspaceListsImage56(t, f.view, "before-old-cancel")
			f.release(t, old, nil, failure)
			f.apply(t)
			workspaceListsImage56(t, f.view, "after-old-cancel")
			if !f.a.stopping || f.a.notice != "当前中断等待确认" {
				t.Errorf("old cancellation settled a newer operation: stopping=%t notice=%q", f.a.stopping, f.a.notice)
			}
			f.release(t, current, nil, "当前中断未被确认")
			f.apply(t)
			if f.a.stopping || !strings.Contains(f.a.notice, "当前中断未被确认") {
				t.Fatalf("current cancellation did not settle its own result: stopping=%t notice=%q", f.a.stopping, f.a.notice)
			}
		})
	}
	for _, destination := range []string{"other-loaded-session", "returned-without-new-stop"} {
		t.Run(destination, func(t *testing.T) {
			f := newSessionAsyncFixture56(t)
			f.a.running["lists-a"] = true
			f.a.stop()
			old := f.nextSessionAsync56(t, "cancel")
			f.installLoadedPair56(t, f.second, "lists-b")
			if destination == "returned-without-new-stop" {
				f.installLoadedPair56(t, f.first, "lists-a")
			}
			f.a.notice = "重新加载后的会话提示"
			f.release(t, old, nil, "已离开会话的旧中断失败")
			f.apply(t)
			if f.a.stopping || f.a.notice != "重新加载后的会话提示" {
				t.Errorf("retired cancellation polluted a loaded Session without a new stop: stopping=%t notice=%q", f.a.stopping, f.a.notice)
			}
		})
	}
	for _, result := range []string{"success", "failure"} {
		t.Run("pending-navigation-"+result, func(t *testing.T) {
			f := newSessionAsyncFixture56(t)
			f.a.running["lists-a"] = true
			f.a.stop()
			request := f.nextSessionAsync56(t, "cancel")
			previousRevision := f.a.selectRevision
			f.a.navigateSessionTarget(f.second.Path, "lists-b", nil)
			pending := f.nextSessionAsync56(t, "open")
			if f.a.selectRevision == previousRevision || f.a.project.Path != f.first.Path || f.a.sessionID != "lists-a" {
				t.Fatal("pending navigation did not retain the loaded pair while changing its selection revision")
			}
			f.a.notice = "目标会话仍在打开"
			failure, wantNotice := "", f.a.notice
			if result == "failure" {
				failure = "已加载会话的中断失败"
			}
			f.release(t, request, nil, failure)
			f.apply(t)
			if f.a.stopping || result == "failure" && !strings.Contains(f.a.notice, failure) || result == "success" && f.a.notice != wantNotice {
				t.Errorf("loaded Session cancellation did not settle during pending navigation: stopping=%t notice=%q", f.a.stopping, f.a.notice)
			}
			if f.a.sessionNavigation == nil || f.a.project.Path != f.first.Path || f.a.sessionID != "lists-a" {
				t.Fatal("cancellation changed the pending navigation or loaded pair")
			}
			f.release(t, pending, f.opened(pending), "")
			f.apply(t)
			if f.a.project.Path != f.second.Path || f.a.sessionID != "lists-b" {
				t.Fatal("navigation could not commit after the loaded Session cancellation settled")
			}
		})
	}
}

func TestTranscriptEchoIdentityNavigationParity56(t *testing.T) {
	var transcript transcript
	seen := map[string]bool{}
	for _, text := range []string{"甲首次发送", "乙首次发送", "返回甲的新动作"} {
		transcript.set(nil)
		id := transcript.echo(text, nil)
		if seen[id] {
			t.Errorf("navigation reused optimistic message identity %q for %q", id, text)
		}
		seen[id] = true
	}
}
