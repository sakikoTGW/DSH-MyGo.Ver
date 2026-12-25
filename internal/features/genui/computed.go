package genui

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// ComputedDefinition declares a safe arithmetic value, following dsh-genui.
type ComputedDefinition struct {
	ID     string          `json:"id"`
	Expr   string          `json:"expr"`
	Format *ComputedFormat `json:"format,omitempty"`
}

// ComputedFormat is the supported Intl.NumberFormat option subset.
type ComputedFormat struct {
	Locale                string `json:"locale,omitempty"`
	Style                 string `json:"style,omitempty"`
	Currency              string `json:"currency,omitempty"`
	MinimumFractionDigits *int   `json:"minimumFractionDigits,omitempty"`
	MaximumFractionDigits *int   `json:"maximumFractionDigits,omitempty"`
}

// DataComputedCell retains the raw numeric value and independent display text.
// Consumers sort and total Value, and render or export Formatted.
type DataComputedCell struct {
	Value     float64 `json:"value"`
	Formatted string  `json:"formatted"`
}

// ComputedEvaluation exposes successes and individual formula diagnostics.
type ComputedEvaluation struct {
	Values    map[string]float64 `json:"values"`
	Formatted map[string]string  `json:"formatted"`
	Errors    map[string]string  `json:"errors"`
}

// ComputedGraph is the dependency order and static formula diagnostics.
type ComputedGraph struct {
	Order  []ComputedDefinition `json:"order"`
	Errors map[string]string    `json:"errors"`
}

const computedCheckboxKey = "\x00genui.computed:checkbox-value"
const computedStateKey = "\x00genui.computed:cache"
const computedRuntimeError = "\x00runtime"

// CheckboxIdentity preserves a checkbox's original label across recomputation.
func CheckboxIdentity(node Node) string {
	if value, ok := node.Fields[computedCheckboxKey].(string); ok {
		return value
	}
	return node.String("label")
}

func computedEmptyEvaluation() ComputedEvaluation {
	return ComputedEvaluation{Values: map[string]float64{}, Formatted: map[string]string{}, Errors: map[string]string{}}
}

// BuildComputedGraph runs the official declaration, duplicate-ID, safe-symbol,
// cycle and transitive-dependency checks. External references are only useful
// for a panel delta; the merged panel must be checked again with false.
func BuildComputedGraph(definitions []ComputedDefinition, inputIDs, duplicateInputIDs []string, allowExternalReferences bool) ComputedGraph {
	result := ComputedGraph{Errors: map[string]string{}}
	if definitions == nil {
		definitions = []ComputedDefinition{}
	}
	if inputIDs == nil {
		inputIDs = []string{}
	}
	if duplicateInputIDs == nil {
		duplicateInputIDs = []string{}
	}
	defs, _ := json.Marshal(definitions)
	inputs, _ := json.Marshal(inputIDs)
	duplicates, _ := json.Marshal(duplicateInputIDs)
	raw, err := computedJSONCall("graph", string(defs), string(inputs), string(duplicates), allowExternalReferences)
	if err == nil {
		err = json.Unmarshal([]byte(raw), &result)
	}
	if err != nil {
		result.Errors[computedRuntimeError] = err.Error()
	}
	return result
}

// EvaluateComputed uses only official input/select/slider/textarea IDs; secrets
// and unrelated State entries cannot become expression symbols. Defaults apply
// until a field is present, including the explicit empty string after clearing.
func EvaluateComputed(spec Spec, fields map[string]string) ComputedEvaluation {
	result := computedEmptyEvaluation()
	raw, err := json.Marshal(spec)
	if fields == nil {
		fields = map[string]string{}
	}
	values, fieldsErr := json.Marshal(fields)
	if err == nil {
		err = fieldsErr
	}
	if err != nil {
		result.Errors[computedRuntimeError] = err.Error()
		return result
	}
	computedEngine.Lock()
	defer computedEngine.Unlock()
	if err = computedInitLocked(); err == nil {
		err = computedPrepareLocalesLocked(spec)
	}
	var evaluated string
	if err == nil {
		evaluated, err = computedCallLocked("evaluate", string(raw), string(values))
	}
	if err == nil {
		err = json.Unmarshal([]byte(evaluated), &result)
	}
	if err != nil {
		result.Errors[computedRuntimeError] = err.Error()
	}
	return result
}

