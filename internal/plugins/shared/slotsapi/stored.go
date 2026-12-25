package slotsapi

// StoredEntry is one live registration, as recorded by the registry and read by
// the render machinery. Its fields are read-only for consumers; mutate the
// registry through Register and the returned disposer.
type StoredEntry struct {
	// Component is the registered component value. This package does not
	// interpret it; the Go renderer does.
	Component any
	// Key is the keyed dispatch key (keyed slots) or the optional wildcard/
	// exact layer key (hoc slots).
	Key *string
	// ID is the list/hoc cell id.
	ID *string
	// Order refines equal priorities for list display and hoc nesting.
	Order *int
	// Label is the optional list-entry display label.
	Label *SlotLabel
	// Priority is the effective cell shadowing rank (0 when omitted).
	Priority int
	// Select is the chain routing selector (chain entries only).
	Select SelectFunc
	// Inject is the registrant business-face factory.
	Inject InjectFunc
	// Children is this entry's children declaration: exactly the keys it may
	// render.
	Children ChildrenDecl
	// Store is the declared store seat.
	Store StoreDecl
	// Locale is the declared dictionary namespace ("" for none).
	Locale string
	// Registrant is the diagnostics label of who registered.
	Registrant string
	// Module is the Loader entry name that registered, when known.
	Module string

	registry *Registry
	sequence uint64
}

// IsLive reports whether this entry is still on some slot's ledger.
func (e *StoredEntry) IsLive() bool {
	if e == nil || e.registry == nil {
		return false
	}
	return e.registry.IsLive(e)
}

// KeyValue returns the keyed dispatch key and whether it was declared.
func (e *StoredEntry) KeyValue() (string, bool) {
	if e == nil || e.Key == nil {
		return "", false
	}
	return *e.Key, true
}

// IDValue returns the list/hoc cell id and whether it was declared.
func (e *StoredEntry) IDValue() (string, bool) {
	if e == nil || e.ID == nil {
		return "", false
	}
	return *e.ID, true
}

// OrderValue returns the effective order: the declared order, or 0 when omitted.
func (e *StoredEntry) OrderValue() int {
	if e == nil || e.Order == nil {
		return 0
	}
	return *e.Order
}

// LabelValue resolves the entry's label at read time.
func (e *StoredEntry) LabelValue() (string, bool) {
	if e == nil {
		return "", false
	}
	return ResolveSlotLabel(e.Label)
}

// StoredFactory is one live reusable Factory definition, as recorded by the
// registry.
type StoredFactory struct {
	// Name is the factory name.
	Name string
	// Component is the definition Component value. This package does not
	// interpret it.
	Component any
	// Scope is the data scope every occurrence inherits from its render
	// position.
	Scope SlotScope
	// Children is the factory's ordinary global child-slot declaration.
	Children ChildrenDecl
	// Store is the declared store seat.
	Store StoreDecl
	// Inject is the factory business-face factory.
	Inject InjectFunc
	// Locale is the declared dictionary namespace ("" for none).
	Locale string
	// Slots declares the caller-selectable local Component positions.
	Slots map[string]FactoryLocalSlotDef
	// Registrant is the diagnostics label of who registered the definition.
	Registrant string

	registry *Registry
}

// IsLive reports whether this exact Factory definition is still registered.
func (f *StoredFactory) IsLive() bool {
	if f == nil || f.registry == nil {
		return false
	}
	return f.registry.IsFactoryLive(f)
}
