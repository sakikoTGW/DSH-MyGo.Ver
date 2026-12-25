package slotrender

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"dsh-mygo/internal/plugins/shared/slotsapi"
)

// Binding is the IR-consumable form of one slot render occurrence. Its Props
// map is the only part that travels into the IR tree; the remaining fields are
// dispatch identity and diagnostics.
type Binding struct {
	// Props is the props map to put on the rendered component node. It holds
	// only JSON data and IR node references ({"node": "…"} values produced by
	// the adapter itself).
	Props map[string]any
	// EntryKey is the hoc/keyed dispatch key the render call supplied.
	EntryKey string
	// Matched is the chain election result, also present as Props["matched"]
	// when it is JSON data.
	Matched any
	// Label is the entry's list label, resolved at render time. The static IR
	// has no label slot, so it stays metadata.
	Label string
	// StoreForm reports the declared store seat form: "" when the registration
	// declares no store, "handle" for a shared handle, "factory" for an
	// exclusive factory. The functional seat itself cannot travel into IR props
	// (GapStoreSeat); the form is the part that can be reported.
	StoreForm string
	// Locale is the registration's dictionary namespace. It is metadata: an IR
	// component node has no locale seat, and the engine component id is
	// namespaced per registration.
	Locale string
	// Registrant and Module are the registration's diagnostics labels.
	Registrant string
	Module     string
	// Gaps lists the faces this occurrence could not carry into IR props.
	Gaps []Gap
}

// Err returns a *GapError when the binding lost any face, nil otherwise.
func (b *Binding) Err() error {
	if b == nil || len(b.Gaps) == 0 {
		return nil
	}
	return newGapError("Bind", b.Gaps)
}

// BindOptions carries the per-occurrence inputs of Bind.
type BindOptions struct {
	// Slot is the declared spec of the slot being rendered; its slot-level
	// inject face is part of the binding.
	Slot slotsapi.SlotSpec
	// Owner is the owner props share the render call passed. Only a
	// map[string]any of JSON data can travel into IR props.
	Owner any
	// Render is the owner-side dispatch option set of the render call.
	Render slotsapi.RenderOpts
	// Inject is the declaration-derived input of the entry's inject factory
	// (session id and baked store actions, when the host resolved them).
	Inject slotsapi.InjectContext
	// Matched is a chain election result, when the entry was elected.
	Matched any
}

// Bind converts the runtime faces of one slotsapi entry into IR props. Faces
// the IR cannot carry are collected as Gaps and returned as a *GapError beside
// the partial binding: no gap is silently dropped.
//
// The entry's inject factory is called once per Bind call, with
// BindOptions.Inject. The official contract runs that factory in the apply
// world; a host that resolves it there may instead pass the resulting plain
// members through owner props and leave Inject nil. Bind does not invoke a
// store seat or a slot-level hook factory at all; those are gaps.
func (a *Adapter) Bind(entry *slotsapi.StoredEntry, options BindOptions) (*Binding, error) {
	if entry == nil {
		return nil, fmt.Errorf("slotrender: Bind needs a live slotsapi entry")
	}
	binding := &Binding{
		EntryKey:   "",
		Label:      "",
		Locale:     entry.Locale,
		Registrant: entry.Registrant,
		Module:     entry.Module,
	}
	if key, ok := entry.KeyValue(); ok {
		binding.EntryKey = key
	}
	if label, ok := entry.LabelValue(); ok {
		binding.Label = label
	}
	if options.Render.EntryKey != nil {
		binding.EntryKey = *options.Render.EntryKey
	}
	if options.Owner != nil {
		switch owner := options.Owner.(type) {
		case map[string]any:
			for _, name := range sortedMapKeys(owner) {
				value, representable := irValue(owner[name])
				if !representable {
					binding.Gaps = append(binding.Gaps, Gap{
						Feature: GapOwnerProps,
						Detail:  fmt.Sprintf("owner prop %q (%T) is not JSON data or is an IR structural marker", name, owner[name]),
					})
					continue
				}
				binding.setProp(name, value)
			}
		case map[string]string:
			for name, value := range owner {
				binding.setProp(name, value)
			}
		default:
			binding.Gaps = append(binding.Gaps, Gap{
				Feature: GapOwnerProps,
				Detail:  fmt.Sprintf("owner props have type %T; only map[string]any or map[string]string of JSON data can travel into IR props", options.Owner),
			})
		}
	}
	if options.Render.HookContext != nil {
		binding.Gaps = append(binding.Gaps, Gap{
			Feature: GapHookContext,
			Detail:  fmt.Sprintf("per-render hook context of type %T has no IR field", options.Render.HookContext),
		})
	}
	if entry.Inject != nil {
		result, err := entry.Inject(options.Inject)
		if err != nil {
			return binding, fmt.Errorf("slotrender: inject face of registration %q failed: %w", diagnosticName(entry), err)
		}
		face, err := slotsapi.ComposeInject(result)
		if err != nil {
			return binding, fmt.Errorf("slotrender: inject face of registration %q is not composable: %w", diagnosticName(entry), err)
		}
		binding.addMembers("inject", face.Members)
		if len(face.HookProps) > 0 {
			names := make([]string, 0, len(face.HookProps))
			for name := range face.HookProps {
				names = append(names, name)
			}
			sort.Strings(names)
			binding.Gaps = append(binding.Gaps, Gap{
				Feature: GapInjectHooks,
				Detail:  fmt.Sprintf("registration %q produces hook prop(s) %s; a selector-hook closure cannot travel into IR props", diagnosticName(entry), strings.Join(names, ", ")),
			})
		}
	}
	if options.Slot.Inject != nil {
		raw, ok := slotInjectFace(options.Slot.Inject)
		if !ok {
			binding.Gaps = append(binding.Gaps, Gap{
				Feature: GapSlotInject,
				Detail:  fmt.Sprintf("slot-level inject face has type %T; expected map[string]any", options.Slot.Inject),
			})
		} else {
			face, err := slotsapi.ComposeSlotInject(raw)
			if err != nil {
				return binding, fmt.Errorf("slotrender: slot-level inject face is not composable: %w", err)
			}
			binding.addMembers("slotInject", face.Members)
			if len(face.HookProps) > 0 || len(face.HookFactories) > 0 {
				names := make([]string, 0, len(face.HookProps)+len(face.HookFactories))
				for name := range face.HookProps {
					names = append(names, name)
				}
				for name := range face.HookFactories {
					names = append(names, name)
				}
				sort.Strings(names)
				binding.Gaps = append(binding.Gaps, Gap{
					Feature: GapSlotInject,
					Detail:  fmt.Sprintf("slot-level inject face has hook member(s) %s; hook sources and factories have no IR prop form", strings.Join(names, ", ")),
				})
			}
		}
	}
	if entry.Store != nil {
		form := "shared store handle"
		binding.StoreForm = "handle"
		if slotsapi.IsStoreFactory(entry.Store) {
			form = "exclusive store factory"
			binding.StoreForm = "factory"
		}
		binding.Gaps = append(binding.Gaps, Gap{
			Feature: GapStoreSeat,
			Detail: fmt.Sprintf("registration %q declares a %s; slotsapi.StoreDecl is function-valued and carries no name, so props.useStore/actions cannot be bound in IR — resolve the store in the host and pass its snapshot through owner props",
				diagnosticName(entry), form),
		})
	}
	if options.Matched != nil {
		binding.Matched = options.Matched
		if value, ok := irValue(options.Matched); ok {
			binding.setProp("matched", value)
		} else {
			binding.Gaps = append(binding.Gaps, Gap{
				Feature: GapChainMatched,
				Detail:  fmt.Sprintf("chain election result has type %T, which is not JSON data", options.Matched),
			})
		}
	}
	return binding, binding.Err()
}

