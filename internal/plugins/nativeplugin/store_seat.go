package nativeplugin

import (
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/dop251/goja"

	"dsh-mygo/internal/plugins/shared/slotsapi"
	"dsh-mygo/internal/plugins/shared/storeapi"
)

// store_seat.go is the runtime's store seat: the official `store:` registration
// option plus the `props.useStore(selector)` / `props.actions` props share.
//
// Upstream a plugin declares a store at registration time (the handle is built
// by its apply closure from a `createXXXStore()` factory, ui-slots/src/index.ts
// :876-877) and components read it through `props.useStore(selector)` and write
// through `props.actions.*` (ui-slots/src/index.ts:604-607). The engine itself is
// internal/plugins/shared/storeapi (a mirror of the official snapshot store).
//
// A compiled plugin cannot export a Go handle, so the declaration travels as
// data: `ctx.defineStore({name, init, actions: {<action>: <logic function id>}})`
// in apply, and `slots.register({..., store: "name"})` on the entry. The
// runtime mints one instance per plugin scope, hands the seated component the
// `useStore`/`actions` props, and calls the declared logic function for each
// write. An action that names no logic function is a reported failure, not a
// silent no-op; a store seat on the sidecar engine is reported as unsupported
// because the sidecar cannot carry function props.
type storeRegistry struct {
	mu    sync.Mutex
	seats map[string]*storeSeat
	order []string
	// captured receives stores created by one exclusive Factory invocation.
	captured      map[string]*storeSeat
	nextExclusive uint64
	scopeMu       sync.Mutex
	scopeOwners   map[string]uint64
}

// storeSpec is one declarative store: a JSON initial state and the write set as
// logic function ids.
type storeSpec struct {
	Name    string
	Init    any
	Actions map[string]string
}

// storeSeat is one live store: the declaration and its single root-scope
// instance.
type storeSeat struct {
	spec       storeSpec
	handle     *storeapi.StoreHandle[any]
	instance   *storeapi.StoreInstance[any]
	mu         sync.Mutex
	instances  map[string]*storeapi.StoreInstance[any]
	entryAlias *entryStoreAlias
}

// instanceFor returns the retained instance owned by one scope key.
func (seat *storeSeat) instanceFor(scopeKey string) *storeapi.StoreInstance[any] {
	if seat.entryAlias != nil {
		return seat.entryAlias.source.instanceFor(scopeKey)
	}
	if scopeKey == "" {
		return seat.instance
	}
	seat.mu.Lock()
	defer seat.mu.Unlock()
	if instance := seat.instances[scopeKey]; instance != nil {
		return instance
	}
	instance := seat.handle.Create(scopeKey)
	if seat.instances == nil {
		seat.instances = make(map[string]*storeapi.StoreInstance[any])
	}
	seat.instances[scopeKey] = instance
	return instance
}

// newStoreRegistry returns an empty store seat table.
func newStoreRegistry() *storeRegistry {
	return &storeRegistry{seats: make(map[string]*storeSeat)}
}

// define mints one store instance from its declaration. The action runner is the
// host callback that calls one action's logic function with the draft and the
// call's parameters.
func (s *storeRegistry) define(spec storeSpec, run func(action string, draft any, params []any) (any, error)) (*storeSeat, error) {
	name := spec.Name
	if name == "" {
		return nil, &Error{Code: CodeSlotStoreInvalid, Path: "store", Detail: "a store definition needs a name"}
	}
	actions := make(storeapi.ActionsDecl[any], len(spec.Actions))
	for action, function := range spec.Actions {
		action, function := action, function
		if function == "" {
			return nil, &Error{Code: CodeSlotStoreInvalid, Path: "store." + name, Detail: fmt.Sprintf("action %q names no logic function id", action)}
		}
		actions[action] = func(draft any, params ...any) any {
			next, err := run(function, draft, params)
			if err != nil {
				return draft
			}
			if next == nil {
				return draft
			}
			return next
		}
	}
	handle := storeapi.DefineStore[any](storeapi.StoreSpec[any]{
		Init:    func() any { return cloneCellValue(spec.Init) },
		Actions: actions,
	})
	seat := &storeSeat{spec: spec, handle: handle, instance: handle.Create("")}
	s.mu.Lock()
	if s.captured != nil {
		s.captured[name] = seat
		s.mu.Unlock()
		return seat, nil
	}
	if _, exists := s.seats[name]; exists {
		s.mu.Unlock()
		return nil, &Error{Code: CodeSlotStoreInvalid, Path: "store." + name, Detail: fmt.Sprintf("store %q is already declared", name)}
	}
	s.seats[name] = seat
	s.order = append(s.order, name)
	s.mu.Unlock()
	return seat, nil
}

