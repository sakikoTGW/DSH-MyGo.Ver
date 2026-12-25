package app

import (
	"encoding/json"
	"testing"
)

// TestSystemPromptCards proves the first system/message is the original prompt
// and a later non-empty one is an update, each owning its own card.
func TestSystemPromptCards(t *testing.T) {
	var tr transcript
	tr.applyDurable(json.RawMessage(`{"seq":5,"type":"system/message","data":{"turn":1,"step":1,"message":{"role":"system","content":[{"type":"text","text":"你是助手"}]}}}`))
	if len(tr.rows) != 1 || tr.rows[0].System == nil {
		t.Fatalf("rows = %+v", tr.rows)
	}
	if got := tr.rows[0].System; got.Text != "你是助手" || got.Update || got.Turn != 1 || got.Step != 1 {
		t.Fatalf("first prompt = %+v", got)
	}
	tr.applyDurable(json.RawMessage(`{"seq":6,"type":"system/message","data":{"turn":2,"step":1,"message":{"role":"system","content":[{"type":"text","text":"补充指令"}]}}}`))
	if len(tr.rows) != 2 || tr.rows[1].System == nil || !tr.rows[1].System.Update {
		t.Fatalf("rows = %+v, want an update card", tr.rows)
	}
}

// TestSystemPromptEmptyIgnored keeps an empty or whitespace-only prompt out of
// the flow.
func TestSystemPromptEmptyIgnored(t *testing.T) {
	var tr transcript
	tr.applyDurable(json.RawMessage(`{"seq":5,"type":"system/message","data":{"turn":1,"step":1,"message":{"role":"system","content":[{"type":"text","text":"   "}]}}}`))
	if len(tr.rows) != 0 {
		t.Fatalf("rows = %+v, want none", tr.rows)
	}
}

// TestContextMessageRow projects a non-user user/message as a context row, not a
// person's message.
func TestContextMessageRow(t *testing.T) {
	var tr transcript
	tr.applyDurable(json.RawMessage(`{"seq":7,"type":"user/message","data":{"role":"user","source":{"kind":"agent-instructions"},"content":[{"type":"text","text":"工作区规则：先跑测试"}]}}`))
	if len(tr.rows) != 1 {
		t.Fatalf("rows = %+v", tr.rows)
	}
	row := tr.rows[0]
	if row.Role != "event" || row.Kind != "context" || row.Context == nil {
		t.Fatalf("row = %+v", row)
	}
	if row.Context.Kind != "agent-instructions" || row.Context.Text != "工作区规则：先跑测试" {
		t.Fatalf("context = %+v", row.Context)
	}
}

// TestCompactionCheckpointIsNotContext keeps the checkpoint on its own marker
// instead of a context row.
func TestCompactionCheckpointIsNotContext(t *testing.T) {
	var tr transcript
	tr.applyDurable(json.RawMessage(`{"seq":8,"type":"user/message","surfaceOp":{"op":"replace"},"data":{"role":"user","source":{"kind":"compact-checkpoint","compactionId":"c1"},"content":[{"type":"text","text":"checkpoint"}]}}`))
	if len(tr.rows) != 1 || tr.rows[0].Compaction == nil || tr.rows[0].Context != nil {
		t.Fatalf("rows = %+v", tr.rows)
	}
}
