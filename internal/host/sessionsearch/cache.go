package sessionsearch

import (
	"crypto/sha256"
	"encoding/json/v2"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"

	"dsh-mygo/internal/host/sessiontext"
	"github.com/klauspost/compress/zstd"
)

// Each cache file belongs to one session in one Host. It contains only
// searchable message text, current model tool calls and a reader checkpoint.
// It stays under the owning Host's private cache, apart from workspace files.
const cacheDir = "cache/mygo-session-text-v2"

func cacheKey(s Source) string {
	return filepath.Join(cacheDir, fmt.Sprintf("%x.zst", sha256.Sum256([]byte(s.CWD+"\x00"+s.ID))))
}

// A batch can decode several logs in parallel. Use one streaming compressor
// for the much smaller cache writes and release it when the batch is done.
type cacheWriter struct {
	mu sync.Mutex
	w  *zstd.Encoder
}

var serial atomic.Uint64

func (c *cacheWriter) save(root *os.Root, src Source, s *sessiontext.Snapshot) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.w == nil {
		w, err := zstd.NewWriter(nil, zstd.WithEncoderConcurrency(1), zstd.WithEncoderLevel(zstd.SpeedFastest), zstd.WithWindowSize(64<<10), zstd.WithLowerEncoderMem(true))
		if err != nil {
			return
		}
		c.w = w
	}
	if root.MkdirAll(cacheDir, 0700) != nil {
		return
	}
	name := cacheKey(src)
	tmp := fmt.Sprintf("%s-%d-%d.tmp", name, os.Getpid(), serial.Add(1))
	f, e := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return
	}
	c.w.Reset(f)
	err := json.MarshalWrite(c.w, s)
	ze, fe := c.w.Close(), f.Close()
	if err != nil || ze != nil || fe != nil || root.Rename(tmp, name) != nil {
		root.Remove(tmp)
	}
}
func loadCache(root *os.Root, src Source) *sessiontext.Snapshot {
	f, err := root.Open(cacheKey(src))
	if err != nil {
		return nil
	}
	defer f.Close()
	r, err := zstd.NewReader(f, zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxWindow(128<<10))
	if err != nil {
		return nil
	}
	defer r.Close()
	var snap sessiontext.Snapshot
	// Limit expansion of a corrupt cache. A miss just uses the source log.
	if json.UnmarshalRead(io.LimitReader(r, 128<<20), &snap) != nil || !accept(src, &snap) {
		return nil
	}
	return &snap
}
func removeCache(root *os.Root, src Source) { root.Remove(cacheKey(src)) }