// lookup finds one declared store.
func (s *storeRegistry) lookup(name string) (*storeSeat, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	seat, ok := s.seats[name]
	return seat, ok
}

// names lists the declared stores.
func (s *storeRegistry) names() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.order...)
}

// Stores lists the store seats this plugin declared, for the plugin panel and
// for tests.
func (r *Runtime) Stores() []string {
	r.mu.Lock()
	stores := r.stores
	r.mu.Unlock()
	if stores == nil {
		return nil
	}
	return stores.names()
}

// storeSnapshot reads one declared store's current state.
func (r *Runtime) storeSnapshot(name string) (any, bool) {
	r.mu.Lock()
	stores := r.stores
	r.mu.Unlock()
	if stores == nil {
		return nil, false
	}
	seat, ok := stores.lookup(name)
	if !ok {
		return nil, false
	}
	return seat.instance.GetSnapshot(), true
}

// defineStoreFromLogic declares one store from an apply replay:
// `ctx.defineStore({name, init, actions})`.
func (r *Runtime) defineStoreFromLogic(spec storeSpec) (*storeSeat, error) {
	r.mu.Lock()
	stores := r.stores
	r.mu.Unlock()
	if stores == nil {
		return nil, &Error{Code: CodeSlotStoreInvalid, Path: "store." + spec.Name, Detail: "the runtime is not started"}
	}
	if _, sidecar := r.logic.(*nodeHost); sidecar {
		return nil, &Error{
			Code:   CodeSlotStoreInvalid,
			Path:   "store." + spec.Name,
			Detail: "store seats need the in-process engine: the sidecar cannot carry props.useStore/props.actions functions",
		}
	}
	return stores.define(spec, r.runStoreAction)
}

// runStoreAction calls one declared action's logic function with a cloned draft
// and the call parameters, and returns the state to commit. The action body reads
// the draft as ctx.props.draft and the parameters as ctx.props.params (always an
// array, empty when the call passed none); its return value, when any, is the
// next state.
//
// The draft is cloned before the call: the official engine hands immer a draft
// that becomes the next snapshot only on commit, and the store's change detection
// compares snapshot identity. Mutating the current snapshot in place would commit
// nothing (identical reference) and notify no subscriber, so the mutation would
// never paint.
func (r *Runtime) runStoreAction(action string, draft any, params []any) (any, error) {
	logic := r.logic
	if logic == nil {
		return nil, &Error{Code: CodeSlotStoreInvalid, Path: "store", Detail: "no logic engine"}
	}
	if params == nil {
		params = []any{}
	}
	draftCopy := cloneCellValue(draft)
	call := Call{Props: map[string]any{"draft": draftCopy, "params": params}}
	value, err := r.callStoreLogic(action, call)
	if err != nil {
		r.report(err)
		return nil, err
	}
	if value == nil {
		return draftCopy, nil
	}
	return value, nil
}

// storeSeatProps builds the props share one contribution's store seat and
// locale seat add to its component props.
func (r *Runtime) storeSeatProps(contribution SlotContribution, props map[string]any) map[string]any {
	if contribution.Store == "" {
		return props
	}
	r.mu.Lock()
	stores := r.stores
	r.mu.Unlock()
	if stores == nil {
		return props
	}
	seat, ok := stores.lookup(contribution.Store)
	if !ok {
		r.report(&Error{
			Code:   CodeSlotStoreInvalid,
			Path:   "slots." + contribution.Name,
			Detail: fmt.Sprintf("slot %q declares store %q, which the plugin never defined with ctx.defineStore", contribution.Name, contribution.Store),
		})
		return props
	}
	if contribution.Scope != "" && contribution.Scope != slotsapi.ScopeRoot {
		if !r.renderSessionBinding(props).bound {
			r.report(&Error{Code: CodeSlotScopeMissing, Path: "slots." + contribution.Name, Detail: "a scoped store requires a bound Session"})
			return props
		}
	}
	scopeKey := storeScopeKey(r, contribution.Scope, props)
	return r.bindStoreProps(seat, seat.instanceFor(scopeKey), props)
}

