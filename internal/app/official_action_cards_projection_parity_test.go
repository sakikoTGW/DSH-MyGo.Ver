package app

import (
	"encoding/json"
	"errors"
	"testing"

	"dsh-mygo/internal/host/dsh"

	"github.com/egoist/mygo/ui"
)

// Pinned alpha.2: 4b399c39a6d1479cd84ca591b4d7c88e24d38a96.
// packages/client/ui-creation-recommendations/src/client/Card.tsx:69-103
// derives phase/data from the projection's decision; act changes pending/error.
// packages/interaction/action-cards/src/projection.ts:85-90 replaces the whole
// decision record, including a same-phase data update. These tests drive the
// native renderer and durable reducer with one unchanged Client. Only Host
// callback timing is controlled; this is not an IPC or runtime-reconnect test.
type actionCardProjectionReply func(json.RawMessage, error)

type actionCardProjectionFixture struct {
	a           *desktop
	view        *ui.Tester
	card        actionCard
	client      *dsh.Client
	views       []actionCardProjectionReply
	undoReplies []actionCardProjectionReply
}

func newActionCardProjectionFixture(t *testing.T) *actionCardProjectionFixture {
	t.Helper()
	previous := actionCardDrafts
	actionCardDrafts = map[string]*actionCardDraft{}
	t.Cleanup(func() { actionCardDrafts = previous })
	f := &actionCardProjectionFixture{client: &dsh.Client{}}
	f.a = actionCardTurn(t, "已整理好建议。\n\n```action-card\n{\"action\":\"create_personalized_page\",\"title\":\"保留最新页面状态\",\"brief\":\"页面状态和位置来自当前会话已记录的决定。\",\"details\":{\"slot\":\"sidebar-right\"}}\n```")
	f.a.sessionID = "projection-parity-" + t.Name()
	f.a.client = f.client
	f.a.transcript.rows[1].MessageID = "projection-card"
	f.a.transcript.set(f.a.transcript.rows)
	closing := f.a.transcript.rows[1]
	var ok bool
	f.card, ok = f.a.actionCardOf(closing, 1)
	if !ok {
		t.Fatal("fixture has no creation proposal")
	}
	f.a.plugins.call = func(service, method string, args []any, done func(json.RawMessage, error)) {
		if f.a.client != f.client || service != "actionCards" || len(args) == 0 || args[0] != f.a.sessionID {
			t.Fatalf("unexpected Host or Session address: %s/%s %#v", service, method, args)
		}
		switch method {
		case "view":
			if len(args) != 1 {
				t.Fatalf("view args = %#v", args)
			}
			f.views = append(f.views, done)
		case "act":
			if len(args) != 4 || args[1] != f.card.ID || args[2] != "undo" {
				t.Fatalf("the native Undo click addressed a different proposal or verb: %#v", args)
			}
			f.undoReplies = append(f.undoReplies, done)
		default:
			t.Fatalf("unexpected Host method: %s", method)
		}
	}
	f.view = ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Padding(20).Children(func() { f.a.actionCardView(c, closing, 1) })
	}, 900, 650)
	f.view.SetLocale("zh-CN")
	return f
}

func (f *actionCardProjectionFixture) decision(phase, data string) actionCardDecision {
	return actionCardDecision{CardID: f.card.ID, Action: f.card.Action, Phase: phase, Data: json.RawMessage(data)}
}

func (f *actionCardProjectionFixture) receiveDecision(t *testing.T, seq int, decision actionCardDecision) {
	t.Helper()
	raw, err := json.Marshal(map[string]any{
		"seq": seq, "time": 1700000000000 + seq*1000, "type": "action-cards/decision", "data": decision,
	})
	if err != nil {
		t.Fatal(err)
	}
	f.a.transcript.applyDurable(raw)
}

func (f *actionCardProjectionFixture) answerViews(t *testing.T, decision actionCardDecision) {
	t.Helper()
	raw := actionCardHostResponse(t, f.a, &decision)
	replies := f.views
	f.views = nil
	for _, reply := range replies {
		reply(raw, nil)
	}
	f.view.Frame()
}

func (f *actionCardProjectionFixture) mountInstalled(t *testing.T) {
	t.Helper()
	initial := f.decision("installed", `{"slot":"sidebar-right","application":"applied"}`)
	f.receiveDecision(t, 4, initial)
	f.view.Frame()
	f.answerViews(t, initial)
	undo, shown := f.view.AccessByRole(ui.RoleButton, "撤销")
	if !f.view.HasText("已安装") || !f.view.HasText("添加到 · 右侧栏") || !shown || undo.Disabled {
		t.Fatalf("the initial admitted installation is not actionable: undo=%+v shown=%v texts=%v", undo, shown, f.view.Texts())
	}
}

