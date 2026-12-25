package app

import (
	"strings"
	"testing"

	"dsh-mygo/internal/host/dsh"
)

func TestWorkspaceNavigationLargeOpeningSnapshot(t *testing.T) {
	f := newWorkspaceNavigationFixture56(t)
	clickWorkspaceNavigation56(t, f, "sidebar", "同区目标B")
	open := nextWorkspaceNavigation56(t, f, "open")

	// The follower can deliver its 500-message window before Open finishes
	// decoding a long imported history. Only its last row is newer than Open.
	messages := historyMessages(602)
	window := append([]dsh.Message(nil), messages[101:601]...)
	window[0].Raw = []byte(`{"type":"tool/result","seq":101,"data":{"message":{"content":[{"type":"text","text":"` +
		strings.Repeat("x", navigationEventByteLimit56) + `"}]}}}`)
	queue := func(kind string, raw []byte) {
		f.a.queueOpeningEvent(dsh.Event{SessionID: open.SessionID, Type: kind, Raw: raw})
	}
	queue("snapshot", historySnapshot(t, window))
	queue("user/message", messages[601].Raw)
	if f.a.sessionNavigation.overflow {
		t.Fatal("opening snapshot exhausted the live update budget")
	}

	session := f.opened(open)
	session.Messages = messages[:600]
	f.release(t, open, session, "")
	settleWorkspaceNavigation56(t, f, func() bool { return !f.a.opening })
	finishWorkspaceNavigationList56(t, f, open.CWD, open.SessionID, session.Title)
	if f.a.sessionID != open.SessionID || len(f.a.historyBacklog) != 600-conversationInitialWindow {
		t.Fatal("long history did not open on its newest window")
	}
	for f.a.loadOlderHistory() {
	}
	if len(f.a.transcript.rows) != len(messages) {
		t.Fatalf("got %d rows, want %d", len(f.a.transcript.rows), len(messages))
	}
	for i, row := range f.a.transcript.rows {
		if row.ID != messages[i].ID {
			t.Fatalf("row %d = %s, want %s", i, row.ID, messages[i].ID)
		}
	}
}
