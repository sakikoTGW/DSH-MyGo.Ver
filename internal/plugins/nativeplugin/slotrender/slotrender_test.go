package slotrender_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"dsh-mygo/internal/plugins/nativeplugin"
	"dsh-mygo/internal/plugins/nativeplugin/slotrender"
	"dsh-mygo/internal/plugins/shared/slotsapi"
	"dsh-mygo/internal/ui/commandui"
	"dsh-mygo/internal/ui/contextmenus"
)

// fakeSource is a bare observable for the inject hook compartments.
type fakeSource struct {
	value any
}

func (f fakeSource) GetSnapshot() any { return f.value }

func (f fakeSource) Subscribe(func()) func() { return func() {} }

func mustIR(t *testing.T, document string) *nativeplugin.IR {
	t.Helper()
	ir, err := nativeplugin.ParseIR([]byte(document))
	if err != nil {
		t.Fatalf("parse IR: %v", err)
	}
	return ir
}

func simpleIR(t *testing.T) *nativeplugin.IR {
	t.Helper()
	return mustIR(t, `{
		"version": 0,
		"plugin": {"name": "@test/slotrender", "entry": "logic.js", "root": "r0"},
		"components": {"c0": {"render": "r0"}, "c1": {"render": "r1"}, "c2": {"render": "r2"}},
		"nodes": {
			"r0": {"kind": "element", "tag": "div", "children": ["t0"]},
			"t0": {"kind": "text", "value": "zero"},
			"r1": {"kind": "element", "tag": "span", "children": ["t1"]},
			"t1": {"kind": "text", "value": "one"},
			"r2": {"kind": "element", "tag": "p", "children": ["t2"]},
			"t2": {"kind": "text", "value": "two"}
		}
	}`)
}

func newAdapter(t *testing.T, options slotrender.Options) *slotrender.Adapter {
	t.Helper()
	adapter := slotrender.New(options)
	if adapter == nil {
		t.Fatal("New returned nil")
	}
	return adapter
}

func child(name string, kind slotsapi.SlotKind) slotsapi.ChildDecl {
	return slotsapi.ChildDecl{Name: name, Spec: slotsapi.SlotSpec{Kind: kind, Scope: slotsapi.ScopeRoot}}
}

func childWithInject(name string, kind slotsapi.SlotKind, inject any) slotsapi.ChildDecl {
	return slotsapi.ChildDecl{Name: name, Spec: slotsapi.SlotSpec{Kind: kind, Scope: slotsapi.ScopeRoot, Inject: inject}}
}

func mountShell(t *testing.T, adapter *slotrender.Adapter, children ...slotsapi.ChildDecl) {
	t.Helper()
	dispose, err := adapter.RegisterShell(children, "test-shell")
	if err != nil {
		t.Fatalf("mount shell: %v", err)
	}
	t.Cleanup(dispose)
}

func onlyEntry(t *testing.T, registry *slotsapi.Registry, slot string) *slotsapi.StoredEntry {
	t.Helper()
	entries := registry.Entries(slot)
	if len(entries) != 1 {
		t.Fatalf("slot %q has %d entries, want 1", slot, len(entries))
	}
	return entries[0]
}

func entryByID(t *testing.T, registry *slotsapi.Registry, slot, id string) *slotsapi.StoredEntry {
	t.Helper()
	for _, entry := range registry.Entries(slot) {
		if value, ok := entry.IDValue(); ok && value == id {
			return entry
		}
	}
	t.Fatalf("slot %q has no entry with id %q", slot, id)
	return nil
}

func requireSlotsCode(t *testing.T, err error, want slotsapi.ErrorCode) {
	t.Helper()
	if err == nil {
		t.Fatalf("error = nil, want slotsapi code %q", want)
	}
	code, ok := slotsapi.ErrorCodeOf(err)
	if !ok || code != want {
		t.Fatalf("slotsapi code of %v = %q, %v; want %q", err, code, ok, want)
	}
}

func requireGapFeature(t *testing.T, err error, feature string) []slotrender.Gap {
	t.Helper()
	if err == nil {
		t.Fatalf("error = nil, want a gap %q", feature)
	}
	gaps, ok := slotrender.GapsOf(err)
	if !ok {
		t.Fatalf("error %T %v is not a *GapError", err, err)
	}
	for _, gap := range gaps {
		if gap.Feature == feature {
			return gaps
		}
	}
	t.Fatalf("gap features %+v do not include %q (%v)", gaps, feature, err)
	return nil
}

func requireNoGap(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		return
	}
	if slotrender.IsGap(err) {
		t.Fatalf("unexpected gap: %v", err)
	}
	t.Fatalf("unexpected error: %v", err)
}

// TestRegisterSelectAndRender is the closed loop: an IR component registered
// into a declared slot is selected and composed into a valid IR document.
func TestRegisterSelectAndRender(t *testing.T) {
	source := simpleIR(t)
	adapter := newAdapter(t, slotrender.Options{Document: source})
	mountShell(t, adapter, child("app.single", slotsapi.KindSingle))

	dispose, err := adapter.Register(slotsapi.RegisterOptions{
		Name:       "app.single",
		Registrant: "test",
	}, slotrender.Component{Document: source, Component: "c0"})
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	t.Cleanup(dispose)

	output, err := adapter.RenderSlot("app.single", map[string]any{
		"title": "Hello",
		"count": 2,
		"tags":  []any{"a", "b"},
	})
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if output.Slot != "app.single" || output.Spec.Kind != slotsapi.KindSingle || output.Spec.Scope != slotsapi.ScopeRoot {
		t.Fatalf("output identity = %+v", output)
	}
	if output.Empty || output.Fallback || output.Root == "" || output.Document == nil {
		t.Fatalf("output = %+v, want a rendered document", output)
	}
	if len(output.Entries) != 1 {
		t.Fatalf("entries = %d, want 1", len(output.Entries))
	}
	rendered := output.Entries[0]
	if rendered.Component != "c0" {
		t.Fatalf("source component = %q, want c0", rendered.Component)
	}
	if rendered.EngineComponent == "" || rendered.EngineComponent == "c0" {
		t.Fatalf("engine component = %q, want a namespaced id", rendered.EngineComponent)
	}
	if rendered.Binding == nil || rendered.Binding.Err() != nil {
		t.Fatalf("binding = %+v", rendered.Binding)
	}
	if got := rendered.Binding.Props["title"]; got != "Hello" {
		t.Fatalf("bound title = %v", got)
	}
	if got := rendered.Binding.Props["count"]; got != 2 {
		t.Fatalf("bound count = %v (%T)", got, got)
	}
	if got, ok := rendered.Binding.Props["tags"].([]any); !ok || len(got) != 2 || got[1] != "b" {
		t.Fatalf("bound tags = %#v", rendered.Binding.Props["tags"])
	}

	document := output.Document
	if err := document.Validate(); err != nil {
		t.Fatalf("output document does not validate: %v", err)
	}
	if document.Plugin.Name != source.Plugin.Name || document.Plugin.Root != output.Root {
		t.Fatalf("document plugin = %+v", document.Plugin)
	}
	root := document.Nodes[output.Root]
	if root == nil || root.Kind != nativeplugin.KindFragment || len(root.Children) != 1 {
		t.Fatalf("root node = %+v", root)
	}
	if root.Children[0] != rendered.Node {
		t.Fatalf("root child = %q, want wrapper %q", root.Children[0], rendered.Node)
	}
	wrapper := document.Nodes[rendered.Node]
	if wrapper == nil || wrapper.Kind != nativeplugin.KindComponent || wrapper.Ref != rendered.EngineComponent {
		t.Fatalf("wrapper node = %+v", wrapper)
	}
	if got := wrapper.Props["title"]; got != "Hello" {
		t.Fatalf("wrapper title = %v", got)
	}
	// The source component is copied under namespaced ids; the source document
	// itself is not modified.
	if _, exists := document.Nodes["r0"]; exists {
		t.Fatal("source node id r0 leaked into the output without a namespace")
	}
	if _, exists := document.Components["c0"]; exists {
		t.Fatal("source component id c0 leaked into the output without a namespace")
	}
	if definition := document.Components[rendered.EngineComponent]; definition == nil {
		t.Fatalf("engine component %q is not defined", rendered.EngineComponent)
	} else if _, ok := document.Nodes[definition.Render]; !ok {
		t.Fatalf("engine component renders missing node %q", definition.Render)
	}
	if source.Nodes["r0"] == nil || len(source.Nodes["r0"].Children) != 1 || source.Nodes["r0"].Children[0] != "t0" {
		t.Fatalf("source document was mutated: %+v", source.Nodes["r0"])
	}
	if _, exists := source.Nodes["slotrender.root"]; exists {
		t.Fatal("adapter wrote the synthesized root into the source document")
	}
}

