package app

import (
	"encoding/json"
	"testing"

	"dsh-mygo/internal/host/dsh"
)

// TestInteractionQueueKeepsNewerRequest proves a second approval waits behind
// the shown one instead of replacing it, and takes its place when it settles.
func TestInteractionQueueKeepsNewerRequest(t *testing.T) {
	a := &desktop{}
	a.enqueueInteraction("s", &interaction{ID: "a1", Label: "first"})
	a.enqueueInteraction("s", &interaction{ID: "a2", Label: "second"})

	if current := a.pending["s"]; current == nil || current.ID != "a1" {
		t.Fatalf("shown = %+v, want a1", current)
	}
	if queue := a.pendingQueue["s"]; len(queue) != 1 || queue[0].ID != "a2" {
		t.Fatalf("queue = %+v, want a2 waiting", a.pendingQueue["s"])
	}

	a.resolveInteraction("s", "a1")
	if current := a.pending["s"]; current == nil || current.ID != "a2" {
		t.Fatalf("shown after resolve = %+v, want a2 promoted", current)
	}
	if len(a.pendingQueue["s"]) != 0 {
		t.Fatalf("queue = %+v, want empty", a.pendingQueue["s"])
	}

	a.resolveInteraction("s", "a2")
	if a.pending["s"] != nil {
		t.Fatalf("shown = %+v, want none", a.pending["s"])
	}
}

// TestLateReceiptCannotClearNewRequest proves an older request's receipt does
// not drop the request the user is answering now.
func TestLateReceiptCannotClearNewRequest(t *testing.T) {
	a := &desktop{}
	a.enqueueInteraction("s", &interaction{ID: "a2", Label: "current"})
	a.resolveInteraction("s", "a1")
	if current := a.pending["s"]; current == nil || current.ID != "a2" {
		t.Fatalf("shown = %+v, a late receipt cleared it", current)
	}
}

// TestApprovalEventQueuesBehindShownQuestion drives the event path: an approval
// arriving while a question shows is queued, not shown.
func TestApprovalEventQueuesBehindShownQuestion(t *testing.T) {
	a := &desktop{running: map[string]bool{}}
	a.applyEvent(dsh.Event{Type: "question", SessionID: "s", CallID: "q1",
		Questions: json.RawMessage(`[{"id":"q","question":"Which?","options":[{"label":"A"}]}]`)})
	if current := a.pending["s"]; current == nil || current.ID != "q1" {
		t.Fatalf("shown = %+v, want the question", current)
	}
	a.applyEvent(dsh.Event{Type: "approval", SessionID: "s", CallID: "a1", ToolName: "shell"})
	if current := a.pending["s"]; current == nil || current.ID != "q1" {
		t.Fatalf("shown = %+v, the approval replaced the question", current)
	}
	if queue := a.pendingQueue["s"]; len(queue) != 1 || queue[0].ID != "a1" {
		t.Fatalf("queue = %+v, want the approval waiting", a.pendingQueue["s"])
	}
	a.applyEvent(dsh.Event{Type: "question-resolved", SessionID: "s", CallID: "q1"})
	if current := a.pending["s"]; current == nil || current.ID != "a1" {
		t.Fatalf("shown = %+v, want the approval promoted", current)
	}
	a.applyEvent(dsh.Event{Type: "turn/end", SessionID: "s"})
	if a.pending["s"] != nil || len(a.pendingQueue["s"]) != 0 {
		t.Fatalf("turn end left interactions: shown=%+v queue=%+v", a.pending["s"], a.pendingQueue["s"])
	}
}
