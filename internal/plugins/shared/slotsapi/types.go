package slotsapi

import "sort"

// SlotKind is a slot's cardinality.
type SlotKind string

const (
	// KindSingle is one occupant per cell: the priority winner renders.
	KindSingle SlotKind = "single"
	// KindList is an ordered list: cells are addressed by ID and ordered by
	// Order, then registration sequence.
	KindList SlotKind = "list"
	// KindKeyed dispatches one cell per entry key supplied by the owner.
	KindKeyed SlotKind = "keyed"
	// KindChain elects one entry by its Select function.
	KindChain SlotKind = "chain"
	// KindHoc nests wrapper layers around the owner's rendered content.
	KindHoc SlotKind = "hoc"
)

// Valid reports whether k is one of the five declared cardinalities.
func (k SlotKind) Valid() bool {
	switch k {
	case KindSingle, KindList, KindKeyed, KindChain, KindHoc:
		return true
	}
	return false
}

// SlotScope is a slot's data scope.
type SlotScope string

const (
	// ScopeRoot is global data with one store instance.
	ScopeRoot SlotScope = "root"
	// ScopeSessionMaybe inherits the surrounding Session binding but renders
	// without one, so Session values are optional.
	ScopeSessionMaybe SlotScope = "session-maybe"
	// ScopeSession requires a resolved Session binding.
	ScopeSession SlotScope = "session"
)

// Valid reports whether s is one of the three declared scopes.
func (s SlotScope) Valid() bool {
	switch s {
	case ScopeRoot, ScopeSessionMaybe, ScopeSession:
		return true
	}
	return false
}

// SlotEntryDef is one SlotMap row: the compile-time declaration of a slot key.
// In TypeScript a package declaration-merges the row into SlotMap; in Go the
// host composes a SlotMap value and turns it into a children declaration with
// SlotMap.Children.
type SlotEntryDef struct {
	// Kind is the slot cardinality.
	Kind SlotKind
	// Scope is the slot data scope.
	Scope SlotScope
	// Inline renders span anchors and inline error placeholders instead of
	// block wrappers.
	Inline bool
	// Owner describes the owner props share the parent passes at its render
	// call site. Go has no prop types here; the value is the face's type
	// description for consumers that need it.
	Owner any
	// KeyProps optionally describes the per-key prop table of a keyed slot.
	KeyProps map[string]any
	// HookContext optionally describes the opaque per-render occurrence context
	// carried by one render call.
	HookContext any
	// Inject optionally describes the slot-level inject face every occupant
	// receives (see SlotInject).
	Inject any
}

// SlotSpec is the runtime dispatch spec recorded by a children declaration.
type SlotSpec struct {
	// Kind is the declared cardinality.
	Kind SlotKind
	// Scope is the declared data scope.
	Scope SlotScope
	// Inline is the declared inline rendering flag.
	Inline bool
	// Inject is the optional slot-level inject face shared by every occupant.
	Inject any
}

// ChildDecl declares one child slot inside a parent registration's children
// table.
type ChildDecl struct {
	// Name is the child slot key.
	Name string
	// Spec is the runtime dispatch spec recorded for the key.
	Spec SlotSpec
}

// ChildrenDecl is a registration's ordered children declaration table. The
// order is the declaration and notification order; a slice (not a map) keeps it
// deterministic because Go map iteration is randomized. The keys of this table
// are exactly the slot keys the registering entry may render.
type ChildrenDecl []ChildDecl

// Lookup reports the declared spec for one child key.
func (c ChildrenDecl) Lookup(name string) (SlotSpec, bool) {
	for _, child := range c {
		if child.Name == name {
			return child.Spec, true
		}
	}
	return SlotSpec{}, false
}

// Names returns the declared child keys in declaration order.
func (c ChildrenDecl) Names() []string {
	names := make([]string, len(c))
	for index, child := range c {
		names[index] = child.Name
	}
	return names
}

func (c ChildrenDecl) clone() ChildrenDecl {
	if len(c) == 0 {
		return nil
	}
	return append(ChildrenDecl(nil), c...)
}

// SlotMap is an owner-declared slot contract table. TypeScript declaration
// merging makes SlotMap compile-time only; this Go value is the same table at
// runtime, and Children turns it into the children declaration one registration
// carries (the parent owns and thereby authorizes those keys).
type SlotMap map[string]SlotEntryDef

// Children returns the ordered children declaration for the map, sorted by slot
// name so declaration order does not depend on Go map iteration. Only the
// dispatch fields (kind, scope, inline, slot-level inject) carry into a
// SlotSpec; Owner, KeyProps, and HookContext remain type descriptions.
func (m SlotMap) Children() ChildrenDecl {
	names := make([]string, 0, len(m))
	for name := range m {
		names = append(names, name)
	}
	sort.Strings(names)
	children := make(ChildrenDecl, 0, len(names))
	for _, name := range names {
		entry := m[name]
		children = append(children, ChildDecl{
			Name: name,
			Spec: SlotSpec{
				Kind:   entry.Kind,
				Scope:  entry.Scope,
				Inline: entry.Inline,
				Inject: entry.Inject,
			},
		})
	}
	return children
}

