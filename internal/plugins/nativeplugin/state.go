package nativeplugin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"dsh-mygo/internal/plugins/shared/slotsapi"
	"dsh-mygo/internal/ui/commandui"
	"dsh-mygo/internal/ui/contextmenus"
	"github.com/egoist/mygo/ui"
)

// HostServices is the host surface a plugin reaches beyond rendering: locale,
// links, clipboard, and the existing internal/dsh protocol. A nil field falls
// back to a safe default so a plugin can be embedded in tests.
type HostServices struct {
	Translate      func(text string) string
	OpenURL        func(url string) error
	ReadClipboard  func() string
	WriteClipboard func(text string)
	HostCall       func(method string, payload any) (any, error)
	// HostCallContext forwards cancellation to the existing native request path.
	HostCallContext func(context.Context, string, any) (any, error)
	// OpenRemoteStream opens one Host-owned Typert invocation generation.
	OpenRemoteStream func(context.Context, map[string]any) (RemoteStream, error)
	// SubscribeRemoteGeneration observes the application-owned physical client.
	// Its callback carries only that real client's existing completion channel.
	SubscribeRemoteGeneration func(func(<-chan struct{})) func()
	// WakeFrame schedules an application frame when no render context is mounted.
	WakeFrame func()
	Now       func() time.Time
	Locale    string
	// OwnerProps is the default owner-props source for a component render; the
	// props a caller passes win on a name conflict. It is where inject-face hook
	// snapshots travel: put them under "__hooks" in the returned map (see
	// Options.OwnerProps for the shape). Options.OwnerProps, when set, takes
	// precedence over this field.
	OwnerProps func(component string) map[string]any
	// Services are the host-provided Cordis service faces (ctx.<name>). They
	// merge with, and are overridden by, Options.Services.
	Services map[string]any
	// Preload are the shell's window.__DSH_* globals, installed before logic.
	Preload map[string]any
	// RegisterShortcut installs one plugin shortcut in the shell's key engine
	// and returns its disposer. Nil makes ctx.shortcuts.register throw.
	RegisterShortcut func(ShortcutRegistration) func()
	// ShortcutCatalog reports the shell's current shortcut rows.
	ShortcutCatalog func() []map[string]any
	// DescribeShortcut normalizes and describes one physical binding.
	DescribeShortcut func(code string, modifiers []string) map[string]any
	// CloseWindow closes the desktop window through the shell.
	CloseWindow func() error
	// ConsumeCommandToken removes the exact still-current composer token.
	ConsumeCommandToken func(sessionID string, segment map[string]any) bool
	// FocusCommandComposer returns keyboard focus to that session's composer.
	FocusCommandComposer func(sessionID string)
	// CommandRegistrations shares commandUi names across one client's plugins.
	// Nil gives a standalone runtime its own owner, or a LoadAll batch one owner.
	CommandRegistrations *CommandRegistrations
	// NotifyContextMenu displays the menu action's completion feedback.
	NotifyContextMenu func(text string, success bool)
	// Sessions is the shell-side session catalog and retention owner.
	Sessions SessionsCatalog
	// Events is shared by the plugins in one desktop application instance.
	Events EventPublisher
}

// ShortcutRegistration is one plugin command the shell's shortcut engine owns.
// Run reports whether the key was handled; the plugin's resolve callback decides.
type ShortcutRegistration struct {
	ID         string
	Label      string
	Code       string
	SecondCode string
	Modifiers  []string
	Run        func() bool
}

func (h HostServices) translate(text string) string {
	if h.Translate == nil {
		return text
	}
	return h.Translate(text)
}

func (h HostServices) openURL(url string) error {
	if h.OpenURL == nil {
		return errors.New("nativeplugin: host cannot open URLs")
	}
	return h.OpenURL(url)
}

func (h HostServices) readClipboard() string {
	if h.ReadClipboard == nil {
		return ""
	}
	return h.ReadClipboard()
}

func (h HostServices) writeClipboard(text string) {
	if h.WriteClipboard != nil {
		h.WriteClipboard(text)
	}
}

func (h HostServices) hostCall(method string, payload any) (any, error) {
	if h.HostCall == nil {
		return nil, fmt.Errorf("nativeplugin: host has no method %q", method)
	}
	return h.HostCall(method, payload)
}

func (h HostServices) now() time.Time {
	if h.Now == nil {
		return time.Now()
	}
	return h.Now()
}

// Options configures one plugin instance.
type Options struct {
	// NewLogic returns the logic engine; nil uses the goja engine.
	NewLogic func() LogicHost
	// Host is the host service set. The zero value is safe.
	Host HostServices
	// TextStyle decorates a text run, so plugin text shares the application's
	// font chain. Nil keeps ui.Text(c, s).Cache(), the same chain appText uses.
	TextStyle func(c *ui.Context, el ui.Element) ui.Element
	// MaxNodes bounds the controls one frame may build. It stops a malformed
	// document from freezing the window; zero uses 20000.
	MaxNodes int
	// SyncHostCalls keeps ctx.hostCall blocking, the behavior before promises.
	// The default is asynchronous: the handler gets a Promise at once, the host
	// work runs on its own goroutine, and the runtime resolves it from the next
	// frame so a slow host never stalls the UI thread.
	SyncHostCalls bool
	// OwnerProps supplies the owner props of a component render. It is the base
	// of logic's ctx.props: props passed to RenderComponent/RenderSlot win on a
	// name conflict, and a render with no props uses the owner props alone. It
	// is where inject-face hook snapshots travel:
	//
	//	key-form selector     useProjection('plan')   -> {"__hooks": {"projection": {"plan": <snapshot>}}}
	//	function selector     useChat(s => s.messages) -> {"__hooks": {"chat": <snapshot>}}
	//
	// A host can also pass the same map directly as RenderComponent's props.
	// Components nested under the render site inherit its "__hooks" map, so a
	// child that reads an inject-face hook sees the same owner data.
	OwnerProps func(component string) map[string]any
	// SlotContent resolves the content a `slot` IR node renders: owner-provided
	// nodes for a named seat, as the official client's props.renderSlot(name,
	// props) hands them to a plugin. Nil falls back to the contributions seated
	// on this host (RegisterSlots) and to this instance's own declarations. The
	// content this hook returns has no frame key of its own, so the runtime
	// renders it inside a keyed wrapper; content seated from a plugin renders in
	// place.
	SlotContent func(name string) (SlotContribution, bool)
	// SlotOptions are the per-slot dispatch options of the document (key, id,
	// priority, select, children, store, locale), in ir.slots order followed by
	// the apply replay's registrations. LoadDir fills them from plugin.ir.json
	// (slot_option.go); a host that builds an IR by hand can pass its own.
	SlotOptions []SlotOption
	// Document is everything else the document declares beyond the typed IR
	// struct: the Cordis `inject` service list and static `commands[]`
	// contributions. LoadDir fills it; the zero value means the document
	// declared none.
	Document DocumentExtensions
	// Services are the host-provided Cordis services a plugin may inject, keyed
	// by service name. The runtime always provides slots, locale, commandUi,
	// contextMenus, host and remote (see services.go); a host adds its own here.
	Services map[string]any
	// Commands is the host command catalog decorations and contributions attach
	// to (the official ctx.commandUi candidate pass). Nil means the host owns no
	// catalog and only client contributions reach the command panel.
	Commands []commandui.HostCommand
	// Session is the client session the command catalog and command availability
	// are evaluated against. Nil is a session-less evaluation.
	Session commandui.Session
	// StrictServices turns a declared-but-unserved Cordis service into a
	// load-time Problem. The default keeps it as a ServiceNote plus a hard error
	// on access, because nearly every official plugin declares services this
	// host does not serve yet (see services.go).
	StrictServices bool
}