// TestUndeclaredSlotAndMissingRoot checks both halves of the declaration gate:
// an undeclared registration is refused by slotsapi, and an undeclared render is
// refused by the parent's children table.
func TestUndeclaredSlotAndMissingRoot(t *testing.T) {
	source := simpleIR(t)
	adapter := newAdapter(t, slotrender.Options{Document: source})
	mountShell(t, adapter, child("app.single", slotsapi.KindSingle))

	_, err := adapter.Register(slotsapi.RegisterOptions{Name: "app.missing"}, slotrender.Component{Document: source, Component: "c0"})
	requireSlotsCode(t, err, slotsapi.CodeSlotUndeclared)
	if entries := adapter.Registry().Entries("app.missing"); len(entries) != 0 {
		t.Fatalf("undeclared slot gained %d entries", len(entries))
	}

	_, err = adapter.RenderSlot("app.missing", nil)
	requireSlotsCode(t, err, slotsapi.CodeSlotOwnership)

	empty := newAdapter(t, slotrender.Options{Document: source})
	_, err = empty.RenderRoot(nil)
	requireSlotsCode(t, err, slotsapi.CodeRootNotRegistered)
}

// TestChildrenAuthorization covers the second level: a slot declared by a
// non-root entry renders through that entry and nowhere else.
func TestChildrenAuthorization(t *testing.T) {
	source := simpleIR(t)
	adapter := newAdapter(t, slotrender.Options{Document: source})
	mountShell(t, adapter, child("app.parent", slotsapi.KindSingle))

	parentDispose, err := adapter.Register(slotsapi.RegisterOptions{
		Name: "app.parent",
		Children: slotsapi.ChildrenDecl{
			child("app.child", slotsapi.KindSingle),
		},
		Registrant: "parent",
	}, slotrender.Component{Document: source, Component: "c0"})
	if err != nil {
		t.Fatalf("register parent: %v", err)
	}
	t.Cleanup(parentDispose)

	childDispose, err := adapter.Register(slotsapi.RegisterOptions{
		Name:       "app.child",
		Registrant: "child",
	}, slotrender.Component{Document: source, Component: "c1"})
	if err != nil {
		t.Fatalf("register child: %v", err)
	}
	t.Cleanup(childDispose)

	parent := onlyEntry(t, adapter.Registry(), "app.parent")
	output, err := adapter.RenderFrom(parent, "app.child", nil)
	if err != nil {
		t.Fatalf("render child from its declaring entry: %v", err)
	}
	if len(output.Entries) != 1 || output.Entries[0].Component != "c1" {
		t.Fatalf("child output = %+v", output.Entries)
	}

	// The root shell declared only app.parent, so the root render path must not
	// authorize app.child.
	if _, err := adapter.RenderSlot("app.child", nil); err == nil {
		t.Fatal("root render authorized a slot it did not declare")
	} else {
		requireSlotsCode(t, err, slotsapi.CodeSlotOwnership)
	}

	// The parent declared only app.child, so a sibling key is not renderable.
	if _, err := adapter.RenderFrom(parent, "app.other", nil); err == nil {
		t.Fatal("parent render authorized a slot it did not declare")
	} else {
		requireSlotsCode(t, err, slotsapi.CodeSlotOwnership)
	}

	// A disposed parent entry is a stale authorization, not a silent empty
	// success.
	parentDispose()
	if _, err := adapter.RenderFrom(parent, "app.child", nil); err == nil {
		t.Fatal("render from a disposed parent succeeded")
	} else {
		requireSlotsCode(t, err, slotsapi.CodeStaleAuthorization)
	}
}

// TestListOrderShadowingAndOnly checks the list dispatch: cells are ordered by
// Order, a lower priority shadows the same cell, and Only filters one id.
func TestListOrderShadowingAndOnly(t *testing.T) {
	source := simpleIR(t)
	adapter := newAdapter(t, slotrender.Options{Document: source})
	mountShell(t, adapter, child("app.list", slotsapi.KindList))

	register := func(id, component string, order, priority int) {
		t.Helper()
		dispose, err := adapter.Register(slotsapi.RegisterOptions{
			Name:       "app.list",
			ID:         slotsapi.Ptr(id),
			Order:      slotsapi.Ptr(order),
			Priority:   slotsapi.Ptr(priority),
			Registrant: id,
		}, slotrender.Component{Document: source, Component: component})
		if err != nil {
			t.Fatalf("register %s/%d: %v", id, priority, err)
		}
		t.Cleanup(dispose)
	}
	register("b", "c1", 10, 0)
	register("a", "c0", 5, 0)
	register("a", "c2", 5, 1)

	output, err := adapter.RenderSlot("app.list", nil)
	if err != nil {
		t.Fatalf("render list: %v", err)
	}
	if len(output.Entries) != 2 {
		t.Fatalf("entries = %d, want 2", len(output.Entries))
	}
	firstID, _ := output.Entries[0].Entry.IDValue()
	secondID, _ := output.Entries[1].Entry.IDValue()
	if firstID != "a" || secondID != "b" {
		t.Fatalf("entry order = %q, %q; want a, b", firstID, secondID)
	}
	if output.Entries[0].Component != "c0" || output.Entries[0].Entry.Priority != 0 {
		t.Fatalf("a cell winner = %+v, want c0 at priority 0", output.Entries[0])
	}
	if output.Entries[0].Entry != entryByID(t, adapter.Registry(), "app.list", "a") {
		t.Fatal("list winner is not the priority-0 a cell")
	}
	root := output.Document.Nodes[output.Root]
	if root == nil || len(root.Children) != 2 || root.Children[0] != output.Entries[0].Node || root.Children[1] != output.Entries[1].Node {
		t.Fatalf("root children = %+v", root)
	}

	only, err := adapter.RenderSlot("app.list", nil, slotsapi.RenderOpts{Only: "b"})
	if err != nil {
		t.Fatalf("render only b: %v", err)
	}
	if len(only.Entries) != 1 {
		t.Fatalf("only entries = %d, want 1", len(only.Entries))
	}
	if id, _ := only.Entries[0].Entry.IDValue(); id != "b" {
		t.Fatalf("only entry = %q, want b", id)
	}

	miss, err := adapter.RenderSlot("app.list", nil, slotsapi.RenderOpts{Only: "missing"})
	if err != nil {
		t.Fatalf("render only missing: %v", err)
	}
	if !miss.Empty || !miss.Fallback || miss.Document != nil {
		t.Fatalf("missing-only output = %+v, want an empty fallback", miss)
	}
}

