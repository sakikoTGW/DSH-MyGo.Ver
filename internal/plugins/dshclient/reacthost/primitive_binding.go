package reacthost

import (
	"dsh-mygo/internal/plugins/shared/primitives"
	"encoding/json"
	"github.com/egoist/mygo/ui"
)

// primitiveBinding adapts one React host node to a native ui-primitives renderer.
type primitiveBinding struct {
	host    *Host
	ctx     *ui.Context
	node    *Node
	current ui.Element
	// focusTarget is the control inside the rendered element that takes the
	// focus, when the primitive has one, as a field's input.
	focusTarget ui.Element
}

func (b *primitiveBinding) Name() string { return b.node.Type }
func (b *primitiveBinding) Attr(name string) (any, bool) {
	value, ok := b.node.Props[name]
	return value, ok
}
func (b *primitiveBinding) String(name string, fallback string) string {
	if value, ok := b.node.Props[name].(string); ok {
		return value
	}
	if name == "label" {
		if value, ok := b.node.Props["aria-label"].(string); ok {
			return value
		}
	}
	return fallback
}
func (b *primitiveBinding) Bool(name string, fallback bool) bool {
	if value, ok := b.node.Props[name].(bool); ok {
		return value
	}
	return fallback
}
func (b *primitiveBinding) Float(name string, fallback float64) float64 {
	if value, ok := b.node.Props[name].(float64); ok {
		return value
	}
	if value, ok := b.node.Props[name].(int); ok {
		return float64(value)
	}
	return fallback
}
func (b *primitiveBinding) Strings(name string) []string {
	switch values := b.node.Props[name].(type) {
	case []string:
		return append([]string(nil), values...)
	case []any:
		out := make([]string, 0, len(values))
		for _, value := range values {
			if text, ok := value.(string); ok {
				out = append(out, text)
			}
		}
		return out
	default:
		return nil
	}
}
func (b *primitiveBinding) Bind(event string, element ui.Element) ui.Element {
	b.current = element
	if event == "onChange" && b.node.HasEvent(event) {
		return element.OnChange(func() { b.DispatchChange(event, nil) })
	}
	return element
}
func (b *primitiveBinding) Children() {
	for _, child := range b.node.Children {
		b.host.build(b.ctx, child)
	}
}
func (b *primitiveBinding) Style(element ui.Element) ui.Element {
	b.current = b.host.styled(b.node, element)
	return b.current
}
func (b *primitiveBinding) Hovered() bool { return b.current.Hovered() }
func (b *primitiveBinding) Focused() bool { return b.current.Focused() }
func (b *primitiveBinding) Pressed() bool { return b.current.Pressed() }
func (b *primitiveBinding) State(key string) any {
	if state := b.host.primitiveState[b.node.ID]; state != nil {
		return state[key]
	}
	return nil
}
func (b *primitiveBinding) SetState(key string, value any) {
	state := b.host.primitiveState[b.node.ID]
	if state == nil {
		state = make(map[string]any)
		b.host.primitiveState[b.node.ID] = state
	}
	state[key] = value
}
func (b *primitiveBinding) Disabled() bool { return b.Bool("disabled", false) }

// ControlledProps reports that the component's props stay authoritative: a
// React component may reject a change by not setting state, and the control
// must then draw the value its props still carry instead of the one the user
// asked for.
func (b *primitiveBinding) ControlledProps() bool                  { return true }
func (b *primitiveBinding) Dispatch(event string)                  { b.dispatch(event, nil) }
func (b *primitiveBinding) DispatchChange(event string, value any) { b.dispatch(event, value) }
func (b *primitiveBinding) CommitField(id, value string) {
	b.dispatch("onChange", map[string]any{"id": id, "value": value})
}

// SetFocusTarget records the control inside the rendered element that a ref
// focused on the node reaches: the input of a field, not its frame.
func (b *primitiveBinding) SetFocusTarget(el ui.Element) { b.focusTarget = el }
func (b *primitiveBinding) dispatch(event string, value any) {
	if b.host.Dispatch == nil || !b.node.HasEvent(event) {
		return
	}
	target := map[string]any{}
	if record, ok := value.(map[string]any); ok {
		for key, item := range record {
			target[key] = item
		}
	} else if value != nil {
		if _, isChecked := value.(bool); isChecked {
			target["checked"] = value
		} else {
			target["value"] = value
		}
	}
	payload, err := json.Marshal(map[string]any{"target": target, "currentTarget": target})
	if err != nil {
		return
	}
	b.host.Dispatch(b.node.EventKey(), event, string(payload))
}

var _ primitives.Binding = (*primitiveBinding)(nil)
var _ primitives.EventDispatcher = (*primitiveBinding)(nil)
var _ primitives.FieldCommitter = (*primitiveBinding)(nil)
var _ primitives.ChangeValueDispatcher = (*primitiveBinding)(nil)
var _ primitives.ControlledPropsBinding = (*primitiveBinding)(nil)
var _ primitives.FocusTargetSetter = (*primitiveBinding)(nil)
