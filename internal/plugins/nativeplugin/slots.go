package nativeplugin

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"dsh-mygo/internal/plugins/shared/slots"
	"dsh-mygo/internal/plugins/shared/slotsapi"
	"github.com/egoist/mygo/ui"
)

// slots.go maps a plugin's slot declarations onto the host's registries.
//
// The kernel owns three contribution registries today: settings sections,
// the models page footer, and shortcut commands. `settings.*` contributions
// register there directly. Sidebar and conversation slots have no kernel
// registry yet, so the runtime keeps them in ordered catalogs the shell reads
// (SidebarContributions, ConversationContributions) and registers them the same
// way once the kernel grows those seats.

// SlotContribution is one rendered slot body a host can install.
type SlotContribution struct {
	Plugin string
	Name   string
	Owner  string
	// Component is the IR component this contribution renders, when it comes
	// from a plugin declaration. Host-built content leaves it empty. One slot
	// name may seat several contributions; this field tells them apart (seat
	// identity, recursion guard and frame-key prefix).
	Component string
	// ID is the slots.register({ id }) the compiler emitted, when it did.
	ID string
	// DeclaredTitle is the slots[].title the IR declares, if any. Hosts read the
	// label through Title(), which falls back to the package's short name.
	DeclaredTitle string
	// DeclaredTitleEN, Description and DescriptionEN carry bilingual copy for
	// MyGo's host-owned `plugins.features` settings extension.
	DeclaredTitleEN string
	Description     string
	DescriptionEN   string
	// Disabled is the declaration's unavailable state. MyGo also disables
	// placeholder controls until a persisted value and a write path exist.
	// Tooltip and TooltipEN explain why the control is unavailable.
	Disabled  bool
	Tooltip   string
	TooltipEN string
	Icon      string
	Order     int
	// Kind is the declared cardinality of the slot this body was registered
	// into (single/list/keyed/chain/hoc). It comes from the official slot
	// contract, or from the document's own kind override for an extension seat.
	Kind slotsapi.SlotKind
	// Scope is the declared data scope of the slot.
	Scope slotsapi.SlotScope
	// Inline is the declared inline flag of the slot.
	Inline bool
	// Key is the keyed dispatch key (keyed slots) or the optional layer key of
	// a hoc slot; HasKey distinguishes "no key" from an empty one.
	Key    string
	HasKey bool
	// Priority is the cell shadowing rank: the lowest priority renders.
	Priority int
	// Select is a chain entry's routing selector. It runs at render time over
	// the owner props and declines with ok=false.
	Select func(owner map[string]any) (matched any, ok bool)
	// Children are the child slots this entry declared (its render
	// authorization set).
	Children []SlotChild
	// Store names the store seat the registration declared.
	Store string
	// Locale names the dictionary namespace of the entry's copy.
	Locale string
	// Sequence is the registration order within this contribution list, the
	// tie-breaker after priority (and order, for list/hoc).
	Sequence uint64
	// Render draws the slot body. props are the owner props of the render
	// site; the shell passes nil when it has none.
	Render func(c *ui.Context, props map[string]any)
	// renderAt is Render with a frame-key prefix, for contributions this
	// runtime draws itself: the same content can appear under several render
	// sites of one parent, and each needs element keys of its own. A
	// host-built contribution leaves it nil and the caller scopes it instead.
	renderAt func(c *ui.Context, props map[string]any, at string)
}

// Title is the label a host shows for this slot; it is the API the integration
// layer reads for the settings navigation. Resolution order:
//
//  1. the IR's slots[].title, when the compiler emitted one;
//  2. the package tail without the official dsh-client-ui- prefix
//     (@deepseek-ai/dsh-client-ui-settings-shell -> "settings-shell");
//  3. a short stable hash of plugin and slot, when the tail has nothing left
//     (e.g. a package named just dsh-client-ui-), so the row still has a name
//     and two plugins never collide on an empty label.
func (c SlotContribution) Title() string {
	if title := strings.TrimSpace(c.DeclaredTitle); title != "" {
		return title
	}
	return SlotTitle(c.Plugin, c.Name)
}

// slotTitlePrefix is what the official packages call themselves; the settings
// navigation shows what remains after it, not the whole npm package name.
const slotTitlePrefix = "dsh-client-ui-"

// SlotTitle derives the fallback label of one slot from its plugin package
// name. It is exported so a host that builds a registration by hand gets the
// same short label the runtime uses.
func SlotTitle(plugin, slot string) string {
	tail := plugin
	if index := strings.LastIndex(plugin, "/"); index >= 0 {
		tail = plugin[index+1:]
	}
	if strings.HasPrefix(tail, slotTitlePrefix) {
		tail = strings.TrimPrefix(tail, slotTitlePrefix)
	}
	if tail != "" && tail != slotTitlePrefix {
		return tail
	}
	sum := sha256.Sum256([]byte(plugin + "\x00" + slot))
	return hex.EncodeToString(sum[:3])
}

// supportedDomains are the official slot domains the host can seat. Names
// follow the official `<domain>.<entry>.<hole>` scheme, so a typo in the domain
// is still a load error while a real official seat is accepted. The five
// domains added after the first audit (main/rightbar/workspace/contextMenu/
// deliverables) are what ui-sidebar-right, ui-workspace, ui-context-menu,
// ui-file-actions, ui-reference, ui-open-in-app, ui-deliverables and
// ui-conversation register into.
var supportedDomains = map[string]bool{
	"root": true, "settings": true, "sidebar": true, "conversation": true,
	"tool": true, "shell": true, "plugins": true, "input": true, "message": true,
	"session": true, "model": true, "account": true, "dialog": true, "worker": true,
	"main": true, "rightbar": true, "workspace": true, "contextMenu": true,
	"deliverables": true,
}

// supportedSlot reports whether the host has a seat for one official slot name.
// A declared key of the official contract always has a seat, including the bare
// frame keys (`main`, `rightbar`, `sidebar`) whose SlotMap rows carry no dot;
// any other name keeps the `<domain>.<entry>` scheme, so a typo in the domain is
// still a load error.
func supportedSlot(name string) bool {
	name = strings.TrimSpace(name)
	if name == "root" {
		return true
	}
	if _, declared := slotDeclarationFor(name); declared {
		return true
	}
	domain, rest, ok := strings.Cut(name, ".")
	if !ok || rest == "" {
		return false
	}
	return supportedDomains[domain]
}

// slotDomain is the part of a slot name that names its host seat.
func slotDomain(name string) string {
	domain, _, _ := strings.Cut(name, ".")
	return domain
}

// slotRegistry is the runtime's slot seating model: one slot name owns an
// ordered list of contributions in registration order, not one winner. The
// official slots.register adds one entry per call, so a name may be filled by
// several bodies; folding them into one dropped the other contributions of the
// same name. The registry belongs to one plugin instance, so the owner of a
// declaration is the plugin itself.
type slotRegistry struct {
	// order is every seated slot name once, in first-registration order.
	order []string
	// byName holds each name's contributions in registration order.
	byName map[string][]SlotDecl
}

func newSlotRegistry() *slotRegistry {
	return &slotRegistry{byName: make(map[string][]SlotDecl)}
}

