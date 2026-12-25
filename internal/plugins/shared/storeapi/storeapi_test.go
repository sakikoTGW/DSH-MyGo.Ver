package storeapi_test

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"strings"
	"sync"
	"testing"

	"dsh-mygo/internal/plugins/shared/storeapi"
)

// branch is one nested branch object: a pointer so reference identity is
// observable, the way an object reference is in the TypeScript engine.
type branch struct{ N int }

// branchState mirrors the official spec's State (a.a / a.b branches).
type branchState struct {
	A *branch
	B *branch
}

func newBranchState() *branchState {
	return &branchState{A: &branch{N: 1}, B: &branch{N: 10}}
}

// valueState is a value state root: Go has no reference identity for it.
type valueState struct {
	Name  string
	Items []string
}

// didPanic runs fn and returns the recovered panic value, or nil.
func didPanic(fn func()) (recovered any) {
	defer func() { recovered = recover() }()
	fn()
	return nil
}

func requireEqual[T comparable](t *testing.T, what string, got, want T) {
	t.Helper()
	if got != want {
		t.Fatalf("%s: got %v, want %v", what, got, want)
	}
}

// ---- createSnapshotStore: reads, writes, reference stability ----

func TestSnapshotReferenceIsStableUntilAChangeCommits(t *testing.T) {
	store := storeapi.NewSnapshotStore(newBranchState())
	first := store.GetSnapshot()
	for i := 0; i < 3; i++ {
		if store.GetSnapshot() != first {
			t.Fatalf("getSnapshot returned a new reference before any change (read %d)", i)
		}
	}
	requireEqual(t, "init A.N", first.A.N, 1)
	requireEqual(t, "init B.N", first.B.N, 10)
}

func TestUpdateAppliesDraftAndPreservesUntouchedBranches(t *testing.T) {
	store := storeapi.NewSnapshotStore(newBranchState())
	before := store.GetSnapshot()

	store.Update(func(current *branchState) *branchState {
		next := *current // copy-on-write root, the immer draft discipline
		next.A = &branch{N: 2}
		return &next
	})

	after := store.GetSnapshot()
	if after == before {
		t.Fatal("update did not move the snapshot reference")
	}
	requireEqual(t, "after A.N", after.A.N, 2)
	if after.B != before.B {
		t.Fatal("untouched branch B lost its reference; structural sharing was not preserved")
	}
}

func TestNotifiesSynchronouslyPerUpdateByDefault(t *testing.T) {
	store := storeapi.NewSnapshotStore(newBranchState())
	var seen []int
	unsubscribe := store.Subscribe(func() {
		seen = append(seen, store.GetSnapshot().A.N)
	})

	store.Update(func(current *branchState) *branchState {
		next := *current
		next.A = &branch{N: 2}
		return &next
	})
	store.Update(func(current *branchState) *branchState {
		next := *current
		next.A = &branch{N: 3}
		return &next
	})

	if len(seen) != 2 || seen[0] != 2 || seen[1] != 3 {
		t.Fatalf("subscriber saw %v, want [2 3]", seen)
	}

	unsubscribe()
	store.Update(func(current *branchState) *branchState {
		next := *current
		next.A = &branch{N: 4}
		return &next
	})
	if len(seen) != 2 {
		t.Fatalf("subscriber ran after unsubscribe: %v", seen)
	}
}

func TestSetReplacesWholesaleAndNotifiesOnce(t *testing.T) {
	store := storeapi.NewSnapshotStore(newBranchState())
	calls := 0
	store.Subscribe(func() { calls++ })

	next := &branchState{A: &branch{N: 9}, B: &branch{N: 20}}
	store.Set(next)

	if store.GetSnapshot() != next {
		t.Fatal("set did not publish the exact snapshot reference it was given")
	}
	requireEqual(t, "notifications after one set", calls, 1)
}

