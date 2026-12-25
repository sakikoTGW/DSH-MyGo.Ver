package slotsapi

import (
	"fmt"
	"sort"
	"strings"
	"sync"
)

// builtinDeclarer records the framework's a-priori root declaration.
const builtinDeclarer = "(built-in)"

// EntryErrorInfo reports whether a crashed entry was retired from its cell.
type EntryErrorInfo struct {
	// Abdicated reports that the entry was removed from its cell's projection
	// for the rest of its registration's life.
	Abdicated bool
}

// EntryErrorListener observes ordinary entry and Factory occurrence crashes.
// registration is either a *StoredEntry or a *StoredFactory; key is the slot
// key or "factory:<name>".
type EntryErrorListener func(key string, registration any, err error, info EntryErrorInfo)

// Registry is the slot declaration and registration ledger. It mirrors
// SlotCore: it seeds the a-priori 'root' slot, validates registrations at load
// time, and keeps one lifecycle axis for entries, child declarations, and store
// mounts.
//
// A zero Registry is not usable; construct one with NewRegistry. All methods
// are safe for concurrent use; user callbacks run outside the internal lock
// after the operation's state commit.
type Registry struct {
	mu sync.Mutex

	records   map[string]*slotRecord
	factories map[string]*factoryRecord

	mutateListeners     listenerSet[func(key string)]
	entryErrorListeners listenerSet[EntryErrorListener]

	handleScopes map[StoreDecl]*storeMount

	dirty           []*slotRecord
	dirtySet        map[*slotRecord]struct{}
	dirtyFactories  []*factoryRecord
	dirtyFactorySet map[*factoryRecord]struct{}

	abdicated    map[*StoredEntry]struct{}
	nextSequence uint64
}

type slotRecord struct {
	name             string
	spec             *SlotSpec
	declaredBy       string
	parent           string
	declarationEpoch int
	entries          []*StoredEntry
	version          int
	listeners        listenerSet[func()]
	declarations     listenerSet[func()]
}

func (r *slotRecord) declarer() string {
	if r.declaredBy == "" {
		return "an unknown entry"
	}
	return r.declaredBy
}

type factoryRecord struct {
	definition *StoredFactory
	version    int
	listeners  listenerSet[func()]
}

type storeMount struct {
	scope SlotScope
	count int
}

// NewRegistry returns an empty registry with the a-priori 'root' slot seeded as
// a single/root declaration owned by the framework.
func NewRegistry() *Registry {
	registry := &Registry{
		records:         make(map[string]*slotRecord),
		factories:       make(map[string]*factoryRecord),
		handleScopes:    make(map[StoreDecl]*storeMount),
		dirtySet:        make(map[*slotRecord]struct{}),
		dirtyFactorySet: make(map[*factoryRecord]struct{}),
		abdicated:       make(map[*StoredEntry]struct{}),
	}
	root := registry.recordLocked("root")
	root.spec = &SlotSpec{Kind: KindSingle, Scope: ScopeRoot}
	root.declaredBy = builtinDeclarer
	root.declarationEpoch = 1
	return registry
}

// Register contributes one component to a declared slot and optionally declares
// child slots, a store seat, and the registrant business face.
//
// The returned disposer removes the contribution and recursively collapses
// every child slot it declared. It is idempotent; a disposer whose entry was
// already cascaded away is a no-op.
func (r *Registry) Register(options RegisterOptions, component any) (func(), error) {
	options.Children = options.Children.clone()
	events := &notifications{}
	r.mu.Lock()
	dispose, err := r.registerLocked(options, component, events)
	r.mu.Unlock()
	if err != nil {
		return nil, err
	}
	r.dispatch(events)
	return dispose, nil
}

