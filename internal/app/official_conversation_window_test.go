package app

import (
	"encoding/json"
	"fmt"
	"testing"

	"dsh-mygo/internal/host/dsh"
)

func historyMessages(count int) []dsh.Message {
	messages := make([]dsh.Message, 0, count)
	for seq := 0; seq < count; seq++ {
		raw := fmt.Sprintf(`{"seq":%d,"type":"user/message","data":{"id":"m%d","source":{"kind":"user"},"content":[{"type":"text","text":"第%d条"}]}}`, seq, seq, seq)
		messages = append(messages, dsh.Message{ID: fmt.Sprint(seq), Role: "user", Text: fmt.Sprintf("第%d条", seq), Raw: json.RawMessage(raw)})
	}
	return messages
}

// Opening a long Session must cost one window, not the whole transcript.
func TestLongHistoryOpensOnItsNewestWindow(t *testing.T) {
	messages := historyMessages(300)
	shown, backlog := splitHistoryWindow(messages)
	if len(shown) != conversationInitialWindow {
		t.Fatalf("shown = %d, want %d", len(shown), conversationInitialWindow)
	}
	if len(backlog) != 300-conversationInitialWindow {
		t.Fatalf("backlog = %d, want %d", len(backlog), 300-conversationInitialWindow)
	}
	if shown[0].ID != fmt.Sprint(300-conversationInitialWindow) || shown[len(shown)-1].ID != "299" {
		t.Fatalf("window is not the newest slice: %s..%s", shown[0].ID, shown[len(shown)-1].ID)
	}
	if backlog[len(backlog)-1].ID != fmt.Sprint(300-conversationInitialWindow-1) {
		t.Fatalf("backlog does not end where the window starts: %s", backlog[len(backlog)-1].ID)
	}
}

// Reaching the top folds in the next older window and keeps the order.
func TestOlderWindowIsPrependedInOrder(t *testing.T) {
	messages := historyMessages(300)
	shown, backlog := splitHistoryWindow(messages)
	var a desktop
	a.historyBacklog = backlog
	for _, message := range shown {
		a.transcript.applyHistory(message)
	}
	if len(a.transcript.rows) == 0 {
		t.Fatal("the newest window rendered nothing")
	}
	before := len(a.transcript.rows)
	if !a.loadOlderHistory() {
		t.Fatal("the older window was not loaded")
	}
	if len(a.historyBacklog) != len(backlog)-conversationOlderWindow {
		t.Fatalf("backlog = %d, want %d", len(a.historyBacklog), len(backlog)-conversationOlderWindow)
	}
	if len(a.transcript.rows) <= before {
		t.Fatalf("rows did not grow: %d -> %d", before, len(a.transcript.rows))
	}
	// The prepended rows are the ones recorded just before the shown window.
	oldest := fmt.Sprint(300 - conversationInitialWindow - conversationOlderWindow)
	if a.transcript.rows[0].ID != oldest {
		t.Fatalf("oldest row = %s, want %s", a.transcript.rows[0].ID, oldest)
	}
	// A second fold continues backwards without duplicating rows.
	seen := map[string]bool{}
	for _, row := range a.transcript.rows {
		if seen[row.ID] {
			t.Fatalf("row %s duplicated", row.ID)
		}
		seen[row.ID] = true
	}
	if !a.loadOlderHistory() {
		t.Fatal("the second older window was not loaded")
	}
	if a.transcript.rows[0].ID != fmt.Sprint(300-conversationInitialWindow-2*conversationOlderWindow) {
		t.Fatalf("second fold landed at %s", a.transcript.rows[0].ID)
	}
}

