// Package slotrender adapts the official slots contract mirrored by
// internal/plugins/shared/slotsapi to the native IR engine in
// internal/plugins/nativeplugin.
//
// The adapter closes one loop:
//
//	Register (IR component value)  ->  slotsapi ledger
//	RenderRoot / Outlet / RenderSlot ->  selected occupants
//	selected occupants + props binding ->  one nativeplugin.IR tree
//
// An IR component value is planned at registration time: the adapter resolves
// the component in its source document, copies only the reachable node graph
// under per-registration ids, and stores the plan inside the slotsapi entry's
// opaque Component value. The official registry never interprets that value;
// the render path reads the plan back, applies the live slot dispatch rules
// (single winner, list order, keyed cell, chain election) and merges the
// selected fragments into a document that nativeplugin.ParseIR/New accept.
//
// # Contract points this package relies on
//
//   - the a-priori "root" slot is the only ctx-level render seat
//     (slotsapi.Registry.RenderRoot);
//   - a key outside a parent entry's children declaration is not renderable
//     (slotsapi.StoredEntry.RenderSlot / RenderSlotChain), which is why the host
//     shell registers one declaration-only Shell entry into "root";
//   - Outlet.Entries already carries the shadowing winners for ordinary kinds
//     and every entry in election order for chain slots; the adapter only adds
//     the owner-side filtering (list Only, keyed EntryKey) and chain election;
//   - slotsapi.Component values are opaque to the registry, so the adapter's
//     registration wrapper is the only thing the render path needs to read.
//
// # Gaps (deliberately reported, never faked)
//
// The IR is data plus logic ids; it cannot carry Go closures. Every gap below
// is reported as a *GapError (or a MenuMapping.Gaps entry for data-only menu
// mapping) instead of silently rendering less:
//
//   - Logic faces. A source component's event handlers, expressions, spreads,
//     callback refs and hook functions are logic ids resolved by that document's
//     logic.js. The adapter does not mint ids. A tree composed from several
//     source documents that use logic is refused with GapMixedLogic, because one
//     nativeplugin.Runtime pairs one IR document with one logic module. A static
//     composite tree from several documents keeps the synthetic identity
//     "slotrender.composite"/"slotrender.js"; the host still supplies a logic
//     module, at minimum the no-logic `__np` stub the engine expects.
//   - Inject hooks. An entry inject result's reserved "hooks"/"keyedHooks"
//     compartments become use<Name> selector-hook closures. Only plain members
//     travel into IR props (GapInjectHooks).
//   - Slot-level inject. SlotSpec.Inject plain members travel; hook sources and
//     deferred hook factories have no IR form (GapSlotInject).
//   - Store seats. slotsapi.StoreDecl is function-valued and carries no name;
//     only the declaration form is reported (Binding.StoreForm), while
//     useStore/actions cannot be bound in IR (GapStoreSeat). The host resolves
//     the store and passes snapshots through owner props.
//   - Hook context. RenderOpts.HookContext has no IR field (GapHookContext).
//   - hoc layers. IR v0 has no way to inject the inner content into a wrapper
//     component's `children`, so a hoc slot with layers is refused
//     (GapHocLayers). A hoc seat with no layer renders the owner content
//     unchanged, which is representable.
//   - Chain overlay. Keeping the owner fallback mounted under an elected chain
//     entry is not one IR tree (GapChainOverlay). FallbackOnly is supported.
//   - Owner props. Only JSON-shaped data travels; functions, channels, typed
//     structs, and single-key {"node": …}/{"expr": …} structural markers are
//     refused (GapOwnerProps).
//   - Locale. A registration's locale namespace is metadata on Binding; the IR
//     component node has no locale seat and the engine component id is
//     namespaced per registration. Pair the output document with the source
//     document's logic module/dictionaries when locale copy matters.
//   - Component factories. This adapter registers ordinary slot occupants only.
//     A slotsapi.RegisterFactory definition is not wrapped and a factory value
//     reaching the render path is reported as a foreign component.
//   - Chain election. The adapter runs Outlet.Elect over the render call's owner
//     and composes the elected entry; the output document does not re-run the
//     selector, so an owner change needs a new render. FallbackOnly is honoured;
//     Overlay is GapChainOverlay.
//   - RenderOpts.Children is the hoc owner content and is consumed only by a hoc
//     seat with no layer. It is not a prop on other kinds and does not travel
//     into their output.
//   - Labels. A label thunk is resolved once per render (Label), not carried as
//     a reactive IR value.
//   - Menu/command mapping is data only. The command/menu behavior closures
//     (action Run, popupSelect callbacks, menu item Run) have no IR data form
//     and are listed in MenuMapping.Gaps. The produced node references the host
//     primitives "Menu"/"ContextMenu"; this package neither registers those
//     primitives nor validates the node.
//   - State identity. Each registration gets its own namespaced engine
//     component id ("slotrender.entry.<n>"), so two occurrences of one source
//     component do not share hook state; RenderedEntry.Component reports the
//     source component id while RenderedEntry.EngineComponent reports the id the
//     engine sees.
package slotrender

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"sync/atomic"

	"dsh-mygo/internal/plugins/nativeplugin"
	"dsh-mygo/internal/plugins/shared/slotsapi"
)

