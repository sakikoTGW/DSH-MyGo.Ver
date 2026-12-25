package app

import (
	"encoding/json"
	"testing"
)

func checkChatForkBoundary(t *testing.T, meta *sessionMeta, turn int, reply transcriptMessage, wantSeq int64, wantOK bool) {
	t.Helper()
	seq, ok := meta.replyForkBoundary(turn, reply)
	if seq != wantSeq || ok != wantOK {
		t.Fatalf("turn %d reply %q (live=%t) got (%d, %t), want (%d, %t)", turn, reply.ID, reply.Live, seq, ok, wantSeq, wantOK)
	}
}

func TestChatForkBoundaryLaterEvents(t *testing.T) {
	for _, tc := range []struct {
		name    string
		event   string
		canFork bool
	}{
		{"tool call", `{"seq":14,"type":"tool/call","data":{"turn":1,"step":2,"callId":"c1"}}`, false},
		{"appended result", `{"seq":14,"type":"tool/result","surfaceOp":"append","data":{"turn":1,"message":{"source":{"callId":"c1"}}}}`, false},
		{"legacy result", `{"seq":14,"type":"tool/result","data":{"turn":1,"message":{"toolCallId":"c1"}}}`, false},
		{"replacement result", `{"seq":14,"type":"tool/result","surfaceOp":{"op":"replace","startSeq":8,"endSeq":8},"data":{"turn":1,"message":{"source":{"callId":"c1"}}}}`, true},
		{"retry", `{"seq":14,"type":"llm/retry","data":{"turn":1,"step":2,"retryId":"r1","retry":1}}`, false},
		{"uncommitted attempt", `{"seq":14,"type":"assistant/attempt","data":{"turn":1,"step":2}}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var meta sessionMeta
			meta.recordHistoryEvent(json.RawMessage(`{"seq":10,"type":"assistant/message","surfaceOp":"append","data":{"turn":1,"step":1}}`))
			meta.recordHistoryEvent(json.RawMessage(`{"seq":18,"type":"turn/end","time":18000,"data":{"turn":1,"reason":{"kind":"stop"}}}`))
			reply := transcriptMessage{ID: "10:2", Role: "assistant", Kind: "text"}
			checkChatForkBoundary(t, &meta, 1, reply, 18, true)

			// Backfill the gap after the end has already been indexed.
			meta.recordHistoryEvent(json.RawMessage(tc.event))
			if tc.canFork {
				checkChatForkBoundary(t, &meta, 1, reply, 18, true)
			} else {
				checkChatForkBoundary(t, &meta, 1, reply, 0, false)
			}
		})
	}
}

func TestChatForkBoundaryOutOfOrderHistory(t *testing.T) {
	var meta sessionMeta
	meta.apply(json.RawMessage(`{"type":"snapshot","records":[
		{"event":{"seq":20,"type":"turn/end","data":{"turn":1,"reason":{"kind":"stop"}}}},
		{"event":{"seq":24,"type":"assistant/message","surfaceOp":"append","data":{"turn":2,"step":1}}},
		{"event":{"seq":29,"type":"turn/end","data":{"turn":2,"reason":{"kind":"stop"}}}}
	]}`))
	// Older pages arrive newest first. A smaller sequence must never reclaim the tail.
	meta.recordHistoryEvent(json.RawMessage(`{"seq":17,"type":"assistant/message","surfaceOp":"append","data":{"turn":1,"step":3}}`))
	meta.recordHistoryEvent(json.RawMessage(`{"seq":15,"type":"llm/retry","data":{"turn":1,"step":3,"retryId":"r1"}}`))
	meta.recordHistoryEvent(json.RawMessage(`{"seq":12,"type":"tool/call","data":{"turn":1,"step":2,"callId":"c1"}}`))
	meta.recordHistoryEvent(json.RawMessage(`{"seq":10,"type":"assistant/message","surfaceOp":"append","data":{"turn":1,"step":1}}`))

	last := transcriptMessage{ID: "17:0", Role: "assistant", Kind: "text"}
	checkChatForkBoundary(t, &meta, 1, last, 20, true)
	checkChatForkBoundary(t, &meta, 1, transcriptMessage{ID: "10:0", Role: "assistant", Kind: "text"}, 0, false)
	checkChatForkBoundary(t, &meta, 2, transcriptMessage{ID: "24", Role: "assistant", Kind: "text"}, 29, true)
	last.Live = true
	checkChatForkBoundary(t, &meta, 1, last, 0, false)
}

func TestChatForkBoundaryRequiresReplyOwnership(t *testing.T) {
	var meta sessionMeta
	content, end := int64(12), int64(18)
	meta.recordForkEvent(1, &content, false)
	meta.recordForkEvent(1, &end, true)
	reply := transcriptMessage{ID: "12:1", Role: "assistant", Kind: "text"}
	// A matching content sequence alone cannot establish an assistant reply.
	checkChatForkBoundary(t, &meta, 1, reply, 0, false)
	meta.messageTurns = map[int64]int{content: 2}
	checkChatForkBoundary(t, &meta, 1, reply, 0, false)
	meta.messageTurns[content] = 1
	checkChatForkBoundary(t, &meta, 1, reply, end, true)
}

func TestChatForkBoundaryRequiresValidEnd(t *testing.T) {
	for _, tc := range []struct {
		name string
		end  string
	}{
		{"missing end", ""},
		{"timestamp without sequence", `{"type":"turn/end","time":18000,"data":{"turn":1,"reason":{"kind":"stop"}}}`},
		{"end before reply", `{"seq":8,"type":"turn/end","data":{"turn":1,"reason":{"kind":"stop"}}}`},
		{"failed turn", `{"seq":18,"type":"turn/end","data":{"turn":1,"reason":{"kind":"error"}}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var meta sessionMeta
			meta.recordHistoryEvent(json.RawMessage(`{"seq":10,"type":"assistant/message","surfaceOp":"append","data":{"turn":1,"step":1}}`))
			if tc.end != "" {
				meta.recordHistoryEvent(json.RawMessage(tc.end))
			}
			reply := transcriptMessage{ID: "10:0", Role: "assistant", Kind: "text"}
			checkChatForkBoundary(t, &meta, 1, reply, 0, false)
		})
	}
}
