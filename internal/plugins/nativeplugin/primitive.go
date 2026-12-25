package nativeplugin

import (
	"reflect"
	"sync"

	"github.com/egoist/mygo/ui"
)

// primitives.go is the seam between the runtime and the native implementations
// of the official ui-primitives components (Button, Menu, Switch, ...).
//
// The dependency points one way: internal/plugins/shared/primitives imports this
// package and registers its implementations from init, or from the host's
// startup. The runtime never imports the primitives package, so the runtime can
// be loaded, tested and run without it.
//
// An IR tag or component reference that names a primitive is handed to it.
// Anything else must be one of the compiler's HTML tags.

// PrimitiveFunc builds one primitive's controls for one IR node. It builds its
// element in the current build scope and returns it so the runtime can apply the
// node's style.
type PrimitiveFunc func(binding *PrimitiveBinding) ui.Element

var (
	primitiveMu       sync.RWMutex
	primitiveRegistry = make(map[string]PrimitiveFunc)
)

// RegisterPrimitive installs one primitive under the name IR documents use, and
// returns the idempotent cleanup of this registration.
func RegisterPrimitive(name string, render PrimitiveFunc) func() {
	if name == "" || render == nil {
		return func() {}
	}
	primitiveMu.Lock()
	primitiveRegistry[name] = render
	primitiveMu.Unlock()
	return func() {
		primitiveMu.Lock()
		if current, ok := primitiveRegistry[name]; ok && sameFunc(current, render) {
			delete(primitiveRegistry, name)
		}
		primitiveMu.Unlock()
	}
}

// sameFunc compares two PrimitiveFunc values by their code pointer.
func sameFunc(left, right PrimitiveFunc) bool {
	return reflect.ValueOf(left).Pointer() == reflect.ValueOf(right).Pointer()
}

// RegisteredPrimitives lists the primitive names the host installed.
func RegisteredPrimitives() []string {
	primitiveMu.RLock()
	names := make([]string, 0, len(primitiveRegistry))
	for name := range primitiveRegistry {
		names = append(names, name)
	}
	primitiveMu.RUnlock()
	return sortedStrings(names)
}

func primitiveRegistered(name string) bool {
	primitiveMu.RLock()
	_, ok := primitiveRegistry[name]
	primitiveMu.RUnlock()
	// A passthrough wrapper is accepted by validation so one uncovered official
	// wrapper does not reject the whole document; it still renders as partial.
	return ok || builtinPrimitive(name) || passthroughIsKnown(name)
}

func primitiveRender(name string) PrimitiveFunc {
	primitiveMu.RLock()
	render := primitiveRegistry[name]
	primitiveMu.RUnlock()
	return render
}

// PrimitiveBinding is the per-node view a primitive renders from: static props,
// resolved events, IR children, style, and per-instance scratch state.
type PrimitiveBinding struct {
	frame *renderFrame
	// scope is the logic scope frozen when the primitive was built. A primitive
	// event can run after the frame moved on to the parent component; dispatch
	// must still use the child's instance and props.
	scope  callScope
	node   *Node
	id     string
	name   string
	key    string
	props  map[string]any
	style  *Style
	states visualState
	// structural names the props whose values came from the IR and may carry
	// the recursive {expr}/{node} grammar (see node_props.go). Attr resolves a
	// name once, replaces it with the resolved value and drops it from the set,
	// so one frame materialises each marker exactly once.
	structural map[string]bool
	// element is the control the primitive built, once it calls Bind or Style.
	element ui.Element
}

// Name is the primitive name from the document.
func (p *PrimitiveBinding) Name() string { return p.name }

// Node is the IR node being rendered.
func (p *PrimitiveBinding) Node() *Node { return p.node }

// Context is the frame's ui context.
func (p *PrimitiveBinding) Context() *ui.Context { return p.frame.c }

// Key is the stable frame key of this node.
func (p *PrimitiveBinding) Key() string { return p.key }

// Attr reads one static prop (dynamic props are already evaluated).
//
// A prop the compiler emitted as a JSX value ({"node": "rN"}) is materialized
// here, the first time the primitive asks for it: the referenced node is built
// into a native element and handed back as the prop value, and the node is
// built only if some primitive reads it. A node the primitive never reads is
// reported as an ignored prop, not as a failure.
//
// A component prop may carry the same markers inside an object or an array at
// any depth; reading the prop resolves them recursively and hands back a new
// structure (the document itself is never written). The resolved value replaces
// the raw one on this binding, so a second read in the same frame returns it
// without building anything again.
func (p *PrimitiveBinding) Attr(name string) (any, bool) {
	value, ok := p.props[name]
	if !ok {
		return nil, false
	}
	if p.structural[name] {
		resolved, err := p.frame.resolveComponentProp(p.id, name, value)
		if err != nil {
			p.frame.fail(err)
			return nil, true
		}
		p.props[name] = resolved
		delete(p.structural, name)
		return resolved, true
	}
	reference, isNode := value.(nodeProp)
	if !isNode {
		return value, true
	}
	element, err := p.frame.materializeNodeProp(name, reference.Node)
	if err != nil {
		p.frame.fail(err)
		return nil, true
	}
	p.props[name] = element
	return element, true
}

