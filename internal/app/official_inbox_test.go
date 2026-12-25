package app

import (
	"encoding/json"
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestInboxClaimMakesWakingTrigger proves a message the next-turn claim took
// renders as the trigger row, not as logged context (message.ts:96-111).
func TestInboxClaimMakesWakingTrigger(t *testing.T) {
	var tr transcript
	tr.applyDurable(json.RawMessage(`{"seq":1,"type":"agent/inbox/spliced","data":{"target":"next-turn","start":0,"inserted":[{"id":"m1","source":{"kind":"schedule"}}]}}`))
	tr.applyDurable(json.RawMessage(`{"seq":2,"type":"agent/inbox/spliced","data":{"target":"next-turn","start":0,"removedCount":1,"inserted":[]}}`))
	if !tr.inboxClaimed("next-turn", "m1") {
		t.Fatal("the claim did not take the pending message")
	}
	tr.applyDurable(json.RawMessage(`{"seq":3,"type":"user/message","data":{"id":"m1","role":"user","source":{"kind":"schedule"},"content":[{"type":"text","text":"运行报告"}]}}`))
	if len(tr.rows) != 1 || tr.rows[0].TurnTrigger == nil {
		t.Fatalf("rows = %+v, want one trigger row", tr.rows)
	}
	if tr.rows[0].TurnTrigger.Kind != "schedule" || tr.rows[0].Kind != "turn-trigger" {
		t.Fatalf("row = %+v", tr.rows[0])
	}
}

// TestInboxWithoutClaimStaysContext proves an unclaimed injected message keeps
// the logged-context presentation.
func TestInboxWithoutClaimStaysContext(t *testing.T) {
	var tr transcript
	tr.applyDurable(json.RawMessage(`{"seq":1,"type":"agent/inbox/spliced","data":{"target":"next-turn","start":0,"inserted":[{"id":"m1","source":{"kind":"schedule"}}]}}`))
	tr.applyDurable(json.RawMessage(`{"seq":2,"type":"user/message","data":{"id":"m1","role":"user","source":{"kind":"schedule"},"content":[{"type":"text","text":"运行报告"}]}}`))
	if len(tr.rows) != 1 || tr.rows[0].TurnTrigger != nil {
		t.Fatalf("rows = %+v, an unclaimed message became a trigger", tr.rows)
	}
	if tr.rows[0].Context == nil {
		t.Fatalf("row = %+v, want a context row", tr.rows[0])
	}
}

// TestInboxCanceledClaimTakesNothing proves a canceled splice claims nothing.
func TestInboxCanceledClaimTakesNothing(t *testing.T) {
	var tr transcript
	tr.applyDurable(json.RawMessage(`{"seq":1,"type":"agent/inbox/spliced","data":{"target":"next-turn","start":0,"inserted":[{"id":"m1","source":{"kind":"goal"}}]}}`))
	tr.applyDurable(json.RawMessage(`{"seq":2,"type":"agent/inbox/spliced","data":{"target":"next-turn","start":0,"removedCount":1,"outcome":"canceled"}}`))
	if tr.inboxClaimed("next-turn", "m1") {
		t.Fatal("a canceled splice claimed a message")
	}
}

// TestTurnTriggerFaceNamesFamilies covers the waking titles.
func TestTurnTriggerFaceNamesFamilies(t *testing.T) {
	a := &desktop{}
	view := ui.NewTester(func(c *ui.Context) {
		a.turnTriggerView(c, transcriptMessage{ID: "t", TurnTrigger: &turnTriggerRecord{Kind: "schedule", Seq: 1}})
		a.turnTriggerView(c, transcriptMessage{ID: "t2", TurnTrigger: &turnTriggerRecord{Kind: "retry", Seq: 2}})
	}, 320, 60)
	for _, want := range []string{"定时任务触发", "继续生成"} {
		if !view.HasText(want) {
			t.Fatalf("trigger rows missing %q: %v", want, view.Texts())
		}
	}
}