// TestKeyedDispatch checks keyed cell selection and the explicit missing-key
// error.
func TestKeyedDispatch(t *testing.T) {
	source := simpleIR(t)
	adapter := newAdapter(t, slotrender.Options{Document: source})
	mountShell(t, adapter, child("app.keyed", slotsapi.KindKeyed))

	for key, component := range map[string]string{"left": "c0", "right": "c1"} {
		dispose, err := adapter.Register(slotsapi.RegisterOptions{
			Name:       "app.keyed",
			Key:        slotsapi.Ptr(key),
			Registrant: key,
		}, slotrender.Component{Document: source, Component: component})
		if err != nil {
			t.Fatalf("register key %q: %v", key, err)
		}
		t.Cleanup(dispose)
	}

	output, err := adapter.RenderSlot("app.keyed", nil, slotsapi.RenderOpts{EntryKey: slotsapi.Ptr("right")})
	if err != nil {
		t.Fatalf("render keyed: %v", err)
	}
	if len(output.Entries) != 1 || output.Entries[0].Component != "c1" {
		t.Fatalf("keyed output = %+v", output.Entries)
	}

	if _, err := adapter.RenderSlot("app.keyed", nil); !errors.Is(err, slotrender.ErrMissingEntryKey) {
		t.Fatalf("missing EntryKey error = %v, want ErrMissingEntryKey", err)
	}

	miss, err := adapter.RenderSlot("app.keyed", nil, slotsapi.RenderOpts{EntryKey: slotsapi.Ptr("absent")})
	if err != nil {
		t.Fatalf("render absent key: %v", err)
	}
	if !miss.Empty || !miss.Fallback || !strings.Contains(miss.Note, "absent") {
		t.Fatalf("absent-key output = %+v", miss)
	}
}

// TestChainElectionAndFallback checks chain election, the matched prop and the
// owner fallback rendering path.
func TestChainElectionAndFallback(t *testing.T) {
	source := simpleIR(t)
	adapter := newAdapter(t, slotrender.Options{Document: source})
	mountShell(t, adapter, child("app.chain", slotsapi.KindChain))

	decline := func(any) (any, bool) { return nil, false }
	electPlan := func(owner any) (any, bool) {
		props, _ := owner.(map[string]any)
		if props != nil && props["mode"] == "plan" {
			return "plan", true
		}
		return nil, false
	}
	for index, selector := range []slotsapi.SelectFunc{decline, electPlan} {
		dispose, err := adapter.Register(slotsapi.RegisterOptions{
			Name:       "app.chain",
			Select:     selector,
			Priority:   slotsapi.Ptr(index),
			Registrant: fmt.Sprintf("select-%d", index),
		}, slotrender.Component{Document: source, Component: "c0"})
		if err != nil {
			t.Fatalf("register chain entry %d: %v", index, err)
		}
		t.Cleanup(dispose)
	}

	output, err := adapter.RenderSlot("app.chain", map[string]any{"mode": "plan"})
	if err != nil {
		t.Fatalf("render elected chain: %v", err)
	}
	if len(output.Entries) != 1 || output.Entries[0].Matched != "plan" {
		t.Fatalf("elected output = %+v", output.Entries)
	}
	if got := output.Entries[0].Binding.Props["matched"]; got != "plan" {
		t.Fatalf("matched prop = %v", got)
	}

	fallback, err := adapter.RenderSlot("app.chain", map[string]any{"mode": "other"}, slotsapi.RenderOpts{
		Fallback: slotrender.Component{Document: source, Component: "c1"},
	})
	if err != nil {
		t.Fatalf("render chain fallback: %v", err)
	}
	if !fallback.Fallback || fallback.Empty || len(fallback.Entries) != 0 || fallback.Document == nil {
		t.Fatalf("fallback output = %+v", fallback)
	}
	root := fallback.Document.Nodes[fallback.Root]
	if root == nil || len(root.Children) != 1 {
		t.Fatalf("fallback root = %+v", root)
	}

	_, err = adapter.RenderSlot("app.chain", map[string]any{"mode": "plan"}, slotsapi.RenderOpts{Overlay: true})
	requireGapFeature(t, err, slotrender.GapChainOverlay)
}

// TestBindMapsOwnerInjectAndSlotInject covers the positive props binding path.
func TestBindMapsOwnerInjectAndSlotInject(t *testing.T) {
	source := simpleIR(t)
	adapter := newAdapter(t, slotrender.Options{
		Document:      source,
		InjectContext: slotsapi.InjectContext{SessionID: "session-1", HasSession: true},
	})
	mountShell(t, adapter, childWithInject("app.single", slotsapi.KindSingle, map[string]any{"size": "large"}))

	var seen slotsapi.InjectContext
	label := slotsapi.StaticLabel("Row")
	dispose, err := adapter.Register(slotsapi.RegisterOptions{
		Name:       "app.single",
		Registrant: "injecting",
		Label:      &label,
		Inject: func(context slotsapi.InjectContext) (slotsapi.InjectResult, error) {
			seen = context
			return slotsapi.InjectResult{"badge": "new"}, nil
		},
	}, slotrender.Component{Document: source, Component: "c0"})
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	t.Cleanup(dispose)

	output, err := adapter.RenderSlot("app.single", map[string]any{
		"title":  "Hello",
		"table":  map[string]string{"key": "value"},
		"list":   []string{"x", "y"},
		"number": json.Number("3"),
		"empty":  nil,
	})
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if seen.SessionID != "session-1" || !seen.HasSession {
		t.Fatalf("inject context = %+v", seen)
	}
	binding := output.Entries[0].Binding
	if binding.Err() != nil {
		t.Fatalf("binding gaps: %v", binding.Err())
	}
	if binding.Props["title"] != "Hello" || binding.Props["badge"] != "new" || binding.Props["size"] != "large" {
		t.Fatalf("bound props = %#v", binding.Props)
	}
	if table, ok := binding.Props["table"].(map[string]any); !ok || table["key"] != "value" {
		t.Fatalf("bound table = %#v", binding.Props["table"])
	}
	if list, ok := binding.Props["list"].([]any); !ok || len(list) != 2 || list[1] != "y" {
		t.Fatalf("bound list = %#v", binding.Props["list"])
	}
	if value, ok := binding.Props["number"].(json.Number); !ok || value.String() != "3" {
		t.Fatalf("bound number = %#v", binding.Props["number"])
	}
	if value, exists := binding.Props["empty"]; !exists || value != nil {
		t.Fatalf("bound empty = %#v (present %v)", value, exists)
	}
	if binding.Label != "Row" {
		t.Fatalf("label = %q, want Row", binding.Label)
	}
}

