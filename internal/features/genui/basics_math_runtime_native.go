//go:build !js || !wasm

package genui

import (
	"encoding/base64"
	"fmt"

	"github.com/dop251/goja"
)

// Access is serialized by basicsMathCache. Native platforms retain the same
// embedded KaTeX, Goja runtime and render options as the shared implementation.
var basicsMathRuntime struct {
	vm      *goja.Runtime
	render  goja.Callable
	initErr error
}

func basicsMathMarkup(source string, display bool) (string, error) {
	if basicsMathRuntime.vm == nil && basicsMathRuntime.initErr == nil {
		compiler, err := base64.StdEncoding.DecodeString(basicsKatexBase64)
		if err == nil {
			vm := goja.New()
			_, err = vm.RunString(string(compiler))
			if err == nil {
				basicsMathRuntime.vm = vm
				basicsMathRuntime.render, _ = goja.AssertFunction(vm.Get("katex").ToObject(vm).Get("renderToString"))
				if basicsMathRuntime.render == nil {
					err = fmt.Errorf("KaTeX renderer unavailable")
				}
			}
		}
		basicsMathRuntime.initErr = err
	}
	if basicsMathRuntime.initErr != nil {
		return "", basicsMathRuntime.initErr
	}
	vm := basicsMathRuntime.vm
	value, err := basicsMathRuntime.render(goja.Undefined(), vm.ToValue(source), vm.ToValue(map[string]any{
		"displayMode": display, "throwOnError": true, "trust": false, "maxExpand": 1000, "maxSize": 20, "output": "mathml", "strict": "ignore",
	}))
	if err != nil {
		return "", err
	}
	return value.String(), nil
}
