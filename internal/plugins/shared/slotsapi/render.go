package slotsapi

// RenderOpts carries one render call's dispatch options. Which fields apply
// follows the target slot's cardinality: EntryKey for keyed dispatch and hoc
// layer selection, Children for the hoc content the layers wrap, Fallback for
// list/chain fallbacks and Only for list filtering, and HookContext for hooks
// that are bound per render occurrence.
type RenderOpts struct {
	// EntryKey is the keyed dispatch key or the hoc dispatch key.
	EntryKey *string
	// Only filters a list dispatch to one entry id.
	Only string
	// Fallback is the owner-supplied fallback content.
	Fallback any
	// HookContext is the opaque per-render occurrence context.
	HookContext any
	// Children is the innermost content wrapped by hoc layers.
	Children any
	// FallbackOnly renders only the owner fallback without dispatching a chain.
	FallbackOnly bool
	// Overlay keeps a chain fallback mounted under an elected entry.
	Overlay bool
}

// Outlet is one authorized child-slot dispatch: the child key, its declared
// dispatch spec, the owner props supplied by the parent, and the occupants a
// renderer mounts (shadowing winners for ordinary kinds, every entry in
// election order for chain slots).
type Outlet struct {
	// Key is the child slot key.
	Key string
	// Spec is the declared runtime dispatch spec.
	Spec SlotSpec
	// Owner is the owner props share passed at this render call.
	Owner any
	// Entries is the resolved occupant list. It is a snapshot; dispose and
	// re-read to observe later mutations.
	Entries []*StoredEntry
	// Opts is this call's dispatch options.
	Opts RenderOpts
}

// Inline reports the declared inline rendering flag.
func (o Outlet) Inline() bool {
	return o.Spec.Inline
}

// Elect runs a chain outlet's selectors in entry order and returns the first
// elected entry with its matched value. It reports false when every selector
// declines (or the outlet is not a chain), which falls back to the owner's
// fallback content.
func (o Outlet) Elect() (*StoredEntry, any, bool) {
	for _, entry := range o.Entries {
		if entry.Select == nil {
			continue
		}
		if matched, elected := entry.Select(o.Owner); elected {
			return entry, matched, true
		}
	}
	return nil, nil, false
}

// RenderSlot authorizes and resolves one declared non-chain child slot. A key
// outside this entry's children declaration, a chain key, or a disposed entry
// is a reportable contract violation.
func (e *StoredEntry) RenderSlot(key string, owner any, opts ...RenderOpts) (Outlet, error) {
	return e.render(false, key, owner, opts)
}

// RenderSlotChain authorizes and resolves one declared chain child slot.
func (e *StoredEntry) RenderSlotChain(key string, owner any, opts ...RenderOpts) (Outlet, error) {
	return e.render(true, key, owner, opts)
}

func (e *StoredEntry) render(chain bool, key string, owner any, opts []RenderOpts) (Outlet, error) {
	op := "renderSlot"
	if chain {
		op = "renderSlotChain"
	}
	if e == nil || e.registry == nil {
		return Outlet{}, newErrorf(CodeStaleAuthorization, key, "%s(%q) from a disposed registration", op, key)
	}
	if !e.registry.IsLive(e) {
		return Outlet{}, newErrorf(CodeStaleAuthorization, key, "%s(%q) from a disposed registration", op, key)
	}
	spec, declared := e.Children.Lookup(key)
	if !declared {
		return Outlet{}, newErrorf(CodeSlotOwnership, key, "slot %q is not declared by this entry's children", key)
	}
	if chain {
		if spec.Kind != KindChain {
			return Outlet{}, newErrorf(CodeSlotOwnership, key,
				"slot %q is declared %q, not chain — use RenderSlot", key, spec.Kind)
		}
	} else if spec.Kind == KindChain {
		return Outlet{}, newErrorf(CodeSlotOwnership, key,
			"slot %q is declared 'chain' — use RenderSlotChain", key)
	}
	return Outlet{
		Key:     key,
		Spec:    spec,
		Owner:   owner,
		Entries: e.registry.EntriesOfSlot(key),
		Opts:    firstOpts(opts),
	}, nil
}

