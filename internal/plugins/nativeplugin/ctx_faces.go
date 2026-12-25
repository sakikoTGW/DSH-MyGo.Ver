package nativeplugin

import (
	"fmt"
	"strings"

	"dsh-mygo/internal/plugins/shared/slotsapi"
	"dsh-mygo/internal/ui/contextmenus"
	"github.com/dop251/goja"
)

// ctx_faces.go builds the plugin-visible service faces of the JS ctx object:
// the full ctx.slots (register/registerFactory/inject/entries/spec/snapshot),
// ctx.locale, ctx.commandUi, ctx.contextMenus, ctx.defineStore,
// ctx.declareServices and ctx.inject(name)/ctx.get(name).
//
// The faces exist in both worlds the plugin runs in:
//
//   - the apply world (__np.apply(ctx)): slots.register is live, registerFactory
//     records a definition, defineStore mints a store seat, declareServices
//     records the service requirement, commandUi registers commands;
//   - a logic call (an event handler, an expression, an effect): the query half
//     is live (entries/spec/snapshot, locale.t, commandUi.dismiss), while a
//     registration only ever happens in apply — calling register here throws a
//     structured error instead of silently doing nothing.
//
// A service the host does not serve is never undefined: ctx.inject(name) and
// ctx.get(name) throw service_missing with the name and the served list.

// installApplyFaces extends the minimal apply ctx with the full registration
// surface. It is called right before __np.apply runs; binder is the engine's
// live-copy seat for client commands (the goja host, which holds its own lock
// while apply runs, so binding must not take that lock again).
func (r *Runtime) installApplyFaces(vm *goja.Runtime, ctx, slots *goja.Object, binder commandCopyBinder) {
	installCommandVMCompat(vm)
	r.installSlotsMethods(vm, slots, true)
	_ = ctx.Set("locale", r.localeFace(vm))
	_ = ctx.Set("commandUi", r.commandUIFace(vm, binder))
	_ = ctx.Set("commands", r.commandUIFace(vm, binder))
	_ = ctx.Set("contextMenus", r.contextMenusFace(vm))
	_ = ctx.Set("shortcuts", r.shortcutsFace(vm))
	_ = ctx.Set("sessions", r.sessionsFace(vm))
	_ = ctx.Set("defineStore", func(call goja.FunctionCall) goja.Value {
		spec, err := storeSpecFromValue(vm, call.Argument(0))
		if err != nil {
			panic(vm.NewGoError(err))
		}
		seat, err := r.defineStoreFromLogic(spec)
		if err != nil {
			panic(vm.NewGoError(err))
		}
		handle := vm.NewObject()
		_ = handle.Set("id", seat.spec.Name)
		_ = handle.Set("name", seat.spec.Name)
		return handle
	})
	_ = ctx.Set("declareServices", func(call goja.FunctionCall) goja.Value {
		r.declareServiceRequirement(serviceNamesFromValue(call.Argument(0)))
		return goja.Undefined()
	})
	r.installTypertClientContexts(vm, ctx)
	r.installEventFaces(vm, ctx)
	r.installServiceLookup(vm, ctx)
}

// installRenderFaces adds the service faces to one logic call's ctx.
func (r *Runtime) installRenderFaces(vm *goja.Runtime, ctx *goja.Object, names []string) {
	r.installSessionArea(vm, ctx)
	slots := vm.NewArray()
	for index, name := range names {
		_ = slots.Set(fmt.Sprintf("%d", index), name)
	}
	r.installSlotsMethods(vm, slots, false)
	_ = ctx.Set("slots", slots)
	_ = ctx.Set("locale", r.localeFace(vm))
	_ = ctx.Set("commandUi", r.commandUIFace(vm, nil))
	_ = ctx.Set("commands", r.commandUIFace(vm, nil))
	_ = ctx.Set("contextMenus", r.contextMenusFace(vm))
	_ = ctx.Set("shortcuts", r.shortcutsFace(vm))
	_ = ctx.Set("sessions", r.sessionsFace(vm))
	r.installEventFaces(vm, ctx)
	r.installServiceLookup(vm, ctx)
}

