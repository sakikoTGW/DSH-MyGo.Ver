package app

import (
	"encoding/json"
	"fmt"
	"sync"

	"dsh-mygo/internal/plugins/nativeplugin"
	"github.com/dop251/goja"
	"github.com/egoist/mygo/ui"
)

// nativeActionCardsService owns the live client registry, separately from the
// built-in bodies installed at process initialization (registry.ts:67-108).
type nativeActionCardsService struct {
	desktop      *desktop
	mu           sync.Mutex
	bodies       map[string]*nativeActionCardBody
	revision     uint64
	listeners    map[uint64]func()
	nextListener uint64
}

type nativeActionCardBody struct {
	action    string
	locale    string
	component *nativeplugin.NativeComponent
}

func (a *desktop) nativeActionCardsFace() *nativeActionCardsService {
	if a.nativePlugins.ActionCards == nil {
		a.nativePlugins.ActionCards = &nativeActionCardsService{desktop: a, bodies: map[string]*nativeActionCardBody{}, listeners: map[uint64]func(){}}
	}
	return a.nativePlugins.ActionCards
}

func (s *nativeActionCardsService) changedLocked() []func() {
	s.revision++
	listeners := make([]func(), 0, len(s.listeners))
	for _, listener := range s.listeners {
		listeners = append(listeners, listener)
	}
	return listeners
}

func (s *nativeActionCardsService) publish(listeners []func()) {
	if s.desktop != nil && s.desktop.window != nil {
		s.desktop.window.Invalidate()
	}
	for _, listener := range listeners {
		listener()
	}
}

func (s *nativeActionCardsService) register(body *nativeActionCardBody) (func(), error) {
	s.mu.Lock()
	if _, builtin := officialActionCardBodies[body.action]; builtin || s.bodies[body.action] != nil {
		s.mu.Unlock()
		return nil, fmt.Errorf("action-cards: a body for %q is already registered", body.action)
	}
	s.bodies[body.action] = body
	listeners := s.changedLocked()
	s.mu.Unlock()
	s.publish(listeners)
	var once sync.Once
	return func() {
		once.Do(func() {
			s.mu.Lock()
			if s.bodies[body.action] != body {
				s.mu.Unlock()
				return
			}
			delete(s.bodies, body.action)
			listeners := s.changedLocked()
			s.mu.Unlock()
			s.publish(listeners)
		})
	}, nil
}

func (s *nativeActionCardsService) subscribe(listener func()) func() {
	s.mu.Lock()
	s.nextListener++
	id := s.nextListener
	s.listeners[id] = listener
	s.mu.Unlock()
	return func() { s.mu.Lock(); delete(s.listeners, id); s.mu.Unlock() }
}

// BindNativeService retains a real IR component, not a Goja function whose
// return value cannot draw native controls. The compiler lowers Body to that id.
func (s *nativeActionCardsService) BindNativeService(binding *nativeplugin.ServiceBinding) any {
	vm := binding.VM()
	var revision uint64
	var snapshot goja.Value
	getSnapshot := func() goja.Value {
		s.mu.Lock()
		defer s.mu.Unlock()
		if snapshot != nil && revision == s.revision {
			return snapshot
		}
		constructor, ok := goja.AssertConstructor(vm.Get("Map"))
		if !ok {
			panic(vm.NewTypeError("action-cards: Map is unavailable"))
		}
		value, err := constructor(nil)
		if err != nil {
			panic(err)
		}
		set, _ := goja.AssertFunction(value.Get("set"))
		for action, body := range s.bodies {
			_, err := set(value, vm.ToValue(action), vm.ToValue(map[string]any{"locale": body.locale}))
			if err != nil {
				panic(err)
			}
		}
		revision, snapshot = s.revision, value
		return snapshot
	}
	return map[string]any{
		"source": map[string]any{
			"getSnapshot": getSnapshot,
			"subscribe": func(listener goja.Callable) func() {
				return binding.Observe(s.subscribe, func() { _, _ = listener(goja.Undefined()) })
			},
		},
		"register": func(call goja.FunctionCall) goja.Value {
			descriptor, ok := call.Argument(0).(*goja.Object)
			if !ok {
				panic(vm.NewTypeError("action-cards: descriptor must be an object"))
			}
			action, actionOK := nativeActionCardString(descriptor.Get("action"))
			locale, localeOK := nativeActionCardString(descriptor.Get("locale"))
			if !actionOK || !localeOK {
				panic(vm.NewTypeError("action-cards: action and locale must be strings"))
			}
			component, err := binding.NativeComponent(descriptor.Get("Body"))
			if err != nil {
				panic(vm.NewGoError(err))
			}
			dispose, err := s.register(&nativeActionCardBody{action: action, locale: locale, component: component})
			if err != nil {
				panic(vm.NewGoError(err))
			}
			binding.OwnRegistration(dispose)
			return vm.ToValue(dispose)
		},
	}
}