// Problem is one runtime failure reported to the plugin panel. Errors never
// escape the plugin: a bad style, a throwing handler, or a missing icon is
// recorded here and rendered in a banner above the plugin's own UI.
type Problem struct {
	Code    string `json:"code"`
	Where   string `json:"where"`
	Message string `json:"message"`
}

func (p Problem) String() string { return p.Code + " at " + p.Where + ": " + p.Message }

// FrameStats is what the last frame built, for the coverage report and tests.
type FrameStats struct {
	Component string
	Nodes     int
	Revision  int
}

// Runtime is one loaded plugin instance. The UI thread owns rendering; logic
// state may be read from anywhere, and every mutation wakes the next frame.
type Runtime struct {
	mu sync.Mutex

	ir        *IR
	pluginDir string
	options   Options
	logic     LogicHost

	// slots is the seated slot registry: one slot name to its ordered
	// contributions in registration order (the IR declarations with the
	// __np.apply(ctx) registrations merged in).
	slots *slotRegistry
	// slotNotes are the informational notes recorded while seating slots:
	// folded duplicate registrations and settings section names that kept one
	// page. They are not Problems; SlotSeatNotes exposes them.
	slotNotes []string
	// seatInfo is the per-contribution dispatch option (key, id, priority,
	// select, children, store, locale) keyed by "name\x00component".
	seatInfo map[string]slotSeatInfo
	// ledger is the slotsapi registration and query face of this plugin
	// instance (slot_ledger.go). Every seated contribution is registered there
	// with its kind-shaped options.
	ledger      *slotLedger
	rootSources *rootSourceRegistry
	// ledgerGeneration counts the ledgers this runtime built: a replay rebinds
	// the ledger and restarts its declaration epochs, so ctx.slots.inject
	// compares generations as well as epochs (slot_inject.go).
	ledgerGeneration int
	// injections are the live ctx.slots.inject controllers (slot_inject.go):
	// one per (name, callback), each waiting for or observing one declaration
	// lifetime.
	injections []*slotInjection
	// pumping is true while the injection reconciler runs, so a registration made
	// from inside a callback joins the next round instead of re-entering the
	// engine lock.
	pumping bool
	// applying is true while the module's __np.apply(ctx) replay runs, so
	// ctx.slots.register routes into the collector that replay reads
	// (ctx.__slots). After the replay the same face seats live instead.
	applying bool
	// inlineSeats and declaredScopes carry the declaration a document's own
	// children tables make for extension seats (a slot no official contract
	// covers): the inline flag and the data scope of that declaration.
	inlineSeats    map[string]bool
	declaredScopes map[string]slotsapi.SlotScope
	// sessionID and sessionBound are the current session binding (slot_scope.go)
	// and sessionGeneration counts binding changes, so a session-scoped
	// contribution is remounted when the session underneath it changes.
	sessionID         string
	sessionBound      bool
	sessionGeneration uint64
	// published is true while the runtime's contributions are installed on the
	// host (RegisterSlots ran and its cleanup has not); a contribution seated
	// after that (a deferred ctx.slots.inject callback) must be published too.
	published       bool
	publishCleanups []func()
	// locale holds the plugin's dictionaries (locale.go).
	locale *localeTables
	// stores holds the store seats the plugin declared (store_seat.go).
	stores     *storeRegistry
	slotOwners *slotOwnerRegistry
	// commands is the client command face (command_wiring.go).
	commands *commandui.Registry
	// commandRegistrations tracks only this runtime's live name reservations.
	commandRegistrations map[*commandRegistration]struct{}
	// commandCatalog reads the shell-owned live catalog and its Session together.
	// Once bound, an empty live catalog never falls back to Options.Commands.
	commandCatalog func() ([]commandui.HostCommand, commandui.Session)
	// staticCommandCopy counts the document `commands[]` entries whose copy was
	// fixed at compile time; CommandNote reports the limitation while it is
	// non-zero (command_wiring.go).
	staticCommandCopy int
	// menus is the context-menu registration face (menu_wiring.go).
	menus *contextmenus.Registry
	// shortcuts and fixedShortcuts are this plugin's ctx.shortcuts rows
	// (shortcuts_face.go).
	shortcuts      map[string]*nativeShortcut
	fixedShortcuts []map[string]any
	// menuDisposers holds the disposers of this plugin's menu registrations.
	menuDisposers []func()
	// pendingFactories are the Component Factory definitions the apply replay
	// registered, before they are seated in the ledger.
	pendingFactories []*factoryBody
	// factoryStack holds the Factory render positions in flight, innermost last
	// (slot_factory.go).
	factoryStack []factoryOccurrence
	// providedServices are the Cordis services this runtime serves to the
	// plugin, on top of the host-provided ones (services.go).
	providedServices map[string]any
	// declaredServices are the service names the module declared through
	// ctx.declareServices during apply.
	declaredServices []string
	// missingServiceList is the declared-but-unserved set, for MissingServices.
	missingServiceList []string
	// serviceNotes are the service diagnostics, see ServiceNotes.
	serviceNotes []Problem
	// localeNotes are the locale diagnostics, see LocaleNotes.
	localeNotes []Problem
	// componentLocale records the dictionary namespace of the registration that
	// rendered one component, so ctx.t resolves through it (locale.go).
	componentLocale map[string]string

	// state is hook slot state per component instance. An instance is the
	// stable occurrence key a frame names (see renderFrame.instance), not the
	// definition: one definition may be mounted several times.
	state map[string]map[int]any
	// instanceDef maps each live instance key to the IR component definition
	// whose hooks it uses. Hooks, effect keys and local cells resolve through it.
	instanceDef map[string]string
	// Each mount owns a distinct token, including remounts at the same render key.
	instanceLifetimes map[string]*componentLifetime
	// retired remembers occurrences whose state was dropped: a late timer or
	// promise callback that still calls setState must not resurrect them. A new
	// mount of the same key clears it.
	retired map[string]bool
	// roots are the live outer render roots (one per anchored RenderComponent
	// site and window), and legacyOwners records which root owns the plain
	// component-name instance kept for State("comp1") compatibility.
	roots        map[string]*rootLifecycle
	legacyOwners map[string]string
	// locals holds the render-local cells of the build in flight, keyed by
	// component and hook slot. beginFrame creates it at the outermost frame and
	// endFrame drops it, so a cell never survives into the next render: the
	// next render starts from the hook's init again.
	locals map[string]map[int]any
	// memo holds the last value of a memo hook.
	memo map[string]map[int]any
	// effects tracks effect dependencies and cleanup keys per component slot.
	effects map[string]map[int]*effectSlot
	// dynamic styles set by ctx.setStyle, keyed by IR node id.
	dynamicStyles map[string]*Style
	// inputs holds the current value of each input control, keyed by frame key.
	inputs map[string]string
	// componentProps is the owner props of the component being rendered, made
	// visible to logic as ctx.props.
	componentProps map[string]map[string]any
	// primitiveState is scratch state of primitive widgets, keyed by frame key.
	primitiveState map[string]map[string]any
	// reported remembers which problems are already in the panel, so a frame
	// that repeats one does not stack duplicates.
	reported map[string]bool
	problems []Problem
	// partials names official components rendered by a passthrough fallback.
	partials map[string]bool
	// inputsOf drops stale input values when a plugin reloads.
	missingIcons map[string]bool

	// interactions tracks hover and focus transitions per frame key.
	interactions map[string]interaction
	// keysDown tracks the keys already reported to each control's onKeyDown.
	keysDown map[string]map[ui.Key]bool
	// refs is the mounted ref table: an IR ref id to the native control that
	// carries it. A frame builds the next table in its own renderFrame and
	// settleRefs swaps it in when the outermost frame ends (ref.go).
	refs map[string]*refSlot
	// refOrder is the build order of the mounted refs, which is the order a
	// commit mounts them in and the reverse order it unmounts them.
	refOrder []string
	// build counts build passes (one ui build, however many nested frames it
	// opens) so a ref cannot be bound twice in one pass.
	build uint64
	// renders counts built frames; a state change must not build more than one.
	renders int
	// revision bumps on every state or dynamic style change.
	revision int
	// viewportWidth and viewportHeight are the window size the current frame
	// builds at, recorded from ui.Context.Size. Viewport lengths (vw/vh/vmin/
	// vmax) and max-width media patches resolve against them each frame; -1
	// means no frame has built yet, so no media patch applies.
	viewportWidth  float32
	viewportHeight float32
	// dispatchLevel bounds reentrant event dispatch.
	dispatchLevel int
	// pendingEffect runs after the build that produced them.
	pendingEffects []effectRun

	invalidate func()
	lastFrame  FrameStats
	// frame is the render frame currently building and depth how many frames
	// of this instance are open: slot content may render another component of
	// the same plugin inside the frame that asked for it.
	frame  *renderFrame
	depth  int
	closed bool
}