// installSlotsMethods adds the ctx.slots method set to the array-shaped slots
// value, so a module that reads ctx.slots as the old slot-name list keeps
// working while ctx.slots.register/entries/spec reach the real ledger.
func (r *Runtime) installSlotsMethods(vm *goja.Runtime, slots *goja.Object, apply bool) {
	r.installRootSourceMethods(vm, slots, apply)
	_ = slots.Set("entries", func(name string) []any {
		entries := r.slotEntries(name)
		values := make([]any, 0, len(entries))
		for _, entry := range entries {
			values = append(values, entry)
		}
		return values
	})
	_ = slots.Set("spec", func(name string) any {
		spec, ok := r.slotSpec(name)
		if !ok {
			return nil
		}
		return map[string]any{"kind": string(spec.Kind), "scope": string(spec.Scope), "inline": spec.Inline}
	})
	_ = slots.Set("snapshot", func() any { return r.slotSnapshot() })
	_ = slots.Set("names", func() []string { return r.SlotNames() })
	_ = slots.Set("inject", func(call goja.FunctionCall) goja.Value {
		name := strings.TrimSpace(call.Argument(0).String())
		where := "ctx.slots.inject(" + name + ")"
		callback, ok := goja.AssertFunction(call.Argument(1))
		if !ok {
			panic(vm.NewGoError(&Error{Code: CodeSlotOptionInvalid, Path: where, Detail: "the second argument must be the callback function"}))
		}
		// The official contract waits for the declaration: the callback runs now
		// when it already exists, otherwise when the declaring register() call
		// commits, and a collapse disposes what it installed (slot_inject.go).
		dispose, err := r.armSlotInjectFace(vm, name, where, callback)
		if err != nil {
			panic(vm.NewGoError(err))
		}
		return vm.ToValue(func(goja.FunctionCall) goja.Value {
			dispose()
			return goja.Undefined()
		})
	})
	_ = slots.Set("registerFactory", func(call goja.FunctionCall) goja.Value {
		if !apply {
			panic(vm.NewGoError(&Error{Code: CodeSlotOptionInvalid, Path: "ctx.slots.registerFactory", Detail: "a factory definition is registered in apply, not while a component renders"}))
		}
		body, err := r.factoryFromValue(vm, call.Argument(0), call.Argument(1))
		if err != nil {
			panic(vm.NewGoError(err))
		}
		r.absorbFactory(body)
		return goja.Undefined()
	})
	// register is only a face outside apply: in apply engine.go already installed
	// the collector, and overwriting it would drop every registration.
	if !apply {
		_ = slots.Set("register", func(call goja.FunctionCall) goja.Value {
			panic(vm.NewGoError(&Error{Code: CodeSlotOptionInvalid, Path: "ctx.slots.register", Detail: "a registration happens in apply (__np.apply), not while a component renders"}))
		})
	}
}

