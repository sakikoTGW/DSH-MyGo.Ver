package nativeplugin

import (
	"fmt"
	"sort"

	"dsh-mygo/internal/plugins/shared/slotsapi"
)

// slot_dispatch.go implements the runtime semantics of the five official slot
// cardinalities over the contributions seated for one slot name. The rules are
// read off the official renderer (packages/client/ui-renderer/src/client/
// scoped-slots.tsx:1354-1509) and the official registry
// (packages/client/ui-slots/src/index.ts:802-846, derived sort at
// internal/slotsapi/registry.go:1008-1022):
//
//	single  the priority winner of its one cell renders; an empty seat falls back
//	list    one row per id cell (its priority winner), ordered by `order`;
//	        `only` filters one id
//	keyed   the entry whose `key` equals the owner's entryKey renders; no entry
//	        for that key falls back
//	chain   entry selectors run in priority order over the owner props; the first
//	        non-declining one elects its entry and receives the result as
//	        `matched`; every decline falls back
//	hoc     the entries registered for the dispatch key become wrapper layers,
//	        outermost first (lowest `order`), an exact-key layer replacing the
//	        wildcard layer with the same id; the owner's content sits innermost
//
// Failly loudly: a chain entry without a select, a keyed entry without a key, or
// a contribution whose declared kind contradicts the contract is a reported
// runtime error, never a silently skipped body. The per-kind rules only decide
// which contributions render; an unknown slot name still renders every
// contribution (the runtime's documented extension-seat behaviour).

// SlotRenderOptions are the owner-side dispatch options of one renderSite.
type SlotRenderOptions struct {
	// EntryKey is the keyed dispatch key or the hoc dispatch key.
	EntryKey string
	// HasEntryKey distinguishes "no key" from an empty key.
	HasEntryKey bool
	// Only filters a list dispatch to one entry id.
	Only string
	// HasOnly reports whether Only applies.
	HasOnly bool
	// HasFallback reports that the owner supplied fallback content (the slot
	// node's own children), which a chain/keyed/list miss renders instead.
	HasFallback bool
}

// slotDispatch is the resolved dispatch outcome of one slot render site.
type slotDispatch struct {
	// Name is the slot key.
	Name string
	// Kind is the kind the dispatch used.
	Kind slotsapi.SlotKind
	// Entries are the contributions to render, in render order.
	Entries []SlotContribution
	// Matched holds the chain election result per entry, aligned with Entries.
	Matched []any
	// Fallback reports that the owner's fallback content renders instead of an
	// entry: a chain where every selector declined, or a keyed/list miss.
	Fallback bool
	// Empty reports that the seat has no contribution at all.
	Empty bool
	// Note explains a fallback/empty outcome for the plugin panel.
	Note string
}

// entryProps merges the dispatch's per-entry props into the render site's owner
// props: a chain-elected entry receives its selector result as `matched`.
func (d slotDispatch) entryProps(index int, props map[string]any) map[string]any {
	if index >= len(d.Matched) || d.Matched[index] == nil {
		return props
	}
	merged := make(map[string]any, len(props)+1)
	for name, value := range props {
		merged[name] = value
	}
	merged["matched"] = d.Matched[index]
	return merged
}

