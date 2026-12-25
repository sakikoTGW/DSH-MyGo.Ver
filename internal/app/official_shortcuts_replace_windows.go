//go:build windows

package app

import (
	"fmt"
	"os"
	"syscall"
	"unsafe"
)

// MoveFileEx replaces the same-directory temporary file without deleting the
// accepted file first. Failure leaves the previous configuration intact.
func replaceOfficialShortcutFile(source, destination string) error {
	from, err := syscall.UTF16PtrFromString(source)
	if err != nil {
		return err
	}
	to, err := syscall.UTF16PtrFromString(destination)
	if err != nil {
		return err
	}
	move := syscall.NewLazyDLL("kernel32.dll").NewProc("MoveFileExW")
	result, _, callErr := move.Call(uintptr(unsafe.Pointer(from)), uintptr(unsafe.Pointer(to)), 0x1|0x8)
	if result != 0 {
		return nil
	}
	if callErr == syscall.Errno(0) {
		callErr = syscall.EINVAL
	}
	return &os.LinkError{Op: "replace", Old: source, New: destination, Err: callErr}
}

const daclSecurityInformation = uintptr(0x00000004)
const daclProtectedControl = uint16(0x1000)
const protectedDACLInformation = uintptr(0x80000000)
const unprotectedDACLInformation = uintptr(0x20000000)

func preserveExportDestinationDACL(temporaryPath, destination string) error {
	if _, err := os.Stat(destination); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("检查现有目标：%w", err)
	}
	descriptor, err := readExportDACL(destination)
	if err != nil {
		return fmt.Errorf("读取现有目标 DACL：%w", err)
	}
	controlProc := syscall.NewLazyDLL("advapi32.dll").NewProc("GetSecurityDescriptorControl")
	var control uint16
	var revision uint32
	result, _, callErr := controlProc.Call(uintptr(unsafe.Pointer(&descriptor[0])), uintptr(unsafe.Pointer(&control)), uintptr(unsafe.Pointer(&revision)))
	if result == 0 {
		if callErr == syscall.Errno(0) {
			callErr = syscall.EINVAL
		}
		return fmt.Errorf("GetSecurityDescriptorControl: %w", callErr)
	}
	securityInformation := daclSecurityInformation
	if control&daclProtectedControl != 0 {
		securityInformation |= protectedDACLInformation
	} else {
		securityInformation |= unprotectedDACLInformation
	}
	temporary, err := syscall.UTF16PtrFromString(temporaryPath)
	if err != nil {
		return err
	}
	set := syscall.NewLazyDLL("advapi32.dll").NewProc("SetFileSecurityW")
	result, _, callErr = set.Call(uintptr(unsafe.Pointer(temporary)), securityInformation, uintptr(unsafe.Pointer(&descriptor[0])))
	if result == 0 {
		if callErr == syscall.Errno(0) {
			callErr = syscall.EINVAL
		}
		return fmt.Errorf("SetFileSecurityW: %w", callErr)
	}
	return nil
}

func readExportDACL(path string) ([]byte, error) {
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	get := syscall.NewLazyDLL("advapi32.dll").NewProc("GetFileSecurityW")
	var required uint32
	result, _, callErr := get.Call(uintptr(unsafe.Pointer(name)), daclSecurityInformation, 0, 0, uintptr(unsafe.Pointer(&required)))
	if result != 0 || required == 0 {
		if callErr == syscall.Errno(0) {
			callErr = syscall.EINVAL
		}
		return nil, fmt.Errorf("GetFileSecurityW size: %w", callErr)
	}
	descriptor := make([]byte, required)
	result, _, callErr = get.Call(uintptr(unsafe.Pointer(name)), daclSecurityInformation, uintptr(unsafe.Pointer(&descriptor[0])), uintptr(required), uintptr(unsafe.Pointer(&required)))
	if result == 0 {
		if callErr == syscall.Errno(0) {
			callErr = syscall.EINVAL
		}
		return nil, fmt.Errorf("GetFileSecurityW: %w", callErr)
	}
	return descriptor[:required], nil
}
