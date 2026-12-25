//go:build !js

package genui

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"sync"

	"github.com/egoist/mygo"
)

type desktopMermaidBackend struct {
	mu          sync.Mutex
	window      *mygo.Window
	view        *mygo.WebView
	closed      bool
	initialized bool
	off         []func()
}

func newMermaidBackend(window *mygo.Window) mermaidBackend {
	return &desktopMermaidBackend{window: window}
}
func defaultMermaidRenderer() func(context.Context, MermaidRequest) (MermaidResult, error) {
	return nil
}

func (b *desktopMermaidBackend) initialize(ctx context.Context) (*mygo.Page, error) {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return nil, errors.New("hidden WebView is closed")
	}
	if b.initialized && b.view != nil {
		p := b.view.Page()
		b.mu.Unlock()
		return p, nil
	}
	window := b.window
	b.mu.Unlock()
	if window == nil {
		return nil, errors.New("native host must provide NewMermaidEngine(window).Render")
	}
	// Use one initial, marked document navigation. A subsequent LoadHTML would
	// cancel about:blank and make its cancellation indistinguishable from a
	// failure of the actual engine document in MyGo's LoadError API.
	const document = `<!doctype html><html data-mygo-mermaid="ready"><head><meta charset="utf-8"><meta http-equiv="Content-Security-Policy" content="default-src 'none'; script-src 'unsafe-inline' 'unsafe-eval'; style-src 'unsafe-inline'; img-src data:; font-src data:; connect-src 'none'; object-src 'none'; base-uri 'none'; form-action 'none'"><title>Mermaid computation</title></head><body style="margin:0;width:960px"></body></html>`
	engineURL := "data:text/html;base64," + base64.StdEncoding.EncodeToString([]byte(document))
	view, err := window.NewWebView(mygo.WebViewOptions{URL: engineURL, Page: mygo.PageOptions{Untrusted: true}})
	if err != nil {
		return nil, err
	}
	page := view.Page()
	ready := make(chan struct{}, 4)
	failed := make(chan error, 1)
	callbacks := []func(){
		page.OnDidFinishLoad(func() {
			select {
			case ready <- struct{}{}:
			default:
			}
		}),
		page.OnDidFailLoad(func(err *mygo.LoadError) {
			// Only a cancelled, browser-created blank startup page is benign.
			// The requested data: engine document has a distinct URL; all of its
			// loading errors are returned, including operation cancellation.
			if runtime.GOOS == "windows" && err.URL == "about:blank" && err.Code == 9 {
				return
			}
			select {
			case failed <- err:
			default:
			}
		}),
		page.OnWillNavigate(func(event *mygo.NavigateEvent) {
			if event.URL != engineURL && event.URL != "about:blank" {
				event.PreventDefault()
			}
		}),
		page.OnPageTitleUpdated(func(event *mygo.TitleEvent) { event.PreventDefault() }),
	}
	page.SetWindowOpenHandler(func(mygo.WindowOpenRequest) *mygo.WindowOptions { return nil })
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		for _, off := range callbacks {
			off()
		}
		view.Destroy()
		return nil, errors.New("hidden WebView is closed")
	}
	b.view = view
	b.off = callbacks
	b.mu.Unlock()
	// A live, unplaced WebView still lays out DOM. display:none would destroy the
	// text measurements Mermaid needs; no browser surface is placed in the UI.
	for {
		select {
		case <-ctx.Done():
			b.discard(view)
			return nil, ctx.Err()
		case err := <-failed:
			b.discard(view)
			return nil, err
		case <-ready:
			value, err := page.EvalContext(ctx, `document.documentElement.getAttribute('data-mygo-mermaid') === 'ready'`)
			if err != nil {
				b.discard(view)
				return nil, err
			}
			if value != true {
				continue
			}
			// The official distribution declares a strict-mode global var and
			// exports it through globalThis. Neither a function nor strict eval
			// has script-global var semantics, so install a real inline script.
			boot, _ := json.Marshal(mermaidBootScript())
			bootstrap := "const script = document.createElement('script'); script.textContent = " + string(boot) + "; document.head.appendChild(script); script.remove(); if (typeof globalThis.__mygoMermaidRender !== 'function') throw new Error('Embedded official Mermaid script did not initialize');"
			if _, err := page.EvalContext(ctx, bootstrap); err != nil {
				b.discard(view)
				return nil, err
			}
			b.mu.Lock()
			b.initialized = true
			b.mu.Unlock()
			return page, nil
		}
	}
}

func (b *desktopMermaidBackend) Render(ctx context.Context, request MermaidRequest) (MermaidResult, error) {
	page, err := b.initialize(ctx)
	if err != nil {
		return MermaidResult{}, err
	}
	data, err := json.Marshal(request)
	if err != nil {
		return MermaidResult{}, err
	}
	value, err := page.EvalContext(ctx, "return JSON.stringify(await globalThis.__mygoMermaidRender("+string(data)+"))")
	if err != nil {
		return MermaidResult{}, err
	}
	text, ok := value.(string)
	if !ok {
		return MermaidResult{}, fmt.Errorf("hidden WebView returned %T instead of SVG result", value)
	}
	var result MermaidResult
	if err := json.Unmarshal([]byte(text), &result); err != nil {
		return MermaidResult{}, err
	}
	return result, nil
}

func (b *desktopMermaidBackend) discard(view *mygo.WebView) {
	b.mu.Lock()
	if b.view != view {
		b.mu.Unlock()
		return
	}
	callbacks := b.off
	b.off = nil
	b.view = nil
	b.initialized = false
	b.mu.Unlock()
	for _, off := range callbacks {
		off()
	}
	if !view.IsDestroyed() {
		view.Destroy()
	}
}

func (b *desktopMermaidBackend) Close() error {
	b.mu.Lock()
	b.closed = true
	view := b.view
	b.mu.Unlock()
	if view != nil {
		b.discard(view)
	}
	return nil
}
