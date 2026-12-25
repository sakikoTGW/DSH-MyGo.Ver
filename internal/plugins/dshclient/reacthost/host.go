// Package reacthost renders a DSH client plugin's React tree with MyGo's native
// controls: react and react-reconciler run inside goja (no browser, no DOM), and
// the reconciler's host config writes into a shadow tree that is materialized as
// ui widgets once per frame.
package reacthost

import (
	"dsh-mygo/assets"
	"dsh-mygo/internal/plugins/shared/primitives"
	"encoding/json"
	"fmt"

	"github.com/egoist/mygo/ui"
)

// Kind is a shadow node's role.
type Kind int

const (
	KindElement Kind = iota
	KindText
)

// Node is one entry of the shadow tree: what the reconciler created, what it
// appended, and which props it last committed.
type Node struct {
	ID       int
	Kind     Kind
	Type     string
	Text     string
	Props    map[string]any
	Children []*Node
	parent   *Node
}

// Host owns the shadow tree the host config mutates.
type Host struct {
	nodes  map[int]*Node
	nextID int
	root   *Node
	// version counts mutations: the frame renderer rebuilds when it changes.
	version uint64
	// styles is the build-time CSS module table the materializer applies.
	styles StyleTable
	// Actions receives the store actions a component calls (name + JSON args).
	Actions func(name string, argsJSON string)
	// Dispatch delivers a native event to the component's handler (token, type).
	Dispatch           func(token float64, kind string, payloadJSON string)
	palette            primitives.Palette
	icons              *primitives.IconSet
	primitiveRenderers map[string]primitives.Renderer
	anchoredRenderers  map[string]primitives.AnchoredRenderer
	primitiveState     map[int]map[string]any
	// refs are the handles of the nodes a component took a ref to: the frame
	// binds them to the elements it builds, so the component can focus the
	// control it drew.
	refs map[int]*ui.Handle
	// interactions is the pointer and focus state each node had in the last
	// frame, so the frame reports a change once, as onPointerEnter and onFocus
	// fire when it happens.
	interactions map[int]interaction
}

// interaction is one node's pointer and focus state in a frame.
type interaction struct{ hover, focus bool }

// NewHost returns a host with an empty shadow root.
func NewHost() *Host {
	h := &Host{nodes: make(map[int]*Node), nextID: 1, palette: primitives.DarkPalette(), icons: primitives.NewIconSet(assets.Files(), "official"), primitiveState: make(map[int]map[string]any), refs: make(map[int]*ui.Handle), interactions: make(map[int]interaction)}
	h.installPrimitives()
	h.root = &Node{ID: 0, Kind: KindElement, Type: "#root"}
	h.nodes[0] = h.root
	return h
}

// Root is the shadow tree's root.
func (h *Host) Root() *Node { return h.root }

// TrackRef gives one node a ref handle, which every frame binds to the element
// it builds: the component holds the handle through getPublicInstance and calls
// focus or select on it. Calling it again keeps the handle the node has.
func (h *Host) TrackRef(id int) {
	if _, ok := h.refs[id]; ok {
		return
	}
	h.refs[id] = &ui.Handle{}
}

// FocusRef asks the control a component took a ref to to take the keyboard
// focus, in the frame after this one: the handle is bound to the element that
// frame builds.
func (h *Host) FocusRef(id int) {
	if ref := h.refs[id]; ref != nil {
		ref.Focus()
	}
}

// SelectRef asks a text field to take the focus and select all of its text, as
// a component does when it opens a search box again.
func (h *Host) SelectRef(id int) {
	if ref := h.refs[id]; ref != nil {
		ref.SelectAll()
	}
}

// SetStyles installs the compiler's CSS module table (className -> native style).
func (h *Host) SetStyles(table StyleTable) { h.styles = table }

// SetPalette selects the DSH appearance used by native primitives.
func (h *Host) SetPalette(palette primitives.Palette) {
	h.palette = palette
	h.installPrimitives()
}

func (h *Host) installPrimitives() {
	h.primitiveRenderers = primitives.Renderers(h.palette, h.icons)
	h.anchoredRenderers = primitives.AnchoredRenderers(h.palette, h.icons)
}

// NativeIcon reports whether the official icon table has this exact symbol.
func (h *Host) NativeIcon(name string) bool {
	_, err := h.icons.Resolve(name)
	return err == nil
}

