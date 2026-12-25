package nativeplugin

import (
	"github.com/egoist/mygo/ui"
)

// Event is one input event handed to a logic handler as ev.
type Event struct {
	Type  string `json:"type"`
	Node  string `json:"node"`
	Key   string `json:"key"`
	Value any    `json:"value"`
	// Field names the field a staged edit came from, for a primitive that
	// commits one field per change.
	Field         string     `json:"field"`
	X             float32    `json:"x"`
	Y             float32    `json:"y"`
	Index         int        `json:"index"`
	CurrentTarget *RefHandle `json:"-"`
}

// dispatchDepth bounds reentrancy: a handler that dispatches into itself
// through a state change must fail loudly instead of recursing until the stack
// dies.
const dispatchDepth = 8

// dispatch runs one node event handler in the live frame's scope. It is kept as
// the frame-shaped entry point hosts and tests already use; the materializer and
// frozen primitive closures call dispatchScoped.
func (r *Runtime) dispatch(frame *renderFrame, key string, node *Node, event Event) {
	r.dispatchScoped(frame.callScope(), key, node, event)
}

// dispatchScoped runs one node event handler in a frozen call scope. It never
// holds the runtime lock while the logic engine runs, so a handler can call back
// into the runtime's LogicAPI.
func (r *Runtime) dispatchScoped(scope callScope, key string, node *Node, event Event) {
	handler, ok := node.Events[event.Type]
	if !ok || handler == "" {
		return
	}
	r.mu.Lock()
	if r.dispatchLevel >= dispatchDepth {
		r.mu.Unlock()
		r.report(&Error{Code: CodeLogicCall, Path: handler, Detail: "event dispatch nested too deeply"})
		return
	}
	r.dispatchLevel++
	component, definition := scope.instance, scope.definition
	props := scope.props
	logic := r.logic
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		r.dispatchLevel--
		r.mu.Unlock()
	}()
	if logic == nil {
		return
	}
	event.Index = scope.index
	event.CurrentTarget = r.refFor(scope.instance, event.Node)
	_, err := logic.Call(handler, Call{
		Component: component, Definition: definition, Event: event, EventName: event.Type, Props: props,
		Item: scope.item, Index: scope.index, HasItem: scope.hasItem,
	})
	if err != nil {
		r.report(err)
	}
	// The handler ran mid-frame: its state change shows up in the next frame,
	// which is the only place the tree is rebuilt.
	r.requestFrame()
}

// bind tracks the pointer, focus and key transitions of one control and reports
// them to the node's handlers. The click itself is dispatched by click(), which
// the materializer calls with the control it built: the ui package answers
// "was this clicked this frame" during the build, which keeps one dispatch per
// click instead of one per callback registration.
func (f *renderFrame) bind(key, id string, node *Node, el ui.Element, disabled bool) ui.Element {
	if len(node.Events) == 0 {
		return el
	}
	if _, ok := node.Events[EventKeyDown]; ok && el.Focused() {
		f.trackKeys(key, id, node)
	}
	if _, ok := node.Events[EventKeyDown]; ok && el.Focused() {
		f.trackKeys(key, id, node)
	}
	f.track(key, id, node, el.Hovered(), el.Focused())
	return el
}

// click dispatches onClick when the control reports a click this frame.
func (f *renderFrame) click(id string, node *Node, el ui.Element, disabled bool) {
	if disabled {
		return
	}
	event, ok := node.Events[EventClick]
	if !ok || event == "" {
		return
	}
	if el.Clicked() {
		f.dispatch(id, node, Event{Type: EventClick})
	}
}

// trackKeys dispatches onKeyDown for keys that went down since the last frame,
// so holding a key does not repeat the handler on every repaint.
func (f *renderFrame) trackKeys(key, id string, node *Node) {
	current := make(map[ui.Key]bool)
	for _, pressed := range f.c.KeysDown() {
		current[pressed] = true
	}
	previous := f.rt.keysDownOf(key)
	f.rt.setKeysDown(key, current)
	for _, watch := range watchedKeys {
		if !current[watch.key] || previous[watch.key] {
			continue
		}
		f.dispatch(id, node, Event{Type: EventKeyDown, Key: watch.name})
	}
}

// dispatch is the frame-local shorthand used by bind.
func (f *renderFrame) dispatch(id string, node *Node, event Event) {
	event.Node = id
	f.rt.dispatchScoped(f.callScope(), f.key(id), node, event)
}

// track compares the control's pointer and focus state with the previous frame
// and dispatches the enter, leave, focus and blur handlers exactly on the
// transitions.
func (f *renderFrame) track(key, id string, node *Node, hovered, focused bool) {
	r := f.rt
	previous, seen := r.interactionOf(key)
	r.setInteraction(key, interaction{hovered: hovered, focused: focused})
	if !seen {
		return
	}
	if hovered && !previous.hovered {
		f.dispatchIfBound(id, node, EventPointerEnter, Event{})
	}
	if !hovered && previous.hovered {
		f.dispatchIfBound(id, node, EventPointerLeave, Event{})
	}
	if focused && !previous.focused {
		f.dispatchIfBound(id, node, EventFocus, Event{})
	}
	if !focused && previous.focused {
		f.dispatchIfBound(id, node, EventBlur, Event{})
	}
}

func (f *renderFrame) dispatchIfBound(id string, node *Node, name string, event Event) {
	if _, ok := node.Events[name]; !ok {
		return
	}
	event.Type = name
	f.dispatch(id, node, event)
}

func (r *Runtime) interactionOf(key string) (interaction, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	value, ok := r.interactions[key]
	return value, ok
}

func (r *Runtime) setInteraction(key string, value interaction) {
	r.mu.Lock()
	r.interactions[key] = value
	r.mu.Unlock()
}

func (r *Runtime) keysDownOf(key string) map[ui.Key]bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.keysDown[key]
}

func (r *Runtime) setKeysDown(key string, pressed map[ui.Key]bool) {
	r.mu.Lock()
	if r.keysDown == nil {
		r.keysDown = make(map[string]map[ui.Key]bool)
	}
	r.keysDown[key] = pressed
	r.mu.Unlock()
}

// watchedKeys is the key set an element's onKeyDown reports. The ui package
// answers "was this key pressed this frame", so the runtime can only forward the
// keys it asks about.
var watchedKeys = []struct {
	key  ui.Key
	name string
}{
	{ui.KeyEnter, "Enter"},
	{ui.KeySpace, " "},
	{ui.KeyEscape, "Escape"},
	{ui.KeyTab, "Tab"},
	{ui.KeyBackspace, "Backspace"},
	{ui.KeyDelete, "Delete"},
	{ui.KeyLeft, "ArrowLeft"},
	{ui.KeyRight, "ArrowRight"},
	{ui.KeyUp, "ArrowUp"},
	{ui.KeyDown, "ArrowDown"},
	{ui.KeyHome, "Home"},
	{ui.KeyEnd, "End"},
}
