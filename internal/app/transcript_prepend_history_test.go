package app

import (
	"slices"
	"testing"
)

func TestPrependHistoryReusesRowsAndKeepsNewestDuplicate(t *testing.T) {
	var current, page transcript
	current.set([]transcriptMessage{{ID: "4", Text: "latest"}, {ID: "5"}, {ID: "6"}})
	current.rows = slices.Grow(current.rows, 2)
	base := &current.rows[0]
	current.chat = &chatProjection{}
	page.set([]transcriptMessage{{ID: "2"}, {ID: "4", Text: "stale"}, {ID: "3"}})
	page.seen[2] = struct{}{}
	if !current.prependHistory(page) || &current.rows[0] != base {
		t.Fatal("prepending into available capacity replaced the backing array")
	}
	if current.chat != nil {
		t.Fatal("prepend retained a stale chat projection")
	}

	// Force the next prepend to grow the destination.
	current.rows = slices.Clip(current.rows)
	page.set([]transcriptMessage{{ID: "1"}, {ID: "2", Text: "old"}})
	page.seen[1] = struct{}{}
	if !current.prependHistory(page) || current.prependHistory(page) {
		t.Fatal("expected one new page followed by a duplicate-only replay")
	}
	want := []string{"1", "2", "3", "4", "5", "6"}
	if len(current.rows) != len(want) || len(current.index) != len(want) {
		t.Fatalf("got %d rows and %d indices", len(current.rows), len(current.index))
	}
	for i, id := range want {
		if pos, ok := current.index[id]; !ok || pos != i || current.rows[i].ID != id {
			t.Fatalf("expected row %q at %d, got %q with index %v", id, i, current.rows[i].ID, current.index)
		}
	}
	if current.rows[3].Text != "latest" || len(current.seen) != 2 {
		t.Fatal("lost the newest text or a page's event history")
	}
}

func TestPrependHistoryMergesEarlierCallIntoSettledResult(t *testing.T) {
	var current, page transcript
	id := toolRowID("call")
	current.set([]transcriptMessage{
		{ID: id, Role: "tool", Kind: "tool", Text: "completed", Tool: &toolRecord{CallID: "call", Status: "done"}},
		{ID: "answer"},
	})
	page.set([]transcriptMessage{{ID: "question"}})
	page.projectCall("call", "read", `{"path":"example.txt"}`, "running")
	if !current.prependHistory(page) || len(current.rows) != 3 || current.index[id] != 1 {
		t.Fatal("the call and result must share one row between question and answer")
	}
	row := current.rows[1]
	if row.Tool == nil || row.Tool.Name != "read" || row.Tool.Status != "done" || row.Live || row.Text != "completed" {
		t.Fatalf("incomplete or reopened tool result: %+v", row)
	}
}
