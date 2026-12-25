package storeapi

import (
	"log"
	"reflect"
	"sync"
)

// subscriberLabel is the diagnostic owner prefix the official engine passes to
// notifySubscribers.
const subscriberLabel = "[client-store]"

// FlushMode selects when a committed write publishes its notification.
type FlushMode uint8

const (
	// FlushSync publishes synchronously inside the writing call. It is the zero
	// value and mirrors the official default: controlled inputs need the
	// same-tick echo.
	FlushSync FlushMode = iota
	// FlushBatched defers publication until Flush, so a batch of writes
	// produces one notification. It mirrors the official 'raf' mode, minus the
	// browser animation-frame clock (see the package doc).
	FlushBatched
)

// PanicReporter receives a subscriber panic. A nil reporter logs through
// log.Printf, mirroring the official console.error containment.
type PanicReporter func(label string, panicValue any)

// ObservableSnapshot mirrors the official ObservableSnapshot: the read and
// subscription face shared by stores and adapters.
type ObservableSnapshot[T any] interface {
	// GetSnapshot returns the current snapshot. The reference is stable until a
	// committed change moves it.
	GetSnapshot() T
	// Subscribe registers a change callback and returns the function that
	// removes it. The returned function is idempotent.
	Subscribe(fn func()) (unsubscribe func())
}

// SnapshotStore mirrors the official writable snapshot store: the observable
// face plus the write set. Flush is the Go adaptation of the official
// animation-frame publication clock.
type SnapshotStore[T any] interface {
	ObservableSnapshot[T]
	// Update commits the mutator result. The mutator receives the current
	// snapshot and returns the next one; returning an identical value means
	// "no change".
	Update(mutator func(current T) T)
	// Set replaces the snapshot wholesale.
	Set(next T)
	// Flush publishes the notification for the writes committed since the
	// previous flush. It reports whether a batch was pending; a batch with no
	// subscriber is consumed without calling anyone.
	Flush() bool
}

// listener is one subscription. The id makes removal independent of the
// callback value, which Go cannot compare.
type listener struct {
	id uint64
	fn func()
}

// Store is one live snapshot store: an observable snapshot plus the write set.
// The snapshot and the subscription list are guarded, and every user callback
// (mutator, persistence hook, subscriber) runs outside the lock, so callbacks
// may read the store freely. Like the official single-threaded engine,
// concurrent writes are not ordered against each other: the last commit wins,
// so a host that writes from several goroutines must serialize its writes.
type Store[T any] struct {
	mu        sync.RWMutex
	state     T
	listeners []listener
	nextID    uint64
	pending   bool

	flushMode FlushMode
	report    PanicReporter
	onCommit  func(T)

	// persistMu serializes the persistence commit hook so a slow backend cannot
	// interleave two JSON saves.
	persistMu sync.Mutex
}

var (
	_ ObservableSnapshot[any] = (*Store[any])(nil)
	_ SnapshotStore[any]      = (*Store[any])(nil)
)

// GetSnapshot returns the current snapshot reference.
func (s *Store[T]) GetSnapshot() T {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.state
}

// Subscribe registers fn to run after every committed change and returns its
// unsubscribe function. The unsubscribe function is idempotent and safe to call
// from inside a notification.
func (s *Store[T]) Subscribe(fn func()) func() {
	if fn == nil {
		panic("storeapi: Subscribe requires a non-nil listener")
	}
	s.mu.Lock()
	s.nextID++
	id := s.nextID
	s.listeners = append(s.listeners, listener{id: id, fn: fn})
	s.mu.Unlock()

	var once sync.Once
	return func() {
		once.Do(func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			for i := range s.listeners {
				if s.listeners[i].id != id {
					continue
				}
				copy(s.listeners[i:], s.listeners[i+1:])
				s.listeners[len(s.listeners)-1] = listener{}
				s.listeners = s.listeners[:len(s.listeners)-1]
				return
			}
		})
	}
}

// Update commits the mutator result. The mutator receives the current snapshot
// and runs outside the store lock, so it may read the store; returning a value
// identical to the current snapshot commits nothing and notifies no one
// (immer's no-op produce).
func (s *Store[T]) Update(mutator func(current T) T) {
	if mutator == nil {
		panic("storeapi: Update requires a non-nil mutator")
	}
	s.mu.RLock()
	current := s.state
	s.mu.RUnlock()
	s.commit(mutator(current))
}

// Set replaces the snapshot wholesale, mirroring zustand setState(next, true):
// the root is replaced, never merged. An identical snapshot commits nothing.
func (s *Store[T]) Set(next T) {
	s.commit(next)
}

// commit records next as the committed snapshot and publishes it.
func (s *Store[T]) commit(next T) {
	result := func() commitResult[T] {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.commitLocked(next)
	}()
	s.publish(result)
}

// Flush publishes one notification for the writes committed since the last
// flush when the store is in FlushBatched mode, mirroring one animation frame
// of the official raf mode. It returns whether a batch was pending. In
// FlushSync mode writes have already published, so Flush always returns false.
func (s *Store[T]) Flush() bool {
	s.mu.Lock()
	if !s.pending {
		s.mu.Unlock()
		return false
	}
	s.pending = false
	listeners := copyListeners(s.listeners)
	s.mu.Unlock()

	notifyListeners(listeners, subscriberLabel, s.report)
	return true
}

