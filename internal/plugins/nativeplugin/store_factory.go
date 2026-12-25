package nativeplugin

import (
	"fmt"
	"strings"
	"sync/atomic"

	"dsh-mygo/internal/plugins/shared/slotsapi"
	"github.com/dop251/goja"
)

// factoryStoreOccurrence retains one exclusive handle for one mounted position.
type factoryStoreOccurrence struct {
	seat *storeSeat
}

type entryStoreAlias struct {
	source *storeSeat
	active atomic.Bool
}

func storeHandleName(vm *goja.Runtime, value goja.Value) string {
	if value == nil || goja.IsUndefined(value) || goja.IsNull(value) {
		return ""
	}
	if object, ok := value.(*goja.Object); ok {
		if name := ctxString(object, "id"); name != "" {
			return name
		}
		return ctxString(object, "name")
	}
	return strings.TrimSpace(value.String())
}

// factoryStoreDeclaration preserves the shared-handle/exclusive-factory union.
func (r *Runtime) factoryStoreDeclaration(vm *goja.Runtime, value goja.Value) (string, func() (*storeSeat, error), error) {
	if value == nil || goja.IsUndefined(value) || goja.IsNull(value) {
		return "", nil, nil
	}
	callback, exclusive := goja.AssertFunction(value)
	if !exclusive {
		name := storeHandleName(vm, value)
		if name == "" {
			return "", nil, &Error{Code: CodeSlotStoreInvalid, Path: "factory.store", Detail: "a store handle needs a declared name"}
		}
		return r.resolveStoreName(name), nil, nil
	}
	host, ok := r.logic.(*gojaHost)
	if !ok {
		return "", nil, &Error{Code: CodeSlotStoreInvalid, Path: "factory.store", Detail: "exclusive store factories require the in-process engine"}
	}
	binding := host.ownerServiceBinding()
	return "", func() (*storeSeat, error) {
		var seat *storeSeat
		var factoryErr error
		err := binding.Call(func() {
			r.stores.mu.Lock()
			previous := r.stores.captured
			captured := make(map[string]*storeSeat)
			r.stores.captured = captured
			r.stores.mu.Unlock()
			defer func() { r.stores.mu.Lock(); r.stores.captured = previous; r.stores.mu.Unlock() }()
			result, callErr := callback(goja.Undefined())
			if callErr != nil {
				factoryErr = callErr
				return
			}
			name := storeHandleName(vm, result)
			seat = captured[name]
			if seat == nil {
				seat, _ = r.stores.lookup(name)
			}
			if seat == nil {
				factoryErr = &Error{Code: CodeSlotStoreInvalid, Path: "factory.store", Detail: fmt.Sprintf("exclusive store factory returned unknown handle %q", name)}
			}
		})
		if err != nil {
			return nil, err
		}
		return seat, factoryErr
	}, nil
}

func (r *Runtime) factoryStoreProps(body *factoryBody, occurrence uint64, props map[string]any) (map[string]any, bool) {
	if body.Store == "" && body.NewStore == nil {
		return props, true
	}
	if body.Scope != slotsapi.ScopeRoot {
		if !r.renderSessionBinding(props).bound {
			r.report(&Error{Code: CodeSlotScopeMissing, Path: "factory." + body.Name, Detail: "a scoped Factory store requires a bound Session"})
			return props, false
		}
	}
	if body.NewStore == nil {
		props = r.storeSeatProps(SlotContribution{Name: body.Name, Scope: body.Scope, Store: body.Store}, props)
		return props, props["useStore"] != nil
	}
	if body.storeOccurrences == nil {
		body.storeOccurrences = make(map[uint64]*factoryStoreOccurrence)
	}
	record := body.storeOccurrences[occurrence]
	if record == nil {
		seat, err := body.NewStore()
		if err != nil {
			r.report(err)
			return props, false
		}
		// A factory that returns a shared template still receives a fresh handle
		// axis: sharing is an explicit handle registration, never an accident of name.
		record = &factoryStoreOccurrence{seat: &storeSeat{spec: seat.spec, handle: seat.handle, instance: seat.handle.Create("")}}
		body.storeOccurrences[occurrence] = record
	}
	return r.bindStoreProps(record.seat, record.seat.instanceFor(storeScopeKey(r, body.Scope, props)), props), true
}

// ReleaseSessionStores drops transient views for an ended Session Context
// generation. Switching the selected Session preserves its instances. The scope
// owner calls this on the UI thread after checking that it is still current.
func (r *Runtime) ReleaseSessionStores(id string) {
	key := "session:" + strings.TrimSpace(id)
	r.mu.Lock()
	stores := r.stores
	r.mu.Unlock()
	if stores != nil {
		stores.mu.Lock()
		seats := make([]*storeSeat, 0, len(stores.seats))
		for _, seat := range stores.seats {
			seats = append(seats, seat)
		}
		stores.mu.Unlock()
		for _, seat := range seats {
			seat.releaseScope(key)
		}
	}
	for _, body := range r.ownFactoryBodies() {
		for _, occurrence := range body.storeOccurrences {
			occurrence.seat.releaseScope(key)
		}
	}
}

func (seat *storeSeat) releaseScope(key string) {
	if seat.entryAlias != nil {
		seat.entryAlias.source.releaseScope(key)
		return
	}
	seat.mu.Lock()
	delete(seat.instances, key)
	seat.mu.Unlock()
}

// prepareStoreRegistration resolves an exclusive factory before the replay is
// serialized, retaining the existing registration and Session instance axes.
func (r *Runtime) prepareStoreRegistration(vm *goja.Runtime, call goja.FunctionCall) (goja.FunctionCall, func()) {
	var release func()
	object, ok := call.Argument(0).(*goja.Object)
	if !ok {
		return call, release
	}
	value := object.Get("store")
	if value == nil || goja.IsNull(value) || goja.IsUndefined(value) {
		return call, release
	}
	var name string
	if _, exclusive := goja.AssertFunction(value); exclusive {
		_, create, err := r.factoryStoreDeclaration(vm, value)
		if err != nil {
			panic(vm.NewGoError(err))
		}
		seat, err := create()
		if err != nil {
			panic(vm.NewGoError(err))
		}
		r.stores.mu.Lock()
		r.stores.nextExclusive++
		name = fmt.Sprintf("@entry-store/%d", r.stores.nextExclusive)
		alias := &entryStoreAlias{source: seat}
		alias.active.Store(true)
		entrySeat := &storeSeat{spec: seat.spec, handle: seat.handle, instance: seat.instance, entryAlias: alias}
		registry := r.stores
		registry.seats[name] = entrySeat
		registry.mu.Unlock()
		release = func() {
			alias.active.Store(false)
			registry.mu.Lock()
			if registry.seats[name] == entrySeat {
				delete(registry.seats, name)
			}
			registry.mu.Unlock()
		}
	} else if _, objectHandle := value.(*goja.Object); objectHandle {
		name = storeHandleName(vm, value)
	} else {
		return call, release
	}
	copy := vm.NewObject()
	for _, key := range object.Keys() {
		_ = copy.Set(key, object.Get(key))
	}
	_ = copy.Set("store", name)
	arguments := append([]goja.Value(nil), call.Arguments...)
	arguments[0] = copy
	call.Arguments = arguments
	return call, release
}