type interaction struct {
	hovered bool
	focused bool
}

type componentLifetime struct {
	alive bool
}

type effectSlot struct {
	deps    []string
	running bool
	values  *evaluatedEffectDeps
}

// effectRun is one effect body queued for after the build.
type effectRun struct {
	key   string
	scope callScope
	hook  Hook
}

// New starts one plugin instance: it initializes hook state, creates the logic
// engine, and runs the module so it can register what it exports.
func New(ir *IR, source []byte, options Options) (*Runtime, error) {
	return newRuntime(ir, source, options, nil)
}

// newRuntime is New plus the raw document bytes, so the runtime can read the
// per-slot dispatch options and the declared services the typed IR struct does
// not carry (slot_option.go).
func newRuntime(ir *IR, source []byte, options Options, document []byte) (*Runtime, error) {
	if len(document) > 0 {
		extensions, err := DocumentExtensionsOf(document)
		if err != nil {
			return nil, err
		}
		options.SlotOptions = append(append([]SlotOption(nil), extensions.SlotOptions...), options.SlotOptions...)
		options.Document.Inject = extensions.Inject
		options.Document.InjectLine = extensions.InjectLine
		options.Document.Commands = extensions.Commands
		options.Document.Locales = extensions.Locales
	}
	if ir == nil {
		return nil, irError(CodeMissingPlugin, "", "no document")
	}
	if err := ir.Validate(); err != nil {
		return nil, err
	}
	if options.MaxNodes <= 0 {
		options.MaxNodes = 20000
	}
	if options.Host.CommandRegistrations == nil {
		options.Host.CommandRegistrations = &CommandRegistrations{}
	}
	runtime := &Runtime{
		ir:              ir,
		options:         options,
		state:           make(map[string]map[int]any),
		instanceDef:     make(map[string]string),
		retired:         make(map[string]bool),
		roots:           make(map[string]*rootLifecycle),
		legacyOwners:    make(map[string]string),
		memo:            make(map[string]map[int]any),
		effects:         make(map[string]map[int]*effectSlot),
		dynamicStyles:   make(map[string]*Style),
		inputs:          make(map[string]string),
		componentProps:  make(map[string]map[string]any),
		primitiveState:  make(map[string]map[string]any),
		reported:        make(map[string]bool),
		missingIcons:    make(map[string]bool),
		interactions:    make(map[string]interaction),
		keysDown:        make(map[string]map[ui.Key]bool),
		refs:            make(map[string]*refSlot),
		componentLocale: make(map[string]string),
		viewportWidth:   -1,
	}
	logic := options.NewLogic
	if logic == nil {
		logic = func() LogicHost {
			return NewGojaHost(GojaOptions{SyncHostCalls: options.SyncHostCalls, Preload: options.Host.Preload})
		}
	}
	runtime.logic = logic()
	if err := runtime.logic.Start(source, runtime); err != nil {
		_ = runtime.logic.Close()
		return nil, err
	}
	// The host's session, when it has one, is the initial binding a strict
	// session seat renders against (slot_scope.go).
	runtime.bindOptionSession(options)
	// The compiler replays slot registrations through __np.apply(ctx); ir.slots
	// stays the fallback for a module that predates that contract.
	runtime.startSeats(ir, options)
	return runtime, nil
}

