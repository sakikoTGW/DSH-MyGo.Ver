package nativeplugin

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"dsh-mygo/internal/plugins/shared/slotsapi"
	"github.com/dop251/goja"
)

// UiSessionSnapshot contains only Host-owned facts; plugin interactions and
// binding-derived hooks remain owned by their registrations.
type UiSessionSnapshot struct {
	Pending      map[string]map[string]any
	Status       map[string]map[string]any
	ReadingReady bool
}

type UiSessionOptions struct {
	Snapshot    func() UiSessionSnapshot
	PrepareMark func(string, bool) (func(context.Context) (any, error), error)
	ApplyMark   func(any)
	Access      func(string, string) bool
}

// UiSessionService joins Session bindings and domain-owned Client contributions.
// One instance is shared by every native plugin VM of the owning desktop.
type UiSessionService struct {
	options          UiSessionOptions
	mu               sync.Mutex
	next             uint64
	listeners        map[uint64]func()
	domains          []*uiSessionDomain
	providers        []*uiSessionProvider
	providerRevision uint64
	vms              map[*ServiceBinding]*uiSessionVM
}
type uiSessionDomain struct {
	owner      *uiSessionVM
	precedence goja.Callable
	entries    []*uiSessionPending
	active     bool
}
type uiSessionPending struct {
	key, id, token string
	rank           float64
	value          goja.Value
	delegate       goja.Callable
	active         bool
	owner          *uiSessionVM
}
type uiSessionProvider struct {
	owner               *uiSessionVM
	resolve             goja.Callable
	hooks, keyed, props []string
	active              bool
	resolutions         map[*sessionGeneration]*uiSessionResolution
}
type uiSessionResolution struct {
	binding       *goja.Object
	value         *goja.Object
	stop          func()
	subscriptions []func()
}
type uiSessionVM struct {
	service         *UiSessionService
	binding         *ServiceBinding
	face            *goja.Object
	status          *goja.Object
	pending         *goja.Object
	changed         goja.Callable
	sources         map[*sessionGeneration]*goja.Object
	absent          *goja.Object
	current         *goja.Object
	areas           map[string]*sessionAreaRecord
	readers         map[*sessionGeneration]*uiSessionReader
	accessSources   map[uiSessionAccessKey]*goja.Object
	standards       map[*sessionGeneration]uiSessionStandard
	pendingCopies   map[*uiSessionPending]goja.Value
	domainCounter   uint64
	providerCounter uint64
	view            *sessionReference
	closed          bool
}
type uiSessionStatusFace struct{ service *UiSessionService }

