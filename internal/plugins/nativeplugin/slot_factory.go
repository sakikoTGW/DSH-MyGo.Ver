package nativeplugin

import (
	"fmt"
	"sort"
	"strings"
	"sync"

	"dsh-mygo/internal/plugins/shared/slotsapi"
	"github.com/egoist/mygo/ui"
)

// slot_factory.go makes ctx.slots.registerFactory real: the definition is
// recorded, seated in the slotsapi ledger under its own SlotFactoryMap name with
// its declared scope and local Component positions, disposable with the plugin,
// and renderable at a render site.
//
// Upstream a Factory is a reusable Component definition registered once and
// rendered by name from anywhere (`renderFactorySlot(name, input, {slots,
// fallback})`, ui-slots/src/index.ts:521-533). The compiler used to reduce
// registerFactory to a note; now the apply replay hands the runtime the
// definition, and the render site (or a host) can mount it.
//
// Local Component positions (`slots: {accessory: {scope}}`) come from two
// compiled halves: the apply replay carries the default Components, and
// `ir.factories[].slots` carries each position's declared spec (official
// RuntimeFactorySlots, ui-slots/src/index.ts:686-688). The seat takes the scope
// from the IR declaration, falling back to the official SlotFactoryMap table
// (slot_contract.go) for a position the document does not declare. A
// caller-selected local component renders in place of the factory's default when
// the host passes one. The `useFactorySlot` prop a compiled factory body reads is
// wired through the `factory:<local>` node form, see renderFactoryLocal.

// absorbFactory records one registerFactory definition from the apply replay.
func (r *Runtime) absorbFactory(body *factoryBody) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pendingFactories = append(r.pendingFactories, body)
}

// seatFactories registers the recorded factory definitions in the ledger.
//
// A definition's local Component positions come from two places: the apply replay
// carries the default Components (`factoryFromValue`), and `ir.factories[].slots`
// carries the declared spec of every position — including the positions that have
// no default and the scope each occurrence renders in (official
// RuntimeFactorySlots, ui-slots/src/index.ts:686-688; slot_contract.go). Seating
// one with the wrong scope would render a Session-bound local at root level, so the
// IR declaration decides it and the two halves of one compiled plugin must agree.
func (r *Runtime) seatFactories(ledger *slotLedger) {
	r.mu.Lock()
	pending := append([]*factoryBody(nil), r.pendingFactories...)
	r.mu.Unlock()
	if ledger == nil {
		return
	}
	seated := make(map[string]bool, len(pending))
	for _, body := range pending {
		if body == nil || body.Name == "" || seated[body.Name] {
			continue
		}
		seated[body.Name] = true
		decl, declared := r.ir.Factory(body.Name)
		r.checkFactoryDeclaration(body, decl, declared)
		options := slotsapi.RegisterFactoryOptions{
			Name:       body.Name,
			Scope:      body.Scope,
			Locale:     body.Locale,
			Registrant: body.Plugin,
		}
		locals := r.factoryDeclaredLocals(body)
		if len(locals) > 0 {
			local := make(map[string]slotsapi.FactoryLocalSlotDef, len(locals))
			for _, name := range locals {
				local[name] = factoryLocalSlotDef(decl, body.Name, name)
			}
			options.Slots = local
		}
		if err := ledger.registerFactory(body, options); err != nil {
			r.report(err)
		}
	}
}

// checkFactoryDeclaration reports a document whose two halves disagree about one
// Factory definition: the IR declaration and the replayed definition are compiled
// from the same source, so a difference is a broken document, never a preference.
func (r *Runtime) checkFactoryDeclaration(body *factoryBody, decl *FactoryDecl, declared bool) {
	if !declared || decl == nil || body == nil {
		return
	}
	path := "factory." + body.Name
	if decl.Component != "" && body.Component != "" && decl.Component != body.Component {
		r.report(&Error{
			Code:   CodeSlotOptionInvalid,
			Path:   path + ".component",
			Detail: fmt.Sprintf("ir.factories declares the definition component %q, the apply replay registers %q", decl.Component, body.Component),
		})
	}
	if decl.Scope != "" && body.Scope != "" && decl.Scope != string(body.Scope) {
		r.report(&Error{
			Code:   CodeSlotOptionInvalid,
			Path:   path + ".scope",
			Detail: fmt.Sprintf("ir.factories declares scope %q, the apply replay registers %q", decl.Scope, string(body.Scope)),
		})
	}
}

