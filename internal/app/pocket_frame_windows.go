package app

import (
	"syscall"
	"unsafe"

	"github.com/egoist/mygo"
)

var pocketWindowAttribute = syscall.NewLazyDLL("dwmapi.dll").NewProc("DwmSetWindowAttribute")

// The glass draws its own rim. Without this, Windows frames the square
// bounds of the native surface a second time, even with DisableShadow.
func setPocketFrame(w *mygo.Window) {
	hwnd := w.NativeHandle()
	if hwnd == 0 || pocketWindowAttribute.Find() != nil {
		return
	}
	const (
		nonClientPolicy = 2  // DWMWA_NCRENDERING_POLICY
		borderColor     = 34 // DWMWA_BORDER_COLOR (Windows 11)
	)
	disabled, none := uint32(1), uint32(0xfffffffe)
	pocketWindowAttribute.Call(hwnd, nonClientPolicy, uintptr(unsafe.Pointer(&disabled)), 4)
	pocketWindowAttribute.Call(hwnd, borderColor, uintptr(unsafe.Pointer(&none)), 4)
	if w.IsPanel() {
		// Windows gives panels menu corners even for a transparent client.
		// The lyric plane must have no system-drawn outline or shadow.
		const cornerPreference = 33
		square := uint32(1)
		w.SetHasShadow(false)
		pocketWindowAttribute.Call(hwnd, cornerPreference, uintptr(unsafe.Pointer(&square)), 4)
	}
}