// ValidateComputedSpec performs static official graph, format, input-ID and
// scope-aware reference validation, independently from a user's current drafts.
func ValidateComputedSpec(spec Spec, allowExternalReferences bool) error {
	raw, err := json.Marshal(spec)
	if err != nil {
		return err
	}
	if !computedNeeded(spec, raw) {
		return nil
	}
	result, err := computedJSONCall("validate", string(raw), allowExternalReferences)
	if err != nil {
		return err
	}
	var diagnostics []string
	if err = json.Unmarshal([]byte(result), &diagnostics); err != nil {
		return err
	}
	if len(diagnostics) > 0 {
		return errors.New(strings.Join(diagnostics, "; "))
	}
	return nil
}

// ResolveComputedSpec resolves a fresh immutable render copy from current fields.
// Retain spec, rather than this resolved copy, for the next input change.
func ResolveComputedSpec(spec Spec, fields map[string]string) Spec {
	return ResolveComputedEvaluation(spec, EvaluateComputed(spec, fields))
}

// ResolveComputedEvaluation is the two-stage variant for callers that also show
// computation diagnostics. Symbol-authenticated table cells retain their Go type.
func ResolveComputedEvaluation(spec Spec, result ComputedEvaluation) Spec {
	resolved, err := computedResolve(spec, result)
	if err != nil {
		return spec
	}
	return resolved
}

func computedResolve(spec Spec, result ComputedEvaluation) (Spec, error) {
	raw, err := json.Marshal(spec)
	if err != nil {
		return spec, err
	}
	evaluation, err := json.Marshal(result)
	if err != nil {
		return spec, err
	}
	output, err := computedJSONCall("resolve", string(raw), string(evaluation))
	if err != nil {
		return spec, err
	}
	var transport struct {
		Spec struct {
			Title string
			Items []any
		}
		Cells []string
	}
	if err = json.Unmarshal([]byte(output), &transport); err != nil {
		return spec, err
	}
	cells := make(map[string]bool, len(transport.Cells))
	for _, path := range transport.Cells {
		cells[path] = true
	}
	out := spec
	out.Title = transport.Spec.Title
	out.Items = make([]Node, len(transport.Spec.Items))
	for i, value := range transport.Spec.Items {
		value = computedRestoreCells(value, "/items/"+strconv.Itoa(i), cells)
		fields, ok := value.(map[string]any)
		if !ok {
			return spec, fmt.Errorf("computed item %d is not a component", i)
		}
		out.Items[i] = computedNode(fields)
	}
	return out, nil
}

func computedRestoreCells(value any, path string, cells map[string]bool) any {
	switch v := value.(type) {
	case []any:
		for i, child := range v {
			v[i] = computedRestoreCells(child, path+"/"+strconv.Itoa(i), cells)
		}
	case map[string]any:
		if cells[path] {
			number, numeric := v["value"].(float64)
			text, formatted := v["formatted"].(string)
			if numeric && formatted {
				return DataComputedCell{Value: number, Formatted: text}
			}
		}
		for key, child := range v {
			escaped := strings.ReplaceAll(strings.ReplaceAll(key, "~", "~0"), "/", "~1")
			v[key] = computedRestoreCells(child, path+"/"+escaped, cells)
		}
	}
	return value
}

