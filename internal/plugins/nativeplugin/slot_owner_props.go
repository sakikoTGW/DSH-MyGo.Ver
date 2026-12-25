package nativeplugin

import (
	"fmt"
	"sync"
	"sync/atomic"

	"dsh-mygo/internal/plugins/shared/slotsapi"
	"github.com/dop251/goja"
)

// A factory is owned by one actual registration in one apply generation.
// The fields mirror the native entry identity, not just its component body.
type slotOwnerEntryKey struct {
	name, component, id, key string
	hasKey                   bool
}
type slotOwnerRegistry struct {
	entries map[slotOwnerEntryKey]*slotOwnerFactory
}
type slotOwnerFactory struct {
	key     slotOwnerEntryKey
	binding *ServiceBinding
	factory goja.Callable
	live    atomic.Bool
	scopes  map[string]*slotOwnerScope
}
type slotOwnerScope struct {
	live   atomic.Bool
	values map[string]any
}

func (h *gojaHost) prepareSlotOwnerRegistration(vm *goja.Runtime, call goja.FunctionCall, releaseStore func()) (goja.FunctionCall, func()) {
	r, ok := h.api.(*Runtime)
	if !ok {
		return call, releaseStore
	}
	options, ok := call.Argument(0).(*goja.Object)
	if !ok {
		return call, releaseStore
	}
	factory, ok := goja.AssertFunction(options.Get("inject"))
	if !ok {
		return call, releaseStore
	}
	component := call.Argument(1).String()
	key := slotOwnerEntryKey{name: options.Get("name").String(), component: component}
	if value := options.Get("id"); sessionsPresent(value) {
		key.id = value.String()
	}
	if key.id == "" {
		key.id = component
	}
	if value := options.Get("key"); sessionsPresent(value) {
		key.key = value.String()
		key.hasKey = true
	}
	entry := &slotOwnerFactory{key: key, factory: factory, scopes: map[string]*slotOwnerScope{}}
	entry.binding = h.bindingFor(entry)
	entry.live.Store(true)
	r.mu.Lock()
	if r.slotOwners == nil {
		r.slotOwners = &slotOwnerRegistry{entries: map[slotOwnerEntryKey]*slotOwnerFactory{}}
	}
	if old := r.slotOwners.entries[key]; old != nil && old.live.Load() {
		r.mu.Unlock()
		panic(vm.NewTypeError("slot inject entry is already registered: %s", key.name))
	}
	r.slotOwners.entries[key] = entry
	r.mu.Unlock()
	var once sync.Once
	dispose := func() {
		once.Do(func() {
			entry.close()
			r.mu.Lock()
			if r.slotOwners != nil && r.slotOwners.entries[key] == entry {
				delete(r.slotOwners.entries, key)
			}
			r.mu.Unlock()
		})
	}
	h.applyEffects = append(h.applyEffects, func(goja.Value, ...goja.Value) (goja.Value, error) { dispose(); return goja.Undefined(), nil })
	copy := vm.NewObject()
	for _, name := range options.Keys() {
		if name != "inject" {
			_ = copy.Set(name, options.Get(name))
		}
	}
	arguments := append([]goja.Value(nil), call.Arguments...)
	arguments[0] = copy
	call.Arguments = arguments
	return call, func() {
		dispose()
		if releaseStore != nil {
			releaseStore()
		}
	}
}
func (entry *slotOwnerFactory) close() {
	entry.live.Store(false)
	for _, scope := range entry.scopes {
		scope.live.Store(false)
		scope.values = nil
	}
	entry.scopes = nil
	entry.factory = nil
}

func (r *Runtime) slotOwnerProps(contribution SlotContribution, props map[string]any) map[string]any {
	key := slotOwnerEntryKey{name: contribution.Name, component: contribution.Component, id: contribution.ID, key: contribution.Key, hasKey: contribution.HasKey}
	if key.id == "" {
		key.id = key.component
	}
	r.mu.Lock()
	var entry *slotOwnerFactory
	if r.slotOwners != nil {
		entry = r.slotOwners.entries[key]
	}
	r.mu.Unlock()
	if entry == nil || !entry.live.Load() {
		return props
	}
	token := "root"
	session := ""
	var area *sessionAreaScope
	binding := r.renderSessionBinding(props)
	if contribution.Scope != slotsapi.ScopeRoot {
		session = binding.id
		token = fmt.Sprintf("session:%d:%s", binding.generation, session)
		if area = r.renderSessionArea(props); area != nil {
			token = area.token
		}
	}
	var values map[string]any
	readValues := func() {
		if !entry.live.Load() {
			return
		}
		scope := entry.scopes[token]
		if scope == nil {
			scope = &slotOwnerScope{}
			scope.live.Store(true)
			value, err := entry.factory(goja.Undefined(), entry.binding.vm.ToValue(session))
			if err != nil {
				panic(err)
			}
			object, ok := value.(*goja.Object)
			if !ok || goja.IsNull(value) {
				panic(entry.binding.vm.NewTypeError("slot inject factory must return an object"))
			}
			scope.values = map[string]any{}
			for _, name := range object.Keys() {
				member := object.Get(name)
				if callback, callable := goja.AssertFunction(member); callable {
					scope.values[name] = entry.binding.vm.ToValue(func(call goja.FunctionCall) goja.Value {
						if !entry.live.Load() || !scope.live.Load() {
							panic(entry.binding.vm.NewTypeError("slot owner callback is disposed"))
						}
						if contribution.Scope != slotsapi.ScopeRoot && area == nil && r.sessionBindingSnapshot().generation != binding.generation {
							panic(entry.binding.vm.NewTypeError("slot owner callback binding ended"))
						}
						var result goja.Value
						err := entry.binding.Call(func() {
							var callErr error
							result, callErr = callback(object, call.Arguments...)
							if callErr != nil {
								panic(callErr)
							}
						})
						if err != nil {
							panic(entry.binding.vm.NewGoError(err))
						}
						return result
					})
				} else {
					scope.values[name] = member
				}
			}
			entry.scopes[token] = scope
			if area != nil && area.generation != nil {
				_ = area.owner.binding.Call(func() {
					area.owner.generationEffect(area.generation, func() { scope.live.Store(false); scope.values = nil; delete(entry.scopes, token) })
				})
			}
		}
		values = scope.values
	}
	// Inject runs outside a JS call; catch both factory and property getter
	// exceptions on the VM lane so plugin errors cannot panic the native host.
	var exception *goja.Exception
	err := entry.binding.Call(func() { exception = entry.binding.vm.Try(readValues) })
	if err == nil && exception != nil {
		err = exception
	}
	if err != nil {
		r.report(&Error{Code: CodeLogicCall, Path: "slots." + contribution.Name + ".inject", Detail: err.Error()})
		return props
	}
	merged := make(map[string]any, len(props)+len(values))
	for name, value := range props {
		merged[name] = value
	}
	for name, value := range values {
		merged[name] = value
	}
	return merged
}
