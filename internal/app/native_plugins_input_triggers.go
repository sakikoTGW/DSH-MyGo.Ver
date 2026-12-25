package app

import (
	"fmt"
	"log"
	"sort"
	"strings"
	"sync"

	"dsh-mygo/internal/plugins/nativeplugin"
	"github.com/dop251/goja"
)

// nativeInputTriggersService owns registrations across the desktop's plugin VMs.
// Each callback remains on its registering VM's execution lane.
type nativeInputTriggersService struct {
	mu          sync.Mutex
	sources     []*nativeInputTriggerSource
	controllers map[*nativeInputTriggerController]struct{}
	next        uint64
	revision    uint64
}

type nativeInputTriggerSource struct {
	service        *nativeInputTriggersService
	binding        *nativeplugin.ServiceBinding
	object         *goja.Object
	trigger        byte
	name           string
	order          float64
	showGroupTitle bool
	sequence       uint64
	candidates     goja.Callable
	onPick         goja.Callable
	openReference  goja.Callable
	matchSpace     goja.Callable
	matchEnter     goja.Callable
	matchClaim     goja.Callable
	header         goja.Callable
	lexicon        goja.Callable
	warm           goja.Callable
	codec          *nativeInputTriggerCodec
	disposed       chan struct{}
	active         bool
}

type nativeInputTriggerCodec struct {
	object        *goja.Object
	clipboardText goja.Callable
	serialize     goja.Callable
}

// nativeInputTriggerCrumb is one header crumb a source publishes for its menu
// (ui-input-trigger/src/types.ts:79-101).
type nativeInputTriggerCrumb struct {
	label, value string
	current      bool
}

type nativeInputTriggerCandidate struct {
	name, label, description, icon, hint, section, value string
	drill                                                bool
	original                                             goja.Value
}

func (a *desktop) nativeInputTriggersFace() *nativeInputTriggersService {
	if a.nativePlugins.InputTriggers == nil {
		a.nativePlugins.InputTriggers = &nativeInputTriggersService{}
	}
	return a.nativePlugins.InputTriggers
}

// BindNativeService exposes the official registerSource face, retaining functions
// instead of exporting the source through a JSON map.
func (s *nativeInputTriggersService) BindNativeService(binding *nativeplugin.ServiceBinding) any {
	vm := binding.VM()
	face := vm.NewObject()
	_ = face.Set("registerSource", func(call goja.FunctionCall) goja.Value {
		value := call.Argument(0)
		object, ok := value.(*goja.Object)
		if !ok {
			panic(vm.NewTypeError("inputTriggers.registerSource requires a source object"))
		}
		trigger, name := nativeTriggerString(object.Get("trigger")), nativeTriggerString(object.Get("name"))
		if trigger != "/" && trigger != "@" || strings.TrimSpace(name) == "" {
			panic(vm.NewTypeError("inputTriggers.registerSource requires trigger '/' or '@' and a source name"))
		}
		candidates, candidatesOK := goja.AssertFunction(object.Get("candidates"))
		onPick, pickOK := goja.AssertFunction(object.Get("onPick"))
		if !candidatesOK || !pickOK {
			panic(vm.NewTypeError("inputTriggers.registerSource requires candidates and onPick callbacks"))
		}
		source := &nativeInputTriggerSource{
			service: s, binding: binding, object: object, trigger: trigger[0], name: name,
			showGroupTitle: true, candidates: candidates, onPick: onPick,
		}
		if order := object.Get("order"); nativeTriggerPresent(order) {
			source.order = order.ToFloat()
		}
		if title := object.Get("showGroupTitle"); nativeTriggerPresent(title) {
			source.showGroupTitle = title.ToBoolean()
		}
		source.warm, _ = goja.AssertFunction(object.Get("warm"))
		source.openReference, _ = goja.AssertFunction(object.Get("openReference"))
		source.matchSpace, _ = goja.AssertFunction(object.Get("matchSpace"))
		source.matchEnter, _ = goja.AssertFunction(object.Get("matchEnter"))
		source.matchClaim, _ = goja.AssertFunction(object.Get("matchClaim"))
		source.header, _ = goja.AssertFunction(object.Get("header"))
		source.lexicon, _ = goja.AssertFunction(object.Get("lexicon"))
		if value := object.Get("codec"); nativeTriggerPresent(value) {
			codec, ok := value.(*goja.Object)
			if !ok {
				panic(vm.NewTypeError("input trigger reference codec requires clipboardText and serialize callbacks"))
			}
			clipboardText, clipboardOK := goja.AssertFunction(codec.Get("clipboardText"))
			serialize, serializeOK := goja.AssertFunction(codec.Get("serialize"))
			if !clipboardOK || !serializeOK {
				panic(vm.NewTypeError("input trigger reference codec requires clipboardText and serialize callbacks"))
			}
			source.codec = &nativeInputTriggerCodec{object: codec, clipboardText: clipboardText, serialize: serialize}
		}
		dispose, err := s.register(source)
		if err != nil {
			panic(vm.NewGoError(err))
		}
		binding.OwnRegistration(dispose)
		return vm.ToValue(dispose)
	})
	return face
}