// resolveSlot dispatches one slot name for one render site. props are the owner
// props of the site: a chain entry's selector reads them, and they are what each
// rendered body receives.
func (r *Runtime) resolveSlot(name string, props map[string]any, opts SlotRenderOptions) slotDispatch {
	dispatch := slotDispatch{Name: name}
	contributions := r.slotSeats(name)
	kind, declared := slotKindFor(name)
	if !declared {
		kind = slotsapi.KindList
	}
	// A document may declare the kind of one of the runtime's extension seats;
	// the contract always wins for an official key (slot_contract.go).
	for _, contribution := range contributions {
		if contribution.Name != name || contribution.Kind == "" {
			continue
		}
		if _, official := slotDeclarationFor(name); !official && contribution.Kind.Valid() {
			kind = contribution.Kind
		}
		break
	}
	dispatch.Kind = kind
	if len(contributions) == 0 {
		dispatch.Empty = true
		dispatch.Note = fmt.Sprintf("slot %q has no contribution registered on this host", name)
		return dispatch
	}
	sortSeatContributions(contributions, kind)
	switch kind {
	case slotsapi.KindSingle:
		dispatch.Entries = contributions[:1]
		dispatch.Matched = make([]any, 1)
	case slotsapi.KindKeyed:
		index := keyedCell(contributions, opts)
		if index < 0 {
			dispatch.Fallback = true
			dispatch.Note = keyedMissNote(name, contributions, opts)
			return dispatch
		}
		dispatch.Entries = []SlotContribution{contributions[index]}
		dispatch.Matched = make([]any, 1)
	case slotsapi.KindChain:
		index, matched, ok := r.electChain(name, contributions, props)
		if !ok {
			dispatch.Fallback = true
			dispatch.Note = fmt.Sprintf("chain slot %q had no elected entry; rendering the owner fallback", name)
			return dispatch
		}
		dispatch.Entries = []SlotContribution{contributions[index]}
		dispatch.Matched = []any{matched}
	case slotsapi.KindHoc:
		layers := hocLayers(contributions, opts)
		dispatch.Entries = layers
		dispatch.Matched = make([]any, len(layers))
		if len(layers) == 0 {
			dispatch.Fallback = true
			dispatch.Note = fmt.Sprintf("hoc slot %q has no layer for this dispatch; the owner content renders unwrapped", name)
		}
	default: // list
		entries := contributions
		if opts.HasOnly {
			entries = filterSeatsByID(entries, opts.Only)
		}
		dispatch.Entries = entries
		dispatch.Matched = make([]any, len(entries))
		if len(entries) == 0 {
			dispatch.Fallback = true
			dispatch.Note = fmt.Sprintf("list slot %q has no row for this dispatch", name)
		}
	}
	return dispatch
}

// electChain runs the chain selectors in order and returns the first elected
// entry. A selector that crashes is reported and declines, as the official
// renderer contains a throwing selector (scoped-slots.tsx:1458-1477).
func (r *Runtime) electChain(name string, contributions []SlotContribution, owner map[string]any) (int, any, bool) {
	for index, contribution := range contributions {
		if contribution.Select == nil {
			r.report(&Error{
				Code:   CodeSlotSelectMissing,
				Path:   "slots." + name,
				Detail: fmt.Sprintf("chain slot %q has an entry %q with no select function; it can never be elected", name, contribution.Component),
			})
			continue
		}
		matched, ok := contribution.Select(owner)
		if !ok {
			continue
		}
		return index, matched, true
	}
	return -1, nil, false
}

// keyedCell finds the entry one keyed dispatch renders, or -1 when no entry
// serves the key.
func keyedCell(contributions []SlotContribution, opts SlotRenderOptions) int {
	for index, contribution := range contributions {
		if contribution.HasKey && contribution.Key == opts.EntryKey {
			return index
		}
	}
	return -1
}

// keyedMissNote explains a keyed miss: the difference between "no entry for this
// key" (the owner's fallback is correct) and "entries exist, none for this key"
// (a plugin-side key mismatch worth reporting).
func keyedMissNote(name string, contributions []SlotContribution, opts SlotRenderOptions) string {
	keys := make([]string, 0, len(contributions))
	for _, contribution := range contributions {
		if contribution.HasKey {
			keys = append(keys, contribution.Key)
		}
	}
	rendered := "an empty key"
	if opts.HasEntryKey {
		rendered = fmt.Sprintf("key %q", opts.EntryKey)
	}
	return fmt.Sprintf("keyed slot %q has no entry for %s; registered keys are %v", name, rendered, keys)
}

