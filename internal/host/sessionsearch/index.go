// Package sessionsearch indexes visible messages of a local desktop Host.
// The caller supplies its current authorized catalog on every search. Paths
// come solely from that catalog and are resolved inside the Host's home.
package sessionsearch

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"dsh-mygo/internal/core/directorywatch"
	"dsh-mygo/internal/host/sessiontext"
	"dsh-mygo/internal/importer"
)

type Source struct{ ID, CWD string }

type Hit struct {
	SessionID string `json:"sessionId"`
	Snippet   string `json:"snippet"`
}

var ErrUnsupported = errors.New("local message index unavailable")

type Index struct {
	home    string
	life    context.Context
	cancel  context.CancelFunc
	gate    chan struct{}
	entries map[Source]*segment
	watch   io.Closer

	// Notifications never wait for decompression or a search. A notification
	// arriving during a rebuild stays pending for the next pass.
	mu         sync.Mutex
	pending    map[string]bool
	lost       bool
	revision   atomic.Uint64
	invalidate func()
	timer      *time.Timer
}

func New(home string) *Index {
	ctx, cancel := context.WithCancel(context.Background())
	return &Index{home: home, life: ctx, cancel: cancel, gate: make(chan struct{}, 1), entries: make(map[Source]*segment)}
}

func (idx *Index) Close() {
	idx.cancel()
	idx.mu.Lock()
	if idx.timer != nil {
		idx.timer.Stop()
	}
	idx.invalidate = nil
	idx.mu.Unlock()
}

func (idx *Index) Revision() uint64 { return idx.revision.Load() }

// Coalesce a write burst before requesting a refresh of an open search.
func (idx *Index) OnChange(fn func()) {
	idx.mu.Lock()
	idx.invalidate = fn
	idx.mu.Unlock()
}

func (idx *Index) changed(paths []string, overflow bool) {
	idx.mu.Lock()
	defer idx.mu.Unlock()
	if idx.life.Err() != nil {
		return
	}
	idx.lost = idx.lost || overflow
	if idx.pending == nil {
		idx.pending = make(map[string]bool)
	}
	for _, name := range paths {
		parts := strings.SplitN(name, "/", 3)
		if len(parts) == 3 && !strings.HasPrefix(parts[2], "session.") {
			continue
		}
		if len(parts) < 2 {
			idx.lost = true
			continue
		}
		idx.pending[importer.DecodeSegment(parts[1])] = true
	}
	if !idx.lost && len(idx.pending) == 0 {
		return
	}
	if idx.timer == nil {
		idx.timer = time.AfterFunc(90*time.Millisecond, func() {
			idx.mu.Lock()
			fn := idx.invalidate
			idx.timer = nil
			idx.mu.Unlock()
			idx.revision.Add(1)
			if fn != nil && idx.life.Err() == nil {
				fn()
			}
		})
	}
}

// A lost watch requires checking metadata once, never replaying unchanged
// session logs. Subscribe first so no edits fall between the scan and watch.
func (idx *Index) changes() (map[string]bool, bool) {
	idx.mu.Lock()
	dirty, lost := idx.pending, idx.lost
	idx.pending, idx.lost = nil, false
	idx.mu.Unlock()
	if lost && idx.watch != nil {
		idx.watch.Close()
		idx.watch = nil
	}
	check := idx.watch == nil
	if check {
		idx.watch, _ = directorywatch.WatchNames(idx.life, filepath.Join(idx.home, "sessions"), idx.changed, func(name string) bool {
			// Windows also reports parent-directory timestamp changes.
			// These do not imply that any existing log was rewritten.
			return strings.HasPrefix(filepath.Base(name), "session.")
		})
	}
	return dirty, check
}

type job struct {
	src     Source
	old     *segment
	next    *segment
	err     error
	changed bool
}

func (idx *Index) update(root *os.Root, j *job, reader *sessiontext.Reader, cache *cacheWriter) {
	src := j.src
	dir := filepath.Join("sessions", importer.ProjectKey(src.CWD), importer.EncodeSegment(src.ID))
	name := filepath.Join(dir, "session.v4.jsonl.zstd")
	st, err := root.Stat(name)
	if errors.Is(err, os.ErrNotExist) {
		name = filepath.Join(dir, "session.v4.jsonl")
		st, err = root.Stat(name)
	}
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			// A deleted or not-yet-persisted session must not serve a stale hit.
			if f, e := root.Open(dir); e == nil {
				names, _ := f.Readdirnames(-1)
				f.Close()
				for _, n := range names {
					if strings.HasPrefix(n, "session.") && strings.Contains(n, ".jsonl") {
						j.err = ErrUnsupported
						return
					}
				}
			}
			removeCache(root, src)
			return
		}
		j.err = err
		return
	}
	if !st.Mode().IsRegular() {
		j.err = ErrUnsupported
		return
	}
	var prior *sessiontext.Snapshot
	if j.old != nil {
		prior = j.old.snapshot
	} else {
		prior = loadCache(root, src)
	}
	if !j.changed && prior != nil && prior.Size == st.Size() && prior.ModTime == st.ModTime().UnixNano() {
		if j.old != nil {
			j.next = j.old
		} else {
			j.next = build(prior, nil)
		}
		return
	}
	if j.old != nil && prior.Size < st.Size() {
		prior = j.old.original()
	} else if j.old != nil {
		// A replacement cannot resume from the previous checkpoint.
		prior = nil
	}
	s, err := reader.ReadFrom(idx.life, root, name, prior)
	if err != nil {
		j.err = err
		return
	}
	if !accept(src, s) {
		removeCache(root, src)
		return
	}
	j.next = buildFrom(s, j.old, prior)
	cache.save(root, src, s)
}