func TestNoChangeWritesKeepTheReferenceAndNotifyNobody(t *testing.T) {
	store := storeapi.NewSnapshotStore(newBranchState())
	current := store.GetSnapshot()
	calls := 0
	store.Subscribe(func() { calls++ })

	// Object.is(sameRef, sameRef): zustand setState returns without notifying.
	store.Set(current)
	// immer's no-op produce: returning the input is not a change.
	store.Update(func(cur *branchState) *branchState { return cur })

	if store.GetSnapshot() != current {
		t.Fatal("a no-change write moved the snapshot reference")
	}
	requireEqual(t, "notifications after two no-change writes", calls, 0)

	// A structurally equal but distinct reference is a change (Object.is).
	equalContents := &branchState{A: &branch{N: 1}, B: &branch{N: 10}}
	store.Set(equalContents)
	requireEqual(t, "notifications after a distinct equal reference", calls, 1)
	if store.GetSnapshot() != equalContents {
		t.Fatal("set did not publish the distinct equal reference")
	}
}

func TestNoChangeValueRootWritesStaySilent(t *testing.T) {
	store := storeapi.NewSnapshotStore(valueState{Name: "draft", Items: []string{"x"}})
	calls := 0
	store.Subscribe(func() { calls++ })

	store.Update(func(cur valueState) valueState { return cur })
	requireEqual(t, "notifications after a no-op value update", calls, 0)

	store.Update(func(cur valueState) valueState {
		next := cur
		next.Items = []string{"x", "y"}
		return next
	})
	requireEqual(t, "notifications after a value change", calls, 1)
	requireEqual(t, "items after change", len(store.GetSnapshot().Items), 2)
}

func TestSubscribeIsPerCallAndUnsubscribeIsIdempotent(t *testing.T) {
	store := storeapi.NewSnapshotStore(newBranchState())
	calls := 0
	fn := func() { calls++ }

	first := store.Subscribe(fn)
	second := store.Subscribe(fn)

	store.Set(newBranchState())
	requireEqual(t, "duplicate subscriptions each run", calls, 2)

	first()
	first() // idempotent
	store.Set(newBranchState())
	requireEqual(t, "one unsubscribe leaves the other", calls, 3)

	second()
	store.Set(newBranchState())
	requireEqual(t, "both unsubscribed", calls, 3)
}

// ---- raf/microtask batching, expressed as an explicit Flush ----

func TestBatchedModeCoalescesABatchIntoOneNotification(t *testing.T) {
	store := storeapi.NewSnapshotStore(newBranchState(), storeapi.WithFlushMode(storeapi.FlushBatched))
	calls := 0
	store.Subscribe(func() { calls++ })

	store.Update(func(current *branchState) *branchState {
		next := *current
		next.A = &branch{N: 2}
		return &next
	})
	store.Update(func(current *branchState) *branchState {
		next := *current
		next.A = &branch{N: 3}
		return &next
	})
	store.Update(func(current *branchState) *branchState {
		next := *current
		next.B = &branch{N: 11}
		return &next
	})

	// Writes publish immediately; only the notification is deferred, the
	// official raf-mode tradeoff.
	requireEqual(t, "notifications before flush", calls, 0)
	requireEqual(t, "mid-batch read sees the latest state", store.GetSnapshot().A.N, 3)

	if !store.Flush() {
		t.Fatal("flush reported no pending batch")
	}
	requireEqual(t, "notifications after one flush", calls, 1)

	if store.Flush() {
		t.Fatal("flush published a batch with no pending writes")
	}
	requireEqual(t, "notifications after an empty flush", calls, 1)

	// The next batch is independent.
	store.Update(func(current *branchState) *branchState {
		next := *current
		next.A = &branch{N: 4}
		return &next
	})
	requireEqual(t, "notifications before the second flush", calls, 1)
	if !store.Flush() {
		t.Fatal("second flush reported no pending batch")
	}
	requireEqual(t, "notifications after the second flush", calls, 2)
}

func TestBatchedModeSkipsListenersUnsubscribedBeforeFlush(t *testing.T) {
	store := storeapi.NewSnapshotStore(newBranchState(), storeapi.WithFlushMode(storeapi.FlushBatched))
	calls := 0
	unsubscribe := store.Subscribe(func() { calls++ })

	store.Update(func(current *branchState) *branchState {
		next := *current
		next.A = &branch{N: 2}
		return &next
	})
	unsubscribe()

	if !store.Flush() {
		t.Fatal("flush reported no pending batch")
	}
	requireEqual(t, "notifications after unsubscribe and flush", calls, 0)
}