func (r *Registry) registerLocked(options RegisterOptions, component any, events *notifications) (func(), error) {
	record, ok := r.records[options.Name]
	if !ok || record.spec == nil {
		return nil, newErrorf(CodeSlotUndeclared, options.Name,
			"slot %q is not declared (a parent entry's children table must declare it)", options.Name)
	}
	spec := *record.spec
	priority := 0
	if options.Priority != nil {
		priority = *options.Priority
	}
	switch spec.Kind {
	case KindSingle:
		if occupant := findEntry(record.entries, func(entry *StoredEntry) bool {
			return entry.Priority == priority
		}); occupant != nil {
			return nil, newErrorf(CodeCellConflict, options.Name,
				"single slot %q already has a registration %s", options.Name, occupantHint(priority, occupant))
		}
	case KindKeyed:
		if options.Key == nil {
			return nil, newErrorf(CodeMissingDispatchField, options.Name,
				"keyed slot %q requires a key", options.Name)
		}
		if occupant := findEntry(record.entries, func(entry *StoredEntry) bool {
			return entry.Key != nil && *entry.Key == *options.Key && entry.Priority == priority
		}); occupant != nil {
			return nil, newErrorf(CodeCellConflict, options.Name,
				"keyed slot %q already has an entry for key %q %s", options.Name, *options.Key, occupantHint(priority, occupant))
		}
	case KindList:
		if options.ID == nil {
			return nil, newErrorf(CodeMissingDispatchField, options.Name,
				"list slot %q requires an id", options.Name)
		}
		if occupant := findEntry(record.entries, func(entry *StoredEntry) bool {
			return entry.ID != nil && *entry.ID == *options.ID && entry.Priority == priority
		}); occupant != nil {
			return nil, newErrorf(CodeCellConflict, options.Name,
				"list slot %q already has an entry with id %q %s", options.Name, *options.ID, occupantHint(priority, occupant))
		}
	case KindHoc:
		if options.ID == nil {
			return nil, newErrorf(CodeMissingDispatchField, options.Name,
				"hoc slot %q requires an id", options.Name)
		}
		if occupant := findEntry(record.entries, func(entry *StoredEntry) bool {
			return entry.ID != nil && *entry.ID == *options.ID && sameOptionalString(entry.Key, options.Key) && entry.Priority == priority
		}); occupant != nil {
			cell := fmt.Sprintf("id %q", *options.ID)
			if options.Key != nil {
				cell = fmt.Sprintf("id %q for key %q", *options.ID, *options.Key)
			}
			return nil, newErrorf(CodeCellConflict, options.Name,
				"hoc slot %q already has an entry with %s %s", options.Name, cell, occupantHint(priority, occupant))
		}
	case KindChain:
		if options.Select == nil {
			return nil, newErrorf(CodeMissingDispatchField, options.Name,
				"chain slot %q requires a select function", options.Name)
		}
	default:
		return nil, newErrorf(CodeInvalidDeclaration, options.Name,
			"slot %q has an invalid declared kind %q", options.Name, spec.Kind)
	}
	if err := validateChildren(fmt.Sprintf("slot %q", options.Name), options.Children); err != nil {
		return nil, err
	}
	for _, child := range options.Children {
		if existing, exists := r.records[child.Name]; exists && existing.spec != nil {
			return nil, newErrorf(CodeSlotAlreadyDeclared, child.Name,
				"slot %q is already declared (by %s)", child.Name, existing.declarer())
		}
	}
	pinned, err := r.checkStoreMountLocked(options.Name, spec.Scope, options.Store, false)
	if err != nil {
		return nil, err
	}

	r.nextSequence++
	entry := &StoredEntry{
		Component:  component,
		Key:        cloneStringPtr(options.Key),
		ID:         cloneStringPtr(options.ID),
		Order:      cloneIntPtr(options.Order),
		Label:      cloneLabelPtr(options.Label),
		Priority:   priority,
		Select:     options.Select,
		Inject:     options.Inject,
		Children:   options.Children.clone(),
		Store:      options.Store,
		Locale:     options.Locale,
		Registrant: options.Registrant,
		Module:     options.Module,
		registry:   r,
		sequence:   r.nextSequence,
	}
	if pinned != nil {
		r.mountStoreLocked(pinned, spec.Scope)
	}
	entries := append(append([]*StoredEntry(nil), record.entries...), entry)
	sortEntries(entries, spec.Kind)
	record.entries = entries
	r.markDirtyLocked(record, events)
	r.declareChildrenLocked(options.Name, false, options.Registrant, options.Children, events)

	return func() { r.disposeEntry(record, entry) }, nil
}

// RegisterFactory installs one reusable Component Factory definition. Only one
// definition per factory name may be live; a second registration fails until
// the first disposer runs.
func (r *Registry) RegisterFactory(options RegisterFactoryOptions, component any) (func(), error) {
	options.Children = options.Children.clone()
	events := &notifications{}
	r.mu.Lock()
	dispose, err := r.registerFactoryLocked(options, component, events)
	r.mu.Unlock()
	if err != nil {
		return nil, err
	}
	r.dispatch(events)
	return dispose, nil
}