// String reads a string prop with a default.
func (p *PrimitiveBinding) String(name, fallback string) string {
	if value, ok := p.props[name].(string); ok {
		return value
	}
	return fallback
}

// Bool reads a boolean prop with a default.
func (p *PrimitiveBinding) Bool(name string, fallback bool) bool {
	if value, ok := p.props[name].(bool); ok {
		return value
	}
	return fallback
}

// Float reads a number prop with a default.
func (p *PrimitiveBinding) Float(name string, fallback float64) float64 {
	switch typed := p.props[name].(type) {
	case float64:
		return typed
	case int64:
		return float64(typed)
	case int:
		return float64(typed)
	}
	return fallback
}

// Strings reads an array-of-strings prop.
func (p *PrimitiveBinding) Strings(name string) []string {
	values, ok := p.props[name].([]any)
	if !ok {
		if strings, ok := p.props[name].([]string); ok {
			return append([]string(nil), strings...)
		}
		return nil
	}
	result := make([]string, 0, len(values))
	for _, value := range values {
		if text, ok := value.(string); ok {
			result = append(result, text)
		}
	}
	return result
}

// Event returns the dispatcher of one declared event, or nil when the node does
// not bind it. A primitive calls it from the control's own callback.
func (p *PrimitiveBinding) Event(name string) func(Event) {
	if _, ok := p.node.Events[name]; !ok {
		return nil
	}
	return func(event Event) {
		event.Type = name
		event.Node = p.nodeID()
		p.frame.rt.dispatchScoped(p.scope, p.key, p.node, event)
	}
}

// Bind attaches one declared event to a control through the ui input callback.
// A click is not wired here: the runtime dispatches onClick from the control's
// own Clicked report in the frame it happens, exactly once. Bind covers the
// events a primitive must report from its own state machine, such as onChange.
func (p *PrimitiveBinding) Bind(name string, el ui.Element) ui.Element {
	p.element = el
	if _, ok := p.node.Events[name]; !ok {
		return el
	}
	switch name {
	case EventChange:
		return el.OnChange(func() {
			p.dispatch(name, Event{})
		})
	}
	return el
}

// dispatch sends one event to the logic module.
func (p *PrimitiveBinding) dispatch(name string, event Event) {
	event.Type = name
	event.Node = p.nodeID()
	p.frame.rt.dispatchScoped(p.scope, p.key, p.node, event)
}

// Dispatch reports one of the node's named events, for a control a primitive
// drew inside its own element (the runtime already dispatches the click of the
// element the primitive returns). It satisfies primitives.EventDispatcher.
func (p *PrimitiveBinding) Dispatch(event string) {
	p.dispatch(event, Event{})
}

// DispatchChange reports the control's typed value to the plugin's onChange
// handler. It satisfies primitives.ChangeValueDispatcher.
func (p *PrimitiveBinding) DispatchChange(event string, value any) {
	p.dispatch(event, Event{Value: value})
}

// CommitField hands the text a field staged to the plugin's logic as the change
// event's value, the way `<input onChange>` reports an edit. It satisfies
// primitives.FieldCommitter.
func (p *PrimitiveBinding) CommitField(id, value string) {
	p.dispatch(EventChange, Event{Type: EventChange, Field: id, Value: value})
}

// Children renders the IR children of this node in the current build scope.
func (p *PrimitiveBinding) Children() {
	for _, child := range p.node.Children {
		p.frame.node(child)
	}
}

// Style applies the node's resolved style to a control.
func (p *PrimitiveBinding) Style(el ui.Element) ui.Element {
	p.element = el
	styled, err := applyStyle(p.frame.c, el, p.style)
	if err != nil {
		p.frame.fail(err)
		return el
	}
	return styled
}

// Hovered reports whether the control the primitive built is under the pointer.
// Call Bind or Style first, or query the ui element directly.
func (p *PrimitiveBinding) Hovered() bool { return p.element.Hovered() }

// Focused reports whether the control the primitive built has keyboard focus.
func (p *PrimitiveBinding) Focused() bool { return p.element.Focused() }

// Pressed reports whether the control the primitive built is being pressed.
func (p *PrimitiveBinding) Pressed() bool { return p.element.Pressed() }

// Disabled reports whether the IR props disable this node.
func (p *PrimitiveBinding) Disabled() bool { return p.Bool("disabled", false) }

// State reads scratch state of this primitive instance.
func (p *PrimitiveBinding) State(key string) any {
	return p.frame.rt.primitiveStateFor(p.key)[key]
}

// SetState writes scratch state and wakes the next frame.
func (p *PrimitiveBinding) SetState(key string, value any) {
	p.frame.rt.primitiveStateFor(p.key)[key] = value
	p.frame.rt.requestFrame()
}

// nodeID is the IR id of the node, needed for event payloads.
func (p *PrimitiveBinding) nodeID() string { return p.id }

// requestFrame asks for the next frame without a ui context, for mutations that
// happen outside a build (a primitive's state change from a callback).
func (r *Runtime) requestFrame() {
	r.mu.Lock()
	r.revision++
	invalidate := r.invalidate
	r.mu.Unlock()
	if invalidate != nil {
		invalidate()
	}
}