func TestBatchedModeDeliversAPendingBatchToALateSubscriber(t *testing.T) {
	store := storeapi.NewSnapshotStore(newBranchState(), storeapi.WithFlushMode(storeapi.FlushBatched))
	store.Update(func(current *branchState) *branchState {
		next := *current
		next.A = &branch{N: 2}
		return &next
	})

	seen := -1
	store.Subscribe(func() { seen = store.GetSnapshot().A.N })
	if !store.Flush() {
		t.Fatal("flush reported no pending batch")
	}
	requireEqual(t, "late subscriber saw the pending batch", seen, 2)
}

func TestBatchedModeConsumesABatchWithNoSubscribers(t *testing.T) {
	store := storeapi.NewSnapshotStore(newBranchState(), storeapi.WithFlushMode(storeapi.FlushBatched))
	store.Update(func(current *branchState) *branchState {
		next := *current
		next.A = &branch{N: 2}
		return &next
	})
	if !store.Flush() {
		t.Fatal("flush reported no pending batch")
	}

	calls := 0
	store.Subscribe(func() { calls++ })
	if store.Flush() {
		t.Fatal("the consumed batch was published again")
	}
	requireEqual(t, "notifications for the consumed batch", calls, 0)
}

func TestBatchedModeChangeIsStillDetectedLikeSyncMode(t *testing.T) {
	store := storeapi.NewSnapshotStore(newBranchState(), storeapi.WithFlushMode(storeapi.FlushBatched))
	calls := 0
	store.Subscribe(func() { calls++ })
	current := store.GetSnapshot()

	store.Set(current)
	if store.Flush() {
		t.Fatal("a no-change write scheduled a batch")
	}
	requireEqual(t, "notifications after a no-change write", calls, 0)
}

// ---- notifySubscribers containment ----

func TestSubscriberPanicIsContainedAndReported(t *testing.T) {
	type report struct {
		label string
		value any
	}
	var reports []report
	store := storeapi.NewSnapshotStore(newBranchState(), storeapi.WithPanicReporter(
		func(label string, panicValue any) { reports = append(reports, report{label, panicValue}) },
	))

	var order []string
	store.Subscribe(func() {
		order = append(order, "first")
		panic("boom")
	})
	store.Subscribe(func() { order = append(order, "second") })

	store.Update(func(current *branchState) *branchState {
		next := *current
		next.A = &branch{N: 2}
		return &next
	})

	if len(order) != 2 || order[0] != "first" || order[1] != "second" {
		t.Fatalf("subscriber order was %v, want [first second]", order)
	}
	if len(reports) != 1 {
		t.Fatalf("panic reports = %d, want 1", len(reports))
	}
	requireEqual(t, "panic report label", reports[0].label, "[client-store]")
	if reports[0].value != "boom" {
		t.Fatalf("panic report value = %v, want boom", reports[0].value)
	}
	// Publication happens after the commit, so the failing subscriber does not
	// roll the write back.
	requireEqual(t, "committed A.N", store.GetSnapshot().A.N, 2)
}

func TestUpdateMutatorPanicLeavesTheStoreUsable(t *testing.T) {
	store := storeapi.NewSnapshotStore(newBranchState())
	calls := 0
	store.Subscribe(func() { calls++ })

	recovered := didPanic(func() {
		store.Update(func(*branchState) *branchState { panic("mutator boom") })
	})
	if recovered == nil {
		t.Fatal("mutator panic did not propagate")
	}
	requireEqual(t, "notifications after a failed mutator", calls, 0)
	requireEqual(t, "state after a failed mutator", store.GetSnapshot().A.N, 1)

	store.Update(func(current *branchState) *branchState {
		next := *current
		next.A = &branch{N: 2}
		return &next
	})
	requireEqual(t, "the store still writes after a failed mutator", store.GetSnapshot().A.N, 2)
	requireEqual(t, "notifications after the recovered write", calls, 1)
}