// startSeats builds the runtime's registration state for one document: the
// merged slot registry, the dispatch options of both halves, the slotsapi
// ledger, the locale/store/command faces and the declared service check.
func (r *Runtime) startSeats(ir *IR, options Options) {
	// ctx.slots.inject controllers belong to the document being replaced: their
	// waits are cancelled and whatever they installed is removed before the new
	// document's declarations exist (slot_inject.go).
	r.disposeSlotInjections()
	r.disposeCommandRegistrations()
	r.mu.Lock()
	r.locale = newLocaleTables(options.Host.Locale)
	r.localeNotes = nil
	r.stores = newStoreRegistry()
	r.commands = commandui.New()
	r.menus = contextmenus.New()
	r.menuDisposers = nil
	r.pendingFactories = nil
	r.providedServices = make(map[string]any, len(options.Services)+len(options.Host.Services))
	for name, service := range options.Host.Services {
		r.providedServices[name] = service
	}
	for name, service := range options.Services {
		r.providedServices[name] = service
	}
	r.mu.Unlock()
	r.loadDocumentLocales(options.Document.Locales)
	// The declaration axis has to exist while apply runs: ctx.slots.inject runs
	// its callback immediately when the seat is already declared (the official
	// synchronous case), and the official contract is declared a priori. The
	// rebuild below replaces this ledger with the one it seats into.
	if declared, err := newSlotLedger(); err != nil {
		r.report(err)
	} else {
		r.mu.Lock()
		r.ledger = declared
		r.mu.Unlock()
	}
	registry, notes, applied := r.slotDeclarations(ir, r.logic)
	r.rebuildSlotSeats(registry, notes, append(append([]SlotOption(nil), options.SlotOptions...), applied...))
	r.checkDeclaredServices(ir, options)
	r.seatDocumentCommands(ir, options)
}

// IR returns the loaded document.
func (r *Runtime) IR() *IR { return r.ir }

// PluginName is the package name the document names.
func (r *Runtime) PluginName() string { return r.ir.Plugin.Name }

// EngineName reports which LogicHost runs the plugin ("goja" or "node").
func (r *Runtime) EngineName() string {
	if r.logic == nil {
		return ""
	}
	return r.logic.Name()
}

// Problems returns the recorded failures, newest last.
func (r *Runtime) Problems() []Problem {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]Problem(nil), r.problems...)
}

// LastFrame reports what the last build produced.
func (r *Runtime) LastFrame() FrameStats {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.lastFrame
}

// Revision is the number of applied state or style changes.
func (r *Runtime) Revision() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.revision
}

// Renders is the number of frames built so far.
func (r *Runtime) Renders() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.renders
}

// MissingIcons lists artwork names a frame asked for and no resolver served.
func (r *Runtime) MissingIcons() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	names := make([]string, 0, len(r.missingIcons))
	for name := range r.missingIcons {
		names = append(names, name)
	}
	return sortedStrings(names)
}

// Close releases the logic engine and drops cleanup handlers.
func (r *Runtime) Close() error {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return nil
	}
	r.closed = true
	logic := r.logic
	// Refs go away with the plugin: no unmount callback runs, because the
	// logic module that would answer it is the one being shut down.
	r.refs = make(map[string]*refSlot)
	r.refOrder = nil
	keys := make([]string, 0)
	components := make([]string, 0, len(r.effects))
	for component := range r.effects {
		components = append(components, component)
	}
	components = sortedStrings(components)
	r.mu.Unlock()
	defer r.disposeCommandRegistrations()
	for _, component := range components {
		for _, key := range r.effectKeys(component) {
			keys = append(keys, key)
		}
	}
	// The unload half of the ctx.slots.inject cascade: a pending wait is
	// cancelled and an installed contribution is removed before the logic module
	// that owns its disposers goes away.
	r.disposeSlotInjections()
	for _, key := range keys {
		if logic != nil {
			_ = logic.RunCleanup(key)
		}
	}
	if logic != nil {
		return logic.Close()
	}
	return nil
}

// reload starts a fresh logic engine for a new document, as a plugin reload
// does: state is dropped, so the module sees a fresh mount.
func (r *Runtime) reload(ir *IR, source []byte, document []byte) error {
	if ir == nil {
		return irError(CodeReload, "", "no document")
	}
	if err := ir.Validate(); err != nil {
		return err
	}
	options := r.options
	if len(document) > 0 {
		extensions, err := DocumentExtensionsOf(document)
		if err != nil {
			return err
		}
		options.SlotOptions = append(append([]SlotOption(nil), extensions.SlotOptions...), r.options.SlotOptions...)
		options.Document.Inject = extensions.Inject
		options.Document.InjectLine = extensions.InjectLine
		options.Document.Commands = extensions.Commands
		options.Document.Locales = extensions.Locales
	}
	r.mu.Lock()
	old := r.logic
	keys := make([]string, 0)
	for component := range r.effects {
		keys = append(keys, r.effectKeysLocked(component)...)
	}
	r.mu.Unlock()
	// The replaced document's inject controllers go with it: a pending wait
	// would otherwise reconcile against the new document's declarations.
	r.disposeSlotInjections()
	for _, key := range keys {
		if old != nil {
			_ = old.RunCleanup(key)
		}
	}
	if old != nil {
		_ = old.Close()
	}
	r.disposeCommandRegistrations()
	newLogic := r.options.NewLogic
	if newLogic == nil {
		newLogic = func() LogicHost {
			return NewGojaHost(GojaOptions{SyncHostCalls: r.options.SyncHostCalls, Preload: r.options.Host.Preload})
		}
	}
	logic := newLogic()
	if err := logic.Start(source, r); err != nil {
		_ = logic.Close()
		return err
	}
	r.mu.Lock()
	r.ir = ir
	r.logic = logic
	r.state = make(map[string]map[int]any)
	r.instanceDef = make(map[string]string)
	r.retired = make(map[string]bool)
	r.roots = make(map[string]*rootLifecycle)
	r.legacyOwners = make(map[string]string)
	r.memo = make(map[string]map[int]any)
	r.effects = make(map[string]map[int]*effectSlot)
	r.locals = nil
	r.dynamicStyles = make(map[string]*Style)
	r.inputs = make(map[string]string)
	r.componentProps = make(map[string]map[string]any)
	r.primitiveState = make(map[string]map[string]any)
	r.interactions = make(map[string]interaction)
	// The new document's refs mount on its first frame; the old ones are gone
	// with the tree that carried them, without callbacks: the logic module
	// that would answer them is the one being replaced.
	r.refs = make(map[string]*refSlot)
	r.refOrder = nil
	r.problems = nil
	r.reported = make(map[string]bool)
	r.missingIcons = make(map[string]bool)
	// The registration faces belong to the document that declared them: the
	// old module's dictionaries, stores and commands go with it.
	r.locale = newLocaleTables(r.options.Host.Locale)
	r.localeNotes = nil
	r.componentLocale = make(map[string]string)
	r.stores = newStoreRegistry()
	r.commands = commandui.New()
	r.revision++
	r.mu.Unlock()
	// Run the new document's __np.apply(ctx) after the old problems are
	// cleared, so a registration failure shows on the reloaded plugin.
	registry, notes, applied := r.slotDeclarations(ir, logic)
	r.rebuildSlotSeats(registry, notes, append(append([]SlotOption(nil), options.SlotOptions...), applied...))
	r.checkDeclaredServices(ir, options)
	r.seatDocumentCommands(ir, options)
	return nil
}