// TestBindGapsAreExplicit checks that each unrepresentable face is a concrete
// *GapError feature, never a silent omission.
func TestBindGapsAreExplicit(t *testing.T) {
	source := simpleIR(t)

	newSingle := func(t *testing.T, options slotrender.Options, register slotsapi.RegisterOptions, component any) *slotrender.Adapter {
		t.Helper()
		if options.Document == nil {
			options.Document = source
		}
		adapter := newAdapter(t, options)
		mountShell(t, adapter, child("app.single", slotsapi.KindSingle))
		register.Name = "app.single"
		if register.Registrant == "" {
			register.Registrant = "test"
		}
		dispose, err := adapter.Register(register, component)
		if err != nil {
			t.Fatalf("register: %v", err)
		}
		t.Cleanup(dispose)
		return adapter
	}

	t.Run("inject hooks", func(t *testing.T) {
		source := fakeSource{value: 1}
		adapter := newSingle(t, slotrender.Options{}, slotsapi.RegisterOptions{
			Inject: func(slotsapi.InjectContext) (slotsapi.InjectResult, error) {
				return slotsapi.InjectResult{
					slotsapi.HooksKey: slotsapi.HooksSources{
						"status": slotsapi.EraseHookSource[any](source),
					},
				}, nil
			},
		}, slotrender.Component{Document: simpleIR(t), Component: "c0"})
		_, err := adapter.RenderSlot("app.single", nil)
		gaps := requireGapFeature(t, err, slotrender.GapInjectHooks)
		if !strings.Contains(fmt.Sprint(gaps), "useStatus") {
			t.Fatalf("inject gap does not name useStatus: %v", gaps)
		}
	})

	t.Run("store seat", func(t *testing.T) {
		handle := &slotsapi.StoreHandle[int]{Spec: slotsapi.StoreSpec[int]{Init: func() int { return 0 }}}
		adapter := newSingle(t, slotrender.Options{}, slotsapi.RegisterOptions{Store: handle}, slotrender.Component{Document: source, Component: "c0"})
		entry := onlyEntry(t, adapter.Registry(), "app.single")
		binding, bindErr := adapter.Bind(entry, slotrender.BindOptions{Slot: slotsapi.SlotSpec{Kind: slotsapi.KindSingle, Scope: slotsapi.ScopeRoot}})
		requireGapFeature(t, bindErr, slotrender.GapStoreSeat)
		if binding.StoreForm != "handle" {
			t.Fatalf("store form = %q, want handle", binding.StoreForm)
		}
		_, err := adapter.RenderSlot("app.single", nil)
		requireGapFeature(t, err, slotrender.GapStoreSeat)
	})

	t.Run("hook context", func(t *testing.T) {
		adapter := newSingle(t, slotrender.Options{}, slotsapi.RegisterOptions{}, slotrender.Component{Document: source, Component: "c0"})
		_, err := adapter.RenderSlot("app.single", nil, slotsapi.RenderOpts{HookContext: struct{}{}})
		requireGapFeature(t, err, slotrender.GapHookContext)
	})

	t.Run("owner function", func(t *testing.T) {
		adapter := newSingle(t, slotrender.Options{}, slotsapi.RegisterOptions{}, slotrender.Component{Document: source, Component: "c0"})
		_, err := adapter.RenderSlot("app.single", map[string]any{"fn": func() {}})
		requireGapFeature(t, err, slotrender.GapOwnerProps)
	})

	t.Run("owner structural marker", func(t *testing.T) {
		adapter := newSingle(t, slotrender.Options{}, slotsapi.RegisterOptions{}, slotrender.Component{Document: source, Component: "c0"})
		_, err := adapter.RenderSlot("app.single", map[string]any{"value": map[string]any{"node": "r0"}})
		requireGapFeature(t, err, slotrender.GapOwnerProps)
	})

	t.Run("slot inject hooks", func(t *testing.T) {
		adapter := newAdapter(t, slotrender.Options{Document: source})
		mountShell(t, adapter, childWithInject("app.single", slotsapi.KindSingle, map[string]any{
			slotsapi.HooksKey: slotsapi.HooksSources{
				"channel": slotsapi.EraseHookSource[any](fakeSource{value: "x"}),
			},
		}))
		dispose, err := adapter.Register(slotsapi.RegisterOptions{Name: "app.single"}, slotrender.Component{Document: source, Component: "c0"})
		if err != nil {
			t.Fatalf("register: %v", err)
		}
		t.Cleanup(dispose)
		_, err = adapter.RenderSlot("app.single", nil)
		requireGapFeature(t, err, slotrender.GapSlotInject)
	})

	t.Run("slot inject not a map", func(t *testing.T) {
		adapter := newAdapter(t, slotrender.Options{Document: source})
		mountShell(t, adapter, childWithInject("app.single", slotsapi.KindSingle, "not-a-face"))
		dispose, err := adapter.Register(slotsapi.RegisterOptions{Name: "app.single"}, slotrender.Component{Document: source, Component: "c0"})
		if err != nil {
			t.Fatalf("register: %v", err)
		}
		t.Cleanup(dispose)
		_, err = adapter.RenderSlot("app.single", nil)
		requireGapFeature(t, err, slotrender.GapSlotInject)
	})
}

