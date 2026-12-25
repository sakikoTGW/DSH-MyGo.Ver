// Package nativeplugin runs a DeepSeek Harness UI plugin on MyGo's native
// controls. A plugin arrives as an IR v0 document (plugin.ir.json) that the
// compiler emits from the plugin's TSX and CSS Modules sources, plus a ES5
// logic module (logic.js) that the runtime drives through a LogicHost.
//
// The runtime never renders HTML or CSS: ir.go parses and validates the
// document, style.go and layout.go map its styles onto ui properties,
// materialize.go builds one native control tree per frame, and events.go
// sends input back to the logic module.
package nativeplugin

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// IRVersion is the only IR document version this runtime accepts. A document
// that names another version fails to load instead of being guessed at, as the
// compiler and the runtime must agree on every field.
const IRVersion = 0

// NodeKind is the discriminant of one IR node.
type NodeKind string

const (
	// KindElement builds a native control from an HTML tag name.
	KindElement NodeKind = "element"
	// KindText builds a text run, static (Value) or evaluated (Expr).
	KindText NodeKind = "text"
	// KindComponent renders the entry node of another component.
	KindComponent NodeKind = "component"
	// KindSVGUse resolves an official artwork icon by name.
	KindSVGUse NodeKind = "svgUse"
	// KindConditional renders its first child when Expr is truthy, else its second.
	KindConditional NodeKind = "conditional"
	// KindSessionArea binds descendants to an explicit Session reference.
	KindSessionArea NodeKind = "sessionArea"
	// KindList renders its only child once per item Expr returns.
	KindList NodeKind = "list"
	// KindSlot renders the owner-provided content registered for a named slot,
	// the native half of the official props.renderSlot(name, props) contract.
	KindSlot NodeKind = "slot"
	// KindFragment expands its children into the parent: it has no box and no
	// control of its own, so a multi-child JSX fragment compiles to one.
	KindFragment NodeKind = "fragment"
	// KindPortal builds its children in the window overlay.
	KindPortal NodeKind = "portal"
	// KindChildren renders the framework-injected `children` of the component
	// instance being built: a hoc layer component receives the next inner layer,
	// or the owner's content at the innermost layer, as its `children` prop and
	// places it here (official HocShare.children, ui-slots/src/index.ts:377-378).
	KindChildren NodeKind = "children"
)

// Event names an IR node may bind. Anything else is a load error: an event the
// runtime silently dropped would look like a plugin bug at run time instead of
// a translation bug at build time.
const (
	EventClick                   = "onClick"
	EventChange                  = "onChange"
	EventKeyDown                 = "onKeyDown"
	EventKeyUpCapture            = "onKeyUpCapture"
	EventCompositionStartCapture = "onCompositionStartCapture"
	EventCompositionEndCapture   = "onCompositionEndCapture"
	EventFocus                   = "onFocus"
	EventBlur                    = "onBlur"
	EventPointerEnter            = "onPointerEnter"
	EventPointerLeave            = "onPointerLeave"
	// EventDiscard and EventDone are the completion events of the settings
	// form and of a toast: a control the primitive draws reports them through
	// PrimitiveBinding.Dispatch, not through the element the runtime builds.
	EventDiscard = "onDiscard"
	EventDone    = "onDone"
)

// IR is the IR v0 document, field for field with the compiler's ir.ts.
type IR struct {
	Version    int                   `json:"version"`
	Plugin     PluginInfo            `json:"plugin"`
	Styles     map[string]*Style     `json:"styles"`
	Components map[string]*Component `json:"components"`
	Nodes      map[string]*Node      `json:"nodes"`
	Slots      []SlotDecl            `json:"slots"`
	// Factories carries the Component Factory declarations that name local
	// Component positions (official SlotFactoryDef.slots / RuntimeFactorySlots,
	// ui-slots/src/index.ts:156,686-688). The definition itself is replayed by
	// __np.apply (slot_factory.go factoryFromValue); this table adds what the
	// replay cannot express: each local position's declared spec.
	Factories []FactoryDecl `json:"factories,omitempty"`
	// Breakpoints names the max-width breakpoints a style's media patches
	// apply at, e.g. {"md": 767}: a patch named "md" applies while the window
	// is at most 767 DIPs wide. The names are document-wide so a patch cannot
	// invent a width the compiler never declared.
	Breakpoints map[string]float32 `json:"breakpoints"`
	// Locale carries the dictionaries the package registered with
	// ctx.locale.register(ns, dicts) (official packages/client/locale/src/client
	// /index.ts:379-421), keyed by namespace: either
	// {ns: {lang: {key: text}}} for the 8 official language codes (zh, en, ja,
	// es, fr, de, ru, pt) or the flat single-language shorthand {ns: {key: text}}.
	// The runtime loads them at document load; the `t` seat of ir.slots[].locale
	// then translates instead of falling back to the key. Kept raw here because
	// the schema is JSON data only: Locales validates the shape, the runtime's
	// document reader installs it.
	Locale json.RawMessage `json:"locale"`
	// Locales is the runtime's accepted alias for Locale (hand-written documents
	// and the compiled form are both read); Locale wins when both are present.
	Locales json.RawMessage `json:"locales"`
}

// PluginInfo names the plugin package and its logic module.
type PluginInfo struct {
	Name string `json:"name"`
	// Entry is the logic module's file name, relative to the plugin directory.
	Entry string `json:"entry"`
	// Root is the node a host renders when the plugin has no slots. A plugin
	// that only contributes slots leaves it empty.
	Root string `json:"root"`
	// Inject is the Cordis service list the package declares (`export const
	// inject = [...]`, ops/plugin-api.md §2 A6). The host must bind every named
	// service before it replays apply(): a declared service the host cannot
	// serve is a load-time diagnostic, never a silently absent face.
	//
	// Raw so the official array spelling and the runtime's documented single
	// string spelling both decode (ServiceInject).
	Inject json.RawMessage `json:"inject"`
}

// ServiceInject returns the declared Cordis services. It accepts the official
// array (`["slots", "locale"]`) and a single name, matching the runtime's
// document reader; anything else is a caller error reported as a load failure.
func (p PluginInfo) ServiceInject() ([]string, error) {
	if len(p.Inject) == 0 || string(p.Inject) == "null" {
		return nil, nil
	}
	var list []string
	if err := json.Unmarshal(p.Inject, &list); err == nil {
		names := make([]string, 0, len(list))
		for _, name := range list {
			name = strings.TrimSpace(name)
			if name == "" {
				return nil, fmt.Errorf("plugin.inject holds an empty service name")
			}
			names = append(names, name)
		}
		return names, nil
	}
	var single string
	if err := json.Unmarshal(p.Inject, &single); err != nil {
		return nil, fmt.Errorf("plugin.inject must be a list of service names")
	}
	single = strings.TrimSpace(single)
	if single == "" {
		return nil, fmt.Errorf("plugin.inject holds an empty service name")
	}
	return []string{single}, nil
}

