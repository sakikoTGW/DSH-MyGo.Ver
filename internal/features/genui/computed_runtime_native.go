//go:build !js || !wasm

package genui

import (
	"fmt"

	"github.com/dop251/goja"
)

// Desktop computation keeps the embedded official runtime and CLDR interpreter.
// The browser uses the same assets through its native JavaScript engine.
type computedRuntime struct {
	vm      *goja.Runtime
	api     *goja.Object
	methods map[string]goja.Callable
}

func computedRuntimeInitLocked(source string) error {
	e := &computedEngine
	e.vm = goja.New()
	if _, err := e.vm.RunScript("genui-computed-runtime.js", source); err != nil {
		return err
	}
	e.api = e.vm.Get("__nativeComputed").ToObject(e.vm)
	e.methods = map[string]goja.Callable{}
	for _, name := range []string{"evaluate", "resolve", "graph", "inputs", "localeNames", "validDecimal", "validate"} {
		fn, ok := goja.AssertFunction(e.api.Get(name))
		if !ok {
			return fmt.Errorf("official GenUI computation runtime missing %s", name)
		}
		e.methods[name] = fn
	}
	return nil
}

func computedRuntimeLoadLocaleLocked(name, source string) error {
	_, err := computedEngine.vm.RunScript(name, source)
	return err
}

func computedCallLocked(method string, args ...any) (string, error) {
	values := make([]goja.Value, len(args))
	for i, arg := range args {
		values[i] = computedEngine.vm.ToValue(arg)
	}
	value, err := computedEngine.methods[method](computedEngine.api, values...)
	if err != nil {
		return "", fmt.Errorf("official GenUI %s: %w", method, err)
	}
	return value.String(), nil
}