// AC1: the current projection keeps ownership when an older operation's settled
// reply arrives on the same Client. Its phase/data must not replace a later
// decision while a subsequent view read is still unresolved.
func TestActionCardProjectionLateSettledReplyKeepsNewerDecision(t *testing.T) {
	f := newActionCardProjectionFixture(t)
	f.mountInstalled(t)
	if err := f.view.Click("撤销"); err != nil {
		t.Fatal(err)
	}
	f.view.Frame()
	if len(f.undoReplies) != 1 {
		t.Fatalf("the native Undo click dispatched %d actions", len(f.undoReplies))
	}
	undo, shown := f.view.AccessByRole(ui.RoleButton, "撤销")
	if !shown || !undo.Disabled {
		t.Fatalf("Undo is not visibly pending: undo=%+v shown=%v", undo, shown)
	}

	// Undo committed, then a later operation restored the page before its reply
	// reached this caller. Admit that newer projection before releasing Undo.
	removed := f.decision("removed", `{"slot":"sidebar-right","application":"applied"}`)
	installed := f.decision("installed", `{"slot":"page","application":"applied"}`)
	f.receiveDecision(t, 5, removed)
	f.receiveDecision(t, 6, installed)
	f.view.Frame()
	f.answerViews(t, installed)
	if !f.view.HasText("已安装") || !f.view.HasText("添加到 · 会话 Tab") {
		t.Fatalf("the newer installation must be visible before the old reply: %v", f.view.Texts())
	}
	actionCardParityEvidence(t, f.view, "projection-late-settled-before-reply")

	result, err := json.Marshal(map[string]any{"status": "settled", "decision": removed})
	if err != nil {
		t.Fatal(err)
	}
	f.undoReplies[0](result, nil)
	// Any view requested by the action callback remains blocked here.
	f.view.Frame()
	actionCardParityEvidence(t, f.view, "projection-late-settled-after-reply")
	_, undoShown := f.view.AccessByRole(ui.RoleButton, "撤销")
	_, restoreShown := f.view.AccessByRole(ui.RoleButton, "恢复")
	if !f.view.HasText("已安装") || !f.view.HasText("添加到 · 会话 Tab") || !undoShown || f.view.HasText("已移除") || restoreShown {
		t.Errorf("an older settled reply replaced the newer projected installation: undo=%v restore=%v texts=%v", undoShown, restoreShown, f.view.Texts())
	}
}

// AC2: replacing a complete durable decision also replaces data when its phase
// is unchanged. Rendering the new location/application cannot require another
// successful view response after this record has already reached the Session.
func TestActionCardProjectionSamePhaseDataSurvivesViewFailure(t *testing.T) {
	f := newActionCardProjectionFixture(t)
	f.mountInstalled(t)
	installed := f.decision("installed", `{"slot":"page","application":"restart-required"}`)
	f.receiveDecision(t, 5, installed)
	f.view.Frame()
	checkData := func(stage string) {
		t.Helper()
		_, undoShown := f.view.AccessByRole(ui.RoleButton, "撤销")
		if !f.view.HasText("已安装") || !f.view.HasText("添加到 · 会话 Tab") || !f.view.HasText("变更已保存，重启 DSH 后生效") || f.view.HasText("添加到 · 右侧栏") || !undoShown {
			t.Errorf("%s lost the same-phase decision's current data: undo=%v texts=%v", stage, undoShown, f.view.Texts())
		}
	}
	actionCardParityEvidence(t, f.view, "projection-same-phase-before-view-reply")
	checkData("before the extra view response")

	// An implementation may avoid the redundant read entirely. If it requests
	// one, fail every pending response rather than supplying the new data twice.
	replies := f.views
	f.views = nil
	for _, reply := range replies {
		reply(nil, errors.New("the extra projection lookup is unavailable"))
	}
	f.view.Frame()
	actionCardParityEvidence(t, f.view, "projection-same-phase-after-view-failure")
	checkData("after the extra view failure")
}