func (r *Registry) registerFactoryLocked(options RegisterFactoryOptions, component any, events *notifications) (func(), error) {
	if !options.Scope.Valid() {
		return nil, newErrorf(CodeInvalidDeclaration, options.Name,
			"slot factory %q declares invalid scope %q", options.Name, options.Scope)
	}
	if err := validateChildren(fmt.Sprintf("factory %q", options.Name), options.Children); err != nil {
		return nil, err
	}
	if err := validateFactoryLocalSlots(options.Name, options.Slots); err != nil {
		return nil, err
	}
	record := r.factoryRecordLocked(options.Name)
	if record.definition != nil {
		return nil, newErrorf(CodeFactoryAlreadyDefined, options.Name,
			"slot factory %q already has a definition", options.Name)
	}
	for _, child := range options.Children {
		if existing, exists := r.records[child.Name]; exists && existing.spec != nil {
			return nil, newErrorf(CodeSlotAlreadyDeclared, child.Name,
				"slot %q is already declared (by %s)", child.Name, existing.declarer())
		}
	}
	pinned, err := r.checkStoreMountLocked(options.Name, options.Scope, options.Store, true)
	if err != nil {
		return nil, err
	}

	definition := &StoredFactory{
		Name:       options.Name,
		Component:  component,
		Scope:      options.Scope,
		Children:   options.Children.clone(),
		Store:      options.Store,
		Inject:     options.Inject,
		Locale:     options.Locale,
		Slots:      cloneLocalSlots(options.Slots),
		Registrant: options.Registrant,
		registry:   r,
	}
	if pinned != nil {
		r.mountStoreLocked(pinned, options.Scope)
	}
	record.definition = definition
	r.markFactoryDirtyLocked(record)
	r.declareChildrenLocked(options.Name, true, options.Registrant, options.Children, events)

	return func() { r.disposeFactory(record, definition) }, nil
}

func (r *Registry) disposeEntry(record *slotRecord, entry *StoredEntry) {
	events := &notifications{}
	r.mu.Lock()
	if index := indexOfEntry(record.entries, entry); index >= 0 {
		next := make([]*StoredEntry, 0, len(record.entries)-1)
		next = append(next, record.entries[:index]...)
		next = append(next, record.entries[index+1:]...)
		record.entries = next
		r.markDirtyLocked(record, events)
		r.releaseEntryLocked(entry, events)
	}
	r.mu.Unlock()
	r.dispatch(events)
}

func (r *Registry) disposeFactory(record *factoryRecord, definition *StoredFactory) {
	events := &notifications{}
	r.mu.Lock()
	if record.definition == definition {
		record.definition = nil
		r.markFactoryDirtyLocked(record)
		r.releaseStoreMountLocked(definition.Store)
		r.releaseChildrenLocked(definition.Children, events)
	}
	r.mu.Unlock()
	r.dispatch(events)
}

// Entries returns a snapshot of one key's ledger entries in registration
// sequence (list: order) order. The slice is a copy; the entries are the live
// identities.
func (r *Registry) Entries(key string) []*StoredEntry {
	r.mu.Lock()
	defer r.mu.Unlock()
	record := r.records[key]
	if record == nil || len(record.entries) == 0 {
		return nil
	}
	return append([]*StoredEntry(nil), record.entries...)
}

// EntriesOfSlot projects one key's entries to its shadowing winners: the first
// live (non-abdicated) entry of each cell in priority order. Chain keys return
// every entry because election consumes all of them. Undeclared keys return an
// empty slice.
func (r *Registry) EntriesOfSlot(key string) []*StoredEntry {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.entriesOfSlotLocked(r.records[key])
}

func (r *Registry) entriesOfSlotLocked(record *slotRecord) []*StoredEntry {
	if record == nil || record.spec == nil {
		return nil
	}
	if record.spec.Kind == KindChain {
		return append([]*StoredEntry(nil), record.entries...)
	}
	heads := make([]*StoredEntry, 0, len(record.entries))
	seen := make(map[cellKey]struct{}, len(record.entries))
	for _, entry := range record.entries {
		if _, isAbdicated := r.abdicated[entry]; isAbdicated {
			continue
		}
		cell := cellKeyOf(record.spec.Kind, entry)
		if _, exists := seen[cell]; exists {
			continue
		}
		seen[cell] = struct{}{}
		heads = append(heads, entry)
	}
	return heads
}

