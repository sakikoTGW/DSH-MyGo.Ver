package trajectory_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"dsh-mygo/internal/features/conversation/trajectory"
)

func requestHeader(model, property string) map[string]any {
	return map[string]any{"header": map[string]any{
		"config": map[string]any{"provider": "fixture", "model": model},
		"tools":  []any{map[string]any{"name": "read", "parameters": map[string]any{"type": "object", "properties": map[string]any{property: map[string]any{"type": "string"}}}}},
	}}
}

func requestHistory(t *testing.T) []json.RawMessage {
	t.Helper()
	return []json.RawMessage{
		durable(t, 1, "turn/start", map[string]any{"turn": 1}),
		durable(t, 2, "step/start", map[string]any{"turn": 1, "step": 1}),
		durable(t, 3, "system/message", message("Original instruction")),
		durable(t, 4, "request/header", requestHeader("first-model", "path")),
		durable(t, 5, "user/message", message("question")),
		durable(t, 6, "assistant/message", message("first answer")),
		durable(t, 7, "step/end", map[string]any{"turn": 1, "step": 1}),
		durable(t, 8, "step/start", map[string]any{"turn": 1, "step": 2}),
		durable(t, 9, "system/message", message("Extra instruction")),
		durable(t, 10, "request/header", requestHeader("second-model", "limit")),
		durable(t, 11, "assistant/message", message("second answer")),
		durable(t, 12, "step/end", map[string]any{"turn": 1, "step": 2}),
	}
}

func prompt(t *testing.T, request trajectory.Request) map[string]any {
	t.Helper()
	var value map[string]any
	if err := json.Unmarshal(request.Prompt, &value); err != nil {
		t.Fatal(err)
	}
	return value
}

func TestHistoricalRequestsRebuildAfterPrependWithoutBorrowingLaterHeaders(t *testing.T) {
	records := requestHistory(t)
	ledger := load(t, records[7], records[9], records[10], records[11])
	partial := trajectory.Requests(ledger.Events())
	if len(partial) != 1 || prompt(t, partial[0])["system"] != nil {
		t.Fatalf("partial window invented an unknown system prompt: %+v", partial)
	}
	for _, record := range records {
		ledger.Apply("session", record)
	}
	requests := trajectory.Requests(ledger.Events())
	if len(requests) != 2 || len(ledger.Events()) != len(records) {
		t.Fatalf("prepend duplicated requests or durable envelopes: %+v", requests)
	}
	first, second := requests[0], requests[1]
	if first.Number != 1 || first.Key != "assistant:1:1" || first.Seq != 2 || first.ResultSeq != 6 || first.Started != 1700000002000 || first.Completed != 1700000006000 || first.Status != "complete" {
		t.Fatalf("first request lost its recorded lifecycle: %+v", first)
	}
	if got := prompt(t, first)["system"]; got != "Original instruction" {
		t.Fatalf("first request borrowed future system sections: %v", got)
	}
	if got := prompt(t, second)["system"]; got != "Original instruction\n\nExtra instruction" {
		t.Fatalf("second request lost ordered inherited sections: %v", got)
	}
	if !strings.Contains(string(first.Prompt), "first-model") || strings.Contains(string(first.Prompt), "limit") || !strings.Contains(string(second.Prompt), "second-model") || strings.Contains(string(second.Prompt), `"path"`) {
		t.Fatalf("historical config/schema crossed request boundaries: first=%s second=%s", first.Prompt, second.Prompt)
	}
	if string(second.Previous) != string(first.Prompt) {
		t.Fatalf("previous prompt did not retain the completed request: %s", second.Previous)
	}
	var rawSeqs []int64
	for _, raw := range first.Raw {
		var event trajectory.Event
		if err := json.Unmarshal(raw, &event); err != nil {
			t.Fatal(err)
		}
		rawSeqs = append(rawSeqs, event.Seq)
	}
	if !reflect.DeepEqual(rawSeqs, []int64{2, 3, 4, 6, 7}) {
		t.Fatalf("request raw facts were lost or over-captured: %v", rawSeqs)
	}
}

