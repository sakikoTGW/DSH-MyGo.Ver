//go:build js && wasm

package genui

import (
	"fmt"
	"syscall/js"
)

var advancedDiagramBrowserRuntime struct {
	Ready   bool
	Resolve js.Value
	Error   error
}

// A Function-local scope keeps every bundle variable private. It evaluates only
// the same embedded official pure module as desktop; specs enter as JSON data.
// Browser-native Intl.Segmenter supplies the official grapheme semantics without
// running a JavaScript interpreter inside Go/WASM on the UI thread.
func advancedCreateBrowserDiagramResolver() (resolve js.Value, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("official browser diagram initialization: %v", recovered)
		}
	}()
	factory := js.Global().Get("Function").New("\"use strict\";\n" + advancedDiagramJS + "\nreturn MyGoOfficialDiagram.resolveJSON;")
	resolve = factory.Invoke()
	if resolve.Type() != js.TypeFunction {
		return js.Undefined(), fmt.Errorf("official diagram export is absent")
	}
	return resolve, nil
}

// advancedOfficialDiagramJSON owns synchronization and the shared exact-input
// cache. The browser executes its own JavaScript directly; drawing stays native.
func advancedEvaluateDiagramJSON(raw, moved string) (result string, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("official browser diagram calculation: %v", recovered)
		}
	}()
	state := &advancedDiagramBrowserRuntime
	if !state.Ready {
		state.Ready = true
		state.Resolve, state.Error = advancedCreateBrowserDiagramResolver()
	}
	if state.Error != nil {
		return "", state.Error
	}
	value := state.Resolve.Invoke(raw, moved)
	if value.Type() != js.TypeString {
		return "", fmt.Errorf("official diagram result is not JSON text")
	}
	return value.String(), nil
}
