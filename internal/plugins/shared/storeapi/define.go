package storeapi

// StoreSpec mirrors the official StoreSpec: an initial-state factory so every
// instance gets fresh state, an optional persistence key, and the named action
// table that is the store's complete write set.
//
// Persist is inert without a storage backend supplied through WithStorage,
// mirroring the official non-browser runtime where persistence silently
// disables.
type StoreSpec[T any] struct {
	Init    func() T
	Persist string
	Actions ActionsDecl[T]
}

// ActionsDecl mirrors the official actions table: named draft mutators over the
// store state. Go has no per-entry type parameters in one table, so an action's
// parameters are erased to any while the draft stays typed as T.
type ActionsDecl[T any] map[string]func(draft T, params ...any) T

// BakedActions mirrors the official BakedActions: the draft-stripped callbacks
// that components receive, keyed by the declared name.
type BakedActions[T any] map[string]func(params ...any)

// StoreHandle mirrors the official StoreHandle: the declaration plus the
// instance factory. Its identity keys instance sharing in the official
// framework; production code never calls Create outside the framework, while
// tests use it directly.
type StoreHandle[T any] struct {
	spec StoreSpec[T]
	cfg  options
}

// StoreInstance mirrors the official StoreInstance: the live engine product
// consumed by render machinery and tests. It is a bare snapshot source plus the
// baked write set; it carries no framework hook.
type StoreInstance[T any] struct {
	store      *Store[T]
	actions    BakedActions[T]
	persistKey string
	storage    Persistence
}

// DefineStore mirrors defineStore: it bakes an init factory, an optional persist
// key and an action table into a handle whose Create yields independent live
// instances. The options configure every instance the handle creates; WithPersist
// is ignored because StoreSpec.Persist owns the key. The spec is captured by
// value, and the actions table must not be mutated after this call.
func DefineStore[T any](spec StoreSpec[T], opts ...Option) *StoreHandle[T] {
	if spec.Init == nil {
		panic("storeapi: DefineStore requires spec.Init")
	}
	for name, mutate := range spec.Actions {
		if mutate == nil {
			panic("storeapi: DefineStore action " + name + " is nil")
		}
	}
	cfg := newOptions(opts)
	cfg.persistKey = ""
	return &StoreHandle[T]{spec: spec, cfg: cfg}
}

// Spec returns the declaration this handle bakes.
func (h *StoreHandle[T]) Spec() StoreSpec[T] {
	return h.spec
}

// PersistKey resolves the storage key for a scope: the declared key at root
// scope, and the declared key suffixed with ".scopeKey" for a scoped instance.
// An empty result means persistence is off. An empty scopeKey is the root scope,
// matching the official create() call without a scope key.
func (h *StoreHandle[T]) PersistKey(scopeKey string) string {
	if h.spec.Persist == "" {
		return ""
	}
	if scopeKey == "" {
		return h.spec.Persist
	}
	return h.spec.Persist + "." + scopeKey
}

// Create constructs a live instance seeded from Spec.Init, mirroring the
// official create(scopeKey): fresh state per call, no dedupe, and a persist key
// suffixed per scope. Instances under the same persist key share one stored
// value exactly as the official engine documents, so instance uniqueness per key
// stays the caller's responsibility.
func (h *StoreHandle[T]) Create(scopeKey string) *StoreInstance[T] {
	cfg := h.cfg
	cfg.persistKey = h.PersistKey(scopeKey)
	store := newStore(h.spec.Init(), cfg)
	actions := make(BakedActions[T], len(h.spec.Actions))
	for name, mutate := range h.spec.Actions {
		mutate := mutate
		actions[name] = func(params ...any) {
			store.Update(func(current T) T { return mutate(current, params...) })
		}
	}
	return &StoreInstance[T]{
		store:      store,
		actions:    actions,
		persistKey: cfg.persistKey,
		storage:    cfg.storage,
	}
}

// Actions returns the baked, draft-stripped write set. The table is the store's
// complete mutation API; treat it as read-only, matching the official readonly
// declaration.
func (i *StoreInstance[T]) Actions() BakedActions[T] {
	return i.actions
}

// GetSnapshot returns the current snapshot reference.
func (i *StoreInstance[T]) GetSnapshot() T {
	return i.store.GetSnapshot()
}

// Subscribe registers a change callback and returns its unsubscribe function.
func (i *StoreInstance[T]) Subscribe(fn func()) func() {
	return i.store.Subscribe(fn)
}

// Store returns the underlying engine store, mirroring the official instance's
// raw engine member. Production components never see it; tests and host
// machinery use it.
func (i *StoreInstance[T]) Store() *Store[T] {
	return i.store
}

// Flush publishes a pending batched notification; it is a no-op in FlushSync
// mode.
func (i *StoreInstance[T]) Flush() bool {
	return i.store.Flush()
}

// ClearPersisted drops this instance's persisted value, mirroring the official
// clearPersisted: a no-op without a persist key or backend, and a swallowed
// storage failure because cleanup is best-effort. Runtime scope teardown does
// not call it in the official framework either.
func (i *StoreInstance[T]) ClearPersisted() {
	if i.persistKey == "" || i.storage == nil {
		return
	}
	// Storage failures only skip cleanup, matching the official catch-all; a
	// panicking backend is contained the same way.
	_ = removePersistence(i.storage, i.persistKey)
}