func TestSurfaceReplacementChainsChangePromptsButRetainOriginalEnvelopes(t *testing.T) {
	replace := func(seq int64) map[string]any { return map[string]any{"op": "replace", "startSeq": seq, "endSeq": seq} }
	ledger := load(t,
		durable(t, 0, "system/message", message("Original")),
		durable(t, 1, "system/message", message("Extra")),
		durable(t, 2, "turn/start", map[string]any{"turn": 1}),
		durable(t, 3, "step/start", map[string]any{"step": 1}),
		durable(t, 4, "assistant/message", message("answer one")),
		durable(t, 5, "step/end", map[string]any{}),
		durable(t, 6, "user/message", message("ordinary replacement"), replace(0)),
		durable(t, 7, "step/start", map[string]any{"step": 2}),
		durable(t, 8, "assistant/message", message("answer two")),
		durable(t, 9, "step/end", map[string]any{}),
		durable(t, 10, "system/message", message("New instruction"), replace(6)),
		durable(t, 11, "step/start", map[string]any{"step": 3}),
		durable(t, 12, "assistant/message", message("answer three")),
		durable(t, 13, "step/end", map[string]any{}),
	)
	requests := trajectory.Requests(ledger.Events())
	if len(requests) != 3 {
		t.Fatalf("replacement split actual requests: %+v", requests)
	}
	for i, want := range []string{"Original\n\nExtra", "Extra", "New instruction\n\nExtra"} {
		if got := prompt(t, requests[i])["system"]; got != want {
			t.Fatalf("request %d replacement position=%v, want %q", i+1, got, want)
		}
	}
	events := ledger.Events()
	if len(events) != 14 || trajectory.MessageText(events[0].Data) != "Original" || trajectory.MessageText(events[6].Data) != "ordinary replacement" {
		t.Fatal("surface replacement erased superseded durable facts")
	}
}

func TestReplacementOutsideLoadedPrefixKeepsSystemUnknownUntilBackfill(t *testing.T) {
	ledger := load(t,
		durable(t, 10, "system/message", message("Loaded section")),
		durable(t, 11, "turn/start", map[string]any{"turn": 1}),
		durable(t, 12, "step/start", map[string]any{"step": 1}),
		durable(t, 13, "step/end", map[string]any{}),
		durable(t, 14, "user/message", message("replacement"), map[string]any{"op": "replace", "startSeq": 2, "endSeq": 2}),
		durable(t, 15, "step/start", map[string]any{"step": 2}),
		durable(t, 16, "step/end", map[string]any{}),
	)
	requests := trajectory.Requests(ledger.Events())
	if len(requests) != 2 || prompt(t, requests[0])["system"] != "Loaded section" || prompt(t, requests[1])["system"] != nil {
		t.Fatalf("out-of-window replacement guessed a complete system prompt: %+v", requests)
	}
	ledger.Apply("session", durable(t, 0, "system/message", message("Baseline")))
	ledger.Apply("session", durable(t, 2, "system/message", message("Removed section")))
	requests = trajectory.Requests(ledger.Events())
	if got := prompt(t, requests[1])["system"]; got != "Baseline\n\nLoaded section" {
		t.Fatalf("backfill failed to resolve replacement uncertainty: %v", got)
	}
}