// Spec returns one declared slot's runtime dispatch spec. The second result is
// false while the key is undeclared, including after its declaration collapsed.
func (r *Registry) Spec(key string) (SlotSpec, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	record := r.records[key]
	if record == nil || record.spec == nil {
		return SlotSpec{}, false
	}
	return *record.spec, true
}

// DeclarationEpoch returns the key's monotonic declaration lifetime. Entry
// additions and removals do not change it; declaration creation and collapse
// each advance it.
func (r *Registry) DeclarationEpoch(key string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	record := r.records[key]
	if record == nil {
		return 0
	}
	return record.declarationEpoch
}

// Version returns the key's monotonic registration version. It advances
// synchronously per mutation; 0 means the key was never touched.
func (r *Registry) Version(key string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	record := r.records[key]
	if record == nil {
		return 0
	}
	return record.version
}

// IsLive reports whether entry is still in some slot's ledger.
func (r *Registry) IsLive(entry *StoredEntry) bool {
	if entry == nil {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, record := range r.records {
		if indexOfEntry(record.entries, entry) >= 0 {
			return true
		}
	}
	return false
}

// Factory returns one live Factory definition.
func (r *Registry) Factory(name string) (*StoredFactory, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	record := r.factories[name]
	if record == nil || record.definition == nil {
		return nil, false
	}
	return record.definition, true
}

// FactoryVersion returns one Factory name's monotonic definition version.
func (r *Registry) FactoryVersion(name string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	record := r.factories[name]
	if record == nil {
		return 0
	}
	return record.version
}

// IsFactoryLive reports whether this exact Factory definition is registered.
func (r *Registry) IsFactoryLive(definition *StoredFactory) bool {
	if definition == nil {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	record := r.factories[definition.Name]
	return record != nil && record.definition == definition
}

// OnMutate subscribes to every mutation synchronously, in commit order, with
// the touched key.
func (r *Registry) OnMutate(fn func(key string)) func() {
	if fn == nil {
		return func() {}
	}
	r.mu.Lock()
	id := r.mutateListeners.add(fn)
	r.mu.Unlock()
	return func() {
		r.mu.Lock()
		r.mutateListeners.remove(id)
		r.mu.Unlock()
	}
}

// Subscribe subscribes to one key's registration changes. Notifications are
// batched: mutations mark the slot dirty and Flush delivers one notification
// per touched key. Subscribing ahead of declaration is allowed.
func (r *Registry) Subscribe(key string, fn func()) func() {
	if fn == nil {
		return func() {}
	}
	r.mu.Lock()
	record := r.recordLocked(key)
	id := record.listeners.add(fn)
	r.mu.Unlock()
	return func() {
		r.mu.Lock()
		record.listeners.remove(id)
		r.mu.Unlock()
	}
}

// SubscribeDeclaration subscribes to one key's declaration and collapse
// boundaries synchronously. Ordinary entry mutations do not notify it.
func (r *Registry) SubscribeDeclaration(key string, fn func()) func() {
	if fn == nil {
		return func() {}
	}
	r.mu.Lock()
	record := r.recordLocked(key)
	id := record.declarations.add(fn)
	r.mu.Unlock()
	return func() {
		r.mu.Lock()
		record.declarations.remove(id)
		r.mu.Unlock()
	}
}

// SubscribeFactory subscribes to one Factory definition's registration
// lifetime. Notifications are batched behind Flush like slot subscriptions.
func (r *Registry) SubscribeFactory(name string, fn func()) func() {
	if fn == nil {
		return func() {}
	}
	r.mu.Lock()
	record := r.factoryRecordLocked(name)
	id := record.listeners.add(fn)
	r.mu.Unlock()
	return func() {
		r.mu.Lock()
		record.listeners.remove(id)
		r.mu.Unlock()
	}
}

// Flush delivers the batched subscription notifications for every slot and
// Factory mutated since the previous Flush. The host calls it once per frame;
// a mutation from inside a listener schedules the next flush.
func (r *Registry) Flush() {
	r.mu.Lock()
	dirty := r.dirty
	r.dirty = nil
	r.dirtySet = make(map[*slotRecord]struct{})
	dirtyFactories := r.dirtyFactories
	r.dirtyFactories = nil
	r.dirtyFactorySet = make(map[*factoryRecord]struct{})
	slotListeners := make([][]func(), len(dirty))
	for index, record := range dirty {
		slotListeners[index] = record.listeners.snapshot()
	}
	factoryListeners := make([][]func(), len(dirtyFactories))
	for index, record := range dirtyFactories {
		factoryListeners[index] = record.listeners.snapshot()
	}
	r.mu.Unlock()

	for index := range dirty {
		for _, listener := range slotListeners[index] {
			listener()
		}
	}
	for index := range dirtyFactories {
		for _, listener := range factoryListeners[index] {
			listener()
		}
	}
}

// ReportEntryError reports a crash at one entry boundary. With abdicate set (the
// shadowing kinds: single, keyed, list) the entry retires from its cell for the
// rest of its registration's life, so the next survivor renders; the
// registration itself stays on the ledger and its disposer keeps working. A
// repeated abdicating report is a no-op.
func (r *Registry) ReportEntryError(key string, entry *StoredEntry, err error, abdicate bool) {
	if entry == nil {
		return
	}
	events := &notifications{}
	r.mu.Lock()
	if abdicate {
		if _, already := r.abdicated[entry]; already {
			r.mu.Unlock()
			return
		}
		r.abdicated[entry] = struct{}{}
		if record, exists := r.records[key]; exists {
			r.markDirtyLocked(record, events)
		}
	}
	listeners := r.entryErrorListeners.snapshot()
	r.mu.Unlock()

	r.dispatch(events)
	for _, listener := range listeners {
		listener(key, entry, err, EntryErrorInfo{Abdicated: abdicate})
	}
}

// ReportFactoryError reports a contained Factory occurrence crash without
// retiring the shared definition. Listeners observe the key "factory:<name>".
func (r *Registry) ReportFactoryError(name string, registration any, err error) {
	r.mu.Lock()
	listeners := r.entryErrorListeners.snapshot()
	r.mu.Unlock()
	for _, listener := range listeners {
		listener("factory:"+name, registration, err, EntryErrorInfo{})
	}
}

// OnEntryError subscribes to entry and Factory occurrence crash reports
// synchronously, after any abdication mutation.
func (r *Registry) OnEntryError(fn EntryErrorListener) func() {
	if fn == nil {
		return func() {}
	}
	r.mu.Lock()
	id := r.entryErrorListeners.add(fn)
	r.mu.Unlock()
	return func() {
		r.mu.Lock()
		r.entryErrorListeners.remove(id)
		r.mu.Unlock()
	}
}

// LiveSlotOccupant is one JSON-safe live ledger occupant.
type LiveSlotOccupant struct {
	Registrant string
	Key        *string
	ID         *string
	Order      *int
	Priority   int
	Active     bool
}

// LiveCompositionNode is one JSON-safe live Slot or Factory node. Type is
// "slot" or "factory"; fields that do not apply to that type stay zero.
type LiveCompositionNode struct {
	Type       string
	Name       string
	Kind       SlotKind
	Scope      SlotScope
	DeclaredBy string
	Registrant string
	Occupants  []LiveSlotOccupant
	Children   []LiveCompositionNode
}

// Snapshot returns every live root Slot and Factory tree, Slots first, each
// group sorted by name.
func (r *Registry) Snapshot() []LiveCompositionNode {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.snapshotLocked("", false)
}

// SnapshotOf returns the live tree rooted at one exact Slot key or
// "factory:<name>". An unavailable root returns nil.
func (r *Registry) SnapshotOf(root string) []LiveCompositionNode {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.snapshotLocked(root, true)
}

func (r *Registry) snapshotLocked(root string, selected bool) []LiveCompositionNode {
	if selected {
		if strings.HasPrefix(root, "factory:") {
			name := strings.TrimPrefix(root, "factory:")
			node, ok := r.factoryNodeLocked(name, map[string]struct{}{"factory:" + name: {}})
			if !ok {
				return nil
			}
			return []LiveCompositionNode{node}
		}
		node, ok := r.slotNodeLocked(root, map[string]struct{}{})
		if !ok {
			return nil
		}
		return []LiveCompositionNode{node}
	}
	slotNames := make([]string, 0, len(r.records))
	for name, record := range r.records {
		if record.spec != nil && record.parent == "" {
			slotNames = append(slotNames, name)
		}
	}
	sort.Strings(slotNames)
	nodes := make([]LiveCompositionNode, 0, len(slotNames))
	for _, name := range slotNames {
		node, ok := r.slotNodeLocked(name, map[string]struct{}{})
		if ok {
			nodes = append(nodes, node)
		}
	}
	factoryNames := make([]string, 0, len(r.factories))
	for name, record := range r.factories {
		if record.definition != nil {
			factoryNames = append(factoryNames, name)
		}
	}
	sort.Strings(factoryNames)
	for _, name := range factoryNames {
		node, ok := r.factoryNodeLocked(name, map[string]struct{}{"factory:" + name: {}})
		if ok {
			nodes = append(nodes, node)
		}
	}
	return nodes
}

func (r *Registry) slotNodeLocked(name string, seen map[string]struct{}) (LiveCompositionNode, bool) {
	record := r.records[name]
	if record == nil || record.spec == nil {
		return LiveCompositionNode{}, false
	}
	if _, cycle := seen[name]; cycle {
		return LiveCompositionNode{}, false
	}
	branch := cloneSet(seen)
	branch[name] = struct{}{}
	childNames := make([]string, 0, len(r.records))
	for candidate, child := range r.records {
		if child.spec != nil && child.parent == name {
			childNames = append(childNames, candidate)
		}
	}
	sort.Strings(childNames)
	children := make([]LiveCompositionNode, 0, len(childNames))
	for _, childName := range childNames {
		childNode, ok := r.slotNodeLocked(childName, branch)
		if ok {
			children = append(children, childNode)
		}
	}
	active := make(map[*StoredEntry]struct{}, len(record.entries))
	for _, entry := range r.entriesOfSlotLocked(record) {
		active[entry] = struct{}{}
	}
	occupants := make([]LiveSlotOccupant, 0, len(record.entries))
	for _, entry := range record.entries {
		_, isActive := active[entry]
		occupants = append(occupants, LiveSlotOccupant{
			Registrant: entry.Registrant,
			Key:        entry.Key,
			ID:         entry.ID,
			Order:      entry.Order,
			Priority:   entry.Priority,
			Active:     isActive,
		})
	}
	return LiveCompositionNode{
		Type:       "slot",
		Name:       name,
		Kind:       record.spec.Kind,
		Scope:      record.spec.Scope,
		DeclaredBy: record.declaredBy,
		Occupants:  occupants,
		Children:   children,
	}, true
}

func (r *Registry) factoryNodeLocked(name string, seen map[string]struct{}) (LiveCompositionNode, bool) {
	record := r.factories[name]
	if record == nil || record.definition == nil {
		return LiveCompositionNode{}, false
	}
	parent := "factory:" + name
	childNames := make([]string, 0, len(r.records))
	for candidate, child := range r.records {
		if child.spec != nil && child.parent == parent {
			childNames = append(childNames, candidate)
		}
	}
	sort.Strings(childNames)
	children := make([]LiveCompositionNode, 0, len(childNames))
	for _, childName := range childNames {
		childNode, ok := r.slotNodeLocked(childName, seen)
		if ok {
			children = append(children, childNode)
		}
	}
	return LiveCompositionNode{
		Type:       "factory",
		Name:       name,
		Scope:      record.definition.Scope,
		Registrant: record.definition.Registrant,
		Children:   children,
	}, true
}

func (r *Registry) declareChildrenLocked(owner string, factory bool, registrant string, children ChildrenDecl, events *notifications) {
	if len(children) == 0 {
		return
	}
	declared := make([]*slotRecord, 0, len(children))
	for _, child := range children {
		record := r.recordLocked(child.Name)
		spec := child.Spec
		record.spec = &spec
		if factory {
			record.declaredBy = fmt.Sprintf("factory %q", owner)
			record.parent = "factory:" + owner
		} else {
			record.declaredBy = fmt.Sprintf("an entry in %q", owner)
			record.parent = owner
		}
		if registrant != "" {
			record.declaredBy += fmt.Sprintf(" (%s)", registrant)
		}
		record.declarationEpoch++
		declared = append(declared, record)
	}
	for _, record := range declared {
		r.markDirtyLocked(record, events)
	}
	for _, record := range declared {
		events.declare(record.declarations.snapshot())
	}
}

func (r *Registry) releaseEntryLocked(entry *StoredEntry, events *notifications) {
	if entry == nil {
		return
	}
	delete(r.abdicated, entry)
	r.releaseStoreMountLocked(entry.Store)
	r.releaseChildrenLocked(entry.Children, events)
}

func (r *Registry) releaseChildrenLocked(children ChildrenDecl, events *notifications) {
	for _, child := range children {
		record := r.records[child.Name]
		if record == nil {
			continue
		}
		doomed := record.entries
		record.spec = nil
		record.declaredBy = ""
		record.parent = ""
		record.declarationEpoch++
		record.entries = nil
		r.markDirtyLocked(record, events)
		events.declare(record.declarations.snapshot())
		for _, entry := range doomed {
			r.releaseEntryLocked(entry, events)
		}
	}
}

func (r *Registry) markDirtyLocked(record *slotRecord, events *notifications) {
	record.version++
	events.mutate(record.name, r.mutateListeners.snapshot())
	if _, dirty := r.dirtySet[record]; !dirty {
		r.dirtySet[record] = struct{}{}
		r.dirty = append(r.dirty, record)
	}
}

func (r *Registry) markFactoryDirtyLocked(record *factoryRecord) {
	record.version++
	if _, dirty := r.dirtyFactorySet[record]; !dirty {
		r.dirtyFactorySet[record] = struct{}{}
		r.dirtyFactories = append(r.dirtyFactories, record)
	}
}

func (r *Registry) checkStoreMountLocked(name string, scope SlotScope, store StoreDecl, factory bool) (StoreDecl, error) {
	if store == nil {
		return nil, nil
	}
	if IsStoreFactory(store) {
		return nil, nil
	}
	if mount, exists := r.handleScopes[store]; exists && mount.scope != scope {
		if factory {
			return nil, newErrorf(CodeStoreScopeConflict, name,
				"store handle mounted under factory %q (scope %q) is already mounted under scope %q — one handle, one scope",
				name, scope, mount.scope)
		}
		return nil, newErrorf(CodeStoreScopeConflict, name,
			"store handle mounted under %q (scope %q) is already mounted under scope %q — one handle, one scope",
			name, scope, mount.scope)
	}
	return store, nil
}

func (r *Registry) mountStoreLocked(store StoreDecl, scope SlotScope) {
	if mount, exists := r.handleScopes[store]; exists {
		mount.count++
		return
	}
	r.handleScopes[store] = &storeMount{scope: scope, count: 1}
}

func (r *Registry) releaseStoreMountLocked(store StoreDecl) {
	if store == nil || IsStoreFactory(store) {
		return
	}
	mount, exists := r.handleScopes[store]
	if !exists {
		return
	}
	mount.count--
	if mount.count <= 0 {
		delete(r.handleScopes, store)
	}
}

func (r *Registry) recordLocked(name string) *slotRecord {
	if record, exists := r.records[name]; exists {
		return record
	}
	record := &slotRecord{name: name}
	r.records[name] = record
	return record
}

func (r *Registry) factoryRecordLocked(name string) *factoryRecord {
	if record, exists := r.factories[name]; exists {
		return record
	}
	record := &factoryRecord{}
	r.factories[name] = record
	return record
}

// notifications is the ordered, lock-free dispatch log of one operation:
// mutation callbacks interleaved with declaration callbacks exactly in commit
// order.
type notifications struct {
	items []notification
}

type notification struct {
	key          string
	mutations    []func(string)
	declarations []func()
}

func (n *notifications) mutate(key string, listeners []func(string)) {
	if len(listeners) == 0 {
		return
	}
	n.items = append(n.items, notification{key: key, mutations: listeners})
}

func (n *notifications) declare(listeners []func()) {
	if len(listeners) == 0 {
		return
	}
	n.items = append(n.items, notification{declarations: listeners})
}

func (n *notifications) dispatch() {
	for _, item := range n.items {
		for _, listener := range item.mutations {
			listener(item.key)
		}
		for _, listener := range item.declarations {
			listener()
		}
	}
}

func (r *Registry) dispatch(events *notifications) {
	if events == nil {
		return
	}
	events.dispatch()
}

type cellKey struct {
	hasKey bool
	key    string
	hasID  bool
	id     string
}

func cellKeyOf(kind SlotKind, entry *StoredEntry) cellKey {
	var cell cellKey
	switch kind {
	case KindKeyed:
		if entry.Key != nil {
			cell.hasKey = true
			cell.key = *entry.Key
		}
	case KindList:
		if entry.ID != nil {
			cell.hasID = true
			cell.id = *entry.ID
		}
	case KindHoc:
		if entry.Key != nil {
			cell.hasKey = true
			cell.key = *entry.Key
		}
		if entry.ID != nil {
			cell.hasID = true
			cell.id = *entry.ID
		}
	}
	return cell
}

func findEntry(entries []*StoredEntry, match func(*StoredEntry) bool) *StoredEntry {
	for _, entry := range entries {
		if match(entry) {
			return entry
		}
	}
	return nil
}

func indexOfEntry(entries []*StoredEntry, target *StoredEntry) int {
	for index, entry := range entries {
		if entry == target {
			return index
		}
	}
	return -1
}

func sortEntries(entries []*StoredEntry, kind SlotKind) {
	sort.SliceStable(entries, func(i, j int) bool {
		left, right := entries[i], entries[j]
		if left.Priority != right.Priority {
			return left.Priority < right.Priority
		}
		if kind == KindList || kind == KindHoc {
			leftOrder, rightOrder := orderOrZero(left), orderOrZero(right)
			if leftOrder != rightOrder {
				return leftOrder < rightOrder
			}
		}
		return left.sequence < right.sequence
	})
}

func orderOrZero(entry *StoredEntry) int {
	if entry.Order == nil {
		return 0
	}
	return *entry.Order
}

func occupantHint(priority int, occupant *StoredEntry) string {
	hint := fmt.Sprintf("at priority %d", priority)
	if occupant.Registrant != "" {
		hint += fmt.Sprintf(" (registered by %s)", occupant.Registrant)
	}
	return hint + " — register at a different priority to shadow it (lowest renders)"
}

func sameOptionalString(left, right *string) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return *left == *right
}

func cloneStringPtr(value *string) *string {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}

func cloneIntPtr(value *int) *int {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}

func cloneLabelPtr(value *SlotLabel) *SlotLabel {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}

func cloneLocalSlots(slots map[string]FactoryLocalSlotDef) map[string]FactoryLocalSlotDef {
	if len(slots) == 0 {
		return nil
	}
	clone := make(map[string]FactoryLocalSlotDef, len(slots))
	for name, slot := range slots {
		clone[name] = slot
	}
	return clone
}

func cloneSet(set map[string]struct{}) map[string]struct{} {
	clone := make(map[string]struct{}, len(set)+1)
	for value := range set {
		clone[value] = struct{}{}
	}
	return clone
}

func validateChildren(owner string, children ChildrenDecl) error {
	seen := make(map[string]struct{}, len(children))
	for _, child := range children {
		if _, duplicate := seen[child.Name]; duplicate {
			return newErrorf(CodeInvalidDeclaration, child.Name,
				"children table of %s declares slot %q twice", owner, child.Name)
		}
		seen[child.Name] = struct{}{}
		if !child.Spec.Kind.Valid() {
			return newErrorf(CodeInvalidDeclaration, child.Name,
				"children table of %s declares slot %q with invalid kind %q (want single, list, keyed, chain, or hoc)",
				owner, child.Name, child.Spec.Kind)
		}
		if !child.Spec.Scope.Valid() {
			return newErrorf(CodeInvalidDeclaration, child.Name,
				"children table of %s declares slot %q with invalid scope %q (want root, session-maybe, or session)",
				owner, child.Name, child.Spec.Scope)
		}
	}
	return nil
}

func validateFactoryLocalSlots(owner string, slots map[string]FactoryLocalSlotDef) error {
	names := make([]string, 0, len(slots))
	for name := range slots {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if name == "" {
			return newErrorf(CodeInvalidDeclaration, owner,
				"slot factory %q declares a local slot with an empty name", owner)
		}
		if !slots[name].Scope.Valid() {
			return newErrorf(CodeInvalidDeclaration, owner,
				"slot factory %q local slot %q declares invalid scope %q", owner, name, slots[name].Scope)
		}
	}
	return nil
}
