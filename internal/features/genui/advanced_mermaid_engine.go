package genui

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/egoist/mygo"
)

// MermaidRequest is rendered by the original Mermaid engine. Width and fonts
// participate in layout and the cache key, just as theme colors do.
type MermaidRequest struct {
	Code       string  `json:"code"`
	FontFamily string  `json:"fontFamily"`
	FontSize   float32 `json:"fontSize"`
	Width      float32 `json:"width"`
	Dark       bool    `json:"dark"`
	Text       string  `json:"text"`
	Muted      string  `json:"muted"`
	Surface    string  `json:"surface"`
	Border     string  `json:"border"`
	Accent     string  `json:"accent"`
}

type MermaidLink struct {
	Href  string `json:"href"`
	Title string `json:"title"`
}

// MermaidResult contains SVG geometry, never a browser screenshot or HTML view.
// Warnings describe SVG features the native renderer cannot draw completely.
type MermaidResult struct {
	SVG      string        `json:"svg"`
	Warnings []string      `json:"warnings,omitempty"`
	Links    []MermaidLink `json:"links,omitempty"`
}

//go:embed vendor/mermaid-11.16.0.min.js
var mermaidOfficialJS string

//go:embed vendor/mermaid-native.js
var mermaidNativeJS string

//go:embed vendor/LICENSE-mermaid.txt
var mermaidLicense string

const mermaidEngineVersion = "11.16.0"

// mermaidBootScript deliberately keeps the original distribution unchanged.
// The only adapter turns its completed SVG/CSS into SVG presentation attributes.
func mermaidBootScript() string {
	return "/*\n" + mermaidLicense + "\n*/\n" + mermaidOfficialJS + "\n;globalThis.__mygoMermaidAPI = mermaid;\n" + mermaidNativeJS
}

type mermaidBackend interface {
	Render(context.Context, MermaidRequest) (MermaidResult, error)
	Close() error
}

type mermaidCacheEntry struct {
	key    [32]byte
	result MermaidResult
}

// MermaidEngine owns one hidden script engine per window and a bounded SVG
// cache. Its Render method is safe for concurrent callers and never blocks the
// UI thread: callers launch rendering from a worker, as the native view does.
type MermaidEngine struct {
	ctx     context.Context
	cancel  context.CancelFunc
	backend mermaidBackend
	gate    chan struct{}
	mu      sync.Mutex
	cache   []mermaidCacheEntry
	held    int
	closed  bool
	off     func()
}

// NewMermaidEngine creates a lazy official-engine renderer. On desktop window
// must show native Content. Its hidden WebView is never passed to ui.WebView;
// only the returned SVG is shown. A browser build uses its current document.
// The engine closes automatically with window, or explicitly through Close.
func NewMermaidEngine(window *mygo.Window) *MermaidEngine {
	ctx, cancel := context.WithCancel(context.Background())
	e := &MermaidEngine{ctx: ctx, cancel: cancel, backend: newMermaidBackend(window), gate: make(chan struct{}, 1)}
	if window != nil {
		e.off = window.OnClosed(func() { _ = e.Close() })
	}
	return e
}

func (e *MermaidEngine) Render(ctx context.Context, request MermaidRequest) (MermaidResult, error) {
	if e == nil {
		return MermaidResult{}, errors.New("Mermaid official engine is not configured")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if strings.TrimSpace(request.Code) == "" {
		return MermaidResult{}, errors.New("Mermaid source is empty")
	}
	if len(request.Code) > 64<<10 {
		return MermaidResult{}, errors.New("Mermaid source exceeds 64 KiB")
	}
	ctx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(e.ctx, cancel)
	defer stop()
	defer cancel()
	select {
	case e.gate <- struct{}{}:
	case <-ctx.Done():
		return MermaidResult{}, ctx.Err()
	}
	defer func() { <-e.gate }()
	if err := ctx.Err(); err != nil {
		return MermaidResult{}, err
	}
	raw, _ := json.Marshal(request)
	key := sha256.Sum256(raw)
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return MermaidResult{}, errors.New("Mermaid engine is closed")
	}
	for _, entry := range e.cache {
		if entry.key == key {
			e.mu.Unlock()
			return entry.result, nil
		}
	}
	e.mu.Unlock()
	result, err := e.backend.Render(ctx, request)
	if err != nil {
		return MermaidResult{}, fmt.Errorf("Mermaid %s: %w", mermaidEngineVersion, err)
	}
	if strings.TrimSpace(result.SVG) == "" {
		return MermaidResult{}, errors.New("Mermaid returned no SVG")
	}
	if len(result.SVG) > 8<<20 {
		return MermaidResult{}, errors.New("Mermaid SVG exceeds 8 MiB")
	}
	e.mu.Lock()
	if !e.closed {
		for len(e.cache) > 0 && (len(e.cache) >= 48 || e.held+len(result.SVG) > 16<<20) {
			e.held -= len(e.cache[0].result.SVG)
			e.cache = e.cache[1:]
		}
		e.cache = append(e.cache, mermaidCacheEntry{key, result})
		e.held += len(result.SVG)
	}
	e.mu.Unlock()
	return result, nil
}

func (e *MermaidEngine) Close() error {
	if e == nil {
		return nil
	}
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return nil
	}
	e.closed = true
	off := e.off
	e.off = nil
	e.cache = nil
	e.held = 0
	e.mu.Unlock()
	e.cancel()
	if off != nil {
		off()
	}
	return e.backend.Close()
}
