package genui

import (
	"encoding/json"
	"strings"
)

// PanelInteractionState persists user-authored control values independently of
// the folded document. Renderer registries, passwords and hidden/removed form
// members are excluded; they must not become valid input after reopening.
type PanelInteractionState struct {
	Values map[string]json.RawMessage `json:"values,omitempty"`
	Open   map[string]bool            `json:"open,omitempty"`
}

func CapturePanelInteractionState(spec Spec, state *State) PanelInteractionState {
	out := PanelInteractionState{Values: map[string]json.RawMessage{}, Open: map[string]bool{}}
	if state == nil {
		return out
	}
	controlsPrepare(spec.Items, Options{State: state})
	allowed := map[string]bool{}
	for _, member := range controlsRegistryOf(Options{State: state}).members {
		if member.node.String("inputType") != "password" && controlsVisible(member, state) {
			allowed[member.key] = true
		}
	}
	var visit func([]Node)
	visit = func(nodes []Node) {
		for _, node := range nodes {
			if id := node.String("id"); id != "" && node.String("inputType") != "password" {
				// Id-scoped tabs/switches/quiz state is not submission membership.
				allowed[id+":tab"], allowed[id+":accordion"] = true, true
				if node.Type == "switch" || node.Type == "quiz" {
					allowed[id] = true
				}
			}
			visit(node.Items)
			if node.Type == "tabs" {
				for _, tab := range node.Objects("tabs") {
					visit(controlsChildren(tab))
				}
			} else if node.Type == "accordion" {
				for _, section := range controlsRecords(node) {
					visit(controlsChildren(section))
				}
			}
		}
	}
	visit(spec.Items)
	for key, value := range state.values {
		if !allowed[key] || strings.HasPrefix(key, "\x00") {
			continue
		}
		if data, err := json.Marshal(value); err == nil {
			out.Values[key] = data
		}
	}
	for key, open := range state.open {
		if allowed[key] {
			out.Open[key] = open
		}
	}
	return out
}

func RestorePanelInteractionState(saved PanelInteractionState) *State {
	state := NewState()
	for key, data := range saved.Values {
		if strings.HasPrefix(key, "\x00") {
			continue
		}
		var value any
		if json.Unmarshal(data, &value) == nil {
			if strings.HasSuffix(key, ":tab") || strings.HasSuffix(key, ":accordion") {
				var index int
				if json.Unmarshal(data, &index) == nil {
					value = index
				}
			}
			state.set(key, value)
		}
	}
	for key, open := range saved.Open {
		if !strings.HasPrefix(key, "\x00") {
			state.open[key] = open
		}
	}
	return state
}
