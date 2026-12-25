package nativeplugin

import (
	"fmt"
	"strings"
	"sync"

	"dsh-mygo/internal/plugins/shared/slotsapi"
)

// slot_ledger.go is the wiring between the plugin's declarations and
// internal/slotsapi: the runtime's slot registration and query face.
//
// Before this file, slotsapi was a complete Go mirror of the official SlotCore
// with zero production references: the runtime seated contributions in an
// ordered map (slots.go) and had no keyed/chain/hoc/priority semantics. The
// ledger makes slotsapi the real ledger of a plugin instance:
//
//   - the framework registers one shell entry into the a-priori 'root' slot and
//     declares the official SlotMap as its children (slot_contract.go), so every
//     official key has the declared cardinality a registration is validated
//     against — the Go counterpart of upstream's declaration merging;
//   - every IR / apply contribution is registered through registry.Register with
//     its kind-shaped options (key, id, order, priority, select, children,
//     store, locale), so a keyed entry without a key or a chain entry without a
//     select fails with a slotsapi error instead of rendering by accident;
//   - rendering queries the same ledger (entries/spec), so "what is registered"
//     and "what renders" cannot drift.
//
// Cross-plugin composition (several plugin instances filling one seat) still
// runs through the host catalogs in slots.go; the ledger is per plugin instance
// because a Runtime owns one plugin's logic module, exactly as one Cordis fiber
// owns one plugin upstream.

// hostShellRegistrant is the diagnostics label of the framework's own shell
// entry, which registers into 'root' only to declare the official slot contract.
const hostShellRegistrant = "(native host)"

// slotBody is the Component value the ledger stores for one contribution. The
// registry never interprets a Component; the renderer reads the declaration and
// the dispatch option back out of it.
type slotBody struct {
	Decl   SlotDecl
	Option SlotOption
	Plugin string
	Kind   slotsapi.SlotKind
	Seated bool
	// selectFunc is the chain routing selector: the compiled select function id
	// resolved against this plugin's logic module.
	selectFunc slotsapi.SelectFunc
}

// seatName is the contribution's identity in diagnostics.
func (b *slotBody) seatName() string {
	if b == nil {
		return ""
	}
	return b.Plugin + ":" + b.Decl.Name + ":" + b.Decl.Component
}

// factoryBody is the Component value stored for one Component Factory
// definition.
type factoryBody struct {
	Name   string
	Plugin string
	// Component is the definition component id the reply renders.
	Component string
	// Scope is the data scope every occurrence inherits.
	Scope slotsapi.SlotScope
	// LocalSlots are the caller-selectable local Component positions.
	LocalSlots []string
	// DefaultLocals are the definition's default Components per local position,
	// used when the caller fills none of them.
	DefaultLocals map[string]string
	// Locale is the factory's dictionary namespace.
	Locale string
	// Store is a shared handle name; NewStore is the exclusive per-occurrence factory.
	Store            string
	NewStore         func() (*storeSeat, error)
	storeOccurrences map[uint64]*factoryStoreOccurrence
	// Seated reports whether the definition reached the slotsapi ledger.
	Seated bool
}

// slotLedger is one plugin instance's slotsapi ledger.
type slotLedger struct {
	mu       sync.Mutex
	registry *slotsapi.Registry
	// shell disposes the framework entry that declares the official contract.
	shell func()
	// extraShells are the companion declaration entries, one per batch of
	// extension seats. A declaration is a lifetime: re-registering the shell
	// would collapse every child slot and retire the entries seated under them,
	// so a later extension seat opens a companion entry instead (see
	// declareExtras). The a-priori 'root' slot holds the shell at priority 0 and
	// the companions at priority 1, 2, ... — root renders its priority winner,
	// which stays the shell.
	extraShells []func()
	// declared holds the spec each key is currently declared with.
	declared map[string]slotsapi.SlotSpec
	// extras are the non-official declarations this plugin added on top of the
	// contract (extension seats and kind overrides).
	extras map[string]slotsapi.SlotSpec
	// entryChildren names positions owned by real entries, never host fallback
	// declarations. Retaining a name after collapse does not retain its live spec.
	entryChildren map[string]struct{}
	// seats holds every registration disposer in registration order.
	seats []func()
	// bodies holds the seated bodies in registration order.
	bodies []*slotBody
	// factoryBodies holds the seated Component Factory definitions.
	factoryBodies []*factoryBody
}

