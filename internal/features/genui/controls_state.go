package genui

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

// Author ids stay at their own State keys so filters and conditions read the
// same live values. Private metadata and drafts never enter Action.Form.
const controlsPrivate = "\x00genui.controls:"
const controlsRegistryKey = controlsPrivate + "registry"
const controlsLockedKey = controlsPrivate + "locked"
const controlsHiddenKey = controlsPrivate + "hidden"

type controlsMember struct {
	key, kind string
	node      Node
	when      []any
}

type controlsRegistry struct{ members []controlsMember }

// controlsPrepare indexes the whole surface, including unmounted panels. Call
// once before drawing it so submit order never affects default registration.
func controlsPrepare(nodes []Node, opts Options) {
	if opts.State == nil {
		return
	}
	if opts.State.values == nil {
		opts.State.values = map[string]any{}
	}
	if opts.State.open == nil {
		opts.State.open = map[string]bool{}
	}
	r := &controlsRegistry{}
	checkboxDefaults := map[string][]string{}
	var walk func([]Node, []any)
	walk = func(nodes []Node, parents []any) {
		for _, node := range nodes {
			conditions := append([]any(nil), parents...)
			if when := node.Any("when"); when != nil {
				conditions = append(conditions, when)
			}
			id, group := node.String("id"), node.String("group")
			switch node.Type {
			case "input", "textarea", "editor", "select", "date-picker", "slider", "segmented-control", "map", "diagram":
				if id != "" {
					r.members = append(r.members, controlsMember{id, "field", node, conditions})
					if node.String("inputType") != "password" {
						if _, present := opts.State.values[id]; !present {
							if value, ok := controlsDefault(node); ok {
								opts.State.set(id, value)
							}
						}
					}
				}
			case "radio", "choices":
				if group != "" {
					kind := "radio"
					if node.Type == "choices" && controlsMulti(node) {
						kind = "checkbox"
					}
					r.members = append(r.members, controlsMember{group, kind, node, conditions})
					if value, ok := controlsDefault(node); ok {
						if _, present := opts.State.values[group]; !present {
							opts.State.set(group, value)
						}
					}
				}
			case "checkbox":
				if group != "" {
					r.members = append(r.members, controlsMember{group, "checkbox", node, conditions})
					if node.Bool("checked") {
						checkboxDefaults[group] = append(checkboxDefaults[group], CheckboxIdentity(node))
					}
				}
			}
			switch node.Type {
			case "tabs":
				for _, tab := range node.Objects("tabs") {
					walk(controlsChildren(tab), conditions)
				}
			case "accordion":
				for _, item := range controlsRecords(node) {
					walk(controlsChildren(item), conditions)
				}
			case "choices": // option records are not UI nodes
			case "list":
				walk(controlsRecords(node), conditions)
			default:
				walk(node.Items, conditions)
				if details, ok := node.Any("details").([]any); ok {
					for _, detail := range details {
						walk(controlsNodes(detail), conditions)
					}
				}
			}
		}
	}
	walk(nodes, nil)
	for group, values := range checkboxDefaults {
		if _, present := opts.State.values[group]; !present {
			opts.State.set(group, slices.Clone(values))
		}
	}
	opts.State.set(controlsRegistryKey, r)
	controlsResolveHidden(r, opts.State)
}

func controlsResolveHidden(registry *controlsRegistry, state *State) {
	hidden := map[string]bool{}
	conservative := map[string]bool{}
	seen := map[string]bool{}
	for pass := 0; pass <= len(registry.members)+1; pass++ {
		keys := make([]string, 0, len(hidden))
		for key := range hidden {
			keys = append(keys, key)
		}
		slices.Sort(keys)
		signature := strings.Join(keys, "\x00")
		if seen[signature] {
			state.set(controlsHiddenKey, conservative)
			return
		}
		seen[signature] = true
		state.set(controlsHiddenKey, hidden)
		next := map[string]bool{}
		for _, member := range registry.members {
			for _, when := range member.when {
				if !conditionMatches(when, state) {
					next[member.key] = true
					break
				}
			}
		}
		same := len(next) == len(hidden)
		for key := range next {
			conservative[key] = true
			if !hidden[key] {
				same = false
			}
		}
		if same {
			state.set(controlsHiddenKey, next)
			return
		}
		hidden = next
	}
	state.set(controlsHiddenKey, conservative)
}

func controlsRecords(node Node) []Node {
	if records := node.Objects("items"); len(records) > 0 {
		return records
	}
	return node.Items
}

func controlsChildren(node Node) []Node {
	if len(node.Items) > 0 {
		return node.Items
	}
	return controlsNodes(node.Any("items"))
}

