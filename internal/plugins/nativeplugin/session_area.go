package nativeplugin

import (
	"dsh-mygo/internal/plugins/shared/slotsapi"
	"fmt"
	"github.com/dop251/goja"
)

const sessionAreaProp = "__nativeSessionArea"

type sessionAreaRequest struct {
	identity   *goja.Promise
	owner      *uiSessionVM
	generation *sessionGeneration
}
type sessionAreaScope struct {
	owner      *uiSessionVM
	generation *sessionGeneration
	id, token  string
	foreign    map[*uiSessionVM]*sessionReference
}
type sessionAreaRecord struct {
	identity *goja.Promise
	scope    *sessionAreaScope
	source   *goja.Object
	off      goja.Callable
	root     string
}

func (r *Runtime) sessionAreaOwner() *uiSessionVM {
	value, ok := r.hostService("uiSession")
	if !ok {
		return nil
	}
	service, ok := value.(*UiSessionService)
	if !ok {
		return nil
	}
	host, ok := r.logic.(*gojaHost)
	if !ok {
		return nil
	}
	return service.vm(host.bindingFor(value))
}
func (r *Runtime) installSessionArea(vm *goja.Runtime, ctx *goja.Object) {
	_ = ctx.Set("__sessionArea", func(call goja.FunctionCall) goja.Value {
		owner := r.sessionAreaOwner()
		if owner == nil {
			panic(vm.NewTypeError("SessionProvider requires uiSession"))
		}
		request := &sessionAreaRequest{owner: owner}
		target := call.Argument(0)
		if !sessionsPresent(target) {
			return vm.ToValue(request)
		}
		reference := owner.reference(target)
		if reference == nil {
			// A native component prop may have crossed the IR data bridge. Its retained
			// readiness Promise remains the controller's unforgeable reference capability.
			object := sessionsObject(vm, target)
			if object != nil {
				ready := object.Get("ready")
				if sessionsPresent(ready) {
					if promise, ok := ready.Export().(*goja.Promise); ok {
						request.identity = promise
						sessions := owner.sessions()
						for candidate := range sessions.references {
							if !candidate.released && vm.ToValue(candidate.ready).SameAs(ready) {
								reference = candidate
								break
							}
						}
						if reference == nil {
							return vm.ToValue(request)
						}
					}
				}
			}
		}
		if reference == nil {
			panic(vm.NewTypeError("SessionProvider needs an owned Session reference"))
		}
		request.identity = reference.ready
		request.generation = reference.generation
		return vm.ToValue(request)
	})
}
func (u *uiSessionVM) sessionAreaSource(generation *sessionGeneration) *goja.Object {
	if generation != nil && generation.live {
		for reference := range generation.refs {
			if !reference.released {
				return u.bindingSource(goja.FunctionCall{Arguments: []goja.Value{reference.object}}).ToObject(u.binding.vm)
			}
		}
	}
	return u.bindingSource(goja.FunctionCall{}).ToObject(u.binding.vm)
}
func (scope *sessionAreaScope) localGeneration(owner *uiSessionVM) (*sessionGeneration, error) {
	if scope.generation == nil {
		return nil, nil
	}
	if owner == scope.owner {
		return scope.generation, nil
	}
	if reference := scope.foreign[owner]; reference != nil && !reference.released {
		return reference.generation, nil
	}
	sessions := owner.sessions()
	if sessions == nil {
		return nil, fmt.Errorf("SessionProvider requires the Session Controller")
	}
	value := sessions.retain(goja.FunctionCall{Arguments: []goja.Value{owner.binding.vm.ToValue(scope.id), owner.binding.vm.ToValue(map[string]any{"source": "nativeSessionArea", "connection": false})}})
	reference := owner.reference(value)
	if reference == nil {
		return nil, fmt.Errorf("SessionProvider could not bind %q", scope.id)
	}
	scope.foreign[owner] = reference
	return reference.generation, nil
}
func (record *sessionAreaRecord) close() {
	if record.off != nil {
		_, _ = record.off(goja.Undefined())
		record.off = nil
	}
	for owner, reference := range record.scope.foreign {
		_ = owner.binding.Call(func() { reference.release(nil) })
		delete(record.scope.foreign, owner)
	}
}
func (f *renderFrame) sessionArea(id string, node *Node, key string) {
	value, err := f.evaluate(id, node.Expr)
	if err != nil {
		f.fail(err)
		return
	}
	request, ok := value.(*sessionAreaRequest)
	if !ok {
		f.fail(&Error{Code: CodeSlotScopeMissing, Path: "nodes." + id, Detail: "SessionProvider source did not return a Session binding"})
		return
	}
	owner := request.owner
	var scope *sessionAreaScope
	var present bool
	var innerErr error
	runtime := f.rt
	err = owner.binding.Call(func() {
		if owner.areas == nil {
			owner.areas = map[string]*sessionAreaRecord{}
			owner.binding.OnDispose(func() {
				for key, record := range owner.areas {
					record.close()
					delete(owner.areas, key)
				}
			})
		}
		record := owner.areas[key]
		if record == nil || record.identity != request.identity {
			if request.identity != nil && request.generation == nil {
				innerErr = fmt.Errorf("SessionProvider needs an owned active Session reference")
				return
			}
			if record != nil {
				record.close()
			}
			scope = &sessionAreaScope{owner: owner, generation: request.generation, foreign: map[*uiSessionVM]*sessionReference{}}
			if request.generation != nil {
				scope.id = request.generation.id
			}
			scope.token = fmt.Sprintf("binding:%p:%p", owner, request.generation)
			record = &sessionAreaRecord{scope: scope, source: owner.sessionAreaSource(request.generation), root: f.scopeRoot, identity: request.identity}
			subscribe, _ := goja.AssertFunction(record.source.Get("subscribe"))
			off, callErr := subscribe(record.source, owner.binding.vm.ToValue(func() { runtime.WakeHostCall() }))
			if callErr != nil {
				innerErr = callErr
				return
			}
			record.off, _ = goja.AssertFunction(off)
			owner.areas[key] = record
		}
		scope = record.scope
		get, _ := goja.AssertFunction(record.source.Get("getSnapshot"))
		snapshot, callErr := get(record.source)
		if callErr != nil {
			innerErr = callErr
			return
		}
		present = sessionsPresent(snapshot.ToObject(owner.binding.vm).Get("key"))
	})
	if err == nil {
		err = innerErr
	}
	if err != nil {
		f.fail(err)
		return
	}
	index := 0
	if !present {
		index = 1
		scope = &sessionAreaScope{owner: owner, token: "absent", foreign: map[*uiSessionVM]*sessionReference{}}
	}
	if index >= len(node.Children) {
		return
	}
	saved := f.area
	f.area = scope
	restore := f.push(scope.token)
	defer func() { restore(); f.area = saved }()
	f.node(node.Children[index])
}
func (r *Runtime) pruneSessionAreas(frame *renderFrame) {
	owner := r.sessionAreaOwner()
	if owner == nil {
		return
	}
	_ = owner.binding.Call(func() {
		for key, record := range owner.areas {
			if record.root == frame.scopeRoot && !frame.seen[key] {
				record.close()
				delete(owner.areas, key)
			}
		}
	})
}
func (r *Runtime) renderSessionArea(props ...map[string]any) *sessionAreaScope {
	if len(props) > 0 && props[0] != nil {
		if scope, ok := props[0][sessionAreaProp].(*sessionAreaScope); ok {
			return scope
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.frame != nil {
		return r.frame.area
	}
	return nil
}
func (r *Runtime) renderSessionBinding(props ...map[string]any) sessionBinding {
	if area := r.renderSessionArea(props...); area != nil {
		return sessionBinding{id: area.id, bound: area.id != ""}
	}
	return r.sessionBindingSnapshot()
}
func (r *Runtime) areaSeatProps(contribution SlotContribution, props map[string]any) (map[string]any, bool) {
	area := r.renderSessionArea(props)
	if area == nil {
		return nil, false
	}
	owner := r.sessionAreaOwner()
	if owner == nil {
		return nil, false
	}
	var additions map[string]any
	var err error
	_ = owner.binding.Call(func() {
		var generation *sessionGeneration
		if contribution.Scope != slotsapi.ScopeRoot {
			generation, err = area.localGeneration(owner)
			if err != nil {
				return
			}
		}
		additions, err = owner.standardSeat(generation)
	})
	if err != nil {
		r.report(err)
		return props, true
	}
	merged := map[string]any{}
	for name, value := range props {
		merged[name] = value
	}
	for name, value := range additions {
		merged[name] = value
	}
	return merged, true
}
