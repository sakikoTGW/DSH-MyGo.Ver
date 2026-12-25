package app

import (
	"testing"

	"dsh-mygo/internal/host/dsh"
)

func TestRuntimeEventAppliesOnlySelectedGoalActivation(t *testing.T) {
	for _, tc := range []struct {
		name     string
		selected bool
		event    dsh.Event
		want     bool
	}{
		{"selected process activation", true, dsh.Event{Type: "goal/activation-changed", SessionID: "s1"}, true},
		{"stale process activation", false, dsh.Event{Type: "goal/activation-changed", SessionID: "s1"}, false},
		{"other runtime durable session event", false, dsh.Event{Type: "assistant/message", SessionID: "s1"}, true},
		{"unscoped event from other runtime", false, dsh.Event{Type: "status"}, false},
		{"selected unscoped event", true, dsh.Event{Type: "status"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := runtimeEventApplies(tc.selected, tc.event); got != tc.want {
				t.Fatalf("runtimeEventApplies(%v, %+v) = %v; want %v", tc.selected, tc.event, got, tc.want)
			}
		})
	}
}
