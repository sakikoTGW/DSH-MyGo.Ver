//go:build js && wasm

package genui

import (
	"encoding/base64"
	"fmt"
	"syscall/js"
)

// Only compilation changes platforms: the same embedded official KaTeX emits
// MathML for the unchanged native decoder, shaping and painter. Keep its UMD
// CommonJS bindings local so existing host globals are neither read nor replaced.
// Access is serialized by basicsMathCache.
var basicsMathRuntime struct {
	initialized bool
	render      js.Value
	initErr     error
}

func basicsMathMarkup(source string, display bool) (markup string, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			markup = ""
			err = fmt.Errorf("KaTeX: %v", recovered)
			if basicsMathRuntime.render.Type() != js.TypeFunction {
				basicsMathRuntime.initErr = err
			}
		}
	}()
	if !basicsMathRuntime.initialized {
		basicsMathRuntime.initialized = true
		compiler, decodeErr := base64.StdEncoding.DecodeString(basicsKatexBase64)
		if decodeErr != nil {
			basicsMathRuntime.initErr = decodeErr
		} else {
			factory := js.Global().Get("Function").New("\"use strict\";const module={exports:{}};const exports=module.exports;const define=undefined;const self=undefined;\n" + string(compiler) + "\nreturn module.exports;")
			engine := factory.Invoke()
			basicsMathRuntime.render = engine.Get("renderToString")
			if basicsMathRuntime.render.Type() != js.TypeFunction {
				basicsMathRuntime.initErr = fmt.Errorf("KaTeX renderer unavailable")
			}
		}
	}
	if basicsMathRuntime.initErr != nil {
		return "", basicsMathRuntime.initErr
	}
	value := basicsMathRuntime.render.Invoke(source, map[string]any{
		"displayMode": display, "throwOnError": true, "trust": false, "maxExpand": 1000, "maxSize": 20, "output": "mathml", "strict": "ignore",
	})
	return value.String(), nil
}
