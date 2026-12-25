package app

import (
	"encoding/json"
	"fmt"
	"testing"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

func round40CardEvent(t *testing.T, seq int, kind string, data any) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"seq": seq, "time": 1700000000000 + seq*1000, "type": kind, "data": data})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func round40CardAnswer(id, title string, turn int, interrupted bool) map[string]any {
	return map[string]any{"turn": turn, "step": 1, "interrupted": interrupted, "message": map[string]any{
		"id": id, "role": "assistant", "content": []any{map[string]any{"type": "text", "text": "回答已保存。\n\n```action-card\n" + fmt.Sprintf(`{"action":"unknown_action","title":%q,"brief":"当前任务的建议","details":{}}`, title) + "\n```"}},
	}}
}

func round40ApplyCardEvent(a *desktop, raw json.RawMessage) {
	a.sessionMeta.apply(raw)
	a.transcript.applyDurable(raw)
}

// projection.ts:113 filters the answer, not the turn/end reason. Card.tsx:100
// requires a completed Turn and a durable closing answer even after a stop/error.
func TestActionCardRound40StoppedTurnKeepsCompletedProposal(t *testing.T) {
	for _, reason := range []string{"aborted", "error"} {
		t.Run(reason, func(t *testing.T) {
			resetRecommendationTailDrafts(t)
			a := &desktop{sessionID: "round40-" + reason}
			round40ApplyCardEvent(a, round40CardEvent(t, 0, "turn/start", map[string]any{"turn": 1}))
			round40ApplyCardEvent(a, round40CardEvent(t, 1, "assistant/message", round40CardAnswer("partial", "中断回答不应采用", 1, true)))
			round40ApplyCardEvent(a, round40CardEvent(t, 2, "assistant/message", round40CardAnswer("completed", "保留完整回答的卡片", 1, false)))
			closing := a.transcript.rows[len(a.transcript.rows)-1]
			view := recommendationTailView(a)
			view.Frame()
			if view.HasText("保留完整回答的卡片") {
				t.Fatal("an open Turn offered its card")
			}
			round40ApplyCardEvent(a, round40CardEvent(t, 3, "turn/end", map[string]any{"turn": 1, "reason": map[string]any{"kind": reason}}))
			view.Frame()
			if !view.HasText("保留完整回答的卡片") || view.HasText("中断回答不应采用") {
				t.Fatalf("completed proposal lost after %s: %v", reason, view.Texts())
			}
			actionCardParityEvidence(t, view, "round40-"+reason+"-offer")
			// Exercise the real button and transcript fold; dispatch is deliberately
			// fake, so this is not evidence of an installed runtime round trip.
			a.plugins.call = func(service, method string, args []any, done func(json.RawMessage, error)) {
				if service == "actionCards" && method == "view" {
					card, _ := a.actionCardOf(closing, 1)
					done(actionCardHostResponse(t, a, nil), nil)
					if card.ID != "completed" {
						t.Fatal("the mounted card changed identity")
					}
					return
				}
				if service != "actionCards" || method != "act" || len(args) != 4 || args[1] != "completed" || args[2] != "dismiss" {
					t.Fatalf("unexpected dispatch: %s/%s %#v", service, method, args)
				}
				decision := map[string]any{"cardId": "completed", "action": "unknown_action", "phase": "dismissed"}
				a.transcript.applyDurable(round40CardEvent(t, 4, "action-cards/decision", decision))
				result, _ := json.Marshal(map[string]any{"status": "settled", "decision": decision})
				done(result, nil)
			}
			// Refresh the mounted card with the verified Host proposal before dismissal.
			view.Frame()
			if err := view.Click("暂不需要"); err != nil {
				t.Fatal(err)
			}
			a.plugins.call = nil
			view.Frame()
			if !view.HasText("已忽略") || view.HasText("暂不需要") {
				t.Fatalf("the button did not reflect the durable dismissal: %v", view.Texts())
			}
			if _, ok := a.actionCardOf(closing, 1); !ok {
				t.Fatal("dismissal removed the proposal instead of updating it")
			}
			actionCardParityEvidence(t, view, "round40-"+reason+"-dismissed")
		})
	}
}

