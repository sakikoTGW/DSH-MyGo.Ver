// Package storeapi is the Go contract mirror of the DSH client snapshot-store
// engine, @deepseek-ai/dsh-client-store (packages/client/store/src).
//
// # Mirrored contract
//
//   - A store is an observable source: GetSnapshot returns the current
//     snapshot, Subscribe registers a change callback, and the returned
//     function removes exactly that subscription.
//   - Snapshot reference stability: GetSnapshot returns the same snapshot until
//     a committed write changes the fact. A write that does not change the
//     snapshot (Set with the identical value, Update returning its input)
//     neither moves the reference nor notifies any subscriber, mirroring
//     zustand's Object.is check in setState and immer's no-op produce result.
//   - Every committed change notifies each subscriber once, in subscription
//     order. A panicking subscriber is contained so the remaining subscribers
//     still run, mirroring the official notifySubscribers.
//   - FlushSync publishes inside the writing call (the official default:
//     controlled inputs need the same-tick echo). FlushBatched defers
//     publication to Flush, so a batch of writes coalesces into one
//     notification, mirroring the official 'raf' flush mode. Reads stay
//     immediate in both modes, including the official raf-mode tradeoff where a
//     subscriber added mid-batch reads fresh state and hears it at the next
//     flush.
//   - ShallowEqual mirrors zustand/shallow: one-level equality where nested
//     references compare by identity, for selector slices at the binding site.
//   - DefineStore mirrors the declarative handle: an init factory (fresh state
//     per instance), an optional persistence key, and a named action table.
//     Create(scopeKey) yields an independent engine instance whose persistence
//     key is suffixed by the scope key; ClearPersisted drops exactly that key.
//     Instance identity is caller-owned in the official engine too (create()
//     deliberately neither dedupes nor throws).
//
// # Documented differences from the TypeScript engine
//
//   - Update takes a functional mutator, func(current T) T, instead of an immer
//     draft mutator: Go cannot proxy an arbitrary value. The caller performs
//     the same copy-on-write structural sharing immer performs, and returning
//     the input means "no change" (immer's no-op produce). Untouched branches
//     keep their references when the caller shallow-copies the root, exactly
//     like immer's structural sharing.
//   - Subscriber publication is not scheduled on a browser animation frame.
//     FlushBatched defers it to an explicit Flush call, which the host invokes
//     at its own frame boundary. Coalescing is per batch; there is no
//     microtask fallback because Go has no implicit event-loop turn.
//   - Snapshots are never frozen: Go has no Object.freeze. The store never
//     mutates a published snapshot, so a caller that mutates a value obtained
//     from GetSnapshot is not detected. This matches the official production
//     build (NODE_ENV=production skips devFreeze); the Go package always
//     behaves like production.
//   - Persistence is whole-value JSON through an injected Persistence backend
//     instead of browser localStorage. A persist key without a backend
//     disables persistence silently, the same way a non-browser runtime does.
//     Rehydration and save failures are reported and never fail construction or
//     a write, mirroring the official non-fatal contract.
//   - Selector subscriptions (zustand subscribeWithSelector) and React hooks
//     are not mirrored: the official package's engine product is a bare
//     observable as well, and ShallowEqual is exported for the binding site.
//   - Subscription dispatch snapshots the subscriber list. The official sync
//     mode iterates zustand's live listener Set, so a subscriber removed during
//     that dispatch is skipped there; here it still runs for the round already
//     in flight, the same copy-before-dispatch rule the official raf mode and
//     notifySubscribers follow.
//   - Reference identity for a value state root is not observable in Go: two
//     structurally equal value snapshots compare as unchanged. Use a pointer
//     state root when a distinct-but-equal snapshot must count as a change.
package storeapi