// report records one failure for the plugin panel. The same code and place is
// recorded once per lifetime: a frame that keeps failing must not flood the
// panel or allocate per frame.
func (r *Runtime) report(err error) {
	if err == nil {
		return
	}
	problem := Problem{Code: "runtime_error", Where: "", Message: err.Error()}
	var pluginErr *Error
	if errors.As(err, &pluginErr) {
		problem = Problem{Code: pluginErr.Code, Where: pluginErr.Path, Message: pluginErr.Detail}
	}
	key := problem.Code + "|" + problem.Where + "|" + problem.Message
	r.mu.Lock()
	if r.reported[key] {
		r.mu.Unlock()
		return
	}
	r.reported[key] = true
	if len(r.problems) >= 32 {
		r.problems = r.problems[len(r.problems)-31:]
	}
	r.problems = append(r.problems, problem)
	r.mu.Unlock()
}

// LogicAPI: the JS-facing surface. Every method is safe to call while a frame
// builds; mutations wake the next frame instead of rebuilding in place.

// State returns one hook slot value.
func (r *Runtime) State(component string, slot int) (any, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	component = r.resolveInstanceLocked(component)
	if _, local := r.localHookLocked(component, slot); local {
		return nil, &Error{Code: CodeLogicCall, Path: component, Detail: fmt.Sprintf("slot %d is a render-local cell; read it with ctx.local, not ctx.state", slot)}
	}
	slots, ok := r.state[component]
	if !ok {
		return nil, &Error{Code: CodeLogicCall, Path: component, Detail: "component has no state slots"}
	}
	return slots[slot], nil
}

// SetState writes one hook slot value and schedules the next frame.
// storeRefCell writes a ref hook slot with the VM's own value object, without a
// render invalidation. It reports false when the slot is not a ref hook, so the
// caller falls back to the ordinary state path.
func (r *Runtime) storeRefCell(instance string, slot int, value any) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.retired[instance] {
		return true
	}
	hook, ok := r.hookLocked(instance, slot)
	if !ok || hook.Kind != HookRef {
		return false
	}
	if r.state[instance] == nil {
		r.state[instance] = make(map[int]any)
	}
	r.state[instance][slot] = value
	return true
}

func (r *Runtime) SetState(component string, slot int, value any) error {
	r.mu.Lock()
	// A callback from an unmounted occurrence (a timer, a promise, a listener
	// that outlived its cleanup) must not recreate its state. Check the exact
	// key before alias resolution: it must not be redirected to a live sibling
	// of the same definition.
	if r.retired[component] {
		r.mu.Unlock()
		return nil
	}
	component = r.resolveInstanceLocked(component)
	hook, hasHook := r.hookLocked(component, slot)
	if hasHook && hook.IsLocal() {
		r.mu.Unlock()
		return &Error{Code: CodeLogicCall, Path: component, Detail: fmt.Sprintf("slot %d is a render-local cell; write it with ctx.setLocal, not ctx.setState", slot)}
	}
	slots, ok := r.state[component]
	if !ok {
		slots = make(map[int]any)
		r.state[component] = slots
	}
	slots[slot] = value
	// A ref cell is a raw callback/handle holder: writing it (a callback ref's
	// mount or unmount) is not a render-worthy state change, exactly as the
	// compiled React code treats useRef.
	if hasHook && hook.Kind == HookRef {
		r.mu.Unlock()
		return nil
	}
	r.revision++
	invalidate := r.invalidate
	r.mu.Unlock()
	if invalidate != nil {
		invalidate()
	}
	return nil
}

// Local reads one render-local cell of a component, creating it on the first
// use in this render. The initial value is init when the caller passed one
// (hasInit), else the hook's JSON literal init. A write from the same render
// wins: the cell is only created once.
//
// The cell lives until the outermost frame of the build ends. Reading or
// writing one outside a render (an event handler, an effect) is an error: the
// value a `let` held belongs to the render that produced the handler, not to
// the handler's own frame.
func (r *Runtime) Local(component string, slot int, init any, hasInit bool) (any, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	component = r.resolveInstanceLocked(component)
	hook, ok := r.localHookLocked(component, slot)
	if !ok {
		return nil, &Error{Code: CodeLogicCall, Path: component, Detail: fmt.Sprintf("slot %d of component %q is not a render-local cell", slot, component)}
	}
	if r.locals == nil {
		return nil, &Error{Code: CodeLogicCall, Path: component, Detail: fmt.Sprintf("render-local slot %d of component %q only exists while the component renders", slot, component)}
	}
	slots := r.locals[component]
	if slots == nil {
		slots = make(map[int]any)
		r.locals[component] = slots
	}
	if value, exists := slots[slot]; exists {
		return value, nil
	}
	value := hook.Init
	if hasInit {
		value = init
	}
	slots[slot] = cloneCellValue(value)
	return slots[slot], nil
}