func TestActionCardRound40InterruptedOnlyAndLiveClosingOfferNone(t *testing.T) {
	resetRecommendationTailDrafts(t)
	var a desktop
	round40ApplyCardEvent(&a, round40CardEvent(t, 0, "turn/start", map[string]any{"turn": 1}))
	round40ApplyCardEvent(&a, round40CardEvent(t, 1, "assistant/message", round40CardAnswer("partial", "中断回答不应采用", 1, true)))
	round40ApplyCardEvent(&a, round40CardEvent(t, 2, "turn/end", map[string]any{"turn": 1, "reason": map[string]any{"kind": "aborted"}}))
	view := recommendationTailView(&a)
	view.Frame()
	if view.HasText("中断回答不应采用") || view.HasText("暂不需要") {
		t.Fatalf("interrupted-only Turn offered a card: %v", view.Texts())
	}
	actionCardParityEvidence(t, view, "round40-interrupted-only")
	// Even an earlier valid proposal cannot render beneath a live closing row.
	a.transcript.rows[0].Interrupted = false
	closing := a.transcript.rows[0]
	closing.Live = true
	if _, ok := a.actionCardOf(closing, 1); ok {
		t.Fatal("a live closing row admitted the earlier proposal")
	}
}

// The native inspector's inheritedEventCount is the sole admission cut, carried
// through Session decode/open, an overlapping follow snapshot and the older pager.
func TestActionCardRound40ForkHistoryAndReplayExcludeCopiedCards(t *testing.T) {
	resetRecommendationTailDrafts(t)
	messages := historyMessages(140)
	put := func(seq int, kind string, data any) {
		messages[seq] = dsh.Message{ID: fmt.Sprint(seq), Type: kind, Raw: round40CardEvent(t, seq, kind, data)}
	}
	put(0, "turn/start", map[string]any{"turn": 1})
	put(1, "assistant/message", round40CardAnswer("parent-card", "继承卡片不得出现", 1, false))
	put(2, "action-cards/decision", map[string]any{"cardId": "parent-card", "action": "unknown_action", "phase": "dismissed"})
	put(3, "turn/end", map[string]any{"turn": 1, "reason": map[string]any{"kind": "stop"}})
	put(6, "session/end-seed", map[string]any{"inherited": true})
	put(7, "turn/start", map[string]any{"turn": 2})
	put(8, "assistant/message", round40CardAnswer("child-card", "子会话自己的卡片", 2, false))
	put(9, "action-cards/decision", map[string]any{"cardId": "child-card", "action": "unknown_action", "phase": "dismissed"})
	put(10, "turn/end", map[string]any{"turn": 2, "reason": map[string]any{"kind": "stop"}})
	wire, err := json.Marshal(map[string]any{"id": "fork-round40", "inheritedEventCount": 6, "messages": messages})
	if err != nil {
		t.Fatal(err)
	}
	var session dsh.Session
	if err := json.Unmarshal(wire, &session); err != nil {
		t.Fatal(err)
	}
	a := &desktop{running: map[string]bool{}}
	for _, message := range messages {
		a.cacheSessionMetadata(session.ID, message.Raw)
	}
	a.showSession(session)
	// Initial newest window omits all the card facts; a follow opening overlaps
	// the full history before the older pager loads that deferred prefix.
	a.transcript.applySnapshot(historySnapshot(t, messages))
	for a.loadOlderHistory() {
	}
	var parent, child transcriptMessage
	for _, row := range a.transcript.rows {
		switch row.MessageID {
		case "parent-card":
			parent = row
		case "child-card":
			child = row
		}
	}
	if parent.MessageID == "" || child.MessageID == "" {
		t.Fatal("history text was removed instead of excluding only its cards")
	}
	if _, ok := a.actionCardOf(parent, 1); ok {
		t.Fatal("the fork's copied proposal was admitted")
	}
	if phase, raw := a.transcript.cardDecision("parent-card"); phase != "" || len(raw) != 0 {
		t.Fatalf("the copied decision survived: %q %s", phase, raw)
	}
	if card, ok := a.actionCardOf(child, 2); !ok || card.ID != "child-card" {
		t.Fatalf("the child's own card was lost: %#v %v", card, ok)
	}
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Padding(20).Children(func() {
			a.actionCardView(c, parent, 1)
			a.actionCardView(c, child, 2)
		})
	}, 900, 600)
	view.Frame()
	if view.HasText("继承卡片不得出现") || !view.HasText("子会话自己的卡片") || !view.HasText("已忽略") {
		t.Fatalf("fork cards rendered incorrectly: %v", view.Texts())
	}
	actionCardParityEvidence(t, view, "round40-fork-own-card-only")
	// Replaying the same records cannot revive the copied decision or proposal.
	a.transcript.applySnapshot(historySnapshot(t, messages))
	if phase, _ := a.transcript.cardDecision("parent-card"); phase != "" {
		t.Fatal("follow replay revived a copied decision")
	}
}

