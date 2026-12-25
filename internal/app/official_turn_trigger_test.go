package app

import (
	"encoding/json"
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestTurnTriggerCompactRetry proves an empty retry continuation becomes the
// compact trigger row instead of being dropped as empty context.
func TestTurnTriggerCompactRetry(t *testing.T) {
	var tr transcript
	tr.applyDurable(json.RawMessage(`{"seq":1,"type":"user/message","data":{"role":"user","source":{"kind":"retry"},"content":[]}}`))
	if len(tr.rows) != 1 || tr.rows[0].TurnTrigger == nil {
		t.Fatalf("rows = %+v", tr.rows)
	}
	if tr.rows[0].Kind != "turn-trigger" || tr.rows[0].TurnTrigger.Kind != "retry" || tr.rows[0].TurnTrigger.Seq != 1 {
		t.Fatalf("row = %+v", tr.rows[0])
	}
}

// TestTurnTriggerWithTextStaysContext proves a retry that carries text is still
// logged context, not the compact row.
func TestTurnTriggerWithTextStaysContext(t *testing.T) {
	var tr transcript
	tr.applyDurable(json.RawMessage(`{"seq":5,"type":"user/message","data":{"role":"user","source":{"kind":"retry"},"content":[{"type":"text","text":"继续"}]}}`))
	if len(tr.rows) != 1 || tr.rows[0].TurnTrigger != nil {
		t.Fatalf("rows = %+v", tr.rows)
	}
	if tr.rows[0].Context == nil {
		t.Fatalf("row = %+v, want a context row", tr.rows[0])
	}
}

// TestTurnTriggerViewRenders draws the compact continuation row.
func TestTurnTriggerViewRenders(t *testing.T) {
	a := &desktop{}
	view := ui.NewTester(func(c *ui.Context) {
		a.turnTriggerView(c, transcriptMessage{ID: "turn-trigger:1", TurnTrigger: &turnTriggerRecord{Kind: "retry", Seq: 1}})
	}, 320, 40)
	if !view.HasText("继续生成") {
		t.Fatalf("trigger row missing its copy: %v", view.Texts())
	}
}