// FactoryLocalSlotDef declares one caller-selected Component position inside a
// reusable Factory.
type FactoryLocalSlotDef struct {
	// Scope is the local occurrence's data scope.
	Scope SlotScope
	// Props describes the local input props share.
	Props any
}

// SlotLabel is a list-entry display label: a plain string, or a thunk resolved
// per read so registration-time text follows the active locale. The zero value
// is an absent label; construct one with StaticLabel or DynamicLabel.
type SlotLabel struct {
	text  string
	thunk func() string
	set   bool
}

// StaticLabel returns a label that always resolves to text.
func StaticLabel(text string) SlotLabel {
	return SlotLabel{text: text, set: true}
}

// DynamicLabel returns a label resolved by fn on every read. A nil fn yields an
// absent label.
func DynamicLabel(fn func() string) SlotLabel {
	if fn == nil {
		return SlotLabel{}
	}
	return SlotLabel{thunk: fn, set: true}
}

// Resolve returns the label's current display text, or "" when the label is
// absent.
func (l SlotLabel) Resolve() string {
	if l.thunk != nil {
		return l.thunk()
	}
	return l.text
}

// Dynamic reports whether the label re-resolves on every read.
func (l SlotLabel) Dynamic() bool {
	return l.thunk != nil
}

// IsSet reports whether this label was constructed (an absent label stays
// unset, and its Resolve is "").
func (l SlotLabel) IsSet() bool {
	return l.set
}

// ResolveSlotLabel resolves an optional label: the current text and whether a
// label was declared.
func ResolveSlotLabel(label *SlotLabel) (string, bool) {
	if label == nil {
		return "", false
	}
	return label.Resolve(), true
}

// SelectFunc is one chain entry's routing selector. It must be pure: it runs at
// render time over the owner props and returns the matched value; ok=false
// declines and passes routing to the next entry. The first non-declining result
// in priority order elects its entry.
type SelectFunc func(owner any) (matched any, ok bool)

// InjectResult is the plain record an inject factory returns. The reserved
// keys "hooks" and "keyedHooks" carry bare observable compartments; every other
// member passes through to the component unchanged.
type InjectResult map[string]any

// InjectContext is the declaration-derived input of an inject factory. Which
// fields are present follows the registration's scope and store declaration:
// session scopes add the Session id, a declared store adds the baked actions.
type InjectContext struct {
	// SessionID is the bound Session id for session and session-maybe slots.
	SessionID string
	// HasSession reports whether SessionID is bound. A session-maybe slot can
	// run without a binding; a session slot always has one.
	HasSession bool
	// Actions is the baked write set of the declared store, if any.
	Actions BakedActions
	// HasActions reports whether the registration declared a store.
	HasActions bool
}

// InjectFunc is a registrant's business face factory. It runs in the plugin's
// apply world and returns only plain data, callbacks, and the reserved
// observable compartments.
type InjectFunc func(InjectContext) (InjectResult, error)

// RegisterOptions is one ordinary slot registration.
type RegisterOptions struct {
	// Name is the target slot key (the entry contributes into this slot).
	Name string
	// Key is the keyed dispatch key; required for KindKeyed, optional (wildcard)
	// for KindHoc. nil means omitted.
	Key *string
	// ID is the list/hoc cell id; required for KindList and KindHoc.
	ID *string
	// Order refines equal priorities for list display and hoc nesting.
	Order *int
	// Label is the optional list-entry display label.
	Label *SlotLabel
	// Priority is the cell shadowing rank (ascending, default 0). A second
	// registration at an occupied cell's exact priority fails.
	Priority *int
	// Select is the chain routing selector; required for KindChain.
	Select SelectFunc
	// Children declares the child slots this entry owns and may render.
	Children ChildrenDecl
	// Store declares the shared store handle or exclusive store factory seat.
	Store StoreDecl
	// Inject is the registrant business-face factory.
	Inject InjectFunc
	// Locale names the dictionary namespace of this entry's copy; "" means no
	// locale seat.
	Locale string
	// Registrant is a diagnostics label for who registered.
	Registrant string
	// Module names the Loader entry that registered, when known.
	Module string
}

// RegisterFactoryOptions is one reusable Factory definition registration.
type RegisterFactoryOptions struct {
	// Name is the declaration-merged factory name.
	Name string
	// Scope is the data scope every occurrence inherits from its render
	// position.
	Scope SlotScope
	// Children declares ordinary global child slots the factory owns.
	Children ChildrenDecl
	// Store declares the factory's store seat: a shared handle or a factory the
	// framework calls per occurrence.
	Store StoreDecl
	// Inject is the factory's business-face factory.
	Inject InjectFunc
	// Locale names the factory's dictionary namespace; "" means none.
	Locale string
	// Slots declares the caller-selectable local Component positions, keyed by
	// local name.
	Slots map[string]FactoryLocalSlotDef
	// Registrant is a diagnostics label for who registered the definition.
	Registrant string
}

// Ptr returns a pointer to v, for the optional RegisterOptions fields.
func Ptr[T any](v T) *T {
	return &v
}
