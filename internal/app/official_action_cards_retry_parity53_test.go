package app

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

// Pinned Card.tsx:135-154 keeps an admitted fallback's dismiss button after a
// lost reply, resets pending, and waits for the projection to supply a decision.
// Only Host callback timing/failure is controlled here; clicks, rendering,
// action dispatch and durable decision replay use the native implementation.
func TestActionCardRetryLostReplyKeepsVerifiedDismiss(t *testing.T) {
	for _, action := range []string{"unknown_action", "create_personalized_page"} {
		for _, failure := range []string{"transport", "malformed"} {
			t.Run(action+"/"+failure, func(t *testing.T) {
				a, view := actionCardRetryFixture53(t, action)
				proposal := actionCardHostResponse(t, a, nil)
				var finish func(json.RawMessage, error)
				var decision *actionCardDecision
				acts, views := 0, 0
				offline := false
				a.plugins.call = func(service, method string, args []any, done func(json.RawMessage, error)) {
					if service != "actionCards" || len(args) == 0 || args[0] != a.sessionID {
						t.Fatalf("unexpected displayed Session call: %s/%s %#v", service, method, args)
					}
					switch method {
					case "view":
						views++
						if offline {
							done(nil, errors.New("projection reply is also unavailable"))
						} else if decision != nil {
							done(actionCardHostResponse(t, a, decision), nil)
						} else {
							done(proposal, nil)
						}
					case "act":
						if len(args) != 4 || args[1] != "admission-card" || args[2] != "dismiss" {
							t.Fatalf("fallback dismiss changed its address: %#v", args)
						}
						if payload, ok := args[3].(map[string]any); args[3] != nil && (!ok || len(payload) != 0) {
							t.Fatalf("fallback dismiss added a payload: %#v", args[3])
						}
						acts++
						finish = done
					default:
						t.Fatalf("unexpected Host operation: %s", method)
					}
				}
				view.Frame()
				actionCardRetryButton53(t, view, false)
				actionCardParityEvidence(t, view, "admitted")
				offline = true
				if err := view.Click("暂不需要"); err != nil {
					t.Fatal(err)
				}
				view.Frame()
				actionCardRetryButton53(t, view, true)
				_ = view.Click("暂不需要")
				view.Frame()
				if acts != 1 || finish == nil {
					t.Fatalf("pending dismiss dispatched %d calls", acts)
				}
				actionCardParityEvidence(t, view, "pending")
				if failure == "transport" {
					finish(nil, errors.New("dismiss reply lost"))
				} else {
					finish(json.RawMessage(`{"unexpected":"reply"}`), nil)
				}
				view.Frame()
				actionCardParityEvidence(t, view, "lost-reply")
				t.Logf("actual transport calls after lost reply: views=%d acts=%d", views, acts)
				if !view.HasText("暂时无法确认结果") || view.HasText("已忽略") {
					t.Fatalf("lost reply concealed uncertainty or invented a decision: %v", view.Texts())
				}
				if alert, ok := view.AccessByRole(ui.RoleAlert, ""); !ok || !strings.Contains(alert.Name, "暂时无法确认结果") {
					t.Fatalf("lost reply was not announced: %+v", alert)
				}
				actionCardRetryButton53(t, view, false)
				if acts != 1 {
					t.Fatalf("rendering a lost reply automatically repeated dismiss: %d", acts)
				}
				if err := view.Click("暂不需要"); err != nil {
					t.Fatalf("the admitted fallback lost its user-driven retry: %v", err)
				}
				view.Frame()
				actionCardRetryButton53(t, view, true)
				if acts != 2 || view.HasText("暂时无法确认结果") {
					t.Fatalf("retry did not dispatch once and clear its previous error: acts=%d texts=%v", acts, view.Texts())
				}
				_ = view.Click("暂不需要")
				view.Frame()
				if acts != 2 {
					t.Fatalf("pending retry dispatched %d actions", acts)
				}
				actionCardParityEvidence(t, view, "retry-pending")
				decision = &actionCardDecision{CardID: "admission-card", Action: action, Phase: "dismissed", Data: json.RawMessage(`{}`)}
				actionCardRetryDecision53(t, a, *decision)
				offline = false
				finish(mustActionCardGenerationJSON(t, map[string]any{"status": "settled", "decision": decision}), nil)
				view.Frame()
				if !view.HasText("已忽略") || view.HasText("暂不需要") || acts != 2 {
					t.Fatalf("recorded retry outcome did not replace controls: acts=%d texts=%v", acts, view.Texts())
				}
				if _, ok := view.AccessByRole(ui.RoleStatus, "已忽略"); !ok {
					t.Fatal("dismissal was not announced as a status")
				}
				actionCardParityEvidence(t, view, "dismissed")
			})
		}
	}
}