// TestComponentValueGaps covers the component values the adapter refuses and the
// registration forms it accepts.
func TestComponentValueGaps(t *testing.T) {
	source := simpleIR(t)
	adapter := newAdapter(t, slotrender.Options{Document: source})
	mountShell(t, adapter, child("app.single", slotsapi.KindSingle))

	t.Run("unsupported value", func(t *testing.T) {
		_, err := adapter.Register(slotsapi.RegisterOptions{Name: "app.single"}, 42)
		requireGapFeature(t, err, slotrender.GapComponentValue)
		if entries := adapter.Registry().Entries("app.single"); len(entries) != 0 {
			t.Fatalf("unsupported value reached the ledger: %d entries", len(entries))
		}
	})

	t.Run("component without document", func(t *testing.T) {
		fallbackless := newAdapter(t, slotrender.Options{})
		mountShell(t, fallbackless, child("app.single", slotsapi.KindSingle))
		_, err := fallbackless.Register(slotsapi.RegisterOptions{Name: "app.single"}, nativeplugin.Component{Render: "r0"})
		requireGapFeature(t, err, slotrender.GapComponentDocument)
	})

	t.Run("missing component or node", func(t *testing.T) {
		_, err := adapter.Register(slotsapi.RegisterOptions{Name: "app.single"}, slotrender.Component{Document: source, Component: "missing"})
		requireGapFeature(t, err, slotrender.GapComponentMissing)
		_, err = adapter.Register(slotsapi.RegisterOptions{Name: "app.single"}, slotrender.Component{Document: source, Node: "missing"})
		requireGapFeature(t, err, slotrender.GapComponentMissing)
	})

	t.Run("both component and node", func(t *testing.T) {
		_, err := adapter.Register(slotsapi.RegisterOptions{Name: "app.single"}, slotrender.Component{Document: source, Component: "c0", Node: "r0"})
		if err == nil || !strings.Contains(err.Error(), "exactly one") {
			t.Fatalf("ambiguous component error = %v", err)
		}
	})

	t.Run("shell render", func(t *testing.T) {
		shellOnly := newAdapter(t, slotrender.Options{Document: source})
		dispose, err := shellOnly.RegisterShell(nil, "")
		if err != nil {
			t.Fatalf("register shell: %v", err)
		}
		t.Cleanup(dispose)
		_, err = shellOnly.RenderRoot(nil)
		requireGapFeature(t, err, slotrender.GapShellEntry)
	})

	t.Run("foreign component", func(t *testing.T) {
		foreign := newAdapter(t, slotrender.Options{Document: source})
		mountShell(t, foreign, child("app.single", slotsapi.KindSingle))
		dispose, err := foreign.Registry().Register(slotsapi.RegisterOptions{Name: "app.single"}, nil)
		if err != nil {
			t.Fatalf("raw register: %v", err)
		}
		t.Cleanup(dispose)
		_, err = foreign.RenderSlot("app.single", nil)
		requireGapFeature(t, err, slotrender.GapForeignComponent)
	})

	t.Run("slot declaration value", func(t *testing.T) {
		decl := nativeplugin.SlotDecl{Name: "app.single", Component: "c1"}
		dispose, err := adapter.Register(slotsapi.RegisterOptions{Name: "app.single"}, decl)
		if err != nil {
			t.Fatalf("register slot declaration: %v", err)
		}
		t.Cleanup(dispose)
		output, err := adapter.RenderSlot("app.single", nil)
		if err != nil {
			t.Fatalf("render slot declaration: %v", err)
		}
		if len(output.Entries) != 1 || output.Entries[0].Component != "c1" {
			t.Fatalf("slot declaration output = %+v", output.Entries)
		}
	})
}

// TestMixedSourceDocuments covers the composite document rules: static trees
// merge, logic-bearing trees from several documents are refused, and conflicting
// breakpoints are reported.
func TestMixedSourceDocuments(t *testing.T) {
	staticDocument := func(name string) string {
		return `{
			"version": 0,
			"plugin": {"name": "` + name + `", "entry": "logic.js", "root": "r0"},
			"components": {"c0": {"render": "r0"}},
			"nodes": {"r0": {"kind": "text", "value": "` + name + `"}}
		}`
	}
	exprDocument := func(name string) string {
		return `{
			"version": 0,
			"plugin": {"name": "` + name + `", "entry": "logic.js", "root": "r0"},
			"components": {"c0": {"render": "r0"}},
			"nodes": {"r0": {"kind": "text", "expr": "e1"}}
		}`
	}

	t.Run("static merge", func(t *testing.T) {
		first := mustIR(t, staticDocument("first"))
		second := mustIR(t, staticDocument("second"))
		adapter := newAdapter(t, slotrender.Options{Document: first})
		mountShell(t, adapter, child("app.list", slotsapi.KindList))
		for index, ir := range []*nativeplugin.IR{first, second} {
			dispose, err := adapter.Register(slotsapi.RegisterOptions{
				Name: "app.list", ID: slotsapi.Ptr(fmt.Sprintf("row-%d", index)),
			}, slotrender.Component{Document: ir, Component: "c0"})
			if err != nil {
				t.Fatalf("register %d: %v", index, err)
			}
			t.Cleanup(dispose)
		}
		output, err := adapter.RenderSlot("app.list", nil)
		if err != nil {
			t.Fatalf("render static composite: %v", err)
		}
		if err := output.Document.Validate(); err != nil {
			t.Fatalf("composite document: %v", err)
		}
		if output.Document.Plugin.Name != "slotrender.composite" {
			t.Fatalf("composite plugin name = %q", output.Document.Plugin.Name)
		}
		if len(output.Entries) != 2 {
			t.Fatalf("composite entries = %d, want 2", len(output.Entries))
		}
	})

	t.Run("mixed logic", func(t *testing.T) {
		first := mustIR(t, exprDocument("first"))
		second := mustIR(t, exprDocument("second"))
		adapter := newAdapter(t, slotrender.Options{Document: first})
		mountShell(t, adapter, child("app.list", slotsapi.KindList))
		for index, ir := range []*nativeplugin.IR{first, second} {
			dispose, err := adapter.Register(slotsapi.RegisterOptions{
				Name: "app.list", ID: slotsapi.Ptr(fmt.Sprintf("row-%d", index)),
			}, slotrender.Component{Document: ir, Component: "c0"})
			if err != nil {
				t.Fatalf("register %d: %v", index, err)
			}
			t.Cleanup(dispose)
		}
		_, err := adapter.RenderSlot("app.list", nil)
		requireGapFeature(t, err, slotrender.GapMixedLogic)
	})

	t.Run("mixed breakpoints", func(t *testing.T) {
		breakpointDocument := func(name string, width int) string {
			return fmt.Sprintf(`{
				"version": 0,
				"plugin": {"name": %q, "entry": "logic.js", "root": "r0"},
				"breakpoints": {"md": %d},
				"styles": {"s0": {"width": 10, "media": {"md": {"width": 20}}}},
				"components": {"c0": {"render": "r0"}},
				"nodes": {"r0": {"kind": "element", "tag": "div", "style": "s0"}}
			}`, name, width)
		}
		first := mustIR(t, breakpointDocument("first", 500))
		second := mustIR(t, breakpointDocument("second", 600))
		adapter := newAdapter(t, slotrender.Options{Document: first})
		mountShell(t, adapter, child("app.list", slotsapi.KindList))
		for index, ir := range []*nativeplugin.IR{first, second} {
			dispose, err := adapter.Register(slotsapi.RegisterOptions{
				Name: "app.list", ID: slotsapi.Ptr(fmt.Sprintf("row-%d", index)),
			}, slotrender.Component{Document: ir, Component: "c0"})
			if err != nil {
				t.Fatalf("register %d: %v", index, err)
			}
			t.Cleanup(dispose)
		}
		_, err := adapter.RenderSlot("app.list", nil)
		requireGapFeature(t, err, slotrender.GapMixedBreakpoints)
	})

	t.Run("same services merge", func(t *testing.T) {
		document := func(name string) string {
			return `{
				"version": 0,
				"plugin": {"name": "` + name + `", "entry": "logic.js", "root": "r0", "inject": ["slots"]},
				"components": {"c0": {"render": "r0"}},
				"nodes": {"r0": {"kind": "text", "value": "same"}}
			}`
		}
		first := mustIR(t, document("first"))
		second := mustIR(t, document("second"))
		adapter := newAdapter(t, slotrender.Options{Document: first})
		mountShell(t, adapter, child("app.list", slotsapi.KindList))
		for index, ir := range []*nativeplugin.IR{first, second} {
			dispose, err := adapter.Register(slotsapi.RegisterOptions{
				Name: "app.list", ID: slotsapi.Ptr(fmt.Sprintf("row-%d", index)),
			}, slotrender.Component{Document: ir, Component: "c0"})
			if err != nil {
				t.Fatalf("register %d: %v", index, err)
			}
			t.Cleanup(dispose)
		}
		output, err := adapter.RenderSlot("app.list", nil)
		if err != nil {
			t.Fatalf("render composite with services: %v", err)
		}
		services, err := output.Document.Plugin.ServiceInject()
		if err != nil || len(services) != 1 || services[0] != "slots" {
			t.Fatalf("composite services = %v, %v", services, err)
		}
	})

	t.Run("mixed services", func(t *testing.T) {
		document := func(name string, inject bool) string {
			declaration := ""
			if inject {
				declaration = `, "inject": ["slots"]`
			}
			return `{
				"version": 0,
				"plugin": {"name": "` + name + `", "entry": "logic.js", "root": "r0"` + declaration + `},
				"components": {"c0": {"render": "r0"}},
				"nodes": {"r0": {"kind": "text", "value": "mixed"}}
			}`
		}
		first := mustIR(t, document("first", true))
		second := mustIR(t, document("second", false))
		adapter := newAdapter(t, slotrender.Options{Document: first})
		mountShell(t, adapter, child("app.list", slotsapi.KindList))
		for index, ir := range []*nativeplugin.IR{first, second} {
			dispose, err := adapter.Register(slotsapi.RegisterOptions{
				Name: "app.list", ID: slotsapi.Ptr(fmt.Sprintf("row-%d", index)),
			}, slotrender.Component{Document: ir, Component: "c0"})
			if err != nil {
				t.Fatalf("register %d: %v", index, err)
			}
			t.Cleanup(dispose)
		}
		_, err := adapter.RenderSlot("app.list", nil)
		requireGapFeature(t, err, slotrender.GapMixedPluginData)
	})
}

