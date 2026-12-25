package genui

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// conditionMatches follows the official conditions.ts evaluator against this
// surface's field state. Hidden sources are absent, including chained rules.
func conditionMatches(condition any, state *State) bool {
	if condition == nil || state == nil {
		return true
	}
	m, ok := condition.(map[string]any)
	if !ok {
		return false
	}
	field, _ := m["field"].(string)
	if field == "" {
		return false
	}
	actual := state.value(field, nil)
	if hidden, ok := state.value(controlsHiddenKey, nil).(map[string]bool); ok && hidden[field] {
		actual = nil
	}
	target, hasTarget := m["value"]
	op, _ := m["op"].(string)
	picked := conditionStrings(actual)
	equal := func(value any) bool {
		wanted := strings.TrimSpace(fmt.Sprint(value))
		for _, entry := range picked {
			if strings.TrimSpace(entry) == wanted {
				return true
			}
		}
		return false
	}
	switch op {
	case "empty":
		return !conditionFilled(actual)
	case "not-empty", "filled":
		return conditionFilled(actual)
	case "checked":
		if actual == nil {
			return target == false
		}
		switch value := actual.(type) {
		case string:
			return strings.TrimSpace(value) != "" && value != "false"
		case bool:
			return value
		default:
			return len(picked) > 0
		}
	case "eq", "neq":
		if !hasTarget {
			return false
		}
		hit := equal(target)
		if op == "eq" {
			return hit
		}
		return !hit && actual != nil
	case "in", "not-in":
		targets, ok := target.([]any)
		if !ok {
			return false
		}
		hit := false
		for _, value := range targets {
			if equal(value) {
				hit = true
				break
			}
		}
		if op == "in" {
			return hit
		}
		return !hit && actual != nil
	case "contains":
		return equal(target)
	case "gt", "gte", "lt", "lte":
		if !hasTarget || actual == nil {
			return false
		}
		a, aok := conditionNumber(actual)
		b, bok := conditionNumber(target)
		if !aok || !bok {
			return false
		}
		switch op {
		case "gt":
			return a > b
		case "gte":
			return a >= b
		case "lt":
			return a < b
		default:
			return a <= b
		}
	default:
		return false
	}
}
func conditionStrings(value any) []string {
	switch v := value.(type) {
	case nil:
		return nil
	case string:
		return []string{v}
	case []string:
		return v
	case []any:
		out := make([]string, len(v))
		for i, entry := range v {
			out[i] = fmt.Sprint(entry)
		}
		return out
	default:
		return []string{fmt.Sprint(v)}
	}
}
func conditionNumber(value any) (float64, bool) {
	var number float64
	switch n := value.(type) {
	case float64:
		number = n
	case float32:
		number = float64(n)
	case int:
		number = float64(n)
	case int64:
		number = float64(n)
	case json.Number:
		f, e := n.Float64()
		if e != nil {
			return 0, false
		}
		number = f
	case string:
		n = strings.TrimSpace(n)
		if n == "" {
			return 0, false
		}
		f, e := strconv.ParseFloat(n, 64)
		if e != nil {
			return 0, false
		}
		number = f
	default:
		return 0, false
	}
	return number, !math.IsNaN(number) && !math.IsInf(number, 0)
}
func conditionFilled(value any) bool {
	switch v := value.(type) {
	case nil:
		return false
	case string:
		return strings.TrimSpace(v) != ""
	case []any:
		return len(v) > 0
	case []string:
		return len(v) > 0
	default:
		return true
	}
}
func displayValue(value any) string {
	if value == nil {
		return ""
	}
	if text, ok := value.(string); ok {
		return text
	}
	if n, ok := conditionNumber(value); ok {
		return strconv.FormatFloat(n, 'f', -1, 64)
	}
	return fmt.Sprint(value)
}
