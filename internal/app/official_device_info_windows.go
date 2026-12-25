//go:build windows

package app

import (
	"fmt"
	"strings"
	"syscall"
	"unsafe"
)

func nativeFeedbackDeviceDescription() feedbackDeviceDescription {
	var info feedbackDeviceDescription
	var version struct {
		size, major, minor, build, platform uint32
		servicePack                         [128]uint16
	}
	version.size = uint32(unsafe.Sizeof(version))
	getVersion := syscall.NewLazyDLL("ntdll.dll").NewProc("RtlGetVersion")
	if getVersion.Find() == nil {
		if result, _, _ := getVersion.Call(uintptr(unsafe.Pointer(&version))); result == 0 {
			info.os = fmt.Sprintf("%d.%d.%d", version.major, version.minor, version.build)
		}
	}
	path, _ := syscall.UTF16PtrFromString(`HARDWARE\DESCRIPTION\System\CentralProcessor\0`)
	var key syscall.Handle
	if syscall.RegOpenKeyEx(syscall.HKEY_LOCAL_MACHINE, path, 0, syscall.KEY_READ, &key) == nil {
		defer syscall.RegCloseKey(key)
		name, _ := syscall.UTF16PtrFromString("ProcessorNameString")
		var value [1024]uint16
		var kind uint32
		size := uint32(unsafe.Sizeof(value))
		if syscall.RegQueryValueEx(key, name, nil, &kind, (*byte)(unsafe.Pointer(&value[0])), &size) == nil && kind == syscall.REG_SZ {
			info.cpu = strings.TrimSpace(syscall.UTF16ToString(value[:]))
		}
	}
	var memory struct {
		length, load                                             uint32
		totalPhysical, availablePhysical                         uint64
		totalPageFile, availablePageFile                         uint64
		totalVirtual, availableVirtual, availableExtendedVirtual uint64
	}
	memory.length = uint32(unsafe.Sizeof(memory))
	status := syscall.NewLazyDLL("kernel32.dll").NewProc("GlobalMemoryStatusEx")
	if status.Find() == nil {
		if result, _, _ := status.Call(uintptr(unsafe.Pointer(&memory))); result != 0 {
			info.physicalMemoryBytes = memory.totalPhysical
		}
	}
	return info
}