// commitResult is the publish plan produced under the store lock and executed
// after it is released, so subscribers never run while the store is locked.
type commitResult[T any] struct {
	changed bool
	next    T
	hook    func(T)
	// listeners is empty in FlushBatched mode: the batch publishes at Flush.
	listeners []listener
}

// commitLocked records next as the committed snapshot and returns the publish
// plan. The caller must hold the write lock.
func (s *Store[T]) commitLocked(next T) commitResult[T] {
	if sameSnapshot(s.state, next) {
		return commitResult[T]{}
	}
	s.state = next
	result := commitResult[T]{changed: true, next: next, hook: s.onCommit}
	if s.flushMode == FlushBatched {
		s.pending = true
		return result
	}
	result.listeners = copyListeners(s.listeners)
	return result
}

// publish runs the persistence commit hook and then the subscriber
// notification, both outside the store lock.
func (s *Store[T]) publish(commit commitResult[T]) {
	if !commit.changed {
		return
	}
	if commit.hook != nil {
		commit.hook(commit.next)
	}
	notifyListeners(commit.listeners, subscriberLabel, s.report)
}

// NotifySubscribers mirrors the official notifySubscribers: it copies the
// listener list before dispatch, so subscribing or unsubscribing during a
// notification does not change that round, and it isolates a panicking listener
// so one callback cannot starve the rest. A nil reporter logs through
// log.Printf, and entries that are already nil are skipped. Label names the
// owner in the reported failure, mirroring the official diagnostic prefix.
func NotifySubscribers(listeners []func(), label string, report PanicReporter) {
	for _, fn := range append([]func(){}, listeners...) {
		if fn == nil {
			continue
		}
		callListener(fn, label, report)
	}
}

// notifyListeners dispatches an already-copied subscription list.
func notifyListeners(listeners []listener, label string, report PanicReporter) {
	for _, entry := range listeners {
		if entry.fn == nil {
			continue
		}
		callListener(entry.fn, label, report)
	}
}

// callListener runs one listener and reports a panic instead of propagating it,
// mirroring the official per-subscriber try/catch.
func callListener(fn func(), label string, report PanicReporter) {
	if report == nil {
		report = defaultPanicReporter
	}
	defer func() {
		if panicValue := recover(); panicValue != nil {
			report(label, panicValue)
		}
	}()
	fn()
}

// defaultPanicReporter matches the official console.error containment: the
// failure is reported and the remaining subscribers still run.
func defaultPanicReporter(label string, panicValue any) {
	log.Printf("%s subscriber failed: %v", label, panicValue)
}

// copyListeners snapshots the subscription list so notifications run against a
// stable set.
func copyListeners(listeners []listener) []listener {
	return append([]listener(nil), listeners...)
}

// sameSnapshot mirrors Object.is for the store root: equal primitive values and
// the same reference for reference values. A value struct has no reference
// identity in Go, so an equal value counts as unchanged; use a pointer state
// root when a structurally equal but distinct snapshot must count as a change.
func sameSnapshot[T any](a, b T) bool {
	return identical(reflect.ValueOf(a), reflect.ValueOf(b))
}

// identical reports whether two values are the same fact: equal primitives, the
// same reference for reference values, and field-wise identity for value
// structs and arrays. That is Object.is for the positions Go can express it in.
func identical(a, b reflect.Value) bool {
	if !a.IsValid() || !b.IsValid() {
		return !a.IsValid() && !b.IsValid()
	}
	if a.Type() != b.Type() {
		return false
	}
	switch a.Kind() {
	case reflect.Interface:
		if a.IsNil() || b.IsNil() {
			return a.IsNil() && b.IsNil()
		}
		return identical(a.Elem(), b.Elem())
	case reflect.Pointer, reflect.Map:
		if a.IsNil() || b.IsNil() {
			return a.IsNil() && b.IsNil()
		}
		return a.Pointer() == b.Pointer()
	case reflect.Slice:
		if a.IsNil() || b.IsNil() {
			return a.IsNil() && b.IsNil()
		}
		return a.Pointer() == b.Pointer() && a.Len() == b.Len()
	case reflect.Chan, reflect.UnsafePointer:
		return a.Pointer() == b.Pointer()
	case reflect.Func:
		// Go functions are not comparable, and the code pointer does not
		// distinguish two closures over different state. Only nil matches nil;
		// otherwise the store prefers a spurious notification over a missed one.
		return a.IsNil() && b.IsNil()
	case reflect.String:
		return a.String() == b.String()
	case reflect.Bool:
		return a.Bool() == b.Bool()
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return a.Int() == b.Int()
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return a.Uint() == b.Uint()
	case reflect.Float32, reflect.Float64:
		return a.Float() == b.Float()
	case reflect.Complex64, reflect.Complex128:
		return a.Complex() == b.Complex()
	case reflect.Struct:
		for i := 0; i < a.NumField(); i++ {
			if !identical(a.Field(i), b.Field(i)) {
				return false
			}
		}
		return true
	case reflect.Array:
		for i := 0; i < a.Len(); i++ {
			if !identical(a.Index(i), b.Index(i)) {
				return false
			}
		}
		return true
	default:
		return false
	}
}