func nativeTriggerPresent(value goja.Value) bool {
	return value != nil && !goja.IsUndefined(value) && !goja.IsNull(value)
}

func nativeTriggerString(value goja.Value) string {
	if !nativeTriggerPresent(value) {
		return ""
	}
	return value.String()
}

func (s *nativeInputTriggersService) register(source *nativeInputTriggerSource) (func(), error) {
	s.mu.Lock()
	for _, existing := range s.sources {
		if existing.trigger == source.trigger && existing.name == source.name {
			s.mu.Unlock()
			return nil, fmt.Errorf("slash source %q is already registered", string(source.trigger)+source.name)
		}
	}
	s.next++
	s.revision++
	source.sequence, source.active = s.next, true
	source.disposed = make(chan struct{})
	s.sources = append(s.sources, source)
	controllers := s.controllersLocked()
	s.mu.Unlock()
	for _, controller := range controllers {
		controller.sourceAdded(source)
	}
	var once sync.Once
	return func() {
		once.Do(func() {
			s.mu.Lock()
			source.active = false
			s.revision++
			close(source.disposed)
			for index, existing := range s.sources {
				if existing == source {
					s.sources = append(s.sources[:index], s.sources[index+1:]...)
					break
				}
			}
			controllers := s.controllersLocked()
			s.mu.Unlock()
			for _, controller := range controllers {
				controller.sourceRemoved(source)
			}
		})
	}, nil
}

// catalogRevision tells the decoration pass when registrations changed so it
// re-reads lexicons without polling them every frame.
func (s *nativeInputTriggersService) catalogRevision() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.revision
}

func (s *nativeInputTriggersService) controllersLocked() []*nativeInputTriggerController {
	controllers := make([]*nativeInputTriggerController, 0, len(s.controllers))
	for controller := range s.controllers {
		controllers = append(controllers, controller)
	}
	return controllers
}

func (s *nativeInputTriggersService) roster(trigger byte) []*nativeInputTriggerSource {
	s.mu.Lock()
	defer s.mu.Unlock()
	sources := make([]*nativeInputTriggerSource, 0, len(s.sources))
	for _, source := range s.sources {
		if source.active && source.trigger == trigger {
			sources = append(sources, source)
		}
	}
	sort.SliceStable(sources, func(i, j int) bool { return sources[i].order < sources[j].order })
	return sources
}

// all returns every active source in registration order, as the official
// enter adjudication walks roster.all (controller.ts:386-397).
func (s *nativeInputTriggersService) all() []*nativeInputTriggerSource {
	s.mu.Lock()
	defer s.mu.Unlock()
	sources := make([]*nativeInputTriggerSource, 0, len(s.sources))
	for _, source := range s.sources {
		if source.active {
			sources = append(sources, source)
		}
	}
	return sources
}

func (s *nativeInputTriggerSource) current() bool {
	s.service.mu.Lock()
	defer s.service.mu.Unlock()
	return s.active
}