// factoryDeclaredLocals lists every local Component position one definition
// declares: the replay's default Components plus the IR declaration's positions.
// The IR carries the positions that have no default Component, so a caller can
// select one of them even though nothing fills it by default.
func (r *Runtime) factoryDeclaredLocals(body *factoryBody) []string {
	if body == nil {
		return nil
	}
	names := append([]string(nil), body.LocalSlots...)
	seen := make(map[string]bool, len(names))
	for _, name := range names {
		seen[name] = true
	}
	decl, _ := r.ir.Factory(body.Name)
	for _, name := range decl.LocalNames() {
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		names = append(names, name)
	}
	return names
}

// Factories lists the Component Factory names available to this plugin: the ones
// it defined, then the ones other plugins published on the host.
func (r *Runtime) Factories() []string {
	bodies := r.ownFactoryBodies()
	names := make([]string, 0, len(bodies)+1)
	seen := make(map[string]bool, len(bodies)+1)
	for _, body := range bodies {
		if body != nil && body.Name != "" && !seen[body.Name] {
			seen[body.Name] = true
			names = append(names, body.Name)
		}
	}
	factoryCatalogMu.Lock()
	for name := range factoryCatalog {
		if !seen[name] {
			seen[name] = true
			names = append(names, name)
		}
	}
	factoryCatalogMu.Unlock()
	sort.Strings(names)
	return names
}

// Factory reports one definition's component and declared local positions. A
// definition another plugin published on the host is visible too: official
// Factories are addressed by name from any package.
func (r *Runtime) Factory(name string) (component string, locals []string, ok bool) {
	for _, body := range r.ownFactoryBodies() {
		if body != nil && body.Name == name {
			return body.Component, r.factoryDeclaredLocals(body), true
		}
	}
	if entry, found := catalogFactory(name); found && entry.body != nil {
		return entry.body.Component, entry.runtime.factoryDeclaredLocals(entry.body), true
	}
	return "", nil, false
}

// factoryCatalogEntry is one published Factory definition: the runtime that owns
// the definition component, so a render site in another plugin mounts the
// definition through its owner.
type factoryCatalogEntry struct {
	name    string
	plugin  string
	body    *factoryBody
	runtime *Runtime
}

var (
	factoryCatalogMu sync.Mutex
	// factoryCatalog is the host-wide Factory definition table. A Factory is a
	// reusable definition addressed by name from any package (official
	// renderFactorySlot), so unlike a slot registration it is not scoped to the
	// plugin that registered it. Last definition wins, which is what a reload
	// needs; the previous one is disposed by its own runtime.
	factoryCatalog = make(map[string]factoryCatalogEntry)
)

// RegisterFactories publishes this plugin's Factory definitions on the host and
// returns the cleanup that removes them again. RegisterSlots calls it, so a host
// that installs a plugin's slots also makes its factories renderable by name.
func (r *Runtime) RegisterFactories() func() {
	bodies := r.ownFactoryBodies()
	published := make([]factoryCatalogEntry, 0, len(bodies))
	for _, body := range bodies {
		if body == nil || body.Name == "" {
			continue
		}
		entry := factoryCatalogEntry{name: body.Name, plugin: body.Plugin, body: body, runtime: r}
		factoryCatalogMu.Lock()
		factoryCatalog[body.Name] = entry
		factoryCatalogMu.Unlock()
		published = append(published, entry)
	}
	var once sync.Once
	return func() {
		once.Do(func() {
			factoryCatalogMu.Lock()
			defer factoryCatalogMu.Unlock()
			for _, entry := range published {
				current, ok := factoryCatalog[entry.name]
				if ok && current.runtime == entry.runtime && current.body == entry.body {
					delete(factoryCatalog, entry.name)
					continue
				}
				// A newer definition replaced ours; leave it in place.
				_ = current
			}
		})
	}
}

// ownFactoryBodies lists this plugin's definition bodies, ledger and pending
// alike (a definition registered by a reload that has not seated yet still
// renders).
func (r *Runtime) ownFactoryBodies() []*factoryBody {
	r.mu.Lock()
	ledger := r.ledger
	pending := append([]*factoryBody(nil), r.pendingFactories...)
	r.mu.Unlock()
	bodies := make([]*factoryBody, 0, len(pending)+1)
	if ledger != nil {
		bodies = append(bodies, ledger.factories()...)
	}
	bodies = append(bodies, pending...)
	return bodies
}

// catalogFactory looks one definition up in the host-wide table.
func catalogFactory(name string) (factoryCatalogEntry, bool) {
	factoryCatalogMu.Lock()
	defer factoryCatalogMu.Unlock()
	entry, ok := factoryCatalog[name]
	return entry, ok
}