// newSlotLedger builds the ledger and declares the official slot contract.
func newSlotLedger() (*slotLedger, error) {
	ledger := &slotLedger{
		registry:      slotsapi.NewRegistry(),
		declared:      make(map[string]slotsapi.SlotSpec),
		extras:        make(map[string]slotsapi.SlotSpec),
		entryChildren: make(map[string]struct{}),
	}
	if err := ledger.declareShellLocked(); err != nil {
		return nil, err
	}
	return ledger, nil
}

// declareShellLocked registers the framework shell entry into 'root' with the
// official contract as its children declaration. Extension seats land on
// companion entries (declareExtras), never here: this declaration is the
// contract's own lifetime.
func (l *slotLedger) declareShellLocked() error {
	children := slotContractChildren()
	shell, err := l.registry.Register(slotsapi.RegisterOptions{
		Name:       "root",
		Children:   children,
		Registrant: hostShellRegistrant,
		Module:     "nativeplugin",
	}, &hostShellBody{})
	if err != nil {
		return err
	}
	l.shell = shell
	l.declared = make(map[string]slotsapi.SlotSpec, len(children)+len(l.extras))
	for _, child := range children {
		l.declared[child.Name] = child.Spec
	}
	for name, spec := range l.extras {
		l.declared[name] = spec
	}
	return nil
}

// declareExtras declares extension seats the official contract does not carry
// (a document's own seats and kind overrides). Declaring is not free: it opens
// a new declaration lifetime for the keys it names, so the whole batch goes on
// one companion entry and every already-seated entry keeps its declaration.
// Names already declared are skipped. Entry-owned children are reserved from
// host fallback declarations; Register must still declare them through their
// real parent, including normal foreign/duplicate-owner validation.
func (l *slotLedger) declareExtras(specs map[string]slotsapi.SlotSpec, owners ...map[string]SlotOption) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, entries := range owners {
		for _, entry := range entries {
			for _, child := range entry.Children {
				l.entryChildren[child.Name] = struct{}{}
			}
		}
	}
	children := make(slotsapi.ChildrenDecl, 0, len(specs))
	for _, name := range sortedStrings(keysOf(specs)) {
		if _, owned := l.entryChildren[name]; owned {
			continue
		}
		spec := specs[name]
		// The live registry decides whether the key is declared: this ledger's
		// own record survives a collapse (which drops the declaration and every
		// entry under it), and a re-declaration after a collapse must reopen the
		// key rather than trust that record.
		if current, ok := l.registry.Spec(name); ok {
			if current.Kind != spec.Kind {
				return &Error{
					Code:   CodeSlotDeclaration,
					Path:   "slots." + name,
					Detail: fmt.Sprintf("slot %q is declared %q; a document that re-declares it as %q conflicts with the official contract", name, current.Kind, spec.Kind),
				}
			}
			l.declared[name] = current
			continue
		}
		l.extras[name] = spec
		l.declared[name] = spec
		children = append(children, slotsapi.ChildDecl{Name: name, Spec: spec})
	}
	if len(children) == 0 {
		return nil
	}
	priority := len(l.extraShells) + 1
	dispose, err := l.registry.Register(slotsapi.RegisterOptions{
		Name:       "root",
		Priority:   &priority,
		Children:   children,
		Registrant: hostShellRegistrant,
		Module:     "nativeplugin",
	}, &hostShellBody{})
	if err != nil {
		return err
	}
	l.extraShells = append(l.extraShells, dispose)
	return nil
}

// hostShellBody is the placeholder Component of the framework shell entry.
type hostShellBody struct{}