// ErrMissingEntryKey reports a keyed slot rendered without an EntryKey. Every
// keyed registration owns a key, so a nil dispatch key can never select a cell.
var ErrMissingEntryKey = errors.New("slotrender: keyed slot render needs an EntryKey")

// Options configures an Adapter.
type Options struct {
	// Registry is the slot registry to register into and render from. Nil lets
	// the adapter create its own (see Adapter.Registry).
	Registry *slotsapi.Registry
	// Document is the fallback source document for component values that name
	// only a component id, a raw node id, or a nativeplugin.Component. A value
	// that carries its own Document ignores this field.
	Document *nativeplugin.IR
	// InjectContext is the declaration-derived input handed to an entry's
	// inject factory on every render (session id, baked store actions).
	InjectContext slotsapi.InjectContext
}

// Adapter registers IR component values into slotsapi slots and renders the
// selected occupants back into an IR document. It is safe for concurrent use:
// plans are immutable after registration, the source documents are treated as
// read-only, and the slotsapi registry owns its own locking.
type Adapter struct {
	registry *slotsapi.Registry
	document *nativeplugin.IR
	inject   slotsapi.InjectContext
	next     atomic.Uint64
}

// New returns an adapter over options.Registry, creating a registry when none
// is supplied.
func New(options Options) *Adapter {
	registry := options.Registry
	if registry == nil {
		registry = slotsapi.NewRegistry()
	}
	return &Adapter{
		registry: registry,
		document: options.Document,
		inject:   options.InjectContext,
	}
}

// Registry returns the slotsapi registry the adapter registers into.
func (a *Adapter) Registry() *slotsapi.Registry { return a.registry }

// Document returns the adapter's fallback source document.
func (a *Adapter) Document() *nativeplugin.IR { return a.document }

// Register contributes one IR component value into a declared slot. The value
// is planned and copied before the slots contract validates the registration, so
// a component value the adapter cannot represent fails without touching the
// ledger. The returned disposer is the slotsapi disposer.
//
// options carries the dispatch identity (key, id, order, priority, children,
// select, label, store, locale); a nativeplugin.SlotDecl component value
// contributes only its Component identity, not the declaration's own options.
func (a *Adapter) Register(options slotsapi.RegisterOptions, component any) (func(), error) {
	projection, err := a.newPlan(component)
	if err != nil {
		return nil, err
	}
	return a.registry.Register(options, &registration{value: component, plan: projection})
}

// shellRegistrant labels a shell entry the adapter registers itself.
const shellRegistrant = "(slotrender host shell)"

// RegisterShell registers the declaration-only host shell entry into the
// a-priori "root" slot. children are the slot keys the host authorizes its
// components to render; registering a component into an undeclared key fails at
// the slotsapi declaration gate, exactly as it does for a hand-written shell.
func (a *Adapter) RegisterShell(children slotsapi.ChildrenDecl, registrant string) (func(), error) {
	if registrant == "" {
		registrant = shellRegistrant
	}
	return a.Register(slotsapi.RegisterOptions{
		Name:       "root",
		Children:   children,
		Registrant: registrant,
		Module:     "slotrender",
	}, Shell{})
}

// Output is one slot render resolved into an IR tree.
type Output struct {
	// Slot is the rendered key ("root" when RenderRoot was used).
	Slot string
	// Spec is the declared dispatch spec of the slot.
	Spec slotsapi.SlotSpec
	// Root is the id of the synthesized root node in Document. It is empty when
	// nothing renders (Empty).
	Root string
	// Document is the composed IR v0 document. It has been validated with
	// nativeplugin.IR.Validate and is ready for nativeplugin.New, paired with the
	// source document's logic module when the fragments use logic.
	Document *nativeplugin.IR
	// Entries are the selected occupants in render order. A fallback body is not
	// an entry and is not listed here.
	Entries []RenderedEntry
	// Fallback reports that the dispatch missed and the owner fallback was the
	// content to render (or would have been, when no fallback value was passed).
	Fallback bool
	// Empty reports that nothing renders: an empty seat, a keyed/list/chain miss
	// with no fallback, or a fallback value the adapter could not represent.
	Empty bool
	// Note explains a fallback or empty outcome for diagnostics.
	Note string
}

