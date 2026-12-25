//go:build js && wasm

package genui

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"syscall/js"

	"github.com/egoist/mygo"
)

// Browser builds execute the same embedded official distribution and adapter.
// No local HTTP server, external CDN, screenshot, or DOM display is involved.
var browserMermaidRuntime sync.Mutex
var browserDefaultMermaid = NewMermaidEngine(nil)

type browserMermaidBackend struct{}

func newMermaidBackend(_ *mygo.Window) mermaidBackend { return &browserMermaidBackend{} }

func defaultMermaidRenderer() func(context.Context, MermaidRequest) (MermaidResult, error) {
	return browserDefaultMermaid.Render
}
func (*browserMermaidBackend) Close() error { return nil }

func (*browserMermaidBackend) Render(ctx context.Context, request MermaidRequest) (result MermaidResult, err error) {
	browserMermaidRuntime.Lock()
	defer browserMermaidRuntime.Unlock()
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("browser Mermaid engine: %v", recovered)
		}
	}()
	if err := ctx.Err(); err != nil {
		return result, err
	}
	global := js.Global()
	if global.Get("document").IsUndefined() {
		return result, fmt.Errorf("browser document is unavailable")
	}
	if global.Get("__mygoMermaidRender").Type() != js.TypeFunction {
		// Strict eval/function scopes do not publish var declarations globally.
		// A real inline script preserves the original distribution's semantics.
		document := global.Get("document")
		script := document.Call("createElement", "script")
		script.Set("textContent", mermaidBootScript())
		document.Get("head").Call("appendChild", script)
		script.Call("remove")
		if global.Get("__mygoMermaidRender").Type() != js.TypeFunction {
			return result, fmt.Errorf("embedded official Mermaid script did not initialize (check the host Content Security Policy)")
		}
	}
	raw, err := json.Marshal(request)
	if err != nil {
		return result, err
	}
	argument := global.Get("JSON").Call("parse", string(raw))
	promise := global.Get("__mygoMermaidRender").Invoke(argument)
	type completion struct {
		text string
		err  error
	}
	done := make(chan completion, 1)
	var resolve, reject js.Func
	var once sync.Once
	release := func() { once.Do(func() { resolve.Release(); reject.Release() }) }
	resolve = js.FuncOf(func(_ js.Value, args []js.Value) any {
		defer release()
		if len(args) == 0 {
			done <- completion{err: fmt.Errorf("Mermaid returned no SVG result")}
		} else {
			done <- completion{text: global.Get("JSON").Call("stringify", args[0]).String()}
		}
		return nil
	})
	reject = js.FuncOf(func(_ js.Value, args []js.Value) any {
		defer release()
		message := "Mermaid rendering failed"
		if len(args) > 0 {
			if args[0].Type() == js.TypeString {
				message = args[0].String()
			} else if !args[0].Get("message").IsUndefined() {
				message = args[0].Get("message").String()
			}
		}
		done <- completion{err: fmt.Errorf("%s", message)}
		return nil
	})
	promise.Call("then", resolve, reject)
	select {
	case <-ctx.Done():
		return result, ctx.Err()
	case outcome := <-done:
		if outcome.err != nil {
			return result, outcome.err
		}
		err = json.Unmarshal([]byte(outcome.text), &result)
		return result, err
	}
}
