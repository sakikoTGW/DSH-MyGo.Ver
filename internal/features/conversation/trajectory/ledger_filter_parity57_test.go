package trajectory_test

import (
	"testing"

	"dsh-mygo/internal/features/conversation/trajectory"
)

func TestLedgerEventsOfTypeDetachedAndOrderedParity57(t *testing.T) {
	var empty trajectory.Ledger
	if len(empty.EventsOfType("user/message")) != 0 {
		t.Fatal("an empty ledger returned typed events")
	}
	ledger := load(t,
		durable(t, 20, "user/message", message("superseded")),
		durable(t, 5, "turn/start", map[string]any{"turn": 7}),
		durable(t, 15, "request/header", map[string]any{"header": map[string]any{"systemPrompt": "not a prompt"}}),
		durable(t, 6, "step/start", map[string]any{"step": 3}),
		durable(t, 10, "user/message", message("first")),
		durable(t, 30, "assistant/message", message("not human")),
		durable(t, 20, "user/message", message("latest sequence update")),
	)
	events := ledger.EventsOfType("user/message")
	if len(events) != 2 || events[0].Seq != 10 || events[1].Seq != 20 ||
		events[0].Type != "user/message" || events[1].Type != "user/message" ||
		trajectory.MessageText(events[0].Data) != "first" || trajectory.MessageText(events[1].Data) != "latest sequence update" {
		t.Fatalf("typed events did not filter, order and deduplicate the log: %+v", events)
	}
	if events[0].Turn != 0 || events[0].Step != 0 {
		t.Fatalf("typed snapshot inferred trajectory facts: %+v", events[0])
	}
	wantRaw, wantData, wantSurface := string(events[0].Raw), string(events[0].Data), string(events[0].SurfaceOp)
	events[0].Raw[0], events[0].Data[0], events[0].SurfaceOp[0] = '!', '!', '!'
	events[0].Seq, events[0].Type = -1, "changed/type"
	next := ledger.EventsOfType("user/message")
	if len(next) != 2 || next[0].Seq != 10 || next[0].Type != "user/message" ||
		string(next[0].Raw) != wantRaw || string(next[0].Data) != wantData || string(next[0].SurfaceOp) != wantSurface {
		t.Fatalf("a typed snapshot exposed owned ledger bytes: %+v", next)
	}
	if len(ledger.EventsOfType("missing/type")) != 0 {
		t.Fatal("an absent type returned other events")
	}
}