// slotSeatKey identifies a complete contribution entry within one plugin:
// slot, component, effective id and key. IR/apply mirror folding is separate,
// so distinct explicit entries never collapse merely because they share code.
func slotSeatKey(declaration SlotDecl) string {
	return slotSeatKeyOf(declaration.Name, declaration.Component, declaration.ID, declaration.Key)
}

// slotIRMirrors pairs real replay calls with their IR placeholders. Reserve
// exact explicit identities first, then pair legacy/stale metadata in document
// order. One placeholder is consumed once; additional real calls remain entries.
func slotIRMirrors(ir *IR, entries []SlotDecl) []int {
	mirrors := make([]int, len(entries))
	for index := range mirrors {
		mirrors[index] = -1
	}
	if ir == nil {
		return mirrors
	}
	claimed := make(map[int]bool)
	for pass := 0; pass < 2; pass++ {
		for index, entry := range entries {
			if mirrors[index] >= 0 {
				continue
			}
			for originalIndex, original := range ir.Slots {
				if claimed[originalIndex] || original.Name != entry.Name || original.Component != entry.Component {
					continue
				}
				if pass == 0 && slotSeatKey(original) != slotSeatKey(entry) {
					continue
				}
				claimed[originalIndex] = true
				mirrors[index] = originalIndex
				break
			}
		}
	}
	return mirrors
}

// replaceMirror keeps an original IR row's position when apply supplies its
// explicit identity. Subsequent registrations use the full entry key.
func (s *slotRegistry) replaceMirror(original, entry SlotDecl) bool {
	key := slotSeatKey(original)
	for index, existing := range s.byName[original.Name] {
		if slotSeatKey(existing) == key {
			s.byName[original.Name][index] = entry
			return true
		}
	}
	return false
}

// add seats one declaration and reports whether it folded into an existing
// seat. Later registrations win, at the position the seat already had: a
// duplicate registration is deduplicated, not rendered twice.
func (s *slotRegistry) add(declaration SlotDecl) bool {
	list, seated := s.byName[declaration.Name]
	if !seated {
		s.order = append(s.order, declaration.Name)
	}
	key := slotSeatKey(declaration)
	for index, existing := range list {
		if slotSeatKey(existing) == key {
			list[index] = declaration
			s.byName[declaration.Name] = list
			return true
		}
	}
	s.byName[declaration.Name] = append(list, declaration)
	return false
}

// remove takes one seat out of the registry again, which is what a live
// registration's disposer does: the name disappears with its last contribution.
// The caller holds the runtime lock.
func (s *slotRegistry) remove(declaration SlotDecl) {
	if s == nil {
		return
	}
	key := slotSeatKey(declaration)
	list := s.byName[declaration.Name]
	for index, existing := range list {
		if slotSeatKey(existing) != key {
			continue
		}
		remaining := append(append([]SlotDecl(nil), list[:index]...), list[index+1:]...)
		if len(remaining) > 0 {
			s.byName[declaration.Name] = remaining
			return
		}
		delete(s.byName, declaration.Name)
		for orderIndex, name := range s.order {
			if name == declaration.Name {
				s.order = append(s.order[:orderIndex], s.order[orderIndex+1:]...)
				break
			}
		}
		return
	}
}

// all returns every seated declaration in registration order: slot names in
// first-registration order, each name's contributions in their own order.
func (s *slotRegistry) all() []SlotDecl {
	if s == nil {
		return nil
	}
	declarations := make([]SlotDecl, 0, len(s.order))
	for _, name := range s.order {
		declarations = append(declarations, s.byName[name]...)
	}
	return declarations
}

// named returns one name's contributions in registration order.
func (s *slotRegistry) named(name string) []SlotDecl {
	if s == nil {
		return nil
	}
	return append([]SlotDecl(nil), s.byName[name]...)
}

// names returns every seated slot name once, in first-registration order.
func (s *slotRegistry) names() []string {
	if s == nil {
		return nil
	}
	return append([]string(nil), s.order...)
}

// settingsSeatNotes records the contributions a settings section name cannot
// publish: a settings page name owns one page (the kernel settings registry keys
// one per "<plugin>:<slot>"), so only the winning registration is published —
// the higher priority, the later registration breaking a tie. The note is
// informational, not a Problem.
func (s *slotRegistry) settingsSeatNotes() []string {
	var notes []string
	for _, name := range s.order {
		if !isSettingsSection(name) {
			continue
		}
		list := s.byName[name]
		if len(list) < 2 {
			continue
		}
		notes = append(notes, fmt.Sprintf("%s: %d contributions for one settings section name; the kernel settings registry holds one page per name, so only the winning registration (priority, then registration order) is published", name, len(list)))
	}
	return notes
}

// effectiveSlots returns every seated slot in registration order: the IR
// declarations with the __np.apply(ctx) registrations merged in. The returned
// slice is a copy the caller may keep.
func (r *Runtime) effectiveSlots() []SlotDecl {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.slots.all()
}

// SlotSeatNotes returns the informational notes recorded while seating slots:
// duplicate registrations folded into an earlier seat and settings section
// names that kept one page. They are not Problems (a folded duplicate is the
// normal IR + apply replay), so they never reach the plugin panel or
// Problems(); a coverage report or the plugin details can show them.
func (r *Runtime) SlotSeatNotes() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.slotNotes...)
}

// setSlotDeclarations replaces the seated registry after an apply replay.
func (r *Runtime) setSlotDeclarations(registry *slotRegistry, notes []string, seats map[string]slotSeatInfo, ledger *slotLedger) {
	r.mu.Lock()
	previous := r.ledger
	if previous != ledger {
		r.ledgerGeneration++
	}
	r.slots = registry
	r.slotNotes = append([]string(nil), notes...)
	r.seatInfo = seats
	r.ledger = ledger
	r.mu.Unlock()
	if previous != nil && previous != ledger {
		previous.dispose()
	}
}