func NewUiSessionService(options UiSessionOptions) *UiSessionService {
	return &UiSessionService{options: options, listeners: map[uint64]func(){}, vms: map[*ServiceBinding]*uiSessionVM{}}
}
func (s *UiSessionService) StatusFace() NativeServiceFace { return &uiSessionStatusFace{s} }
func (s *UiSessionService) Notify() {
	s.mu.Lock()
	listeners := make([]func(), 0, len(s.listeners))
	for _, listener := range s.listeners {
		listeners = append(listeners, listener)
	}
	s.mu.Unlock()
	for _, listener := range listeners {
		listener()
	}
}
func (s *UiSessionService) subscribe(listener func()) func() {
	s.mu.Lock()
	s.next++
	id := s.next
	s.listeners[id] = listener
	s.mu.Unlock()
	return func() { s.mu.Lock(); delete(s.listeners, id); s.mu.Unlock() }
}
func (s *UiSessionService) snapshot() UiSessionSnapshot {
	if s.options.Snapshot != nil {
		return s.options.Snapshot()
	}
	return UiSessionSnapshot{}
}
func (s *UiSessionService) BindNativeService(binding *ServiceBinding) any { return s.vm(binding).face }
func (s *uiSessionStatusFace) BindNativeService(binding *ServiceBinding) any {
	return s.service.vm(binding).status
}
func (s *UiSessionService) vm(binding *ServiceBinding) *uiSessionVM {
	s.mu.Lock()
	owner := s.vms[binding]
	if owner == nil {
		for _, candidate := range s.vms {
			if candidate.binding.host == binding.host {
				owner = candidate
				break
			}
		}
	}
	s.mu.Unlock()
	if owner != nil {
		return owner
	}
	owner = &uiSessionVM{service: s, binding: binding, sources: map[*sessionGeneration]*goja.Object{}}
	owner.build()
	s.mu.Lock()
	s.vms[binding] = owner
	s.mu.Unlock()
	cleanup := func() { owner.dispose() }
	binding.OnDispose(cleanup)
	return owner
}
func (u *uiSessionVM) fail(message string) { panic(u.binding.vm.NewTypeError(message)) }
func (u *uiSessionVM) notify() {
	u.service.Notify()
	if u.binding.host.api != nil {
		if wake, ok := u.binding.host.api.(HostCallWaker); ok {
			wake.WakeHostCall()
		}
	}
}
func (u *uiSessionVM) effect(cleanup func()) func() {
	var once sync.Once
	dispose := func() { once.Do(cleanup) }
	u.binding.host.applyEffects = append(u.binding.host.applyEffects, func(goja.Value, ...goja.Value) (goja.Value, error) { dispose(); return goja.Undefined(), nil })
	return dispose
}
func (u *uiSessionVM) build() {
	b, vm := u.binding, u.binding.vm
	host := vm.NewObject()
	_ = host.Set("snapshot", func() goja.Value { return u.snapshotValue() })
	_ = host.Set("subscribe", func(call goja.FunctionCall) goja.Value {
		listener, ok := goja.AssertFunction(call.Argument(0))
		if !ok {
			u.fail("uiSession.subscribe requires a listener")
		}
		return vm.ToValue(b.Observe(u.service.subscribe, func() { _, _ = listener(goja.Undefined()) }))
	})
	_ = host.Set("mark", func(call goja.FunctionCall) goja.Value {
		if u.service.options.PrepareMark == nil {
			panic(vm.NewGoError(errors.New("Session reading is unavailable")))
		}
		work, err := u.service.options.PrepareMark(call.Argument(0).String(), call.Argument(1).ToBoolean())
		if err != nil {
			p, _, reject := vm.NewPromise()
			_ = reject(vm.NewGoError(err))
			return vm.ToValue(p)
		}
		return vm.ToValue(b.Async(work, func(value any, err error) {
			if err == nil {
				if u.service.options.ApplyMark != nil {
					u.service.options.ApplyMark(value)
				}
				u.notify()
			}
		}))
	})
	_ = host.Set("access", func(id, action string) bool {
		if u.service.options.Access != nil {
			return u.service.options.Access(id, action)
		}
		return true
	})
	_ = host.Set("effect", func(call goja.FunctionCall) goja.Value {
		cleanup, ok := goja.AssertFunction(call.Argument(0))
		if !ok {
			u.fail("uiSession effect cleanup must be callable")
		}
		return vm.ToValue(u.effect(func() { _, _ = cleanup(goja.Undefined()) }))
	})
	value, err := vm.RunString(uiSessionSourcesJS)
	if err != nil {
		panic(vm.NewGoError(err))
	}
	factory, _ := goja.AssertFunction(value)
	built, err := factory(goja.Undefined(), host)
	if err != nil {
		panic(vm.NewGoError(err))
	}
	u.face = built.ToObject(vm)
	u.status = u.face.Get("sessionStatus").ToObject(vm)
	u.pending = u.face.Get("pendingInteractions").ToObject(vm)
	_ = u.face.Set("provide", u.provide)
	_ = u.face.Set("registerPendingInteraction", u.registerPending)
	_ = u.face.Set("bindingSource", u.bindingSource)
	adapter := vm.NewObject()
	u.installAdapter(adapter)
	_ = adapter.Set("resolve", u.bindingSource)
	_ = u.face.Set("adapter", adapter)
	_ = u.face.Set("__nativeBinding", func(id string) goja.Value {
		generation := u.viewGeneration(id)
		if generation == nil {
			return goja.Undefined()
		}
		return generation.binding
	})
}