// RenderedEntry is one selected slot occupant in an Output.
type RenderedEntry struct {
	// Entry is the live slotsapi registration the occupant came from.
	Entry *slotsapi.StoredEntry
	// Component is the source component id the registration named (empty for a
	// raw-node value).
	Component string
	// EngineComponent is the namespaced component id the output document uses.
	// It is the state/hook identity nativeplugin sees for this occurrence.
	EngineComponent string
	// Node is the wrapper node id in Output.Document.
	Node string
	// Matched is the chain election result for this entry, nil otherwise.
	Matched any
	// Label is the entry's list label resolved at render time.
	Label string
	// Binding is the props mapping of this occurrence, including its gaps.
	Binding *Binding
}

// RenderRoot resolves the a-priori root slot and renders its winner.
func (a *Adapter) RenderRoot(owner any, opts ...slotsapi.RenderOpts) (*Output, error) {
	outlet, err := a.registry.RenderRoot(owner, opts...)
	if err != nil {
		return nil, err
	}
	return a.renderOutlet(outlet)
}

// RenderSlot resolves one child slot authorized by the live root entry. The root
// entry is the host shell that declared the key; a key it did not declare fails
// with the slotsapi ownership error, and a chain slot is dispatched through
// RenderSlotChain.
func (a *Adapter) RenderSlot(key string, owner any, opts ...slotsapi.RenderOpts) (*Output, error) {
	root, err := a.registry.RenderRoot(owner, opts...)
	if err != nil {
		return nil, err
	}
	if key == "root" {
		return a.renderOutlet(root)
	}
	if len(root.Entries) == 0 {
		return nil, fmt.Errorf("slotrender: slot %q cannot render: the root outlet has no entry", key)
	}
	return a.RenderFrom(root.Entries[0], key, owner, opts...)
}

// RenderFrom resolves one child slot authorized by an explicit parent entry.
// It is the render path for a host that keeps its own declaration entry instead
// of registering a Shell into root. A chain slot is dispatched through
// RenderSlotChain automatically.
func (a *Adapter) RenderFrom(parent *slotsapi.StoredEntry, key string, owner any, opts ...slotsapi.RenderOpts) (*Output, error) {
	if parent == nil {
		return nil, fmt.Errorf("slotrender: RenderFrom(%q) needs a parent entry", key)
	}
	spec, declared := parent.Children.Lookup(key)
	var (
		outlet slotsapi.Outlet
		err    error
	)
	if declared && spec.Kind == slotsapi.KindChain {
		outlet, err = parent.RenderSlotChain(key, owner, opts...)
	} else {
		outlet, err = parent.RenderSlot(key, owner, opts...)
	}
	if err != nil {
		return nil, err
	}
	return a.renderOutlet(outlet)
}

// RenderOutlet converts one already-authorized slotsapi outlet into an IR tree.
// It applies the same per-kind dispatch rules as RenderSlot, using the options
// the outlet carries.
func (a *Adapter) RenderOutlet(outlet slotsapi.Outlet) (*Output, error) {
	return a.renderOutlet(outlet)
}