// Card.tsx:84, :91-103, :155 gates Undo only on the outstanding act. A newer
// durable decision received before the next frame remains actionable even when
// the completion's redundant view is pending or fails.
func TestActionCardProjectionActionReplyBeforeFrameKeepsNewData(t *testing.T) {
	for _, lookup := range []string{"pending", "failed"} {
		t.Run(lookup, func(t *testing.T) {
			f := newActionCardProjectionFixture(t)
			f.mountInstalled(t)
			if err := f.view.Click("撤销"); err != nil {
				t.Fatal(err)
			}
			f.view.Frame()
			if len(f.undoReplies) != 1 {
				t.Fatalf("native Undo dispatched %d actions", len(f.undoReplies))
			}
			undo, shown := f.view.AccessByRole(ui.RoleButton, "撤销")
			if !shown || !undo.Disabled {
				t.Fatalf("Undo must stay disabled until act settles: undo=%+v shown=%v", undo, shown)
			}
			installed := f.decision("installed", `{"slot":"page","application":"restart-required"}`)
			f.receiveDecision(t, 5, installed)
			// No render occurs before the pending operation's reply arrives.
			removed := f.decision("removed", `{"slot":"sidebar-right","application":"applied"}`)
			result, err := json.Marshal(map[string]any{"status": "settled", "decision": removed})
			if err != nil {
				t.Fatal(err)
			}
			f.undoReplies[0](result, nil)
			f.view.Frame()
			check := func(stage string) {
				t.Helper()
				if !f.view.HasText("已安装") || !f.view.HasText("添加到 · 会话 Tab") || !f.view.HasText("变更已保存，重启 DSH 后生效") || f.view.HasText("已移除") || f.view.HasText("添加到 · 右侧栏") {
					t.Errorf("%s lost the decision received before the operation reply: %v", stage, f.view.Texts())
				}
				undo, shown := f.view.AccessByRole(ui.RoleButton, "撤销")
				if !shown || undo.Disabled {
					t.Errorf("%s kept Undo disabled after act settled: undo=%+v shown=%v texts=%v", stage, undo, shown, f.view.Texts())
				}
			}
			check("before the completion view reply")
			if len(f.views) == 0 {
				t.Fatal("fixture has no redundant completion lookup to hold or fail")
			}
			if lookup == "failed" {
				replies := f.views
				f.views = nil
				for _, reply := range replies {
					reply(nil, errors.New("the completion lookup is unavailable"))
				}
				f.view.Frame()
				check("after the completion view failed")
				retry, retryShown := f.view.AccessByRole(ui.RoleButton, "重试")
				if !f.view.HasText("暂时无法确认结果") || !retryShown || retry.Disabled {
					t.Errorf("failed lookup lost its visible diagnostic or retry: retry=%+v shown=%v texts=%v", retry, retryShown, f.view.Texts())
				}
			}
			actionCardParityEvidence(t, f.view, "projection-action-reply-before-frame-lookup-"+lookup)
			if err := f.view.Click("撤销"); err != nil {
				t.Fatal(err)
			}
			f.view.Frame()
			if len(f.undoReplies) != 2 {
				t.Errorf("Undo with a %s lookup dispatched %d next Host acts; want exactly one", lookup, len(f.undoReplies)-1)
			}
			undo, shown = f.view.AccessByRole(ui.RoleButton, "撤销")
			if !shown || !undo.Disabled {
				t.Errorf("the next act must disable Undo while pending: undo=%+v shown=%v", undo, shown)
			}
			if err := f.view.Click("撤销"); err != nil {
				t.Fatal(err)
			}
			f.view.Frame()
			if len(f.undoReplies) != 2 {
				t.Errorf("pending Undo dispatched %d total Host acts; want two", len(f.undoReplies))
			}
		})
	}
}

func TestActionCardProjectionLateViewDoesNotQueryAnotherSession(t *testing.T) {
	f := newActionCardProjectionFixture(t)
	installed := f.decision("installed", `{"slot":"sidebar-right","application":"applied"}`)
	f.receiveDecision(t, 4, installed)
	response := actionCardHostResponse(t, f.a, &installed)
	f.view.Frame()
	if len(f.views) == 0 {
		t.Fatal("expected a pending Host projection")
	}
	reply := f.views[len(f.views)-1]
	f.views = nil
	f.a.running = map[string]bool{}
	f.a.showSession(dsh.Session{ID: "projection-other-session", Title: "另一会话"})
	reply(response, nil)
	if len(f.views) != 0 {
		t.Fatal("a late projection reply requested the original card in the newly selected Session")
	}
}
