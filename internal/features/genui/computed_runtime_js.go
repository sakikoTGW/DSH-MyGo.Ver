//go:build js && wasm

package genui

import (
	_ "embed"
	"fmt"
	"syscall/js"
)

//go:embed computed_runtime_browser.js
var computedBrowserFactory string

// The same official algorithms and CLDR assets execute in the browser's JS
// engine instead of interpreting JavaScript inside Go inside WebAssembly.
// Its forced polyfills live in a private closure; no host Intl is changed.
type computedRuntime struct {
	api        js.Value
	loadLocale js.Value
}

func computedRuntimeInitLocked(source string) (err error) {
	defer func() {
		if failure := recover(); failure != nil {
			err = fmt.Errorf("initialize browser computation runtime: %v", failure)
		}
	}()
	factory := js.Global().Get("Function").New("source", computedBrowserFactory)
	runtime := factory.Invoke(source)
	api := runtime.Get("api")
	for _, name := range []string{"evaluate", "resolve", "graph", "inputs", "localeNames", "validDecimal", "validate"} {
		if api.Get(name).Type() != js.TypeFunction {
			return fmt.Errorf("official GenUI computation runtime missing %s", name)
		}
	}
	computedEngine.api = api
	computedEngine.loadLocale = runtime.Get("loadLocale")
	return nil
}

func computedRuntimeLoadLocaleLocked(name, source string) (err error) {
	defer func() {
		if failure := recover(); failure != nil {
			err = fmt.Errorf("load browser Intl locale %s: %v", name, failure)
		}
	}()
	computedEngine.loadLocale.Invoke(source)
	return nil
}

func computedCallLocked(method string, args ...any) (result string, err error) {
	defer func() {
		if failure := recover(); failure != nil {
			err = fmt.Errorf("official GenUI %s: %v", method, failure)
		}
	}()
	value := computedEngine.api.Call(method, args...)
	if value.Type() == js.TypeString {
		return value.String(), nil
	}
	return js.Global().Get("String").Invoke(value).String(), nil
}