// SlotDecl is one UI slot the plugin contributes to, e.g.
// "settings.general.section" or "conversation.composer". It is the shape of
// both ir.slots and a __np.apply(ctx) registration: apply carries the options
// object it passed to ctx.slots.register plus the component argument.
//
// The fields below the registration identity are the official registration
// options (`.` = options the official `slots.register` accepts, see
// packages/client/ui-slots/src/index.ts:802-887 for KindOptions/BaseOptions and
// the per-slot `interface SlotMap` rows the compiler transcribes in
// tools/native-plugin-compiler/src/slots.ts). A value that cannot be expressed
// is a compile error, never dropped here: ir.go validates the shapes it can and
// reports the document path (slots[i].field).
type SlotDecl struct {
	Name      string `json:"name"`
	Component string `json:"component"`
	// ID is the slots.register({ id }) the compiler emitted, when it did. It
	// is metadata a host may use to address one contribution; the host seat is
	// still keyed by plugin and slot name.
	ID    string `json:"id"`
	Title string `json:"title"`
	// TitleEN, Description and DescriptionEN carry bilingual copy for the
	// MyGo-owned `plugins.features` extension. The host places that setting
	// inside the declaring plugin's expanded card; DSH Plugin Manager does not
	// declare this slot.
	TitleEN       string `json:"titleEn"`
	Description   string `json:"description"`
	DescriptionEN string `json:"descriptionEn"`
	// Disabled records the declaration's unavailable state. Even when false,
	// the MyGo host keeps this placeholder switch disabled until it has a
	// persisted value and a write path.
	Disabled bool `json:"disabled"`
	// Tooltip and TooltipEN explain a dimmed switch.
	Tooltip   string `json:"tooltip"`
	TooltipEN string `json:"tooltipEn"`
	Icon      string `json:"icon"`
	Order     int    `json:"order"`
	// Key is the keyed dispatch key of this contribution (official
	// KindOptions for keyed slots, ui-slots/src/index.ts:807-811): the owner
	// dispatch renders only the entries registered under its entry key, plus
	// wildcard entries registered without one. Empty means "not a keyed entry
	// or a wildcard".
	Key string `json:"key"`
	// KeyExpr is the logic expression id (`eN`) of a keyed dispatch key the
	// plugin computes at registration time (`key: id`): the runtime evaluates it
	// when it seats the registration, so the key never has to be a literal.
	KeyExpr string `json:"keyExpr"`
	// Priority is the cell shadowing rank (official KindOptions for every kind,
	// ui-slots/src/index.ts:788-800, 840-846): ascending, default 0, the lowest
	// renders in one cell. Zero is a meaningful rank, so JSON absence and 0 are
	// the same value; the official contract makes 0 the default too.
	Priority int `json:"priority"`
	// Select is the chain routing selector: a logic function id (`sN` for a
	// compiler-emitted selector, `eN` in the runtime's documented superset) that
	// receives the owner props and returns the matched value or null (official
	// ChainSelect, ui-slots/src/index.ts:819-824). Every chain entry owes one.
	Select json.RawMessage `json:"select"`
	// Children declares (and thereby authorizes) the child slots this entry
	// renders (official ChildrenDecl/SlotSpec, ui-slots/src/index.ts:165-182):
	// either the official table {slotName: {kind, scope, inline?}} the compiler
	// emits, or the runtime's sibling spelling ["slotName", ...].
	Children json.RawMessage `json:"children"`
	// Store is the store seat of the registration (official BaseOptions.store,
	// ui-slots/src/index.ts:876-877): the name of the store declared by
	// ctx.defineStore({name, init, actions}) in the apply replay, which the
	// component reads through props.useStore(selectorId)/props.actions. The
	// runtime's superset also accepts a logic id ({"id": …} or "eN"/"sN"/"aN")
	// that resolveStoreName evaluates to the name at registration time.
	Store json.RawMessage `json:"store"`
	// Locale names the dictionary namespace of the entry's copy (official
	// BaseOptions.locale, ui-slots/src/index.ts:884): the framework synthesizes
	// the `t` seat from it, so the IR carries the namespace, never the
	// dictionaries.
	Locale json.RawMessage `json:"locale"`
	// Registrant is the diagnostics label of who registered the entry
	// (official BaseOptions.registrant).
	Registrant string `json:"registrant"`
	// Label is a static list label (official SlotLabel, ui-slots/src/index.ts:819).
	Label string `json:"label"`
	// LabelExpr is the logic expression id (`eN`) of a thunked list label
	// (`label: () => t('title')`), resolved per read.
	LabelExpr string `json:"labelExpr"`
	// Inject names the members of the registration's injected face
	// (`inject: () => ({ hooks, onX })`, ui-slots/src/index.ts:900). The values
	// are service closures that live in logic.js; the IR carries the names.
	Inject json.RawMessage `json:"inject"`
}

// InjectedFaceNames returns the injected-face member names of the entry. The
// compiler emits the name array; a hand-written document may carry the official
// face object, whose keys are the same names.
func (s SlotDecl) InjectedFaceNames() ([]string, error) {
	return slotInjectNames(s.Inject)
}