func (s *nativeInputTriggerSource) prewarm(session string) {
	if s.warm == nil || !s.current() {
		return
	}
	var callbackErr error
	err := s.binding.Call(func() {
		_, callbackErr = s.warm(s.object, s.binding.VM().ToValue(map[string]any{"sessionId": session}))
	})
	if err != nil {
		callbackErr = err
	}
	if callbackErr != nil {
		log.Printf("[ui-input-trigger] source %q warm failed: %v", s.name, callbackErr)
	}
}

// fetch installs both Promise continuations before leaving the serialized VM
// lane; a slow source never holds up another source or the editor.
func (s *nativeInputTriggerSource) fetch(session string, hit inputTriggerHit, leading, drilled bool, signal *nativeplugin.LifetimeSignal, complete func([]nativeInputTriggerCandidate, error)) {
	if !s.current() {
		complete(nil, fmt.Errorf("source disposed"))
		return
	}
	err := s.binding.Call(func() {
		vm := s.binding.VM()
		position := "inline"
		if leading {
			position = "leading"
		}
		request := vm.NewObject()
		_ = request.Set("query", hit.query)
		_ = request.Set("quoted", hit.quoted)
		_ = request.Set("position", position)
		_ = request.Set("drilled", drilled)
		_ = request.Set("signal", signal.BindNativeService(s.binding))
		value, err := s.candidates(s.object, vm.ToValue(map[string]any{"sessionId": session}), request)
		if err != nil {
			complete(nil, err)
			return
		}
		settle := func(value goja.Value) {
			items, err := nativeTriggerCandidates(vm, value)
			complete(items, err)
		}
		if nativeTriggerPresent(value) {
			object := value.ToObject(vm)
			if then, ok := goja.AssertFunction(object.Get("then")); ok {
				_, err := then(object, vm.ToValue(func(call goja.FunctionCall) goja.Value {
					settle(call.Argument(0))
					return goja.Undefined()
				}), vm.ToValue(func(call goja.FunctionCall) goja.Value {
					complete(nil, fmt.Errorf("%s", call.Argument(0).String()))
					return goja.Undefined()
				}))
				if err != nil {
					complete(nil, err)
				}
				return
			}
		}
		settle(value)
	})
	if err != nil {
		complete(nil, err)
	}
}

func nativeTriggerCandidates(vm *goja.Runtime, value goja.Value) ([]nativeInputTriggerCandidate, error) {
	object, ok := value.(*goja.Object)
	if !ok || object.ClassName() != "Array" {
		return nil, fmt.Errorf("candidates must resolve to an array")
	}
	items := make([]nativeInputTriggerCandidate, 0, object.Get("length").ToInteger())
	for index, length := int64(0), object.Get("length").ToInteger(); index < length; index++ {
		raw := object.Get(fmt.Sprint(index))
		candidate, ok := raw.(*goja.Object)
		if !ok || nativeTriggerString(candidate.Get("name")) == "" {
			return nil, fmt.Errorf("candidate %d requires a name", index)
		}
		items = append(items, nativeInputTriggerCandidate{
			name: nativeTriggerString(candidate.Get("name")), label: nativeTriggerString(candidate.Get("label")),
			description: nativeTriggerString(candidate.Get("description")), icon: nativeTriggerString(candidate.Get("icon")),
			hint: nativeTriggerString(candidate.Get("hint")), section: nativeTriggerString(candidate.Get("section")),
			value: nativeTriggerString(candidate.Get("value")), drill: nativeTriggerPresent(candidate.Get("drill")) && candidate.Get("drill").ToBoolean(),
			original: raw,
		})
	}
	return items, nil
}

