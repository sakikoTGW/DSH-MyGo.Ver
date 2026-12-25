//go:build windows

package app

import (
	"image"
	"io"
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"
)

// For a high-resolution cover ask WIC for the thumbnail before converting
// to RGBA. A full 3000 x 3000 album scan would otherwise use 36 MB alone.
// The stream is a bounded section of the album. It cannot open a URL.
func pocketLargeCover(r io.ReadSeeker, width, height int) image.Image {
	if width > 4096 || height > 4096 {
		return nil
	}
	n, err := r.Seek(0, io.SeekEnd)
	if err != nil || n <= 0 || n > maxPocketLocalCover {
		return nil
	}
	if _, err = r.Seek(0, io.SeekStart); err != nil {
		return nil
	}
	data := make([]byte, n)
	if _, err = io.ReadFull(r, data); err != nil {
		return nil
	}
	var sys [syscall.MAX_PATH]uint16
	count, _, _ := pocketKernel.NewProc("GetSystemDirectoryW").Call(uintptr(unsafe.Pointer(&sys[0])), uintptr(len(sys)))
	if count == 0 || count >= uintptr(len(sys)) {
		return nil
	}
	dir := syscall.UTF16ToString(sys[:count])
	var libs []*syscall.DLL
	defer func() {
		for _, lib := range libs {
			lib.Release()
		}
	}()
	proc := func(dll, name string) *syscall.Proc {
		l, err := syscall.LoadDLL(filepath.Join(dir, dll))
		if err != nil {
			return nil
		}
		libs = append(libs, l)
		fn, _ := l.FindProc(name)
		return fn
	}
	init := proc("ole32.dll", "CoInitializeEx")
	uninit := proc("ole32.dll", "CoUninitialize")
	create := proc("ole32.dll", "CoCreateInstance")
	streamFrom := proc("shlwapi.dll", "SHCreateMemStream")
	convert := proc("windowscodecs.dll", "WICConvertBitmapSource")
	if init == nil || uninit == nil || create == nil || streamFrom == nil || convert == nil {
		return nil
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	hr, _, _ := init.Call(0, 0)
	if int32(hr) < 0 {
		return nil
	}
	defer uninit.Call()
	cls := syscall.GUID{Data1: 0xcacaf262, Data2: 0x9370, Data3: 0x4615, Data4: [8]byte{0xa1, 0x3b, 0x9f, 0x55, 0x39, 0xda, 0x4c, 0x0a}}
	iid := syscall.GUID{Data1: 0xec5ec8a9, Data2: 0xc395, Data3: 0x4314, Data4: [8]byte{0x9c, 0x77, 0x54, 0xd7, 0xa9, 0x35, 0xff, 0x70}}
	bgra := syscall.GUID{Data1: 0x6fddc324, Data2: 0x4e03, Data3: 0x4bfe, Data4: [8]byte{0xb1, 0x85, 0x3d, 0x77, 0x76, 0x8d, 0xc9, 0x0f}}
	var factory, decoder, frame, scaler, source *pocketWIC
	hr, _, _ = create.Call(uintptr(unsafe.Pointer(&cls)), 0, 1, uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&factory)))
	if int32(hr) < 0 || factory == nil {
		return nil
	}
	defer pocketWICCall(factory, 2)
	stream, _, _ := streamFrom.Call(uintptr(unsafe.Pointer(&data[0])), uintptr(n))
	if stream == 0 {
		return nil
	}
	defer pocketWICCall(*(**pocketWIC)(unsafe.Pointer(&stream)), 2)
	// IWICImagingFactory.CreateDecoderFromStream and GetFrame(0).
	if !pocketWICCall(factory, 4, stream, 0, 0, uintptr(unsafe.Pointer(&decoder))) || decoder == nil {
		return nil
	}
	defer pocketWICCall(decoder, 2)
	if !pocketWICCall(decoder, 13, 0, uintptr(unsafe.Pointer(&frame))) || frame == nil {
		return nil
	}
	defer pocketWICCall(frame, 2)
	if !pocketWICCall(factory, 11, uintptr(unsafe.Pointer(&scaler))) || scaler == nil {
		return nil
	}
	defer pocketWICCall(scaler, 2)
	long := max(width, height)
	w, h := max(1, width*220/long), max(1, height*220/long)
	if !pocketWICCall(scaler, 8, uintptr(unsafe.Pointer(frame)), uintptr(w), uintptr(h), 3) {
		return nil
	}
	hr, _, _ = convert.Call(uintptr(unsafe.Pointer(&bgra)), uintptr(unsafe.Pointer(scaler)), uintptr(unsafe.Pointer(&source)))
	if int32(hr) < 0 || source == nil {
		return nil
	}
	defer pocketWICCall(source, 2)
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	if !pocketWICCall(source, 7, 0, uintptr(img.Stride), uintptr(len(img.Pix)), uintptr(unsafe.Pointer(&img.Pix[0]))) {
		return nil
	}
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+2] = img.Pix[i+2], img.Pix[i]
	}
	return img
}

type pocketWIC struct{ table *[16]uintptr }

//go:uintptrescapes
func pocketWICCall(o *pocketWIC, i int, args ...uintptr) bool {
	ret, _, _ := syscall.SyscallN(o.table[i], append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)...)
	return int32(ret) >= 0
}
