package genui

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

type advancedMermaidRecordingBackend struct {
	mu     sync.Mutex
	calls  int
	closed bool
	render func(context.Context, MermaidRequest) (MermaidResult, error)
}

func (b *advancedMermaidRecordingBackend) Render(ctx context.Context, r MermaidRequest) (MermaidResult, error) {
	b.mu.Lock()
	b.calls++
	render := b.render
	b.mu.Unlock()
	return render(ctx, r)
}
func (b *advancedMermaidRecordingBackend) Close() error {
	b.mu.Lock()
	b.closed = true
	b.mu.Unlock()
	return nil
}

func TestAdvancedMermaidVendorIsOriginalFixedDistribution(t *testing.T) {
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(mermaidOfficialJS)))
	if digest != "74d7c46dabca328c2294733910a8aa1ed0c37451776e8d5295da38a2b758fb9b" {
		t.Fatalf("official Mermaid 11.16.0 bundle changed: %s", digest)
	}
	if !strings.Contains(mermaidLicense, "MIT") || !strings.Contains(mermaidBootScript(), mermaidLicense) {
		t.Fatal("original engine license is absent from the embedded distribution")
	}
}

func TestAdvancedMermaidEngineCacheCancellationAndClose(t *testing.T) {
	// This backend only tests the engine's cache/lifetime contract. Full DSL and
	// native geometry are independently tested against the actual official JS.
	backend := &advancedMermaidRecordingBackend{render: func(context.Context, MermaidRequest) (MermaidResult, error) {
		return MermaidResult{SVG: `<svg xmlns="http://www.w3.org/2000/svg" width="100" height="100"><rect width="100" height="100"/></svg>`}, nil
	}}
	engine := NewMermaidEngine(nil)
	engine.backend = backend
	request := MermaidRequest{Code: "flowchart LR\nA-->B", Width: 800, FontFamily: "Segoe UI", FontSize: 13, Text: "#172033"}
	if _, err := engine.Render(context.Background(), request); err != nil {
		t.Fatal(err)
	}
	if _, err := engine.Render(context.Background(), request); err != nil {
		t.Fatal(err)
	}
	backend.mu.Lock()
	calls := backend.calls
	backend.mu.Unlock()
	if calls != 1 {
		t.Fatalf("identical diagram recomputed %d times", calls)
	}
	request.Width = 960
	if _, err := engine.Render(context.Background(), request); err != nil {
		t.Fatal(err)
	}
	request.FontSize = 16
	if _, err := engine.Render(context.Background(), request); err != nil {
		t.Fatal(err)
	}
	request.Text = "#abcdef"
	if _, err := engine.Render(context.Background(), request); err != nil {
		t.Fatal(err)
	}
	backend.mu.Lock()
	calls = backend.calls
	backend.mu.Unlock()
	if calls != 4 {
		t.Fatalf("layout/font/theme did not invalidate the real geometry cache: %d calls", calls)
	}
	for i := 0; i < 55; i++ {
		request.Code = fmt.Sprintf("flowchart LR\nA%d-->B", i)
		if _, err := engine.Render(context.Background(), request); err != nil {
			t.Fatal(err)
		}
	}
	engine.mu.Lock()
	entries, held := len(engine.cache), engine.held
	engine.mu.Unlock()
	if entries > 48 || held > 16<<20 {
		t.Fatalf("unbounded SVG cache: %d entries, %d bytes", entries, held)
	}
	started := make(chan struct{})
	backend.mu.Lock()
	backend.render = func(ctx context.Context, _ MermaidRequest) (MermaidResult, error) {
		close(started)
		<-ctx.Done()
		return MermaidResult{}, ctx.Err()
	}
	backend.mu.Unlock()
	outcome := make(chan error, 1)
	request.Code = "flowchart LR\nClosing-->Window"
	go func() { _, err := engine.Render(context.Background(), request); outcome <- err }()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("engine render did not start")
	}
	if err := engine.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-outcome:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("window lifetime did not cancel pending engine work: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("closed engine retained pending render")
	}
	backend.mu.Lock()
	closed := backend.closed
	backend.mu.Unlock()
	if !closed {
		t.Fatal("engine did not close hidden backend")
	}
	if _, err := engine.Render(context.Background(), request); err == nil {
		t.Fatal("closed engine rendered again")
	}
	if err := engine.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestAdvancedMermaidUnmountCancelsWorker(t *testing.T) {
	n := Node{Type: "mermaid", Fields: map[string]any{"code": "flowchart LR\nA-->B"}}
	started, cancelled := make(chan struct{}), make(chan struct{})
	show := true
	render := func(ctx context.Context, _ MermaidRequest) (MermaidResult, error) {
		close(started)
		<-ctx.Done()
		close(cancelled)
		return MermaidResult{}, ctx.Err()
	}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).FillWidth().Children(func() {
			if show {
				advancedOfficialMermaid(c, n, Options{Mermaid: render})
			}
		})
	}, 500, 300)
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("native Mermaid worker did not start")
	}
	// Removing the owning native element invokes its Local Close hook.
	show = false
	tt.Frame()
	select {
	case <-cancelled:
	case <-time.After(5 * time.Second):
		t.Fatal("unmount did not cancel native Mermaid worker")
	}
	if tt.HasText("Mermaid 无法绘制") {
		t.Fatal("unmounted asynchronous error leaked into the replacement component")
	}
}
