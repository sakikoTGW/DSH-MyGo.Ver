package slotsapi

// ObservableSnapshot is a minimal observable snapshot source shared by
// controllers, stores, and render adapters. GetSnapshot returns the same
// reference until the value changes; Subscribe reports invalidation.
type ObservableSnapshot[T any] interface {
	// GetSnapshot reads the cached snapshot reference.
	GetSnapshot() T
	// Subscribe reports snapshot invalidation and returns its unsubscribe.
	Subscribe(fn func()) (unsubscribe func())
}

// ActionsDecl is a store's complete write set: pure draft transforms keyed by
// action name. Components can only write through these.
type ActionsDecl[T any] map[string]func(draft *T, params ...any)

// BakedActions is the draft-stripped callback form of ActionsDecl: what
// components and inject factories receive for a declared store.
type BakedActions map[string]func(params ...any)

// StoreSpec is a store declaration: a fresh-state initializer, an optional
// persistence key, and the actions write set.
type StoreSpec[T any] struct {
	// Init returns a fresh state for one instance.
	Init func() T
	// Persist is the optional persistence key the engine owns; "" means none.
	Persist string
	// Actions is the complete write set.
	Actions ActionsDecl[T]
}

// StoreInstance is one live engine instance: a bare snapshot source plus the
// baked write set. The render machinery binds the selector hook from the
// source; components never receive the instance itself.
type StoreInstance[T any] interface {
	ObservableSnapshot[T]
	// Actions returns the draft-stripped callbacks bound to this instance.
	Actions() BakedActions
	// ClearPersisted drops this instance's persisted value. Scope teardown does
	// not call it.
	ClearPersisted()
}

// StoreHandle is a store handle: spec, shared identity, and the instance
// factory in one value. Handles are constructed in the apply world (or by the
// framework from an exclusive factory) and never exported as module-level
// singletons.
type StoreHandle[T any] struct {
	// Spec is the declared store spec.
	Spec StoreSpec[T]
	// Create mints a live instance for one scope: the session id for
	// session-scope instances, absent for root scope.
	Create func(scopeKey ...string) StoreInstance[T]
}

// StoreFactory is the exclusive-store registration form: the registrant passes
// the factory itself and the framework calls it per entry and scope.
type StoreFactory func() StoreDecl

// StoreDecl is the register `store` option position: a shared handle or an
// exclusive factory. The unexported marker keeps this a closed union of the two
// official declaration forms. A shared handle's identity is its pointer value,
// which is what the registry pins to one scope; it must be non-nil.
type StoreDecl interface {
	storeDecl()
}

func (*StoreHandle[T]) storeDecl() {}

func (StoreFactory) storeDecl() {}

// IsStoreFactory reports whether decl is the exclusive-factory form (exempt
// from shared-handle scope pinning).
func IsStoreFactory(decl StoreDecl) bool {
	_, ok := decl.(StoreFactory)
	return ok
}

// StoreSeat is the component props share derived from a declared store: a
// selector hook over the instance snapshot plus the baked write set.
type StoreSeat[T any] struct {
	// UseStore is the selector hook over the resolved instance snapshot.
	UseStore SnapshotSelectorHook[T]
	// Actions is the baked write set.
	Actions BakedActions
}

// BindStoreSeat derives the component-side store props share from one resolved
// instance.
func BindStoreSeat[T any](instance StoreInstance[T]) StoreSeat[T] {
	return StoreSeat[T]{
		UseStore: BindSelectorHook[T](instance),
		Actions:  instance.Actions(),
	}
}
