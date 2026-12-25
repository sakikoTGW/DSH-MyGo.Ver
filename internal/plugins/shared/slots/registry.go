package slots

import (
	"sort"
	"sync"
)

// registration identifies a single lifetime, not just its public contribution ID.
// Priority layering and restoration are native extensions, not a promise of the
// official client's duplicate-ID registration behavior.
// Keeping shadowed registrations lets cleanup restore the previous winner.
type registration[T any] struct {
	value    T
	id       string
	order    int
	priority int
	sequence uint64
}

type registry[T any] struct {
	mu      sync.RWMutex
	next    uint64
	entries []registration[T]
}

func (r *registry[T]) register(value T, id string, order, priority int) func() {
	r.mu.Lock()
	r.next++
	sequence := r.next
	r.entries = append(r.entries, registration[T]{
		value: value, id: id, order: order, priority: priority, sequence: sequence,
	})
	r.mu.Unlock()

	var once sync.Once
	return func() {
		once.Do(func() {
			r.mu.Lock()
			defer r.mu.Unlock()
			for i, entry := range r.entries {
				if entry.sequence == sequence {
					copy(r.entries[i:], r.entries[i+1:])
					r.entries[len(r.entries)-1] = registration[T]{}
					r.entries = r.entries[:len(r.entries)-1]
					return
				}
			}
		})
	}
}

// snapshot resolves duplicates before sorting. Equal-order IDs retain their first
// still-registered position, even when a later contribution overrides their value.
// No plugin or host callback runs while the registry is locked.
func (r *registry[T]) snapshot() []registration[T] {
	r.mu.RLock()
	entries := append([]registration[T](nil), r.entries...)
	r.mu.RUnlock()

	positions := make(map[string]int, len(entries))
	result := make([]registration[T], 0, len(entries))
	for _, entry := range entries {
		if i, exists := positions[entry.id]; exists {
			if registrationWins(entry.priority, entry.sequence, result[i].priority, result[i].sequence) {
				result[i] = entry
			}
			continue
		}
		positions[entry.id] = len(result)
		result = append(result, entry)
	}
	sort.SliceStable(result, func(i, j int) bool { return result[i].order < result[j].order })
	return result
}

func registrationWins(priority int, sequence uint64, currentPriority int, currentSequence uint64) bool {
	return priority > currentPriority || priority == currentPriority && sequence > currentSequence
}

func registeredValues[T any](entries []registration[T]) []T {
	result := make([]T, len(entries))
	for i, entry := range entries {
		result[i] = entry.value
	}
	return result
}

func noopCleanup() {}
