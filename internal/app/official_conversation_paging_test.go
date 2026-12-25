package app

import (
	"encoding/json"
	"strings"
	"testing"

	"dsh-mygo/internal/host/dsh"
)

func TestConversationPageRejectsStalledCursor(t *testing.T) {
	rows := historyMessages(6)
	for _, tc := range []dsh.HistoryPage{
		{HasMore: true},
		{Events: []json.RawMessage{rows[0].Raw}, HasMore: true},
		{Events: []json.RawMessage{rows[5].Raw}},
		{Events: []json.RawMessage{rows[3].Raw, rows[3].Raw}},
		{Events: []json.RawMessage{rows[3].Raw, rows[1].Raw}},
		{Events: []json.RawMessage{json.RawMessage(`{}`)}},
	} {
		if _, _, err := conversationPage(tc, 5); err == nil {
			t.Fatal("invalid page was accepted")
		}
	}
	ms, next, err := conversationPage(dsh.HistoryPage{Events: []json.RawMessage{rows[0].Raw, rows[1].Raw}}, 2)
	if err != nil || len(ms) != 2 || next != 0 || ms[0].ID != "0" {
		t.Fatal("lost the first event", err)
	}
}

func TestWorkspaceNavigationPagedHistory(t *testing.T) {
	carrier := strings.Replace(workspaceListsCarrier56, "q.op==='create'", "q.op==='create'||q.op==='page'", 1)
	f := newWorkspaceNavigationFixture56(t, carrier)
	all := historyMessages(7)
	clickWorkspaceNavigation56(t, f, "sidebar", "同区目标B")
	open := nextWorkspaceNavigation56(t, f, "open")
	s := f.opened(open)
	s.Messages = all[5:]
	s.HistoryBefore = 5
	f.release(t, open, s, "")
	settleWorkspaceNavigation56(t, f, func() bool { return !f.a.opening })
	finishWorkspaceNavigationList56(t, f, open.CWD, open.SessionID, s.Title)
	if !f.a.hasOlderHistory() || len(f.a.transcript.rows) != 2 || len(f.requests(t)) != 2 {
		t.Fatal("the first frame fetched unnecessary history")
	}
	f.a.loadOlderHistory()
	first := nextWorkspaceNavigation56(t, f, "page")
	f.a.loadOlderHistory()
	if len(f.requests(t)) != 3 {
		t.Fatal("second click repeated an in-flight page request")
	}
	f.release(t, first, nil, "offline")
	settleWorkspaceNavigation56(t, f, func() bool { return f.a.historyCancel == nil })
	if !f.a.historyPageError || f.a.historyBefore != 5 || len(f.a.transcript.rows) != 2 {
		t.Fatal("page failure lost the cursor or loaded transcript")
	}
	f.a.loadOlderHistory()
	request := nextWorkspaceNavigation56(t, f, "page")
	records := []map[string]any{{"event": all[3].Raw}, {"event": all[4].Raw}}
	f.release(t, request, map[string]any{"records": records, "hasMore": true}, "")
	settleWorkspaceNavigation56(t, f, func() bool { return f.a.historyCancel == nil })
	if f.a.historyBefore != 3 || len(f.a.transcript.rows) != 4 || f.a.transcript.rows[0].ID != "3" {
		t.Fatal("retry lost earlier records")
	}
	f.a.loadOlderHistory()
	stale := nextWorkspaceNavigation56(t, f, "page")
	f.release(t, stale, map[string]any{"records": []map[string]any{{"event": all[2].Raw}}}, "")
	// The same session can reopen at exactly the same cursor before the
	// queued UI callback is delivered. Its previous page no longer owns it.
	s.HistoryBefore = 3
	s.Messages = all[3:]
	f.a.showSession(s)
	f.apply(t)
	if f.a.historyBefore != 3 || len(f.a.transcript.rows) != 4 || f.a.transcript.rows[0].ID != "3" {
		t.Fatal("late page replaced the reopened conversation")
	}
}
