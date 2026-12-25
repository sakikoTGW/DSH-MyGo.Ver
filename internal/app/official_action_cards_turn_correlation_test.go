package app

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
)

// Card.tsx:69-74 selects a Host proposal only for its own turn. Its identity and
// text alone cannot admit an action beneath a different turn's answer.
func TestActionCardHostProposalMustBelongToDisplayedTurn(t *testing.T) {
	for _, tc := range []struct {
		name     string
		turn     int
		hostTurn json.RawMessage
		admitted bool
	}{
		{"other-turn", 1, json.RawMessage(`2`), false},
		{"missing-turn-zero", 0, nil, false},
		{"null-turn-zero", 0, json.RawMessage(`null`), false},
		{"string-turn", 1, json.RawMessage(`"1"`), false},
		{"fractional-turn", 1, json.RawMessage(`1.5`), false},
		{"same-turn-zero", 0, json.RawMessage(`0`), true},
		{"same-turn-one", 1, json.RawMessage(`1`), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			previous := actionCardDrafts
			actionCardDrafts = map[string]*actionCardDraft{}
			t.Cleanup(func() { actionCardDrafts = previous })
			a := actionCardTurn(t, "已整理好建议。\n\n```action-card\n{\"action\":\"unknown_action\",\"title\":\"整理当前任务\",\"brief\":\"只有 Host 确认属于本轮的提议才可操作。\",\"details\":{}}\n```")
			a.sessionID = "proposal-turn-" + tc.name
			a.transcript.rows[1].MessageID = "same-proposal"
			a.sessionMeta.messageTurns = map[int64]int{1: tc.turn, 3: tc.turn}
			a.sessionMeta.turnStarts = map[int]int64{tc.turn: 1_000}
			a.sessionMeta.turnEnds = map[int]int64{tc.turn: 9_000}
			closing := a.transcript.rows[1]
			card, ok := a.actionCardOf(closing, tc.turn)
			if !ok {
				t.Fatal("the answer must offer the local card before Host confirmation")
			}
			proposal := map[string]any{"cardId": card.ID, "action": card.Action, "title": card.Title, "brief": card.Brief, "details": card.Details}
			if tc.hostTurn != nil {
				proposal["turn"] = tc.hostTurn
			}
			response, err := json.Marshal(map[string]any{"proposals": map[string]any{card.ID: proposal}, "decisions": map[string]any{}})
			if err != nil {
				t.Fatal(err)
			}
			acts := 0
			a.plugins.call = func(service, method string, args []any, done func(json.RawMessage, error)) {
				switch service + "/" + method {
				case "actionCards/view":
					done(response, nil)
				case "actionCards/act":
					acts++
					if len(args) != 4 || args[0] != a.sessionID || args[1] != card.ID || args[2] != "dismiss" {
						t.Fatalf("dismiss addressed a different proposal: %#v", args)
					}
					done(json.RawMessage(`{"status":"refused","reason":"access-denied"}`), nil)
				default:
					t.Fatalf("unexpected Host call: %s/%s", service, method)
				}
			}
			view := ui.NewTester(func(c *ui.Context) {
				c.SetTheme(workbenchTheme)
				ui.Column(c).Fill().Padding(20).Children(func() {
					appText(c, fmt.Sprintf("第 %d 轮回答", tc.turn))
					a.actionCardView(c, closing, tc.turn)
				})
			}, 900, 360)
			view.SetLocale("zh-CN")
			view.Frame()
			view.Frame()
			actionCardParityEvidence(t, view, "turn-"+tc.name)
			button, shown := view.AccessByRole(ui.RoleButton, "暂不需要")
			clickErr := view.Click("暂不需要")
			view.Frame()
			if tc.admitted {
				if !shown || button.Disabled || clickErr != nil || acts != 1 {
					t.Fatalf("matching proposal lost dismiss: shown=%v disabled=%v click=%v acts=%d", shown, button.Disabled, clickErr, acts)
				}
			} else if shown || clickErr == nil || acts != 0 {
				t.Fatalf("Host turn %s offered dismiss under local turn %d: shown=%v click=%v acts=%d", tc.hostTurn, tc.turn, shown, clickErr, acts)
			}
			if !view.HasText(card.Title) {
				t.Fatal("turn validation removed the local answer summary")
			}
		})
	}
}