// TestCommandMenuMapping covers command candidate data mapping and its gaps.
func TestCommandMenuMapping(t *testing.T) {
	registry := commandui.New()
	disposeCompact, err := registry.Register(commandui.CommandContribution{
		Name:        "compact",
		Label:       func() string { return "Compact" },
		Description: func() string { return "Shrink the session" },
		Icon:        "archive",
		UI: commandui.CommandUiSpec{Action: &commandui.ActionSpec{
			Run: func(commandui.Session) {},
		}},
	})
	if err != nil {
		t.Fatalf("register compact: %v", err)
	}
	t.Cleanup(disposeCompact)
	disposePopup, err := registry.Register(commandui.CommandContribution{
		Name:  "model",
		Label: func() string { return "Model" },
		UI:    commandui.CommandUiSpec{PopupSelect: &commandui.PopupSelectSpec{}},
	})
	if err != nil {
		t.Fatalf("register model: %v", err)
	}
	t.Cleanup(disposePopup)

	disposeDecoration, err := registry.Decorate(commandui.CommandDecoration{
		Name: "help",
		UI: commandui.CommandUiSpec{Action: &commandui.ActionSpec{
			Run: func(commandui.Session) {},
		}},
	})
	if err != nil {
		t.Fatalf("decorate help: %v", err)
	}
	t.Cleanup(disposeDecoration)

	hosts := []commandui.HostCommand{{Name: "help", Label: "Help", Description: "Show help"}}
	mapping, err := slotrender.CommandMenuFrom(registry, hosts, nil)
	if err != nil {
		// The mapping is data-complete; the error is the explicit gap report.
		gaps, ok := slotrender.GapsOf(err)
		if !ok {
			t.Fatalf("command mapping error = %v, want a *GapError", err)
		}
		if len(gaps) != 3 {
			t.Fatalf("command gaps = %+v, want three behavior closures", gaps)
		}
	}
	if mapping == nil || mapping.Node == nil || mapping.Node.Ref != slotrender.CommandMenuPrimitive {
		t.Fatalf("command node = %+v", mapping)
	}
	if len(mapping.Gaps) != 3 {
		t.Fatalf("mapping gaps = %+v, want 3", mapping.Gaps)
	}
	for _, gap := range mapping.Gaps {
		if gap.Feature != slotrender.GapCommandUI {
			t.Fatalf("unexpected command gap %+v", gap)
		}
	}
	items := mapping.Items()
	if len(items) != 3 {
		t.Fatalf("command items = %d, want 3", len(items))
	}
	labels := make([]string, 0, len(items))
	for _, item := range items {
		row, ok := item.(map[string]any)
		if !ok {
			t.Fatalf("command row = %T, want object", item)
		}
		labels = append(labels, fmt.Sprint(row["label"]))
	}
	if got, want := strings.Join(labels, ","), "Help,Compact,Model"; got != want {
		t.Fatalf("command labels = %q, want %q", got, want)
	}
	hostRow := items[0].(map[string]any)
	if hostRow["host"] != true || hostRow["decoration"] != "action" {
		t.Fatalf("host row = %#v", hostRow)
	}
	if _, marshalErr := json.Marshal(mapping.Node); marshalErr != nil {
		t.Fatalf("command node is not JSON data: %v", marshalErr)
	}

	dataOnly, err := slotrender.CommandMenu([]commandui.Candidate{{Name: "help", Label: "Help", Host: true}})
	requireNoGap(t, err)
	if len(dataOnly.Gaps) != 0 || len(dataOnly.Items()) != 1 {
		t.Fatalf("data-only mapping = %+v", dataOnly)
	}
}

