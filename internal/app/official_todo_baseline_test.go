package app

import (
	"encoding/json"
	"testing"
)

// TestTodoCallRecordsBaseline proves a todo_write call keeps the plan it started
// from, so its row can show the change instead of the whole list.
func TestTodoCallRecordsBaseline(t *testing.T) {
	var tr transcript
	tr.applyDurable(json.RawMessage(`{"seq":1,"type":"todo/write","data":{"todos":[{"content":"A","status":"pending"},{"content":"B","status":"completed"}]}}`))
	tr.applyDurable(json.RawMessage(`{"seq":2,"type":"tool/call","data":{"callId":"c1","name":"todo_write","arguments":"{\"todos\":[{\"content\":\"A\",\"status\":\"in_progress\"}]}"}}`))

	base := tr.todoBaseline("c1")
	if len(base) != 2 || base[0].Content != "A" || base[0].Status != "pending" {
		t.Fatalf("baseline = %+v", base)
	}
	if tr.todoBaseline("missing") != nil {
		t.Fatalf("unknown call returned a baseline")
	}
}

// TestTodoBaselineOnlyTheFirstCall keeps a repeated call from overwriting the
// baseline with the state it already changed.
func TestTodoBaselineOnlyTheFirstCall(t *testing.T) {
	var tr transcript
	tr.applyDurable(json.RawMessage(`{"seq":1,"type":"todo/write","data":{"todos":[{"content":"A","status":"pending"}]}}`))
	tr.applyDurable(json.RawMessage(`{"seq":2,"type":"tool/call","data":{"callId":"c1","name":"todo_write","arguments":"{\"todos\":[{\"content\":\"A\",\"status\":\"completed\"}]}"}}`))
	tr.applyDurable(json.RawMessage(`{"seq":3,"type":"tool/result","data":{"callId":"c1","message":{"role":"tool","toolCallId":"c1","content":[{"type":"text","text":"ok"}]}}}`))
	tr.applyDurable(json.RawMessage(`{"seq":4,"type":"todo/write","data":{"todos":[{"content":"A","status":"completed"}]}}`))
	tr.applyDurable(json.RawMessage(`{"seq":5,"type":"tool/call","data":{"callId":"c1","name":"todo_write","arguments":"{}"}}`))

	base := tr.todoBaseline("c1")
	if len(base) != 1 || base[0].Status != "pending" {
		t.Fatalf("baseline = %+v, want the plan before the first call", base)
	}
}
