package nativeplugin

import (
	"fmt"
	"strings"

	"dsh-mygo/internal/plugins/shared/slotsapi"
)

// slot_scope.go enforces the declared data scope of a slot at its render site,
// the Go counterpart of the official scope branches
// (packages/client/ui-renderer/src/client/scoped-slots.tsx:1336-1450,
// 1068-1103):
//
//   - a `session` seat renders only against a bound session. Rendering one
//     without a binding is a composition error (the official renderer throws
//     SlotAssemblyError), reported here with the slot's name instead of drawing
//     the content as if it were root-scoped;
//   - a `session-maybe` seat renders with or without a binding, and its entry
//     remounts when the binding appears or disappears;
//   - a binding change is the mount boundary: the components the session scope
//     owns have their effects torn down and their local state dropped, so the
//     next frame mounts them against the new session. Root-scoped contributions
//     keep their state across a session switch, exactly as the official
//     renderer's per-scope entries do;
//   - a session-scoped entry receives the session share of the standard kit:
//     `sessionId` plus the `useSession` selector hook over the session snapshot
//     the host bound. The rest of the official SessionSnapshot (lifecycle,
//     title, projections, access answers) belongs to the session-controller
//     object layer, which this runtime does not serve yet; SessionNote() states
//     that instead of leaving a component to read an empty snapshot in silence.

// sessionBinding is one read of the runtime's current session binding.
type sessionBinding struct {
	// id is the bound client session id, empty while unbound.
	id string
	// bound reports whether a session is bound at all.
	bound bool
	// generation counts binding changes; a session-scoped contribution is
	// remounted when it moves.
	generation uint64
}

// SetSession binds the runtime to one client session, or clears the binding when
// id is empty. The initial binding comes from Options.Session. A change of
// identity is a remount boundary for every session-scoped and session-maybe
// contribution this runtime owns: their effects run their cleanups and their
// hook state is dropped, so the next frame mounts them against the new session.
// The host calls it from its UI thread, outside a logic call: the cleanups are
// module calls, and the engine serializes them with every other one.
func (r *Runtime) SetSession(id string) {
	id = strings.TrimSpace(id)
	r.mu.Lock()
	bound := id != ""
	if r.sessionID == id && r.sessionBound == bound {
		r.mu.Unlock()
		return
	}
	r.sessionID, r.sessionBound = id, bound
	r.sessionGeneration++
	r.mu.Unlock()
	r.remountSessionScope()
	if service, ok := r.hostService("uiSession"); ok {
		if source, ok := service.(*UiSessionService); ok {
			source.Notify()
		}
	}
}

// SessionBinding reports the bound client session id and whether one is bound.
func (r *Runtime) SessionBinding() (string, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.sessionID, r.sessionBound
}

// sessionBindingSnapshot reads the binding in one step.
func (r *Runtime) sessionBindingSnapshot() sessionBinding {
	r.mu.Lock()
	defer r.mu.Unlock()
	return sessionBinding{id: r.sessionID, bound: r.sessionBound, generation: r.sessionGeneration}
}

// bindOptionSession adopts Options.Session as the initial binding, if the host
// supplied one.
func (r *Runtime) bindOptionSession(options Options) {
	if options.Session == nil {
		return
	}
	id := strings.TrimSpace(options.Session.SessionID())
	if id == "" {
		return
	}
	r.mu.Lock()
	r.sessionID, r.sessionBound = id, true
	r.sessionGeneration = 1
	r.mu.Unlock()
}

// slotScopeOfSpec reports the data scope a render site of one slot follows.
func (r *Runtime) slotScopeOfSpec(name string) slotsapi.SlotScope {
	return r.slotScopeOf(name)
}

// sessionScopeMissing reports whether one slot's strict session seat has no
// binding to render against, and names the seat for the diagnostic. The declared
// scope is the runtime's own declaration for the key, or the scope the
// contributions seated for it carry (a seat another plugin declared).
func (r *Runtime) sessionScopeMissing(name string) (string, bool) {
	scope := r.slotScopeOfSpec(name)
	if scope != slotsapi.ScopeSession {
		for _, contribution := range r.slotSeats(name) {
			if contribution.Scope == slotsapi.ScopeSession {
				scope = slotsapi.ScopeSession
				break
			}
		}
	}
	if scope != slotsapi.ScopeSession {
		return "", false
	}
	if r.renderSessionBinding().bound {
		return "", false
	}
	return fmt.Sprintf("slot %q is declared with scope \"session\" but this host has no session bound (Options.Session, or Runtime.SetSession); the seat rendered its placeholder instead of content", name), true
}

