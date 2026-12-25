//go:build windows

package app

import (
	"os"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/egoist/mygo"
)

var (
	lyricUser32         = syscall.NewLazyDLL("user32.dll")
	lyricOle32          = syscall.NewLazyDLL("ole32.dll")
	lyricGUIThread      = lyricUser32.NewProc("GetGUIThreadInfo")
	lyricWindowRect     = lyricUser32.NewProc("GetWindowRect")
	lyricClientToScreen = lyricUser32.NewProc("ClientToScreen")
	lyricWindowPID      = lyricUser32.NewProc("GetWindowThreadProcessId")
	lyricClassName      = lyricUser32.NewProc("GetClassNameW")
)

type lyricPixels struct{ left, top, right, bottom int32 }

func (r lyricPixels) valid() bool { return r.left < r.right && r.top < r.bottom }

type lyricThreadInfo struct {
	size, flags                               uint32
	active, focus, capture, menu, move, caret uintptr
	caretRect                                 lyricPixels
}

func lyricForeground() (g lyricThreadInfo) {
	g.size = uint32(unsafe.Sizeof(g))
	if ok, _, _ := lyricGUIThread.Call(0, uintptr(unsafe.Pointer(&g))); ok == 0 {
		return lyricThreadInfo{}
	}
	return g
}

func lyricNativeEditor(name string) bool {
	name = strings.ToLower(name)
	return name == "edit" || strings.HasPrefix(name, "richedit") || strings.HasPrefix(name, "windowsforms10.edit.")
}

// Only window class, focus and geometry are needed. Never request a control's
// name, contents or selection. MyGo knows the geometry of its own composer.
func pocketFocusedInput(w *mygo.Window) (mygo.Rectangle, bool) {
	if w == nil || w.IsDestroyed() {
		return mygo.Rectangle{}, false
	}
	g := lyricForeground()
	var pid uint32
	if g.focus == 0 || g.active == 0 {
		return mygo.Rectangle{}, false
	}
	lyricWindowPID.Call(g.focus, uintptr(unsafe.Pointer(&pid)))
	if pid == 0 || pid == uint32(os.Getpid()) {
		return mygo.Rectangle{}, false
	}
	var panel, app, box lyricPixels
	lyricWindowRect.Call(w.NativeHandle(), uintptr(unsafe.Pointer(&panel)))
	lyricWindowRect.Call(g.active, uintptr(unsafe.Pointer(&app)))
	if !panel.valid() || !app.valid() || app.right <= panel.left || app.bottom <= panel.top || app.left >= panel.right || app.top >= panel.bottom {
		return mygo.Rectangle{}, false
	}
	var class [128]uint16
	lyricClassName.Call(g.focus, uintptr(unsafe.Pointer(&class[0])), uintptr(len(class)))
	if lyricNativeEditor(syscall.UTF16ToString(class[:])) {
		lyricWindowRect.Call(g.focus, uintptr(unsafe.Pointer(&box)))
	} else {
		box = lyricInputCache.query(g.focus)
	}
	caret := false
	if !box.valid() && g.caret != 0 && g.caretRect.bottom > g.caretRect.top {
		box = g.caretRect
		if ok, _, _ := lyricClientToScreen.Call(g.caret, uintptr(unsafe.Pointer(&box.left))); ok == 0 {
			return mygo.Rectangle{}, false
		}
		box.right = box.left + max(1, g.caretRect.right-g.caretRect.left)
		box.bottom = box.top + g.caretRect.bottom - g.caretRect.top
		caret = true
	}
	if !box.valid() {
		return mygo.Rectangle{}, false
	}
	return lyricInputDIP(panel, w.Bounds(), box, caret)
}

// MyGo anchors each monitor at its own DIP origin. Anchor the conversion to
// the lyric window's two rectangles instead of scaling desktop coordinates.
func lyricInputDIP(panel lyricPixels, bounds mygo.Rectangle, box lyricPixels, caret bool) (mygo.Rectangle, bool) {
	if !panel.valid() || !box.valid() || bounds.Width <= 0 || bounds.Height <= 0 {
		return mygo.Rectangle{}, false
	}
	pw, ph := int(panel.right-panel.left), int(panel.bottom-panel.top)
	x1 := int(box.left-panel.left) * bounds.Width / pw
	x2 := (int(box.right-panel.left)*bounds.Width + pw - 1) / pw
	y1 := int(box.top-panel.top) * bounds.Height / ph
	y2 := (int(box.bottom-panel.top)*bounds.Height + ph - 1) / ph
	if caret {
		// A custom editor may expose only its insertion point.
		x1, x2 = x1-96, x2+96
		y1, y2 = y1-10, y2+10
	}
	x1, x2 = max(0, x1), min(bounds.Width, x2)
	y1, y2 = max(0, y1), min(bounds.Height, y2)
	if x1 >= x2 || y1 >= y2 {
		return mygo.Rectangle{}, false
	}
	return mygo.Rectangle{X: bounds.X + x1, Y: bounds.Y + y1, Width: x2 - x1, Height: y2 - y1}, true
}

