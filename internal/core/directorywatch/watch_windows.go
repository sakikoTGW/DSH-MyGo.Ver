package directorywatch

import (
	"context"
	"encoding/binary"
	"io"
	"io/fs"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unicode/utf16"
)

type subscription struct {
	cancel context.CancelFunc
	done   chan struct{}
}

func (s *subscription) Close() error {
	s.cancel()
	return nil
}

func watch(ctx context.Context, root string, notify func([]string, bool), includeWrite func(string) bool) (io.Closer, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	name, err := syscall.UTF16PtrFromString(root)
	if err != nil {
		return nil, err
	}
	const share = syscall.FILE_SHARE_READ | syscall.FILE_SHARE_WRITE | syscall.FILE_SHARE_DELETE
	const flags = syscall.FILE_FLAG_BACKUP_SEMANTICS | syscall.FILE_FLAG_OVERLAPPED | syscall.FILE_FLAG_OPEN_REPARSE_POINT
	h, err := syscall.CreateFile(name, syscall.FILE_LIST_DIRECTORY, share, nil, syscall.OPEN_EXISTING, flags, 0)
	if err != nil {
		return nil, err
	}
	port, err := syscall.CreateIoCompletionPort(h, 0, 1, 1)
	if err != nil {
		syscall.CloseHandle(h)
		return nil, err
	}
	// One outstanding operation. Windows retains both addresses until its
	// completion is dequeued, including when canceled.
	var pin runtime.Pinner
	var request struct {
		overlap syscall.Overlapped
		buf     [64 << 10]byte
	}
	pin.Pin(&request)
	release := func() {
		pin.Unpin()
		syscall.CloseHandle(port)
		syscall.CloseHandle(h)
	}
	arm := func() error {
		const mask = syscall.FILE_NOTIFY_CHANGE_FILE_NAME | syscall.FILE_NOTIFY_CHANGE_DIR_NAME |
			syscall.FILE_NOTIFY_CHANGE_SIZE | syscall.FILE_NOTIFY_CHANGE_LAST_WRITE
		request.overlap = syscall.Overlapped{}
		return syscall.ReadDirectoryChanges(h, &request.buf[0], uint32(len(request.buf)), true, mask, nil, &request.overlap, 0)
	}
	if err := arm(); err != nil {
		release()
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	s := &subscription{cancel: cancel, done: make(chan struct{})}
	go func() {
		defer close(s.done)
		defer cancel()
		defer release()
		for {
			// Register after arming, even if cancellation already happened,
			// and wait out any concurrent cancellation before reusing h.
			canceled := make(chan struct{})
			stop := context.AfterFunc(ctx, func() {
				syscall.CancelIoEx(h, nil)
				close(canceled)
			})
			var n, key uint32
			var completed *syscall.Overlapped
			err := syscall.GetQueuedCompletionStatus(port, &n, &key, &completed, syscall.INFINITE)
			if !stop() {
				<-canceled
			}
			if ctx.Err() != nil {
				return
			}
			if err != nil || n == 0 || n > uint32(len(request.buf)) {
				notify(nil, true)
				return
			}
			paths, ok := decodeChanges(request.buf[:n], includeWrite)
			if !ok {
				notify(nil, true)
				return
			}
			if len(paths) != 0 {
				notify(paths, false)
			}
			if ctx.Err() != nil {
				return
			}
			if err := arm(); err != nil {
				notify(nil, true)
				return
			}
		}
	}()
	return s, nil
}

func decodeChanges(data []byte, includeWrite func(string) bool) ([]string, bool) {
	var paths []string
	for len(data) >= 12 {
		next := binary.LittleEndian.Uint32(data)
		action := binary.LittleEndian.Uint32(data[4:])
		size := binary.LittleEndian.Uint32(data[8:])
		if size == 0 || size%2 != 0 || size > uint32(len(data)-12) || action < 1 || action > 5 {
			break
		}
		units := make([]uint16, size/2)
		for i := range units {
			units[i] = binary.LittleEndian.Uint16(data[12+i*2:])
		}
		rel := strings.ReplaceAll(string(utf16.Decode(units)), "\\", "/")
		if rel == "." || !fs.ValidPath(rel) || !filepath.IsLocal(rel) || strings.ContainsAny(rel, ":\x00\r\n") {
			break
		}
		if action != syscall.FILE_ACTION_MODIFIED || includeWrite == nil || includeWrite(rel) {
			paths = append(paths, rel)
		}
		if next == 0 {
			return paths, true
		}
		if next%4 != 0 || next < size+12 || next > uint32(len(data)) {
			break
		}
		data = data[next:]
	}
	return nil, false
}