// specOf reports the declared spec of one slot key. A key whose declaration
// collapsed is no longer declared: the live registry is the authority, and the
// contract record only answers before the registry knows the key.
func (l *slotLedger) specOf(name string) (slotsapi.SlotSpec, bool) {
	if l == nil {
		return slotsapi.SlotSpec{}, false
	}
	if spec, ok := l.registry.Spec(name); ok {
		return spec, true
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	spec, ok := l.declared[name]
	return spec, ok
}

// liveSpec reports the spec one key is currently declared with, or false while
// no live declaration covers it. specOf answers from the ledger's own contract
// record; liveSpec asks the slotsapi registry, which is the authority a
// declaration observer waits on (ctx.slots.inject): it is false after a
// declaration collapsed and true again once a later declaration replaced it.
func (l *slotLedger) liveSpec(name string) (slotsapi.SlotSpec, bool) {
	if l == nil {
		return slotsapi.SlotSpec{}, false
	}
	return l.registry.Spec(name)
}

// declarationEpoch reports one key's declaration lifetime: it advances on
// declaration and collapse and stays put through ordinary entry churn
// (slotsapi.Registry.DeclarationEpoch). ctx.slots.inject compares epochs, so a
// re-declaration re-runs its callback and a collapse tears it down.
func (l *slotLedger) declarationEpoch(name string) int {
	if l == nil {
		return 0
	}
	return l.registry.DeclarationEpoch(name)
}

// seat registers one contribution. The dispatch option decides the kind-shaped
// members; a missing required member (keyed key, chain select) is returned as a
// structured error naming the plugin.ir.json line, and nothing is seated. The
// returned function removes this registration again, which is the disposer
// ctx.slots.register hands back.
func (l *slotLedger) seat(body *slotBody) (func(), error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	spec, declared := l.registry.Spec(body.Decl.Name)
	if !declared {
		spec, declared = l.declared[body.Decl.Name]
	}
	if !declared {
		return nil, &Error{
			Code:   CodeSlotDeclaration,
			Path:   slotOptionPath(body.Option, body.Decl.Name),
			Detail: fmt.Sprintf("slot %q has no seat on this host (declare it in the slot contract or use a supported domain)", body.Decl.Name),
		}
	}
	body.Kind = spec.Kind
	options, err := seatOptions(body, spec)
	if err != nil {
		return nil, err
	}
	dispose, err := l.registry.Register(*options, body)
	if err != nil {
		return nil, slotLedgerError(body, err)
	}
	body.Seated = true
	for _, child := range body.Option.Children {
		l.entryChildren[child.Name] = struct{}{}
	}
	l.seats = append(l.seats, dispose)
	l.bodies = append(l.bodies, body)
	return dispose, nil
}

// seatOptions converts one declaration plus its dispatch option into the
// slotsapi registration options of its declared kind.
func seatOptions(body *slotBody, spec slotsapi.SlotSpec) (*slotsapi.RegisterOptions, error) {
	option := body.Option
	declaration := body.Decl
	options := &slotsapi.RegisterOptions{
		Name:       declaration.Name,
		Locale:     option.Locale,
		Registrant: body.Plugin,
	}
	if option.Registrant != "" {
		options.Registrant = body.Plugin + " (" + option.Registrant + ")"
	}
	if option.HasKey {
		key := option.Key
		options.Key = &key
	}
	if option.HasOrder {
		order := option.Order
		options.Order = &order
	}
	if option.HasPriority {
		priority := option.Priority
		options.Priority = &priority
	}
	if option.HasLabel {
		label := slotsapi.StaticLabel(option.Label)
		options.Label = &label
	}
	if len(option.Children) > 0 {
		children := make(slotsapi.ChildrenDecl, 0, len(option.Children))
		for _, child := range option.Children {
			// The declaring document may declare an inline seat of its own; an
			// official key keeps the contract's flag (a document cannot demote
			// the official declaration).
			inline := child.Inline || slotInlineFor(child.Name)
			children = append(children, slotsapi.ChildDecl{
				Name: child.Name,
				Spec: slotsapi.SlotSpec{Kind: child.Kind, Scope: child.Scope, Inline: inline},
			})
		}
		options.Children = children
	}
	// The cell id: list and hoc cells are addressed by id, so a declaration
	// that leaves it out keeps the contribution's own identity (its component),
	// which seats exactly one cell per contribution.
	switch spec.Kind {
	case slotsapi.KindList, slotsapi.KindHoc:
		id := strings.TrimSpace(option.ID)
		if id == "" {
			id = strings.TrimSpace(declaration.ID)
		}
		if id == "" {
			id = declaration.Component
		}
		if id == "" {
			return nil, &Error{
				Code:   CodeSlotOptionInvalid,
				Path:   slotOptionPath(option, declaration.Name),
				Detail: fmt.Sprintf("%s slot %q needs an id (or a component to derive one from)", spec.Kind, declaration.Name),
			}
		}
		options.ID = &id
	case slotsapi.KindKeyed:
		if options.Key == nil {
			return nil, &Error{
				Code:   CodeSlotKeyMissing,
				Path:   slotOptionPath(option, declaration.Name),
				Detail: fmt.Sprintf("keyed slot %q needs a registration key; without it every contribution of this name would render into one keyed cell", declaration.Name),
			}
		}
	case slotsapi.KindChain:
		if !option.HasSelect {
			return nil, &Error{
				Code:   CodeSlotSelectMissing,
				Path:   slotOptionPath(option, declaration.Name),
				Detail: fmt.Sprintf("chain slot %q needs a select function id; without it the entry could never be elected", declaration.Name),
			}
		}
	}
	if body.selectFunc != nil {
		options.Select = body.selectFunc
	}
	return options, nil
}

// slotLedgerError turns one slotsapi contract violation into a runtime error
// naming the file, line and slot.
func slotLedgerError(body *slotBody, err error) error {
	code, ok := slotsapi.ErrorCodeOf(err)
	if !ok {
		return &Error{Code: CodeSlotOptionInvalid, Path: slotOptionPath(body.Option, body.Decl.Name), Detail: err.Error()}
	}
	return &Error{
		Code:   CodeSlotOptionInvalid,
		Path:   slotOptionPath(body.Option, body.Decl.Name),
		Detail: fmt.Sprintf("[%s] %v", code, err),
	}
}

// slotOptionPath names one declaration for a diagnostic.
func slotOptionPath(option SlotOption, name string) string {
	if option.Where != "" {
		return option.Where
	}
	label := "slots"
	if option.Index >= 0 {
		label = fmt.Sprintf("slots[%d]", option.Index)
	}
	if name != "" {
		label += "." + name
	}
	return documentLocation(IRFileName, option.Line, label)
}

// registerFactory seats one Component Factory definition.
func (l *slotLedger) registerFactory(body *factoryBody, options slotsapi.RegisterFactoryOptions) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	dispose, err := l.registry.RegisterFactory(options, body)
	if err != nil {
		code, _ := slotsapi.ErrorCodeOf(err)
		return &Error{
			Code:   CodeSlotOptionInvalid,
			Path:   "slots.factory." + options.Name,
			Detail: fmt.Sprintf("[%s] %v", code, err),
		}
	}
	body.Seated = true
	l.seats = append(l.seats, dispose)
	l.factoryBodies = append(l.factoryBodies, body)
	return nil
}

