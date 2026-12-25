package genui

import "testing"

func TestConditionsMatchOfficialFieldSemantics(t *testing.T) {
	state := NewState()
	state.set("amount", " 12.5 ")
	state.set("choices", []string{" A ", "B"})
	state.set("empty", " \t")
	state.set("flag", "false")
	cases := []struct {
		field, op string
		value     any
		want      bool
	}{
		{"amount", "gt", 12, true}, {"amount", "lt", 13, true}, {"amount", "eq", "12.5", true}, {"amount", "eq", "012.5", false},
		{"choices", "eq", "A", true}, {"choices", "neq", "A", false}, {"choices", "in", []any{"Q", "B"}, true},
		{"missing", "neq", "anything", false}, {"missing", "not-in", []any{"Q"}, false}, {"missing", "checked", false, true},
		{"empty", "empty", nil, true}, {"empty", "not-empty", nil, false}, {"flag", "checked", true, false},
	}
	for _, test := range cases {
		t.Run(test.field+"-"+test.op, func(t *testing.T) {
			when := map[string]any{"field": test.field, "op": test.op, "value": test.value}
			if got := conditionMatches(when, state); got != test.want {
				t.Fatalf("condition %v = %v; want %v", when, got, test.want)
			}
		})
	}
	state.set(controlsHiddenKey, map[string]bool{"amount": true})
	if conditionMatches(map[string]any{"field": "amount", "op": "gt", "value": 0}, state) {
		t.Fatal("hidden source must not make another field visible")
	}
	if conditionMatches(map[string]any{"field": "amount", "op": "neq", "value": "other"}, state) {
		t.Fatal("hidden source is absent, not an unequal visible value")
	}
}