// SetLocal writes one render-local cell, creating it on write when this render
// has not read it yet. It never schedules a frame: the cell only matters to the
// render in flight.
func (r *Runtime) SetLocal(component string, slot int, value any) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	component = r.resolveInstanceLocked(component)
	if _, ok := r.localHookLocked(component, slot); !ok {
		return &Error{Code: CodeLogicCall, Path: component, Detail: fmt.Sprintf("slot %d of component %q is not a render-local cell", slot, component)}
	}
	if r.locals == nil {
		return &Error{Code: CodeLogicCall, Path: component, Detail: fmt.Sprintf("render-local slot %d of component %q only exists while the component renders", slot, component)}
	}
	slots := r.locals[component]
	if slots == nil {
		slots = make(map[int]any)
		r.locals[component] = slots
	}
	// A write before the first read makes the hook's init irrelevant: the
	// render never saw it.
	slots[slot] = value
	return nil
}

// cloneCellValue deep-copies the JSON-shaped initial value of a render-local
// cell. Without it, a cell that holds an object would share the hook's init and
// a mutation in one render would be visible in the next, breaking the reset.
func cloneCellValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		copied := make(map[string]any, len(typed))
		for key, item := range typed {
			copied[key] = cloneCellValue(item)
		}
		return copied
	case []any:
		copied := make([]any, len(typed))
		for i, item := range typed {
			copied[i] = cloneCellValue(item)
		}
		return copied
	}
	return value
}

// localHookLocked reports the render-local hook an instance declares in slot.
func (r *Runtime) localHookLocked(instance string, slot int) (Hook, bool) {
	hook, ok := r.hookLocked(instance, slot)
	return hook, ok && hook.IsLocal()
}

// hookLocked is the definition hook behind one instance slot, in either
// direction: an instance resolves to its definition through instanceDef.
func (r *Runtime) hookLocked(instance string, slot int) (Hook, bool) {
	definition, ok := r.ir.Components[r.definitionLocked(instance)]
	if !ok {
		return Hook{}, false
	}
	for _, hook := range definition.Hooks {
		if hook.Slot == slot {
			return hook, true
		}
	}
	return Hook{}, false
}

// definitionLocked is the IR definition of one instance. A plain component name
// that is itself a definition stays compatible even before it was registered.
func (r *Runtime) definitionLocked(instance string) string {
	if definition := r.instanceDef[instance]; definition != "" {
		return definition
	}
	return instance
}

func (r *Runtime) definitionOf(instance string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.definitionLocked(instance)
}

// SetStyle records a dynamic style for one node. The style is validated with
// the same rules as a compiled one, so an unsupported property is an error the
// plugin panel shows instead of a silently ignored look.
func (r *Runtime) SetStyle(node string, raw any) error {
	encoded, err := json.Marshal(raw)
	if err != nil {
		return &Error{Code: CodeStyleValue, Path: node, Detail: err.Error()}
	}
	style := new(Style)
	if err := json.Unmarshal(encoded, style); err != nil {
		wrapped := &Error{Code: CodeStyleProperty, Path: node, Detail: err.Error()}
		r.report(wrapped)
		return wrapped
	}
	r.mu.Lock()
	if existing := r.dynamicStyles[node]; existing != nil {
		existing.merge(style)
	} else {
		r.dynamicStyles[node] = style
	}
	r.revision++
	invalidate := r.invalidate
	r.mu.Unlock()
	if invalidate != nil {
		invalidate()
	}
	return nil
}

// Translate maps static UI copy through the host locale tables.
func (r *Runtime) Translate(text string) string { return r.options.Host.translate(text) }

// OpenURL opens a link in the system browser.
func (r *Runtime) OpenURL(url string) error { return r.options.Host.openURL(url) }

// ReadClipboard reads the host clipboard.
func (r *Runtime) ReadClipboard() string { return r.options.Host.readClipboard() }

// WriteClipboard writes the host clipboard.
func (r *Runtime) WriteClipboard(text string) { r.options.Host.writeClipboard(text) }

// HostCall reaches an internal/dsh protocol method. A compiled settings
// component reports its callbacks as props.* host calls:
//
//	props.edit    payload [fieldID string, value string]  // a field was edited
//	props.save    payload []                              // the form was saved
//	props.discard payload []                              // edits were discarded
//	props.dismiss payload []                              // a toast was dismissed
//
// A host that has no settings document for the plugin answers those four with
// no error, so the plugin's handler finishes instead of failing on a host it
// cannot reach. Any other method without a host answer is an error.
//
// A plugin's ctx.hostCall runs this on a goroutine by default and hands the
// handler a Promise (see Options.SyncHostCalls); this method itself is the
// blocking host side and is safe to call off the UI thread.
func (r *Runtime) HostCall(method string, payload any) (any, error) {
	if r.options.Host.HostCall != nil {
		return r.options.Host.hostCall(method, payload)
	}
	if strings.HasPrefix(method, "props.") {
		return nil, nil
	}
	return r.options.Host.hostCall(method, payload)
}

// WakeHostCall asks for the frame that will resolve a finished host call. A
// LogicHost calls it from the host call's goroutine, so it only touches the
// frame scheduler.
func (r *Runtime) WakeHostCall() {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return
	}
	invalidate := r.invalidate
	wakeFrame := r.options.Host.WakeFrame
	r.mu.Unlock()
	if invalidate != nil {
		invalidate()
	} else if wakeFrame != nil {
		wakeFrame()
	}
}

// PumpHostCalls resolves queued host-call completions on the calling thread.
// Desktop hosts call it from their normal frame loop for every loaded runtime.
func (r *Runtime) PumpHostCalls() {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return
	}
	logic := r.logic
	r.mu.Unlock()
	if pump, ok := logic.(HostCallPump); ok {
		pump.PumpHostCalls()
	}
}

// PendingHostCalls is how many ctx.hostCall promises are still waiting for their
// host result. Tests and the plugin panel use it to tell "still running" from
// "resolved in the frame".
func (r *Runtime) PendingHostCalls() int {
	r.mu.Lock()
	logic := r.logic
	r.mu.Unlock()
	if pump, ok := logic.(HostCallPump); ok {
		return pump.PendingHostCalls()
	}
	return 0
}

// Now is the host clock, so tests drive effects without sleeping.
func (r *Runtime) Now() time.Time { return r.options.Host.now() }