func TestNotifySubscribersCopiesTheListAndIsolatesPanics(t *testing.T) {
	var order []string
	reports := 0
	listeners := []func(){
		func() { order = append(order, "first"); panic("bad listener") },
		func() { order = append(order, "second") },
	}
	storeapi.NotifySubscribers(listeners, "[client-store]", func(label string, panicValue any) {
		reports++
	})

	if len(order) != 2 || order[0] != "first" || order[1] != "second" {
		t.Fatalf("listeners ran in order %v, want [first second]", order)
	}
	requireEqual(t, "reported panics", reports, 1)

	// The list is copied before dispatch: a listener added during the round is
	// not called by that round.
	extra := 0
	var growing []func()
	growing = append(growing, func() {
		growing = append(growing, func() { extra++ })
	})
	storeapi.NotifySubscribers(growing, "[client-store]", nil)
	requireEqual(t, "listener added mid-dispatch", extra, 0)

	// A nil entry is skipped, and the default reporter swallows the panic.
	previousWriter := log.Writer()
	log.SetOutput(io.Discard)
	defer log.SetOutput(previousWriter)
	if recovered := didPanic(func() {
		storeapi.NotifySubscribers([]func(){nil, func() { panic("contained") }}, "[client-store]", nil)
	}); recovered != nil {
		t.Fatalf("default panic containment propagated: %v", recovered)
	}
}

func TestInvalidCallbacksPanic(t *testing.T) {
	store := storeapi.NewSnapshotStore(0)
	if recovered := didPanic(func() { store.Subscribe(nil) }); recovered == nil {
		t.Fatal("Subscribe(nil) did not panic")
	}
	if recovered := didPanic(func() { store.Update(nil) }); recovered == nil {
		t.Fatal("Update(nil) did not panic")
	}
}

// ---- shallowEqual ----

type shallowNode struct{ Deep int }

type shallowView struct {
	X int
	Y *shallowNode
}

func TestShallowEqualMirrorsZustandShallow(t *testing.T) {
	leaf := &shallowNode{Deep: 1}
	sharedSlice := []int{1, 2}

	cases := []struct {
		name string
		a    any
		b    any
		want bool
	}{
		{"same nested reference", shallowView{X: 1, Y: leaf}, shallowView{X: 1, Y: leaf}, true},
		{"distinct deeper reference", shallowView{X: 1, Y: &shallowNode{Deep: 1}}, shallowView{X: 1, Y: &shallowNode{Deep: 1}}, false},
		{"same slice contents", []int{1, 2}, []int{1, 2}, true},
		{"different slice order", []int{1, 2}, []int{2, 1}, false},
		{"different slice length", []int{1}, []int{1, 2}, false},
		{"same primitive", 7, 7, true},
		{"different primitive", 7, 8, false},
		{"nil equals nil", nil, nil, true},
		{"nil versus value", nil, 0, false},
		{"same shared slice data", sharedSlice, sharedSlice, true},
		{"pointer roots compare their pointee", &shallowView{X: 1, Y: leaf}, &shallowView{X: 1, Y: leaf}, true},
		{"same map with the same value reference", map[string]*shallowNode{"a": leaf}, map[string]*shallowNode{"a": leaf}, true},
		{"map with a distinct value reference", map[string]*shallowNode{"a": leaf}, map[string]*shallowNode{"a": {Deep: 1}}, false},
		{"map with a different key", map[string]*shallowNode{"a": leaf}, map[string]*shallowNode{"b": leaf}, false},
		{"different container kinds", []int{1}, map[int]int{1: 1}, false},
		{"different struct types", shallowView{X: 1}, struct{ X int }{X: 1}, false},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			requireEqual(t, "shallowEqual", storeapi.ShallowEqual(testCase.a, testCase.b), testCase.want)
		})
	}

	// Identity short-circuits even when a pointer is nil.
	var nilNode *shallowNode
	if !storeapi.ShallowEqual(nilNode, nilNode) {
		t.Fatal("two nil references of the same type are not shallowly equal")
	}
}

// ---- persistence (the official localStorage contract, injected backend) ----

// fakeStorage is the test double for the host persistence backend.
type fakeStorage struct {
	mu          sync.Mutex
	values      map[string][]byte
	loadErr     error
	saveErr     error
	removeErr   error
	loadPanic   bool
	savePanic   bool
	removePanic bool
	loads       []string
	saves       []string
	removes     []string
}

func newFakeStorage() *fakeStorage {
	return &fakeStorage{values: make(map[string][]byte)}
}

func (s *fakeStorage) Load(name string) ([]byte, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loads = append(s.loads, name)
	if s.loadPanic {
		panic("backend load panic")
	}
	if s.loadErr != nil {
		return nil, false, s.loadErr
	}
	data, found := s.values[name]
	return append([]byte(nil), data...), found, nil
}