// slotInjectNames decodes an inject declaration: an array of member names or
// the object whose keys are the members.
func slotInjectNames(raw json.RawMessage) ([]string, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var list []string
	if err := json.Unmarshal(raw, &list); err == nil {
		names := make([]string, 0, len(list))
		for _, name := range list {
			name = strings.TrimSpace(name)
			if name == "" {
				return nil, fmt.Errorf("inject holds an empty face member name")
			}
			names = append(names, name)
		}
		return names, nil
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(raw, &object); err != nil {
		return nil, fmt.Errorf("inject must be a list of face member names or the face object")
	}
	return sortedStrings(keysOf(object)), nil
}

// Component is one compiled component: its entry node and its hook slots.
type Component struct {
	Render string `json:"render"`
	Hooks  []Hook `json:"hooks"`
}

// Hook kinds the runtime can honour. The compiler lowers React hooks to these
// slots; a hook it cannot lower is a compile error, so the runtime never meets
// an unknown kind in a valid document.
const (
	HookState  = "state"
	HookRef    = "ref"
	HookMemo   = "memo"
	HookEffect = "effect"
	// HookLocal is a render-local cell: the compiler lowers a component-body
	// `let x` to it. The cell holds a value for one render only. It is created
	// when the render first reads or writes it (ctx.local/ctx.setLocal) and is
	// dropped when the frame ends, so the next render starts from Init again,
	// which is the official semantics of a `let` in a component body.
	HookLocal = "local"
)

// Hook is one hook slot of a component. State and ref slots hold per-instance
// values; memo slots hold the last expression result; effect slots name the
// logic function the runtime runs after the build and when Deps change; local
// slots hold a render-local cell that starts fresh on every render.
type Hook struct {
	Kind string   `json:"kind"`
	Slot int      `json:"slot"`
	Init any      `json:"init"`
	Run  string   `json:"run"`
	Fn   string   `json:"fn"`
	Deps []string `json:"deps"`
	// DepsExpr returns an array for explicit dependencies or undefined for every
	// commit. An absent field preserves legacy opaque Deps scheduling.
	DepsExpr string `json:"depsExpr,omitempty"`
	// InitExpr is the logic expression a state hook evaluates when its initial
	// value is not a JSON literal (`useState(() => value)` or `useState(value)`
	// where value is computed). The runtime evaluates it once, at instance
	// creation, with that instance's props; Init stays null in that case. A
	// local hook cannot defer its initializer this way: its init is a JSON
	// literal, and a computed initializer is passed to ctx.local(slot, init).
	InitExpr string `json:"initExpr"`
	// ResetEachRender is the compatibility spelling of HookLocal: a state hook
	// carrying it is a render-local cell, not a per-instance state slot. The
	// canonical form the compiler emits is kind "local"; both are accepted so
	// the compiler can roll the change out one component at a time. A local
	// slot and a state slot may never share a slot number.
	ResetEachRender bool `json:"resetEachRender,omitempty"`
}

// IsLocal reports whether the hook is a render-local cell.
func (h Hook) IsLocal() bool {
	return h.Kind == HookLocal || (h.ResetEachRender && (h.Kind == HookState || h.Kind == HookLocal))
}

// EffectFunc is the logic function an effect hook runs: Run, or its alias Fn.
func (h Hook) EffectFunc() string {
	if h.Run != "" {
		return h.Run
	}
	return h.Fn
}

// Node is one node of the IR tree.
type Node struct {
	Kind  NodeKind `json:"kind"`
	Tag   string   `json:"tag"`
	Value string   `json:"value"`
	// Ref on an element names a native handle: ctx.ref(id) returns it, and
	// the handle keeps that name until the element unmounts (ref.go). On a
	// component node the same field holds the component's name, the IR v0
	// shape the compiler emits for <Comp/>; a handle ref is only an element
	// node's, because only an element becomes a native control.
	Ref string `json:"ref"`
	// RefCallback is the handler id (hN) of a callback ref: the runtime calls
	// it with a ref event when the element mounts and when it unmounts. An
	// element node carries Ref or RefCallback, never both.
	RefCallback string `json:"refCallback"`
	Icon        string `json:"icon"`
	// Name is the slot name a KindSlot node asks the host for, e.g.
	// "conversation.approval.card".
	Name               string `json:"name"`
	Expr               string `json:"expr"`
	AnchorNameExpr     string `json:"anchorNameExpr,omitempty"`
	PositionAnchorExpr string `json:"positionAnchorExpr,omitempty"`
	Target             string `json:"target,omitempty"`
	// Item and Index name the logic-context bindings a list item exposes.
	Item     string            `json:"item"`
	Index    string            `json:"index"`
	Style    string            `json:"style"`
	Children []string          `json:"children"`
	Events   map[string]string `json:"events"`
	Props    map[string]any    `json:"props"`
	// Spreads merge the objects these expressions return into Props, in order,
	// for JSX spread attributes.
	Spreads []string `json:"spreads"`
	Key     string   `json:"key"`
	// KeyExpr names the expression a compiled explicit JSX key={expr} was
	// lowered to: the runtime evaluates it in the node's render scope (for a
	// list template, the item scope) and uses the result before any list index
	// prefix. A node carries Key or KeyExpr, never both.
	KeyExpr string `json:"keyExpr,omitempty"`
	// EntryKey is the dispatch key of one slot render occurrence
	// (HocRenderOpts.entryKey, ui-slots/src/index.ts:304-309): only entries
	// registered under this key plus wildcard entries apply, and a hoc slot with
	// no applying layer renders its Children unchanged.
	EntryKey string `json:"entryKey"`
}

// htmlTags is the compiler's tag whitelist. Any other tag must be a registered
// primitive; see RegisterPrimitive.
var htmlTags = map[string]bool{
	"div": true, "span": true, "button": true, "input": true, "label": true,
	"a": true, "ul": true, "li": true, "p": true,
	"h1": true, "h2": true, "h3": true,
	"svg": true, "path": true, "use": true, "img": true,
}

// Error is one load, style, layout or logic failure. It always names the code
// and the document path so a plugin panel can show what to fix.
type Error struct {
	Code   string
	Path   string
	Detail string
}

func (e *Error) Error() string {
	if e.Path == "" {
		return fmt.Sprintf("%s: %s", e.Code, e.Detail)
	}
	return fmt.Sprintf("%s at %s: %s", e.Code, e.Path, e.Detail)
}

// Error codes reported by this package.
const (
	CodeInvalidJSON      = "ir_invalid_json"
	CodeVersion          = "ir_version_unsupported"
	CodeMissingPlugin    = "ir_missing_plugin"
	CodeMissingEntry     = "ir_missing_entry"
	CodeNoRoot           = "ir_no_render_root"
	CodeUnknownKind      = "ir_unknown_node_kind"
	CodeUnknownTag       = "ir_unknown_tag"
	CodeUnknownStyle     = "ir_unknown_style"
	CodeUnknownComponent = "ir_unknown_component"
	CodeUnknownNode      = "ir_unknown_node"
	CodeUnknownEvent     = "ir_unknown_event"
	CodeUnknownHook      = "ir_unknown_hook"
	CodeMissingField     = "ir_missing_field"
	CodeInvalidProp      = "ir_invalid_prop"
	CodeHookSlot         = "ir_hook_slot_conflict"
	CodeCycle            = "ir_cycle"
	// CodeSlotKind and CodeSlotOption are the slot-dispatch schema failures: a
	// slot kind outside the official SlotKind union (ui-slots/src/index.ts:101)
	// and a registration option the official slot contract cannot express
	// (KindOptions/BaseOptions, ui-slots/src/index.ts:802-887). They live here
	// because ir.go owns the IR schema; the runtime's document reader and the
	// slot dispatch report them by these names.
	CodeSlotKind      = "ir_slot_kind"
	CodeSlotOption    = "ir_slot_option"
	CodeStyleProperty = "style_unsupported_property"
	CodeStyleValue    = "style_unsupported_value"
	CodeLayout        = "layout_unsupported"
	CodeLogicLoad     = "logic_load_failed"
	CodeLogicCall     = "logic_call_failed"
	CodeLogicPanic    = "logic_panic"
	CodeLogicTimeout  = "logic_timeout"
	CodeIconMissing   = "icon_missing"
	CodePrimitive     = "primitive_failed"
	// CodeInvalidRef, CodeDuplicateRef, CodeRefMissing and CodeRefUnsupported
	// are the ref-handle failures: a document that names a handle wrongly, a
	// frame that uses one id twice, a handle whose control is gone, and a
	// DOM-only member a native handle cannot answer.
	CodeInvalidRef     = "ir_invalid_ref"
	CodeDuplicateRef   = "ref_duplicate_id"
	CodeRefMissing     = "ref_missing"
	CodeRefUnsupported = "ref_unsupported"
	// CodeSlotContent, CodeSlotCycle and CodePropIgnored are runtime
	// diagnostics rather than load failures: the frame still builds.
	CodeSlotContent = "slot_content_missing"
	CodeSlotCycle   = "slot_cycle"
	CodePropIgnored = "primitive_prop_ignored"
	CodeReload      = "reload_failed"
	CodeLoadFile    = "load_file_failed"
)

// Which slot names the host seats is decided in one place: slots.go's
// supportedSlot + slot_contract.go's official SlotMap table (np-runtime block),
// which accept a declared official key (including the bare frame keys `main`,
// `rightbar`, `sidebar` that carry no dot) and the runtime's extension domains.
// IR validation delegates to it, so a document cannot pass IR validation and
// then be refused a seat during dispatch: the five domains this schema layer
// completed (`main`/`rightbar` — ui-layout/src/client/index.ts:75,89,
// `workspace` — ui-workspace/src/client/contract/toast.ts:53 + contract/slots.ts:157,
// `contextMenu` — ui-context-menu/src/client/index.ts:41,43, `deliverables` —
// ui-deliverables/src/client/file-actions.ts:8,19) are declared there.

func irError(code, path, format string, args ...any) *Error {
	return &Error{Code: code, Path: path, Detail: fmt.Sprintf(format, args...)}
}

// ParseIR decodes and validates one IR v0 document.
func ParseIR(data []byte) (*IR, error) {
	// The ref fields are checked against the raw JSON first: a numeric "ref"
	// would otherwise fail the whole document decode, and the plugin panel
	// should name the field the compiler got wrong.
	if err := validateRefValues(data); err != nil {
		return nil, err
	}
	// Styles decode separately so a bad property names its style id; decoding
	// them inline would report the whole document as invalid JSON.
	var header struct {
		Version     int                        `json:"version"`
		Plugin      PluginInfo                 `json:"plugin"`
		Styles      map[string]json.RawMessage `json:"styles"`
		Components  map[string]*Component      `json:"components"`
		Nodes       map[string]*Node           `json:"nodes"`
		Slots       []SlotDecl                 `json:"slots"`
		Factories   json.RawMessage            `json:"factories"`
		Breakpoints map[string]float32         `json:"breakpoints"`
		Locale      json.RawMessage            `json:"locale"`
		Locales     json.RawMessage            `json:"locales"`
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := decoder.Decode(&header); err != nil {
		var pluginErr *Error
		if errors.As(err, &pluginErr) {
			return nil, pluginErr
		}
		return nil, irError(CodeInvalidJSON, "", "%v", err)
	}
	ir := &IR{
		Version:     header.Version,
		Plugin:      header.Plugin,
		Styles:      make(map[string]*Style, len(header.Styles)),
		Components:  header.Components,
		Nodes:       header.Nodes,
		Slots:       header.Slots,
		Breakpoints: header.Breakpoints,
		Locale:      header.Locale,
		Locales:     header.Locales,
	}
	for id, raw := range header.Styles {
		style := new(Style)
		if err := style.decode(raw, "styles."+id); err != nil {
			return nil, err
		}
		ir.Styles[id] = style
	}
	// Factory declarations decode separately for the same reason: a member the
	// runtime cannot place names its document path.
	factories, err := parseFactories(header.Factories)
	if err != nil {
		return nil, err
	}
	ir.Factories = factories
	if err := ir.Validate(); err != nil {
		return nil, err
	}
	ir.normalizeNodeValues()
	return ir, nil
}

// exprReference reports whether a prop value is a dynamic reference
// ({"expr": "e3"}) and returns the referenced function id.
func exprReference(value any) (string, bool) {
	object, ok := value.(map[string]any)
	if !ok || len(object) != 1 {
		return "", false
	}
	raw, ok := object["expr"]
	if !ok {
		return "", false
	}
	expr, _ := raw.(string)
	return expr, true
}

// nodeProp is a prop value the compiler emitted as {"node": "rN"}: a JSX value
// in a component prop position. The runtime keeps it unresolved until the
// primitive reads the prop, then materializes the node into a native element
// (see PrimitiveBinding.Attr). Marshalable as the compiler's shape, so a value
// that reaches logic's ctx.props as plain data still reads as {"node":"rN"}.
type nodeProp struct {
	Node string `json:"node"`
}

// nodePropReference reports whether a prop value is a JSX-value reference
// ({"node": "r3"}) and returns the referenced node id. Only an exact one-key
// object counts. The predicate is used at any depth: a component's props may
// carry markers inside objects and arrays, and the runtime resolves them when
// the primitive reads the prop (node_props.go). Element props keep the flat
// grammar, so a nested marker there is plain data.
func nodePropReference(value any) (nodeProp, bool) {
	object, ok := value.(map[string]any)
	if !ok || len(object) != 1 {
		return nodeProp{}, false
	}
	raw, ok := object["node"]
	if !ok {
		return nodeProp{}, false
	}
	id, ok := raw.(string)
	if !ok || strings.TrimSpace(id) == "" {
		return nodeProp{}, false
	}
	return nodeProp{Node: id}, true
}

// sortedPropNames lists a node's prop names in a stable order, so the first
// reported problem never depends on map iteration.
func sortedPropNames(props map[string]any) []string {
	names := make([]string, 0, len(props))
	for name := range props {
		names = append(names, name)
	}
	return sortedStrings(names)
}

// Validate checks version, references and every value the runtime has to map.
// It reports the first failure, naming the document path.
func (ir *IR) Validate() error {
	if ir.Version != IRVersion {
		return irError(CodeVersion, "version", "document is version %d, runtime accepts %d", ir.Version, IRVersion)
	}
	if strings.TrimSpace(ir.Plugin.Name) == "" {
		return irError(CodeMissingPlugin, "plugin.name", "plugin package name is required")
	}
	if strings.TrimSpace(ir.Plugin.Entry) == "" {
		return irError(CodeMissingEntry, "plugin.entry", "logic entry file is required")
	}
	if _, err := ir.Plugin.ServiceInject(); err != nil {
		return irError(CodeInvalidProp, "plugin.inject", "%v", err)
	}
	if ir.Plugin.Root == "" && len(ir.Slots) == 0 {
		return irError(CodeNoRoot, "plugin.root", "a plugin needs a root node or at least one slot")
	}
	if len(ir.Nodes) == 0 {
		return irError(CodeMissingField, "nodes", "no nodes in document")
	}
	for name, width := range ir.Breakpoints {
		if strings.TrimSpace(name) == "" {
			return irError(CodeMissingField, "breakpoints", "a breakpoint needs a name")
		}
		if width < 0 {
			return irError(CodeStyleValue, "breakpoints."+name, "negative max width %v", width)
		}
	}
	if err := validateLocaleDictionaries(ir.Locale, "locale"); err != nil {
		return err
	}
	if err := validateLocaleDictionaries(ir.Locales, "locales"); err != nil {
		return err
	}
	for id, style := range ir.Styles {
		if style == nil {
			return irError(CodeUnknownStyle, "styles."+id, "null style")
		}
		if err := style.validate("styles." + id); err != nil {
			return err
		}
		for name := range style.Media {
			if _, ok := ir.Breakpoints[name]; !ok {
				return irError(CodeStyleValue, "styles."+id+".media."+name, "breakpoint %q is not declared in breakpoints", name)
			}
		}
	}
	for id, component := range ir.Components {
		if component == nil {
			return irError(CodeUnknownComponent, "components."+id, "null component")
		}
		if _, ok := ir.Nodes[component.Render]; !ok {
			return irError(CodeUnknownNode, "components."+id+".render", "node %q is not defined", component.Render)
		}
		usedSlots := make(map[int]string, len(component.Hooks))
		for i, hook := range component.Hooks {
			where := fmt.Sprintf("components.%s.hooks[%d]", id, i)
			switch hook.Kind {
			case HookState, HookRef, HookMemo:
				// ResetEachRender is the compatibility spelling of HookLocal; on
				// anything but a state hook it has no meaning to lower.
				if hook.ResetEachRender && hook.Kind != HookState {
					return irError(CodeInvalidProp, where+".resetEachRender", "resetEachRender only applies to state and local hooks, not %q", hook.Kind)
				}
			case HookLocal:
				if hook.InitExpr != "" {
					return irError(CodeInvalidProp, where+".initExpr", "a local hook takes a JSON literal init; pass a computed initializer to ctx.local(slot, init)")
				}
			case HookEffect:
				if hook.ResetEachRender {
					return irError(CodeInvalidProp, where+".resetEachRender", "an effect hook is not a render-local cell")
				}
				if hook.EffectFunc() == "" {
					return irError(CodeMissingField, where+".run", "effect hook needs the logic function to run")
				}
			default:
				return irError(CodeUnknownHook, where+".kind", "unknown hook kind %q", hook.Kind)
			}
			if hook.DepsExpr != "" {
				if hook.Kind != HookEffect || !isHandlerID("h"+strings.TrimPrefix(hook.DepsExpr, "e")) || !strings.HasPrefix(hook.DepsExpr, "e") {
					return irError(CodeInvalidProp, where+".depsExpr", "depsExpr must be an effect expression id like e1")
				}
			}
			if hook.Slot < 0 {
				return irError(CodeMissingField, where+".slot", "hook slot must not be negative")
			}
			if hook.IsLocal() && hook.InitExpr != "" {
				return irError(CodeInvalidProp, where+".initExpr", "a local hook takes a JSON literal init; pass a computed initializer to ctx.local(slot, init)")
			}
			// A render-local cell and a state (or ref) slot must never share a
			// slot number: the compiler lowers reads and writes to different
			// calls, and one store cannot answer both.
			if hook.IsLocal() {
				if previous, taken := usedSlots[hook.Slot]; taken {
					return irError(CodeHookSlot, where+".slot", "slot %d is already used by a %s hook; a render-local cell and a state slot must not share a slot", hook.Slot, previous)
				}
				usedSlots[hook.Slot] = HookLocal
			} else if hook.Kind == HookState || hook.Kind == HookRef {
				if previous, taken := usedSlots[hook.Slot]; taken && previous == HookLocal {
					return irError(CodeHookSlot, where+".slot", "slot %d is already used by a render-local cell; a state slot and a local cell must not share a slot", hook.Slot)
				}
				if _, taken := usedSlots[hook.Slot]; !taken {
					usedSlots[hook.Slot] = hook.Kind
				}
			}
		}
	}
	for id, node := range ir.Nodes {
		if node == nil {
			return irError(CodeUnknownNode, "nodes."+id, "null node")
		}
		if err := ir.validateNode(id, node); err != nil {
			return err
		}
	}
	for i, slot := range ir.Slots {
		where := fmt.Sprintf("slots[%d]", i)
		if strings.TrimSpace(slot.Name) == "" {
			return irError(CodeMissingField, where+".name", "slot name is required")
		}
		if _, ok := ir.Components[slot.Component]; !ok {
			return irError(CodeUnknownComponent, where+".component", "component %q is not defined", slot.Component)
		}
		if !supportedSlot(slot.Name) {
			return irError(CodeLayout, where+".name", "slot %q has no native host", slot.Name)
		}
		if err := slot.validateOptions(where); err != nil {
			return err
		}
	}
	if err := ir.validateFactories(); err != nil {
		return err
	}
	if ir.Plugin.Root != "" {
		if _, ok := ir.Nodes[ir.Plugin.Root]; !ok {
			return irError(CodeUnknownNode, "plugin.root", "node %q is not defined", ir.Plugin.Root)
		}
	}
	return ir.checkCycles()
}

// officialSlotKinds and officialSlotScopes are the two declaration unions the
// child-slot specs are checked against: SlotKind (ui-slots/src/index.ts:101) and
// SlotScope (:104).
var officialSlotKinds = map[string]bool{"single": true, "list": true, "keyed": true, "chain": true, "hoc": true}

var officialSlotScopes = map[string]bool{"root": true, "session": true, "session-maybe": true}

// slotChildSpec is one decoded child declaration (official SlotSpec,
// ui-slots/src/index.ts:165-179).
type slotChildSpec struct {
	Kind   string `json:"kind"`
	Scope  string `json:"scope"`
	Inline bool   `json:"inline"`
	// Inject is the slot-level face the declaration binds (SlotSpec.inject):
	// a name array or the face object.
	Inject json.RawMessage `json:"inject"`
}

// isSlotLogicID reports whether id names a logic function (`eN` expression,
// `sN` chain selector, `aN` store action) the generated logic.js defines.
func isSlotLogicID(id string) bool {
	if len(id) < 2 || (id[0] != 'e' && id[0] != 's' && id[0] != 'a') {
		return false
	}
	for _, digit := range id[1:] {
		if digit < '0' || digit > '9' {
			return false
		}
	}
	return true
}

// slotOptionString decodes a member that is either a bare string or a one-key
// reference object ({"expr": …} / {"id": …} / {"namespace": …} / {"value": …}):
// the compiler emits the bare string, and the runtime's document reader accepts
// the reference form for hand-written documents.
func slotOptionString(raw json.RawMessage) (string, bool, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return "", false, nil
	}
	var text string
	if err := json.Unmarshal(raw, &text); err == nil {
		return text, true, nil
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(raw, &object); err != nil {
		return "", false, fmt.Errorf("must be a string or a one-key {expr|id|name|namespace|value} object")
	}
	for _, key := range []string{"expr", "id", "name", "namespace", "value"} {
		if nested, ok := object[key]; ok {
			if err := json.Unmarshal(nested, &text); err == nil {
				return text, true, nil
			}
		}
	}
	return "", false, fmt.Errorf("must be a string or a one-key {expr|id|name|namespace|value} object")
}

// validateOptions checks the registration option members of one ir.slots entry
// against the official slot contract (KindOptions + BaseOptions, official
// packages/client/ui-slots/src/index.ts:802-887). The IR keeps the option names
// the official register call uses; a value the native host cannot express is a
// load error naming slots[i].<field>, never an ignored member.
func (s SlotDecl) validateOptions(where string) error {
	if strings.TrimSpace(s.Key) != s.Key {
		return irError(CodeSlotOption, where+".key", "keyed dispatch key %q has surrounding whitespace", s.Key)
	}
	if strings.TrimSpace(s.KeyExpr) != "" && !isSlotLogicID(s.KeyExpr) {
		return irError(CodeSlotOption, where+".keyExpr", "keyExpr must be a logic expression id (eN), got %q", s.KeyExpr)
	}
	if strings.TrimSpace(s.LabelExpr) != "" && !isSlotLogicID(s.LabelExpr) {
		return irError(CodeSlotOption, where+".labelExpr", "labelExpr must be a logic expression id (eN), got %q", s.LabelExpr)
	}
	for _, field := range []struct {
		name  string
		raw   json.RawMessage
		id    bool
		empty string
	}{
		{name: "select", raw: s.Select, id: true, empty: "chain select needs a logic function id (official ChainSelect, ui-slots/src/index.ts:819-824)"},
		// store takes a declared store name, or a logic id the runtime evaluates
		// to one (store_seat.go resolveStoreName) — not only the id form.
		{name: "store", raw: s.Store, empty: "store seat names no store (official BaseOptions.store, ui-slots/src/index.ts:876-877)"},
		{name: "locale", raw: s.Locale, empty: "locale seat needs a dictionary namespace (official BaseOptions.locale, ui-slots/src/index.ts:884)"},
	} {
		text, present, err := slotOptionString(field.raw)
		if err != nil {
			return irError(CodeSlotOption, where+"."+field.name, "%s: %v", field.name, err)
		}
		if !present {
			continue
		}
		if strings.TrimSpace(text) == "" {
			return irError(CodeSlotOption, where+"."+field.name, "%s", field.empty)
		}
		if field.id && !isSlotLogicID(text) {
			return irError(CodeSlotOption, where+"."+field.name, "%s must be a logic function id (eN/sN), got %q", field.name, text)
		}
	}
	inject, err := s.InjectedFaceNames()
	if err != nil {
		return irError(CodeSlotOption, where+".inject", "%v", err)
	}
	for i, name := range inject {
		if strings.TrimSpace(name) == "" {
			return irError(CodeSlotOption, fmt.Sprintf("%s.inject[%d]", where, i), "injected face member needs a name")
		}
	}
	return s.validateChildren(where)
}

// validateChildren checks a children declaration: the official
// {slotName: {kind, scope, inline?}} table the compiler emits, or the runtime's
// documented list of slot names.
func (s SlotDecl) validateChildren(where string) error {
	if len(s.Children) == 0 || string(s.Children) == "null" {
		return nil
	}
	var table map[string]slotChildSpec
	if err := json.Unmarshal(s.Children, &table); err == nil {
		for _, name := range sortedStrings(keysOf(table)) {
			spec := table[name]
			at := where + ".children." + name
			if strings.TrimSpace(name) == "" {
				return irError(CodeSlotOption, where+".children", "child slot name must not be empty")
			}
			if spec.Kind == "" {
				return irError(CodeSlotKind, at+".kind", "child slot needs an official kind (single|list|keyed|chain|hoc)")
			}
			if !officialSlotKinds[spec.Kind] {
				return irError(CodeSlotKind, at+".kind", "child slot kind %q is not one of single, list, keyed, chain, hoc", spec.Kind)
			}
			if spec.Scope == "" {
				return irError(CodeSlotOption, at+".scope", "child slot needs an official scope (root|session|session-maybe)")
			}
			if !officialSlotScopes[spec.Scope] {
				return irError(CodeSlotOption, at+".scope", "child slot scope %q is not one of root, session, session-maybe", spec.Scope)
			}
			if _, err := slotInjectNames(spec.Inject); err != nil {
				return irError(CodeSlotOption, at+".inject", "%v", err)
			}
		}
		return nil
	}
	var list []string
	if err := json.Unmarshal(s.Children, &list); err != nil {
		return irError(CodeSlotOption, where+".children", "children must be {slotName: {kind, scope, inline?}} or a list of slot names")
	}
	for i, name := range list {
		if strings.TrimSpace(name) == "" {
			return irError(CodeSlotOption, fmt.Sprintf("%s.children[%d]", where, i), "child slot name must not be empty")
		}
	}
	return nil
}

// FactoryDecl is one Component Factory definition (official SlotFactoryDef,
// ui-slots/src/index.ts:149-157; the definition Component is the second argument
// of registerFactory, :769-774). A Factory definition is not a slot seat: the
// apply replay registers it (slot_factory.go factoryFromValue), and this
// declaration carries the part the replay cannot express — the declared spec of
// each local Component position (official RuntimeFactorySlots, :686-688; the
// erased definition field is StoredFactory.slots, :785).
type FactoryDecl struct {
	// Name is the declaration-merged factory name (the SlotFactoryMap key).
	Name string `json:"name"`
	// Component is the definition component id the apply replay registers.
	Component string `json:"component"`
	// Scope is the data scope every occurrence inherits (SlotFactoryDef.scope, :150).
	Scope string `json:"scope"`
	// Locale is the dictionary namespace (SlotFactoryDef.locale, :155); empty
	// means none.
	Locale string `json:"locale"`
	// Slots are the caller-selectable local Component positions by position name.
	Slots map[string]FactorySlotSpec `json:"slots"`
}

// FactorySlotSpec is the declared spec of one local Component position (official
// FactoryLocalSlotDef, ui-slots/src/index.ts:143-146): the scope the occurrence
// renders it in, plus the declaration's SlotSpec members (:165-174) when the
// registration states them. The slotsapi seat binds Scope; Kind, Inline and
// Inject stay declaration facts of the document.
type FactorySlotSpec struct {
	Scope  string   `json:"scope"`
	Kind   string   `json:"kind"`
	Inline bool     `json:"inline"`
	Inject []string `json:"inject"`
}

// LocalNames lists the declared local Component positions in a stable order.
func (d *FactoryDecl) LocalNames() []string {
	if d == nil {
		return nil
	}
	names := make([]string, 0, len(d.Slots))
	for name := range d.Slots {
		names = append(names, name)
	}
	return sortedStrings(names)
}

// LocalScope reports the declared scope of one local Component position.
func (d *FactoryDecl) LocalScope(local string) (string, bool) {
	if d == nil {
		return "", false
	}
	spec, ok := d.Slots[local]
	if !ok {
		return "", false
	}
	return spec.Scope, true
}

// Factory reports the IR declaration of one Component Factory definition.
func (ir *IR) Factory(name string) (*FactoryDecl, bool) {
	if ir == nil {
		return nil, false
	}
	for i := range ir.Factories {
		if ir.Factories[i].Name == name {
			return &ir.Factories[i], true
		}
	}
	return nil, false
}

// factoryDeclKeys and factorySlotSpecKeys are the members ir.factories accepts: a
// name outside them is a load error, never an ignored field.
var factoryDeclKeys = map[string]bool{"name": true, "component": true, "scope": true, "locale": true, "slots": true}

var factorySlotSpecKeys = map[string]bool{"scope": true, "kind": true, "inline": true, "inject": true}

// parseFactories decodes ir.factories. The table is decoded member by member so a
// field the runtime cannot place names its document path
// (`factories[i].slots.<local>`) instead of being dropped, matching the compiler's
// ir.ts validate().
func parseFactories(raw json.RawMessage) ([]FactoryDecl, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var entries []json.RawMessage
	if err := json.Unmarshal(raw, &entries); err != nil {
		return nil, irError(CodeSlotOption, "factories", "factories must be an array of factory declarations")
	}
	factories := make([]FactoryDecl, 0, len(entries))
	seen := make(map[string]bool, len(entries))
	for i, entry := range entries {
		where := fmt.Sprintf("factories[%d]", i)
		var members map[string]json.RawMessage
		if err := json.Unmarshal(entry, &members); err != nil {
			return nil, irError(CodeSlotOption, where, "a factory declaration must be an object")
		}
		for _, key := range sortedStrings(keysOf(members)) {
			if !factoryDeclKeys[key] {
				return nil, irError(CodeSlotOption, where, "unknown factory key %q (allowed: name, component, scope, locale, slots)", key)
			}
		}
		var doc struct {
			Name      string                                `json:"name"`
			Component string                                `json:"component"`
			Scope     string                                `json:"scope"`
			Locale    string                                `json:"locale"`
			Slots     map[string]map[string]json.RawMessage `json:"slots"`
		}
		if err := json.Unmarshal(entry, &doc); err != nil {
			return nil, irError(CodeSlotOption, where, "%v", err)
		}
		decl := FactoryDecl{
			Name:      strings.TrimSpace(doc.Name),
			Component: strings.TrimSpace(doc.Component),
			Scope:     strings.TrimSpace(doc.Scope),
			Locale:    strings.TrimSpace(doc.Locale),
		}
		if decl.Name == "" {
			return nil, irError(CodeMissingField, where+".name", "a factory declaration needs a non-empty name")
		}
		if seen[decl.Name] {
			return nil, irError(CodeSlotOption, where+".name", "factory %q is declared twice", decl.Name)
		}
		seen[decl.Name] = true
		if decl.Component == "" {
			return nil, irError(CodeMissingField, where+".component", "a factory declaration needs the definition component id")
		}
		if decl.Scope == "" {
			return nil, irError(CodeMissingField, where+".scope", "a factory declaration needs an official scope (root|session|session-maybe)")
		}
		if !officialSlotScopes[decl.Scope] {
			return nil, irError(CodeSlotOption, where+".scope", "factory scope %q is not one of root, session, session-maybe", decl.Scope)
		}
		if len(doc.Slots) > 0 {
			decl.Slots = make(map[string]FactorySlotSpec, len(doc.Slots))
			for _, local := range sortedStrings(keysOf(doc.Slots)) {
				at := where + ".slots." + local
				if local == "" {
					return nil, irError(CodeSlotOption, where+".slots", "local position names must be non-empty")
				}
				var spec FactorySlotSpec
				for _, key := range sortedStrings(keysOf(doc.Slots[local])) {
					if !factorySlotSpecKeys[key] {
						return nil, irError(CodeSlotOption, at, "unknown local position key %q (allowed: scope, kind, inline, inject)", key)
					}
				}
				if err := json.Unmarshal(doc.Slots[local]["scope"], &spec.Scope); err != nil || spec.Scope == "" {
					return nil, irError(CodeMissingField, at+".scope", "a local position needs an official scope (root|session|session-maybe)")
				}
				if !officialSlotScopes[spec.Scope] {
					return nil, irError(CodeSlotOption, at+".scope", "local position scope %q is not one of root, session, session-maybe", spec.Scope)
				}
				if rawKind, ok := doc.Slots[local]["kind"]; ok {
					if err := json.Unmarshal(rawKind, &spec.Kind); err != nil {
						return nil, irError(CodeSlotKind, at+".kind", "a local position kind must be a string")
					}
					if !officialSlotKinds[spec.Kind] {
						return nil, irError(CodeSlotKind, at+".kind", "local position kind %q is not one of single, list, keyed, chain, hoc", spec.Kind)
					}
				}
				if rawInline, ok := doc.Slots[local]["inline"]; ok {
					if err := json.Unmarshal(rawInline, &spec.Inline); err != nil {
						return nil, irError(CodeSlotOption, at+".inline", "local position inline must be a boolean")
					}
				}
				if rawInject, ok := doc.Slots[local]["inject"]; ok {
					if err := json.Unmarshal(rawInject, &spec.Inject); err != nil {
						return nil, irError(CodeSlotOption, at+".inject", "local position inject must be an array of face member names")
					}
					for j, name := range spec.Inject {
						if strings.TrimSpace(name) == "" {
							return nil, irError(CodeSlotOption, fmt.Sprintf("%s.inject[%d]", at, j), "injected face member needs a name")
						}
					}
				}
				decl.Slots[local] = spec
			}
		}
		factories = append(factories, decl)
	}
	return factories, nil
}

// validateFactories checks one ir.factories table against the document: the
// definition component exists, and a local position the runtime's official
// SlotFactoryMap table knows (slot_contract.go officialFactoryLocalSlots) keeps
// the scope that declaration gives it.
func (ir *IR) validateFactories() error {
	for i := range ir.Factories {
		decl := &ir.Factories[i]
		where := fmt.Sprintf("factories[%d]", i)
		if _, ok := ir.Components[decl.Component]; !ok {
			return irError(CodeUnknownComponent, where+".component", "component %q is not defined", decl.Component)
		}
		for _, local := range decl.LocalNames() {
			spec := decl.Slots[local]
			if official, known := officialFactoryLocalSlot(decl.Name, local); known && string(official.Scope) != spec.Scope {
				return irError(CodeSlotOption, where+".slots."+local+".scope",
					"factory %q local position %q declares scope %q; the official SlotFactoryMap scopes it %q",
					decl.Name, local, spec.Scope, string(official.Scope))
			}
		}
	}
	return nil
}

// validateLocaleDictionaries checks the shape of the document-level locale
// tables: namespace -> (language -> {key: text}) or the flat key -> text
// shorthand (official ctx.locale.register(ns, dicts),
// packages/client/locale/src/client/index.ts:379-421). Text values must be
// strings with their `{name}` placeholders intact; the runtime interpolates
// them. An empty table is a load error rather than a silent no-op.
func validateLocaleDictionaries(raw json.RawMessage, path string) error {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var namespaces map[string]json.RawMessage
	if err := json.Unmarshal(raw, &namespaces); err != nil {
		return irError(CodeSlotOption, path, "must be an object namespace -> dictionaries")
	}
	if len(namespaces) == 0 {
		return irError(CodeSlotOption, path, "an empty locale table is not a declaration")
	}
	for _, name := range sortedStrings(keysOf(namespaces)) {
		at := path + "." + strings.TrimSpace(name)
		if strings.TrimSpace(name) == "" {
			return irError(CodeSlotOption, path, "locale namespace names must be non-empty")
		}
		var dict map[string]json.RawMessage
		if err := json.Unmarshal(namespaces[name], &dict); err != nil {
			return irError(CodeSlotOption, at, "a locale namespace must be an object (language -> {key: text} or key -> text)")
		}
		if len(dict) == 0 {
			return irError(CodeSlotOption, at, "an empty dictionary is not a declaration")
		}
		for _, key := range sortedStrings(keysOf(dict)) {
			if strings.TrimSpace(key) == "" {
				return irError(CodeSlotOption, at, "dictionary keys must be non-empty")
			}
			var text string
			if err := json.Unmarshal(dict[key], &text); err == nil {
				continue
			}
			var translations map[string]json.RawMessage
			if err := json.Unmarshal(dict[key], &translations); err != nil {
				return irError(CodeSlotOption, at+"."+key, "a dictionary entry must be a translation string or a language -> {key: text} object")
			}
			for _, inner := range sortedStrings(keysOf(translations)) {
				var translated string
				if err := json.Unmarshal(translations[inner], &translated); err != nil {
					return irError(CodeSlotOption, at+"."+key+"."+inner, "translated text must be a string")
				}
			}
		}
	}
	return nil
}

func keysOf[T any](table map[string]T) []string {
	names := make([]string, 0, len(table))
	for name := range table {
		names = append(names, name)
	}
	return names
}

// ShadowMergeNotes returns one informational line per style whose boxShadow
// declaration listed more than one layer, e.g.
//
//	styles.s0.boxShadow: 3 layers merged into 2 shadows
//
// A merged declaration is not a problem: the document loads and paints, so the
// notes belong beside a plugin's details rather than in Runtime.Problems()
// (which reports failures). They give a coverage report the same numbers as
// RejectedShadowLayers, per style.
func (ir *IR) ShadowMergeNotes() []string {
	ids := make([]string, 0)
	for id, style := range ir.Styles {
		if style != nil && style.ShadowLayers > 1 && style.ShadowCount > 0 {
			ids = append(ids, id)
		}
	}
	notes := make([]string, 0, len(ids))
	for _, id := range sortedStrings(ids) {
		style := ir.Styles[id]
		noun := "shadows"
		if style.ShadowCount == 1 {
			noun = "shadow"
		}
		notes = append(notes, fmt.Sprintf("styles.%s.boxShadow: %d layers merged into %d %s", id, style.ShadowLayers, style.ShadowCount, noun))
	}
	return notes
}

func (ir *IR) validateNode(id string, node *Node) error {
	where := "nodes." + id
	switch node.Kind {
	case KindElement:
		if node.Tag == "" {
			return irError(CodeMissingField, where+".tag", "element node needs a tag")
		}
		if !htmlTags[node.Tag] && !primitiveRegistered(node.Tag) {
			return irError(CodeUnknownTag, where+".tag", "tag %q is not in the whitelist and no primitive renders it", node.Tag)
		}
		if err := validateElementRef(where, node); err != nil {
			return err
		}
	case KindText:
		// An empty text node renders nothing: the compiler emits one for a
		// conditional branch that only exists to be the empty case.
	case KindComponent:
		if _, ok := ir.Components[node.Ref]; !ok && !primitiveRegistered(node.Ref) {
			return irError(CodeUnknownComponent, where+".ref", "component %q is neither a component nor a registered primitive", node.Ref)
		}
		if node.RefCallback != "" && !isHandlerID(node.RefCallback) {
			return irError(CodeInvalidRef, where+".refCallback", "refCallback must be a handler id like h1")
		}
	case KindSVGUse:
		if strings.TrimSpace(node.Icon) == "" {
			return irError(CodeMissingField, where+".icon", "svgUse node needs an icon name")
		}
	case KindConditional, KindSessionArea:
		if node.Expr == "" {
			return irError(CodeMissingField, where+".expr", "conditional node needs an expression")
		}
		if len(node.Children) == 0 || len(node.Children) > 2 {
			return irError(CodeMissingField, where+".children", "conditional node needs one or two children")
		}
	case KindList:
		if node.Expr == "" {
			return irError(CodeMissingField, where+".expr", "list node needs an expression")
		}
		if len(node.Children) != 1 {
			return irError(CodeMissingField, where+".children", "list node needs exactly one child template")
		}
	case KindSlot:
		if strings.TrimSpace(node.Name) == "" {
			return irError(CodeMissingField, where+".name", "slot node needs a non-empty slot name")
		}
		if node.EntryKey != "" && strings.TrimSpace(node.EntryKey) != node.EntryKey {
			return irError(CodeSlotOption, where+".entryKey", "dispatch key %q has surrounding whitespace", node.EntryKey)
		}
	case KindChildren:
		if len(node.Children) > 0 || node.Style != "" || len(node.Events) > 0 || len(node.Props) > 0 || len(node.Spreads) > 0 {
			return irError(CodeInvalidProp, where, "a children node renders the injected children and carries nothing else")
		}
	case KindPortal:
		if node.Target != "body" {
			return irError(CodeInvalidProp, where+".target", "portal target must be body")
		}
		if len(node.Children) == 0 || node.Style != "" || len(node.Events) != 0 || len(node.Props) != 0 || len(node.Spreads) != 0 {
			return irError(CodeInvalidProp, where, "a portal needs children and carries no box, events or props")
		}
	case KindFragment:
		if len(node.Children) == 0 {
			return irError(CodeMissingField, where+".children", "fragment node needs at least one child")
		}
		if node.Style != "" {
			return irError(CodeInvalidProp, where+".style", "a fragment has no box; put the style on one of its children")
		}
		if len(node.Events) > 0 {
			return irError(CodeInvalidProp, where+".events", "a fragment has no control to dispatch events; put them on a child")
		}
		if len(node.Props) > 0 || len(node.Spreads) > 0 {
			return irError(CodeInvalidProp, where+".props", "a fragment has no control to take props; put them on a child")
		}
	default:
		return irError(CodeUnknownKind, where+".kind", "unknown node kind %q", node.Kind)
	}
	if node.Kind != KindElement && !(node.Kind == KindComponent && primitiveRegistered(node.Ref)) && (node.AnchorNameExpr != "" || node.PositionAnchorExpr != "") {
		return irError(CodeInvalidProp, where, "dynamic anchors belong to element controls")
	}
	if node.Kind != KindPortal && node.Target != "" {
		return irError(CodeInvalidProp, where+".target", "target belongs to a portal")
	}
	if node.KeyExpr != "" {
		if node.Key != "" {
			return irError(CodeInvalidProp, where+".keyExpr", "a node carries key or keyExpr, never both")
		}
		if !isExpressionID(node.KeyExpr) {
			return irError(CodeInvalidProp, where+".keyExpr", "keyExpr must be an expression id like e1, got %q", node.KeyExpr)
		}
		switch node.Kind {
		case KindElement, KindComponent, KindSVGUse, KindSlot:
		default:
			return irError(CodeInvalidProp, where+".keyExpr", "keyExpr belongs to a keyed element, component, svgUse or slot node, not a %s", node.Kind)
		}
	}
	// Only an element node becomes a native control, so only it can name a
	// handle or a callback ref. A component node's ref is the component's
	// name, so the handle rules apply to every other kind.
	if node.Kind != KindElement && !(node.Kind == KindComponent && primitiveRegistered(node.Ref)) && strings.TrimSpace(node.RefCallback) != "" {
		return irError(CodeInvalidRef, where+".refCallback", "a %s node has no native control to hand to a callback ref; put the ref on the element it renders", node.Kind)
	}
	if node.Kind != KindElement && node.Kind != KindComponent && strings.TrimSpace(node.Ref) != "" {
		return irError(CodeInvalidRef, where+".ref", "a %s node has no native control to name; put the ref on the element it renders", node.Kind)
	}
	if node.Style != "" {
		if _, ok := ir.Styles[node.Style]; !ok {
			return irError(CodeUnknownStyle, where+".style", "style %q is not defined", node.Style)
		}
	}
	for name, handler := range node.Events {
		if !supportedEvent(name) {
			return irError(CodeUnknownEvent, where+".events."+name, "event %q is not dispatched by the runtime", name)
		}
		if strings.TrimSpace(handler) == "" {
			return irError(CodeMissingField, where+".events."+name, "event needs a logic handler id")
		}
	}
	for _, name := range sortedPropNames(node.Props) {
		value := node.Props[name]
		if expr, ok := exprReference(value); ok {
			if expr == "" {
				return irError(CodeMissingField, where+".props."+name, "expression reference needs a function id")
			}
			continue
		}
		if object, ok := value.(map[string]any); ok {
			if _, hasNode := object["node"]; hasNode {
				reference, valid := nodePropReference(value)
				if !valid {
					return irError(CodeInvalidProp, where+".props."+name, `a node prop must be exactly {"node": "<node id>"}`)
				}
				if _, exists := ir.Nodes[reference.Node]; !exists {
					return irError(CodeUnknownNode, where+".props."+name, "node %q is not defined", reference.Node)
				}
			}
		}
		// Only a component's props carry the recursive grammar: a nested
		// {node} names a native element the component asks the runtime to
		// build when it reads the prop. Element props keep the flat grammar,
		// so a nested marker there stays plain data.
		if node.Kind == KindComponent {
			if err := ir.validatePropValue(value, where+".props."+name, 0); err != nil {
				return err
			}
		}
	}
	for i, expr := range node.Spreads {
		if strings.TrimSpace(expr) == "" {
			return irError(CodeMissingField, fmt.Sprintf("%s.spreads[%d]", where, i), "spread reference needs a function id")
		}
	}
	for i, child := range node.Children {
		if _, ok := ir.Nodes[child]; !ok {
			return irError(CodeUnknownNode, fmt.Sprintf("%s.children[%d]", where, i), "node %q is not defined", child)
		}
	}
	return nil
}

// validatePropValue checks one component prop value at any depth. The value
// grammar is recursive: a one-key {"node": "rN"} names a node the document must
// define, a one-key {"expr": "eN"} names a logic function, arrays keep their
// order, and every other value is plain data. The path names the exact slot the
// problem sits in, e.g. nodes.r7.props.help.content.
func (ir *IR) validatePropValue(value any, path string, depth int) error {
	if depth > maxPropDepth {
		return irError(CodeInvalidProp, path, "prop value nests more than %d levels deep", maxPropDepth)
	}
	switch typed := value.(type) {
	case map[string]any:
		if _, hasNode := typed["node"]; hasNode {
			reference, valid := nodePropReference(typed)
			if !valid {
				return irError(CodeInvalidProp, path, `a node prop must be exactly {"node": "<node id>"}`)
			}
			if _, exists := ir.Nodes[reference.Node]; !exists {
				return irError(CodeUnknownNode, path, "node %q is not defined", reference.Node)
			}
			return nil
		}
		if expr, ok := exprReference(typed); ok {
			if expr == "" {
				return irError(CodeMissingField, path, "expression reference needs a function id")
			}
			return nil
		}
		for _, key := range sortedMapKeys(typed) {
			if err := ir.validatePropValue(typed[key], path+"."+key, depth+1); err != nil {
				return err
			}
		}
	case []any:
		for i, item := range typed {
			if err := ir.validatePropValue(item, fmt.Sprintf("%s[%d]", path, i), depth+1); err != nil {
				return err
			}
		}
	}
	return nil
}

// sortedMapKeys lists a prop object's keys in a stable order, so the first
// reported problem never depends on map iteration.
func sortedMapKeys(values map[string]any) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	return sortedStrings(keys)
}

// validateElementRef checks the ref fields of the one node kind that becomes a
// native control: an element carries a handle id or a callback-ref handler, and
// never both, because both would ask the same control for two owners.
func validateElementRef(where string, node *Node) error {
	ref := strings.TrimSpace(node.Ref)
	callback := strings.TrimSpace(node.RefCallback)
	if ref != "" && callback != "" {
		return irError(CodeInvalidRef, where, "an element node carries ref or refCallback, never both")
	}
	if callback != "" && !isHandlerID(callback) {
		return irError(CodeInvalidRef, where+".refCallback", "refCallback must be a handler id like h1, got %q", node.RefCallback)
	}
	return nil
}

// isExpressionID reports whether id is shaped like the logic expression ids the
// compiler emits: an e followed by digits (`e7`).
func isExpressionID(id string) bool {
	if len(id) < 2 || id[0] != 'e' {
		return false
	}
	for i := 1; i < len(id); i++ {
		if id[i] < '0' || id[i] > '9' {
			return false
		}
	}
	return true
}

// isHandlerID reports whether id is shaped like the logic handler ids the
// compiler emits: an h followed by digits (`h7`).
func isHandlerID(id string) bool {
	if len(id) < 2 || id[0] != 'h' {
		return false
	}
	for i := 1; i < len(id); i++ {
		if id[i] < '0' || id[i] > '9' {
			return false
		}
	}
	return true
}

// validateRefValues checks the two ref fields where the document itself is
// visible: the decoded Node cannot tell `"ref": ""` from no ref at all, and a
// blank or non-string id is a compiler bug the plugin panel should name.
func validateRefValues(data []byte) error {
	var document struct {
		Nodes map[string]map[string]json.RawMessage `json:"nodes"`
	}
	if err := json.Unmarshal(data, &document); err != nil {
		return irError(CodeInvalidJSON, "", "%v", err)
	}
	ids := make([]string, 0, len(document.Nodes))
	for id := range document.Nodes {
		ids = append(ids, id)
	}
	for _, id := range sortedStrings(ids) {
		fields := document.Nodes[id]
		for _, name := range []string{"ref", "refCallback"} {
			raw, ok := fields[name]
			if !ok {
				continue
			}
			var value string
			if err := json.Unmarshal(raw, &value); err != nil {
				return irError(CodeInvalidRef, "nodes."+id+"."+name, "%s must be a string, got %s", name, compactJSON(raw))
			}
			if strings.TrimSpace(value) == "" {
				return irError(CodeInvalidRef, "nodes."+id+"."+name, "%s must be a non-empty id", name)
			}
		}
	}
	return nil
}

// compactJSON shows one small raw value in a diagnostic without spilling a
// whole subtree into the message.
func compactJSON(raw json.RawMessage) string {
	text := strings.TrimSpace(string(raw))
	if len(text) > 40 {
		return text[:40] + "..."
	}
	return text
}

// checkCycles rejects a document whose components or nodes nest into themselves:
// materializing one would never finish.
func (ir *IR) checkCycles() error {
	const (
		visiting = 1
		done     = 2
	)
	state := make(map[string]int, len(ir.Nodes))
	var walk func(nodeID, path string) error
	walk = func(nodeID, path string) error {
		if state[nodeID] == done {
			return nil
		}
		if state[nodeID] == visiting {
			return irError(CodeCycle, path, "node %q is already being rendered", nodeID)
		}
		state[nodeID] = visiting
		node := ir.Nodes[nodeID]
		if node != nil {
			for _, child := range node.Children {
				if err := walk(child, path+" -> "+child); err != nil {
					return err
				}
			}
			// A node-valued prop is materialized as a subtree when a primitive
			// reads it, so it nests like a child and can close the same cycles.
			for _, name := range sortedPropNames(node.Props) {
				if reference, ok := nodePropReference(node.Props[name]); ok {
					if err := walk(reference.Node, path+" -> props."+name+" -> "+reference.Node); err != nil {
						return err
					}
				}
			}
			if node.Kind == KindComponent {
				component := ir.Components[node.Ref]
				if component != nil {
					if err := walk(component.Render, path+" -> components."+node.Ref); err != nil {
						return err
					}
				}
			}
		}
		state[nodeID] = done
		return nil
	}
	roots := make([]string, 0, len(ir.Slots)+1)
	if ir.Plugin.Root != "" {
		roots = append(roots, ir.Plugin.Root)
	}
	for _, slot := range ir.Slots {
		if component, ok := ir.Components[slot.Component]; ok {
			roots = append(roots, component.Render)
		}
	}
	for _, root := range roots {
		if err := walk(root, root); err != nil {
			return err
		}
	}
	return nil
}

// RootNode returns the node a host renders for the plugin itself: the declared
// root, else the first slot's component entry node.
func (ir *IR) RootNode() (string, error) {
	if ir.Plugin.Root != "" {
		return ir.Plugin.Root, nil
	}
	for _, slot := range ir.Slots {
		if component, ok := ir.Components[slot.Component]; ok {
			return component.Render, nil
		}
	}
	return "", irError(CodeNoRoot, "plugin.root", "plugin renders no root node")
}

// RootComponent returns the component a host renders for the plugin's own page,
// or "" when the root node is not a component entry. Component state slots are
// scoped by this id.
func (ir *IR) RootComponent() string {
	if ir.Plugin.Root != "" {
		for id, component := range ir.Components {
			if component.Render == ir.Plugin.Root {
				return id
			}
		}
		return ""
	}
	if len(ir.Slots) > 0 {
		return ir.Slots[0].Component
	}
	return ""
}

// ComponentOf returns the component whose entry node is nodeID, if any.
func (ir *IR) ComponentOf(nodeID string) string {
	for id, component := range ir.Components {
		if component.Render == nodeID {
			return id
		}
	}
	return ""
}

func supportedEvent(name string) bool {
	switch name {
	case EventClick, EventChange, EventKeyDown, EventKeyUpCapture, EventCompositionStartCapture, EventCompositionEndCapture, EventFocus, EventBlur,
		EventPointerEnter, EventPointerLeave, EventDiscard, EventDone:
		return true
	}
	return false
}

// normalizeJSONValue turns json.Number into int64/float64 so values handed to
// the logic engine or a primitive are plain JavaScript-compatible numbers.
func normalizeJSONValue(value any) any {
	switch typed := value.(type) {
	case json.Number:
		if integer, err := typed.Int64(); err == nil {
			return integer
		}
		if number, err := typed.Float64(); err == nil {
			return number
		}
		return typed.String()
	case map[string]any:
		for key, item := range typed {
			typed[key] = normalizeJSONValue(item)
		}
		return typed
	case []any:
		for i, item := range typed {
			typed[i] = normalizeJSONValue(item)
		}
		return typed
	}
	return value
}

// normalizeNodeValues walks the document once after decoding so every `any`
// field holds a JSON-native number instead of json.Number.
func (ir *IR) normalizeNodeValues() {
	for _, node := range ir.Nodes {
		if node == nil {
			continue
		}
		for key, value := range node.Props {
			node.Props[key] = normalizeJSONValue(value)
		}
	}
	for _, component := range ir.Components {
		if component == nil {
			continue
		}
		for i := range component.Hooks {
			component.Hooks[i].Init = normalizeJSONValue(component.Hooks[i].Init)
		}
	}
}