// Log forwards a logic log line to the plugin panel.
func (r *Runtime) Log(message string) {
	r.mu.Lock()
	if len(r.problems) < 32 {
		r.problems = append(r.problems, Problem{Code: "plugin_log", Message: message})
	}
	r.mu.Unlock()
}

// styleFor returns the resolved style of one node: the compiled style with the
// dynamic style on top, the media patches the current window width selects,
// and the interaction state overlaid.
func (r *Runtime) styleFor(nodeID string, states visualState) (*Style, error) {
	node := r.ir.Nodes[nodeID]
	if node == nil {
		return nil, &Error{Code: CodeUnknownNode, Path: nodeID, Detail: "node is not in the document"}
	}
	var combined *Style
	if node.Style != "" {
		if base := r.ir.Styles[node.Style]; base != nil {
			copied := *base
			combined = &copied
		}
	}
	r.mu.Lock()
	dynamic := r.dynamicStyles[nodeID]
	width := r.viewportWidth
	r.mu.Unlock()
	if dynamic != nil {
		if combined == nil {
			combined = &Style{}
		}
		combined.merge(dynamic)
	}
	if combined == nil {
		return nil, nil
	}
	// Patches resolve before states, so a patch's own :hover takes part in the
	// same cascade order as the base style's.
	combined.ApplyMedia(r.ir.Breakpoints, width)
	return combined.Resolved(states), nil
}

// initialized makes sure one occurrence's hooks exist before its first render.
// definition names the IR component that declares them; a state hook whose
// initial value is deferred (initExpr) is evaluated here, once, with the props
// this instance renders with. A failed evaluation is reported and leaves the
// slot null so the component still renders.
func (r *Runtime) initialized(instance, definition string, props map[string]any) {
	r.mu.Lock()
	_, ready := r.state[instance]
	if ready {
		if props != nil {
			r.componentProps[instance] = props
		}
		r.mu.Unlock()
		return
	}
	r.mu.Unlock()

	component := r.ir.Components[definition]
	deferred := make(map[int]any)
	if component != nil && r.logic != nil {
		// ctx.props must be an object even when the host passed none: a
		// compiled initExpr reads properties of it.
		evaluationProps := props
		if evaluationProps == nil {
			evaluationProps = map[string]any{}
		}
		for _, hook := range component.Hooks {
			if hook.Kind != HookState || hook.InitExpr == "" || hook.Init != nil {
				continue
			}
			value, err := r.logic.Call(hook.InitExpr, Call{Component: instance, Definition: definition, Props: evaluationProps})
			if err != nil {
				r.report(err)
				continue
			}
			deferred[hook.Slot] = value
		}
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.state[instance]; ok {
		if props != nil {
			r.componentProps[instance] = props
		}
		return
	}
	slots := make(map[int]any)
	memo := make(map[int]any)
	effects := make(map[int]*effectSlot)
	if component != nil {
		for _, hook := range component.Hooks {
			switch hook.Kind {
			case HookState:
				if value, ok := deferred[hook.Slot]; ok {
					slots[hook.Slot] = value
				} else {
					// A deferred initializer that failed keeps the slot null.
					// Clone the document's JSON so two occurrences never share
					// one mutable initial object.
					slots[hook.Slot] = cloneHookInit(hook.Init)
				}
			case HookRef:
				if hook.Init != nil {
					slots[hook.Slot] = cloneHookInit(hook.Init)
				} else {
					slots[hook.Slot] = map[string]any{}
				}
			case HookMemo:
				memo[hook.Slot] = cloneHookInit(hook.Init)
			case HookLocal:
				// A render-local cell has no instance storage: beginFrame
				// creates the cells and endFrame drops them.
			case HookEffect:
				effects[hook.Slot] = &effectSlot{deps: hook.Deps}
			}
		}
	}
	r.instanceDef[instance] = definition
	if r.instanceLifetimes == nil {
		r.instanceLifetimes = make(map[string]*componentLifetime)
	}
	r.instanceLifetimes[instance] = &componentLifetime{alive: true}
	delete(r.retired, instance)
	r.state[instance] = slots
	r.memo[instance] = memo
	r.effects[instance] = effects
	if props != nil {
		r.componentProps[instance] = props
	}
}

// cloneHookInit deep-copies a hook's compiled initial value. The document owns
// it, and two occurrences of one component must not share the same map or
// slice: a mutation in one would otherwise show up in the other.
func cloneHookInit(value any) any {
	return cloneCellValue(value)
}

// instanceMutationCheck captures the current mount, so a retained VM setter
// cannot write to a later mount at the same render key. Cleanup still runs while
// the captured mount is alive; retireInstance invalidates it afterwards.
func (r *Runtime) instanceMutationCheck(instance string) func() bool {
	r.mu.Lock()
	instance = r.resolveInstanceLocked(instance)
	lifetime := r.instanceLifetimes[instance]
	r.mu.Unlock()
	return func() bool {
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.closed {
			return false
		}
		if lifetime == nil {
			return !r.retired[instance]
		}
		return lifetime.alive && r.instanceLifetimes[instance] == lifetime
	}
}

// propsOf returns the owner props a component occurrence renders with.
func (r *Runtime) propsOf(instance string) map[string]any {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.componentProps[instance]
}

// queueEffects records the effect hooks one occurrence still has to run. A
// component node calls it after the body materialized, with that child's frozen
// scope, so depsExpr sees the child's props and initialized hook cells. The frame
// runs them after the build so an effect never sees a half-built tree.
func (r *Runtime) queueEffects(frame *renderFrame, scope callScope) {
	definition, ok := r.ir.Components[scope.definition]
	if !ok {
		return
	}
	r.mu.Lock()
	slots := r.effects[scope.instance]
	r.mu.Unlock()
	for _, hook := range definition.Hooks {
		if hook.Kind != HookEffect {
			continue
		}
		slot := slots[hook.Slot]
		if hook.DepsExpr != "" {
			deps, err := r.evaluatedDeps(scope, hook)
			if err != nil {
				frame.fail(err)
				continue
			}
			if slot != nil && deps.equal(slot.values) {
				continue
			}
			if slot != nil {
				slot.values = deps
			}
			frame.effects = append(frame.effects, effectRun{key: effectKey(scope.instance, hook.Slot), scope: scope, hook: hook})
			continue
		}
		if slot != nil && slot.running {
			continue
		}
		key := effectKey(scope.instance, hook.Slot)
		if slot != nil && len(hook.Deps) > 0 && len(slot.deps) > 0 {
			if equalStrings(hook.Deps, slot.deps) {
				continue
			}
		}
		frame.effects = append(frame.effects, effectRun{key: key, scope: scope, hook: hook})
		if slot != nil {
			slot.running = true
			slot.deps = append([]string(nil), hook.Deps...)
		}
	}
}

func effectKey(component string, slot int) string {
	return fmt.Sprintf("%s#%d", component, slot)
}

// runEffect runs one queued effect body, then records the cleanup it registered.
func (r *Runtime) runEffect(run effectRun) {
	if r.logic == nil {
		return
	}
	if run.hook.DepsExpr != "" {
		if err := r.logic.RunCleanup(run.key); err != nil {
			r.report(err)
			return
		}
	}
	_, err := r.logic.Call(run.hook.EffectFunc(), run.scope.call(run.key))
	if err != nil {
		r.report(err)
	}
}

func (r *Runtime) effectKeys(component string) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.effectKeysLocked(component)
}