func controlsNodes(value any) []Node {
	if nodes, ok := value.([]Node); ok {
		return nodes
	}
	if records, ok := value.([]any); ok {
		nodes := make([]Node, 0, len(records))
		for _, record := range records {
			if fields, ok := record.(map[string]any); ok {
				nodes = append(nodes, computedNode(fields))
			}
		}
		return nodes
	}
	data, err := json.Marshal(value)
	if err != nil {
		return nil
	}
	var nodes []Node
	_ = json.Unmarshal(data, &nodes)
	return nodes
}

func controlsDefault(node Node) (any, bool) {
	switch node.Type {
	case "input":
		if node.String("inputType") == "password" {
			return nil, false
		}
		if node.String("inputType") == "color" {
			return controlsHex(node.String("value")), true
		}
		return node.String("value"), true
	case "textarea", "editor":
		return node.String("value"), true
	case "select", "radio":
		options := node.Strings("options")
		if at, ok := node.Number("selected"); ok && at >= 0 && at == math.Trunc(at) && at < float64(len(options)) {
			return options[int(at)], true
		}
	case "segmented-control":
		if value := node.String("value"); slices.Contains(node.Strings("options"), value) {
			return value, true
		}
	case "date-picker":
		value := node.String("value")
		if controlsDateValid(value, node) {
			return value, true
		}
	case "slider":
		lo, hi, step := controlsSliderRange(node)
		value := lo
		if n, ok := node.Number("value"); ok {
			value = n
		}
		return controlsNumericString(controlsStep(value, lo, hi, step)), true
	case "map", "diagram":
		if value := node.String("selected"); value != "" {
			return value, true
		}
	}
	return nil, false
}

func controlsRegistryOf(opts Options) *controlsRegistry {
	if opts.State != nil {
		if r, ok := opts.State.value(controlsRegistryKey, nil).(*controlsRegistry); ok {
			return r
		}
	}
	return &controlsRegistry{}
}

func controlsVisible(member controlsMember, state *State) bool {
	if hidden, ok := state.value(controlsHiddenKey, nil).(map[string]bool); ok && hidden[member.key] {
		return false
	}
	for _, when := range member.when {
		if !conditionMatches(when, state) {
			return false
		}
	}
	return true
}

// Collect only active author-defined members, never native-widget drafts,
// secrets, hidden values or private metadata from other renderers.
func controlsCollected(opts Options) (answers, fields, form map[string]any, visible map[string]controlsMember) {
	answers, fields, form = map[string]any{}, map[string]any{}, map[string]any{}
	visible = map[string]controlsMember{}
	checkboxOptions := map[string][]string{}
	checkboxLimits := map[string]int{}
	for _, member := range controlsRegistryOf(opts).members {
		if !controlsVisible(member, opts.State) {
			continue
		}
		visible[member.key] = member
		if opts.State == nil {
			continue
		}
		value := opts.State.value(member.key, nil)
		if member.kind == "field" {
			text, ok := value.(string)
			if !ok || strings.TrimSpace(text) == "" || member.node.String("inputType") == "password" {
				continue
			}
			if member.node.String("inputType") == "number" && !controlsNumberValid(text) {
				continue
			}
			if member.node.Type == "date-picker" && !controlsDateValid(text, member.node) {
				continue
			}
			if (member.node.Type == "select" || member.node.Type == "segmented-control") && !slices.Contains(member.node.Strings("options"), text) {
				continue
			}
			fields[member.key], form[member.key] = text, text
			continue
		}
		if member.kind == "radio" {
			text, _ := value.(string)
			if text != "" && slices.Contains(controlsOptionLabels(member.node), text) {
				answers[member.key], form[member.key] = text, text
			}
			continue
		}
		checkboxOptions[member.key] = append(checkboxOptions[member.key], controlsOptionLabels(member.node)...)
		if member.node.Type == "choices" {
			if limit, ok := member.node.Number("max"); ok {
				checkboxLimits[member.key] = max(1, int(limit))
			}
		}
	}
	// Grouped checkbox answers retain the user's selection order, matching the
	// action protocol, even when their individual controls appear in another order.
	for key, allowed := range checkboxOptions {
		var current []string
		for _, label := range controlsStrings(opts.State.value(key, nil)) {
			if slices.Contains(allowed, label) && !slices.Contains(current, label) {
				current = append(current, label)
			}
		}
		if limit := checkboxLimits[key]; limit > 0 && len(current) > limit {
			current = current[:limit]
		}
		if len(current) > 0 {
			answers[key], form[key] = slices.Clone(current), slices.Clone(current)
		}
	}
	return
}