func TestActionCardsRound40DecisionSchemaKeepsLastValidReceipt(t *testing.T) {
	invalid := []string{
		`null`, `[]`, `{"cardId":"card","phase":"dismissed"}`,
		`{"cardId":"","action":"unknown_action","phase":"dismissed"}`,
		`{"cardId":"card","action":"","phase":"dismissed"}`,
		`{"cardId":"card","action":"unknown_action","phase":""}`,
		`{"cardId":"card","action":"unknown_action","phase":null}`,
		`{"cardId":"card","action":"unknown_action","phase":42}`,
		`{"cardId":"card","action":"unknown_action","phase":"dismissed","extra":true}`,
		`{"cardId":"card","action":"unknown_action","phase":"dismissed","data":null}`,
		`{"cardId":"card","action":"unknown_action","phase":"dismissed","data":[]}`,
		`{"cardId":"card","action":"unknown_action","phase":"dismissed","data":"bad"}`,
		`{"cardId":"card","action":"unknown_action","phase":"dismissed","data":true}`,
		`{"cardId":"card","action":"unknown_action","phase":"dismissed","data":1}`,
	}
	for _, kind := range []string{"action-cards/decision", "plugin:action-cards/decision"} {
		t.Run(kind, func(t *testing.T) {
			var tr transcript
			tr.applyDurable(round40CardEvent(t, 0, "assistant/message", round40CardAnswer("card", "严格回执", 1, false)))
			previous := json.RawMessage(`{"cardId":"card","action":"unknown_action","phase":"installed","data":{"slot":"page","nested":[null,true,1]}}`)
			tr.applyDurable(round40CardEvent(t, 1, kind, previous))
			for index, bad := range invalid {
				tr.applyDurable(round40CardEvent(t, index+2, kind, json.RawMessage(bad)))
				phase, receipt := tr.cardDecision("card")
				if phase != "installed" || !actionCardJSONEqual(receipt, previous) || !actionCardJSONEqual(tr.rows[0].CardDecision, previous) {
					t.Fatalf("invalid decision %s replaced the last valid receipt: %q %s", bad, phase, receipt)
				}
			}
			tr.applyDurable(round40CardEvent(t, 100, kind, map[string]any{"cardId": "card", "action": "unknown_action", "phase": "removed", "data": map[string]any{}}))
			phase, receipt := tr.cardDecision("card")
			if phase != "removed" || !actionCardJSONEqual(receipt, json.RawMessage(`{"cardId":"card","action":"unknown_action","phase":"removed","data":{}}`)) {
				t.Fatalf("a valid later receipt failed to replace the whole record: %q %s", phase, receipt)
			}
		})
	}
}

func TestActionCardsRound40InheritedDecisionBoundary(t *testing.T) {
	var tr transcript
	tr.set(nil)
	tr.actionCardInheritedEventCount = 5
	for _, seq := range []int{4, 5} {
		tr.applyDurable(round40CardEvent(t, seq, "action-cards/decision", map[string]any{"cardId": fmt.Sprint(seq), "action": "unknown_action", "phase": "dismissed"}))
	}
	if phase, _ := tr.cardDecision("4"); phase != "" {
		t.Fatal("seq below inheritedEventCount was admitted")
	}
	if phase, _ := tr.cardDecision("5"); phase != "dismissed" {
		t.Fatal("seq equal to inheritedEventCount was incorrectly excluded")
	}
}