// RenderFactory renders one Factory occurrence: the definition component with the
// occurrence input as its owner props, plus the caller-selected local components
// declared by the definition. A definition this plugin registered renders here; a
// definition another plugin published on the host renders through its owner. It
// returns false when no definition carries the name, so the caller can render its
// fallback and report.
//
// A local position inside the definition body asks for its Component with a
// `factory:<local>` slot node (or `props.renderLocal`), and the runtime resolves
// it through this occurrence: the caller's selection wins, the definition's
// default fills the rest, and an unfilled position renders nothing instead of
// guessing.
func (r *Runtime) RenderFactory(c *ui.Context, name string, input map[string]any, locals map[string]string) bool {
	return r.renderFactoryAt(c, name, input, locals, "")
}

func (r *Runtime) renderFactoryAt(c *ui.Context, name string, input map[string]any, locals map[string]string, at string) bool {
	for _, body := range r.ownFactoryBodies() {
		if body.Name != name || body.Component == "" {
			continue
		}
		merged := r.mergeFactoryLocals(name, r.factoryDeclaredLocals(body), body.DefaultLocals, locals, r)
		if merged == nil {
			return false
		}
		return r.renderFactoryDefinition(c, body, merged, input, at)
	}
	if entry, ok := catalogFactory(name); ok && entry.body != nil && entry.body.Component != "" {
		// The definition renders through its owner; the caller-selected local
		// Components keep rendering through the caller.
		merged := entry.runtime.mergeFactoryLocals(name, entry.runtime.factoryDeclaredLocals(entry.body), entry.body.DefaultLocals, locals, r)
		if merged == nil {
			return false
		}
		return entry.runtime.renderFactoryDefinition(c, entry.body, merged, input, at)
	}
	r.report(&Error{
		Code:   CodeSlotOptionInvalid,
		Path:   "factory." + name,
		Detail: fmt.Sprintf("factory %q has no definition registered on this host", name),
	})
	return false
}

// renderFactoryDefinition mounts one definition component inside its occurrence:
// the caller's local selection is visible to every `factory:<local>` node the
// definition body renders.
func (r *Runtime) renderFactoryDefinition(c *ui.Context, body *factoryBody, locals map[string]factoryLocalComponent, input map[string]any, at string) bool {
	if body.Scope == slotsapi.ScopeSession {
		if _, bound := r.SessionBinding(); !bound {
			r.report(&Error{Code: CodeSlotScopeMissing, Path: "factory." + body.Name, Detail: "a session Factory requires a bound Session"})
			return false
		}
	}
	// The non-painting anchor lends its native mount identity and cleanup to
	// the Factory. It reserves no space and leaves component layout unchanged.
	anchorContext := c
	if at != "" {
		anchorContext = c.Key("factory/" + body.Plugin + "/" + body.Name + "/" + at)
	}
	anchor := ui.Box(anchorContext).Absolute().Size(0, 0).IgnoreInput(true).AccessHidden(true)
	identity := anchor.ID()
	anchor.OnUnmount(func() { delete(body.storeOccurrences, identity) })
	props, ok := r.factoryStoreProps(body, identity, factoryInput(input, body.Name))
	if !ok {
		return false
	}
	props = r.sessionSeatProps(SlotContribution{Scope: body.Scope}, props)
	props = r.slotLocaleProps(SlotContribution{Name: body.Name, Component: body.Component, Locale: body.Locale}, props)
	pop := r.pushFactoryOccurrence(factoryOccurrence{name: body.Name, locals: locals})
	defer pop()
	r.renderComponentAt(c, body.Component, props, fmt.Sprintf("%s/factory/%s/%d", at, body.Name, identity))
	return true
}

// factoryLocalComponent is one local Component position of a Factory occurrence:
// the component id and the runtime whose document defined it. A caller-selected
// local component belongs to the caller's document, the definition's default
// belongs to the definition's, so a position remembers both.
type factoryLocalComponent struct {
	runtime   *Runtime
	component string
}

// factoryOccurrence is one Factory render position in flight: the definition
// name and the local Component selected for each of its caller-selectable
// positions. A local-position node inside the definition body resolves through
// the innermost occurrence, so a factory rendered inside another factory sees
// its own selection.
type factoryOccurrence struct {
	name   string
	locals map[string]factoryLocalComponent
}

// factoryDefaults reports the definition's default Components per local
// position.
func (r *Runtime) factoryDefaults(name string) map[string]string {
	r.mu.Lock()
	ledger := r.ledger
	pending := append([]*factoryBody(nil), r.pendingFactories...)
	r.mu.Unlock()
	bodies := make([]*factoryBody, 0, len(pending))
	if ledger != nil {
		bodies = append(bodies, ledger.factories()...)
	}
	bodies = append(bodies, pending...)
	for _, body := range bodies {
		if body == nil || body.Name != name || len(body.DefaultLocals) == 0 {
			continue
		}
		return body.DefaultLocals
	}
	return nil
}

