package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const fileDragStagedLimit int64 = 64 * 1024 * 1024
const fileDragRetention = 60 * time.Second

type fileDragEntry struct {
	path, directory string
	bytes           int64
	version         os.FileInfo
	sha256          string
	used            bool
	timer           *time.Timer
}

// fileDragSources owns only its private temporary directories. Authorized
// borrowed resources are checked twice but are never removed by this store.
type fileDragSources struct {
	mu      sync.Mutex
	root    string
	policy  fileSourcePolicy
	entries map[string]*fileDragEntry
	staged  int64
	closed  bool
	ctx     context.Context
	cancel  context.CancelFunc
	pending sync.WaitGroup
}

func newFileDragSources(parent context.Context, root string, policy fileSourcePolicy) *fileDragSources {
	ctx, cancel := context.WithCancel(parent)
	return &fileDragSources{root: root, policy: policy, entries: map[string]*fileDragEntry{}, ctx: ctx, cancel: cancel}
}

func fileDragIdentity() (string, error) {
	data := make([]byte, 24)
	if _, err := rand.Read(data); err != nil {
		return "", err
	}
	return hex.EncodeToString(data), nil
}

func fileDragSameVersion(before, after os.FileInfo) bool {
	return before != nil && after != nil && after.Mode().IsRegular() && os.SameFile(before, after) && before.Size() == after.Size() && before.ModTime() == after.ModTime() && before.Mode() == after.Mode()
}

