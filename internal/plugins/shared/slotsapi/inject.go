package slotsapi

import (
	"sort"
	"unicode"
	"unicode/utf8"
)

const (
	// HooksKey is the reserved inject member carrying an entry's bare
	// observable sources.
	HooksKey = "hooks"
	// KeyedHooksKey is the reserved inject member carrying an entry's keyed
	// observable resolvers.
	KeyedHooksKey = "keyedHooks"
)

// HookSource is the type-erased bare observable currency of the hooks
// compartment: getSnapshot plus subscribe, with the snapshot type erased to any.
type HookSource = ObservableSnapshot[any]

// HooksSources is an entry's reserved "hooks" compartment: bare sources whose
// names become use<Name> selector-hook props. Components never see the sources.
type HooksSources map[string]HookSource

// KeyedStandardSource resolves one open-key source family member: the source for
// (key, member), or absent when the family does not serve it. The member is
// present only when the component calls use<Name>(key, member).
type KeyedStandardSource func(key string, member ...string) (HookSource, bool)

// KeyedHooksSources is an entry's reserved "keyedHooks" compartment: stable
// resolvers whose names become use<Name> keyed selector hooks.
type KeyedHooksSources map[string]KeyedStandardSource

// SnapshotSelectorHook is the component-side selector hook over one snapshot
// source. The renderer owns the subscription; the hook projects the current
// snapshot and the optional equality function bounds re-render churn.
type SnapshotSelectorHook[T any] func(selector func(T) any, equal ...func(a, b any) bool) any

// BindSelectorHook binds one bare source into its selector-hook form. The
// returned value reads the source's current snapshot on every call; the equal
// argument has no effect here (this package owns no hook runtime; the Go
// renderer applies the equality comparison while subscribing).
func BindSelectorHook[T any](source ObservableSnapshot[T]) SnapshotSelectorHook[T] {
	return func(selector func(T) any, _ ...func(a, b any) bool) any {
		return selector(source.GetSnapshot())
	}
}

// KeyedSelectorHook is the component-side selector hook over an open-key source
// family. A nil selector reads the current keyed snapshot; ok reports absence
// when the family does not serve the key.
type KeyedSelectorHook func(key string, selector func(value any) any) (value any, ok bool)

// BindKeyedSelectorHook binds one keyed source resolver into its component-side
// hook form.
func BindKeyedSelectorHook(source KeyedStandardSource) KeyedSelectorHook {
	return func(key string, selector func(value any) any) (any, bool) {
		resolved, ok := source(key)
		if !ok || resolved == nil {
			return nil, false
		}
		value := resolved.GetSnapshot()
		if selector == nil {
			return value, true
		}
		return selector(value), true
	}
}

// EraseHookSource erases one typed source for the hooks compartment while
// keeping its snapshot and subscription intact.
func EraseHookSource[T any](source ObservableSnapshot[T]) HookSource {
	return erasedSource[T]{source: source}
}

type erasedSource[T any] struct {
	source ObservableSnapshot[T]
}

func (e erasedSource[T]) GetSnapshot() any {
	return e.source.GetSnapshot()
}

func (e erasedSource[T]) Subscribe(fn func()) func() {
	return e.source.Subscribe(fn)
}

// StandardHookPropName converts one source name to its component prop name:
// status becomes useStatus, an empty name becomes use.
func StandardHookPropName(name string) string {
	if name == "" {
		return "use"
	}
	first, size := utf8.DecodeRuneInString(name)
	return "use" + string(unicode.ToUpper(first)) + name[size:]
}

// InjectFace is the component-side view of an entry's inject result: plain
// members pass through, and the reserved compartments arrive as use<Name>
// selector-hook props.
type InjectFace struct {
	// Members holds every non-reserved inject member unchanged.
	Members map[string]any
	// HookProps holds the synthesized use<Name> hook props. A hook prop wins
	// over a plain member with the same name, matching the upstream binding
	// order.
	HookProps map[string]any
}

// Props returns the merged component-side props map: plain members overlaid by
// the synthesized hook props.
func (f InjectFace) Props() map[string]any {
	props := make(map[string]any, len(f.Members)+len(f.HookProps))
	for name, value := range f.Members {
		props[name] = value
	}
	for name, value := range f.HookProps {
		props[name] = value
	}
	return props
}

// ComposeInject splits one entry inject result into its component-side props
// face. The reserved "hooks" member must be HooksSources (or the identical
// map[string]HookSource), and "keyedHooks" must be KeyedHooksSources; any other
// value is a reportable contract violation because the renderer could not bind
// it.
func ComposeInject(face InjectResult) (InjectFace, error) {
	hooks, err := hooksSourcesOf(face[HooksKey])
	if err != nil {
		return InjectFace{}, err
	}
	keyed, err := keyedHooksSourcesOf(face[KeyedHooksKey])
	if err != nil {
		return InjectFace{}, err
	}
	members := make(map[string]any, len(face))
	for name, value := range face {
		if name == HooksKey || name == KeyedHooksKey {
			continue
		}
		members[name] = value
	}
	hookProps := make(map[string]any, len(hooks)+len(keyed))
	for name, source := range hooks {
		if source == nil {
			return InjectFace{}, newErrorf(CodeInjectFace, "", "inject %q source %q is nil", HooksKey, name)
		}
		hookProps[StandardHookPropName(name)] = BindSelectorHook(source)
	}
	for name, source := range keyed {
		if source == nil {
			return InjectFace{}, newErrorf(CodeInjectFace, "", "inject %q source %q is nil", KeyedHooksKey, name)
		}
		hookProps[StandardHookPropName(name)] = BindKeyedSelectorHook(source)
	}
	return InjectFace{Members: members, HookProps: hookProps}, nil
}

