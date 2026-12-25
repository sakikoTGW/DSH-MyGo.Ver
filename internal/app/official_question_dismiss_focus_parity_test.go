package app

import (
	"bytes"
	"encoding/json"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

// Alpha.2 ui-user-questions/contract/slots.ts:548-554 dismisses the original
// carrier's seat; ui-session/index.ts:468-487 publishes pending state by Session.
// ConversationContent.tsx:32-33 selects only the displayed Session's request,
// and InputBar.tsx:194-218 does not refocus it when another Session's seat closes.
func TestQuestionDismissFocusParityLateReceipt(t *testing.T) {
	for _, tc := range []struct {
		name, mode string
		resolved   bool
		refused    bool
	}{
		{name: "pending-success", mode: "keyed"},
		{name: "resolved-before-receipt", mode: "keyed", resolved: true},
		{name: "late-error", mode: "refused", refused: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, view, pending, updates, journal := questionDismissFocusFixture(t, tc.mode)
			receipt := questionDismissFocusHoldReceipt(t, view, pending, updates)

			// This is the production open callback's activate/show sequence. Its
			// own focus request must settle before the user chooses another input.
			if !a.activateComposerSession(questionDismissFocusB, false) {
				t.Fatal(a.notice)
			}
			a.showSession(dsh.Session{
				ID: questionDismissFocusB, Title: "会话 B", CWD: a.project.Path,
				Messages: []dsh.Message{{ID: "b-history", Role: "user", Text: "会话 B 的历史"}},
			})
			a.setComposerDraftText(questionDismissFocusDraftB)
			view.Frame()
			view.Frame()
			if a.focusInput || !view.Focused("消息") {
				t.Fatalf("session-switch focus did not settle before search: requested=%v messageFocused=%v", a.focusInput, view.Focused("消息"))
			}
			if tc.resolved {
				// A Host resolution may reach the UI before the queued receipt.
				a.applyEvent(dsh.Event{Type: "question-resolved", SessionID: questionDismissFocusA, CallID: pending.ID})
			}
			if err := view.Click("搜索会话"); err != nil {
				t.Fatal(err)
			}
			view.Advance(180 * time.Millisecond)
			if !view.Focused("搜索会话名称") {
				t.Fatal("the real sidebar search did not take focus")
			}
			view.Type("seed")
			view.Frame()
			if a.workspaceQuery != "seed" || a.composerDraftText() != questionDismissFocusDraftB {
				t.Fatalf("search setup addressed the wrong editor: query=%q draft=%q", a.workspaceQuery, a.composerDraftText())
			}
			questionDismissFocusImage(t, view, "before-receipt")

			receipt()
			view.Frame()
			questionDismissFocusImage(t, view, "after-receipt")
			view.Type("z")
			view.Frame()
			questionDismissFocusImage(t, view, "after-typing")
			if !view.Focused("搜索会话名称") || a.workspaceQuery != "seedz" {
				t.Errorf("another Session's dismissal took the chosen search focus: searchFocused=%v query=%q messageFocused=%v", view.Focused("搜索会话名称"), a.workspaceQuery, view.Focused("消息"))
			}
			if a.sessionID != questionDismissFocusB || a.composerDraftText() != questionDismissFocusDraftB {
				t.Errorf("late dismissal changed the displayed Session or its draft: session=%q draft=%q", a.sessionID, a.composerDraftText())
			}
			switch {
			case tc.resolved:
				if a.findInteraction(questionDismissFocusA, pending.ID) != nil {
					t.Error("late dismissal brought back the already-resolved request")
				}
			case tc.refused:
				if pending.Hidden || pending.Submitting || pending.Notice == "" || a.findInteraction(questionDismissFocusA, pending.ID) != pending {
					t.Errorf("a refused dismissal changed the owning request: %+v", pending)
				}
			default:
				if !pending.Hidden || pending.Submitting || a.findInteraction(questionDismissFocusA, pending.ID) != pending {
					t.Errorf("successful dismissal did not hide and retain its owning request: %+v", pending)
				}
			}
			if pending.Questions[0].Custom != questionDismissFocusAnswer {
				t.Errorf("dismissal changed the retained answer draft: %q", pending.Questions[0].Custom)
			}
			questionDismissFocusAssertTransport(t, journal, pending.ID)
		})
	}
}