// RenderSlot authorizes and resolves one declared non-chain child slot of this
// Factory definition.
func (f *StoredFactory) RenderSlot(key string, owner any, opts ...RenderOpts) (Outlet, error) {
	return f.render(false, key, owner, opts)
}

// RenderSlotChain authorizes and resolves one declared chain child slot of this
// Factory definition.
func (f *StoredFactory) RenderSlotChain(key string, owner any, opts ...RenderOpts) (Outlet, error) {
	return f.render(true, key, owner, opts)
}

func (f *StoredFactory) render(chain bool, key string, owner any, opts []RenderOpts) (Outlet, error) {
	op := "renderSlot"
	if chain {
		op = "renderSlotChain"
	}
	if f == nil || f.registry == nil || !f.registry.IsFactoryLive(f) {
		return Outlet{}, newErrorf(CodeStaleAuthorization, key, "%s(%q) from a disposed Factory", op, key)
	}
	spec, declared := f.Children.Lookup(key)
	if !declared {
		return Outlet{}, newErrorf(CodeSlotOwnership, key, "slot %q is not declared by this factory", key)
	}
	if chain {
		if spec.Kind != KindChain {
			return Outlet{}, newErrorf(CodeSlotOwnership, key,
				"slot %q is declared %q, not chain — use RenderSlot", key, spec.Kind)
		}
	} else if spec.Kind == KindChain {
		return Outlet{}, newErrorf(CodeSlotOwnership, key,
			"slot %q is declared 'chain' — use RenderSlotChain", key)
	}
	return Outlet{
		Key:     key,
		Spec:    spec,
		Owner:   owner,
		Entries: f.registry.EntriesOfSlot(key),
		Opts:    firstOpts(opts),
	}, nil
}

// LocalSlot resolves one caller-selectable local Component position declared by
// this Factory definition.
func (f *StoredFactory) LocalSlot(name string) (FactoryLocalSlotDef, error) {
	if f == nil || f.registry == nil || !f.registry.IsFactoryLive(f) {
		return FactoryLocalSlotDef{}, newErrorf(CodeStaleAuthorization, name,
			"useFactorySlot(%q) from a disposed Factory", name)
	}
	local, declared := f.Slots[name]
	if !declared {
		return FactoryLocalSlotDef{}, newErrorf(CodeSlotOwnership, name,
			"local slot %q is not declared by factory %q", name, f.Name)
	}
	return local, nil
}

// RenderRoot resolves the shell's ctx-level root render. It mirrors the
// service-level guard: only the a-priori 'root' slot renders at this level, and
// it must already have a registration.
func (r *Registry) RenderRoot(owner any, opts ...RenderOpts) (Outlet, error) {
	r.mu.Lock()
	record := r.records["root"]
	if record == nil || record.spec == nil {
		r.mu.Unlock()
		return Outlet{}, newErrorf(CodeSlotUndeclared, "root", "slot %q is not declared", "root")
	}
	if len(record.entries) == 0 {
		r.mu.Unlock()
		return Outlet{}, newErrorf(CodeRootNotRegistered, "root",
			"'root' has no registration — a layout entry must register into 'root' before the shell renders it")
	}
	spec := *record.spec
	entries := r.entriesOfSlotLocked(record)
	r.mu.Unlock()
	return Outlet{
		Key:     "root",
		Spec:    spec,
		Owner:   owner,
		Entries: entries,
		Opts:    firstOpts(opts),
	}, nil
}

func firstOpts(opts []RenderOpts) RenderOpts {
	if len(opts) == 0 {
		return RenderOpts{}
	}
	return opts[0]
}
