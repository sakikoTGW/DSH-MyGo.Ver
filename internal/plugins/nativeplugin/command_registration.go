package nativeplugin

import (
	"fmt"
	"sync"

	"dsh-mygo/internal/ui/commandui"
	"github.com/dop251/goja"
)

// CommandRegistrations owns the two commandUi name namespaces of one client.
// Its zero value is ready to use. Share it across plugins in the same client;
// each runtime keeps its own registry and VM callbacks.
type CommandRegistrations struct {
	mu            sync.Mutex
	contributions map[string]*commandRegistration
	decorations   map[string]*commandRegistration
	nextID        uint64
}

// commandRegistration is one reservation, including the local entry it owns.
// Runtime.mu protects its lifetime; the shared owner's lock protects its name.
type commandRegistration struct {
	runtime     *Runtime
	owner       *CommandRegistrations
	registry    *commandui.Registry
	name        string
	bindingName string
	decoration  bool
	remove      func()
	invalidate  func()
}

// namespace must be called with the shared owner's lock held.
func (o *CommandRegistrations) namespace(decoration bool) map[string]*commandRegistration {
	if decoration {
		if o.decorations == nil {
			o.decorations = make(map[string]*commandRegistration)
		}
		return o.decorations
	}
	if o.contributions == nil {
		o.contributions = make(map[string]*commandRegistration)
	}
	return o.contributions
}

// reserveCommand runs before parsing/binding any function-valued members. A
// refused plugin must not overwrite another registration's VM bindings or UI.
func (r *Runtime) reserveCommand(name string, decoration bool) (*commandRegistration, error) {
	kind := "contribution"
	if decoration {
		kind = "decoration"
	}
	failure := func(detail string) error {
		return &Error{Code: CodeCommandInvalid, Path: "commandUi." + name, Detail: detail}
	}
	if name == "" {
		return nil, failure("a command " + kind + " needs a name")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed || r.commands == nil {
		return nil, failure("the runtime is not running")
	}
	owner := r.options.Host.CommandRegistrations
	owner.mu.Lock()
	defer owner.mu.Unlock()
	names := owner.namespace(decoration)
	if names[name] != nil {
		return nil, failure(fmt.Sprintf("ui-commands: duplicate %s for /%s", kind, name))
	}
	owner.nextID++
	registration := &commandRegistration{
		runtime: r, owner: owner, registry: r.commands, name: name,
		bindingName: fmt.Sprintf("%s\x00%d", name, owner.nextID), decoration: decoration,
	}
	names[name] = registration
	if r.commandRegistrations == nil {
		r.commandRegistrations = make(map[*commandRegistration]struct{})
	}
	r.commandRegistrations[registration] = struct{}{}
	return registration, nil
}

// install keeps routing local to the reserving VM. The shared owner contains no
// candidate callbacks and never evaluates availability or the Host directory.
func (c *commandRegistration) install(value commandui.CommandContribution) error {
	r := c.runtime
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, active := r.commandRegistrations[c]; !active || r.closed || r.commands != c.registry {
		return &Error{Code: CodeCommandInvalid, Path: "commandUi." + c.name, Detail: "the registration is no longer active"}
	}
	value, invalidate := guardCommand(value)
	var remove func()
	var err error
	if c.decoration {
		remove, err = c.registry.Decorate(commandui.CommandDecoration{Name: c.name, Available: value.Available, UI: value.UI})
	} else {
		remove, err = c.registry.Register(value)
	}
	if err != nil {
		invalidate()
		return &Error{Code: CodeCommandInvalid, Path: "commandUi." + c.name, Detail: err.Error()}
	}
	c.remove, c.invalidate = remove, invalidate
	return nil
}

func (c *commandRegistration) dispose() {
	r := c.runtime
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, active := r.commandRegistrations[c]; !active {
		return
	}
	delete(r.commandRegistrations, c)
	if c.invalidate != nil {
		c.invalidate()
	}
	if c.remove != nil {
		c.remove()
	}
	c.owner.mu.Lock()
	names := c.owner.namespace(c.decoration)
	if names[c.name] == c {
		delete(names, c.name)
	}
	c.owner.mu.Unlock()
}

// disposeCommandRegistrations also releases static and direct registrations,
// which have no apply-world effect. VM registrations normally dispose first on
// their execution lane; the identity check makes this fallback harmless.
func (r *Runtime) disposeCommandRegistrations() {
	r.mu.Lock()
	registrations := make([]*commandRegistration, 0, len(r.commandRegistrations))
	for registration := range r.commandRegistrations {
		registrations = append(registrations, registration)
	}
	r.mu.Unlock()
	for _, registration := range registrations {
		registration.dispose()
	}
}

func (r *Runtime) registerVMCommand(vm *goja.Runtime, raw goja.Value, binder commandCopyBinder, actions commandActionBinder, decoration bool) goja.Value {
	if !sessionsPresent(raw) {
		panic(vm.NewTypeError("commandUi: a command registration needs an object"))
	}
	registration, err := r.reserveCommand(ctxString(raw.ToObject(vm), "name"), decoration)
	if err != nil {
		panic(vm.NewGoError(err))
	}
	stop := r.commandBindingDisposer(registration.bindingName)
	var forget func()
	installed, retained, disposed := false, false, false
	dispose := func() {
		if disposed {
			return
		}
		disposed = true
		stop()
		registration.dispose()
		if forget != nil {
			forget()
		}
		if installed {
			r.dismissCommandPopups(registration.name)
		}
	}
	defer func() {
		if !retained {
			dispose()
		}
	}()
	contribution, err := r.commandFromValue(vm, raw, binder, actions, registration.bindingName)
	if err != nil {
		panic(vm.NewGoError(err))
	}
	if err := registration.install(contribution); err != nil {
		panic(vm.NewGoError(err))
	}
	installed = true
	forget = r.rememberCommandSpec(vm, contribution.Name, raw)
	if host, ok := r.logic.(*gojaHost); ok {
		host.commandUI.disposers = append(host.commandUI.disposers, dispose)
		// Apply already unwinds these effects on failure, replay and Close.
		// Register the whole cleanup, not only the callback invalidator.
		host.applyEffects = append(host.applyEffects, func(goja.Value, ...goja.Value) (goja.Value, error) {
			dispose()
			return goja.Undefined(), nil
		})
	}
	retained = true
	return vm.ToValue(func(goja.FunctionCall) goja.Value {
		dispose()
		return goja.Undefined()
	})
}