// slotDeclarations builds the seated registry: the IR declarations followed by
// the module's __np.apply(ctx) replay, plus the dispatch options both halves
// carried. IR/apply mirrors and repeated complete identities fold into the
// earlier seat; a registration with no host seat or an unknown
// component is reported and dropped instead of being seated. A throwing replay
// is a Problem, not a half list: the IR declarations stay seated so the plugin
// still renders its declared slots.
func (r *Runtime) slotDeclarations(ir *IR, logic LogicHost) (*slotRegistry, []string, []SlotOption) {
	registry := newSlotRegistry()
	notes := make([]string, 0)
	seat := func(declaration SlotDecl) {
		if registry.add(declaration) {
			notes = append(notes, fmt.Sprintf("%s: duplicate registration of component %q folded into the earlier seat", declaration.Name, declaration.Component))
		}
	}
	options := make([]SlotOption, 0, len(ir.Slots))
	for _, declaration := range ir.Slots {
		seat(declaration)
	}
	applier, ok := logic.(SlotApplier)
	if !ok {
		return registry, append(notes, registry.settingsSeatNotes()...), options
	}
	// While the replay runs, ctx.slots.register collects into ctx.__slots, the
	// array Apply reads back. After it, the same face seats live: a deferred
	// ctx.slots.inject callback registers into the running ledger instead of a
	// collector nobody reads any more.
	r.setApplying(true)
	applied, err := applier.Apply()
	r.setApplying(false)
	if err != nil {
		// A replay that only failed on one registration still returns the rest;
		// they stay seated so one bad registration does not hide the others.
		r.report(err)
	}
	if optionApplier, ok := logic.(SlotOptionApplier); ok {
		// The full option set of the same replay: key, priority, select,
		// children, store, locale and the registration identity.
		options = append(options, optionApplier.AppliedOptions()...)
	}
	// Older engine declarations omit Key; full replay options retain it.
	for index := range applied {
		if index < len(options) && options[index].Name == applied[index].Name && options[index].Component == applied[index].Component && options[index].HasKey {
			applied[index].Key = options[index].Key
		}
	}
	mirrors := slotIRMirrors(ir, applied)
	for index, declaration := range applied {
		declaration.Name = strings.TrimSpace(declaration.Name)
		if declaration.Name == "" {
			r.report(irError(CodeMissingField, "apply.slots", "slots.register needs a name"))
			continue
		}
		if !supportedSlot(declaration.Name) {
			r.report(irError(CodeLayout, "apply.slots."+declaration.Name, "slot %q has no native host", declaration.Name))
			continue
		}
		if _, exists := ir.Components[declaration.Component]; !exists {
			r.report(irError(CodeUnknownComponent, "apply.slots."+declaration.Name, "component %q is not defined", declaration.Component))
			continue
		}
		if mirror := mirrors[index]; mirror >= 0 && registry.replaceMirror(ir.Slots[mirror], declaration) {
			notes = append(notes, fmt.Sprintf("%s: duplicate registration of component %q folded into the earlier seat", declaration.Name, declaration.Component))
		} else {
			seat(declaration)
		}
	}
	return registry, append(notes, registry.settingsSeatNotes()...), options
}

// slotOptionsBySeat matches the IR document's per-slot options and the apply
// replay's options to the merged declaration of each seat. The typed IR fields
// (ir.go SlotDecl key/priority/select/children/store/locale) are the primary
// source; the document reader fills the members that only exist as raw JSON, and
// anything it read wins over the typed value for the same member. The apply
// replay wins for a seat both halves describe: it is the later registration.
func slotOptionsBySeat(ir *IR, options []SlotOption) map[string]SlotOption {
	bySeat := make(map[string]SlotOption, len(options))
	if ir != nil {
		for _, declaration := range ir.Slots {
			option := slotOptionFromDecl(declaration)
			option.Index = -1
			bySeat[slotSeatKey(declaration)] = option
		}
		for index, declaration := range ir.Slots {
			if index >= len(options) {
				break
			}
			document := options[index]
			if strings.HasPrefix(document.Where, "apply.slots[") {
				continue
			}
			option := bySeat[slotSeatKey(declaration)]
			mergeSlotOption(&option, document)
			option.Index = index
			option.Name = declaration.Name
			option.Component = declaration.Component
			bySeat[slotSeatKey(declaration)] = option
		}
	}
	var replay []SlotDecl
	var replayIndices []int
	for index, option := range options {
		if strings.HasPrefix(option.Where, "apply.slots[") {
			replay = append(replay, SlotDecl{Name: option.Name, Component: option.Component, ID: option.ID, Key: option.Key})
			replayIndices = append(replayIndices, index)
		}
	}
	matched := slotIRMirrors(ir, replay)
	mirrors := make(map[int]int, len(matched))
	for index, mirror := range matched {
		mirrors[replayIndices[index]] = mirror
	}
	for index, option := range options {
		if option.Name == "" || option.Component == "" {
			continue
		}
		// An apply replay registration repeats the seat the IR already
		// described but carries only the members its register call passed (the
		// fixture's replay names no store, the IR row does). Merge instead of
		// replacing, so the IR's dispatch options survive the replay.
		entry := SlotDecl{Name: option.Name, Component: option.Component, ID: option.ID, Key: option.Key}
		key := slotSeatKey(entry)
		merged := bySeat[key]
		if mirror, ok := mirrors[index]; ok && mirror >= 0 {
			merged = bySeat[slotSeatKey(ir.Slots[mirror])]
		}
		mergeSlotOption(&merged, option)
		merged.Name, merged.Component = option.Name, option.Component
		bySeat[key] = merged
	}
	return bySeat
}

// mergeSlotOption overlays the member values of one option onto another, keeping
// the base value for a member the overlay leaves unset.
func mergeSlotOption(base *SlotOption, overlay SlotOption) {
	if overlay.Where != "" {
		base.Where = overlay.Where
	}
	if overlay.Line > 0 {
		base.Line = overlay.Line
	}
	if overlay.Name != "" {
		base.Name = overlay.Name
	}
	if overlay.Component != "" {
		base.Component = overlay.Component
	}
	if overlay.HasKind {
		base.Kind, base.HasKind = overlay.Kind, true
	}
	if overlay.HasKey {
		base.Key, base.HasKey = overlay.Key, true
	}
	if overlay.HasID {
		base.ID, base.HasID = overlay.ID, true
	}
	if overlay.HasOrder {
		base.Order, base.HasOrder = overlay.Order, true
	}
	if overlay.HasLabel {
		base.Label, base.HasLabel = overlay.Label, true
	}
	if overlay.HasPriority {
		base.Priority, base.HasPriority = overlay.Priority, true
	}
	if overlay.HasSelect {
		base.Select, base.HasSelect = overlay.Select, true
	}
	if len(overlay.Children) > 0 {
		base.Children = overlay.Children
	}
	if overlay.Store != "" {
		base.Store = overlay.Store
	}
	if overlay.Locale != "" {
		base.Locale = overlay.Locale
	}
	if overlay.Registrant != "" {
		base.Registrant = overlay.Registrant
	}
}

// slotOptionFromDecl reads the typed IR fields of one declaration into its
// dispatch option.
func slotOptionFromDecl(decl SlotDecl) SlotOption {
	option := SlotOption{
		Name:      decl.Name,
		Component: decl.Component,
		ID:        strings.TrimSpace(decl.ID),
		HasID:     strings.TrimSpace(decl.ID) != "",
		Order:     decl.Order,
		HasOrder:  decl.Order != 0,
		Label:     decl.Label,
		HasLabel:  decl.Label != "",
	}
	if decl.Key != "" {
		option.Key, option.HasKey = decl.Key, true
	}
	if decl.Priority != 0 {
		option.Priority, option.HasPriority = decl.Priority, true
	}
	if decl.Select != nil {
		if text, ok := messageString(decl.Select); ok {
			option.Select, option.HasSelect = text, true
		}
	}
	if decl.Store != nil {
		if text, ok := messageString(decl.Store); ok && text != "" {
			option.Store = text
		}
	}
	if decl.Locale != nil {
		if text, ok := messageString(decl.Locale); ok && text != "" {
			option.Locale = text
		}
	}
	if decl.Children != nil {
		if children, err := readSlotChildren(decl.Children); err == nil {
			option.Children = children
		}
	}
	option.Registrant = decl.Registrant
	return option
}

