// Package dirnames reads file names and attributes without requesting file IDs.
package dirnames

import (
	"context"
	"encoding/binary"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

// FILE_FULL_DIR_INFO omits short names and file IDs. In particular, it does
// not ask NTFS to look up a file record for every name in a directory.
var getFileInformation = syscall.NewLazyDLL("kernel32.dll").NewProc("GetFileInformationByHandleEx")
var ntOpenFile = syscall.NewLazyDLL("ntdll.dll").NewProc("NtOpenFile")

type Entry struct {
	Name        string
	Dir, Hidden bool
}

// Buffer is owned by one worker. Windows requires 8-byte aligned records.
type Buffer [8192]uint64

// Open a directory in one operation relative to an existing directory handle.
// Reject non-canonical paths up front and have the kernel reject reparses
// anywhere along the path, including those substituted after enumeration.
func openDirectory(root *os.File, path string) (syscall.Handle, bool) {
	if path == "." || !fs.ValidPath(path) || !filepath.IsLocal(path) || strings.ContainsAny(path, "\\:") {
		return 0, false
	}
	s, err := syscall.UTF16FromString(filepath.FromSlash(path))
	if err != nil || len(s) > 32767 {
		return 0, false
	}
	type unicodeString struct {
		length, capacity uint16
		data             *uint16
	}
	type objectAttributes struct {
		size          uint32
		root          uintptr
		name          *unicodeString
		flags         uint32
		security, qos uintptr
	}
	const (
		dontReparse = 0x1000 // OBJ_DONT_REPARSE
		directory   = 1      // FILE_DIRECTORY_FILE
		synchronous = 0x20   // FILE_SYNCHRONOUS_IO_NONALERT
		share       = syscall.FILE_SHARE_READ | syscall.FILE_SHARE_WRITE | syscall.FILE_SHARE_DELETE
	)
	name := unicodeString{uint16(2 * (len(s) - 1)), uint16(2 * len(s)), &s[0]}
	obj := objectAttributes{root: root.Fd(), name: &name, flags: dontReparse}
	obj.size = uint32(unsafe.Sizeof(obj))
	var h syscall.Handle
	var ioStatus [2]uintptr
	status, _, _ := ntOpenFile.Call(uintptr(unsafe.Pointer(&h)), syscall.FILE_LIST_DIRECTORY|syscall.SYNCHRONIZE,
		uintptr(unsafe.Pointer(&obj)), uintptr(unsafe.Pointer(&ioStatus)), share, directory|synchronous)
	runtime.KeepAlive(root)
	return h, status == 0
}

// Read opens through the workspace root and never follows reparse entries.
// A false return discards the entire listing so callers can fall back safely.
func (b *Buffer) Read(ctx context.Context, root *os.File, path string, limit int) ([]Entry, bool) {
	h := syscall.Handle(root.Fd())
	if path != "." {
		var ok bool
		h, ok = openDirectory(root, path)
		if !ok {
			return nil, false
		}
		defer syscall.CloseHandle(h)
	}
	const full, restart = 14, 15
	var entries []Entry
	for class := uintptr(restart); ctx.Err() == nil; class = full {
		ok, _, e := getFileInformation.Call(uintptr(h), class, uintptr(unsafe.Pointer(b)), unsafe.Sizeof(*b))
		runtime.KeepAlive(root)
		if ok == 0 {
			return entries, e == syscall.ERROR_NO_MORE_FILES || class == restart && e == syscall.ERROR_FILE_NOT_FOUND
		}
		var valid bool
		entries, valid = decode(unsafe.Slice((*byte)(unsafe.Pointer(b)), unsafe.Sizeof(*b)), entries, limit)
		if !valid {
			return nil, false
		}
	}
	return nil, false
}

func decode(block []byte, out []Entry, limit int) ([]Entry, bool) {
	const header = 68
	for len(block) >= header {
		next := int(binary.LittleEndian.Uint32(block))
		attr := binary.LittleEndian.Uint32(block[56:])
		n := int(binary.LittleEndian.Uint32(block[60:]))
		if n <= 0 || n%2 != 0 || n > len(block)-header ||
			next != 0 && (next%8 != 0 || next < header+n || next > len(block)-header) {
			return nil, false
		}
		if attr&(syscall.FILE_ATTRIBUTE_REPARSE_POINT|0x40 /* DEVICE */) == 0 {
			u := unsafe.Slice((*uint16)(unsafe.Pointer(&block[header])), n/2)
			name := syscall.UTF16ToString(u)
			if name != "." && name != ".." {
				if len(out) >= limit || !fs.ValidPath(name) {
					return nil, false
				}
				out = append(out, Entry{Name: name, Dir: attr&syscall.FILE_ATTRIBUTE_DIRECTORY != 0, Hidden: attr&syscall.FILE_ATTRIBUTE_HIDDEN != 0})
			}
		}
		if next == 0 {
			return out, true
		}
		block = block[next:]
	}
	return nil, false
}