func TestActionCardRetryClientReplacementRequiresNewAdmission(t *testing.T) {
	a, view := actionCardRetryFixture53(t, "unknown_action")
	clientA, clientB := &dsh.Client{}, &dsh.Client{}
	a.client = clientA
	proposal := actionCardHostResponse(t, a, nil)
	var finishA, admitB func(json.RawMessage, error)
	actsA, actsB := 0, 0
	a.plugins.call = func(service, method string, args []any, done func(json.RawMessage, error)) {
		if service != "actionCards" || len(args) == 0 || args[0] != a.sessionID {
			t.Fatalf("unexpected card call: %s/%s %#v", service, method, args)
		}
		switch {
		case a.client == clientA && method == "view":
			done(proposal, nil)
		case a.client == clientA && method == "act":
			actsA++
			finishA = done
		case a.client == clientB && method == "view":
			admitB = done
		case a.client == clientB && method == "act":
			actsB++
		default:
			t.Fatalf("unexpected Client operation: %s", method)
		}
	}
	view.Frame()
	actionCardRetryButton53(t, view, false)
	if err := view.Click("暂不需要"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if actsA != 1 || finishA == nil {
		t.Fatal("first Client did not receive the native click")
	}
	a.client = clientB
	view.Frame()
	actionCardParityEvidence(t, view, "replacement-awaits-admission")
	if _, shown := view.AccessByRole(ui.RoleButton, "暂不需要"); shown || admitB == nil || actsB != 0 {
		t.Fatal("the previous Client's admission enabled the replacement Client")
	}
	finishA(nil, errors.New("late Client A reply"))
	view.Frame()
	if view.HasText("暂时无法确认结果") {
		t.Fatal("late Client A failure leaked into the replacement Client")
	}
	admitB(proposal, nil)
	view.Frame()
	actionCardRetryButton53(t, view, false)
	if err := view.Click("暂不需要"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if actsA != 1 || actsB != 1 {
		t.Fatalf("the current Client did not own its single click: A=%d B=%d", actsA, actsB)
	}
	actionCardParityEvidence(t, view, "replacement-admitted-pending")
}

func TestActionCardRetryRecordedDismissWinsOverLostReply(t *testing.T) {
	a, view := actionCardRetryFixture53(t, "unknown_action")
	var decision *actionCardDecision
	var finish func(json.RawMessage, error)
	acts := 0
	a.plugins.call = func(service, method string, args []any, done func(json.RawMessage, error)) {
		if service != "actionCards" {
			t.Fatalf("unexpected service: %s", service)
		}
		switch method {
		case "view":
			done(actionCardHostResponse(t, a, decision), nil)
		case "act":
			acts++
			finish = done
		default:
			t.Fatalf("unexpected operation: %s", method)
		}
	}
	view.Frame()
	if err := view.Click("暂不需要"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if acts != 1 || finish == nil {
		t.Fatal("native dismiss did not dispatch")
	}
	decision = &actionCardDecision{CardID: "admission-card", Action: "unknown_action", Phase: "dismissed", Data: json.RawMessage(`{}`)}
	actionCardRetryDecision53(t, a, *decision)
	view.Frame()
	finish(nil, errors.New("reply lost after the decision committed"))
	view.Frame()
	actionCardParityEvidence(t, view, "durable-dismiss-with-lost-reply")
	if !view.HasText("已忽略") || view.HasText("暂不需要") || acts != 1 {
		t.Fatalf("an uncertain reply resurrected a recorded dismiss: acts=%d texts=%v", acts, view.Texts())
	}
}

func actionCardRetryFixture53(t *testing.T, action string) (*desktop, *ui.Tester) {
	t.Helper()
	if root := os.Getenv("DSH_MYGO_ACTION_CARD_RETRY_EVIDENCE"); root != "" {
		t.Setenv("DSH_MYGO_CARDS_PARITY_EVIDENCE", filepath.Join(root, strings.ReplaceAll(t.Name(), "/", "-")))
	}
	return fallbackAdmissionFixture(t, action, json.RawMessage(`{}`))
}

func actionCardRetryButton53(t *testing.T, view *ui.Tester, disabled bool) {
	t.Helper()
	button, shown := view.AccessByRole(ui.RoleButton, "暂不需要")
	if !shown || button.Disabled != disabled {
		t.Fatalf("admitted fallback dismiss: shown=%v disabled=%v wantDisabled=%v texts=%v", shown, button.Disabled, disabled, view.Texts())
	}
}

func actionCardRetryDecision53(t *testing.T, a *desktop, decision actionCardDecision) {
	t.Helper()
	raw := mustActionCardGenerationJSON(t, map[string]any{"seq": 4, "type": "action-cards/decision", "data": decision})
	if !a.transcript.applyDurable(raw) {
		t.Fatal("the durable decision envelope was rejected")
	}
	if phase, _ := a.transcript.cardDecision(decision.CardID); phase != decision.Phase {
		t.Fatalf("the decision fixture did not enter the projection: phase=%q", phase)
	}
}