// TestContextMenuMapping covers context-menu item mapping, nesting and Run gaps.
func TestContextMenuMapping(t *testing.T) {
	registry := contextmenus.New()
	disposeFirst, err := registry.Register(contextmenus.Menu{
		Scope: contextmenus.ScopeSession,
		Items: []contextmenus.Item{
			{ID: "export", Label: "Export", IconKey: "download", Run: func(contextmenus.Session) {}},
			{ID: "more", Label: "More", Submenu: []contextmenus.Item{
				{ID: "raw", Label: "Raw", Run: func(contextmenus.Session) {}},
			}},
		},
	})
	if err != nil {
		t.Fatalf("register first menu: %v", err)
	}
	t.Cleanup(disposeFirst)
	disposeSecond, err := registry.Register(contextmenus.Menu{
		Scope: contextmenus.ScopeSession,
		Items: []contextmenus.Item{
			{ID: "close", Label: "Close", Disabled: true, SeparatorBefore: true, Run: func(contextmenus.Session) {}},
		},
	})
	if err != nil {
		t.Fatalf("register second menu: %v", err)
	}
	t.Cleanup(disposeSecond)

	mapping, err := slotrender.ContextMenuFrom(registry, contextmenus.ScopeSession)
	gaps, ok := slotrender.GapsOf(err)
	if !ok {
		t.Fatalf("context menu error = %v, want a *GapError", err)
	}
	if len(gaps) != 3 {
		t.Fatalf("context menu gaps = %+v, want 3", gaps)
	}
	for _, gap := range gaps {
		if gap.Feature != slotrender.GapMenuRun {
			t.Fatalf("unexpected context menu gap %+v", gap)
		}
	}
	if mapping == nil || mapping.Node == nil || mapping.Node.Ref != slotrender.ContextMenuPrimitive {
		t.Fatalf("context menu node = %+v", mapping)
	}
	if mapping.Node.Props["scope"] != "session" {
		t.Fatalf("scope prop = %v", mapping.Node.Props["scope"])
	}
	items := mapping.Items()
	if len(items) != 3 {
		t.Fatalf("context menu items = %d, want 3", len(items))
	}
	more := items[1].(map[string]any)
	submenu, ok := more["submenu"].([]any)
	if !ok || len(submenu) != 1 {
		t.Fatalf("more submenu = %#v", more["submenu"])
	}
	subRow := submenu[0].(map[string]any)
	if subRow["id"] != "raw" || subRow["label"] != "Raw" {
		t.Fatalf("submenu row = %#v", subRow)
	}
	last := items[2].(map[string]any)
	if last["disabled"] != true || last["separatorBefore"] != true {
		t.Fatalf("close row = %#v", last)
	}
	if _, marshalErr := json.Marshal(mapping.Node); marshalErr != nil {
		t.Fatalf("context menu node is not JSON data: %v", marshalErr)
	}

	if _, err := slotrender.ContextMenu("", nil); err == nil {
		t.Fatal("empty context menu scope was accepted")
	}
}

// TestNestedComponentGraphIsCopied covers the reachable-subgraph copy: a
// component reference, a node-valued prop and a media-patched style all travel
// under namespaced ids.
func TestNestedComponentGraphIsCopied(t *testing.T) {
	source := mustIR(t, `{
		"version": 0,
		"plugin": {"name": "@test/nested", "entry": "logic.js", "root": "r0"},
		"breakpoints": {"md": 500},
		"styles": {"s0": {"width": 10, "media": {"md": {"width": 20}}}},
		"components": {"c0": {"render": "r0"}, "c1": {"render": "r1"}},
		"nodes": {
			"r0": {"kind": "component", "ref": "c1", "props": {"child": {"node": "r2"}}},
			"r1": {"kind": "element", "tag": "div", "style": "s0", "children": ["t0"]},
			"t0": {"kind": "text", "value": "nested"},
			"r2": {"kind": "element", "tag": "span", "children": ["t1"]},
			"t1": {"kind": "text", "value": "prop node"}
		}
	}`)
	adapter := newAdapter(t, slotrender.Options{Document: source})
	mountShell(t, adapter, child("app.nested", slotsapi.KindSingle))
	dispose, err := adapter.Register(slotsapi.RegisterOptions{Name: "app.nested"}, slotrender.Component{Document: source, Component: "c0"})
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	t.Cleanup(dispose)

	output, err := adapter.RenderSlot("app.nested", nil)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	document := output.Document
	if document.Breakpoints["md"] != 500 {
		t.Fatalf("breakpoints = %+v", document.Breakpoints)
	}
	componentID, component := componentBySuffix(t, document, "/c1")
	if component == nil || component.Render == "" || document.Nodes[component.Render] == nil {
		t.Fatalf("nested component = %+v", component)
	}
	if componentID == "c1" {
		t.Fatal("nested component kept its source id")
	}
	_, r0 := nodeBySuffix(t, document, "/r0")
	if r0.Kind != nativeplugin.KindComponent || r0.Ref != componentID {
		t.Fatalf("r0 node = %+v, want ref %q", r0, componentID)
	}
	r2ID, _ := nodeBySuffix(t, document, "/r2")
	child, ok := r0.Props["child"].(map[string]any)
	if !ok || child["node"] != r2ID {
		t.Fatalf("r0 child prop = %#v, want node %q", r0.Props["child"], r2ID)
	}
	r1ID, r1 := nodeBySuffix(t, document, "/r1")
	if r1.Style == "" || document.Styles[r1.Style] == nil {
		t.Fatalf("r1 style = %q (styles %v)", r1.Style, document.Styles)
	}
	if _, exists := document.Nodes[r1ID]; !exists {
		t.Fatalf("r1 node %q missing", r1ID)
	}
	if _, exists := document.Styles["s0"]; exists {
		t.Fatal("source style id s0 leaked into the output")
	}
	if err := document.Validate(); err != nil {
		t.Fatalf("nested document: %v", err)
	}
	// Source ids stay untouched.
	if source.Nodes["r0"].Ref != "c1" {
		t.Fatalf("source r0 ref = %q", source.Nodes["r0"].Ref)
	}
	if node, ok := source.Nodes["r0"].Props["child"].(map[string]any); !ok || node["node"] != "r2" {
		t.Fatalf("source r0 prop = %#v", source.Nodes["r0"].Props["child"])
	}
}

func nodeBySuffix(t *testing.T, document *nativeplugin.IR, suffix string) (string, *nativeplugin.Node) {
	t.Helper()
	for id, node := range document.Nodes {
		if strings.HasSuffix(id, suffix) {
			return id, node
		}
	}
	t.Fatalf("no node id ending in %q", suffix)
	return "", nil
}

func componentBySuffix(t *testing.T, document *nativeplugin.IR, suffix string) (string, *nativeplugin.Component) {
	t.Helper()
	for id, component := range document.Components {
		if strings.HasSuffix(id, suffix) {
			return id, component
		}
	}
	t.Fatalf("no component id ending in %q", suffix)
	return "", nil
}

