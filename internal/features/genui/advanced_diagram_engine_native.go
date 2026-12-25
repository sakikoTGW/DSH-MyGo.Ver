//go:build !js || !wasm

package genui

import (
	"fmt"
	"time"

	"github.com/dop251/goja"
	"github.com/go-text/typesetting/segmenter"
)

var advancedDiagramNativeRuntime struct {
	Runtime *goja.Runtime
	Resolve goja.Callable
	Error   error
}

func advancedDiagramGraphemes(text string) []string {
	runes := []rune(text)
	var segments segmenter.Segmenter
	segments.Init(runes)
	iterator := segments.GraphemeIterator()
	starts := []int{}
	for iterator.Next() {
		starts = append(starts, iterator.Grapheme().Offset)
	}
	starts = append(starts, len(runes))
	out := make([]string, 0, len(starts)-1)
	for i := 1; i < len(starts); i++ {
		out = append(out, string(runes[starts[i-1]:starts[i]]))
	}
	return out
}

// advancedOfficialDiagramJSON owns synchronization and the shared exact-input
// cache. Desktop execution stays in Goja with the existing interrupt guard.
func advancedEvaluateDiagramJSON(raw, moved string) (string, error) {
	state := &advancedDiagramNativeRuntime
	if state.Runtime == nil && state.Error == nil {
		vm := goja.New()
		state.Error = vm.Set("__mygoDiagramGraphemes", advancedDiagramGraphemes)
		if state.Error == nil {
			// Intl.Segmenter is the sole host facility in official geometry.ts.
			// Native supplies the same Unicode grapheme segmenter as MyGo text.
			_, state.Error = vm.RunString(`globalThis.Intl = {Segmenter: class { segment(text) { return Array.from(__mygoDiagramGraphemes(String(text)), segment => ({segment})); } }};`)
		}
		if state.Error == nil {
			_, state.Error = vm.RunString(advancedDiagramJS)
		}
		if state.Error == nil {
			obj := vm.Get("MyGoOfficialDiagram").ToObject(vm)
			var ok bool
			state.Resolve, ok = goja.AssertFunction(obj.Get("resolveJSON"))
			if !ok {
				state.Error = fmt.Errorf("official diagram export is absent")
			} else {
				state.Runtime = vm
			}
		}
	}
	if state.Error != nil {
		return "", state.Error
	}
	vm := state.Runtime
	interrupted := make(chan struct{})
	timer := time.AfterFunc(time.Second, func() { vm.Interrupt("official diagram calculation exceeded 1s"); close(interrupted) })
	value, err := state.Resolve(goja.Undefined(), vm.ToValue(raw), vm.ToValue(moved))
	if !timer.Stop() {
		<-interrupted
	}
	vm.ClearInterrupt()
	if err != nil {
		return "", err
	}
	return value.String(), nil
}