func (b *Binding) setProp(name string, value any) {
	if b.Props == nil {
		b.Props = make(map[string]any)
	}
	b.Props[name] = value
}

// addMembers copies the plain members of one inject face into props, reporting
// every member the IR cannot carry.
func (b *Binding) addMembers(source string, members map[string]any) {
	for _, name := range sortedMapKeys(members) {
		value, ok := irValue(members[name])
		if !ok {
			b.Gaps = append(b.Gaps, Gap{
				Feature: GapInjectHooks,
				Detail:  fmt.Sprintf("%s member %q has type %T, which is not JSON data", source, name, members[name]),
			})
			continue
		}
		b.setProp(name, value)
	}
}

// slotInjectFace normalizes the two plain-map spellings a SlotSpec.Inject face
// may use.
func slotInjectFace(value any) (map[string]any, bool) {
	switch typed := value.(type) {
	case map[string]any:
		return typed, true
	case slotsapi.InjectResult:
		return map[string]any(typed), true
	default:
		return nil, false
	}
}

// irValue reports whether a Go value is representable as IR prop data, and
// returns a copied form. A single-key {"node": …} or {"expr": …} object is an
// IR structural marker, not data: letting it through would make the engine
// resolve a value the plugin never declared, so it is refused.
func irValue(value any) (any, bool) {
	switch typed := value.(type) {
	case nil:
		return nil, true
	case string, bool,
		int, int8, int16, int32, int64,
		uint, uint8, uint16, uint32, uint64,
		float32, float64, json.Number:
		return typed, true
	case map[string]any:
		if _, ok := nodeReference(typed); ok {
			return nil, false
		}
		if _, ok := exprReference(typed); ok {
			return nil, false
		}
		copied := make(map[string]any, len(typed))
		for name, item := range typed {
			converted, ok := irValue(item)
			if !ok {
				return nil, false
			}
			copied[name] = converted
		}
		return copied, true
	case map[string]string:
		copied := make(map[string]any, len(typed))
		for name, item := range typed {
			copied[name] = item
		}
		return copied, true
	case []any:
		copied := make([]any, len(typed))
		for index, item := range typed {
			converted, ok := irValue(item)
			if !ok {
				return nil, false
			}
			copied[index] = converted
		}
		return copied, true
	case []string:
		copied := make([]any, len(typed))
		for index, item := range typed {
			copied[index] = item
		}
		return copied, true
	default:
		return nil, false
	}
}

func diagnosticName(entry *slotsapi.StoredEntry) string {
	if entry == nil {
		return ""
	}
	if entry.Registrant != "" {
		return entry.Registrant
	}
	return "unlabeled registration"
}