func (s *fakeStorage) Save(name string, data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.saves = append(s.saves, name)
	if s.savePanic {
		panic("backend save panic")
	}
	if s.saveErr != nil {
		return s.saveErr
	}
	s.values[name] = append([]byte(nil), data...)
	return nil
}

func (s *fakeStorage) Remove(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.removes = append(s.removes, name)
	if s.removePanic {
		panic("backend remove panic")
	}
	if s.removeErr != nil {
		return s.removeErr
	}
	delete(s.values, name)
	return nil
}

func (s *fakeStorage) raw(name string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return string(s.values[name])
}

func (s *fakeStorage) has(name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, found := s.values[name]
	return found
}

func (s *fakeStorage) keys() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	keys := make([]string, 0, len(s.values))
	for key := range s.values {
		keys = append(keys, key)
	}
	return keys
}

func TestPersistenceSavesAndRehydrates(t *testing.T) {
	backend := newFakeStorage()
	store := storeapi.NewSnapshotStore(newBranchState(),
		storeapi.WithPersist("spec-store"), storeapi.WithStorage(backend))
	store.Update(func(current *branchState) *branchState {
		next := *current
		next.A = &branch{N: 42}
		return &next
	})

	raw := backend.raw("spec-store")
	if !strings.Contains(raw, `"N":42`) {
		t.Fatalf("persisted value = %s, want the committed A.N", raw)
	}

	revived := storeapi.NewSnapshotStore(newBranchState(),
		storeapi.WithPersist("spec-store"), storeapi.WithStorage(backend))
	requireEqual(t, "rehydrated A.N", revived.GetSnapshot().A.N, 42)
	requireEqual(t, "rehydrated B.N", revived.GetSnapshot().B.N, 10)
}

func TestPersistenceRehydratesPrimitiveStateWhole(t *testing.T) {
	backend := newFakeStorage()
	store := storeapi.NewSnapshotStore("",
		storeapi.WithPersist("spec-draft"), storeapi.WithStorage(backend))
	store.Set("hello")

	revived := storeapi.NewSnapshotStore("",
		storeapi.WithPersist("spec-draft"), storeapi.WithStorage(backend))
	requireEqual(t, "rehydrated primitive state", revived.GetSnapshot(), "hello")
}

func TestPersistenceRehydrationFailureIsReportedAndNonFatal(t *testing.T) {
	type failure struct {
		action string
		name   string
		err    error
	}
	cases := []struct {
		name  string
		setup func(backend *fakeStorage)
	}{
		{"storage read failure", func(backend *fakeStorage) { backend.loadErr = errors.New("storage read failed") }},
		{"stored JSON failure", func(backend *fakeStorage) { backend.values["spec-broken"] = []byte("{not json") }},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			backend := newFakeStorage()
			testCase.setup(backend)
			var failures []failure
			store := storeapi.NewSnapshotStore(newBranchState(),
				storeapi.WithPersist("spec-broken"),
				storeapi.WithStorage(backend),
				storeapi.WithPersistenceReporter(func(action, name string, err error) {
					failures = append(failures, failure{action, name, err})
				}))

			// The init state survives a failed rehydration, exactly like the
			// official catch-and-report path.
			requireEqual(t, "state after failed rehydration", store.GetSnapshot().A.N, 1)
			if len(failures) != 1 {
				t.Fatalf("reported failures = %d, want 1", len(failures))
			}
			requireEqual(t, "failure action", failures[0].action, storeapi.PersistenceRehydrate)
			requireEqual(t, "failure name", failures[0].name, "spec-broken")
			if failures[0].err == nil {
				t.Fatal("reported failure carried no error")
			}
		})
	}
}

func TestPersistenceSaveFailureIsReportedAndTheWriteStillApplies(t *testing.T) {
	backend := newFakeStorage()
	backend.saveErr = errors.New("storage write failed")
	var actions []string
	var reported error
	store := storeapi.NewSnapshotStore(newBranchState(),
		storeapi.WithPersist("spec-broken-write"),
		storeapi.WithStorage(backend),
		storeapi.WithPersistenceReporter(func(action, name string, err error) {
			actions = append(actions, action)
			reported = err
		}))

	store.Update(func(current *branchState) *branchState {
		next := *current
		next.A = &branch{N: 7}
		return &next
	})

	requireEqual(t, "committed A.N despite the save failure", store.GetSnapshot().A.N, 7)
	if len(actions) != 1 {
		t.Fatalf("reported persistence actions = %v, want one", actions)
	}
	requireEqual(t, "failure action", actions[0], storeapi.PersistenceSave)
	if !errors.Is(reported, backend.saveErr) {
		t.Fatalf("reported error = %v, want the backend failure", reported)
	}
}