func TestOlderHistoryPreservesLiveRowUpdates(t *testing.T) {
	messages := historyMessages(200)
	shown, backlog := splitHistoryWindow(messages)
	a := desktop{historyBacklog: backlog}
	for _, message := range shown {
		a.transcript.applyHistory(message)
	}
	a.transcript.applyEvent(dsh.Event{Type: "tool/call", Raw: json.RawMessage(
		`{"seq":200,"type":"tool/call","data":{"callId":"call","name":"read"}}`,
	)})

	if !a.loadOlderHistory() {
		t.Fatal("older history did not load")
	}
	a.transcript.applyEvent(dsh.Event{Type: "tool/result", Raw: json.RawMessage(
		`{"seq":201,"type":"tool/result","data":{"message":{"source":{"kind":"tool","callId":"call"},"content":[{"type":"text","text":"completed"}]}}}`,
	)})

	if len(a.transcript.rows) != 201 {
		t.Fatalf("got %d rows, want 200 messages and one tool row", len(a.transcript.rows))
	}
	for i, message := range messages {
		if row := a.transcript.rows[i]; row.ID != message.ID || row.Text != message.Text {
			t.Fatalf("message %s was replaced by row %s", message.ID, row.ID)
		}
	}
	last := a.transcript.rows[200]
	if last.Tool == nil || last.Tool.Status != "done" || last.Tool.Name != "read" || last.Text != "completed" {
		t.Fatalf("tool row did not settle in place: %+v", last)
	}
}

func TestOpeningSnapshotKeepsOlderHistoryPaged(t *testing.T) {
	messages := historyMessages(602)
	a := desktop{
		running: map[string]bool{},
		openingEvents: []dsh.Event{{
			SessionID: "session", Type: "snapshot", Raw: historySnapshot(t, messages[102:]),
		}},
	}
	a.showSession(dsh.Session{ID: "session", Messages: messages[:600]})

	checkRows := func(first int) {
		t.Helper()
		if got, want := len(a.transcript.rows), len(messages)-first; got != want {
			t.Fatalf("got %d rows, want %d starting at %d", got, want, first)
		}
		for i, row := range a.transcript.rows {
			if want := messages[first+i].ID; row.ID != want {
				t.Fatalf("row %d = %s, want %s", i, row.ID, want)
			}
		}
	}
	checkRows(480)
	for first := 400; first >= 0; first -= conversationOlderWindow {
		if !a.loadOlderHistory() {
			t.Fatalf("older history did not load at row %d", first)
		}
		checkRows(first)
	}
}

func TestOlderHistoryKeepsOneRowForToolSpanningWindows(t *testing.T) {
	messages := historyMessages(121)
	messages[0].Raw = json.RawMessage(`{"seq":0,"type":"tool/call","data":{"callId":"call","name":"read"}}`)
	messages[120].Raw = json.RawMessage(`{"seq":120,"type":"tool/result","data":{"message":{"source":{"kind":"tool","callId":"call"},"content":[{"type":"text","text":"completed"}]}}}`)
	a := desktop{running: map[string]bool{}}
	a.showSession(dsh.Session{ID: "session", Messages: messages})
	a.loadOlderHistory()

	if len(a.transcript.rows) != 120 {
		t.Fatalf("got %d rows, want 119 messages and one tool row", len(a.transcript.rows))
	}
	last := a.transcript.rows[119]
	if last.Tool == nil || last.Tool.Status != "done" || last.Tool.Name != "read" || last.Text != "completed" {
		t.Fatalf("tool row did not retain the call and result: %+v", last)
	}
}

func historySnapshot(t *testing.T, messages []dsh.Message) json.RawMessage {
	t.Helper()
	records := make([]map[string]json.RawMessage, 0, len(messages))
	for _, message := range messages {
		records = append(records, map[string]json.RawMessage{"event": message.Raw})
	}
	raw, err := json.Marshal(map[string]any{"records": records})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// A short Session keeps its single window and has nothing pending.
func TestShortHistoryHasNoBacklog(t *testing.T) {
	shown, backlog := splitHistoryWindow(historyMessages(5))
	if len(shown) != 5 || backlog != nil {
		t.Fatalf("shown = %d, backlog = %d", len(shown), len(backlog))
	}
	var a desktop
	if a.loadOlderHistory() {
		t.Fatal("an empty backlog reported a load")
	}
}
