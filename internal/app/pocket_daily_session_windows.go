package app

import (
	"runtime"
	"syscall"
	"unsafe"
)

// Current-user DPAPI only. Do not request a machine-wide key or let Windows
// post a prompt when Pocket is opened by a background window.
var (
	dailyCrypt32   = syscall.NewLazyDLL("crypt32.dll")
	dailyProtect   = dailyCrypt32.NewProc("CryptProtectData")
	dailyUnprotect = dailyCrypt32.NewProc("CryptUnprotectData")
)

type dailyDataBlob struct {
	size uint32
	data *byte
}

func pocketDailyCrypt(input, scope []byte, protect bool) ([]byte, error) {
	const noUI = 1 // CRYPTPROTECT_UI_FORBIDDEN
	proc := dailyUnprotect
	if protect {
		proc = dailyProtect
	}
	if len(input) == 0 || len(input) > pocketDailyFileLimit || len(scope) == 0 || proc.Find() != nil {
		return nil, errPocketDailyStore
	}
	in := dailyDataBlob{uint32(len(input)), &input[0]}
	extra := dailyDataBlob{uint32(len(scope)), &scope[0]}
	var out dailyDataBlob
	ok, _, _ := proc.Call(
		uintptr(unsafe.Pointer(&in)), 0, uintptr(unsafe.Pointer(&extra)), 0, 0, noUI,
		uintptr(unsafe.Pointer(&out)),
	)
	runtime.KeepAlive(input)
	runtime.KeepAlive(scope)
	if ok == 0 || out.data == nil {
		return nil, errPocketDailyStore
	}
	defer syscall.LocalFree(syscall.Handle(unsafe.Pointer(out.data)))
	if out.size == 0 || out.size > pocketDailyFileLimit {
		return nil, errPocketDailyStore
	}
	blob := unsafe.Slice(out.data, out.size)
	defer clear(blob)
	return append([]byte(nil), blob...), nil
}