// messageString reads a raw JSON member that is either a bare string or a
// one-key reference object ({"expr": "e7"}, {"id": "..."}, {"namespace": "..."}).
func messageString(raw []byte) (string, bool) {
	if len(raw) == 0 {
		return "", false
	}
	var text string
	if err := json.Unmarshal(raw, &text); err == nil {
		return strings.TrimSpace(text), true
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(raw, &object); err != nil {
		return "", false
	}
	for _, key := range []string{"expr", "id", "name", "namespace", "value"} {
		if nested, ok := object[key]; ok {
			if err := json.Unmarshal(nested, &text); err == nil {
				return strings.TrimSpace(text), true
			}
		}
	}
	return "", false
}

// rebuildSlotSeats builds the runtime's slot state after a declaration merge:
// the per-seat dispatch option, the chain selector bound to this plugin's logic
// module, and the slotsapi ledger every contribution is registered into.
//
// Declarations come first: a declaration is a lifetime, and collapsing one
// retires every entry seated under it, so the extension seats of the whole
// document are declared before the first contribution is seated.
func (r *Runtime) rebuildSlotSeats(registry *slotRegistry, notes []string, options []SlotOption) {
	bySeat := slotOptionsBySeat(r.ir, options)
	seats := make(map[string]slotSeatInfo, len(bySeat))
	r.recordDeclaredSeats(bySeat)
	ledger, err := newSlotLedger()
	if err != nil {
		r.report(err)
		ledger = nil
	}
	plugin := r.ir.Plugin.Name
	extras := make(map[string]slotsapi.SlotSpec)
	for _, declaration := range registry.all() {
		option := bySeat[slotSeatKey(declaration)]
		kind, official, _ := r.seatKind(declaration, option)
		if kind == FactoryKind || official {
			continue
		}
		extras[declaration.Name] = slotsapi.SlotSpec{
			Kind:   kind,
			Scope:  r.slotScopeOf(declaration.Name),
			Inline: r.slotInlineOf(declaration.Name),
		}
	}
	if ledger != nil && len(extras) > 0 {
		if err := ledger.declareExtras(extras, bySeat); err != nil {
			r.report(err)
		}
	}
	for _, declaration := range registry.all() {
		key := slotSeatKey(declaration)
		seat, dispose, err := r.seatOne(declaration, bySeat[key], ledger, plugin)
		if err != nil {
			r.report(err)
		}
		seats[key] = seat
		if host, ok := r.logic.(*gojaHost); ok && err == nil {
			host.bindSlotRegistration(key, func() {
				if dispose != nil {
					dispose()
				}
				registry.remove(declaration)
				r.mu.Lock()
				if r.ledger == ledger && r.slots == registry {
					delete(r.seatInfo, key)
				}
				r.mu.Unlock()
			})
		}
	}
	r.setSlotDeclarations(registry, notes, seats, ledger)
	// Factory definitions are registered by the same apply replay; they seat
	// after the ledger exists.
	r.seatFactories(ledger)
	// Every declaration this load committed is now visible: arm the pending
	// ctx.slots.inject controllers, one cascade round at a time.
	r.pumpSlotInjections()
}

// seatKind resolves the dispatch kind of one declaration and whether the
// official contract declares that key. An official key keeps the contract's kind
// and a document asking for another one is a reported conflict; a name the
// contract does not carry keeps the runtime's extension-seat semantics (a list
// of every contribution) or the kind the document gave it.
func (r *Runtime) seatKind(declaration SlotDecl, option SlotOption) (slotsapi.SlotKind, bool, *Error) {
	kind, resolved := slotKindFor(declaration.Name)
	_, official := slotDeclarationFor(declaration.Name)
	var conflict *Error
	if option.HasKind {
		if resolved {
			if option.Kind != kind {
				conflict = &Error{
					Code:   CodeSlotDeclaration,
					Path:   slotOptionPath(option, declaration.Name),
					Detail: fmt.Sprintf("slot %q is declared %q by the official contract; the document asks for %q", declaration.Name, kind, option.Kind),
				}
			}
		} else {
			kind = option.Kind
		}
	}
	if !resolved && !option.HasKind {
		kind = slotsapi.KindList
	}
	return kind, official, conflict
}

// seatOne registers one declaration in the ledger and records the dispatch
// information its render site needs. It is the single seat path shared by the
// load rebuild and a live registration (a deferred ctx.slots.inject callback
// that seats after the load), so both produce identical seats. The second result
// removes the ledger registration again, which is what a live ctx.slots.register
// returns to the plugin.
func (r *Runtime) seatOne(declaration SlotDecl, option SlotOption, ledger *slotLedger, plugin string) (slotSeatInfo, func(), error) {
	kind, _, conflict := r.seatKind(declaration, option)
	if conflict != nil {
		r.report(conflict)
	}
	seat := slotSeatInfo{
		Option: option,
		Kind:   kind,
		Scope:  r.slotScopeOf(declaration.Name),
		Inline: r.slotInlineOf(declaration.Name),
	}
	if option.HasSelect {
		seat.Select = r.chainSelect(declaration, option)
	}
	if option.Store != "" {
		seat.Option.Store = r.resolveStoreName(option.Store)
	}
	if kind == FactoryKind || ledger == nil {
		return seat, nil, nil
	}
	if _, official := slotDeclarationFor(declaration.Name); !official {
		if err := ledger.declareExtras(map[string]slotsapi.SlotSpec{
			declaration.Name: {Kind: kind, Scope: seat.Scope, Inline: seat.Inline},
		}); err != nil {
			return seat, nil, err
		}
	}
	body := &slotBody{
		Decl:       declaration,
		Option:     option,
		Plugin:     plugin,
		selectFunc: adaptSelect(seat.Select),
	}
	dispose, err := ledger.seat(body)
	if err != nil {
		return seat, nil, err
	}
	seat.Kind = body.Kind
	return seat, dispose, nil
}

// recordDeclaredSeats records the declarations a document's own children tables
// make for extension seats: the data scope and the inline flag of a key no
// official contract covers. A later registration into that seat, and every
// render site that dispatches it, then follow the declaration the document
// wrote instead of defaulting to a root-scoped block seat.
func (r *Runtime) recordDeclaredSeats(bySeat map[string]SlotOption) {
	inline := make(map[string]bool)
	scopes := make(map[string]slotsapi.SlotScope)
	for _, option := range bySeat {
		for _, child := range option.Children {
			if _, official := slotDeclarationFor(child.Name); official {
				continue
			}
			if child.Inline {
				inline[child.Name] = true
			}
			if child.Scope.Valid() {
				scopes[child.Name] = child.Scope
			}
		}
	}
	r.mu.Lock()
	r.inlineSeats = inline
	r.declaredScopes = scopes
	r.mu.Unlock()
}

// slotInlineOf reports the inline flag a render site follows: the official
// contract's declaration, or the document's own declaration of an extension
// seat (recordDeclaredSeats).
func (r *Runtime) slotInlineOf(name string) bool {
	r.mu.Lock()
	declared := r.inlineSeats[name]
	r.mu.Unlock()
	return declared || slotInlineFor(name)
}

// slotScopeOf reports the data scope a render site follows: the official
// contract's declaration, or the document's own declaration of an extension
// seat.
func (r *Runtime) slotScopeOf(name string) slotsapi.SlotScope {
	r.mu.Lock()
	declared, ok := r.declaredScopes[name]
	r.mu.Unlock()
	if ok {
		return declared
	}
	return slotScopeFor(name)
}

// setApplying records whether the module's __np.apply replay is running, which
// is what ctx.slots.register consults to decide between collecting for the load
// pipeline and seating live.
func (r *Runtime) setApplying(applying bool) {
	r.mu.Lock()
	r.applying = applying
	r.mu.Unlock()
}

// applyingNow reports whether the apply replay is running.
func (r *Runtime) applyingNow() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.applying
}