func TestCompactionOwnsItsRequestWithoutCapturingAdjacentAssistant(t *testing.T) {
	ledger := load(t, requestHistory(t)...)
	for _, raw := range []json.RawMessage{
		durable(t, 13, "step/start", map[string]any{"turn": 2, "step": 1}),
		durable(t, 14, "compaction/start", map[string]any{"turn": nil, "compactionId": "compact-1"}),
		durable(t, 15, "compaction/summary", map[string]any{"turn": nil, "compactionId": "compact-1", "provider": "fixture", "model": "compact-model", "summary": "Compacted context", "usage": map[string]any{"outputTokens": 5}, "rawOutput": "compact output"}),
		durable(t, 16, "compaction/end", map[string]any{"turn": nil, "compactionId": "compact-1"}),
		durable(t, 17, "assistant/message", map[string]any{"turn": 2, "step": 1, "text": "assistant after compaction"}),
		durable(t, 18, "step/end", map[string]any{"turn": 2, "step": 1}),
	} {
		ledger.Apply("session", raw)
	}
	events := ledger.Events()
	requests := trajectory.Requests(events)
	if len(requests) != 4 {
		t.Fatalf("compaction merged or split adjacent requests: %+v", requests)
	}
	assistant, compact := requests[2], requests[3]
	if assistant.Purpose != "assistant" || assistant.ResultSeq != 17 || assistant.Status != "complete" || !strings.Contains(string(assistant.Prompt), "second-model") || !strings.Contains(string(assistant.Previous), "second-model") {
		t.Fatalf("compaction captured the current assistant request: %+v", assistant)
	}
	if compact.Key != "compaction:compact-1" || compact.Turn != -1 || compact.Step != 0 || compact.ResultSeq != 15 || compact.Status != "complete" || len(compact.Previous) != 0 {
		t.Fatalf("compaction lifecycle crossed purpose/turn boundaries: %+v", compact)
	}
	if body := prompt(t, compact); body["system"] != nil || body["summary"] != "Compacted context" || body["rawOutput"] != "compact output" || body["config"].(map[string]any)["model"] != "compact-model" {
		t.Fatalf("compaction prompt lost its recorded summary/config: %s", compact.Prompt)
	}
	if index := trajectory.RequestIndexForEvent(requests, events[14]); index != 3 {
		t.Fatalf("compaction summary selected request index %d", index)
	}
	checkpoint := trajectory.Event{Seq: 19, Type: "user/message", Turn: 2, Step: 1, Data: json.RawMessage(`{"type":"compact-checkpoint","source":{"compactionId":"compact-1"}}`)}
	if index := trajectory.RequestIndexForEvent(requests, checkpoint); index != 3 {
		t.Fatalf("compaction checkpoint selected adjacent assistant request %d", index)
	}
	for _, args := range [][3]int64{{1, 1, 1}, {17, 99, 1}, {17, 2, 99}} {
		if index := trajectory.RequestIndex(requests, args[0], int(args[1]), int(args[2])); index != -1 {
			t.Fatalf("unmatched seq/turn/step selected request %d for %v", index, args)
		}
	}
	if index := trajectory.RequestIndex(requests, 17, 2, 1); index != 2 {
		t.Fatalf("assistant request selected index %d", index)
	}
}

func TestRequestCompletionErrorsAndInterruptedOrphanResults(t *testing.T) {
	for _, tc := range []struct {
		name, status string
		data         map[string]any
	}{
		{"complete", "complete", map[string]any{"error": nil}},
		{"provider error", "error", map[string]any{"error": map[string]any{"message": "failed"}}},
		{"aborted", "error", map[string]any{"reason": "aborted"}},
		{"error reason", "error", map[string]any{"reason": "provider_error"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ledger := load(t, durable(t, 0, "turn/start", map[string]any{"turn": 1}), durable(t, 1, "step/start", map[string]any{"step": 1}), durable(t, 2, "step/end", tc.data))
			requests := trajectory.Requests(ledger.Events())
			if len(requests) != 1 || requests[0].Status != tc.status || requests[0].Completed != 1700000002000 {
				t.Fatalf("completion facts=%+v", requests)
			}
		})
	}
	ledger := load(t,
		durable(t, 20, "assistant/message", map[string]any{"turn": 3, "step": 4, "text": "result without loaded start"}),
		durable(t, 21, "turn/end", map[string]any{"turn": 3}),
		durable(t, 22, "turn/start", map[string]any{"turn": 4}),
		durable(t, 23, "step/start", map[string]any{"step": 1}),
		durable(t, 24, "session/end-seed", map[string]any{}),
	)
	requests := trajectory.Requests(ledger.Events())
	if len(requests) != 2 || requests[0].Seq != 20 || requests[0].ResultSeq != 20 || len(requests[0].Raw) != 1 || requests[0].Status != "complete" || requests[0].Completed != 1700000020000 || requests[1].Status != "interrupted" || requests[1].Completed != 1700000024000 {
		t.Fatalf("interruption or orphan result facts changed: %+v", requests)
	}
}