// Browser and custom controls can share an HWND. Sample the focused Edit
// element off the render thread. Only one request may be outstanding. No
// event hook, polling thread or COM reference survives idle playback.
type lyricFocusCache struct {
	sync.Mutex
	focus   uintptr
	updated time.Time
	box     lyricPixels
	request chan struct{}
}

var lyricInputCache lyricFocusCache

func (q *lyricFocusCache) query(focus uintptr) lyricPixels {
	q.Lock()
	defer q.Unlock()
	now := time.Now()
	if q.focus != focus {
		q.focus, q.box, q.updated = focus, lyricPixels{}, time.Time{}
	}
	if q.request == nil {
		q.request = make(chan struct{}, 1)
		go q.run(q.request)
	}
	if now.Sub(q.updated) >= 120*time.Millisecond {
		select {
		case q.request <- struct{}{}:
		default:
		}
	}
	if now.Sub(q.updated) > 400*time.Millisecond {
		return lyricPixels{}
	}
	return q.box
}

type lyricAutomation struct{ table *[44]uintptr }

func (a *lyricAutomation) read(slot int, out unsafe.Pointer) bool {
	hr, _, _ := syscall.SyscallN(a.table[slot], uintptr(unsafe.Pointer(a)), uintptr(out))
	return int32(hr) >= 0
}

func (a *lyricAutomation) release() {
	syscall.SyscallN(a.table[2], uintptr(unsafe.Pointer(a)))
}

func (a *lyricAutomation) edit() lyricPixels {
	var element *lyricAutomation
	if a == nil || !a.read(8, unsafe.Pointer(&element)) || element == nil { // GetFocusedElement
		return lyricPixels{}
	}
	defer element.release()
	var kind int32
	var rect lyricPixels
	// CurrentControlType == UIA_EditControlTypeId, CurrentBoundingRectangle.
	if !element.read(21, unsafe.Pointer(&kind)) || kind != 50004 || !element.read(43, unsafe.Pointer(&rect)) {
		return lyricPixels{}
	}
	return rect
}

func (q *lyricFocusCache) run(jobs chan struct{}) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var client *lyricAutomation
	if hr, _, _ := lyricOle32.NewProc("CoInitializeEx").Call(0, 0); int32(hr) >= 0 {
		defer lyricOle32.NewProc("CoUninitialize").Call()
		cls := syscall.GUID{Data1: 0xff48dba4, Data2: 0x60ef, Data3: 0x4201, Data4: [8]byte{0xaa, 0x87, 0x54, 0x10, 0x3e, 0xef, 0x59, 0x4e}}
		iid := syscall.GUID{Data1: 0x30cbe57d, Data2: 0xd9d0, Data3: 0x452a, Data4: [8]byte{0xab, 0x13, 0x7a, 0xc5, 0xac, 0x48, 0x25, 0xee}}
		hr, _, _ := lyricOle32.NewProc("CoCreateInstance").Call(uintptr(unsafe.Pointer(&cls)), 0, 1, uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&client)))
		if int32(hr) >= 0 && client != nil {
			defer client.release()
		} else {
			client = nil
		}
	}
	for {
		select {
		case <-jobs:
			q.Lock()
			focus, updated := q.focus, q.updated
			q.Unlock()
			now := time.Now()
			if now.Sub(updated) < 120*time.Millisecond || lyricForeground().focus != focus {
				continue
			}
			box := client.edit()
			if lyricForeground().focus != focus {
				continue
			}
			q.Lock()
			if q.focus == focus {
				q.updated, q.box = now, box
			}
			q.Unlock()
		case <-time.After(time.Second):
			q.Lock()
			if len(jobs) == 0 {
				q.request = nil
				q.Unlock()
				return
			}
			q.Unlock()
		}
	}
}