// seatLive seats one contribution registered after the load rebuild, which is
// what a deferred ctx.slots.inject callback does: the declaration exists by
// then, so the entry goes straight into the ledger and the render catalogs
// instead of the apply replay's collector. The returned disposer removes the
// contribution again — the disposer the official ctx.slots.register hands back —
// and is what an inject callback returns so a declaration collapse rolls it back.
func (r *Runtime) seatLive(declaration SlotDecl, option SlotOption) (func(), error) {
	if option.HasID {
		declaration.ID = strings.TrimSpace(option.ID)
	}
	if option.HasKey {
		declaration.Key = option.Key
	}
	declaration.Name = strings.TrimSpace(declaration.Name)
	declaration.Component = strings.TrimSpace(declaration.Component)
	if declaration.Name == "" {
		return nil, &Error{Code: CodeMissingField, Path: "ctx.slots.register", Detail: "slots.register needs a name"}
	}
	if !supportedSlot(declaration.Name) {
		return nil, &Error{Code: CodeLayout, Path: "ctx.slots.register." + declaration.Name, Detail: fmt.Sprintf("slot %q has no native host", declaration.Name)}
	}
	if declaration.Component == "" {
		return nil, &Error{Code: CodeMissingField, Path: "ctx.slots.register." + declaration.Name, Detail: "slots.register needs a component"}
	}
	if _, exists := r.ir.Components[declaration.Component]; !exists {
		return nil, &Error{Code: CodeUnknownComponent, Path: "ctx.slots.register." + declaration.Name, Detail: fmt.Sprintf("component %q is not defined", declaration.Component)}
	}
	r.mu.Lock()
	registry := r.slots
	ledger := r.ledger
	plugin := r.ir.Plugin.Name
	r.mu.Unlock()
	if registry == nil {
		return nil, &Error{Code: CodeSlotOptionInvalid, Path: "ctx.slots.register." + declaration.Name, Detail: "the runtime is not started"}
	}
	if ledger == nil {
		return nil, &Error{Code: CodeSlotOptionInvalid, Path: "ctx.slots.register." + declaration.Name, Detail: "the runtime has no slot ledger"}
	}
	key := slotSeatKey(declaration)
	for _, existing := range registry.named(declaration.Name) {
		if slotSeatKey(existing) == key {
			return nil, &Error{
				Code:   CodeSlotOptionInvalid,
				Path:   slotOptionPath(option, declaration.Name),
				Detail: fmt.Sprintf("slot %q already seats component %q; a live registration replaces nothing", declaration.Name, declaration.Component),
			}
		}
	}
	seat, dispose, err := r.seatOne(declaration, option, ledger, plugin)
	if err != nil {
		return nil, err
	}
	registry.add(declaration)
	r.mu.Lock()
	if r.seatInfo == nil {
		r.seatInfo = make(map[string]slotSeatInfo)
	}
	r.seatInfo[key] = seat
	published := r.published
	r.mu.Unlock()
	var cleanups []func()
	if published {
		cleanup, publishErr := r.publishContribution(declaration)
		if publishErr != nil {
			// A half-seated contribution is worse than none: the ledger entry and
			// the seat record go away with the failure.
			if dispose != nil {
				dispose()
			}
			r.mu.Lock()
			delete(r.seatInfo, key)
			r.mu.Unlock()
			registry.remove(declaration)
			return nil, publishErr
		}
		cleanups = cleanup
	}
	var once sync.Once
	var stopWatching func()
	retired := false // guarded by r.mu, including observer installation
	epoch := ledger.declarationEpoch(declaration.Name)
	undo := func() {
		once.Do(func() {
			r.mu.Lock()
			retired = true
			stop := stopWatching
			stopWatching = nil
			r.mu.Unlock()
			// Unsubscribe before disposing: a parent collapse may synchronously
			// run this same cleanup through a declaration observer.
			if stop != nil {
				stop()
			}
			for _, cleanup := range cleanups {
				cleanup()
			}
			if dispose != nil {
				dispose()
			}
			r.mu.Lock()
			if r.ledger == ledger && r.slots == registry {
				delete(r.seatInfo, key)
			}
			r.mu.Unlock()
			registry.remove(declaration)
		})
	}
	declarationEnded := func() {
		_, live := ledger.liveSpec(declaration.Name)
		if !live || ledger.declarationEpoch(declaration.Name) != epoch {
			undo()
		}
	}
	stop := ledger.registry.SubscribeDeclaration(declaration.Name, declarationEnded)
	r.mu.Lock()
	alreadyRetired := retired
	if !alreadyRetired {
		stopWatching = stop
	}
	r.mu.Unlock()
	if alreadyRetired {
		stop()
	}
	// Cover a collapse between seating and subscribing, including re-declaration
	// by a new parent: a new epoch never revives this old registration.
	declarationEnded()
	// A live registration may declare the extension seat an armed
	// ctx.slots.inject controller was waiting for.
	r.pumpSlotInjections()
	return undo, nil
}

// publishContribution installs one seated contribution on the host when the
// runtime's contributions are published: the domain catalog every slot render
// reads, plus the kernel seat a settings page or the models footer owns. A
// runtime that has not published yet keeps the contribution for RegisterSlots.
func (r *Runtime) publishContribution(declaration SlotDecl) ([]func(), error) {
	r.mu.Lock()
	published := r.published
	r.mu.Unlock()
	if !published {
		return nil, nil
	}
	for _, contribution := range r.Slots() {
		if slotSeatKeyOf(contribution.Name, contribution.Component, contribution.ID, contribution.Key) != slotSeatKey(declaration) {
			continue
		}
		return r.publish(contribution), nil
	}
	return nil, &Error{
		Code:   CodeSlotOptionInvalid,
		Path:   "ctx.slots.register." + declaration.Name,
		Detail: fmt.Sprintf("the live registration of component %q into slot %q is not in the seat list", declaration.Component, declaration.Name),
	}
}

// chainSelect binds one chain entry's select function id to this plugin's logic
// module. The selector runs over the owner props; a null result declines, a
// crash is reported and declines, exactly as the official renderer contains a
// throwing selector.
func (r *Runtime) chainSelect(declaration SlotDecl, option SlotOption) func(owner map[string]any) (any, bool) {
	function := option.Select
	if function == "" {
		return nil
	}
	component := declaration.Component
	return func(owner map[string]any) (any, bool) {
		logic := r.logic
		if logic == nil {
			return nil, false
		}
		// The official ChainSelect receives the render-site props bag
		// (ui-slots/src/index.ts:819-824, ir.go Select), and the compiled module
		// declares exactly that ("owner is the render-site props bag"). Call's
		// Selector mode passes the bag and keeps the result on the engine's own
		// VM; an elected object becomes a logicValue so the entry's component
		// reads the same instance through matched.
		value, err := logic.Call(function, Call{Component: component, Props: owner, Selector: true})
		if err != nil {
			r.report(err)
			return nil, false
		}
		return selectorValue(logic, value)
	}
}

// adaptSelect converts a contribution's typed selector into the slotsapi form.
func adaptSelect(selector func(owner map[string]any) (any, bool)) slotsapi.SelectFunc {
	if selector == nil {
		return nil
	}
	return func(owner any) (any, bool) {
		props, _ := owner.(map[string]any)
		return selector(props)
	}
}