func (r *Runtime) bindStoreProps(seat *storeSeat, instance *storeapi.StoreInstance[any], props map[string]any) map[string]any {
	merged := make(map[string]any, len(props)+2)
	for name, value := range props {
		merged[name] = value
	}
	active := func() bool { return seat.entryAlias == nil || seat.entryAlias.active.Load() }
	merged["useStore"] = func(selector any) any {
		if !active() {
			return nil
		}
		return r.storeSelectInstance(instance, selector)
	}
	actions := make(map[string]any, len(seat.spec.Actions))
	for name := range seat.spec.Actions {
		name := name
		actions[name] = func(params ...any) {
			if !active() {
				return
			}
			instance.Actions()[name](params...)
		}
	}
	merged["actions"] = actions
	return merged
}

// storeSelect is the component-side selector hook: it projects the current
// snapshot through the selector function and returns the selected value. A
// selector is a logic function id (the IR id-reference discipline: a compiled
// component body names a function, never a JS value), and it reads the snapshot
// as ctx.props.state; no selector returns the whole snapshot.
func storeScopeKey(r *Runtime, scope slotsapi.SlotScope, props ...map[string]any) string {
	if scope == "" || scope == slotsapi.ScopeRoot || r == nil {
		return ""
	}
	if area := r.renderSessionArea(props...); area != nil {
		if area.id == "" {
			return ""
		}
		return area.token
	}
	id, bound := r.SessionBinding()
	if !bound {
		return ""
	}
	return "session:" + id
}

func (r *Runtime) storeSelect(seat *storeSeat, selector any) any {
	return r.storeSelectInstance(seat.instance, selector)
}

func (r *Runtime) storeSelectInstance(instance *storeapi.StoreInstance[any], selector any) any {
	snapshot := instance.GetSnapshot()
	id, _ := selector.(string)
	if strings.TrimSpace(id) == "" {
		return snapshot
	}
	logic := r.logic
	if logic == nil {
		return snapshot
	}
	value, err := r.callStoreLogic(id, Call{Props: map[string]any{"state": snapshot, "snapshot": snapshot}})
	if err != nil {
		r.report(err)
		return snapshot
	}
	return value
}

// resolveStoreName resolves the `store` option of one registration: a declared
// store name, or a logic function id the document used to compute the name (the
// compiler emits the id form so a factory can mint a handle in apply).
func (r *Runtime) resolveStoreName(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || r.logic == nil || !isLogicID(raw) {
		return raw
	}
	value, err := r.logic.Call(raw, Call{})
	if err != nil {
		r.report(err)
		return raw
	}
	if name, ok := value.(string); ok && strings.TrimSpace(name) != "" {
		return strings.TrimSpace(name)
	}
	return raw
}

// isLogicID reports whether a string is shaped like a compiled logic function id
// (an `eN` expression or an `sN` selector id).
func isLogicID(value string) bool {
	if len(value) < 2 {
		return false
	}
	if value[0] != 'e' && value[0] != 's' && value[0] != 'a' {
		return false
	}
	for index := 1; index < len(value); index++ {
		if value[index] < '0' || value[index] > '9' {
			return false
		}
	}
	return true
}

// sortedStoreNames lists names deterministically for diagnostics.
func sortedStoreNames(seats map[string]*storeSeat) []string {
	names := make([]string, 0, len(seats))
	for name := range seats {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// callStoreLogic reuses the active VM call when a component reads or writes its
// store. Taking the host lock again from props.useStore/actions would deadlock.
func (r *Runtime) callStoreLogic(id string, call Call) (result any, err error) {
	if host, ok := r.logic.(*gojaHost); ok && host.ownsVMExecution() {
		callable, lookupErr := host.lookup(id)
		if lookupErr != nil {
			return nil, lookupErr
		}
		value, callErr := callable(goja.Undefined(), host.buildContext(call))
		if callErr != nil {
			return nil, &Error{Code: CodeLogicCall, Path: id, Detail: describeJSError(callErr)}
		}
		return exportValue(value), nil
	}
	return r.logic.Call(id, call)
}