func controlsSend(opts Options, node Node, kind string, payload map[string]any) {
	if opts.OnAction == nil || strings.TrimSpace(node.String("action")) == "" || controlsDisabled(node, opts) {
		return
	}
	_, _, form, _ := controlsCollected(opts)
	opts.OnAction(Action{Kind: kind, ID: node.String("action"), Value: payload, Form: form})
}

func controlsDisabled(node Node, opts Options) bool {
	return opts.Disabled || node.Bool("disabled") || opts.State == nil || (node.Any("enableWhen") != nil && !conditionMatches(node.Any("enableWhen"), opts.State))
}

func controlsLocked(node Node, opts Options) bool {
	return node.String("group") != "" && opts.State != nil && opts.State.value(controlsLockedKey, false) == true
}

func controlsKey(root ui.Element, node Node) string {
	if id := node.String("id"); id != "" {
		return id
	}
	return fmt.Sprintf("%s%d", controlsPrivate, root.ID())
}

func controlsLocal[T any](root ui.Element, opts Options, key string, fallback T) *T {
	value := ui.Local(root, "value:"+key, func() T { return fallback })
	if opts.State != nil {
		if v, ok := opts.State.value(key, nil).(T); ok {
			*value = v
		}
	}
	return value
}

func controlsSet(opts Options, key string, value any) {
	if opts.State == nil {
		return
	}
	if opts.State.values == nil {
		opts.State.values = map[string]any{}
	}
	opts.State.set(key, value)
}

func controlsStrings(value any) []string {
	switch v := value.(type) {
	case []string:
		return slices.Clone(v)
	case []any:
		out := make([]string, 0, len(v))
		for _, entry := range v {
			if s, ok := entry.(string); ok {
				out = append(out, s)
			}
		}
		return out
	case string:
		if v != "" {
			return []string{v}
		}
	}
	return nil
}

func controlsOptionLabels(node Node) []string {
	if node.Type == "checkbox" {
		return []string{CheckboxIdentity(node)}
	}
	if node.Type == "choices" {
		items := controlsRecords(node)
		labels := make([]string, 0, len(items))
		for _, item := range items {
			if !item.Bool("disabled") {
				labels = append(labels, item.String("label"))
			}
		}
		return labels
	}
	return node.Strings("options")
}

func controlsMulti(node Node) bool {
	return node.String("mode") == "multi" && !(node.String("group") != "" && node.Any("answer") != nil)
}

var controlsNumberPattern = regexp.MustCompile(`^[+-]?(?:\d+(?:\.\d*)?|\.\d+)(?:[eE][+-]?\d+)?$`)
var controlsHexPattern = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

func controlsNumberValid(text string) bool {
	text = strings.TrimSpace(text)
	if !controlsNumberPattern.MatchString(text) {
		return false
	}
	value, err := strconv.ParseFloat(text, 64)
	return err == nil && !math.IsNaN(value) && !math.IsInf(value, 0)
}

func controlsHex(value string) string {
	if !controlsHexPattern.MatchString(value) {
		return "#000000"
	}
	return strings.ToLower(value)
}

func controlsNumericString(value float64) string { return strconv.FormatFloat(value, 'f', -1, 64) }

func controlsSliderRange(node Node) (lo, hi, step float64) {
	lo, hi, step = 0, 100, 1
	if value, ok := node.Number("min"); ok && !math.IsNaN(value) && !math.IsInf(value, 0) {
		lo = value
	}
	if value, ok := node.Number("max"); ok && !math.IsNaN(value) && !math.IsInf(value, 0) {
		hi = max(lo, value)
	}
	if value, ok := node.Number("step"); ok && value > 0 && !math.IsNaN(value) && !math.IsInf(value, 0) {
		step = value
	}
	return
}

func controlsStep(value, lo, hi, step float64) float64 {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		value = lo
	}
	value = min(hi, max(lo, value))
	if step > 0 {
		value = min(hi, max(lo, lo+math.Round((value-lo)/step)*step))
		if step >= 1e-12 {
			value = math.Round(value*1e12) / 1e12
		}
	}
	return value
}

func controlsISO(value string) (time.Time, bool) {
	date, err := time.Parse("2006-01-02", value)
	return date, err == nil && date.Format("2006-01-02") == value && date.Year() >= 1
}

func controlsDateValid(value string, node Node) bool {
	parts := strings.Split(value, "/")
	if (node.String("mode") == "range" && len(parts) != 2) || (node.String("mode") != "range" && len(parts) != 1) {
		return false
	}
	for _, part := range parts {
		if _, valid := controlsISO(part); !valid {
			return false
		}
		if _, valid := controlsISO(node.String("min")); valid && part < node.String("min") {
			return false
		}
		if _, valid := controlsISO(node.String("max")); valid && part > node.String("max") {
			return false
		}
	}
	return len(parts) == 1 || parts[0] <= parts[1]
}