func (a *Adapter) renderOutlet(outlet slotsapi.Outlet) (*Output, error) {
	output := &Output{Slot: outlet.Key, Spec: outlet.Spec}
	selection, err := selectOutlet(outlet)
	if err != nil {
		return nil, fmt.Errorf("slotrender: render slot %q: %w", outlet.Key, err)
	}
	items := make([]renderedItem, 0, len(selection.entries))
	for index, entry := range selection.entries {
		projection, err := planOf(entry)
		if err != nil {
			return nil, fmt.Errorf("slotrender: render slot %q: %w", outlet.Key, err)
		}
		matched := matchedAt(selection.matched, index)
		binding, err := a.Bind(entry, BindOptions{
			Slot:    outlet.Spec,
			Owner:   outlet.Owner,
			Render:  outlet.Opts,
			Inject:  a.inject,
			Matched: matched,
		})
		if err != nil {
			return nil, fmt.Errorf("slotrender: render slot %q: %w", outlet.Key, err)
		}
		items = append(items, renderedItem{
			entry:      entry,
			projection: projection,
			matched:    matched,
			binding:    binding,
		})
	}

	var fallback *plan
	if len(selection.entries) == 0 && selection.fallback {
		fallbackValue := outlet.Opts.Fallback
		if outlet.Spec.Kind == slotsapi.KindHoc {
			fallbackValue = outlet.Opts.Children
		}
		if fallbackValue != nil {
			fallback, err = a.newPlan(fallbackValue)
			if err != nil {
				return nil, fmt.Errorf("slotrender: fallback of slot %q: %w", outlet.Key, err)
			}
			if fallback.shell {
				return nil, &GapError{Op: "RenderSlot(" + outlet.Key + ")", Gaps: []Gap{{
					Feature: GapShellEntry,
					Detail:  "the owner fallback is a declaration-only Shell and draws no content",
				}}}
			}
		}
	}

	output.Fallback = selection.fallback
	output.Note = selection.note
	if len(items) == 0 && fallback == nil {
		output.Empty = true
		return output, nil
	}
	document, root, entries, err := a.compose(outlet.Key, items, fallback)
	if err != nil {
		return nil, err
	}
	output.Document = document
	output.Root = root
	output.Entries = entries
	return output, nil
}

// selection is the outcome of the owner-side dispatch rules over one outlet.
type selection struct {
	entries  []*slotsapi.StoredEntry
	matched  []any
	fallback bool
	note     string
}

func selectOutlet(outlet slotsapi.Outlet) (selection, error) {
	var result selection
	switch outlet.Spec.Kind {
	case slotsapi.KindSingle:
		result.entries = outlet.Entries
		if len(result.entries) == 0 {
			result.fallback = true
			result.note = fmt.Sprintf("single slot %q has no registration; the owner fallback renders", outlet.Key)
		}
	case slotsapi.KindList:
		entries := outlet.Entries
		if outlet.Opts.Only != "" {
			filtered := make([]*slotsapi.StoredEntry, 0, len(entries))
			for _, entry := range entries {
				if id, ok := entry.IDValue(); ok && id == outlet.Opts.Only {
					filtered = append(filtered, entry)
				}
			}
			entries = filtered
		}
		result.entries = entries
		if len(entries) == 0 {
			result.fallback = true
			if outlet.Opts.Only != "" {
				result.note = fmt.Sprintf("list slot %q has no row with id %q; the owner fallback renders", outlet.Key, outlet.Opts.Only)
			} else {
				result.note = fmt.Sprintf("list slot %q has no rows; the owner fallback renders", outlet.Key)
			}
		}
	case slotsapi.KindKeyed:
		if outlet.Opts.EntryKey == nil {
			return selection{}, fmt.Errorf("%w: slot %q", ErrMissingEntryKey, outlet.Key)
		}
		key := *outlet.Opts.EntryKey
		for _, entry := range outlet.Entries {
			if entryKey, ok := entry.KeyValue(); ok && entryKey == key {
				result.entries = append(result.entries, entry)
			}
		}
		if len(result.entries) == 0 {
			result.fallback = true
			result.note = fmt.Sprintf("keyed slot %q has no entry for key %q; the owner fallback renders", outlet.Key, key)
		}
	case slotsapi.KindChain:
		if outlet.Opts.FallbackOnly {
			result.fallback = true
			result.note = fmt.Sprintf("chain slot %q was rendered fallback-only", outlet.Key)
			return result, nil
		}
		entry, matched, elected := outlet.Elect()
		if !elected {
			result.fallback = true
			result.note = fmt.Sprintf("chain slot %q had no elected entry; the owner fallback renders", outlet.Key)
			return result, nil
		}
		if outlet.Opts.Overlay {
			return selection{}, &GapError{Op: "RenderSlot(" + outlet.Key + ")", Gaps: []Gap{{
				Feature: GapChainOverlay,
				Detail:  "an overlay keeps the owner fallback mounted under the elected chain entry; one IR tree cannot express that nesting",
			}}}
		}
		result.entries = []*slotsapi.StoredEntry{entry}
		result.matched = []any{matched}
	case slotsapi.KindHoc:
		if len(outlet.Entries) > 0 {
			return selection{}, &GapError{Op: "RenderSlot(" + outlet.Key + ")", Gaps: []Gap{{
				Feature: GapHocLayers,
				Detail: fmt.Sprintf("hoc slot %q has %d wrapper layer(s); IR v0 has no way to pass the inner content into a wrapper component's `children`, so the nesting cannot be reproduced",
					outlet.Key, len(outlet.Entries)),
			}}}
		}
		result.fallback = true
		result.note = fmt.Sprintf("hoc slot %q has no layer; the owner content renders unchanged", outlet.Key)
	default:
		return selection{}, fmt.Errorf("slot %q declares invalid kind %q", outlet.Key, outlet.Spec.Kind)
	}
	return result, nil
}

