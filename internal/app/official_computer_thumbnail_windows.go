package app

import (
	"math"
	"os"
	"syscall"
	"unsafe"

	"github.com/egoist/mygo/ui"
)

const computerPreviewSupported = true

var (
	previewDWM        = syscall.NewLazyDLL("dwmapi.dll")
	previewRegister   = previewDWM.NewProc("DwmRegisterThumbnail")
	previewUnregister = previewDWM.NewProc("DwmUnregisterThumbnail")
	previewSourceSize = previewDWM.NewProc("DwmQueryThumbnailSourceSize")
	previewUpdate     = previewDWM.NewProc("DwmUpdateThumbnailProperties")
	previewUser       = syscall.NewLazyDLL("user32.dll")
	previewOwner      = previewUser.NewProc("GetWindowThreadProcessId")
	previewClientRect = previewUser.NewProc("GetClientRect")
	previewVisible    = previewUser.NewProc("IsWindowVisible")
	previewIconic     = previewUser.NewProc("IsIconic")
	previewDesktop    = previewUser.NewProc("GetDesktopWindow")
	previewShell      = previewUser.NewProc("GetShellWindow")
)

type previewRect struct{ left, top, right, bottom int32 }
type previewProperties struct {
	flags               uint32
	destination, source previewRect
	opacity             byte
	_                   [3]byte
	visible, clientOnly int32
}

type dwmThumbnail struct {
	source, destination, handle uintptr
	pid                         uint32
	last                        previewRect
}

func newComputerThumbnail(id uint32) computerThumbnail {
	hwnd := uintptr(id)
	desktop, _, _ := previewDesktop.Call()
	shell, _, _ := previewShell.Call()
	if hwnd == 0 || hwnd == desktop || hwnd == shell {
		return nil
	}
	p := &dwmThumbnail{source: hwnd}
	previewOwner.Call(hwnd, uintptr(unsafe.Pointer(&p.pid)))
	if p.pid == 0 || p.pid == uint32(os.Getpid()) {
		return nil
	}
	return p
}

func (p *dwmThumbnail) alive() bool {
	var pid uint32
	previewOwner.Call(p.source, uintptr(unsafe.Pointer(&pid)))
	return pid != 0 && pid == p.pid
}

func (p *dwmThumbnail) release() {
	if p.handle != 0 {
		previewUnregister.Call(p.handle)
		p.handle, p.destination, p.last = 0, 0, previewRect{}
	}
}

// DWM draws into physical client pixels. Derive both axes from the actual
// client area, including per-monitor DPI and the desktop's own UI scaling.
func previewFit(slot ui.Rect, w, h float32, client previewRect, sw, sh int32) previewRect {
	if w <= 0 || h <= 0 || sw <= 0 || sh <= 0 || client.right <= 0 || client.bottom <= 0 {
		return previewRect{}
	}
	sx, sy := float64(client.right)/float64(w), float64(client.bottom)/float64(h)
	x, y := float64(slot.X)*sx, float64(slot.Y)*sy
	bw, bh := float64(slot.W)*sx, float64(slot.H)*sy
	scale := min(bw/float64(sw), bh/float64(sh))
	width, height := float64(sw)*scale, float64(sh)*scale
	x += (bw - width) * .5
	y += (bh - height) * .5
	return previewRect{int32(math.Round(x)), int32(math.Round(y)), int32(math.Round(x + width)), int32(math.Round(y + height))}
}

func (p *dwmThumbnail) present(dest uintptr, slot ui.Rect, w, h float32) bool {
	if dest != p.destination {
		p.release()
	}
	visible, _, _ := previewVisible.Call(p.source)
	minimized, _, _ := previewIconic.Call(p.source)
	if dest == 0 || dest == p.source || visible == 0 || minimized != 0 || !p.alive() {
		p.release()
		return false
	}
	if p.handle == 0 {
		var handle uintptr
		hr, _, _ := previewRegister.Call(dest, p.source, uintptr(unsafe.Pointer(&handle)))
		if int32(hr) < 0 || handle == 0 {
			return false
		}
		p.handle, p.destination = handle, dest
	}
	var size struct{ cx, cy int32 }
	var client previewRect
	hr, _, _ := previewSourceSize.Call(p.handle, uintptr(unsafe.Pointer(&size)))
	ok, _, _ := previewClientRect.Call(dest, uintptr(unsafe.Pointer(&client)))
	if int32(hr) < 0 || ok == 0 {
		p.release()
		return false
	}
	rect := previewFit(slot, w, h, client, size.cx, size.cy)
	if rect.left < 0 || rect.top < 0 || rect.right > client.right || rect.bottom > client.bottom || rect.right <= rect.left || rect.bottom <= rect.top {
		p.release()
		return false
	}
	if rect == p.last {
		return true
	}
	// DWM_TNP_RECTDESTINATION | DWM_TNP_OPACITY | DWM_TNP_VISIBLE.
	props := previewProperties{flags: 0x0d, destination: rect, opacity: 255, visible: 1}
	hr, _, _ = previewUpdate.Call(p.handle, uintptr(unsafe.Pointer(&props)))
	if int32(hr) < 0 {
		p.release()
		return false
	}
	p.last = rect
	return true
}