// sessionSeatProps adds the session share of the standard kit to one
// contribution's props: `sessionId` and the `useSession` selector hook. A root
// seat receives none of them (the official root kit has no session share), and a
// session-maybe seat receives them only while a session is bound.
func (r *Runtime) sessionSeatProps(contribution SlotContribution, props map[string]any) map[string]any {
	return r.uiSessionSeatProps(contribution, r.baseSessionSeatProps(contribution, props))
}

func (r *Runtime) baseSessionSeatProps(contribution SlotContribution, props map[string]any) map[string]any {
	if contribution.Scope == slotsapi.ScopeRoot {
		return props
	}
	binding := r.renderSessionBinding(props)
	if !binding.bound {
		if contribution.Scope == slotsapi.ScopeSession {
			// Reported once by the render site (sessionScopeMissing); the props
			// simply carry no session share for a seat that has none.
			return props
		}
		return props
	}
	merged := make(map[string]any, len(props)+2)
	for name, value := range props {
		merged[name] = value
	}
	merged["sessionId"] = binding.id
	merged["useSession"] = sessionSelectorHook(binding.id)
	return merged
}

// sessionSnapshot is the value the `useSession` hook projects. The native
// runtime serves the binding identity; the object layer's remaining session
// state is not part of this seat (SessionNote).
func sessionSnapshot(id string) map[string]any {
	return map[string]any{"id": id, "sessionId": id}
}

// sessionSelectorHook binds the session snapshot into a selector hook, the same
// shape slotsapi.BindSelectorHook gives an inject-face source: the selector reads
// the current snapshot and the hook returns its projection.
func sessionSelectorHook(id string) func(selector func(map[string]any) any) any {
	snapshot := sessionSnapshot(id)
	return func(selector func(map[string]any) any) any {
		if selector == nil {
			return snapshot
		}
		return selector(snapshot)
	}
}

// remountSessionScope tears down and drops the state of every occurrence the
// session scope owns, which is what a session switch does to those entries. An
// occurrence is a component instance, not its definition: dropping only the
// definition's plain key would leave every nested/slot occurrence alive.
func (r *Runtime) remountSessionScope() {
	components := r.sessionScopedComponents()
	if len(components) == 0 {
		return
	}
	scoped := make(map[string]bool, len(components))
	for _, component := range components {
		scoped[component] = true
	}
	r.mu.Lock()
	instances := make([]string, 0)
	for instance, definition := range r.instanceDef {
		if scoped[definition] {
			instances = append(instances, instance)
		}
	}
	r.mu.Unlock()
	r.retireInstances(instances)
	r.mu.Lock()
	for _, component := range components {
		dropComponentFrameState(r.primitiveState, component)
		dropComponentFrameValues(r.inputs, component)
	}
	r.revision++
	r.mu.Unlock()
}

// sessionScopedComponents lists the components seated under a session or
// session-maybe scope, in seat order and without duplicates.
func (r *Runtime) sessionScopedComponents() []string {
	seen := make(map[string]bool)
	var components []string
	for _, contribution := range r.Slots() {
		component := contribution.Component
		if component == "" || contribution.Scope == slotsapi.ScopeRoot || seen[component] {
			continue
		}
		seen[component] = true
		components = append(components, component)
	}
	return components
}

// dropComponentFrameState removes the primitive state cells one component's
// frames own: their keys are "<component>/..." or "<prefix>/<component>/...".
func dropComponentFrameState(state map[string]map[string]any, component string) {
	for key := range state {
		if frameKeyBelongsTo(key, component) {
			delete(state, key)
		}
	}
}

// dropComponentFrameValues removes the input values one component's frames own.
func dropComponentFrameValues(values map[string]string, component string) {
	for key := range values {
		if frameKeyBelongsTo(key, component) {
			delete(values, key)
		}
	}
}

// frameKeyBelongsTo reports whether one frame key names a node of the component:
// the key is the slash-joined prefix, component and node ids (diff.go:71-80).
func frameKeyBelongsTo(key, component string) bool {
	if key == "" || component == "" {
		return false
	}
	for _, segment := range strings.Split(key, "/") {
		if segment == component {
			return true
		}
	}
	return false
}

// SessionNote states the session-share limitation of this seat, or "" when the
// plugin seated nothing that reads it. The session-controller object layer's
// snapshot (lifecycle, title, projections, access) is not served by this
// runtime, so `useSession` projects the binding identity only.
func (r *Runtime) SessionNote() string {
	bound := false
	for _, contribution := range r.Slots() {
		if contribution.Scope != slotsapi.ScopeRoot {
			bound = true
			break
		}
	}
	if !bound {
		return ""
	}
	return "session-scoped slots receive sessionId and useSession over the binding identity; the session-controller snapshot (lifecycle, title, projections, access) is not served yet"
}