// installServiceLookup adds ctx.inject(name), ctx.get(name), ctx.hasService(name)
// and ctx.serviceNames().
func (r *Runtime) installServiceLookup(vm *goja.Runtime, ctx *goja.Object) {
	_ = ctx.Set("logger", r.loggerFace(vm))
	var remote goja.Value
	if service, ok := r.hostService("remote"); ok {
		remote = r.bindServiceFace(vm, service)
	} else {
		remote = r.remoteProxy(vm, ctx)
	}
	_ = ctx.Set("remote", remote)
	lookup := func(name string) goja.Value {
		name = strings.TrimSpace(name)
		switch name {
		case "slots":
			value := ctx.Get("slots")
			if value != nil {
				return value
			}
		case "typert":
			if value := ctx.Get("typert"); value != nil {
				return value
			}
		case "locale":
			if value := ctx.Get("locale"); value != nil {
				return value
			}
		case "commandUi", "commands":
			if value := ctx.Get("commandUi"); value != nil {
				return value
			}
		case "contextMenus":
			if value := ctx.Get("contextMenus"); value != nil {
				return value
			}
		case "shortcuts":
			if value := ctx.Get("shortcuts"); value != nil {
				return value
			}
		case "sessions":
			if value := ctx.Get("sessions"); value != nil {
				return value
			}
		case "host":
			face := vm.NewObject()
			callHost := func(method string, payload any) (goja.Value, error) {
				value, err := r.HostCall(method, payload)
				if err != nil {
					return nil, err
				}
				return nativeWireValue(vm, value)
			}
			_ = face.Set("call", callHost)
			_ = face.Set("hostCall", callHost)
			return face
		case "remote":
			return remote
		}
		if service, ok := r.hostService(name); ok {
			return r.bindServiceFace(vm, service)
		}
		return nil
	}
	_ = ctx.Set("inject", func(call goja.FunctionCall) goja.Value {
		first := call.Argument(0)
		// The Cordis form is ctx.inject(dependencies, callback): an array of
		// service names (or a name -> config map) plus the applying callback.
		// The legacy literal string keeps its exact lookup behavior, including
		// ignoring a second argument.
		if injectionDependencyForm(first) {
			callback, ok := goja.AssertFunction(call.Argument(1))
			if !ok {
				panic(vm.NewGoError(&Error{Code: CodeLogicCall, Path: "ctx.inject", Detail: "the second argument must be the callback function"}))
			}
			names, err := injectionDependencyNames(first)
			if err != nil {
				panic(vm.NewGoError(err))
			}
			injectionCtx := ctx
			if receiver, ok := call.This.(*goja.Object); ok {
				injectionCtx = receiver
			}
			return r.armInjectCallback(vm, injectionCtx, names, callback, lookup)
		}
		name := strings.TrimSpace(first.String())
		if value := lookup(name); value != nil {
			return value
		}
		panic(vm.NewGoError(r.serviceMissing(name)))
	})
	_ = ctx.Set("get", func(name string) goja.Value {
		if value := lookup(strings.TrimSpace(name)); value != nil {
			return value
		}
		panic(vm.NewGoError(r.serviceMissing(strings.TrimSpace(name))))
	})
	for _, name := range r.ServiceNames() {
		if existing := ctx.Get(name); existing != nil && !goja.IsUndefined(existing) {
			continue
		}
		if service, ok := r.hostService(name); ok {
			_ = ctx.Set(name, r.bindServiceFace(vm, service))
		}
	}
	_ = ctx.Set("hasService", func(name string) bool { return r.serviceProvided(name) })
	_ = ctx.Set("serviceNames", func() []string { return r.ServiceNames() })
}