func hooksSourcesOf(raw any) (map[string]HookSource, error) {
	switch value := raw.(type) {
	case nil:
		return nil, nil
	case HooksSources:
		return value, nil
	case map[string]HookSource:
		return value, nil
	default:
		return nil, newErrorf(CodeInjectFace, "", "inject %q must be slotsapi.HooksSources, got %T", HooksKey, raw)
	}
}

func keyedHooksSourcesOf(raw any) (map[string]KeyedStandardSource, error) {
	switch value := raw.(type) {
	case nil:
		return nil, nil
	case KeyedHooksSources:
		return value, nil
	case map[string]KeyedStandardSource:
		return value, nil
	default:
		return nil, newErrorf(CodeInjectFace, "", "inject %q must be slotsapi.KeyedHooksSources, got %T", KeyedHooksKey, raw)
	}
}

// SlotHookFactory is one function-valued slot-level inject hooks member. The
// factory is pure and returns the actual custom hook; it must not call a hook
// while being bound. It receives the slot's standard props and the optional
// per-render occurrence context.
type SlotHookFactory func(standard map[string]any, hookContext any) any

// SlotInject is the component-side view of a slot-level inject face declared in
// a children spec: plain members pass through, source-valued hooks become bound
// use<Name> props, and function-valued hooks stay factories the renderer binds
// once per render occurrence.
type SlotInject struct {
	// Members holds every non-hook member unchanged.
	Members map[string]any
	// HookProps holds use<Name> props bound from source-valued hooks.
	HookProps map[string]any
	// HookFactories holds the deferred per-occurrence hook factories, keyed by
	// source name.
	HookFactories map[string]SlotHookFactory
}

// Props returns the merged slot-inject props map: members overlaid by the
// already-bound hook props.
func (s SlotInject) Props() map[string]any {
	props := make(map[string]any, len(s.Members)+len(s.HookProps))
	for name, value := range s.Members {
		props[name] = value
	}
	for name, value := range s.HookProps {
		props[name] = value
	}
	return props
}

// BindHookFactories resolves the deferred hook factories for one render
// occurrence, returning the use<Name> props to add on top of Props().
func (s SlotInject) BindHookFactories(standard map[string]any, hookContext any) map[string]any {
	if len(s.HookFactories) == 0 {
		return nil
	}
	props := make(map[string]any, len(s.HookFactories))
	for name, factory := range s.HookFactories {
		props[StandardHookPropName(name)] = factory(standard, hookContext)
	}
	return props
}

// ComposeSlotInject splits one slot-level inject face into its component-side
// props face. The reserved "hooks" member accepts sources, factories, or a
// map[string]any mixing both; the slot-level face has no keyedHooks
// compartment.
func ComposeSlotInject(face map[string]any) (SlotInject, error) {
	members := make(map[string]any, len(face))
	for name, value := range face {
		if name == HooksKey {
			continue
		}
		if name == KeyedHooksKey {
			return SlotInject{}, newErrorf(CodeInjectFace, "", "slot inject does not support %q", KeyedHooksKey)
		}
		members[name] = value
	}
	rawHooks, hasHooks := face[HooksKey]
	if !hasHooks || rawHooks == nil {
		return SlotInject{Members: members}, nil
	}
	hooks, err := slotHookMembersOf(rawHooks)
	if err != nil {
		return SlotInject{}, err
	}
	result := SlotInject{
		Members:       members,
		HookProps:     make(map[string]any),
		HookFactories: make(map[string]SlotHookFactory),
	}
	for name, member := range hooks {
		switch value := member.(type) {
		case HookSource:
			if value == nil {
				return SlotInject{}, newErrorf(CodeInjectFace, "", "slot inject hook %q is nil", name)
			}
			result.HookProps[StandardHookPropName(name)] = BindSelectorHook(value)
		case SlotHookFactory:
			if value == nil {
				return SlotInject{}, newErrorf(CodeInjectFace, "", "slot inject hook %q is nil", name)
			}
			result.HookFactories[name] = value
		case func(map[string]any, any) any:
			if value == nil {
				return SlotInject{}, newErrorf(CodeInjectFace, "", "slot inject hook %q is nil", name)
			}
			result.HookFactories[name] = SlotHookFactory(value)
		default:
			return SlotInject{}, newErrorf(CodeInjectFace, "", "slot inject hook %q is neither a source nor a hook factory (got %T)", name, member)
		}
	}
	return result, nil
}

func slotHookMembersOf(raw any) (map[string]any, error) {
	switch value := raw.(type) {
	case HooksSources:
		members := make(map[string]any, len(value))
		for name, source := range value {
			members[name] = source
		}
		return members, nil
	case map[string]HookSource:
		members := make(map[string]any, len(value))
		for name, source := range value {
			members[name] = source
		}
		return members, nil
	case map[string]SlotHookFactory:
		members := make(map[string]any, len(value))
		for name, factory := range value {
			members[name] = factory
		}
		return members, nil
	case map[string]any:
		return value, nil
	default:
		return nil, newErrorf(CodeInjectFace, "", "inject %q must be a hooks table, got %T", HooksKey, raw)
	}
}

// HookPropNames returns the synthesized hook prop names in sorted order.
func (f InjectFace) HookPropNames() []string {
	names := make([]string, 0, len(f.HookProps))
	for name := range f.HookProps {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
