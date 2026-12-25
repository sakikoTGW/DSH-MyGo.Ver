package entrycustom

import "dsh-mygo/internal/plugins/shared/storeapi"

// Pins is the in-memory pin set for panel launchers. It mirrors createPanelPins
// (ui-sidebar/src/client/panel-pins.ts:21-35): the fixed panel is ignored,
// writing the current state is a no-op, and the published slice keeps its
// reference until the set changes. Nothing persists automatically, matching the
// official in-memory-only choice (README.md:68-69); Settings is the explicit
// persistence document a host may save.
type Pins struct {
	store *storeapi.Store[[]string]
}

// NewPins creates an empty pin set, the state every plugin load starts from
// (README.md:68).
func NewPins() *Pins {
	return &Pins{store: storeapi.NewSnapshotStore([]string{})}
}

// NewPinsFromSettings seeds the set from a persisted Settings document. Ids that
// cannot be pin choices are normalized away: duplicates collapse, and the fixed
// panel id is dropped.
func NewPinsFromSettings(settings Settings) *Pins {
	return &Pins{store: storeapi.NewSnapshotStore(sanitizeUnpinned(settings.Unpinned))}
}

// Unpinned returns the unpinned panel ids. The slice is the store snapshot: it
// keeps its reference until the set changes, so callers must treat it as
// read-only. A nil receiver has no unpinned ids.
func (p *Pins) Unpinned() []string {
	if p == nil || p.store == nil {
		return []string{}
	}
	return p.store.GetSnapshot()
}

// Pinned reports whether a launcher shows in its region. Every launcher is
// pinned until it is unpinned; the fixed panel is always pinned.
func (p *Pins) Pinned(id string) bool {
	return !containsID(p.Unpinned(), id)
}

// SetPinned pins or unpins one panel launcher and reports whether the set moved.
// The fixed panel is ignored, and writing the current state is a no-op,
// mirroring panel-pins.ts:29-33.
func (p *Pins) SetPinned(id string, pinned bool) bool {
	if p == nil || p.store == nil || id == FixedPanelID {
		return false
	}
	current := p.store.GetSnapshot()
	if pinned == !containsID(current, id) {
		return false
	}
	if pinned {
		next := make([]string, 0, len(current))
		for _, unpinned := range current {
			if unpinned != id {
				next = append(next, unpinned)
			}
		}
		p.store.Set(next)
		return true
	}
	p.store.Set(append(append([]string{}, current...), id))
	return true
}

// Subscribe registers fn to run after every committed pin change and returns the
// function that removes it. The returned function is idempotent; a nil receiver
// never notifies.
func (p *Pins) Subscribe(fn func()) func() {
	if p == nil || p.store == nil || fn == nil {
		return func() {}
	}
	return p.store.Subscribe(fn)
}

// Settings returns the persistence document for the current set: the current
// version and a fresh copy of the unpinned ids.
func (p *Pins) Settings() Settings {
	return Settings{Version: SettingsVersion, Unpinned: append([]string{}, p.Unpinned()...)}
}

// containsID reports whether id is in ids.
func containsID(ids []string, id string) bool {
	for _, candidate := range ids {
		if candidate == id {
			return true
		}
	}
	return false
}
