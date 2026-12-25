package storeapi

import (
	"encoding/json"
	"fmt"
	"log"
)

// Persistence is the whole-value storage behind the persist option. The official
// engine writes JSON strings to the browser's localStorage; a Go host supplies
// its own backend (a file, a settings store, an in-memory test double) and keeps
// the same non-fatal failure contract.
//
// Load reports whether a value exists; a missing value is not an error. A load
// failure is reported and leaves the init state in place. A save failure is
// reported and never fails the write. A remove failure only skips cleanup.
type Persistence interface {
	Load(name string) (data []byte, found bool, err error)
	Save(name string, data []byte) error
	Remove(name string) error
}

// Persistence failure actions reported to a PersistenceReporter.
const (
	// PersistenceRehydrate is a failed read or JSON decode at store creation.
	PersistenceRehydrate = "rehydration"
	// PersistenceSave is a failed JSON encode or write after a committed change.
	PersistenceSave = "persistence"
)

// PersistenceReporter receives a non-fatal persistence failure. A nil reporter
// logs through log.Printf, mirroring the official console.error reporting that
// never fails store creation or a write.
type PersistenceReporter func(action, name string, err error)

// Option configures NewSnapshotStore and DefineStore. The zero configuration is
// FlushSync without persistence, mirroring the official defaults.
type Option func(*options)

// options is the resolved configuration shared by both constructors.
type options struct {
	flush         FlushMode
	persistKey    string
	storage       Persistence
	panicReport   PanicReporter
	persistReport PersistenceReporter
}

// newOptions applies the supplied options in order.
func newOptions(opts []Option) options {
	var cfg options
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	return cfg
}

// WithFlushMode selects when committed writes notify subscribers. The default is
// FlushSync, mirroring the official default flush mode.
func WithFlushMode(mode FlushMode) Option {
	return func(cfg *options) { cfg.flush = mode }
}

// WithPersist enables whole-value JSON persistence for a snapshot store created
// by NewSnapshotStore. It is ignored by DefineStore, whose spec owns the persist
// key and suffixes it per scope. Without a storage backend the key is inert,
// mirroring the official non-browser runtime where persistence silently
// disables.
func WithPersist(name string) Option {
	return func(cfg *options) { cfg.persistKey = name }
}

// WithStorage supplies the persistence backend. It backs either WithPersist for
// a raw snapshot store or StoreSpec.Persist for a DefineStore handle.
func WithStorage(storage Persistence) Option {
	return func(cfg *options) { cfg.storage = storage }
}

// WithPanicReporter overrides the subscriber-panic reporter.
func WithPanicReporter(report PanicReporter) Option {
	return func(cfg *options) { cfg.panicReport = report }
}

// WithPersistenceReporter overrides the non-fatal persistence failure reporter.
func WithPersistenceReporter(report PersistenceReporter) Option {
	return func(cfg *options) { cfg.persistReport = report }
}

// NewSnapshotStore creates a snapshot store seeded with init, mirroring
// createSnapshotStore(init, opts).
func NewSnapshotStore[T any](init T, opts ...Option) *Store[T] {
	return newStore(init, newOptions(opts))
}

// newStore builds the engine store and, when a persist key and backend are both
// configured, rehydrates before any subscriber exists and saves at every commit.
func newStore[T any](init T, cfg options) *Store[T] {
	store := &Store[T]{state: init, flushMode: cfg.flush, report: cfg.panicReport}
	if cfg.persistKey != "" && cfg.storage != nil {
		store.attachPersistence(cfg.persistKey, cfg.storage, cfg.persistReport)
	}
	return store
}

// attachPersistence mirrors the official attachPersistence: a rehydration
// failure is reported and leaves the init state in place, and every later commit
// saves the whole snapshot as JSON. The save hook runs at the commit point, not
// at Flush, matching the official engine where persistence subscribes to the
// engine rather than to the batching wrapper.
func (s *Store[T]) attachPersistence(name string, storage Persistence, report PersistenceReporter) {
	raw, found, err := loadPersistence(storage, name)
	switch {
	case err != nil:
		reportPersistenceFailure(report, PersistenceRehydrate, name, err)
	case found:
		var revived T
		if decodeErr := json.Unmarshal(raw, &revived); decodeErr != nil {
			reportPersistenceFailure(report, PersistenceRehydrate, name, decodeErr)
		} else {
			s.mu.Lock()
			s.state = revived
			s.mu.Unlock()
		}
	}
	s.onCommit = func(snapshot T) { s.saveSnapshot(name, storage, report, snapshot) }
}

// saveSnapshot persists one committed snapshot. The backend is called under the
// persistence lock and only while the snapshot is still current, so concurrent
// writers cannot leave an older value behind as the final persisted state.
func (s *Store[T]) saveSnapshot(name string, storage Persistence, report PersistenceReporter, snapshot T) {
	s.persistMu.Lock()
	defer s.persistMu.Unlock()
	if !sameSnapshot(s.GetSnapshot(), snapshot) {
		return
	}
	raw, err := json.Marshal(snapshot)
	if err != nil {
		reportPersistenceFailure(report, PersistenceSave, name, err)
		return
	}
	if err := savePersistence(storage, name, raw); err != nil {
		reportPersistenceFailure(report, PersistenceSave, name, err)
	}
}

// loadPersistence calls the host backend and turns a panic into a reported
// error, mirroring the official try/catch around localStorage: a broken backend
// never fails store creation.
func loadPersistence(storage Persistence, name string) (raw []byte, found bool, err error) {
	defer func() {
		if panicValue := recover(); panicValue != nil {
			err = fmt.Errorf("persistence load panicked: %v", panicValue)
		}
	}()
	return storage.Load(name)
}

// savePersistence calls the host backend and turns a panic into a reported
// error, so a broken backend cannot skip the notification for a committed
// change.
func savePersistence(storage Persistence, name string, data []byte) (err error) {
	defer func() {
		if panicValue := recover(); panicValue != nil {
			err = fmt.Errorf("persistence save panicked: %v", panicValue)
		}
	}()
	return storage.Save(name, data)
}

// removePersistence calls the host backend and turns a panic into an ignored
// error, mirroring the official best-effort clearPersisted catch-all.
func removePersistence(storage Persistence, name string) (err error) {
	defer func() {
		if panicValue := recover(); panicValue != nil {
			err = fmt.Errorf("persistence remove panicked: %v", panicValue)
		}
	}()
	return storage.Remove(name)
}

// reportPersistenceFailure reports a non-fatal persistence failure. The default
// message keeps the official wording, minus the browser console.
func reportPersistenceFailure(report PersistenceReporter, action, name string, err error) {
	if report == nil {
		log.Printf("snapshot store '%s' %s failed: %v", name, action, err)
		return
	}
	report(action, name, err)
}