// mergeFactoryLocals overlays the caller's selection on the definition's default
// local Components. A name the definition does not declare is reported and
// dropped, so a typo cannot silently render nothing. The caller's components
// render through the caller's runtime (they are ids of its document); the
// defaults render through the definition's.
func (r *Runtime) mergeFactoryLocals(name string, declared []string, defaults, selected map[string]string, caller *Runtime) map[string]factoryLocalComponent {
	if caller == nil {
		caller = r
	}
	merged := make(map[string]factoryLocalComponent, len(defaults)+len(selected))
	for local, component := range defaults {
		merged[local] = factoryLocalComponent{runtime: r, component: component}
	}
	for local, component := range selected {
		known := false
		for _, declaredLocal := range declared {
			if declaredLocal == local {
				known = true
				break
			}
		}
		if !known {
			r.report(&Error{
				Code:   CodeSlotOptionInvalid,
				Path:   "factory." + name + ".slots." + local,
				Detail: fmt.Sprintf("factory %q declares no local slot %q (declared: %s)", name, local, strings.Join(declared, ", ")),
			})
			return nil
		}
		merged[local] = factoryLocalComponent{runtime: caller, component: component}
	}
	return merged
}

// pushFactoryOccurrence records one render position and returns its pop.
func (r *Runtime) pushFactoryOccurrence(occurrence factoryOccurrence) func() {
	r.mu.Lock()
	r.factoryStack = append(r.factoryStack, occurrence)
	r.mu.Unlock()
	return func() {
		r.mu.Lock()
		if len(r.factoryStack) > 0 {
			r.factoryStack = r.factoryStack[:len(r.factoryStack)-1]
		}
		r.mu.Unlock()
	}
}

// currentFactoryOccurrence reports the Factory render position in flight.
func (r *Runtime) currentFactoryOccurrence() (factoryOccurrence, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.factoryStack) == 0 {
		return factoryOccurrence{}, false
	}
	return r.factoryStack[len(r.factoryStack)-1], true
}

// localComponentRequest reports the local Component position a slot node asks
// for inside a Factory definition: `props.renderLocal` / `props.useFactorySlot`
// naming the position, or the `factory:<local>` node-name prefix.
func localComponentRequest(name string, props map[string]any) (string, bool) {
	if props != nil {
		for _, key := range []string{"renderLocal", "useFactorySlot", "local"} {
			if value, ok := props[key].(string); ok && strings.TrimSpace(value) != "" {
				return strings.TrimSpace(value), true
			}
		}
	}
	if strings.HasPrefix(name, "factory:") {
		local := strings.TrimSpace(strings.TrimPrefix(name, "factory:"))
		if local != "" {
			return local, true
		}
	}
	return "", false
}

// renderFactoryLocal renders one caller-selected local Component inside the
// current Factory render position. A position the caller did not fill and the
// definition declares no default for draws nothing and reports why: the official
// contract leaves that position empty, and a compiled body must not silently
// render the wrong component there.
func (f *renderFrame) renderFactoryLocal(id, nodeName, key, local string) {
	occurrence, ok := f.rt.currentFactoryOccurrence()
	if !ok {
		f.rt.report(&Error{
			Code:   CodeSlotOptionInvalid,
			Path:   "nodes." + id,
			Detail: fmt.Sprintf("local position %q renders outside a factory occurrence", local),
		})
		f.slotPlaceholder(id, &Node{}, key)
		return
	}
	component := occurrence.locals[local]
	if component.component == "" {
		return
	}
	component.runtime.renderComponentAt(f.c, component.component, map[string]any{"factory": occurrence.name, "local": local}, key+"/local/"+local)
}

// factoryInput is the owner props one Factory occurrence hands its definition:
// the caller input plus the factory name, so a definition body can tell which
// occurrence it is rendering.
func factoryInput(input map[string]any, name string) map[string]any {
	merged := make(map[string]any, len(input)+1)
	for key, value := range input {
		merged[key] = value
	}
	if _, exists := merged["factory"]; !exists {
		merged["factory"] = name
	}
	return merged
}
func factoryNameOf(props map[string]any) (string, bool) {
	if props == nil {
		return "", false
	}
	for _, key := range []string{"factory", "__factory"} {
		if value, ok := props[key].(string); ok && strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value), true
		}
	}
	return "", false
}