// snapshotValue preserves a contributing VM's exact pending object. Other VMs
// receive the same domain identity and JSON-compatible presentation fields.
func (u *uiSessionVM) snapshotValue() goja.Value {
	vm := u.binding.vm
	snapshot := u.service.snapshot()
	selected := map[string]*uiSessionPending{}
	u.service.mu.Lock()
	domains := append([]*uiSessionDomain(nil), u.service.domains...)
	u.service.mu.Unlock()
	for _, domain := range domains {
		if !domain.active {
			continue
		}
		for _, entry := range domain.entries {
			if !entry.active {
				continue
			}
			if previous := selected[entry.id]; previous == nil || entry.rank >= previous.rank {
				selected[entry.id] = entry
			}
		}
	}
	pending := vm.NewObject()
	if u.pendingCopies == nil {
		u.pendingCopies = map[*uiSessionPending]goja.Value{}
	}
	for id, entry := range selected {
		if entry.owner == u {
			_ = pending.Set(id, entry.value)
		} else {
			value := u.pendingCopies[entry]
			if value == nil {
				value = uiSessionCopy(entry.owner, u, entry.value)
				u.pendingCopies[entry] = value
			}
			_ = pending.Set(id, value)
		}
	}
	object := vm.NewObject()
	_ = object.Set("pending", pending)
	_ = object.Set("nativePending", snapshot.Pending)
	_ = object.Set("status", snapshot.Status)
	_ = object.Set("readingReady", snapshot.ReadingReady)
	return object
}
func (u *uiSessionVM) registerPending(call goja.FunctionCall) goja.Value {
	vm := u.binding.vm
	precedence, ok := goja.AssertFunction(call.Argument(0))
	if !ok {
		u.fail("registerPendingInteraction needs precedence")
	}
	domain := &uiSessionDomain{owner: u, precedence: precedence, active: true}
	u.service.mu.Lock()
	u.service.domains = append(u.service.domains, domain)
	u.service.mu.Unlock()
	u.effect(func() {
		if !domain.active {
			return
		}
		domain.active = false
		delegates := []goja.Callable{}
		for _, entry := range domain.entries {
			if entry.active {
				entry.active = false
				delegates = append(delegates, entry.delegate)
			}
		}
		domain.entries = nil
		u.notify()
		for _, delegate := range delegates {
			if delegate != nil {
				_, _ = delegate(goja.Undefined())
			}
		}
	})
	return vm.ToValue(func(publish goja.FunctionCall) goja.Value {
		if !domain.active {
			u.fail("pending interaction publisher is disposed")
		}
		interaction := sessionsObject(vm, publish.Argument(0))
		if interaction == nil {
			u.fail("pending interaction requires an object")
		}
		key, id := sessionsStringMember(interaction, "key"), sessionsStringMember(interaction, "sessionId")
		if key == "" || id == "" {
			u.fail("pending interaction requires key and sessionId")
		}
		for _, existing := range domain.entries {
			if existing.active && existing.key == key {
				u.fail("ui-session: duplicate pending interaction key '" + key + "'")
			}
		}
		delegate, ok := goja.AssertFunction(publish.Argument(1))
		if !ok {
			u.fail("pending interaction requires teardown delegation")
		}
		rank, err := precedence(goja.Undefined(), interaction)
		if err != nil {
			panic(err)
		}
		entry := &uiSessionPending{key: key, id: id, rank: rank.ToFloat(), value: interaction, delegate: delegate, active: true, owner: u}
		domain.entries = append(domain.entries, entry)
		u.notify()
		return vm.ToValue(func() {
			if entry.active {
				entry.active = false
				u.notify()
			}
		})
	})
}
func uiSessionRoster(vm *goja.Runtime, value goja.Value) []string {
	if !sessionsPresent(value) {
		return nil
	}
	object := value.ToObject(vm)
	length := object.Get("length").ToInteger()
	result := make([]string, 0, length)
	for index := int64(0); index < length; index++ {
		name := strings.TrimSpace(object.Get(fmt.Sprint(index)).String())
		if name == "" {
			panic(vm.NewTypeError("uiSession roster contains an empty name"))
		}
		result = append(result, name)
	}
	return result
}
func (u *uiSessionVM) provide(call goja.FunctionCall) goja.Value {
	vm := u.binding.vm
	descriptor := sessionsObject(vm, call.Argument(0))
	if descriptor == nil {
		u.fail("uiSession.provide requires a descriptor")
	}
	resolve, ok := goja.AssertFunction(descriptor.Get("resolve"))
	if !ok {
		u.fail("uiSession.provide requires resolve")
	}
	provider := &uiSessionProvider{owner: u, resolve: resolve, hooks: uiSessionRoster(vm, descriptor.Get("hooks")), keyed: uiSessionRoster(vm, descriptor.Get("keyedHooks")), props: uiSessionRoster(vm, descriptor.Get("props")), active: true, resolutions: map[*sessionGeneration]*uiSessionResolution{}}
	incoming := map[string]bool{}
	for _, name := range provider.hooks {
		incoming["use"+uiSessionCap(name)] = true
	}
	for _, name := range provider.keyed {
		incoming["use"+uiSessionCap(name)] = true
	}
	for _, name := range provider.props {
		incoming[name] = true
	}
	u.service.mu.Lock()
	existing := append([]*uiSessionProvider(nil), u.service.providers...)
	u.service.mu.Unlock()
	reserved := map[string]bool{"sessionId": true, "useSession": true, "useProjection": true, "useAccess": true}
	for key := range incoming {
		if reserved[key] {
			u.fail("ui-session: reserved Session scope prop '" + key + "'")
		}
	}
	for _, other := range existing {
		if !other.active {
			continue
		}
		keys := append(append(append([]string{}, other.props...), uiSessionHookNames(other.hooks)...), uiSessionHookNames(other.keyed)...)
		for _, key := range keys {
			if incoming[key] {
				u.fail("ui-session: duplicate Session scope prop '" + key + "'")
			}
		}
	}
	u.service.mu.Lock()
	u.service.providers = append(u.service.providers, provider)
	u.service.providerRevision++
	u.service.mu.Unlock()
	dispose := u.effect(func() {
		if !provider.active {
			return
		}
		provider.active = false
		u.service.mu.Lock()
		u.service.providerRevision++
		u.service.mu.Unlock()
		for _, resolution := range provider.resolutions {
			if resolution.stop != nil {
				resolution.stop()
			}
			for _, off := range resolution.subscriptions {
				off()
			}
		}
		provider.resolutions = map[*sessionGeneration]*uiSessionResolution{}
		u.notify()
	})
	u.notify()
	return vm.ToValue(dispose)
}
func uiSessionCap(name string) string {
	if name == "" {
		return name
	}
	return strings.ToUpper(name[:1]) + name[1:]
}
func uiSessionHookNames(names []string) []string {
	result := make([]string, len(names))
	for index, name := range names {
		result[index] = "use" + uiSessionCap(name)
	}
	return result
}
func (u *uiSessionVM) dispose() {
	if u.closed {
		return
	}
	u.closed = true
	if u.view != nil {
		u.view.release(nil)
		u.view = nil
	}
	u.service.mu.Lock()
	delete(u.service.vms, u.binding)
	u.service.mu.Unlock()
}

