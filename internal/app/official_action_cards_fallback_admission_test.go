package app

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/egoist/mygo/ui"
)

func fallbackAdmissionFixture(t *testing.T, action string, details json.RawMessage) (*desktop, *ui.Tester) {
	t.Helper()
	previous := actionCardDrafts
	actionCardDrafts = map[string]*actionCardDraft{}
	t.Cleanup(func() { actionCardDrafts = previous })
	fields, err := json.Marshal(actionCardFields{
		Action: action, Title: "Host 接纳后才可忽略", Brief: "先确认当前会话中的提议，再提供操作。", Details: details,
	})
	if err != nil {
		t.Fatal(err)
	}
	a := actionCardTurn(t, "回答已保存。\n\n```action-card\n"+string(fields)+"\n```")
	a.sessionID = "fallback-admission-" + t.Name()
	a.transcript.rows[1].MessageID = "admission-card"
	// Initialize the transcript indexes before replaying a durable decision.
	a.transcript.set(a.transcript.rows)
	closing := a.transcript.rows[1]
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Padding(20).Children(func() { a.actionCardView(c, closing, 1) })
	}, 900, 360)
	view.SetLocale("zh-CN")
	return a, view
}

// Card.tsx:69-101 mounts a fallback only for a proposal present in the Host
// projection. A locally parsed fence alone cannot offer the dismiss action.
func TestActionCardFallbackAdmissionRejectsUnverifiedProposal(t *testing.T) {
	for _, state := range []string{"loading", "missing-proposal", "changed-proposal", "transport", "malformed-view", "disconnected"} {
		t.Run(state, func(t *testing.T) {
			a, view := fallbackAdmissionFixture(t, "unknown_action", json.RawMessage(`{}`))
			acts := 0
			var reply func(json.RawMessage, error)
			if state != "disconnected" {
				a.plugins.call = func(service, method string, args []any, done func(json.RawMessage, error)) {
					switch service + "/" + method {
					case "actionCards/view":
						reply = done
					case "actionCards/act":
						acts++
						done(json.RawMessage(`{"status":"refused","reason":"unknown"}`), nil)
					default:
						t.Fatalf("unexpected Host call: %s/%s", service, method)
					}
				}
			}
			view.Frame()
			if state != "disconnected" && reply == nil {
				t.Fatal("the card never requested its Host proposal")
			}
			switch state {
			case "missing-proposal":
				reply(json.RawMessage(`{"proposals":{},"decisions":{}}`), nil)
			case "changed-proposal":
				var changed map[string]any
				if err := json.Unmarshal(actionCardHostResponse(t, a, nil), &changed); err != nil {
					t.Fatal(err)
				}
				changed["proposals"].(map[string]any)["admission-card"].(map[string]any)["title"] = "另一条提议"
				raw, err := json.Marshal(changed)
				if err != nil {
					t.Fatal(err)
				}
				reply(raw, nil)
			case "transport":
				reply(nil, errors.New("connection lost"))
			case "malformed-view":
				reply(json.RawMessage(`{"proposals":null,"decisions":{}}`), nil)
			}
			view.Frame()
			actionCardParityEvidence(t, view, "fallback-"+state)
			if _, shown := view.AccessByRole(ui.RoleButton, "暂不需要"); shown {
				t.Fatalf("%s proposal offered an unadmitted dismiss action: %v", state, view.Texts())
			}
			if err := view.Click("暂不需要"); err == nil {
				t.Fatalf("%s proposal exposed a clickable dismiss target", state)
			}
			if acts != 0 {
				t.Fatalf("%s proposal dispatched %d actions", state, acts)
			}
			if !view.HasText("Host 接纳后才可忽略") {
				t.Fatal("admission gating removed the answer's summary")
			}
		})
	}
}

func TestActionCardFallbackAdmissionKeepsVerifiedDismiss(t *testing.T) {
	for _, action := range []string{"unknown_action", "create_personalized_page"} {
		t.Run(action, func(t *testing.T) {
			// Invalid kind details must still reach the shared fallback after the
			// Host admits the proposal, as Card.tsx:119-123 permits.
			a, view := fallbackAdmissionFixture(t, action, json.RawMessage(`{}`))
			decision := &actionCardDecision{CardID: "admission-card", Action: action, Phase: "dismissed"}
			// Capture both Host projections before durable replay can alter the rows.
			proposalResponse := actionCardHostResponse(t, a, nil)
			dismissedResponse := actionCardHostResponse(t, a, decision)
			hostResponse := proposalResponse
			var proposalReply, actReply func(json.RawMessage, error)
			acts := 0
			initial := true
			a.plugins.call = func(service, method string, args []any, done func(json.RawMessage, error)) {
				switch service + "/" + method {
				case "actionCards/view":
					if initial {
						initial = false
						proposalReply = done
						return
					}
					done(hostResponse, nil)
				case "actionCards/act":
					if len(args) != 4 || args[0] != a.sessionID || args[1] != "admission-card" || args[2] != "dismiss" {
						t.Fatalf("dismiss dispatch = %#v", args)
					}
					acts++
					actReply = done
				default:
					t.Fatalf("unexpected Host call: %s/%s", service, method)
				}
			}
			view.Frame()
			if _, shown := view.AccessByRole(ui.RoleButton, "暂不需要"); shown {
				t.Fatal("dismiss appeared before the Host admitted the proposal")
			}
			if proposalReply == nil {
				t.Fatal("Host proposal lookup did not start")
			}
			proposalReply(proposalResponse, nil)
			view.Frame()
			button, shown := view.AccessByRole(ui.RoleButton, "暂不需要")
			if !shown || button.Disabled {
				t.Fatalf("verified proposal lost its dismiss action: %+v, %v", button, view.Texts())
			}
			actionCardParityEvidence(t, view, "fallback-verified-"+action)
			if err := view.Click("暂不需要"); err != nil {
				t.Fatal(err)
			}
			view.Frame()
			button, shown = view.AccessByRole(ui.RoleButton, "暂不需要")
			if acts != 1 || actReply == nil || !shown || !button.Disabled {
				t.Fatalf("pending dismiss must stay visible and disabled: acts=%d button=%+v shown=%v", acts, button, shown)
			}
			actionCardParityEvidence(t, view, "fallback-pending-"+action)
			_ = view.Click("暂不需要")
			view.Frame()
			if acts != 1 {
				t.Fatalf("a disabled pending button dispatched %d operations", acts)
			}
			hostResponse = dismissedResponse
			receipt, err := json.Marshal(map[string]any{"seq": 4, "type": "action-cards/decision", "data": decision})
			if err != nil {
				t.Fatal(err)
			}
			a.transcript.applyDurable(receipt)
			result, err := json.Marshal(map[string]any{"status": "settled", "decision": decision})
			if err != nil {
				t.Fatal(err)
			}
			actReply(result, nil)
			view.Frame()
			if !view.HasText("已忽略") || view.HasText("暂不需要") {
				t.Fatalf("dismiss did not render the recorded outcome: %v", view.Texts())
			}
			actionCardParityEvidence(t, view, "fallback-dismissed-"+action)
		})
	}
}