// rootComponent is the component View renders for the plugin's own page: the
// declared root's component, else the first seated slot's component (which may
// come from __np.apply).
func (r *Runtime) rootComponent() string {
	if r.ir.Plugin.Root != "" {
		for id, component := range r.ir.Components {
			if component.Render == r.ir.Plugin.Root {
				return id
			}
		}
		return ""
	}
	for _, declaration := range r.effectiveSlots() {
		if _, ok := r.ir.Components[declaration.Component]; ok {
			return declaration.Component
		}
	}
	return ""
}

// Slots returns every seated contribution, in registration order. One slot
// name may seat several bodies; each entry carries its own component, ID,
// declared title, icon and order, the kind-shaped dispatch fields (key, ID,
// priority, select, locale, store) and its Render draws only that body.
func (r *Runtime) Slots() []SlotContribution {
	declarations := r.effectiveSlots()
	seats := r.slotSeatInfos()
	contributions := make([]SlotContribution, 0, len(declarations))
	for index, declaration := range declarations {
		declaration := declaration
		seat := seats[slotSeatKey(declaration)]
		kind := seat.Kind
		if !kind.Valid() {
			if declared, ok := slotKindFor(declaration.Name); ok {
				kind = declared
			} else {
				kind = slotsapi.KindList
			}
		}
		scope := seat.Scope
		if !scope.Valid() {
			scope = r.slotScopeOf(declaration.Name)
		}
		contribution := SlotContribution{
			Plugin:          r.ir.Plugin.Name,
			Name:            declaration.Name,
			Owner:           r.ir.Plugin.Name,
			Component:       declaration.Component,
			ID:              declaration.ID,
			DeclaredTitle:   declaration.Title,
			DeclaredTitleEN: declaration.TitleEN,
			Description:     declaration.Description,
			DescriptionEN:   declaration.DescriptionEN,
			Disabled:        declaration.Disabled,
			Tooltip:         declaration.Tooltip,
			TooltipEN:       declaration.TooltipEN,
			Icon:            declaration.Icon,
			Order:           declaration.Order,
			Kind:            kind,
			Scope:           scope,
			Inline:          seat.Inline || r.slotInlineOf(declaration.Name),
			Key:             seat.Option.Key,
			HasKey:          seat.Option.HasKey,
			Priority:        seat.Option.Priority,
			Select:          seat.Select,
			Children:        seat.Option.Children,
			Store:           seat.Option.Store,
			Locale:          seat.Option.Locale,
			Sequence:        uint64(index),
			Render: func(c *ui.Context, props map[string]any) {
				r.renderComponentAt(c, declaration.Component, props, slotEntryRenderAt(declaration, ""))
			},
			renderAt: func(c *ui.Context, props map[string]any, at string) {
				r.renderComponentAt(c, declaration.Component, props, slotEntryRenderAt(declaration, at))
			},
		}
		if contribution.ID == "" {
			contribution.ID = declaration.Component
		}
		contributions = append(contributions, contribution)
	}
	return contributions
}

// slotSeatInfo is what the runtime records per seated declaration: the dispatch
// option it was registered with and the chain selector bound to its own logic
// module.
type slotSeatInfo struct {
	Option SlotOption
	Kind   slotsapi.SlotKind
	Scope  slotsapi.SlotScope
	Inline bool
	Select func(owner map[string]any) (matched any, ok bool)
}

// slotSeatKey is the per-contribution identity used to look a seat's dispatch
// option back up.
func slotSeatKeyOf(name, component, id, key string) string {
	if id == "" {
		id = component
	}
	// Length-prefix arbitrary id/key strings; their contents may contain NUL.
	return fmt.Sprintf("%s\x00%s\x00%d:%s%d:%s", name, component, len(id), id, len(key), key)
}

// slotEntryRenderAt gives explicit occurrences of one component independent
// native UI/state identities, stable across sibling insertion and disposal.
func slotEntryRenderAt(entry SlotDecl, at string) string {
	if entry.ID == "" && entry.Key == "" {
		return at
	}
	digest := sha256.Sum256([]byte(slotSeatKey(entry)))
	if at != "" {
		at += "/"
	}
	return at + "entry:" + hex.EncodeToString(digest[:])
}

// slotSeatInfos snapshots the per-seat dispatch information.
func (r *Runtime) slotSeatInfos() map[string]slotSeatInfo {
	r.mu.Lock()
	defer r.mu.Unlock()
	seats := make(map[string]slotSeatInfo, len(r.seatInfo))
	for key, seat := range r.seatInfo {
		seats[key] = seat
	}
	return seats
}

// SlotNames lists every seated slot name once, in registration order, for
// ctx.slots and the plugin panel. Several contributions of one name seat one
// name; the contributions themselves are what Slots returns.
func (r *Runtime) SlotNames() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.slots.names()
}

// settingsSectionSeats returns, per settings section name, the index of the
// contribution that is the page. The kernel registry keys one page by
// "<plugin>:<slot>" and lets the higher Priority win, the later registration
// breaking a tie (internal/kernel/slots/registry.go:55-78), so the catalog seat
// follows the same winner: two different components under one settings name
// cannot both be a page of a registry that holds one.
func settingsSectionSeats(contributions []SlotContribution) map[string]int {
	seats := make(map[string]int)
	for index, contribution := range contributions {
		if !isSettingsSection(contribution.Name) {
			continue
		}
		current, exists := seats[contribution.Name]
		if !exists || settingsWinnerWins(contribution, contributions[current]) {
			seats[contribution.Name] = index
		}
	}
	return seats
}

// settingsWinnerWins reports whether one settings contribution shadows another
// under the kernel registry's rule: higher priority wins, and an equal priority
// lets the later registration take the page.
func settingsWinnerWins(challenger, current SlotContribution) bool {
	if challenger.Priority != current.Priority {
		return challenger.Priority > current.Priority
	}
	return challenger.Sequence >= current.Sequence
}

// RegisterSlots installs every seated contribution on the host and returns the
// cleanup that removes them again. A plugin that fails to register one slot
// keeps the others: a missing seat is reported, not fatal.
//
// A contribution lands in its domain catalog, which is what slot rendering
// reads. A settings page additionally lands in the kernel settings registry,
// which holds one page per "<plugin>:<slot>" id, so the page that wins there is
// the only page published: a second component under the same settings name
// would render a page the navigation cannot reach, which is exactly what the
// kernel rule forbids. SlotSeatNotes records the page the rule dropped.
func (r *Runtime) RegisterSlots() func() {
	contributions := r.Slots()
	seats := settingsSectionSeats(contributions)
	cleanups := make([]func(), 0, len(contributions)*2+1)
	// Factory definitions are host-addressed by name (renderFactorySlot), so
	// installing a plugin's slots also publishes its factories.
	cleanups = append(cleanups, r.RegisterFactories())
	for index, contribution := range contributions {
		if _, isSettings := seats[contribution.Name]; isSettings && seats[contribution.Name] != index {
			continue
		}
		published := r.publish(contribution)
		cleanups = append(cleanups, published...)
		if host, ok := r.logic.(*gojaHost); ok {
			key := slotSeatKeyOf(contribution.Name, contribution.Component, contribution.ID, contribution.Key)
			host.bindSlotRegistration(key, func() {
				for index := len(published) - 1; index >= 0; index-- {
					published[index]()
				}
			})
		}
	}
	r.mu.Lock()
	r.published = true
	r.publishCleanups = cleanups
	r.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			r.mu.Lock()
			published := r.publishCleanups
			r.publishCleanups = nil
			r.published = false
			r.mu.Unlock()
			for _, cleanup := range published {
				cleanup()
			}
		})
	}
}