const uiSessionSourcesJS = `(function(host){
 const listeners=new Set();let pending=new Map(),nativePending=new Map(),statuses=new Map(),readingReady=false;
 const notify=()=>{let failure;for(const listener of [...listeners]){try{listener()}catch(error){failure=failure||error}}if(failure)throw failure};
 const sameMap=(a,b)=>a.size===b.size&&[...a].every(([key,value])=>b.get(key)===value);
 const refresh=()=>{const state=host.snapshot(),nextNative=new Map(Object.entries(state.nativePending||{}));
  for(const [id,value]of nextNative){const old=nativePending.get(id);if(old&&JSON.stringify(old)===JSON.stringify(value))nextNative.set(id,old)}
  nativePending=nextNative;const nextPending=new Map(nativePending);for(const[id,value]of Object.entries(state.pending||{}))nextPending.set(id,value);
  if(!sameMap(pending,nextPending))pending=nextPending;
  const next=new Map();for(const[id,value]of Object.entries(state.status||{})){const previous=statuses.get(id);const row={running:value.running==null?undefined:value.running,pendingInteraction:pending.get(id),completionUnread:!!value.completionUnread,completionFailed:!!value.completionFailed};next.set(id,previous&&Object.keys(row).every(key=>previous[key]===row[key])?previous:row)}
  if(!sameMap(statuses,next))statuses=next;readingReady=!!state.readingReady;
 };
 const subscribe=listener=>{listeners.add(listener);return()=>listeners.delete(listener)};
 host.subscribe(()=>{const p=pending,s=statuses,r=readingReady;refresh();if(p!==pending||s!==statuses||r!==readingReady)notify()});refresh();
 const source=get=>({getSnapshot:()=>{refresh();return get()},subscribe});
 const status=source(()=>statuses);status.readingReady=source(()=>readingReady);status.mark=(id,unread)=>host.mark(id,unread);
 const face={pendingInteractions:source(()=>pending),sessionStatus:status};
 face.whenAccess=(id,action,callback)=>{let granted=false,cleanup,disposed=false;
  const update=()=>{const next=!!host.access(id,action);if(next===granted)return;granted=next;if(cleanup){const current=cleanup;cleanup=undefined;current()}if(next){const value=callback();if(typeof value==='function')cleanup=value;else if(value&&typeof value.then==='function')value.then(fn=>{if(typeof fn==='function'){if(disposed||!granted)fn();else cleanup=fn}})}};
  const off=subscribe(update);update();return host.effect(()=>{disposed=true;off();if(cleanup){const current=cleanup;cleanup=undefined;current()}})
 };return face;
})`

// NativeUiSessionSeat supplies standard props without adding fields to Runtime.
type NativeUiSessionSeat interface {
	UiSessionSeat(*ServiceBinding, string, bool) (map[string]any, error)
}

func (r *Runtime) uiSessionSeatProps(contribution SlotContribution, props map[string]any) map[string]any {
	if additions, ok := r.areaSeatProps(contribution, props); ok {
		return additions
	}
	service, ok := r.hostService("uiSession")
	if !ok {
		return props
	}
	provider, ok := service.(NativeUiSessionSeat)
	if !ok {
		return props
	}
	host, ok := r.logic.(*gojaHost)
	if !ok {
		return props
	}
	binding := host.bindingFor(service)
	if binding == nil {
		return props
	}
	id, _ := props["sessionId"].(string)
	var additions map[string]any
	var err error
	_ = binding.Call(func() { additions, err = provider.UiSessionSeat(binding, id, contribution.Scope == slotsapi.ScopeRoot) })
	if err != nil {
		return props
	}
	merged := make(map[string]any, len(props)+len(additions))
	for key, value := range props {
		merged[key] = value
	}
	for key, value := range additions {
		merged[key] = value
	}
	return merged
}
