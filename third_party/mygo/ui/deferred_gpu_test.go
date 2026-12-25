package ui

import (
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/internal/platform"
)

type deferredTestGPU struct {
	testGPU
	warmed int
}

func (g *deferredTestGPU) DeferFirstPresent() { g.warmed++ }

type deferredTestSurface struct {
	*testSurface
	native platform.SurfaceNative
}

func (s *deferredTestSurface) Native() platform.SurfaceNative { return s.native }

// Hold the posted callbacks until the test runs them on the surface owner.
// testSurface reports a nonzero HWND without opening a real window.
func deferredGPUHost(t *testing.T, create func() (gpuRenderer, error)) (*windowHost, *testSurface, func(), func() func()) {
	t.Helper()
	h, s, frame := gpuHost(t, create)
	h.deferGPU = true
	posted := make(chan func(), 8)
	h.conn.Post = func(f func()) { posted <- f }
	t.Cleanup(func() {
		if !h.detached {
			h.detach()
		}
	})
	return h, s, frame, func() func() {
		t.Helper()
		select {
		case f := <-posted:
			return f
		case <-time.After(time.Second):
			t.Fatal("surface owner received no callback")
			return nil
		}
	}
}

func TestDeferredGPUFirstFrameAndHandoff(t *testing.T) {
	gate := make(chan struct{})
	g := &deferredTestGPU{}
	var calls atomic.Int32
	h, s, frame, next := deferredGPUHost(t, func() (gpuRenderer, error) {
		calls.Add(1)
		select {
		case <-gate:
			return g, nil
		case <-time.After(time.Second):
			return nil, errors.New("device creation blocked the first frame")
		}
	})
	ready, accelerated := 0, false
	h.conn.Ready = func() { ready++ }
	h.rt.view = func(c *context) {
		coreBox(c).Size(20, 20).Draw(func(p *Painter, _ Rect) {
			accelerated = p.Accelerated()
			p.Accelerated() // A second query must not start another device.
		})
	}
	frame()
	next()() // Ready is posted while the device worker is still blocked.
	frame()
	if ready != 1 || accelerated || s.pixels != 2 || len(h.soft.Image.Pix) == 0 {
		t.Fatalf("pending: ready=%d accelerated=%v CPU frames=%d", ready, accelerated, s.pixels)
	}
	close(gate)
	install := next()
	if h.gpu != nil || g.warmed != 0 || g.frames != 0 {
		t.Fatal("device worker touched the presentation state before Post ran")
	}
	install()
	if h.gpu != g || g.warmed != 1 || !h.frameAsked || len(h.soft.Image.Pix) != 0 {
		t.Fatal("handoff did not warm the renderer, free CPU pixels and request a frame")
	}
	frame()
	if !accelerated || g.frames != 1 || s.pixels != 2 || calls.Load() != 1 {
		t.Fatalf("handoff: accelerated=%v GPU frames=%d CPU frames=%d creates=%d", accelerated, g.frames, s.pixels, calls.Load())
	}
	h.detach()
	if g.released != 1 {
		t.Fatalf("installed renderer released %d times", g.released)
	}
}

func TestDeferredGPUDetachBeforeInstall(t *testing.T) {
	g := &deferredTestGPU{}
	h, s, frame, next := deferredGPUHost(t, func() (gpuRenderer, error) { return g, nil })
	frame()
	install := next()
	h.detach()
	install()
	frame()
	if g.released != 1 || g.warmed != 0 || h.gpu != nil || s.pixels != 1 {
		t.Fatalf("closed window kept a late device: released=%d warmed=%d CPU frames=%d", g.released, g.warmed, s.pixels)
	}
}

func TestDeferredGPURejectsReplacedHWND(t *testing.T) {
	g := &deferredTestGPU{}
	h, s, frame, next := deferredGPUHost(t, func() (gpuRenderer, error) { return g, nil })
	frame()
	install := next()
	h.conn.Surface = &deferredTestSurface{s, platform.SurfaceNative{HWND: 2}}
	install()
	if g.released != 1 || g.warmed != 0 || h.gpu != nil {
		t.Fatalf("device for a different HWND was retained: %+v", g)
	}
}

func TestDeferredGPUComposedSurfaceStillStartsSynchronously(t *testing.T) {
	g := &deferredTestGPU{}
	h, s, frame, _ := deferredGPUHost(t, func() (gpuRenderer, error) { return g, nil })
	h.conn.Surface = &deferredTestSurface{s, platform.SurfaceNative{HWND: 1, Composed: true}}
	frame()
	if h.gpu != g || g.frames != 1 || g.warmed != 0 || s.pixels != 0 {
		t.Fatalf("composed surface used a temporary CPU frame: GPU=%+v CPU frames=%d", g, s.pixels)
	}
}

func TestDeferredGPURejectsStaleEpoch(t *testing.T) {
	for _, event := range []struct {
		name string
		ev   platform.SurfaceEvent
	}{
		{"renew", platform.SurfaceEvent{Kind: platform.SurfaceRenew}},
		{"low-memory", platform.SurfaceEvent{Kind: platform.SurfaceLowMemory}},
	} {
		t.Run(event.name, func(t *testing.T) {
			old, current := &deferredTestGPU{}, &deferredTestGPU{}
			var calls atomic.Int32
			h, s, frame, next := deferredGPUHost(t, func() (gpuRenderer, error) {
				if calls.Add(1) == 1 {
					return old, nil
				}
				return current, nil
			})
			frame()
			stale := next()
			h.event(event.ev) // The native handle stays the same.
			frame()
			next()()
			stale() // Finishing out of order cannot replace the new device.
			frame()
			if h.gpu != current || old.released != 1 || old.warmed != 0 || current.released != 0 || current.frames != 1 || s.pixels != 2 {
				t.Fatalf("stale device after %s: old=%+v current=%+v CPU frames=%d", event.name, old, current, s.pixels)
			}
		})
	}
}

func TestDeferredGPUFailureStaysInMemory(t *testing.T) {
	var calls atomic.Int32
	h, s, frame, next := deferredGPUHost(t, func() (gpuRenderer, error) {
		calls.Add(1)
		// The Windows factory returns a typed nil *Renderer on failure.
		return (*deferredTestGPU)(nil), errors.New("no device")
	})
	frame()
	next()()
	h.event(platform.SurfaceEvent{Kind: platform.SurfaceLowMemory})
	frame()
	frame()
	if h.gpu != nil || !h.gpuTried || !h.retryAt.IsZero() || calls.Load() != 1 || s.pixels != 3 {
		t.Fatalf("failed startup: renderer=%v retry=%v creates=%d CPU frames=%d", h.gpu, h.retryAt, calls.Load(), s.pixels)
	}
}
