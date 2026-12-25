package app

import "testing"

func toolTreeTestMessage(callID, parentCallID string) transcriptMessage {
	return transcriptMessage{
		ID:   callID,
		Kind: "tool",
		Tool: &toolRecord{CallID: callID, ParentCallID: parentCallID, Name: "read", Status: "done"},
	}
}

func TestToolTreeParentChildren(t *testing.T) {
	messages := []transcriptMessage{
		toolTreeTestMessage("child-1", "parent"),
		toolTreeTestMessage("parent", ""),
		toolTreeTestMessage("child-2", "parent"),
	}

	roots := toolTreeRoots(messages)
	if len(roots) != 1 {
		t.Fatalf("got %d roots, want 1", len(roots))
	}
	if got := roots[0].message.Tool.CallID; got != "parent" {
		t.Fatalf("root call ID = %q, want parent", got)
	}
	if len(roots[0].children) != 2 {
		t.Fatalf("got %d children, want 2", len(roots[0].children))
	}
	for i, want := range []string{"child-1", "child-2"} {
		if got := roots[0].children[i].message.Tool.CallID; got != want {
			t.Errorf("child %d call ID = %q, want %q", i, got, want)
		}
	}
}

func TestToolTreeOrphanBecomesRoot(t *testing.T) {
	roots := toolTreeRoots([]transcriptMessage{
		toolTreeTestMessage("orphan", "outside-window"),
	})
	if len(roots) != 1 {
		t.Fatalf("got %d roots, want 1", len(roots))
	}
	if got := roots[0].message.Tool.CallID; got != "orphan" {
		t.Fatalf("root call ID = %q, want orphan", got)
	}
	if len(roots[0].children) != 0 {
		t.Fatalf("orphan has %d children, want none", len(roots[0].children))
	}
}

func TestToolTreeOrder(t *testing.T) {
	messages := []transcriptMessage{
		toolTreeTestMessage("second-root", ""),
		toolTreeTestMessage("second-child", "first-root"),
		toolTreeTestMessage("first-root", ""),
		toolTreeTestMessage("first-child", "first-root"),
	}

	roots := toolTreeRoots(messages)
	if len(roots) != 2 {
		t.Fatalf("got %d roots, want 2", len(roots))
	}
	for i, want := range []string{"second-root", "first-root"} {
		if got := roots[i].message.Tool.CallID; got != want {
			t.Errorf("root %d call ID = %q, want %q", i, got, want)
		}
	}
	for i, want := range []string{"second-child", "first-child"} {
		if got := roots[1].children[i].message.Tool.CallID; got != want {
			t.Errorf("child %d call ID = %q, want %q", i, got, want)
		}
	}
}

func TestToolTreeEmpty(t *testing.T) {
	if roots := toolTreeRoots(nil); len(roots) != 0 {
		t.Fatalf("got %d roots for nil input, want 0", len(roots))
	}
	if roots := toolTreeRoots([]transcriptMessage{}); len(roots) != 0 {
		t.Fatalf("got %d roots for empty input, want 0", len(roots))
	}
}