// publish installs one contribution on the host: its domain catalog seat and
// the kernel seat its slot domain owns (a settings page, the models footer).
// It returns the cleanup of both.
func (r *Runtime) publish(contribution SlotContribution) []func() {
	cleanups := make([]func(), 0, 2)
	if cleanup := registerCatalog(domainCatalog(slotDomain(contribution.Name)), contribution); cleanup != nil {
		cleanups = append(cleanups, cleanup)
	}
	if kernel := registerKernelSeat(contribution); kernel != nil {
		cleanups = append(cleanups, kernel)
	}
	return cleanups
}

// registerKernelSeat routes one contribution to a kernel registry, when the
// kernel owns such a seat: settings sections and the models footer.
func registerKernelSeat(contribution SlotContribution) func() {
	switch {
	case contribution.Name == "settings.models.footer":
		return slots.RegisterModelsFooter(slots.ModelsFooterContribution{
			ID:       contributionID(contribution),
			Owner:    contribution.Owner,
			Order:    contribution.Order,
			Priority: contribution.Priority,
			Render: func(c *ui.Context, host slots.ModelsFooterHost) {
				contribution.Render(c, nil)
			},
		})
	case slotDomain(contribution.Name) == "settings":
		return slots.RegisterSettingsSection(slots.SettingsSection{
			ID:    contributionID(contribution),
			Owner: contribution.Owner,
			Title: contribution.Title(),
			Icon:  contribution.Icon,
			Order: contribution.Order,
			Render: func(c *ui.Context, host slots.SettingsSectionHost) {
				contribution.Render(c, nil)
			},
		})
	}
	return nil
}

// domainCatalog returns the catalog for one slot domain, creating it on first
// use. The domains the shell reads by name share those catalogs, so a seat is
// visible both through Contributions(domain) and through SidebarContributions
// and its siblings.
func domainCatalog(domain string) *catalog {
	switch domain {
	case "sidebar":
		return &sidebarCatalog
	case "conversation":
		return &conversationCatalog
	case "tool":
		return &toolCatalog
	case "root":
		return &rootCatalog
	}
	catalogsMu.Lock()
	defer catalogsMu.Unlock()
	target, ok := domainCatalogs[domain]
	if !ok {
		target = new(catalog)
		domainCatalogs[domain] = target
	}
	return target
}

// Contributions returns the ordered contributions of one slot domain, e.g.
// "shell" or "plugins".
func Contributions(domain string) []SlotContribution {
	return catalogSnapshot(domainCatalog(domain))
}

var (
	catalogsMu     sync.Mutex
	domainCatalogs = make(map[string]*catalog)
)

// contributionID is the kernel registration ID of a contribution: the plugin
// package and the slot name. Settings sections and the models footer address
// the host by it, so it stays `<plugin>:<slot>` even when one name seats several
// contributions (the second declaration of one name would replace the first in
// those single-page registries).
func contributionID(contribution SlotContribution) string {
	return contribution.Plugin + ":" + contribution.Name
}

// contributionSeatID uses the same complete entry identity in the public
// catalog, including keyed presence. Native render guards consume an opaque key.
func contributionSeatID(contribution SlotContribution) string {
	entry := slotSeatKeyOf(contribution.Name, contribution.Component, contribution.ID, contribution.Key)
	digest := sha256.Sum256([]byte(fmt.Sprintf("%d:%s%t%s", len(contribution.Plugin), contribution.Plugin, contribution.HasKey, entry)))
	return hex.EncodeToString(digest[:])
}

// contributionSeatKey identifies one contribution for the recursion guard: two
// contributions of one slot name must not look like a cycle to each other.
func contributionSeatKey(contribution SlotContribution) string {
	return contributionSeatID(contribution)
}

// catalogEntry is one catalog registration: the contribution and its
// registration sequence, so equal-Order entries keep registration order.
type catalogEntry struct {
	contribution SlotContribution
	sequence     uint64
}

// catalog is an ordered, replaceable set of contributions the shell reads.
type catalog struct {
	mu      sync.Mutex
	next    uint64
	entries []catalogEntry
}

func registerCatalog(target *catalog, contribution SlotContribution) func() {
	seat := contributionSeatID(contribution)
	target.mu.Lock()
	for index := range target.entries {
		if contributionSeatID(target.entries[index].contribution) != seat {
			continue
		}
		target.entries[index].contribution = contribution
		target.mu.Unlock()
		return catalogCleanup(target, seat)
	}
	target.next++
	target.entries = append(target.entries, catalogEntry{contribution: contribution, sequence: target.next})
	target.mu.Unlock()
	return catalogCleanup(target, seat)
}

// catalogCleanup removes one catalog seat. It runs once and only removes the
// seat it registered.
func catalogCleanup(target *catalog, seat string) func() {
	var once sync.Once
	return func() {
		once.Do(func() {
			target.mu.Lock()
			for index := range target.entries {
				if contributionSeatID(target.entries[index].contribution) == seat {
					target.entries = append(target.entries[:index], target.entries[index+1:]...)
					break
				}
			}
			target.mu.Unlock()
		})
	}
}

func catalogSnapshot(target *catalog) []SlotContribution {
	target.mu.Lock()
	entries := append([]catalogEntry(nil), target.entries...)
	target.mu.Unlock()
	sortCatalog(entries)
	contributions := make([]SlotContribution, len(entries))
	for index, entry := range entries {
		contributions[index] = entry.contribution
	}
	return contributions
}

func sortCatalog(entries []catalogEntry) {
	for i := 1; i < len(entries); i++ {
		for j := i; j > 0 && lessCatalogEntry(entries[j], entries[j-1]); j-- {
			entries[j], entries[j-1] = entries[j-1], entries[j]
		}
	}
}

func lessCatalogEntry(left, right catalogEntry) bool {
	if left.contribution.Priority != right.contribution.Priority {
		return left.contribution.Priority < right.contribution.Priority
	}
	if left.contribution.Order != right.contribution.Order {
		return left.contribution.Order < right.contribution.Order
	}
	return left.sequence < right.sequence
}

var (
	sidebarCatalog      catalog
	conversationCatalog catalog
	toolCatalog         catalog
	rootCatalog         catalog
)

// SidebarContributions returns the ordered sidebar slot bodies.
func SidebarContributions() []SlotContribution { return catalogSnapshot(&sidebarCatalog) }

// ConversationContributions returns the ordered conversation slot bodies.
func ConversationContributions() []SlotContribution { return catalogSnapshot(&conversationCatalog) }

// ToolContributions returns the ordered tool-card slot bodies.
func ToolContributions() []SlotContribution { return catalogSnapshot(&toolCatalog) }

// RootContributions returns the ordered root slot bodies.
func RootContributions() []SlotContribution { return catalogSnapshot(&rootCatalog) }