func matchedAt(values []any, index int) any {
	if index < 0 || index >= len(values) {
		return nil
	}
	return values[index]
}

// planOf reads the adapter plan back out of one live registration.
func planOf(entry *slotsapi.StoredEntry) (*plan, error) {
	if entry == nil {
		return nil, &GapError{Op: "Render", Gaps: []Gap{{Feature: GapForeignComponent, Detail: "nil slotsapi entry"}}}
	}
	registration, ok := entry.Component.(*registration)
	if !ok || registration == nil || registration.plan == nil {
		return nil, &GapError{Op: "Render", Gaps: []Gap{{
			Feature: GapForeignComponent,
			Detail:  fmt.Sprintf("slot entry %q carries %T, which was not registered through slotrender; its IR form is unknown", diagnosticName(entry), entry.Component),
		}}}
	}
	if registration.plan.shell {
		return nil, &GapError{Op: "Render", Gaps: []Gap{{
			Feature: GapShellEntry,
			Detail:  fmt.Sprintf("slot entry %q is a declaration-only shell and draws no component", diagnosticName(entry)),
		}}}
	}
	return registration.plan, nil
}

// renderedItem is one selected occupant ready for composition.
type renderedItem struct {
	entry      *slotsapi.StoredEntry
	projection *plan
	matched    any
	binding    *Binding
}

// compose merges the selected fragments and the optional fallback into one
// validated IR document.
func (a *Adapter) compose(slot string, items []renderedItem, fallback *plan) (*nativeplugin.IR, string, []RenderedEntry, error) {
	document := &nativeplugin.IR{
		Version:     nativeplugin.IRVersion,
		Nodes:       make(map[string]*nativeplugin.Node),
		Components:  make(map[string]*nativeplugin.Component),
		Styles:      make(map[string]*nativeplugin.Style),
		Breakpoints: make(map[string]float32),
	}
	sources := make([]*nativeplugin.IR, 0, len(items)+1)
	addSource := func(source *nativeplugin.IR) {
		if source == nil {
			return
		}
		for _, existing := range sources {
			if existing == source {
				return
			}
		}
		sources = append(sources, source)
	}
	children := make([]string, 0, len(items)+1)
	addProjection := func(projection *plan, props map[string]any) (string, error) {
		if projection == nil {
			return "", fmt.Errorf("slotrender: nil projection")
		}
		addSource(projection.source)
		for id, node := range projection.nodes {
			if _, exists := document.Nodes[id]; exists {
				return "", fmt.Errorf("slotrender: node id %q collides while composing slot %q", id, slot)
			}
			document.Nodes[id] = node
		}
		for id, component := range projection.components {
			if _, exists := document.Components[id]; exists {
				return "", fmt.Errorf("slotrender: component id %q collides while composing slot %q", id, slot)
			}
			document.Components[id] = component
		}
		for id, style := range projection.styles {
			if _, exists := document.Styles[id]; exists {
				return "", fmt.Errorf("slotrender: style id %q collides while composing slot %q", id, slot)
			}
			document.Styles[id] = style
		}
		for name, width := range projection.breakpoints {
			if existing, ok := document.Breakpoints[name]; ok && existing != width {
				return "", &GapError{Op: "RenderSlot(" + slot + ")", Gaps: []Gap{{
					Feature: GapMixedBreakpoints,
					Detail:  fmt.Sprintf("breakpoint %q is declared at both %v and %v by different source documents", name, existing, width),
				}}}
			}
			document.Breakpoints[name] = width
		}
		wrapper := fmt.Sprintf("slotrender.wrapper.%d", projection.seq)
		document.Nodes[wrapper] = &nativeplugin.Node{
			Kind:  nativeplugin.KindComponent,
			Ref:   projection.component,
			Props: props,
		}
		return wrapper, nil
	}

	rendered := make([]RenderedEntry, 0, len(items))
	for _, item := range items {
		wrapper, err := addProjection(item.projection, item.binding.Props)
		if err != nil {
			return nil, "", nil, err
		}
		children = append(children, wrapper)
		rendered = append(rendered, RenderedEntry{
			Entry:           item.entry,
			Component:       item.projection.sourceComponent,
			EngineComponent: item.projection.component,
			Node:            wrapper,
			Matched:         item.matched,
			Label:           item.binding.Label,
			Binding:         item.binding,
		})
	}
	if fallback != nil {
		wrapper, err := addProjection(fallback, nil)
		if err != nil {
			return nil, "", nil, err
		}
		children = append(children, wrapper)
	}

	root := "slotrender.root"
	if len(children) == 0 {
		return nil, "", nil, fmt.Errorf("slotrender: slot %q has no content to compose", slot)
	}
	document.Nodes[root] = &nativeplugin.Node{Kind: nativeplugin.KindFragment, Children: children}
	if err := composePlugin(document, sources, root, items, fallback); err != nil {
		return nil, "", nil, err
	}
	if err := document.Validate(); err != nil {
		return nil, "", nil, fmt.Errorf("slotrender: composed IR for slot %q is invalid: %w", slot, err)
	}
	return document, root, rendered, nil
}

