//go:build windows

package app

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"unsafe"
)

// Use the inbox SQLite runtime. Resolve it from System32 only on explicit
// discovery or import. Neither the media player nor app startup opens it.
type pocketLocalSQL struct {
	lib                                                               *syscall.DLL
	open, close, prepare, finalize, readOnly, bind, step, text, bytes *syscall.Proc
}

var pocketWinSQLite = sync.OnceValues(func() (*pocketLocalSQL, error) {
	var system [syscall.MAX_PATH]uint16
	n, _, _ := pocketKernel.NewProc("GetSystemDirectoryW").Call(uintptr(unsafe.Pointer(&system[0])), uintptr(len(system)))
	if n == 0 || n >= uintptr(len(system)) {
		return nil, errPocketLocalCloud
	}
	lib, err := syscall.LoadDLL(filepath.Join(syscall.UTF16ToString(system[:n]), "winsqlite3.dll"))
	if err != nil {
		return nil, errPocketLocalCloud
	}
	api := &pocketLocalSQL{lib: lib}
	for name, to := range map[string]**syscall.Proc{
		"open_v2": &api.open, "close_v2": &api.close, "prepare_v2": &api.prepare,
		"finalize": &api.finalize, "stmt_readonly": &api.readOnly, "bind_text": &api.bind,
		"step": &api.step, "column_text": &api.text, "column_bytes": &api.bytes,
	} {
		*to, err = lib.FindProc("sqlite3_" + name)
		if err != nil {
			lib.Release()
			return nil, errPocketLocalCloud
		}
	}
	return api, nil
})

// An immutable URI prevents sidecar creation, recovery or journal writes,
// including while the music client is open. Discard the result if the
// database changed or a live transaction may be in a sidecar.
func pocketCloudRead(ctx context.Context, sql, param string, visit func(func(int) string) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	path := filepath.Join(os.Getenv("LOCALAPPDATA"), "Netease", "CloudMusic", "Library", "webdb.dat")
	file, err := pocketLocalFile(path)
	if err != nil {
		return errPocketLocalCloud
	}
	defer file.Close()
	header := func() ([100]byte, bool) {
		var data [100]byte
		for _, suffix := range []string{"-wal", "-journal"} {
			info, err := os.Lstat(path + suffix)
			if !os.IsNotExist(err) && (err != nil || !info.Mode().IsRegular() || info.Size() > 0) {
				return data, false
			}
		}
		_, err := file.ReadAt(data[:], 0)
		return data, err == nil && string(data[:16]) == "SQLite format 3\x00"
	}
	original, ok := header()
	if !ok {
		return errPocketLocalCloud
	}
	api, err := pocketWinSQLite()
	if err != nil {
		return err
	}
	u := url.URL{Scheme: "file", Path: "/" + filepath.ToSlash(path), RawQuery: "mode=ro&immutable=1"}
	name, err := syscall.BytePtrFromString(u.String())
	if err != nil {
		return errPocketLocalCloud
	}
	const readOnlyURI = 1 | 0x40
	var db uintptr
	rc, _, _ := api.open.Call(uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&db)), readOnlyURI, 0)
	if db != 0 {
		defer api.close.Call(db)
	}
	if rc != 0 || db == 0 {
		return errPocketLocalCloud
	}
	query, err := syscall.BytePtrFromString(sql)
	if err != nil {
		return errPocketLocalCloud
	}
	var stmt uintptr
	rc, _, _ = api.prepare.Call(db, uintptr(unsafe.Pointer(query)), uintptr(len(sql)), uintptr(unsafe.Pointer(&stmt)), 0)
	if rc != 0 || stmt == 0 {
		return errPocketLocalCloud
	}
	defer api.finalize.Call(stmt)
	if ro, _, _ := api.readOnly.Call(stmt); ro == 0 {
		return errPocketLocalCloud
	}
	if param != "" {
		if !pocketNumber.MatchString(param) {
			return errPocketSource
		}
		// SQLITE_TRANSIENT takes a copy while the Go buffer is pinned.
		if rc, _, _ := api.bind.Call(stmt, 1, uintptr(unsafe.Pointer(unsafe.StringData(param))), uintptr(len(param)), ^uintptr(0)); rc != 0 {
			return errPocketLocalCloud
		}
	}
	column := func(i int) string {
		ptr, _, _ := api.text.Call(stmt, uintptr(i))
		if ptr == 0 {
			return ""
		}
		size, _, _ := api.bytes.Call(stmt, uintptr(i))
		// SQLite owns the UTF-8 data until step/finalize. Copy it now.
		return string(unsafe.Slice(*(**byte)(unsafe.Pointer(&ptr)), size))
	}
	const row, done = 100, 101
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		rc, _, _ = api.step.Call(stmt)
		switch rc {
		case row:
			if err := visit(column); err != nil {
				return err
			}
		case done:
			if after, ok := header(); !ok || after != original {
				return errPocketLocalCloud
			}
			return ctx.Err()
		default:
			return errPocketLocalCloud
		}
	}
}