// slotSeats resolves every contribution one slot name seats, before kind
// dispatch. Resolution order:
//
//  1. Options.SlotContent, the host's own registry. It is a single-content hook,
//     so when it returns content that content is the whole seat;
//  2. the contributions seated on this host (RegisterSlots publishes them to
//     the domain catalogs, and settings pages to the kernel registry), all of
//     them, in host order;
//  3. this instance's own declarations, for a host that renders a plugin
//     without seating its slots first.
//
// The kind dispatch (slot_dispatch.go) then decides which of them render for a
// given render site; no content at all is reported by the caller, never
// silently dropped.
func (r *Runtime) slotSeats(name string) []SlotContribution {
	if r.options.SlotContent != nil {
		if contribution, ok := r.options.SlotContent(name); ok && contribution.Render != nil {
			if contribution.Name == "" {
				contribution.Name = name
			}
			if contribution.Plugin == "" {
				contribution.Plugin = "host"
			}
			if contribution.Kind == "" {
				contribution.Kind = slotsapi.KindList
			}
			return []SlotContribution{contribution}
		}
	}
	if contributions := registeredSlotContents(name); len(contributions) > 0 {
		return settingsSeatPage(name, contributions)
	}
	if section, ok := settingsSlotContent(name); ok {
		return []SlotContribution{section}
	}
	if contributions := ownSlotContributions(r.Slots(), name); len(contributions) > 0 {
		return settingsSeatPage(name, contributions)
	}
	return nil
}

// settingsSeatPage reduces one settings name's contributions to the pages the
// kernel settings registry can hold. That registry keys one page per
// "<plugin>:<slot>" and lets the higher Priority win, the later registration
// breaking a tie (internal/kernel/slots/registry.go:55-78); every other
// contribution of the same owner and name would render a page the navigation has
// no row for. Other slot names keep every contribution.
func settingsSeatPage(name string, contributions []SlotContribution) []SlotContribution {
	if !isSettingsSection(name) || len(contributions) < 2 {
		return contributions
	}
	winners := make(map[string]int, len(contributions))
	for index, contribution := range contributions {
		current, exists := winners[contribution.Plugin]
		if !exists || settingsWinnerWins(contribution, contributions[current]) {
			winners[contribution.Plugin] = index
		}
	}
	kept := make([]SlotContribution, 0, len(winners))
	for index, contribution := range contributions {
		if winners[contribution.Plugin] == index {
			kept = append(kept, contribution)
		}
	}
	return kept
}

// registeredSlotContents looks one name up in the catalogs RegisterSlots filled:
// the domain catalogs the shell reads (sidebar, conversation, tool, root and
// the other official domains). Different owners' contributions of one name are
// all kept.
func registeredSlotContents(name string) []SlotContribution {
	var matches []SlotContribution
	for _, contribution := range domainContributions(slotDomain(name)) {
		if contribution.Name == name {
			matches = append(matches, contribution)
		}
	}
	return matches
}

// ownSlotContributions filters one runtime's contributions down to one name.
func ownSlotContributions(contributions []SlotContribution, name string) []SlotContribution {
	var matches []SlotContribution
	for _, contribution := range contributions {
		if contribution.Name == name {
			matches = append(matches, contribution)
		}
	}
	return matches
}

// isSettingsSection reports whether a slot name is a settings page the kernel
// registry seats one per name. Rendering follows the declared kind (an official
// settings.section is a list), so this predicate now only decides the kernel
// mount, not the slot dispatch.
func isSettingsSection(name string) bool {
	return slotDomain(name) == "settings" && name != "settings.models.footer"
}

// seatDeclarations returns the declarations one name renders. Kind dispatch
// decides which contributions of a name render, so this is the whole list; the
// function is the identity seam a host-side seat override can replace.
func seatDeclarations(declarations []SlotDecl) []SlotDecl {
	return declarations
}

// domainContributions returns the catalog one slot domain publishes its bodies
// in. The shell's named catalogs are separate values from domainCatalogs, so a
// name resolves through the same catalog RegisterSlots wrote it to.
func domainContributions(domain string) []SlotContribution {
	switch domain {
	case "sidebar":
		return SidebarContributions()
	case "conversation":
		return ConversationContributions()
	case "tool":
		return ToolContributions()
	case "root":
		return RootContributions()
	}
	return Contributions(domain)
}

// settingsSlotContent looks one settings page up in the kernel registry, where
// RegisterSlots seats `settings.*` contributions. The registry keys a page by
// "<plugin>:<slot name>", so the slot name is the ID's suffix.
func settingsSlotContent(name string) (SlotContribution, bool) {
	for _, section := range slots.SettingsSections() {
		if section.Render == nil || !strings.HasSuffix(section.ID, ":"+name) {
			continue
		}
		page := section
		return SlotContribution{
			Plugin: page.Owner,
			Name:   name,
			Render: func(c *ui.Context, props map[string]any) { page.Render(c, noSettingsHost{}) },
			// A settings page draws host controls, not IR nodes of a runtime
			// frame, so it takes no frame prefix; rendering it in place keeps
			// the surrounding layout.
			renderAt: func(c *ui.Context, props map[string]any, at string) { page.Render(c, noSettingsHost{}) },
		}, true
	}
	return SlotContribution{}, false
}

// noSettingsHost is the minimal SettingsSectionHost a slot node's settings
// content renders with: the slot node supplies no host-owned page, so a builtin
// section that asks through it draws nothing.
type noSettingsHost struct{}

func (noSettingsHost) HostSettingsReady(*ui.Context) bool { return false }

func (noSettingsHost) HostRenderBuiltinSection(*ui.Context, string) bool { return false }

// maxSlotNesting bounds how deep slot content may nest before the runtime
// treats it as a cycle, including cycles that travel through another plugin.
const maxSlotNesting = 16

// slotRender tracks which slot content is being rendered, per UI context: a
// slot cannot fill itself, and nesting deeper than maxSlotNesting is a cycle.
// Keying by the context keeps two windows (or two testers) from seeing each
// other's in-flight slots.
var (
	slotRenderMu sync.Mutex
	slotRender   = make(map[*ui.Context]map[string]bool)
)

// enterSlotContent records that the content of one slot is being rendered and
// returns a diagnostic instead when it already is (a self-reference or a cycle
// between plugins) or when nesting is too deep. The guard sees the same UI
// context across plugins, because slot content is built with the context that
// asked for it. key identifies the contribution; name is what the diagnostic
// quotes back.
func enterSlotContent(c *ui.Context, key, name string) string {
	slotRenderMu.Lock()
	defer slotRenderMu.Unlock()
	active := slotRender[c]
	if active == nil {
		active = make(map[string]bool)
		slotRender[c] = active
	}
	if active[key] {
		return fmt.Sprintf("slot %q is already rendering its own content; skipped to avoid recursion", name)
	}
	if len(active) >= maxSlotNesting {
		return fmt.Sprintf("slot content nested deeper than %d levels; skipped to avoid recursion", maxSlotNesting)
	}
	active[key] = true
	return ""
}

// leaveSlotContent clears the slot entered by enterSlotContent.
func leaveSlotContent(c *ui.Context, key string) {
	slotRenderMu.Lock()
	if active, ok := slotRender[c]; ok {
		delete(active, key)
		if len(active) == 0 {
			delete(slotRender, c)
		}
	}
	slotRenderMu.Unlock()
}