func computedNode(fields map[string]any) Node {
	typeName, _ := fields["type"].(string)
	node := Node{Type: typeName, Fields: fields}
	if componentItems(typeName) {
		if items, ok := fields["items"].([]any); ok {
			for _, child := range items {
				if record, ok := child.(map[string]any); ok {
					node.Items = append(node.Items, computedNode(record))
				}
			}
		}
	}
	node.Raw, _ = json.Marshal(fields)
	return node
}

func computedNeeded(spec Spec, raw []byte) bool {
	return len(spec.Computed) > 0 || strings.Contains(string(raw), "{{") || strings.Contains(string(raw), `"$computed"`)
}

type computedInputKinds struct {
	Inputs     []string            `json:"inputs"`
	Numeric    []string            `json:"numeric"`
	Duplicates []string            `json:"duplicates"`
	Secrets    []string            `json:"secrets"`
	Options    map[string][]string `json:"options"`
}

type computedStateCache struct {
	original string
	fields   string
	kinds    computedInputKinds
	numeric  map[string]string
	resolved Spec
	ready    bool
}

// ResolveComputedState is called before controlsPrepare on every native frame.
// Numeric drafts follow official GenuiBlock: keep the most recent valid number
// while an incomplete draft is being typed, but clearing is an explicit invalid
// value. The draft itself is never overwritten, persisted as a computed value,
// or accepted into submission just because its previous number was usable.
func ResolveComputedState(spec Spec, state *State) Spec {
	raw, err := json.Marshal(spec)
	if err != nil || !computedNeeded(spec, raw) {
		return spec
	}
	if state == nil {
		return ResolveComputedSpec(spec, nil)
	}
	if state.values == nil {
		state.values = map[string]any{}
	}
	cache, _ := state.values[computedStateKey].(*computedStateCache)
	if cache == nil {
		cache = &computedStateCache{numeric: map[string]string{}}
		state.values[computedStateKey] = cache
	}
	if cache.original != string(raw) {
		kinds, e := computedJSONCall("inputs", string(raw))
		if e != nil || json.Unmarshal([]byte(kinds), &cache.kinds) != nil {
			return spec
		}
		cache.original, cache.ready = string(raw), false
		kept := map[string]string{}
		for _, id := range cache.kinds.Numeric {
			if value, ok := cache.numeric[id]; ok {
				kept[id] = value
			}
		}
		cache.numeric = kept
	}
	fields := map[string]string{}
	for _, id := range cache.kinds.Inputs {
		if slices.Contains(cache.kinds.Secrets, id) {
			continue
		}
		if value, ok := state.values[id].(string); ok {
			if options, present := cache.kinds.Options[id]; present && !slices.Contains(options, value) {
				value = ""
			}
			fields[id] = value
		}
	}
	for _, id := range cache.kinds.Numeric {
		if slices.Contains(cache.kinds.Secrets, id) {
			delete(cache.numeric, id)
			continue
		}
		if value, ok := fields[id]; ok && computedDraftValid(value) {
			cache.numeric[id] = value
		}
		if value, ok := cache.numeric[id]; ok {
			fields[id] = value
		}
	}
	values, _ := json.Marshal(fields)
	if cache.ready && cache.fields == string(values) {
		return cache.resolved
	}
	cache.resolved = ResolveComputedSpec(spec, fields)
	cache.fields, cache.ready = string(values), true
	return cache.resolved
}

var computedDecimalPattern = regexp.MustCompile(`^[+-]?(?:\d+(?:\.\d*)?|\.\d+)(?:[eE][+-]?\d+)?$`)

func computedDraftValid(value string) bool {
	value = strings.TrimFunc(value, func(r rune) bool { return unicode.IsSpace(r) && r != '\u0085' || r == '\ufeff' })
	if value == "" {
		return true
	}
	if !computedDecimalPattern.MatchString(value) {
		return false
	}
	number, err := strconv.ParseFloat(value, 64)
	return err == nil && !math.IsInf(number, 0) && !math.IsNaN(number)
}