func fileDragVerify(ctx context.Context, resource fileAuthorizedResource) (os.FileInfo, error) {
	if resource.Size < 0 || len(resource.SHA256) != 64 || strings.ToLower(resource.SHA256) != resource.SHA256 {
		return nil, errors.New("invalid authorized resource identity")
	}
	if _, err := hex.DecodeString(resource.SHA256); err != nil {
		return nil, errors.New("invalid authorized resource hash")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	file, err := os.Open(resource.Path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	before, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !before.Mode().IsRegular() || before.Size() != resource.Size {
		return nil, errors.New("resource identity changed")
	}
	digest := sha256.New()
	if _, err = io.Copy(digest, fileSourceContextReader{ctx, file}); err != nil {
		return nil, err
	}
	after, err := file.Stat()
	if err != nil {
		return nil, err
	}
	current, err := os.Stat(resource.Path)
	if err != nil {
		return nil, err
	}
	if !fileDragSameVersion(before, after) || !fileDragSameVersion(after, current) || hex.EncodeToString(digest.Sum(nil)) != resource.SHA256 {
		return nil, errors.New("resource changed while preparing")
	}
	return after, nil
}

func (s *fileDragSources) prepare(ctx context.Context, source fileActionSource) (handle string, err error) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return "", errors.New("file transfer closed")
	}
	s.pending.Add(1)
	s.mu.Unlock()
	defer s.pending.Done()
	ctx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(s.ctx, cancel)
	defer func() { stop(); cancel() }()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	handle, err = fileDragIdentity()
	if err != nil {
		return "", err
	}
	entry := &fileDragEntry{}
	address := fileActionResourceAddress(source)
	resolver := source.ResolveResource
	if resolver == nil {
		resolver = s.policy.ResolveResource
	}
	if address != "" && resolver != nil {
		resource, resolveErr := resolver(ctx, address)
		if resolveErr != nil {
			return "", resolveErr
		}
		if filepath.Base(resource.Path) != fileActionSourceName(source) || (source.Size != nil && *source.Size != resource.Size) || (source.SHA256 != "" && source.SHA256 != resource.SHA256) {
			return "", errors.New("resource name or identity mismatch")
		}
		entry.version, err = fileDragVerify(ctx, resource)
		if err != nil {
			return "", err
		}
		entry.path, entry.sha256 = resource.Path, resource.SHA256
	} else {
		source, err = s.policy.materializeResource(ctx, source)
		if err != nil {
			return "", err
		}
		// Bytes and URLs are captured into our own file before entering the OS drag.
		// Aggregate reservations include writes and failed cleanup attempts.
		s.mu.Lock()
		remaining := fileDragStagedLimit - s.staged
		if source.Bytes != nil {
			remaining = int64(len(source.Bytes))
			if remaining > fileDragStagedLimit-s.staged {
				s.mu.Unlock()
				return "", errors.New("file drag temporary storage unavailable")
			}
		}
		if remaining < 0 {
			s.mu.Unlock()
			return "", errors.New("file drag temporary storage unavailable")
		}
		s.staged += remaining
		entry.bytes = remaining
		s.mu.Unlock()
		entry.directory, err = os.MkdirTemp(s.root, "dsh-file-drag-")
		if err != nil {
			s.mu.Lock()
			s.staged -= entry.bytes
			s.mu.Unlock()
			return "", err
		}
		entry.path = filepath.Join(entry.directory, fileActionSourceName(source))
		s.mu.Lock()
		s.entries[handle] = entry
		s.mu.Unlock()
		preparedHandle := handle
		defer func() {
			if err != nil {
				err = errors.Join(err, s.remove(preparedHandle, false))
			}
		}()
		out, openErr := os.OpenFile(entry.path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if openErr != nil {
			return "", openErr
		}
		stream, openErr := s.policy.open(ctx, source)
		if openErr != nil {
			out.Close()
			return "", openErr
		}
		count, copyErr := io.Copy(out, io.LimitReader(fileSourceContextReader{ctx, stream}, remaining+1))
		closeErr := errors.Join(stream.Close(), out.Close())
		if count > remaining {
			return "", errors.Join(errors.New("file drag temporary storage unavailable"), closeErr)
		}
		if copyErr != nil || closeErr != nil {
			return "", errors.Join(copyErr, closeErr)
		}
		s.mu.Lock()
		s.staged -= entry.bytes - count
		entry.bytes = count
		s.mu.Unlock()
		if err = ctx.Err(); err != nil {
			return "", err
		}
		entry.version, err = os.Stat(entry.path)
		if err != nil {
			return "", err
		}
	}
	s.mu.Lock()
	if s.closed || ctx.Err() != nil {
		s.mu.Unlock()
		return "", errors.New("file transfer closed")
	}
	s.entries[handle] = entry
	s.mu.Unlock()
	return handle, nil
}

// take is single-use. The source hash is rechecked before the OS sees a
// borrowed path, and temporary originals retain a bounded receiver read grace.
func (s *fileDragSources) take(ctx context.Context, handle string) (string, error) {
	s.mu.Lock()
	entry := s.entries[handle]
	if s.closed || entry == nil || entry.used {
		s.mu.Unlock()
		return "", errors.New("file drag unavailable")
	}
	s.mu.Unlock()
	info, err := os.Stat(entry.path)
	if err == nil && !fileDragSameVersion(entry.version, info) {
		err = errors.New("file changed before dragging")
	}
	if err == nil && entry.sha256 != "" {
		_, err = fileDragVerify(ctx, fileAuthorizedResource{Path: entry.path, Size: entry.version.Size(), SHA256: entry.sha256})
	}
	if err != nil {
		return "", errors.Join(err, s.remove(handle, false))
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.entries[handle] != entry || entry.used {
		return "", errors.New("file drag unavailable")
	}
	entry.used = true
	entry.timer = time.AfterFunc(fileDragRetention, func() { _ = s.remove(handle, true) })
	return entry.path, nil
}

func (s *fileDragSources) remove(handle string, force bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry := s.entries[handle]
	if entry == nil || entry.used && !force {
		return nil
	}
	if entry.timer != nil {
		entry.timer.Stop()
	}
	if entry.directory != "" {
		if err := os.RemoveAll(entry.directory); err != nil {
			return fmt.Errorf("remove file drag export: %w", err)
		}
	}
	delete(s.entries, handle)
	s.staged -= entry.bytes
	return nil
}
func (s *fileDragSources) release(handle string) error { return s.remove(handle, false) }
func (s *fileDragSources) Close() error {
	s.mu.Lock()
	s.closed = true
	s.cancel()
	s.mu.Unlock()
	s.pending.Wait()
	s.mu.Lock()
	handles := make([]string, 0, len(s.entries))
	for handle := range s.entries {
		handles = append(handles, handle)
	}
	s.mu.Unlock()
	var failures []error
	for _, handle := range handles {
		failures = append(failures, s.remove(handle, true))
	}
	return errors.Join(failures...)
}
