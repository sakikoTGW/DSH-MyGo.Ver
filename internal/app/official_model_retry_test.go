package app

import (
	"encoding/json"
	"testing"
	"time"
)

// TestModelRetryOneRowPerChain proves repeated llm/retry events update one row
// instead of adding a card per attempt.
func TestModelRetryOneRowPerChain(t *testing.T) {
	var tr transcript
	apply := func(raw string) {
		if !tr.applyDurable(json.RawMessage(raw)) {
			t.Fatalf("event not applied: %s", raw)
		}
	}
	apply(`{"seq":20,"type":"llm/retry","data":{"retryId":"r1","turn":1,"step":1,"retry":1,"maxRetries":3,"delayMs":2000,"failure":{"code":"AUTH","message":"boom"}}}`)
	apply(`{"seq":21,"type":"llm/retry","data":{"retryId":"r1","turn":1,"step":1,"retry":2,"maxRetries":3,"delayMs":4000,"failure":{"code":"AUTH","message":"again"}}}`)

	if len(tr.rows) != 1 {
		t.Fatalf("rows = %+v, want one retry row", tr.rows)
	}
	record := tr.rows[0].Retry
	if record == nil || record.ID != "r1" || len(record.Attempts) != 2 || record.Current != 1 {
		t.Fatalf("record = %+v", record)
	}
	if record.Attempts[1].DelayMs != 4000 || record.Attempts[1].State != "scheduled" {
		t.Errorf("current attempt = %+v", record.Attempts[1])
	}
}

// TestModelRetryStartedAndCancelled covers the two ways a scheduled attempt
// settles: the request began, or the turn closed first.
func TestModelRetryStartedAndCancelled(t *testing.T) {
	var tr transcript
	tr.applyDurable(json.RawMessage(`{"seq":20,"type":"llm/retry","data":{"retryId":"r1","turn":1,"step":1,"retry":1,"maxRetries":2,"delayMs":1000,"failure":{"code":"X","message":"m"}}}`))
	tr.applyDurable(json.RawMessage(`{"seq":21,"type":"llm/retry-started","data":{"retryId":"r1","turn":1,"step":1,"retry":1}}`))
	if got := tr.rows[0].Retry.Attempts[0].State; got != "started" {
		t.Fatalf("state = %q, want started", got)
	}

	var tr2 transcript
	tr2.applyDurable(json.RawMessage(`{"seq":30,"type":"llm/retry","data":{"retryId":"r2","turn":2,"step":1,"retry":1,"maxRetries":2,"delayMs":1000,"failure":{"code":"X","message":"m"}}}`))
	tr2.applyDurable(json.RawMessage(`{"seq":31,"type":"turn/end","data":{"turn":2}}`))
	if got := tr2.rows[0].Retry.Attempts[0].State; got != "cancelled" {
		t.Fatalf("state = %q, want cancelled", got)
	}
}

// TestRetryCountdown counts down from the first local render and stops for an
// attempt that already started.
func TestRetryCountdown(t *testing.T) {
	start := time.Now()
	if got := retryCountdown(start, retryAttempt{State: "scheduled", DelayMs: 2000}); got < 1 || got > 2 {
		t.Errorf("countdown = %d, want 1..2", got)
	}
	if got := retryCountdown(start, retryAttempt{State: "started", DelayMs: 2000}); got != 0 {
		t.Errorf("started countdown = %d, want 0", got)
	}
	if got := retryCountdown(start, retryAttempt{State: "scheduled", DelayMs: 0}); got != 0 {
		t.Errorf("no-delay countdown = %d, want 0", got)
	}
}