// localeFace builds the ctx.locale face: register(ns, dictsOrDict, dict?),
// t(key, params) for the active namespace, bind(ns), language/namespaces.
func (r *Runtime) localeFace(vm *goja.Runtime) goja.Value {
	host, ok := r.logic.(*gojaHost)
	var owner *localeUIVM
	if ok {
		if host.localeUI != nil {
			return host.localeUI.face
		}
		owner = &localeUIVM{face: vm.NewObject(), bound: map[string]goja.Value{}}
		host.localeUI = owner
	} else {
		owner = &localeUIVM{face: vm.NewObject(), bound: map[string]goja.Value{}}
	}
	face := owner.face
	_ = face.Set("register", func(call goja.FunctionCall) goja.Value {
		namespace := strings.TrimSpace(call.Argument(0).String())
		r.mu.Lock()
		tables := r.locale
		r.mu.Unlock()
		if tables == nil {
			panic(vm.NewTypeError("locale registry is not started"))
		}
		var dictionaries map[string]map[string]string
		if len(call.Arguments) >= 3 {
			language := strings.TrimSpace(call.Argument(1).String())
			if language == "" {
				language = tables.Language()
			}
			dictionaries = map[string]map[string]string{language: stringMapFromValue(call.Argument(2))}
		} else {
			dictionaries = dictionarySetFromValue(call.Argument(1))
			if dictionary, ok := dictionaries[""]; ok {
				delete(dictionaries, "")
				dictionaries[tables.Language()] = dictionary
			}
		}
		dispose, err := tables.registerOwned(namespace, dictionaries)
		if err != nil {
			panic(vm.NewGoError(err))
		}
		owner.disposers = append(owner.disposers, dispose)
		return vm.ToValue(dispose)
	})
	_ = face.Set("t", func(call goja.FunctionCall) goja.Value {
		return vm.ToValue(r.localeText(strings.TrimSpace(call.Argument(0).String()))(call.Argument(1).String(), paramsFromValue(call.Argument(2))))
	})
	_ = face.Set("bind", func(namespace string) goja.Value {
		namespace = strings.TrimSpace(namespace)
		if value := owner.bound[namespace]; value != nil {
			return value
		}
		bound := vm.ToValue(func(call goja.FunctionCall) goja.Value {
			return vm.ToValue(r.localeText(namespace)(call.Argument(0).String(), paramsFromValue(call.Argument(1))))
		})
		_ = bound.ToObject(vm).Set("t", bound)
		owner.bound[namespace] = bound
		return bound
	})
	var publicSnapshot goja.Value
	var publicLanguage string
	_ = face.Set("getSnapshot", func() goja.Value {
		r.mu.Lock()
		tables := r.locale
		r.mu.Unlock()
		language := ""
		if tables != nil {
			language = tables.Language()
		}
		if publicSnapshot == nil || publicLanguage != language {
			object := vm.NewObject()
			_ = object.Set("active", language)
			freeze, _ := goja.AssertFunction(vm.Get("Object").ToObject(vm).Get("freeze"))
			if freeze != nil {
				_, _ = freeze(goja.Undefined(), object)
			}
			publicSnapshot = object
			publicLanguage = language
		}
		return publicSnapshot
	})
	_ = face.Set("language", func() string {
		r.mu.Lock()
		tables := r.locale
		r.mu.Unlock()
		if tables == nil {
			return ""
		}
		return tables.Language()
	})
	_ = face.Set("namespaces", func() []string {
		r.mu.Lock()
		tables := r.locale
		r.mu.Unlock()
		if tables == nil {
			return []string{}
		}
		return tables.namespaces()
	})
	return face
}

// commandUIFace builds the ctx.commandUi face: the official register, decorate
// and dismiss calls. binder is the engine seat that keeps the function-valued
// copy members live (nil outside apply, where nothing registers).
func (r *Runtime) commandUIFace(vm *goja.Runtime, binder commandCopyBinder) goja.Value {
	face := vm.NewObject()
	actions, _ := binder.(commandActionBinder)
	_ = face.Set("register", func(call goja.FunctionCall) goja.Value {
		return r.registerVMCommand(vm, call.Argument(0), binder, actions, false)
	})
	_ = face.Set("decorate", func(call goja.FunctionCall) goja.Value {
		return r.registerVMCommand(vm, call.Argument(0), binder, actions, true)
	})
	_ = face.Set("popupFor", func(call goja.FunctionCall) goja.Value { return r.popupFor(vm, call.Argument(0)) })
	_ = face.Set("dismiss", func(name string) { r.dismissCommandPopups(name); r.dismissCommand(name) })
	_ = face.Set("names", func() []string { return r.CommandNames() })
	return face
}

// contextMenusFace returns the VM-owned official menu service.
func (r *Runtime) contextMenusFace(vm *goja.Runtime) goja.Value {
	return r.newContextMenusFace(vm)
}

func (r *Runtime) registerMenuHandle(menu contextmenus.Menu) (func(), error) {
	r.mu.Lock()
	registry := r.menus
	r.mu.Unlock()
	if registry == nil {
		return nil, &Error{Code: CodeInvalidProp, Path: "ctx.contextMenus.register", Detail: "the runtime is not started"}
	}
	dispose, err := registry.Register(menu)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	r.menuDisposers = append(r.menuDisposers, dispose)
	r.mu.Unlock()
	return dispose, nil
}
func contextMenuTargetFromValue(value goja.Value) contextmenus.Target {
	if value == nil || goja.IsUndefined(value) || goja.IsNull(value) {
		return contextmenus.Target{}
	}
	exported := exportValue(value)
	if data, ok := exported.(map[string]any); ok {
		kind := strings.TrimSpace(fmt.Sprint(data["kind"]))
		if nested, ok := data["value"].(map[string]any); ok {
			return contextmenus.Target{Kind: kind, Value: nested}
		}
		return contextmenus.Target{Kind: kind, Value: data}
	}
	return contextmenus.Target{Kind: strings.TrimSpace(value.String()), Value: map[string]any{}}
}