func TestQuestionDismissFocusParitySameSessionRestoresComposer(t *testing.T) {
	a, view, pending, updates, journal := questionDismissFocusFixture(t, "keyed")
	receipt := questionDismissFocusHoldReceipt(t, view, pending, updates)
	questionDismissFocusImage(t, view, "before-receipt")
	receipt()
	view.Frame()
	view.Type("z")
	view.Frame()
	questionDismissFocusImage(t, view, "after-typing")
	if !pending.Hidden || pending.Submitting || a.findInteraction(questionDismissFocusA, pending.ID) != pending {
		t.Errorf("same-session close did not retain the hidden request: %+v", pending)
	}
	if a.sessionID != questionDismissFocusA || !view.Focused("消息") || a.composerDraftText() != questionDismissFocusDraftA+"z" || a.workspaceQuery != "" {
		t.Errorf("same-session close did not return typing to the composer: session=%q focused=%v draft=%q query=%q", a.sessionID, view.Focused("消息"), a.composerDraftText(), a.workspaceQuery)
	}
	questionDismissFocusAssertTransport(t, journal, pending.ID)
}

const (
	questionDismissFocusA      = "question-dismissal-parity"
	questionDismissFocusB      = "dismiss-focus-session-b"
	questionDismissFocusDraftA = "会话 A 保留的消息"
	questionDismissFocusDraftB = "会话 B 保留的消息"
	questionDismissFocusAnswer = "保留尚未提交的回答"
)

func questionDismissFocusFixture(t *testing.T, mode string) (*desktop, *ui.Tester, *interaction, <-chan func(), string) {
	t.Helper()
	client, journal := questionDismissalParityBridge(t, mode)
	previousCommands := captureHostCommandCache()
	t.Cleanup(func() { restoreHostCommandCache(previousCommands) })
	updates := make(chan func(), 4)
	a := nativeViewFixture()
	a.ctx, a.client = t.Context(), client
	a.sessionID, a.sessionTitle = questionDismissFocusA, "会话 A"
	a.project.Path, a.project.Name, a.project.SessionID = t.TempDir(), "焦点验收工作区", questionDismissFocusA
	a.projects = append(a.projects, a.project)
	a.sessions = []dsh.Session{
		{ID: questionDismissFocusA, Title: "会话 A", CWD: a.project.Path},
		{ID: questionDismissFocusB, Title: "会话 B", CWD: a.project.Path},
	}
	a.running = map[string]bool{}
	a.runtimeUI = func(update func()) { updates <- update }
	a.settings.modelsClient, a.settings.modelsLoaded, a.settings.permissionsLoaded = client, true, true
	a.setComposerDraftText(questionDismissFocusDraftA)
	callID := "official-call-id"
	if mode == "refused" {
		callID = "missing-call-id"
	}
	pending := questionInteraction(callID, json.RawMessage(`[{"id":"scope","header":"关闭回执焦点","question":"会话 A 尚未提交的问题"}]`))
	pending.Questions[0].Custom = questionDismissFocusAnswer
	a.enqueueInteraction(questionDismissFocusA, pending)
	view := ui.NewTester(a.view, 1448, 838)
	view.SetLocale("zh-CN")
	view.Frame()
	return a, view, pending, updates, journal
}

func questionDismissFocusHoldReceipt(t *testing.T, view *ui.Tester, pending *interaction, updates <-chan func()) func() {
	t.Helper()
	if err := view.Click("收起问题面板"); err != nil {
		t.Fatal(err)
	}
	if pending.Hidden || !pending.Submitting {
		t.Fatalf("dismissal settled before its actual transport receipt was applied: %+v", pending)
	}
	select {
	case receipt := <-updates:
		return receipt
	case <-time.After(15 * time.Second):
		t.Fatal("production dismissal did not dispatch its UI-owner callback")
		return nil
	}
}

func questionDismissFocusAssertTransport(t *testing.T, journal, callID string) {
	t.Helper()
	data, err := os.ReadFile(journal)
	if err != nil {
		t.Fatal(err)
	}
	dismissals := 0
	for _, line := range bytes.Split(bytes.TrimSpace(data), []byte("\n")) {
		var record struct {
			Request struct {
				Op, SessionID, CallID string
				Answer                json.RawMessage
			}
		}
		if err := json.Unmarshal(line, &record); err != nil {
			t.Fatal(err)
		}
		if record.Request.Op == "answer-question" || len(record.Request.Answer) != 0 {
			t.Errorf("dismissal fabricated an answer: %s", line)
		}
		if record.Request.Op == "dismiss-question" {
			dismissals++
			if record.Request.SessionID != questionDismissFocusA || record.Request.CallID != callID {
				t.Errorf("transport dismissal addressed another request: %s", line)
			}
		}
	}
	if dismissals != 1 {
		t.Errorf("close sent %d transport dismissals, want one: %s", dismissals, data)
	}
}

func questionDismissFocusImage(t *testing.T, view *ui.Tester, phase string) {
	t.Helper()
	dir := os.Getenv("DSH_MYGO_QUESTION_DISMISS_FOCUS_EVIDENCE")
	if dir == "" {
		dir = t.ArtifactDir()
	}
	path := filepath.Join(dir, filepath.FromSlash(t.Name())+"-"+phase+".png")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(path)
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
	t.Logf("real native question-dismiss focus frame: %s", path)
}
