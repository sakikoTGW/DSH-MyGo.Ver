//go:build js

package web

import (
	"syscall/js"
	"testing"

	"github.com/egoist/mygo/internal/platform"
)

// Surface-close checks need real event targets, ResizeObserver and WebGL.
// They skip under Node and run in a browser with the package's wasm test binary.
func TestSurfaceCloseReleasesBrowserResources(t *testing.T) {
	if js.Global().Get("document").IsUndefined() {
		t.Skip("requires a browser document")
	}
	b := New()
	var drawn, cancelled int
	for i := range 64 {
		h := &closeHandler{}
		w, err := newWindow(b, &platform.WindowOptions{Surface: true}, h)
		if err != nil {
			t.Fatal(err)
		}
		h.s = w.s
		w.ShowInactive()
		if w.s.gl == nil {
			t.Fatal("requires real WebGL 2")
		}
		canvas, input := w.s.canvas, w.s.input
		context := canvas.Call("getContext", "webgl2")
		if i%3 == 0 {
			cancelled++ // Close while its first animation frame is pending.
		} else {
			browserFrame()
			if h.frames == 0 {
				t.Fatal("the live surface did not receive its animation frame")
			}
			drawn++
			w.s.RequestFrame() // Also cancel an already-drawn surface's frame.
		}
		w.Close()
		w.Close()
		if !context.Call("isContextLost").Bool() {
			t.Fatal("closed canvas retains an active WebGL context")
		}
		if w.s.pending || len(w.s.listeners) != 0 || len(w.s.funcs) != 0 || !w.s.observer.IsUndefined() {
			t.Fatal("surface retains browser event sources after close")
		}
		before := h.events
		// Retain detached targets and deliver the events that used to call
		// released Go functions, including forced loss of older contexts.
		for _, name := range []string{"webglcontextlost", "webglcontextrestored", "pointerleave"} {
			canvas.Call("dispatchEvent", js.Global().Get("Event").New(name))
		}
		input.Call("dispatchEvent", js.Global().Get("Event").New("focus"))
		js.Global().Call("dispatchEvent", js.Global().Get("Event").New("resize"))
		js.Global().Get("document").Call("dispatchEvent", js.Global().Get("Event").New("visibilitychange"))
		w.s.RequestFrame()
		browserFrame()
		if h.events != before || w.s.pending {
			t.Fatal("a closed surface handled events or scheduled another frame")
		}
	}
	t.Logf("closed 64 real contexts: %d drawn, %d closed before first frame", drawn, cancelled)
}

type closeHandler struct {
	platform.WindowHandler
	s      *surface
	events int
	frames int
}

func (h *closeHandler) Closed() {}
func (h *closeHandler) SurfaceEvent(e platform.SurfaceEvent) bool {
	h.events++
	if e.Kind == platform.SurfaceFrame {
		h.frames++
		// Allocate actual renderer textures, shaders and uniform locations.
		pix := []byte{0, 0, 255, 255, 0, 255, 0, 255, 255, 0, 0, 255, 0, 255, 255, 255}
		h.s.PresentPixels(pix, 8, 2, 2)
	}
	return true
}

func browserFrame() {
	done := make(chan struct{})
	f := js.FuncOf(func(js.Value, []js.Value) any {
		close(done)
		return nil
	})
	js.Global().Call("requestAnimationFrame", f)
	<-done
	f.Release()
}