// slotEntries is the query half of ctx.slots.entries(name): the live ledger
// entries of one slot as plain data.
func (r *Runtime) slotEntries(name string) []map[string]any {
	r.mu.Lock()
	ledger := r.ledger
	r.mu.Unlock()
	if ledger == nil {
		return nil
	}
	entries := ledger.entries(name)
	values := make([]map[string]any, 0, len(entries))
	for _, entry := range entries {
		row := map[string]any{
			"name":     name,
			"priority": entry.Priority,
			"order":    entry.OrderValue(),
			"live":     entry.IsLive(),
		}
		if key, ok := entry.KeyValue(); ok {
			row["key"] = key
		}
		if id, ok := entry.IDValue(); ok {
			row["id"] = id
		}
		if label, ok := entry.LabelValue(); ok {
			row["label"] = label
		}
		if body, ok := entry.Component.(*slotBody); ok {
			row["component"] = body.Decl.Component
			row["plugin"] = body.Plugin
			row["kind"] = slotKindName(body.Kind)
		}
		if entry.Locale != "" {
			row["locale"] = entry.Locale
		}
		values = append(values, row)
	}
	return values
}

// slotSpec is the query half of ctx.slots.spec(name).
func (r *Runtime) slotSpec(name string) (slotsapi.SlotSpec, bool) {
	r.mu.Lock()
	ledger := r.ledger
	r.mu.Unlock()
	if ledger == nil {
		return slotSpecFor(name)
	}
	spec, ok := ledger.specOf(name)
	if !ok {
		return slotsapi.SlotSpec{}, false
	}
	return spec, true
}

// slotSnapshot is the query half of ctx.slots.snapshot(): the live composition
// tree of this plugin's registrations.
func (r *Runtime) slotSnapshot() []any {
	r.mu.Lock()
	ledger := r.ledger
	r.mu.Unlock()
	if ledger == nil {
		return nil
	}
	nodes := ledger.snapshot()
	values := make([]any, 0, len(nodes))
	for _, node := range nodes {
		values = append(values, compositionNodeValue(node))
	}
	return values
}

// compositionNodeValue converts one live composition node to plain data.
func compositionNodeValue(node slotsapi.LiveCompositionNode) map[string]any {
	occupants := make([]any, 0, len(node.Occupants))
	for _, occupant := range node.Occupants {
		row := map[string]any{"priority": occupant.Priority, "active": occupant.Active}
		if occupant.Registrant != "" {
			row["registrant"] = occupant.Registrant
		}
		if occupant.Key != nil {
			row["key"] = *occupant.Key
		}
		if occupant.ID != nil {
			row["id"] = *occupant.ID
		}
		occupants = append(occupants, row)
	}
	children := make([]any, 0, len(node.Children))
	for _, child := range node.Children {
		children = append(children, compositionNodeValue(child))
	}
	value := map[string]any{
		"type":       node.Type,
		"name":       node.Name,
		"declaredBy": node.DeclaredBy,
		"occupants":  occupants,
		"children":   children,
	}
	if node.Kind != "" {
		value["kind"] = string(node.Kind)
	}
	if node.Scope != "" {
		value["scope"] = string(node.Scope)
	}
	if node.Registrant != "" {
		value["registrant"] = node.Registrant
	}
	return value
}

// ctxString reads one optional string member of a JS object: an absent member is
// "", never a nil dereference.
func ctxString(object *goja.Object, field string) string {
	member := object.Get(field)
	if member == nil || goja.IsUndefined(member) || goja.IsNull(member) {
		return ""
	}
	return strings.TrimSpace(member.String())
}

