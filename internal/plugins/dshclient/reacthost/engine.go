package reacthost

import (
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/dop251/goja"
)

//go:embed loader.js
var loaderSource string

//go:embed bootstrap.js
var bootstrapSource string

//go:embed primitives.js
var primitivesSource string

// Runtime runs a plugin's React code in goja and commits it into the host's
// shadow tree. No browser and no DOM: react and react-reconciler are ordinary
// JavaScript, and the renderer is the host config in bootstrap.js.
type Runtime struct {
	vm      *goja.Runtime
	host    *Host
	modules string
	timers  []goja.Callable
}

// NewRuntime loads react and react-reconciler from modulesDir and mounts the
// host config on the given host.
func NewRuntime(modulesDir string, host *Host) (*Runtime, error) {
	rt := &Runtime{vm: goja.New(), host: host, modules: filepath.ToSlash(modulesDir)}
	rt.installGlobals()
	rt.installLoader()
	if _, err := rt.vm.RunString(bootstrapSource); err != nil {
		return nil, fmt.Errorf("react runtime bootstrap: %w", err)
	}
	// Native input reaches the component through __dispatch, which looks the
	// handler up by the token the host config registered.
	host.Dispatch = func(token float64, kind string, payloadJSON string) {
		dispatch, ok := goja.AssertFunction(rt.vm.Get("__dispatch"))
		if !ok {
			return
		}
		if _, err := dispatch(goja.Undefined(), rt.vm.ToValue(token), rt.vm.ToValue(kind), rt.vm.ToValue(payloadJSON)); err != nil {
			fmt.Println("dispatch error:", err)
		}
	}
	return rt, nil
}

// Host is the shadow tree the runtime commits into.
func (rt *Runtime) Host() *Host { return rt.host }

// Drain runs every queued scheduler callback, bounded.
func (rt *Runtime) Drain(limit int) error {
	_, err := rt.Pump(limit)
	return err
}

// Pump runs the work React scheduled and reports whether anything ran. The
// scheduler queues its callbacks through setTimeout/queueMicrotask; running
// them here is what makes a state update re-render between frames.
func (rt *Runtime) Pump(limit int) (bool, error) {
	ran := false
	for i := 0; i < limit && len(rt.timers) > 0; i++ {
		next := rt.timers[0]
		rt.timers = rt.timers[1:]
		ran = true
		if _, err := next(goja.Undefined()); err != nil {
			return ran, err
		}
	}
	return ran, nil
}

// Run evaluates JavaScript in the runtime: the driver that requires a plugin
// module and calls __render(Component, props).
func (rt *Runtime) Run(script string) error {
	_, err := rt.vm.RunString(script)
	return err
}

func (rt *Runtime) installGlobals() {
	vm := rt.vm
	console := vm.NewObject()
	_ = console.Set("log", func(call goja.FunctionCall) goja.Value {
		parts := make([]string, 0, len(call.Arguments))
		for _, arg := range call.Arguments {
			parts = append(parts, arg.String())
		}
		fmt.Println(strings.Join(parts, " "))
		return goja.Undefined()
	})
	_ = vm.Set("console", console)

	process := vm.NewObject()
	env := vm.NewObject()
	_ = env.Set("NODE_ENV", "production")
	_ = process.Set("env", env)
	_ = vm.Set("process", process)

	performance := vm.NewObject()
	start := time.Now()
	_ = performance.Set("now", func(goja.FunctionCall) goja.Value {
		return vm.ToValue(float64(time.Since(start).Microseconds()) / 1000.0)
	})
	_ = vm.Set("performance", performance)

	// Official tool previews truncate text by UTF-8 byte count.
	_ = vm.Set("__encodeUTF8", func(text string) goja.ArrayBuffer {
		return vm.NewArrayBuffer([]byte(text))
	})
	_ = vm.Set("__decodeUTF8", func(data []byte) string {
		return strings.TrimPrefix(string([]rune(string(data))), "\uFEFF")
	})

	_ = vm.Set("setTimeout", func(call goja.FunctionCall) goja.Value {
		if fn, ok := goja.AssertFunction(call.Argument(0)); ok {
			rt.timers = append(rt.timers, fn)
		}
		return vm.ToValue(len(rt.timers))
	})
	_ = vm.Set("clearTimeout", func(goja.FunctionCall) goja.Value { return goja.Undefined() })
	_ = vm.Set("queueMicrotask", func(call goja.FunctionCall) goja.Value {
		if fn, ok := goja.AssertFunction(call.Argument(0)); ok {
			rt.timers = append(rt.timers, fn)
		}
		return goja.Undefined()
	})

	host := vm.NewObject()
	_ = host.Set("root", 0)
	_ = host.Set("createInstance", func(typ string, propsJSON string) int {
		return rt.host.CreateInstance(typ, propsJSON)
	})
	_ = host.Set("createTextInstance", func(text string) int {
		return rt.host.CreateTextInstance(text)
	})
	_ = host.Set("appendChild", func(parent, child int) { rt.host.AppendChild(parent, child) })
	_ = host.Set("insertBefore", func(parent, child, before int) { rt.host.InsertBefore(parent, child, before) })
	_ = host.Set("removeChild", func(parent, child int) { rt.host.RemoveChild(parent, child) })
	_ = host.Set("detachDeletedInstance", func(id int) {
		delete(rt.host.nodes, id)
		delete(rt.host.refs, id)
		delete(rt.host.primitiveState, id)
		delete(rt.host.interactions, id)
	})
	_ = host.Set("commitUpdate", func(id int, propsJSON string) { rt.host.CommitUpdate(id, propsJSON) })
	_ = host.Set("commitTextUpdate", func(id int, text string) { rt.host.CommitTextUpdate(id, text) })
	_ = host.Set("resetTextContent", func(id int) { rt.host.ResetTextContent(id) })
	_ = host.Set("clearContainer", func(id int) { rt.host.ClearContainer(id) })
	_ = host.Set("trackRef", func(id int) { rt.host.TrackRef(id) })
	_ = host.Set("focusRef", func(id int) { rt.host.FocusRef(id) })
	_ = host.Set("selectRef", func(id int) { rt.host.SelectRef(id) })
	_ = vm.Set("__host", host)
	_ = vm.Set("__hostAction", func(name string, argsJSON string) {
		if rt.host.Actions != nil {
			rt.host.Actions(name, argsJSON)
		}
	})
	_ = vm.Set("__dispatch", func(token float64, kind string, payloadJSON string) {
		if rt.host.Dispatch != nil {
			rt.host.Dispatch(token, kind, payloadJSON)
		}
	})
}

func (rt *Runtime) installLoader() {
	vm := rt.vm
	_ = vm.Set("__rootDir", rt.modules)
	_ = vm.Set("__primitivesSource", primitivesSource)
	_ = vm.Set("__hasNativeIcon", func(name string) bool {
		_, err := rt.host.icons.Resolve(name)
		return err == nil
	})
	_ = vm.Set("__readFile", func(path string) goja.Value {
		data, err := os.ReadFile(filepath.FromSlash(path))
		if err != nil {
			panic(vm.NewGoError(fmt.Errorf("no such file: %s", path)))
		}
		return vm.ToValue(string(data))
	})
	_ = vm.Set("__resolve", func(id string, fromDir string) goja.Value {
		path, err := resolveModule(rt.modules, id, fromDir)
		if err != nil {
			panic(vm.NewGoError(err))
		}
		return vm.ToValue(filepath.ToSlash(path))
	})
	requireValue, err := vm.RunString(loaderSource)
	if err != nil {
		return
	}
	_ = vm.Set("require", requireValue)
}
