package app

import (
	"encoding/json"
	"testing"
)

func TestTrajectoryRecordTimingAndUsageDoNotBorrowTurnAggregates(t *testing.T) {
	tool := trajectoryEvent{
		message: transcriptMessage{Role: "tool", Kind: "tool", Tool: &toolRecord{CallID: "c1"}},
		raw: []json.RawMessage{
			json.RawMessage(`{"time":1000,"type":"tool/call"}`),
			json.RawMessage(`{"time":3700,"type":"tool/result"}`),
		},
	}
	toolElapsed, ok := trajectoryRecordElapsed(tool)
	if !ok || toolElapsed != 2700 {
		t.Fatalf("tool elapsed=%d, known=%v; want call→result 2700ms", toolElapsed, ok)
	}
	assistant := trajectoryEvent{
		message: transcriptMessage{Role: "assistant", Kind: "text"},
		request: &trajectoryRequestRecord{started: 1000, completed: 6000, usage: json.RawMessage(`{"inputTokens":12,"outputTokens":8,"totalTokens":20}`)},
	}
	assistantElapsed, ok := trajectoryRecordElapsed(assistant)
	if !ok || assistantElapsed != 5000 {
		t.Fatalf("assistant elapsed=%d, known=%v; want request duration 5000ms", assistantElapsed, ok)
	}
	if got, ok := trajectoryRequestTokenTotal(assistant.request.usage); !ok || got != 20 {
		t.Fatalf("assistant request token total=%d, known=%v; want its own usage 20", got, ok)
	}
	unmetered := trajectoryEvent{message: transcriptMessage{Role: "assistant", Kind: "text"}}
	if usage := trajectoryRecordUsage(unmetered); usage.available {
		t.Fatalf("assistant without request usage borrowed some aggregate: %+v", usage)
	}
	if _, ok := trajectoryRecordElapsed(trajectoryEvent{message: transcriptMessage{Role: "user", Kind: "text"}}); ok {
		t.Fatal("user row gained an elapsed time without real start/end data")
	}
}