func (r *Runtime) effectKeysLocked(instance string) []string {
	definition, ok := r.ir.Components[r.definitionLocked(instance)]
	if !ok {
		return nil
	}
	keys := make([]string, 0, len(definition.Hooks))
	for _, hook := range definition.Hooks {
		if hook.Kind == HookEffect {
			keys = append(keys, effectKey(instance, hook.Slot))
		}
	}
	return keys
}

func equalStrings(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}

// retireInstances drops a set of unmounted occurrences deepest first, so a
// nested component's refs and effects go before its parent's.
func (r *Runtime) retireInstances(instances []string) {
	if len(instances) == 0 {
		return
	}
	seen := make(map[string]bool, len(instances))
	unique := instances[:0]
	for _, instance := range instances {
		if instance == "" || seen[instance] {
			continue
		}
		seen[instance] = true
		unique = append(unique, instance)
	}
	sort.Slice(unique, func(i, j int) bool { return len(unique[i]) > len(unique[j]) })
	for _, instance := range unique {
		r.retireInstance(instance)
	}
}

// retireInstance unmounts one component occurrence. Callback refs run with null
// and effect cleanups run while the occurrence's state is still readable, then
// that state is deleted and the occurrence is marked retired. A late setState or
// native timer callback can no longer recreate it; a fresh mount of the same key
// clears the mark.
func (r *Runtime) retireInstance(instance string) {
	if instance == "" {
		return
	}
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return
	}
	if _, live := r.instanceDef[instance]; !live {
		r.mu.Unlock()
		return
	}
	refs := make([]*refSlot, 0)
	order := r.refOrder[:0]
	for _, tableKey := range r.refOrder {
		slot := r.refs[tableKey]
		if slot == nil {
			continue
		}
		if slot.instance != instance {
			order = append(order, tableKey)
			continue
		}
		slot.mounted, slot.bound = false, false
		delete(r.refs, tableKey)
		refs = append(refs, slot)
	}
	r.refOrder = order
	// A ref may have been registered but dropped from the order by an earlier
	// partial settle; catch it by instance as well.
	for tableKey, slot := range r.refs {
		if slot.instance != instance {
			continue
		}
		slot.mounted, slot.bound = false, false
		delete(r.refs, tableKey)
		refs = append(refs, slot)
	}
	keys := r.effectKeysLocked(instance)
	r.mu.Unlock()
	for i := len(refs) - 1; i >= 0; i-- {
		r.runRefCallback(refs[i], false)
	}
	r.mu.Lock()
	logic := r.logic
	r.mu.Unlock()
	for _, key := range keys {
		if logic != nil {
			_ = logic.RunCleanup(key)
		}
	}
	r.retireNativeInstance(instance)
	r.mu.Lock()
	delete(r.state, instance)
	delete(r.memo, instance)
	delete(r.effects, instance)
	delete(r.componentProps, instance)
	delete(r.locals, instance)
	delete(r.instanceDef, instance)
	if lifetime := r.instanceLifetimes[instance]; lifetime != nil {
		lifetime.alive = false
	}
	delete(r.instanceLifetimes, instance)
	r.retired[instance] = true
	r.mu.Unlock()
}

// retireNativeInstance removes the document/window listeners and native timers
// one occurrence installed, so an unmounted component cannot keep reacting in a
// window where its controls are gone. The goja native DOM is per plugin VM, so
// the owner tags are the instance key.
func (r *Runtime) retireNativeInstance(instance string) {
	logic := r.logic
	host, ok := logic.(*gojaHost)
	if !ok || host == nil {
		return
	}
	host.mu.Lock()
	defer host.mu.Unlock()
	// Ref and effect cleanup have finished; release only this occurrence's
	// native callable projections before its state lifetime is discarded.
	delete(host.ownerProjections, instance)
	dom := host.nativeDOM
	if dom == nil {
		return
	}
	if len(dom.listeners) > 0 {
		kept := make([]*nativeDOMListener, 0, len(dom.listeners))
		for _, listener := range dom.listeners {
			if listener.owner != instance {
				kept = append(kept, listener)
			}
		}
		dom.listeners = kept
	}
	for id, timer := range dom.timerEntries {
		if timer.owner == instance {
			delete(dom.timerEntries, id)
		}
	}
	if dom.owner == instance {
		dom.owner = ""
	}
}

// primitiveStateFor returns scratch state of one primitive instance.
func (r *Runtime) primitiveStateFor(key string) map[string]any {
	r.mu.Lock()
	defer r.mu.Unlock()
	values, ok := r.primitiveState[key]
	if !ok {
		values = make(map[string]any)
		r.primitiveState[key] = values
	}
	return values
}

// inputValue returns the current text of one input control.
func (r *Runtime) inputValue(key string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.inputs[key]
}

// setInputValue records an edited input value.
func (r *Runtime) setInputValue(key, value string) {
	r.mu.Lock()
	r.inputs[key] = value
	r.revision++
	r.mu.Unlock()
}

// noteMissingIcon records artwork the resolver did not serve, for the coverage
// report.
func (r *Runtime) noteMissingIcon(name string) {
	r.mu.Lock()
	r.missingIcons[name] = true
	r.mu.Unlock()
}

// ProblemsText is the banner text shown above the plugin UI.
func (r *Runtime) ProblemsText() string {
	problems := r.Problems()
	if len(problems) == 0 {
		return ""
	}
	lines := make([]string, 0, len(problems))
	for _, problem := range problems {
		lines = append(lines, problem.String())
	}
	return strings.Join(lines, "\n")
}