func TestPersistenceJSONEncodeFailureIsReportedAndNonFatal(t *testing.T) {
	type unmarshalable struct{ Fn func() }
	backend := newFakeStorage()
	var actions []string
	store := storeapi.NewSnapshotStore(unmarshalable{Fn: func() {}},
		storeapi.WithPersist("spec-unmarshalable"),
		storeapi.WithStorage(backend),
		storeapi.WithPersistenceReporter(func(action, name string, err error) {
			actions = append(actions, action)
			if _, isTypeError := err.(*json.UnsupportedTypeError); !isTypeError {
				t.Fatalf("reported error = %T, want *json.UnsupportedTypeError", err)
			}
		}))

	if recovered := didPanic(func() { store.Set(unmarshalable{}) }); recovered != nil {
		t.Fatalf("encoding failure propagated: %v", recovered)
	}
	if len(actions) != 1 {
		t.Fatalf("reported persistence actions = %v, want one", actions)
	}
}

func TestPersistenceIsInertWithoutABackend(t *testing.T) {
	store := storeapi.NewSnapshotStore(newBranchState(), storeapi.WithPersist("spec-nobackend"))
	if recovered := didPanic(func() {
		store.Update(func(current *branchState) *branchState {
			next := *current
			next.A = &branch{N: 3}
			return &next
		})
	}); recovered != nil {
		t.Fatalf("persist key without a backend panicked: %v", recovered)
	}
	requireEqual(t, "state with inert persistence", store.GetSnapshot().A.N, 3)
}

func TestPersistenceSavesAtTheCommitPointInBatchedMode(t *testing.T) {
	backend := newFakeStorage()
	store := storeapi.NewSnapshotStore(newBranchState(),
		storeapi.WithFlushMode(storeapi.FlushBatched),
		storeapi.WithPersist("spec-batched"),
		storeapi.WithStorage(backend))

	store.Update(func(current *branchState) *branchState {
		next := *current
		next.A = &branch{N: 5}
		return &next
	})
	if !backend.has("spec-batched") {
		t.Fatal("batched mode deferred the persistence save to flush; it must save at commit")
	}
}

func TestPersistenceBackendPanicsAreContained(t *testing.T) {
	// A panic while loading must not fail store creation.
	loadBackend := newFakeStorage()
	loadBackend.loadPanic = true
	var loadActions []string
	store := storeapi.NewSnapshotStore(newBranchState(),
		storeapi.WithPersist("spec-panicking-load"),
		storeapi.WithStorage(loadBackend),
		storeapi.WithPersistenceReporter(func(action, name string, err error) {
			loadActions = append(loadActions, action)
		}))
	requireEqual(t, "state after a panicking load", store.GetSnapshot().A.N, 1)
	requireEqual(t, "reported load failures", len(loadActions), 1)
	requireEqual(t, "load failure action", loadActions[0], storeapi.PersistenceRehydrate)

	// A panic while saving must not skip the notification for a committed change.
	saveBackend := newFakeStorage()
	saveBackend.savePanic = true
	var saveActions []string
	saveStore := storeapi.NewSnapshotStore(newBranchState(),
		storeapi.WithPersist("spec-panicking-save"),
		storeapi.WithStorage(saveBackend),
		storeapi.WithPersistenceReporter(func(action, name string, err error) {
			saveActions = append(saveActions, action)
		}))
	calls := 0
	saveStore.Subscribe(func() { calls++ })
	saveStore.Update(func(current *branchState) *branchState {
		next := *current
		next.A = &branch{N: 7}
		return &next
	})
	requireEqual(t, "state after a panicking save", saveStore.GetSnapshot().A.N, 7)
	requireEqual(t, "notification after a panicking save", calls, 1)
	requireEqual(t, "reported save failures", len(saveActions), 1)
	requireEqual(t, "save failure action", saveActions[0], storeapi.PersistenceSave)

	// A panic while removing stays best-effort.
	removeBackend := newFakeStorage()
	removeBackend.removePanic = true
	handle := storeapi.DefineStore(storeapi.StoreSpec[uiState]{
		Init:    func() uiState { return uiState{} },
		Persist: "spec-panicking-remove",
		Actions: storeapi.ActionsDecl[uiState]{},
	}, storeapi.WithStorage(removeBackend))
	if recovered := didPanic(func() { handle.Create("").ClearPersisted() }); recovered != nil {
		t.Fatalf("clearPersisted propagated a backend panic: %v", recovered)
	}
}

