// Package slotsapi is the Go contract mirror of the official Web client's
// @deepseek-ai/dsh-client-ui-slots package.
//
// Upstream sources read for this mirror:
//
//	.research/upstream/dsh-full/packages/client/ui-slots/src/index.ts
//	.research/upstream/dsh-full/packages/client/ui-slots/src/renderer.ts
//	.research/upstream/dsh-full/packages/client/ui-slots/src/store.ts
//	.research/upstream/dsh-full/packages/client/ui-renderer/src/client/registry.ts
//
// The package mirrors the runtime registry core: the a-priori 'root' slot, the
// declaration gate (registering into an undeclared slot fails, a second
// declaration of one key fails), children declaration as the single source of
// render authorization, the five cardinalities with priority shadowing, the
// per-entry disposer and its recursive declaration cascade, Component Factory
// definitions with their own single-definition ledger, shared store-handle scope
// pinning, and the render-side stale/ownership checks.
//
// Adaptation to Go (each difference is deliberate):
//
//   - Go has no declaration merging, so SlotMap is a runtime table value and
//     SlotMap.Children turns it into the ordered children declaration one
//     registration carries. Slot keys are plain strings.
//   - Register and RegisterFactory return (func(), error) where upstream throws;
//     errors carry an ErrorCode and the offending slot key.
//   - Subscribers are batched behind Flush instead of a browser microtask:
//     mutations mark their slot dirty, and the host calls Flush once per frame.
//     OnMutate and declaration subscribers stay synchronous per mutation.
//   - Callbacks run after the operation's state commit and outside the registry
//     lock. Upstream fires the parent mutation callback before installing the
//     children declaration; here the callback observes the committed table.
//     State transitions stay atomic and the registry is safe for concurrent use.
//   - React hooks are values: the reserved inject "hooks" and "keyedHooks"
//     compartments are exposed as selector-hook props (see InjectFace), and a
//     declared store exposes StoreSeat. There is no hook runtime here; the Go
//     renderer binds snapshots per frame.
//
// Not mirrored yet (the UI layer owns them): the Cordis service wrapper
// ctx.slots (effect lifetimes, slots/changed bridging, inject-over-declaration
// waiting, renderer install), store instance resolution and exclusive-factory
// minting, per-occurrence Factory local Component selection, React standard
// props (SessionStandardProps and friends), and component rendering itself.
package slotsapi