// storeSpecFromValue reads one ctx.defineStore declaration:
// {name, init, actions: {name: <logic function id>}}.
func storeSpecFromValue(vm *goja.Runtime, value goja.Value) (storeSpec, error) {
	spec := storeSpec{Actions: map[string]string{}}
	if value == nil || goja.IsUndefined(value) || goja.IsNull(value) {
		return spec, &Error{Code: CodeSlotStoreInvalid, Path: "ctx.defineStore", Detail: "a store declaration needs an object"}
	}
	object := value.ToObject(vm)
	spec.Name = ctxString(object, "name")
	if spec.Name == "" {
		spec.Name = ctxString(object, "id")
	}
	if spec.Name == "" {
		return spec, &Error{Code: CodeSlotStoreInvalid, Path: "ctx.defineStore", Detail: "a store declaration needs a name"}
	}
	if init := object.Get("init"); init != nil && !goja.IsUndefined(init) && !goja.IsNull(init) {
		spec.Init = exportValue(init)
	}
	if actions := object.Get("actions"); actions != nil && !goja.IsUndefined(actions) && !goja.IsNull(actions) {
		actionObject := actions.ToObject(vm)
		for _, name := range actionObject.Keys() {
			action := actionObject.Get(name)
			if action == nil {
				continue
			}
			if _, isFunc := goja.AssertFunction(action); isFunc {
				return spec, &Error{
					Code:   CodeSlotStoreInvalid,
					Path:   "ctx.defineStore(" + spec.Name + ").actions." + name,
					Detail: "a store action must be a logic function id (a string), because the write runs from a later frame",
				}
			}
			spec.Actions[name] = strings.TrimSpace(action.String())
		}
	}
	return spec, nil
}

// factoryFromValue reads one ctx.slots.registerFactory declaration.
func (r *Runtime) factoryFromValue(vm *goja.Runtime, options, component goja.Value) (*factoryBody, error) {
	if options == nil || goja.IsUndefined(options) || goja.IsNull(options) {
		return nil, &Error{Code: CodeSlotOptionInvalid, Path: "ctx.slots.registerFactory", Detail: "a factory definition needs an options object"}
	}
	object := options.ToObject(vm)
	name := ctxString(object, "name")
	if name == "" {
		return nil, &Error{Code: CodeSlotOptionInvalid, Path: "ctx.slots.registerFactory", Detail: "a factory definition needs a name"}
	}
	declaration, declared := officialSlotDeclarations[name]
	if declared && declaration.Kind != FactoryKind {
		return nil, &Error{
			Code:   CodeSlotDeclaration,
			Path:   "ctx.slots.registerFactory(" + name + ")",
			Detail: fmt.Sprintf("%q is declared as a %q slot; a Component Factory is registered under its own SlotFactoryMap name", name, declaration.Kind),
		}
	}
	body := &factoryBody{Name: name, Plugin: r.ir.Plugin.Name, Locale: ctxString(object, "locale")}
	store, newStore, err := r.factoryStoreDeclaration(vm, object.Get("store"))
	if err != nil {
		return nil, err
	}
	body.Store, body.NewStore = store, newStore
	if slots := object.Get("slots"); slots != nil && !goja.IsUndefined(slots) && !goja.IsNull(slots) {
		slotObject := slots.ToObject(vm)
		for _, local := range slotObject.Keys() {
			body.LocalSlots = append(body.LocalSlots, local)
			// Official RuntimeFactorySlots maps a local position to its default
			// Component; the compiled form passes the component id as a string.
			if value := slotObject.Get(local); value != nil && !goja.IsUndefined(value) && !goja.IsNull(value) {
				if text := strings.TrimSpace(value.String()); text != "" {
					if body.DefaultLocals == nil {
						body.DefaultLocals = make(map[string]string)
					}
					body.DefaultLocals[local] = text
				}
			}
		}
	}
	// The definition component is the component id the compiled apply passes as
	// the second argument; a host that registers a definition by hand passes the
	// same id.
	if component != nil && !goja.IsUndefined(component) && !goja.IsNull(component) {
		body.Component = strings.TrimSpace(component.String())
	}
	if body.Component == "" {
		return nil, &Error{Code: CodeSlotOptionInvalid, Path: "ctx.slots.registerFactory(" + name + ")", Detail: "a factory definition needs a component id"}
	}
	body.Scope = slotsapi.ScopeRoot
	if scope := ctxString(object, "scope"); scope != "" {
		body.Scope = slotsapi.SlotScope(scope)
		if !body.Scope.Valid() {
			return nil, &Error{Code: CodeSlotOptionInvalid, Path: "ctx.slots.registerFactory(" + name + ").scope", Detail: fmt.Sprintf("%q is not a slot scope", scope)}
		}
	}
	return body, nil
}