// factories lists the factory definitions this ledger seated.
func (l *slotLedger) factories() []*factoryBody {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]*factoryBody(nil), l.factoryBodies...)
}

// entries returns every live registration of one key in registration order.
func (l *slotLedger) entries(name string) []*slotsapi.StoredEntry {
	if l == nil {
		return nil
	}
	return l.registry.Entries(name)
}

// winners returns the shadowing winners of one key: the first live entry of each
// cell in priority order; a chain key returns every entry.
func (l *slotLedger) winners(name string) []*slotsapi.StoredEntry {
	if l == nil {
		return nil
	}
	return l.registry.EntriesOfSlot(name)
}

// snapshot returns the live composition tree for the plugin panel.
func (l *slotLedger) snapshot() []slotsapi.LiveCompositionNode {
	if l == nil {
		return nil
	}
	return l.registry.Snapshot()
}

// dispose removes every registration this ledger made. It is idempotent.
func (l *slotLedger) dispose() {
	if l == nil {
		return
	}
	l.mu.Lock()
	seats := l.seats
	l.seats = nil
	l.bodies = nil
	shell := l.shell
	l.shell = nil
	extraShells := l.extraShells
	l.extraShells = nil
	l.mu.Unlock()
	for _, dispose := range seats {
		dispose()
	}
	for _, dispose := range extraShells {
		dispose()
	}
	if shell != nil {
		shell()
	}
}