// Version changes on every host mutation (a cheap frame invalidation signal).
func (h *Host) Version() uint64 { return h.version }

// node resolves a handle the reconciler holds.
func (h *Host) node(id int) *Node { return h.nodes[id] }

// CreateInstance is the reconciler's createInstance: it records one element.
func (h *Host) CreateInstance(typ string, propsJSON string) int {
	h.version++
	node := &Node{ID: h.nextID, Kind: KindElement, Type: typ, Props: decodeProps(propsJSON)}
	h.nextID++
	h.nodes[node.ID] = node
	return node.ID
}

// CreateTextInstance records one text node.
func (h *Host) CreateTextInstance(text string) int {
	h.version++
	node := &Node{ID: h.nextID, Kind: KindText, Text: text}
	h.nextID++
	h.nodes[node.ID] = node
	return node.ID
}

// AppendChild appends child to parent.
func (h *Host) AppendChild(parentID, childID int) {
	h.version++
	parent, child := h.node(parentID), h.node(childID)
	if parent == nil || child == nil || parent == child {
		return
	}
	h.detach(child)
	parent.Children = append(parent.Children, child)
	child.parent = parent
}

// InsertBefore inserts child before the given sibling (append when missing).
func (h *Host) InsertBefore(parentID, childID, beforeID int) {
	h.version++
	parent, child, before := h.node(parentID), h.node(childID), h.node(beforeID)
	if parent == nil || child == nil || parent == child {
		return
	}
	h.detach(child)
	index := len(parent.Children)
	for i, existing := range parent.Children {
		if existing == before {
			index = i
			break
		}
	}
	parent.Children = append(parent.Children, nil)
	copy(parent.Children[index+1:], parent.Children[index:])
	parent.Children[index] = child
	child.parent = parent
}

// RemoveChild detaches child from parent.
func (h *Host) RemoveChild(parentID, childID int) {
	h.version++
	parent, child := h.node(parentID), h.node(childID)
	if parent == nil || child == nil {
		return
	}
	h.detach(child)
}

// CommitUpdate replaces one element's props.
func (h *Host) CommitUpdate(id int, propsJSON string) {
	h.version++
	if node := h.node(id); node != nil {
		node.Props = decodeProps(propsJSON)
	}
}

// CommitTextUpdate replaces one text node's text.
func (h *Host) CommitTextUpdate(id int, text string) {
	h.version++
	if node := h.node(id); node != nil {
		node.Text = text
	}
}

// ResetTextContent clears an element's children (React's resetTextContent).
func (h *Host) ResetTextContent(id int) {
	h.version++
	if node := h.node(id); node != nil {
		for _, child := range node.Children {
			child.parent = nil
		}
		node.Children = nil
	}
}

// ClearContainer empties a container (the root on unmount).
func (h *Host) ClearContainer(id int) { h.ResetTextContent(id) }

func (h *Host) detach(child *Node) {
	if child.parent != nil {
		for i, existing := range child.parent.Children {
			if existing == child {
				child.parent.Children = append(child.parent.Children[:i], child.parent.Children[i+1:]...)
				break
			}
		}
		child.parent = nil
	}
}

func decodeProps(raw string) map[string]any {
	props := map[string]any{}
	if raw == "" {
		return props
	}
	if err := json.Unmarshal([]byte(raw), &props); err != nil {
		props["__propsError"] = fmt.Sprint(err)
	}
	return props
}

// PropString reads a string prop.
func (n *Node) PropString(name string) string {
	if n.Props == nil {
		return ""
	}
	if value, ok := n.Props[name].(string); ok {
		return value
	}
	return ""
}

// EventKey is the JS handler token of the node (0 when it carries no handlers).
func (n *Node) EventKey() float64 {
	if n.Props == nil {
		return 0
	}
	if value, ok := n.Props["__eventKey"].(float64); ok {
		return value
	}
	return 0
}

// HasEvent reports whether the node carries the given handler (e.g. onClick).
func (n *Node) HasEvent(kind string) bool {
	if n.Props == nil {
		return false
	}
	events, ok := n.Props["__events"].([]any)
	if !ok {
		return false
	}
	for _, entry := range events {
		if name, ok := entry.(string); ok && name == kind {
			return true
		}
	}
	return false
}

// PropBool reads a boolean prop.
func (n *Node) PropBool(name string) bool {
	if n.Props == nil {
		return false
	}
	value, ok := n.Props[name].(bool)
	return ok && value
}