// menuFromValue reads one ctx.contextMenus.register({scope, items}) call.
func menuFromValue(value goja.Value) (contextmenus.Menu, error) {
	menu := contextmenus.Menu{}
	if value == nil || goja.IsUndefined(value) || goja.IsNull(value) {
		return menu, &Error{Code: CodeInvalidProp, Path: "ctx.contextMenus.register", Detail: "a menu registration needs an object"}
	}
	// The value carries its own runtime; ToObject works through the exported
	// map form for a plain object.
	exported, ok := exportValue(value).(map[string]any)
	if !ok {
		return menu, &Error{Code: CodeInvalidProp, Path: "ctx.contextMenus.register", Detail: "a menu registration needs a plain object"}
	}
	menu.Scope = contextmenus.Scope(strings.TrimSpace(fmt.Sprint(exported["scope"])))
	if menu.Scope == "" {
		return menu, &Error{Code: CodeInvalidProp, Path: "ctx.contextMenus.register", Detail: "a menu registration needs a scope"}
	}
	items, _ := exported["items"].([]any)
	for index, raw := range items {
		item, ok := raw.(map[string]any)
		if !ok {
			return menu, &Error{Code: CodeInvalidProp, Path: fmt.Sprintf("ctx.contextMenus.register.items[%d]", index), Detail: "a menu item needs an object"}
		}
		entry := contextmenus.Item{
			ID:    strings.TrimSpace(fmt.Sprint(item["id"])),
			Label: fmt.Sprint(item["label"]),
		}
		if icon, ok := item["icon"].(string); ok {
			entry.IconKey = icon
		}
		if disabled, ok := item["disabled"].(bool); ok {
			entry.Disabled = disabled
		}
		if separator, ok := item["separatorBefore"].(bool); ok {
			entry.SeparatorBefore = separator
		}
		if entry.ID == "" {
			return menu, &Error{Code: CodeInvalidProp, Path: fmt.Sprintf("ctx.contextMenus.register.items[%d]", index), Detail: "a menu item needs an id"}
		}
		menu.Items = append(menu.Items, entry)
	}
	return menu, nil
}

// stringMapFromValue reads one flat string dictionary.
func stringMapFromValue(value goja.Value) map[string]string {
	dictionary := map[string]string{}
	exported, ok := exportValue(value).(map[string]any)
	if !ok {
		return dictionary
	}
	for key, raw := range exported {
		dictionary[key] = fmt.Sprint(raw)
	}
	return dictionary
}

// dictionarySetFromValue reads the multi-language dictionary form
// {zh: {...}, en: {...}}.
func dictionarySetFromValue(value goja.Value) map[string]map[string]string {
	dictionaries := map[string]map[string]string{}
	exported, ok := exportValue(value).(map[string]any)
	if !ok {
		return dictionaries
	}
	for language, raw := range exported {
		nested, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		dictionary := make(map[string]string, len(nested))
		for key, text := range nested {
			dictionary[key] = fmt.Sprint(text)
		}
		dictionaries[language] = dictionary
	}
	return dictionaries
}

// paramsFromValue reads t(key, {name: value}) parameters.
func paramsFromValue(value goja.Value) map[string]any {
	if value == nil || goja.IsUndefined(value) || goja.IsNull(value) {
		return nil
	}
	params, _ := exportValue(value).(map[string]any)
	return params
}

// serviceNamesFromValue reads ctx.declareServices([...]).
func serviceNamesFromValue(value goja.Value) []string {
	if value == nil || goja.IsUndefined(value) || goja.IsNull(value) {
		return nil
	}
	switch typed := exportValue(value).(type) {
	case string:
		return []string{typed}
	case []any:
		names := make([]string, 0, len(typed))
		for _, item := range typed {
			names = append(names, fmt.Sprint(item))
		}
		return names
	}
	return nil
}