func nativeActionCardString(value goja.Value) (string, bool) {
	if value == nil || goja.IsUndefined(value) || goja.IsNull(value) {
		return "", false
	}
	text, ok := value.Export().(string)
	return text, ok
}

func (a *desktop) renderNativeActionCard(c *ui.Context, card actionCard, frame actionCardFrame) bool {
	service := a.nativePlugins.ActionCards
	if service == nil {
		return false
	}
	service.mu.Lock()
	body := service.bodies[card.Action]
	service.mu.Unlock()
	if body == nil {
		return false
	}
	var details any
	if json.Unmarshal(card.Details, &details) != nil {
		return false
	}
	var decision any
	if frame.Draft.Decision != "" {
		var data any
		_ = json.Unmarshal(frame.Draft.DecisionData, &data)
		decision = map[string]any{"cardId": card.ID, "action": card.Action, "phase": frame.Draft.Decision, "data": data}
	}
	props := map[string]any{
		"proposal":  map[string]any{"cardId": card.ID, "turn": card.Turn, "action": card.Action, "title": card.Title, "brief": card.Brief, "details": details},
		"decision":  decision,
		"sessionId": a.sessionID,
		"summary":   nativeplugin.NewNativeRenderContent(func(*ui.Context, map[string]any) { frame.Summary() }),
		"fallback":  nativeplugin.NewNativeRenderContent(func(*ui.Context, map[string]any) { frame.Fallback() }),
		"Folded": nativeplugin.NewNativeRenderContent(func(_ *ui.Context, props map[string]any) {
			key, _ := props["__nativeKey"].(string)
			if frame.Draft.NativeFolded == nil {
				frame.Draft.NativeFolded = map[string]*bool{}
			}
			open := frame.Draft.NativeFolded[key]
			if open == nil {
				open = new(bool)
				frame.Draft.NativeFolded[key] = open
			}
			text, _ := props["text"].(string)
			expand, _ := props["expandLabel"].(string)
			collapse, _ := props["collapseLabel"].(string)
			frame.Folded(text, expand, collapse, open)
		}),
		"act": a.nativeActionCardAct(card, frame.Draft),
	}
	return body.component.RenderAt(c, props, a.sessionID+"/"+card.ID, body.locale)
}

// nativeActionCardAct resolves the official Host result without inferring a
// durable phase. The existing receipt/admission path remains the only writer.
func (a *desktop) nativeActionCardAct(card actionCard, draft *actionCardDraft) *nativeActionCardActFace {
	return &nativeActionCardActFace{desktop: a, card: card, draft: draft}
}

type nativeActionCardActFace struct {
	desktop *desktop
	card    actionCard
	draft   *actionCardDraft
}

func (f *nativeActionCardActFace) BindNativeService(binding *nativeplugin.ServiceBinding) any {
	vm := binding.VM()
	return func(call goja.FunctionCall) goja.Value {
		verb, ok := nativeActionCardString(call.Argument(0))
		if !ok {
			panic(vm.NewTypeError("action-cards: act verb must be a string"))
		}
		var payload map[string]any
		if value := call.Argument(1); value != nil && !goja.IsUndefined(value) && !goja.IsNull(value) {
			var valid bool
			payload, valid = value.Export().(map[string]any)
			if !valid {
				panic(vm.NewTypeError("action-cards: act payload must be an object"))
			}
		}
		promise, resolve, _ := vm.NewPromise()
		a := f.desktop
		if a.sessionID == "" || a.client == nil && a.plugins.call == nil {
			_ = resolve(goja.Undefined())
			return vm.ToValue(promise)
		}
		session, client := a.sessionID, a.client
		a.callActionCardHost("actionCards", "act", []any{session, f.card.ID, verb, payload}, func(raw json.RawMessage, err error) {
			var result any
			if err != nil || json.Unmarshal(raw, &result) != nil {
				result = nil
			}
			// The callback may complete synchronously on the existing host path;
			// ServiceBinding.Call is reentrant on that VM's serialized lane.
			_ = binding.Call(func() {
				if result == nil {
					_ = resolve(goja.Undefined())
				} else {
					encoded, _ := json.Marshal(result)
					parse, _ := goja.AssertFunction(vm.Get("JSON").ToObject(vm).Get("parse"))
					value, parseErr := parse(goja.Undefined(), vm.ToValue(string(encoded)))
					if parseErr == nil {
						_ = resolve(value)
					}
				}
			})
			if a.client == client && a.sessionID == session {
				f.draft.PluginDirectory = nil
				a.loadActionCardDecision(f.card, f.draft)
			}
		})
		return vm.ToValue(promise)
	}
}
