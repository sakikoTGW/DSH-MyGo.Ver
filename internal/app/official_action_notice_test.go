package app

import (
	"encoding/json"
	"testing"
)

// TestActionCardsNoticeStaysOutOfTranscript proves the model-facing status
// notice never becomes a visible conversation row (projection.ts:106-109 folds
// it as an acknowledgement only).
func TestActionCardsNoticeStaysOutOfTranscript(t *testing.T) {
	var tr transcript
	tr.applyDurable(json.RawMessage(`{"seq":1,"type":"user/message","data":{"id":"n1","role":"user","source":{"kind":"action-cards","through":3,"form":"notice","summary":"Action card status updated"},"content":[{"type":"text","text":"status facts"}]}}`))
	if len(tr.rows) != 0 {
		t.Fatalf("rows = %+v, the notice leaked into the conversation", tr.rows)
	}
}

// TestOtherInjectedMessagesStillShow proves the suppression is specific to the
// action-cards notice.
func TestOtherInjectedMessagesStillShow(t *testing.T) {
	var tr transcript
	tr.applyDurable(json.RawMessage(`{"seq":1,"type":"user/message","data":{"id":"g1","role":"user","source":{"kind":"goal"},"content":[{"type":"text","text":"目标上下文"}]}}`))
	if len(tr.rows) != 1 || tr.rows[0].Context == nil {
		t.Fatalf("rows = %+v, want the goal context row", tr.rows)
	}
}