// ---- defineStore ----

// uiState mirrors the official declare() fixture: a selected branch that
// actions leave untouched plus the draft text they write.
type uiState struct {
	Selected *branch
	Panel    *branch
	Draft    string
}

func defineUI(t *testing.T, opts ...storeapi.Option) *storeapi.StoreHandle[uiState] {
	t.Helper()
	return storeapi.DefineStore(storeapi.StoreSpec[uiState]{
		Init: func() uiState {
			return uiState{Selected: &branch{N: 1}, Panel: &branch{N: 100}}
		},
		Actions: storeapi.ActionsDecl[uiState]{
			"select": func(draft uiState, params ...any) uiState {
				draft.Selected = params[0].(*branch)
				return draft
			},
			"setDraft": func(draft uiState, params ...any) uiState {
				draft.Draft = params[0].(string)
				return draft
			},
			"clearDraft": func(draft uiState, params ...any) uiState {
				draft.Draft = ""
				return draft
			},
		},
	}, opts...)
}

func TestDefineStoreCreateYieldsFreshIndependentInstances(t *testing.T) {
	handle := defineUI(t)
	first := handle.Create("")
	second := handle.Create("")

	requireEqual(t, "fresh draft", first.GetSnapshot().Draft, "")
	first.Actions()["setDraft"]("only-a")

	requireEqual(t, "the first instance wrote", first.GetSnapshot().Draft, "only-a")
	requireEqual(t, "the second instance is independent", second.GetSnapshot().Draft, "")
	if first.Store() == second.Store() {
		t.Fatal("create() returned one shared engine store")
	}
	spec := handle.Spec()
	if spec.Init == nil {
		t.Fatal("handle spec lost its init factory")
	}
	requireEqual(t, "declared persist key", spec.Persist, "")
}

func TestDefineStoreBakedActionsWriteThroughUpdate(t *testing.T) {
	instance := defineUI(t).Create("")
	calls := 0
	unsubscribe := instance.Subscribe(func() { calls++ })
	before := instance.GetSnapshot()

	instance.Actions()["setDraft"]("hello")
	instance.Actions()["select"](&branch{N: 5})

	after := instance.GetSnapshot()
	requireEqual(t, "notifications for two action writes", calls, 2)
	requireEqual(t, "draft", after.Draft, "hello")
	requireEqual(t, "selection", after.Selected.N, 5)
	if after.Selected == before.Selected {
		t.Fatal("select did not replace the selected branch within the draft")
	}
	if after.Panel != before.Panel {
		t.Fatal("an untouched branch lost its reference through the baked action")
	}

	unsubscribe()
	instance.Actions()["clearDraft"]()
	requireEqual(t, "draft after clear", instance.GetSnapshot().Draft, "")
	requireEqual(t, "notifications after unsubscribe", calls, 2)
}

func TestDefineStoreScopeKeySuffixesThePersistKeyAndClearPersistedCleansUp(t *testing.T) {
	backend := newFakeStorage()
	handle := storeapi.DefineStore(storeapi.StoreSpec[uiState]{
		Init:    func() uiState { return uiState{} },
		Persist: "spec.chat",
		Actions: storeapi.ActionsDecl[uiState]{
			"setDraft": func(draft uiState, params ...any) uiState {
				draft.Draft = params[0].(string)
				return draft
			},
		},
	}, storeapi.WithStorage(backend))

	handle.Create("s1").Actions()["setDraft"]("one")
	handle.Create("s2").Actions()["setDraft"]("two")
	handle.Create("").Actions()["setDraft"]("root")

	if !strings.Contains(backend.raw("spec.chat.s1"), `"Draft":"one"`) {
		t.Fatalf("scoped s1 value = %s", backend.raw("spec.chat.s1"))
	}
	if !strings.Contains(backend.raw("spec.chat.s2"), `"Draft":"two"`) {
		t.Fatalf("scoped s2 value = %s", backend.raw("spec.chat.s2"))
	}
	if !strings.Contains(backend.raw("spec.chat"), `"Draft":"root"`) {
		t.Fatalf("root value = %s", backend.raw("spec.chat"))
	}

	// Rehydration honors the same suffixed key.
	requireEqual(t, "rehydrated s1 draft", handle.Create("s1").GetSnapshot().Draft, "one")

	// Scope-death cleanup removes exactly the suffixed key.
	handle.Create("s1").ClearPersisted()
	if backend.has("spec.chat.s1") {
		t.Fatal("clearPersisted left the scoped key behind")
	}
	if !backend.has("spec.chat.s2") || !backend.has("spec.chat") {
		t.Fatalf("clearPersisted removed unrelated keys: %v", backend.keys())
	}
}