// TrySearch is a strictly in-memory fast path for the input frame. Never
// wait for a watcher or a reader here. Larger searches, invalidations and
// cold entries take the same ranking path on a worker instead.
func (idx *Index) TrySearch(ctx context.Context, sources []Source, query string) ([]Hit, bool, bool) {
	if ctx.Err() != nil || idx.life.Err() != nil {
		return nil, false, false
	}
	select {
	case idx.gate <- struct{}{}:
		defer func() { <-idx.gate }()
	default:
		return nil, false, false
	}
	if idx.watch == nil || !idx.mu.TryLock() {
		return nil, false, false
	}
	dirty := idx.lost || len(idx.pending) != 0
	idx.mu.Unlock()
	if dirty || len(idx.entries) != len(sources) {
		return nil, false, false
	}
	segments := make([]*segment, 0, len(sources))
	// A one- or two-byte prefix can't use trigram postings. Keep
	// unselective scans on the worker as the corpus grows.
	budget := 8 << 20
	if len(query) < 3 {
		budget = 2 << 20
	}
	for _, src := range sources {
		s, ok := idx.entries[src]
		if !ok {
			return nil, false, false
		}
		if s != nil {
			budget -= s.textBytes
			if budget < 0 {
				return nil, false, false
			}
			segments = append(segments, s)
		}
	}
	hits, more, err := rank(ctx, segments, query)
	return hits, more, err == nil
}

func accept(src Source, s *sessiontext.Snapshot) bool {
	return s != nil && s.ID == src.ID && s.CWD != "" && strings.EqualFold(filepath.Clean(s.CWD), filepath.Clean(src.CWD)) && s.Origin != "subagent" && s.Origin != "side"
}

func (idx *Index) prepare(ctx context.Context, sources []Source) ([]*segment, error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-idx.life.Done():
		return nil, idx.life.Err()
	case idx.gate <- struct{}{}:
	}
	defer func() { <-idx.gate }()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	dirty, check := idx.changes()
	jobs := make([]job, 0)
	segments := make([]*segment, 0, len(sources))
	for _, src := range sources {
		if src.ID == "" || src.CWD == "" {
			continue
		}
		old, known := idx.entries[src]
		if !known || check || dirty[src.ID] {
			jobs = append(jobs, job{src: src, old: old, changed: dirty[src.ID]})
		} else if old != nil {
			segments = append(segments, old)
		}
	}
	// Do not hold on to dropped workspaces, deleted chats or stale revisions.
	var dropped []Source
	if len(dirty) > 0 || len(idx.entries) > len(sources) || len(jobs) > 0 {
		active := make(map[Source]bool, len(sources))
		for _, s := range sources {
			active[s] = true
		}
		for src := range idx.entries {
			if !active[src] {
				dropped = append(dropped, src)
			}
			if !active[src] || dirty[src.ID] || check {
				delete(idx.entries, src)
			}
		}
	}
	if len(jobs) == 0 && len(dropped) == 0 {
		return segments, nil
	}
	root, err := os.OpenRoot(idx.home)
	if err != nil {
		return nil, ErrUnsupported
	}
	defer root.Close()
	for _, src := range dropped {
		removeCache(root, src)
	}
	// Work already in progress survives superseded queries. The next query
	// continues from the completed sessions, never from byte zero.
	var cursor atomic.Int64
	var wg sync.WaitGroup
	var cache cacheWriter
	for range min(len(jobs), 4, runtime.GOMAXPROCS(0)) {
		wg.Go(func() {
			var reader sessiontext.Reader
			defer reader.Close()
			for {
				i := int(cursor.Add(1) - 1)
				if i >= len(jobs) || idx.life.Err() != nil || ctx.Err() != nil {
					return
				}
				idx.update(root, &jobs[i], &reader, &cache)
			}
		})
	}
	wg.Wait()
	var failure error
	for i := range jobs {
		j := &jobs[i]
		if j.err != nil {
			failure = j.err
			continue
		}
		if j.next == nil && ctx.Err() != nil {
			continue
		}
		idx.entries[j.src] = j.next
		if j.next != nil {
			segments = append(segments, j.next)
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := idx.life.Err(); err != nil {
		return nil, err
	}
	return segments, failure
}

func (idx *Index) Search(ctx context.Context, sources []Source, query string) ([]Hit, bool, error) {
	segments, err := idx.prepare(ctx, sources)
	if err != nil && len(segments) == 0 {
		return nil, false, err
	}
	hits, more, e := rank(ctx, segments, query)
	if e != nil {
		return nil, false, e
	}
	return hits, more, err
}