// TestHooksAreCopiedPerRegistration checks that each occurrence gets its own
// engine component identity while carrying the source hooks.
func TestHooksAreCopiedPerRegistration(t *testing.T) {
	source := mustIR(t, `{
		"version": 0,
		"plugin": {"name": "@test/hooks", "entry": "logic.js", "root": "r0"},
		"components": {"c0": {"render": "r0", "hooks": [
			{"kind": "state", "slot": 0, "init": 0},
			{"kind": "effect", "slot": 1, "run": "e1", "deps": ["mode"]}
		]}},
		"nodes": {"r0": {"kind": "element", "tag": "div", "children": ["t0"]}, "t0": {"kind": "text", "value": "hooks"}}
	}`)
	adapter := newAdapter(t, slotrender.Options{Document: source})
	mountShell(t, adapter, child("app.list", slotsapi.KindList))
	for _, id := range []string{"a", "b"} {
		dispose, err := adapter.Register(slotsapi.RegisterOptions{
			Name: "app.list", ID: slotsapi.Ptr(id),
		}, slotrender.Component{Document: source, Component: "c0"})
		if err != nil {
			t.Fatalf("register %s: %v", id, err)
		}
		t.Cleanup(dispose)
	}
	output, err := adapter.RenderSlot("app.list", nil)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if len(output.Entries) != 2 {
		t.Fatalf("entries = %d", len(output.Entries))
	}
	first, second := output.Entries[0].EngineComponent, output.Entries[1].EngineComponent
	if first == second {
		t.Fatalf("occurrences share engine component %q", first)
	}
	for _, id := range []string{first, second} {
		definition := output.Document.Components[id]
		if definition == nil {
			t.Fatalf("engine component %q missing", id)
		}
		if len(definition.Hooks) != 2 {
			t.Fatalf("hooks of %q = %+v", id, definition.Hooks)
		}
		if definition.Hooks[1].EffectFunc() != "e1" || len(definition.Hooks[1].Deps) != 1 || definition.Hooks[1].Deps[0] != "mode" {
			t.Fatalf("effect hook of %q = %+v", id, definition.Hooks[1])
		}
	}
}

// TestComponentValueForms covers every accepted component value spelling.
func TestComponentValueForms(t *testing.T) {
	source := simpleIR(t)
	adapter := newAdapter(t, slotrender.Options{Document: source})
	mountShell(t, adapter,
		child("app.ir", slotsapi.KindSingle),
		child("app.native", slotsapi.KindSingle),
		child("app.node", slotsapi.KindSingle),
		child("app.value", slotsapi.KindSingle),
	)
	register := func(slot string, value any) *slotrender.Output {
		t.Helper()
		dispose, err := adapter.Register(slotsapi.RegisterOptions{Name: slot}, value)
		if err != nil {
			t.Fatalf("register %q: %v", slot, err)
		}
		t.Cleanup(dispose)
		output, err := adapter.RenderSlot(slot, nil)
		if err != nil {
			t.Fatalf("render %q: %v", slot, err)
		}
		if output.Document == nil || len(output.Entries) != 1 {
			t.Fatalf("render %q output = %+v", slot, output)
		}
		return output
	}

	whole := register("app.ir", source)
	if whole.Entries[0].Component != "" {
		t.Fatalf("whole-document component = %q", whole.Entries[0].Component)
	}
	if _, node := nodeBySuffix(t, whole.Document, "/r0"); node == nil {
		t.Fatal("whole-document source node missing")
	}

	native := register("app.native", nativeplugin.Component{Render: "r1"})
	if native.Entries[0].Component != "" {
		t.Fatalf("native component = %q", native.Entries[0].Component)
	}
	if _, node := nodeBySuffix(t, native.Document, "/r1"); node == nil {
		t.Fatal("native component source node missing")
	}

	raw := register("app.node", "r2")
	if raw.Entries[0].Component != "" {
		t.Fatalf("raw node component = %q", raw.Entries[0].Component)
	}
	if _, node := nodeBySuffix(t, raw.Document, "/r2"); node == nil {
		t.Fatal("raw node source node missing")
	}

	value := *source
	asValue := register("app.value", value)
	if asValue.Document.Plugin.Name != source.Plugin.Name {
		t.Fatalf("IR value plugin = %q", asValue.Document.Plugin.Name)
	}
}

// TestRenderOutletAndRoot covers the outlet conversion entry point and a real
// (non-shell) root registration.
func TestRenderOutletAndRoot(t *testing.T) {
	source := simpleIR(t)
	adapter := newAdapter(t, slotrender.Options{Document: source})
	mountShell(t, adapter, child("app.outlet", slotsapi.KindSingle))
	dispose, err := adapter.Register(slotsapi.RegisterOptions{Name: "app.outlet"}, slotrender.Component{Document: source, Component: "c0"})
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	t.Cleanup(dispose)

	rootOutlet, err := adapter.Registry().RenderRoot(nil)
	if err != nil {
		t.Fatalf("root outlet: %v", err)
	}
	outlet, err := rootOutlet.Entries[0].RenderSlot("app.outlet", nil)
	if err != nil {
		t.Fatalf("child outlet: %v", err)
	}
	output, err := adapter.RenderOutlet(outlet)
	if err != nil {
		t.Fatalf("RenderOutlet: %v", err)
	}
	if len(output.Entries) != 1 || output.Entries[0].Component != "c0" {
		t.Fatalf("outlet output = %+v", output.Entries)
	}

	rootAdapter := newAdapter(t, slotrender.Options{Document: source})
	if rootAdapter.Document() != source {
		t.Fatal("Document() did not return the configured document")
	}
	rootDispose, err := rootAdapter.Register(slotsapi.RegisterOptions{Name: "root"}, slotrender.Component{Document: source, Component: "c1"})
	if err != nil {
		t.Fatalf("register root: %v", err)
	}
	t.Cleanup(rootDispose)
	rootOutput, err := rootAdapter.RenderRoot(nil)
	if err != nil {
		t.Fatalf("render root: %v", err)
	}
	if rootOutput.Slot != "root" || len(rootOutput.Entries) != 1 || rootOutput.Entries[0].Component != "c1" {
		t.Fatalf("root output = %+v", rootOutput)
	}
	if viaSlot, err := rootAdapter.RenderSlot("root", nil); err != nil || viaSlot.Root != rootOutput.Root {
		t.Fatalf("RenderSlot(root) = %+v, %v", viaSlot, err)
	}
}

// TestOutputDocumentStartsNativeEngine proves the output is engine input, not a
// private shape: the native runtime starts from the composed document.
func TestOutputDocumentStartsNativeEngine(t *testing.T) {
	source := simpleIR(t)
	adapter := newAdapter(t, slotrender.Options{Document: source})
	mountShell(t, adapter, child("app.single", slotsapi.KindSingle))
	dispose, err := adapter.Register(slotsapi.RegisterOptions{Name: "app.single"}, slotrender.Component{Document: source, Component: "c0"})
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	t.Cleanup(dispose)
	output, err := adapter.RenderSlot("app.single", nil)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	runtime, err := nativeplugin.New(output.Document, []byte(`(function(){ globalThis.__np = {}; })();`), nativeplugin.Options{})
	if err != nil {
		t.Fatalf("nativeplugin.New rejected the composed document: %v", err)
	}
	t.Cleanup(func() { _ = runtime.Close() })
	if runtime.IR() != output.Document {
		t.Fatal("runtime does not use the composed document")
	}
}