func TestDefineStorePersistKeyResolution(t *testing.T) {
	handle := storeapi.DefineStore(storeapi.StoreSpec[uiState]{
		Init:    func() uiState { return uiState{} },
		Persist: "spec.chat",
		Actions: storeapi.ActionsDecl[uiState]{},
	})
	requireEqual(t, "root persist key", handle.PersistKey(""), "spec.chat")
	requireEqual(t, "scoped persist key", handle.PersistKey("s1"), "spec.chat.s1")
	requireEqual(t, "no persist key", defineUI(t).PersistKey("s1"), "")
}

func TestDefineStoreClearPersistedIsANoopWithoutKeyOrStorage(t *testing.T) {
	// No persist declaration.
	if recovered := didPanic(func() { defineUI(t).Create("s1").ClearPersisted() }); recovered != nil {
		t.Fatalf("clearPersisted without a persist key panicked: %v", recovered)
	}
	// Declared key, no backend.
	if recovered := didPanic(func() {
		handle := storeapi.DefineStore(storeapi.StoreSpec[uiState]{
			Init:    func() uiState { return uiState{} },
			Persist: "spec.nostorage",
			Actions: storeapi.ActionsDecl[uiState]{},
		})
		handle.Create("").ClearPersisted()
	}); recovered != nil {
		t.Fatalf("clearPersisted without storage panicked: %v", recovered)
	}
}

func TestDefineStoreClearPersistedSwallowsStorageFailures(t *testing.T) {
	backend := newFakeStorage()
	backend.removeErr = errors.New("quota / private mode")
	handle := storeapi.DefineStore(storeapi.StoreSpec[uiState]{
		Init:    func() uiState { return uiState{} },
		Persist: "spec.throwing",
		Actions: storeapi.ActionsDecl[uiState]{},
	}, storeapi.WithStorage(backend))

	if recovered := didPanic(func() { handle.Create("").ClearPersisted() }); recovered != nil {
		t.Fatalf("clearPersisted propagated a storage failure: %v", recovered)
	}
	requireEqual(t, "remove attempts", len(backend.removes), 1)
	requireEqual(t, "removed key", backend.removes[0], "spec.throwing")
}

func TestDefineStoreBatchedInstanceFlushesThroughTheInstance(t *testing.T) {
	instance := defineUI(t, storeapi.WithFlushMode(storeapi.FlushBatched)).Create("")
	calls := 0
	instance.Subscribe(func() { calls++ })

	instance.Actions()["setDraft"]("x")
	requireEqual(t, "notifications before flush", calls, 0)
	if !instance.Flush() {
		t.Fatal("instance flush reported no pending batch")
	}
	requireEqual(t, "notifications after flush", calls, 1)
	requireEqual(t, "draft after flush", instance.GetSnapshot().Draft, "x")
}

func TestDefineStoreRejectsNilDeclarationMembers(t *testing.T) {
	if recovered := didPanic(func() {
		storeapi.DefineStore(storeapi.StoreSpec[uiState]{})
	}); recovered == nil {
		t.Fatal("DefineStore accepted a nil Init")
	}
	if recovered := didPanic(func() {
		storeapi.DefineStore(storeapi.StoreSpec[uiState]{
			Init:    func() uiState { return uiState{} },
			Actions: storeapi.ActionsDecl[uiState]{"broken": nil},
		})
	}); recovered == nil {
		t.Fatal("DefineStore accepted a nil action")
	}
}
