package reacthost

import (
	"encoding/json"
	"testing"
)

func TestPrimitiveChangePayloadUsesControlAppropriateValueField(t *testing.T) {
	for _, tc := range []struct {
		name, field string
		value       any
		want        any
	}{
		{name: "checked", field: "checked", value: true, want: true},
		{name: "selected text", field: "value", value: "large", want: "large"},
		{name: "selected index", field: "value", value: 2, want: float64(2)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var gotKind, gotJSON string
			host := &Host{Dispatch: func(_ float64, kind, payload string) {
				gotKind, gotJSON = kind, payload
			}}
			node := &Node{Props: map[string]any{
				"__eventKey": float64(7),
				"__events":   []any{"onChange"},
			}}
			binding := &primitiveBinding{host: host, node: node}
			binding.DispatchChange("onChange", tc.value)

			var payload struct {
				Target map[string]any `json:"target"`
			}
			if err := json.Unmarshal([]byte(gotJSON), &payload); err != nil {
				t.Fatalf("decode event payload: %v", err)
			}
			if gotKind != "onChange" {
				t.Fatalf("event kind = %q, want onChange", gotKind)
			}
			if got := payload.Target[tc.field]; got != tc.want {
				t.Fatalf("target.%s = %#v, want %#v; payload=%s", tc.field, got, tc.want, gotJSON)
			}
			wrongField := "checked"
			if tc.field == "checked" {
				wrongField = "value"
			}
			if _, ok := payload.Target[wrongField]; ok {
				t.Fatalf("target unexpectedly has %s: %s", wrongField, gotJSON)
			}
		})
	}
}