func TestRequestSnapshotMutationCannotRewriteLaterLedgerReconstruction(t *testing.T) {
	ledger := load(t, requestHistory(t)...)
	want := trajectory.Requests(ledger.Events())
	requests := trajectory.Requests(ledger.Events())
	requests[0].Prompt[0], requests[0].Raw[0][0], requests[1].Previous[0] = '!', '!', '!'
	requests[0].Key = "changed"
	if fresh := trajectory.Requests(ledger.Events()); !reflect.DeepEqual(fresh, want) {
		t.Fatal("a consumer rewrote the feature's durable request facts through a snapshot")
	}
}

func TestAssistantMessageCompletesRequestBeforeStepEndAndPreservesCompletionTime(t *testing.T) {
	ledger := load(t,
		durable(t, 1, "step/start", map[string]any{"turn": 1, "step": 1}),
		durable(t, 2, "assistant/message", map[string]any{"turn": 1, "step": 1, "usage": map[string]any{"inputTokens": 11, "outputTokens": 7, "totalTokens": 18}}),
	)
	requests := trajectory.Requests(ledger.Events())
	if len(requests) != 1 || requests[0].Status != "complete" || requests[0].Completed != 1700000002000 || requests[0].ResultSeq != 2 {
		t.Fatalf("assistant/message did not complete its model request immediately: %+v", requests)
	}
	if string(requests[0].Usage) != `{"inputTokens":11,"outputTokens":7,"totalTokens":18}` {
		t.Fatalf("assistant-message usage was not attached to its request: %s", requests[0].Usage)
	}
	ledger.Apply("session", durable(t, 3, "step/end", map[string]any{"turn": 1, "step": 1, "error": map[string]any{"message": "tool failed later"}}))
	requests = trajectory.Requests(ledger.Events())
	if requests[0].Completed != 1700000002000 || requests[0].Status != "error" {
		t.Fatalf("step/end overwrote the assistant completion boundary or failed to supply final status: %+v", requests[0])
	}
}

func TestLLMRetriesProjectFieldsAndLegacyAssistantRetryRemainsCompatible(t *testing.T) {
	for _, eventType := range []string{"llm/retry", "llm/retry-started", "assistant/retry"} {
		t.Run(eventType, func(t *testing.T) {
			ledger := load(t,
				durable(t, 1, "step/start", map[string]any{"turn": 1, "step": 1}),
				durable(t, 2, eventType, map[string]any{"retry": 2, "maxRetries": 4, "delayMs": 250, "failure": map[string]any{"code": "PROVIDER_BUSY", "message": "provider busy"}}),
				durable(t, 3, "assistant/message", map[string]any{"turn": 1, "step": 1, "text": "ok"}),
			)
			requests := trajectory.Requests(ledger.Events())
			if len(requests) != 1 {
				t.Fatalf("request disappeared after retry event: %+v", requests)
			}
			request := requests[0]
			if request.RetryCount != 2 || request.RetryLimit != 4 || request.RetryDelayMS != 250 || request.LastError != "provider busy" {
				t.Fatalf("%s retry details were not projected: %+v", eventType, request)
			}
		})
	}
}