// composePlugin fills the document header. A tree from one source document keeps
// that document's plugin identity so it pairs with the source logic.js; a static
// tree from several documents gets a composite identity, and any document-level
// data that cannot be merged is a gap.
func composePlugin(document *nativeplugin.IR, sources []*nativeplugin.IR, root string, items []renderedItem, fallback *plan) error {
	if len(sources) == 0 {
		return fmt.Errorf("slotrender: composed tree has no source document")
	}
	if len(sources) == 1 {
		source := sources[0]
		info := source.Plugin
		info.Root = root
		document.Plugin = info
		document.Locale = source.Locale
		document.Locales = source.Locales
		return nil
	}
	for _, item := range items {
		if item.projection.logic {
			return &GapError{Op: "Render", Gaps: []Gap{{
				Feature: GapMixedLogic,
				Detail: fmt.Sprintf("fragments come from %d source documents and %q uses logic functions; one nativeplugin.Runtime pairs one IR document with one logic.js",
					len(sources), sourceName(item.projection.source)),
			}}}
		}
	}
	if fallback != nil && fallback.logic {
		return &GapError{Op: "Render", Gaps: []Gap{{
			Feature: GapMixedLogic,
			Detail:  fmt.Sprintf("fragments come from %d source documents and the owner fallback uses logic functions; one nativeplugin.Runtime pairs one IR document with one logic.js", len(sources)),
		}}}
	}
	document.Plugin = nativeplugin.PluginInfo{
		Name:  "slotrender.composite",
		Entry: "slotrender.js",
		Root:  root,
	}
	if err := mergeDocumentData(document, sources); err != nil {
		return err
	}
	return nil
}

// mergeDocumentData carries document-level locale tables and declared services
// into a composite document only when every source declares the same bytes.
func mergeDocumentData(document *nativeplugin.IR, sources []*nativeplugin.IR) error {
	locale, localeSame := sharedRaw(sources, func(source *nativeplugin.IR) json.RawMessage { return source.Locale })
	locales, localesSame := sharedRaw(sources, func(source *nativeplugin.IR) json.RawMessage { return source.Locales })
	services, servicesSame := sharedRaw(sources, func(source *nativeplugin.IR) json.RawMessage { return source.Plugin.Inject })
	if !localeSame || !localesSame {
		return &GapError{Op: "Render", Gaps: []Gap{{
			Feature: GapMixedPluginData,
			Detail:  "source documents declare different locale tables; IR has one document-level locale table and merging dictionaries would rename keys across plugins",
		}}}
	}
	if !servicesSame {
		return &GapError{Op: "Render", Gaps: []Gap{{
			Feature: GapMixedPluginData,
			Detail:  "source documents declare different Cordis service lists; a composite document has one plugin.inject table",
		}}}
	}
	document.Locale = locale
	document.Locales = locales
	document.Plugin.Inject = services
	return nil
}

func sharedRaw(sources []*nativeplugin.IR, pick func(*nativeplugin.IR) json.RawMessage) (json.RawMessage, bool) {
	var first json.RawMessage
	for index, source := range sources {
		value := pick(source)
		if index == 0 {
			first = value
			continue
		}
		if !bytes.Equal(first, value) {
			return nil, false
		}
	}
	return first, true
}

func sourceName(source *nativeplugin.IR) string {
	if source == nil {
		return ""
	}
	return source.Plugin.Name
}