// hocLayers resolves the wrapper layers of one hoc dispatch: the layers
// registered for the dispatch key plus the wildcard layers, an exact-key layer
// replacing the wildcard layer with the same id, outermost first.
func hocLayers(contributions []SlotContribution, opts SlotRenderOptions) []SlotContribution {
	exactIDs := make(map[string]bool, len(contributions))
	if opts.HasEntryKey {
		for _, contribution := range contributions {
			if contribution.HasKey && contribution.Key == opts.EntryKey {
				exactIDs[contribution.ID] = true
			}
		}
	}
	layers := make([]SlotContribution, 0, len(contributions))
	for _, contribution := range contributions {
		if contribution.HasKey {
			if opts.HasEntryKey && contribution.Key == opts.EntryKey {
				layers = append(layers, contribution)
			}
			continue
		}
		if exactIDs[contribution.ID] {
			continue
		}
		layers = append(layers, contribution)
	}
	sort.SliceStable(layers, func(i, j int) bool {
		if layers[i].Order != layers[j].Order {
			return layers[i].Order < layers[j].Order
		}
		return layers[i].Sequence < layers[j].Sequence
	})
	return layers
}

// filterSeatsByID keeps one list row id.
func filterSeatsByID(contributions []SlotContribution, id string) []SlotContribution {
	kept := make([]SlotContribution, 0, 1)
	for _, contribution := range contributions {
		if contribution.ID == id {
			kept = append(kept, contribution)
		}
	}
	return kept
}

// sortSeatContributions orders contributions the way their kind renders them:
// priority first (the cell shadowing rank), then `order` for list/hoc, then
// registration sequence, which is the official sortEntries rule.
func sortSeatContributions(contributions []SlotContribution, kind slotsapi.SlotKind) {
	sort.SliceStable(contributions, func(i, j int) bool {
		left, right := contributions[i], contributions[j]
		if left.Priority != right.Priority {
			return left.Priority < right.Priority
		}
		if (kind == slotsapi.KindList || kind == slotsapi.KindHoc) && left.Order != right.Order {
			return left.Order < right.Order
		}
		return left.Sequence < right.Sequence
	})
}

// slotSeatProps composes the props share one contribution's declared seats add:
// the store seat (useStore/actions), the locale seat (t) and the session share
// of a session-scoped entry (sessionId/useSession). A declared seat the plugin
// never installed is reported, never ignored.
func (r *Runtime) slotSeatProps(contribution SlotContribution, props map[string]any) map[string]any {
	props = r.storeSeatProps(contribution, props)
	props = r.sessionSeatProps(contribution, props)
	props = r.slotOwnerProps(contribution, props)
	return r.slotLocaleProps(contribution, props)
}

func (r *Runtime) slotLocaleProps(contribution SlotContribution, props map[string]any) map[string]any {
	if contribution.Locale == "" {
		return props
	}
	r.mu.Lock()
	tables := r.locale
	r.mu.Unlock()
	if tables == nil || !tables.hasNamespace(contribution.Locale) {
		r.noteLocale(&Error{
			Code:   CodeSlotLocaleMissing,
			Path:   "slots." + contribution.Name,
			Detail: fmt.Sprintf("slot %q declares locale namespace %q, which has no dictionary installed; the t seat resolves to the key", contribution.Name, contribution.Locale),
		})
	}
	merged := make(map[string]any, len(props)+1)
	for name, value := range props {
		merged[name] = value
	}
	merged["t"] = r.localeText(contribution.Locale)
	// ctx.t inside the component resolves through the same namespace.
	r.noteComponentLocale(contribution.Component, contribution.Locale)
	return merged
}

// slotSpecOfName reports the declared spec of one name: the official contract's
// row, else the kind one of the name's contributions declared, else list (the
// runtime's extension-seat semantics).
func slotSpecOfName(name string, contributions []SlotContribution) slotsapi.SlotSpec {
	if spec, ok := slotSpecFor(name); ok {
		return spec
	}
	for _, contribution := range contributions {
		if contribution.Kind.Valid() {
			return slotsapi.SlotSpec{Kind: contribution.Kind, Scope: contribution.Scope, Inline: contribution.Inline}
		}
	}
	return slotsapi.SlotSpec{Kind: slotsapi.KindList, Scope: slotsapi.ScopeRoot}
}