// headerCrumbs polls one source's header hook synchronously, as the official
// controller refreshes headers on every hit (controller.ts:617-637).
func (s *nativeInputTriggerSource) headerCrumbs(session string, hit inputTriggerHit, leading, drilled bool) []nativeInputTriggerCrumb {
	if s.header == nil || !s.current() {
		return nil
	}
	var crumbs []nativeInputTriggerCrumb
	var callbackErr error
	err := s.binding.Call(func() {
		vm := s.binding.VM()
		position := "inline"
		if leading {
			position = "leading"
		}
		value, callErr := s.header(s.object,
			vm.ToValue(map[string]any{"sessionId": session}),
			vm.ToValue(map[string]any{"query": hit.query, "quoted": hit.quoted, "position": position, "drilled": drilled}))
		if callErr != nil {
			callbackErr = callErr
			return
		}
		crumbs, callbackErr = nativeTriggerCrumbs(vm, value)
	})
	if err != nil {
		callbackErr = err
	}
	if callbackErr != nil {
		log.Printf("[ui-input-trigger] source %q header failed: %v", s.name, callbackErr)
		return nil
	}
	return crumbs
}

func nativeTriggerCrumbs(vm *goja.Runtime, value goja.Value) ([]nativeInputTriggerCrumb, error) {
	if !nativeTriggerPresent(value) {
		return nil, nil
	}
	object, ok := value.(*goja.Object)
	if !ok || object.ClassName() != "Array" {
		return nil, fmt.Errorf("header must resolve to an array")
	}
	crumbs := make([]nativeInputTriggerCrumb, 0, object.Get("length").ToInteger())
	for index, length := int64(0), object.Get("length").ToInteger(); index < length; index++ {
		raw, ok := object.Get(fmt.Sprint(index)).(*goja.Object)
		if !ok {
			return nil, fmt.Errorf("crumb %d must be an object", index)
		}
		crumb := nativeInputTriggerCrumb{
			label:   nativeTriggerString(raw.Get("label")),
			value:   nativeTriggerString(raw.Get("value")),
			current: nativeTriggerPresent(raw.Get("current")) && raw.Get("current").ToBoolean(),
		}
		if crumb.label == "" {
			return nil, fmt.Errorf("crumb %d requires a label", index)
		}
		crumbs = append(crumbs, crumb)
	}
	return crumbs, nil
}

// lexiconNames polls one source's hot lexicon for plain-text references
// (ui-input-trigger/src/client/controller.ts lexicon; ui-conversation's
// decorations.ts scans against it).
func (s *nativeInputTriggerSource) lexiconNames(session string) []string {
	if s.lexicon == nil || !s.current() {
		return nil
	}
	var names []string
	var callbackErr error
	err := s.binding.Call(func() {
		vm := s.binding.VM()
		value, callErr := s.lexicon(s.object, vm.ToValue(map[string]any{"sessionId": session}))
		if callErr != nil {
			callbackErr = callErr
			return
		}
		if !nativeTriggerPresent(value) {
			return
		}
		object, ok := value.(*goja.Object)
		if !ok || object.ClassName() != "Array" {
			callbackErr = fmt.Errorf("lexicon must resolve to an array")
			return
		}
		for index, length := int64(0), object.Get("length").ToInteger(); index < length; index++ {
			if name := nativeTriggerString(object.Get(fmt.Sprint(index))); name != "" {
				names = append(names, name)
			}
		}
	})
	if err != nil {
		callbackErr = err
	}
	if callbackErr != nil {
		log.Printf("[ui-input-trigger] source %q lexicon failed: %v", s.name, callbackErr)
		return nil
	}
	return names
}

// typedReferenceOwners maps each trigger's lexicon names to the source that
// publishes them, and returns a key that changes with the catalogs.
func (s *nativeInputTriggersService) typedReferenceOwners(session string) (map[byte]map[string]*nativeInputTriggerSource, string) {
	owners := map[byte]map[string]*nativeInputTriggerSource{'/': {}, '@': {}}
	var key strings.Builder
	for _, source := range s.all() {
		if source.lexicon == nil || !source.current() {
			continue
		}
		names := source.lexiconNames(session)
		if len(names) == 0 {
			continue
		}
		key.WriteByte(source.trigger)
		key.WriteString(source.name)
		key.WriteByte('=')
		for _, name := range names {
			if owners[source.trigger][name] == nil {
				owners[source.trigger][name] = source
			}
			key.WriteString(name)
			key.WriteByte(',')
		}
		key.WriteByte(';')
	}
	return owners, key.String()
}
