package slotsapi_test

import (
	"errors"
	"strings"
	"testing"

	"dsh-mygo/internal/plugins/shared/slotsapi"
)

var (
	_ slotsapi.StoreDecl = (*slotsapi.StoreHandle[int])(nil)
	_ slotsapi.StoreDecl = slotsapi.StoreFactory(nil)
)

func child(name string, kind slotsapi.SlotKind, scope slotsapi.SlotScope) slotsapi.ChildDecl {
	return slotsapi.ChildDecl{Name: name, Spec: slotsapi.SlotSpec{Kind: kind, Scope: scope}}
}

func mustRegister(t *testing.T, registry *slotsapi.Registry, options slotsapi.RegisterOptions) func() {
	t.Helper()
	dispose, err := registry.Register(options, nil)
	if err != nil {
		t.Fatalf("Register(%q) failed: %v", options.Name, err)
	}
	return dispose
}

func mustRegisterFactory(t *testing.T, registry *slotsapi.Registry, options slotsapi.RegisterFactoryOptions) func() {
	t.Helper()
	dispose, err := registry.RegisterFactory(options, nil)
	if err != nil {
		t.Fatalf("RegisterFactory(%q) failed: %v", options.Name, err)
	}
	return dispose
}

func requireCode(t *testing.T, err error, want slotsapi.ErrorCode) *slotsapi.Error {
	t.Helper()
	if err == nil {
		t.Fatalf("error = nil, want code %q", want)
	}
	code, ok := slotsapi.ErrorCodeOf(err)
	if !ok || code != want {
		t.Fatalf("ErrorCodeOf(%v) = %q, %v; want %q", err, code, ok, want)
	}
	var target *slotsapi.Error
	if !errors.As(err, &target) {
		t.Fatalf("error = %T %v, want *slotsapi.Error", err, err)
	}
	if target.Code != want {
		t.Fatalf("error code = %q (%v), want %q", target.Code, err, want)
	}
	if target.Error() != target.Message || target.Error() == "" {
		t.Fatalf("Error() = %q, Message = %q", target.Error(), target.Message)
	}
	return target
}

func requireMessage(t *testing.T, target *slotsapi.Error, substrings ...string) {
	t.Helper()
	for _, substring := range substrings {
		if !strings.Contains(target.Message, substring) {
			t.Fatalf("error message = %q, want it to contain %q", target.Message, substring)
		}
	}
}

// mountFrame registers the root frame the tests contribute into. It returns the
// frame disposer.
func mountFrame(t *testing.T, registry *slotsapi.Registry) func() {
	t.Helper()
	return mustRegister(t, registry, slotsapi.RegisterOptions{
		Name: "root",
		Children: slotsapi.ChildrenDecl{
			child("test.single", slotsapi.KindSingle, slotsapi.ScopeRoot),
			child("test.session", slotsapi.KindSingle, slotsapi.ScopeSession),
			child("test.session.list", slotsapi.KindList, slotsapi.ScopeSession),
			child("test.list", slotsapi.KindList, slotsapi.ScopeRoot),
			child("test.keyed", slotsapi.KindKeyed, slotsapi.ScopeSession),
			child("test.chain", slotsapi.KindChain, slotsapi.ScopeSession),
			child("test.hoc", slotsapi.KindHoc, slotsapi.ScopeRoot),
			child("test.hoc.keyed", slotsapi.KindHoc, slotsapi.ScopeRoot),
		},
	})
}

func entryIDs(entries []*slotsapi.StoredEntry) []string {
	ids := make([]string, len(entries))
	for index, entry := range entries {
		ids[index], _ = entry.IDValue()
	}
	return ids
}

func entryKeys(entries []*slotsapi.StoredEntry) []string {
	keys := make([]string, len(entries))
	for index, entry := range entries {
		keys[index], _ = entry.KeyValue()
	}
	return keys
}

func entryRegistrants(entries []*slotsapi.StoredEntry) []string {
	registrants := make([]string, len(entries))
	for index, entry := range entries {
		registrants[index] = entry.Registrant
	}
	return registrants
}

func equalStrings(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}

func requireStrings(t *testing.T, label string, got, want []string) {
	t.Helper()
	if !equalStrings(got, want) {
		t.Fatalf("%s = %q, want %q", label, got, want)
	}
}

func TestRootSeedAndDeclarationGate(t *testing.T) {
	registry := slotsapi.NewRegistry()

	spec, ok := registry.Spec("root")
	if !ok {
		t.Fatal("root spec missing")
	}
	if spec.Kind != slotsapi.KindSingle || spec.Scope != slotsapi.ScopeRoot {
		t.Fatalf("root spec = %+v, want single/root", spec)
	}
	if epoch := registry.DeclarationEpoch("root"); epoch != 1 {
		t.Fatalf("root declaration epoch = %d, want 1", epoch)
	}
	if version := registry.Version("root"); version != 0 {
		t.Fatalf("root version = %d, want 0 before any mutation", version)
	}
	if entries := registry.Entries("root"); len(entries) != 0 {
		t.Fatalf("root entries = %d, want 0", len(entries))
	}

	// Registering into an undeclared slot fails; the parent children table is
	// the only declaration surface.
	dispose, err := registry.Register(slotsapi.RegisterOptions{Name: "test.single"}, nil)
	if dispose != nil {
		t.Fatal("disposer was non-nil on error")
	}
	requireMessage(t, requireCode(t, err, slotsapi.CodeSlotUndeclared), "not declared")
	if _, ok := registry.Spec("test.single"); ok {
		t.Fatal("undeclared registration created a spec")
	}

	// The ctx-level root render requires a root registration.
	if _, err := registry.RenderRoot(nil); err == nil {
		t.Fatal("RenderRoot succeeded without a root registration")
	} else {
		requireCode(t, err, slotsapi.CodeRootNotRegistered)
	}

	frame := mountFrame(t, registry)
	t.Cleanup(frame)
	outlet, err := registry.RenderRoot(map[string]any{"k": "v"})
	if err != nil {
		t.Fatalf("RenderRoot: %v", err)
	}
	if outlet.Key != "root" || len(outlet.Entries) != 1 {
		t.Fatalf("root outlet = %+v, want one entry", outlet)
	}
	if outlet.Spec.Kind != slotsapi.KindSingle || outlet.Spec.Scope != slotsapi.ScopeRoot {
		t.Fatalf("root outlet spec = %+v", outlet.Spec)
	}

	// root is single: a second registration at the same priority fails, a
	// different priority shadows it.
	if _, err := registry.Register(slotsapi.RegisterOptions{Name: "root", Registrant: "late"}, nil); err == nil {
		t.Fatal("second root registration at priority 0 was accepted")
	} else {
		target := requireCode(t, err, slotsapi.CodeCellConflict)
		requireMessage(t, target, "already has a registration", "lowest renders")
		if target.Slot != "root" {
			t.Fatalf("error slot = %q, want root", target.Slot)
		}
	}
	shadow := mustRegister(t, registry, slotsapi.RegisterOptions{Name: "root", Priority: slotsapi.Ptr(-1), Registrant: "shadow"})
	if entries := registry.EntriesOfSlot("root"); len(entries) != 1 || entries[0].Registrant != "shadow" {
		t.Fatalf("root shadow winner = %+v", entries)
	}
	shadow()
	registry.Flush()

	frame()
	if entries := registry.Entries("root"); len(entries) != 0 {
		t.Fatalf("root entries after dispose = %d, want 0", len(entries))
	}
	if _, err := registry.RenderRoot(nil); err == nil {
		t.Fatal("RenderRoot succeeded after the root disposer ran")
	}
	// The seat is reusable after disposal.
	remount := mountFrame(t, registry)
	remount()
}

func TestRegisterUndeclaredSlotFails(t *testing.T) {
	registry := slotsapi.NewRegistry()
	dispose, err := registry.Register(slotsapi.RegisterOptions{Name: "test.single"}, nil)
	if dispose != nil {
		t.Fatal("disposer was non-nil on error")
	}
	target := requireCode(t, err, slotsapi.CodeSlotUndeclared)
	requireMessage(t, target, "not declared", "children table")
	if target.Slot != "test.single" {
		t.Fatalf("error slot = %q", target.Slot)
	}
}

func TestChildrenDeclaration(t *testing.T) {
	registry := slotsapi.NewRegistry()
	frame := mountFrame(t, registry)
	defer frame()

	spec, ok := registry.Spec("test.session")
	if !ok || spec.Kind != slotsapi.KindSingle || spec.Scope != slotsapi.ScopeSession {
		t.Fatalf("test.session spec = %+v, %v", spec, ok)
	}
	if epoch := registry.DeclarationEpoch("test.session"); epoch != 1 {
		t.Fatalf("test.session declaration epoch = %d, want 1", epoch)
	}
	seat := mustRegister(t, registry, slotsapi.RegisterOptions{Name: "test.session"})
	seat()

	// One declarer per key: the second declaration names the first.
	first := mustRegister(t, registry, slotsapi.RegisterOptions{
		Name:       "test.single",
		Registrant: "first",
		Children:   slotsapi.ChildrenDecl{child("test.detail", slotsapi.KindSingle, slotsapi.ScopeRoot)},
	})
	defer first()
	_, err := registry.Register(slotsapi.RegisterOptions{
		Name:       "test.list",
		ID:         slotsapi.Ptr("row"),
		Registrant: "imposter",
		Children:   slotsapi.ChildrenDecl{child("test.detail", slotsapi.KindSingle, slotsapi.ScopeRoot)},
	}, nil)
	target := requireCode(t, err, slotsapi.CodeSlotAlreadyDeclared)
	requireMessage(t, target, "already declared", `test.detail`, `an entry in "test.single"`, "(first)")

	// Duplicate keys inside one table and invalid kind/scope are rejected
	// before anything is committed.
	_, err = registry.Register(slotsapi.RegisterOptions{
		Name: "test.list",
		ID:   slotsapi.Ptr("dup"),
		Children: slotsapi.ChildrenDecl{
			child("test.dup", slotsapi.KindSingle, slotsapi.ScopeRoot),
			child("test.dup", slotsapi.KindSingle, slotsapi.ScopeRoot),
		},
	}, nil)
	requireMessage(t, requireCode(t, err, slotsapi.CodeInvalidDeclaration), "twice")
	if _, ok := registry.Spec("test.dup"); ok {
		t.Fatal("duplicate declaration committed the child spec")
	}

	_, err = registry.Register(slotsapi.RegisterOptions{
		Name:     "test.list",
		ID:       slotsapi.Ptr("bad-kind"),
		Children: slotsapi.ChildrenDecl{{Name: "test.bad", Spec: slotsapi.SlotSpec{Kind: "bogus", Scope: slotsapi.ScopeRoot}}},
	}, nil)
	requireMessage(t, requireCode(t, err, slotsapi.CodeInvalidDeclaration), "invalid kind")

	_, err = registry.Register(slotsapi.RegisterOptions{
		Name:     "test.list",
		ID:       slotsapi.Ptr("bad-scope"),
		Children: slotsapi.ChildrenDecl{{Name: "test.bad", Spec: slotsapi.SlotSpec{Kind: slotsapi.KindSingle, Scope: "galaxy"}}},
	}, nil)
	requireMessage(t, requireCode(t, err, slotsapi.CodeInvalidDeclaration), "invalid scope")

	// A SlotMap composes the same table deterministically, sorted by key.
	ownerMap := slotsapi.SlotMap{
		"test.zeta":  {Kind: slotsapi.KindList, Scope: slotsapi.ScopeSession, Inline: true},
		"test.alpha": {Kind: slotsapi.KindSingle, Scope: slotsapi.ScopeRoot},
	}
	children := ownerMap.Children()
	requireStrings(t, "SlotMap children", children.Names(), []string{"test.alpha", "test.zeta"})
	if children[1].Spec.Kind != slotsapi.KindList || !children[1].Spec.Inline || children[1].Spec.Scope != slotsapi.ScopeSession {
		t.Fatalf("SlotMap children[1] = %+v", children[1])
	}
	mapped := mustRegister(t, registry, slotsapi.RegisterOptions{
		Name:     "test.list",
		ID:       slotsapi.Ptr("mapped"),
		Children: children,
	})
	defer mapped()
	if spec, ok := registry.Spec("test.alpha"); !ok || spec.Kind != slotsapi.KindSingle {
		t.Fatalf("SlotMap-declared child spec = %+v, %v", spec, ok)
	}

	// The built-in root is already declared: no entry may steal it.
	_, err = registry.Register(slotsapi.RegisterOptions{
		Name:     "test.list",
		ID:       slotsapi.Ptr("root-steal"),
		Children: slotsapi.ChildrenDecl{child("root", slotsapi.KindSingle, slotsapi.ScopeRoot)},
	}, nil)
	requireMessage(t, requireCode(t, err, slotsapi.CodeSlotAlreadyDeclared), "(built-in)")
}

func TestDisposerCascadeAndHMR(t *testing.T) {
	registry := slotsapi.NewRegistry()
	frame := mountFrame(t, registry)

	childEntry := mustRegister(t, registry, slotsapi.RegisterOptions{
		Name:     "test.single",
		Children: slotsapi.ChildrenDecl{child("test.grandchild", slotsapi.KindSingle, slotsapi.ScopeRoot)},
	})
	grandchild := mustRegister(t, registry, slotsapi.RegisterOptions{
		Name:     "test.grandchild",
		Children: slotsapi.ChildrenDecl{child("test.great", slotsapi.KindSingle, slotsapi.ScopeRoot)},
	})
	great := mustRegister(t, registry, slotsapi.RegisterOptions{Name: "test.great"})
	grandchildEntries := registry.Entries("test.grandchild")
	if len(grandchildEntries) != 1 {
		t.Fatalf("grandchild entries = %d, want 1", len(grandchildEntries))
	}
	grandchildEntry := grandchildEntries[0]
	if entries := registry.Entries("test.great"); len(entries) != 1 {
		t.Fatalf("great-grandchild entries = %d, want 1", len(entries))
	}
	epochBefore := registry.DeclarationEpoch("test.single")

	frame()

	if _, ok := registry.Spec("test.single"); ok {
		t.Fatal("test.single spec survived the declaring entry's disposal")
	}
	if _, ok := registry.Spec("test.grandchild"); ok {
		t.Fatal("test.grandchild spec survived the recursive cascade")
	}
	if _, ok := registry.Spec("test.great"); ok {
		t.Fatal("test.great spec survived the recursive cascade")
	}
	if entries := registry.Entries("test.single"); len(entries) != 0 {
		t.Fatalf("test.single entries = %d, want 0", len(entries))
	}
	if entries := registry.Entries("test.grandchild"); len(entries) != 0 {
		t.Fatalf("test.grandchild entries = %d, want 0", len(entries))
	}
	if entries := registry.Entries("test.great"); len(entries) != 0 {
		t.Fatalf("test.great entries = %d, want 0", len(entries))
	}
	if grandchildEntry.IsLive() {
		t.Fatal("cascaded grandchild entry still reports live")
	}
	// Stale disposers after the cascade are no-ops.
	grandchild()
	great()
	childEntry()
	// Slots return to undeclared: contributing again fails until redeclared.
	if _, err := registry.Register(slotsapi.RegisterOptions{Name: "test.grandchild"}, nil); err == nil {
		t.Fatal("contribution after collapse was accepted")
	} else {
		requireCode(t, err, slotsapi.CodeSlotUndeclared)
	}
	if epoch := registry.DeclarationEpoch("test.single"); epoch <= epochBefore {
		t.Fatalf("declaration epoch = %d, want > %d after collapse", epoch, epochBefore)
	}

	// HMR: redeclare and reuse the same cells.
	reframe := mountFrame(t, registry)
	defer reframe()
	if _, ok := registry.Spec("test.single"); !ok {
		t.Fatal("test.single was not redeclared")
	}
	// Idempotent disposers.
	reframe()
	reframe()
	if entries := registry.Entries("root"); len(entries) != 0 {
		t.Fatalf("root entries after double dispose = %d, want 0", len(entries))
	}

	// Disposing and re-registering the same cell (the HMR contribution swap)
	// frees the seat.
	finalFrame := mountFrame(t, registry)
	defer finalFrame()
	first := mustRegister(t, registry, slotsapi.RegisterOptions{Name: "test.list", ID: slotsapi.Ptr("a")})
	first()
	if entries := registry.Entries("test.list"); len(entries) != 0 {
		t.Fatalf("test.list entries after dispose = %d, want 0", len(entries))
	}
	second := mustRegister(t, registry, slotsapi.RegisterOptions{Name: "test.list", ID: slotsapi.Ptr("a")})
	second()
}

func TestSingleKind(t *testing.T) {
	registry := slotsapi.NewRegistry()
	frame := mountFrame(t, registry)
	defer frame()

	mustRegister(t, registry, slotsapi.RegisterOptions{Name: "test.single", Priority: slotsapi.Ptr(10), Registrant: "high"})
	low := mustRegister(t, registry, slotsapi.RegisterOptions{Name: "test.single", Priority: slotsapi.Ptr(0), Registrant: "low"})
	if _, err := registry.Register(slotsapi.RegisterOptions{Name: "test.single", Priority: slotsapi.Ptr(0)}, nil); err == nil {
		t.Fatal("second registration at an occupied priority was accepted")
	} else {
		requireCode(t, err, slotsapi.CodeCellConflict)
	}
	ledger := registry.Entries("test.single")
	requireStrings(t, "single ledger", entryRegistrants(ledger), []string{"low", "high"})
	winners := registry.EntriesOfSlot("test.single")
	requireStrings(t, "single winners", entryRegistrants(winners), []string{"low"})
	// Disposing the winner restores the shadowed survivor.
	low()
	registry.Flush()
	requireStrings(t, "single winners after dispose", entryRegistrants(registry.EntriesOfSlot("test.single")), []string{"high"})
}

func TestKeyedKind(t *testing.T) {
	registry := slotsapi.NewRegistry()
	frame := mountFrame(t, registry)
	defer frame()

	_, err := registry.Register(slotsapi.RegisterOptions{Name: "test.keyed"}, nil)
	requireMessage(t, requireCode(t, err, slotsapi.CodeMissingDispatchField), "requires a key")

	mustRegister(t, registry, slotsapi.RegisterOptions{Name: "test.keyed", Key: slotsapi.Ptr("a")})
	_, err = registry.Register(slotsapi.RegisterOptions{Name: "test.keyed", Key: slotsapi.Ptr("a")}, nil)
	requireMessage(t, requireCode(t, err, slotsapi.CodeCellConflict), `key "a"`)
	mustRegister(t, registry, slotsapi.RegisterOptions{Name: "test.keyed", Key: slotsapi.Ptr("b")})
	mustRegister(t, registry, slotsapi.RegisterOptions{Name: "test.keyed", Key: slotsapi.Ptr("a"), Priority: slotsapi.Ptr(-1), Registrant: "shadow"})

	if ledger := registry.Entries("test.keyed"); len(ledger) != 3 {
		t.Fatalf("keyed ledger = %d entries, want 3", len(ledger))
	}
	requireStrings(t, "keyed winners", entryKeys(registry.EntriesOfSlot("test.keyed")), []string{"a", "b"})
	requireStrings(t, "keyed winner registrant", entryRegistrants(registry.EntriesOfSlot("test.keyed")), []string{"shadow", ""})
}

func TestListKind(t *testing.T) {
	registry := slotsapi.NewRegistry()
	frame := mountFrame(t, registry)
	defer frame()

	_, err := registry.Register(slotsapi.RegisterOptions{Name: "test.list"}, nil)
	requireMessage(t, requireCode(t, err, slotsapi.CodeMissingDispatchField), "requires an id")

	mustRegister(t, registry, slotsapi.RegisterOptions{Name: "test.list", ID: slotsapi.Ptr("c"), Order: slotsapi.Ptr(10)})
	staticLabel := slotsapi.StaticLabel("first")
	mustRegister(t, registry, slotsapi.RegisterOptions{Name: "test.list", ID: slotsapi.Ptr("a"), Label: &staticLabel})
	mustRegister(t, registry, slotsapi.RegisterOptions{Name: "test.list", ID: slotsapi.Ptr("b")})
	_, err = registry.Register(slotsapi.RegisterOptions{Name: "test.list", ID: slotsapi.Ptr("a")}, nil)
	requireMessage(t, requireCode(t, err, slotsapi.CodeCellConflict), `id "a"`)
	mustRegister(t, registry, slotsapi.RegisterOptions{Name: "test.list", ID: slotsapi.Ptr("a"), Priority: slotsapi.Ptr(-1), Registrant: "shadow"})

	requireStrings(t, "list ledger", entryIDs(registry.Entries("test.list")), []string{"a", "a", "b", "c"})
	requireStrings(t, "list winners", entryIDs(registry.EntriesOfSlot("test.list")), []string{"a", "b", "c"})
	if registrants := entryRegistrants(registry.EntriesOfSlot("test.list")); registrants[0] != "shadow" {
		t.Fatalf("list winner registrant = %q, want shadow", registrants[0])
	}

	entryByID := func(id string) *slotsapi.StoredEntry {
		for _, entry := range registry.Entries("test.list") {
			if value, _ := entry.IDValue(); value == id {
				return entry
			}
		}
		return nil
	}
	var labeled *slotsapi.StoredEntry
	for _, entry := range registry.Entries("test.list") {
		if value, _ := entry.IDValue(); value == "a" && entry.Label != nil {
			labeled = entry
		}
	}
	if labeled == nil {
		t.Fatal("labeled list entry missing")
	}
	if text, ok := labeled.LabelValue(); !ok || text != "first" {
		t.Fatalf("label = %q, %v", text, ok)
	}
	if _, ok := entryByID("b").LabelValue(); ok {
		t.Fatal("entry without a label reported one")
	}
	if order := entryByID("c").OrderValue(); order != 10 {
		t.Fatalf("order = %d, want 10", order)
	}
	if order := entryByID("b").OrderValue(); order != 0 {
		t.Fatalf("omitted order = %d, want 0", order)
	}
	reads := 0
	dynamic := slotsapi.DynamicLabel(func() string { reads++; return "dynamic" })
	if !dynamic.Dynamic() || !dynamic.IsSet() {
		t.Fatal("dynamic label does not report itself")
	}
	if missing := slotsapi.DynamicLabel(nil); missing.IsSet() || missing.Dynamic() {
		t.Fatal("DynamicLabel(nil) reported a label")
	}
	mustRegister(t, registry, slotsapi.RegisterOptions{Name: "test.list", ID: slotsapi.Ptr("d"), Label: &dynamic})
	dynamicEntry := entryByID("d")
	if text, _ := dynamicEntry.LabelValue(); text != "dynamic" {
		t.Fatalf("dynamic label = %q", text)
	}
	before := reads
	if text, _ := dynamicEntry.LabelValue(); text != "dynamic" || reads != before+1 {
		t.Fatalf("dynamic label did not re-resolve: reads %d -> %d", before, reads)
	}
	if label, ok := slotsapi.ResolveSlotLabel(nil); ok || label != "" {
		t.Fatalf("nil label resolved to %q, %v", label, ok)
	}
}

func TestHocKind(t *testing.T) {
	registry := slotsapi.NewRegistry()
	frame := mountFrame(t, registry)
	defer frame()

	_, err := registry.Register(slotsapi.RegisterOptions{Name: "test.hoc"}, nil)
	requireMessage(t, requireCode(t, err, slotsapi.CodeMissingDispatchField), "requires an id")

	mustRegister(t, registry, slotsapi.RegisterOptions{Name: "test.hoc.keyed", ID: slotsapi.Ptr("a")})
	mustRegister(t, registry, slotsapi.RegisterOptions{Name: "test.hoc.keyed", ID: slotsapi.Ptr("a"), Key: slotsapi.Ptr("ts"), Registrant: "ts"})
	mustRegister(t, registry, slotsapi.RegisterOptions{Name: "test.hoc.keyed", ID: slotsapi.Ptr("a"), Key: slotsapi.Ptr("md"), Registrant: "md"})
	_, err = registry.Register(slotsapi.RegisterOptions{Name: "test.hoc.keyed", ID: slotsapi.Ptr("a")}, nil)
	requireMessage(t, requireCode(t, err, slotsapi.CodeCellConflict), `with id "a"`)
	_, err = registry.Register(slotsapi.RegisterOptions{Name: "test.hoc.keyed", ID: slotsapi.Ptr("a"), Key: slotsapi.Ptr("ts")}, nil)
	requireMessage(t, requireCode(t, err, slotsapi.CodeCellConflict), `id "a" for key "ts"`)

	mustRegister(t, registry, slotsapi.RegisterOptions{Name: "test.hoc", ID: slotsapi.Ptr("inner"), Order: slotsapi.Ptr(10)})
	mustRegister(t, registry, slotsapi.RegisterOptions{Name: "test.hoc", ID: slotsapi.Ptr("outer")})
	_, err = registry.Register(slotsapi.RegisterOptions{Name: "test.hoc", ID: slotsapi.Ptr("outer")}, nil)
	requireMessage(t, requireCode(t, err, slotsapi.CodeCellConflict), `hoc slot "test.hoc" already has an entry with id "outer"`)
	mustRegister(t, registry, slotsapi.RegisterOptions{Name: "test.hoc", ID: slotsapi.Ptr("inner"), Priority: slotsapi.Ptr(-1), Registrant: "shadow"})

	requireStrings(t, "hoc ledger ids", entryIDs(registry.Entries("test.hoc")), []string{"inner", "outer", "inner"})
	requireStrings(t, "hoc winners", entryIDs(registry.EntriesOfSlot("test.hoc")), []string{"inner", "outer"})
	if winners := registry.EntriesOfSlot("test.hoc"); winners[0].Registrant != "shadow" {
		t.Fatalf("hoc winner registrant = %q, want shadow", winners[0].Registrant)
	}
}

func TestChainKind(t *testing.T) {
	registry := slotsapi.NewRegistry()
	frame := mountFrame(t, registry)
	defer frame()

	_, err := registry.Register(slotsapi.RegisterOptions{Name: "test.chain"}, nil)
	requireMessage(t, requireCode(t, err, slotsapi.CodeMissingDispatchField), "requires a select function")

	selectFor := func(name string) slotsapi.SelectFunc {
		return func(owner any) (any, bool) {
			if name == "a" {
				return "pick-" + name, true
			}
			return nil, false
		}
	}
	mustRegister(t, registry, slotsapi.RegisterOptions{Name: "test.chain", Select: selectFor("late"), Priority: slotsapi.Ptr(10), Registrant: "late"})
	aDispose := mustRegister(t, registry, slotsapi.RegisterOptions{Name: "test.chain", Select: selectFor("a"), Registrant: "a"})
	mustRegister(t, registry, slotsapi.RegisterOptions{Name: "test.chain", Select: selectFor("b"), Registrant: "b"})
	mustRegister(t, registry, slotsapi.RegisterOptions{Name: "test.chain", Select: selectFor("first"), Priority: slotsapi.Ptr(-1), Registrant: "first"})

	requireStrings(t, "chain ledger", entryRegistrants(registry.Entries("test.chain")), []string{"first", "a", "b", "late"})
	if all := registry.EntriesOfSlot("test.chain"); len(all) != 4 {
		t.Fatalf("chain winners = %d, want every entry", len(all))
	}

	parent := registry.Entries("root")[0]
	outlet, err := parent.RenderSlotChain("test.chain", map[string]any{"tags": []string{"x"}})
	if err != nil {
		t.Fatalf("RenderSlotChain: %v", err)
	}
	elected, matched, ok := outlet.Elect()
	if !ok || matched != "pick-a" {
		t.Fatalf("Elect = %v, %v, %v; want a / pick-a", elected, matched, ok)
	}
	if elected.Registrant != "a" {
		t.Fatalf("elected registrant = %q", elected.Registrant)
	}
	// All-decline falls back to the owner's fallback content.
	aDispose()
	declined, err := parent.RenderSlotChain("test.chain", nil)
	if err != nil {
		t.Fatalf("RenderSlotChain after dispose: %v", err)
	}
	if _, _, ok := declined.Elect(); ok {
		t.Fatal("Elect elected an entry although every selector declined")
	}
	if _, err := parent.RenderSlot("test.chain", nil); err == nil {
		t.Fatal("RenderSlot accepted a chain key")
	} else {
		requireMessage(t, requireCode(t, err, slotsapi.CodeSlotOwnership), "use RenderSlotChain")
	}
}

func TestRenderAuthorization(t *testing.T) {
	registry := slotsapi.NewRegistry()
	frame := mustRegister(t, registry, slotsapi.RegisterOptions{
		Name: "root",
		Children: slotsapi.ChildrenDecl{
			child("page", slotsapi.KindSingle, slotsapi.ScopeRoot),
			child("panel", slotsapi.KindList, slotsapi.ScopeRoot),
		},
	})
	defer frame()
	pageEntry := mustRegister(t, registry, slotsapi.RegisterOptions{
		Name:     "page",
		Children: slotsapi.ChildrenDecl{child("leaf", slotsapi.KindSingle, slotsapi.ScopeRoot)},
	})
	panelEntry := mustRegister(t, registry, slotsapi.RegisterOptions{Name: "panel", ID: slotsapi.Ptr("one")})

	page := registry.Entries("page")[0]
	panel := registry.Entries("panel")[0]
	if page == nil || panel == nil {
		t.Fatal("entries missing")
	}
	// The disposers are only needed as lifecycles here; pageEntry is exercised
	// through the frame cascade below.
	_ = pageEntry
	_ = panelEntry

	// A sibling entry may not render a key another entry declared.
	_, err := panel.RenderSlot("leaf", nil)
	requireMessage(t, requireCode(t, err, slotsapi.CodeSlotOwnership), `slot "leaf" is not declared by this entry's children`)
	_, err = page.RenderSlot("not-a-child", nil)
	requireCode(t, err, slotsapi.CodeSlotOwnership)
	_, err = page.RenderSlotChain("leaf", nil)
	requireMessage(t, requireCode(t, err, slotsapi.CodeSlotOwnership), "not chain")
	_, err = page.RenderSlotChain("missing", nil)
	requireCode(t, err, slotsapi.CodeSlotOwnership)

	// Authorized render resolves the declared spec and current occupants.
	outlet, err := page.RenderSlot("leaf", map[string]any{"owner": true}, slotsapi.RenderOpts{HookContext: "ctx"})
	if err != nil {
		t.Fatalf("authorized RenderSlot: %v", err)
	}
	if outlet.Key != "leaf" || outlet.Spec.Kind != slotsapi.KindSingle || len(outlet.Entries) != 0 {
		t.Fatalf("leaf outlet = %+v", outlet)
	}
	if outlet.Opts.HookContext != "ctx" {
		t.Fatalf("outlet hook context = %v", outlet.Opts.HookContext)
	}
	if outlet.Inline() {
		t.Fatal("non-inline slot reported inline")
	}
	leafDispose := mustRegister(t, registry, slotsapi.RegisterOptions{Name: "leaf"})
	outlet, err = page.RenderSlot("leaf", nil)
	if err != nil || len(outlet.Entries) != 1 {
		t.Fatalf("leaf outlet after registration = %+v, %v", outlet, err)
	}
	leafDispose()
	outlet, err = page.RenderSlot("leaf", nil)
	if err != nil || len(outlet.Entries) != 0 {
		t.Fatalf("leaf outlet after dispose = %+v, %v", outlet, err)
	}

	// A retained render face dies with its registration.
	frame()
	_, err = page.RenderSlot("leaf", nil)
	requireMessage(t, requireCode(t, err, slotsapi.CodeStaleAuthorization), "disposed registration")
	_, err = page.RenderSlotChain("leaf", nil)
	requireCode(t, err, slotsapi.CodeStaleAuthorization)
}

func TestFactoryDefinition(t *testing.T) {
	registry := slotsapi.NewRegistry()
	var mutated []string
	registry.OnMutate(func(key string) { mutated = append(mutated, key) })

	var storeCreations int
	factoryStore := slotsapi.StoreFactory(func() slotsapi.StoreDecl {
		storeCreations++
		return newHandle()
	})
	dispose := mustRegisterFactory(t, registry, slotsapi.RegisterFactoryOptions{
		Name:       "fx.cards",
		Scope:      slotsapi.ScopeRoot,
		Registrant: "pkg",
		Children:   slotsapi.ChildrenDecl{child("fx.cards.item", slotsapi.KindList, slotsapi.ScopeRoot)},
		Store:      factoryStore,
		Slots:      map[string]slotsapi.FactoryLocalSlotDef{"content": {Scope: slotsapi.ScopeRoot}},
	})
	requireStrings(t, "factory mutation order", mutated, []string{"fx.cards.item"})

	definition, ok := registry.Factory("fx.cards")
	if !ok {
		t.Fatal("factory definition missing")
	}
	if definition.Scope != slotsapi.ScopeRoot || definition.Registrant != "pkg" {
		t.Fatalf("factory definition = %+v", definition)
	}
	if definition.Slots["content"].Scope != slotsapi.ScopeRoot {
		t.Fatalf("factory local slots = %+v", definition.Slots)
	}
	if _, ok := registry.Spec("fx.cards.item"); !ok {
		t.Fatal("factory child spec missing")
	}
	if version := registry.FactoryVersion("fx.cards"); version != 1 {
		t.Fatalf("factory version = %d, want 1", version)
	}
	if !registry.IsFactoryLive(definition) || !definition.IsLive() {
		t.Fatal("factory definition not live")
	}
	if storeCreations != 0 {
		t.Fatalf("factory store factory ran %d times during registration, want 0", storeCreations)
	}

	// The Factory owns an ordinary child slot: a normal registration fills it.
	itemDispose := mustRegister(t, registry, slotsapi.RegisterOptions{Name: "fx.cards.item", ID: slotsapi.Ptr("row")})
	if entries := registry.Entries("fx.cards.item"); len(entries) != 1 {
		t.Fatalf("factory child entries = %d, want 1", len(entries))
	}

	// Render authorization is the definition's own children table.
	outlet, err := definition.RenderSlot("fx.cards.item", nil)
	if err != nil || len(outlet.Entries) != 1 {
		t.Fatalf("factory RenderSlot = %+v, %v", outlet, err)
	}
	_, err = definition.RenderSlot("nope", nil)
	requireMessage(t, requireCode(t, err, slotsapi.CodeSlotOwnership), "not declared by this factory")
	_, err = definition.RenderSlotChain("fx.cards.item", nil)
	requireMessage(t, requireCode(t, err, slotsapi.CodeSlotOwnership), "not chain")
	local, err := definition.LocalSlot("content")
	if err != nil || local.Scope != slotsapi.ScopeRoot {
		t.Fatalf("LocalSlot = %+v, %v", local, err)
	}
	_, err = definition.LocalSlot("missing")
	requireMessage(t, requireCode(t, err, slotsapi.CodeSlotOwnership), `local slot "missing"`, "fx.cards")

	// A second definition for a live name fails.
	_, err = registry.RegisterFactory(slotsapi.RegisterFactoryOptions{Name: "fx.cards", Scope: slotsapi.ScopeRoot}, nil)
	requireMessage(t, requireCode(t, err, slotsapi.CodeFactoryAlreadyDefined), "already has a definition")

	// Definition disposal collapses its children including their contributions.
	var factoryChanges int
	unsubscribeFactory := registry.SubscribeFactory("fx.cards", func() { factoryChanges++ })
	dispose()
	itemDispose()
	registry.Flush()
	if factoryChanges != 1 {
		t.Fatalf("factory subscription notifications = %d, want 1", factoryChanges)
	}
	unsubscribeFactory()
	if _, ok := registry.Factory("fx.cards"); ok {
		t.Fatal("factory definition survived its disposer")
	}
	if definition.IsLive() {
		t.Fatal("disposed factory still reports live")
	}
	if _, ok := registry.Spec("fx.cards.item"); ok {
		t.Fatal("factory child spec survived the disposer")
	}
	if entries := registry.Entries("fx.cards.item"); len(entries) != 0 {
		t.Fatalf("factory child entries = %d, want 0", len(entries))
	}
	if _, err := definition.RenderSlot("fx.cards.item", nil); err == nil {
		t.Fatal("disposed factory render was accepted")
	} else {
		requireMessage(t, requireCode(t, err, slotsapi.CodeStaleAuthorization), "disposed Factory")
	}
	if _, err := definition.LocalSlot("content"); err == nil {
		t.Fatal("disposed factory local slot lookup was accepted")
	}

	// Redefinition after disposal works and the version stays monotonic.
	versionBefore := registry.FactoryVersion("fx.cards")
	if versionBefore <= 1 {
		t.Fatalf("factory version = %d, want > 1 after dispose", versionBefore)
	}
	redefine := mustRegisterFactory(t, registry, slotsapi.RegisterFactoryOptions{Name: "fx.cards", Scope: slotsapi.ScopeRoot})
	if registry.FactoryVersion("fx.cards") <= versionBefore {
		t.Fatal("factory version did not advance on redefinition")
	}
	redefine()
}

func TestFactoryDeclarationValidation(t *testing.T) {
	registry := slotsapi.NewRegistry()
	frame := mountFrame(t, registry)
	defer frame()

	mustRegister(t, registry, slotsapi.RegisterOptions{Name: "test.single"})
	_, err := registry.RegisterFactory(slotsapi.RegisterFactoryOptions{
		Name:     "fx.dup",
		Scope:    slotsapi.ScopeRoot,
		Children: slotsapi.ChildrenDecl{child("test.single", slotsapi.KindSingle, slotsapi.ScopeRoot)},
	}, nil)
	requireMessage(t, requireCode(t, err, slotsapi.CodeSlotAlreadyDeclared), "already declared", "test.single")

	_, err = registry.RegisterFactory(slotsapi.RegisterFactoryOptions{Name: "fx.bad-scope", Scope: "bogus"}, nil)
	requireMessage(t, requireCode(t, err, slotsapi.CodeInvalidDeclaration), "invalid scope")

	_, err = registry.RegisterFactory(slotsapi.RegisterFactoryOptions{
		Name:  "fx.bad-local",
		Scope: slotsapi.ScopeRoot,
		Slots: map[string]slotsapi.FactoryLocalSlotDef{"": {Scope: slotsapi.ScopeRoot}},
	}, nil)
	requireMessage(t, requireCode(t, err, slotsapi.CodeInvalidDeclaration), "empty name")

	_, err = registry.RegisterFactory(slotsapi.RegisterFactoryOptions{
		Name:  "fx.bad-local-scope",
		Scope: slotsapi.ScopeRoot,
		Slots: map[string]slotsapi.FactoryLocalSlotDef{"content": {Scope: "bogus"}},
	}, nil)
	requireMessage(t, requireCode(t, err, slotsapi.CodeInvalidDeclaration), "local slot", "invalid scope")

	_, err = registry.RegisterFactory(slotsapi.RegisterFactoryOptions{
		Name:     "fx.bad-child",
		Scope:    slotsapi.ScopeRoot,
		Children: slotsapi.ChildrenDecl{{Name: "fx.bad", Spec: slotsapi.SlotSpec{Kind: "bogus", Scope: slotsapi.ScopeRoot}}},
	}, nil)
	requireMessage(t, requireCode(t, err, slotsapi.CodeInvalidDeclaration), "invalid kind")
}

func TestStoreScopePinning(t *testing.T) {
	registry := slotsapi.NewRegistry()
	frame := mountFrame(t, registry)
	defer frame()

	handle := newHandle()
	first := mustRegister(t, registry, slotsapi.RegisterOptions{Name: "test.session", Store: handle})
	_, err := registry.Register(slotsapi.RegisterOptions{Name: "test.single", Store: handle}, nil)
	requireMessage(t, requireCode(t, err, slotsapi.CodeStoreScopeConflict), "one handle, one scope", `"session"`, `"root"`)

	// The same handle under the same scope is fine; the pin survives until the
	// last holder unloads.
	second := mustRegister(t, registry, slotsapi.RegisterOptions{Name: "test.session.list", ID: slotsapi.Ptr("one"), Store: handle})
	first()
	if _, err := registry.Register(slotsapi.RegisterOptions{Name: "test.single", Store: handle}, nil); err == nil {
		t.Fatal("pin released while a holder remained")
	}
	second()
	rootSeat := mustRegister(t, registry, slotsapi.RegisterOptions{Name: "test.single", Store: handle})
	rootSeat()

	// Store factories are exempt: the framework mints per-entry instances.
	factory := slotsapi.StoreFactory(func() slotsapi.StoreDecl { return newHandle() })
	mustRegister(t, registry, slotsapi.RegisterOptions{Name: "test.session", Store: factory})
	mustRegister(t, registry, slotsapi.RegisterOptions{Name: "test.single", Store: factory})

	// A shared handle already mounted under a session scope cannot be pinned by
	// a root-scope factory either.
	shared := newHandle()
	mustRegister(t, registry, slotsapi.RegisterOptions{Name: "test.session.list", ID: slotsapi.Ptr("two"), Store: shared})
	_, err = registry.RegisterFactory(slotsapi.RegisterFactoryOptions{Name: "fx.shared", Scope: slotsapi.ScopeRoot, Store: shared}, nil)
	requireMessage(t, requireCode(t, err, slotsapi.CodeStoreScopeConflict), "factory", "one handle, one scope")
	// The factory itself (not a shared handle) is always accepted.
	mustRegisterFactory(t, registry, slotsapi.RegisterFactoryOptions{Name: "fx.exclusive", Scope: slotsapi.ScopeRoot, Store: factory})

	// A cascade releases the store pins of collapsed child entries.
	frame()
	frame2 := mountFrame(t, registry)
	defer frame2()
	if _, err := registry.Register(slotsapi.RegisterOptions{Name: "test.single", Store: shared}, nil); err != nil {
		t.Fatalf("pin survived the cascade: %v", err)
	}
}

func TestSubscriptionsAndVersions(t *testing.T) {
	registry := slotsapi.NewRegistry()
	var mutations []string
	unsubscribeMutate := registry.OnMutate(func(key string) { mutations = append(mutations, key) })
	frame := mountFrame(t, registry)
	defer frame()
	requireStrings(t, "mount mutation order", mutations, []string{
		"root", "test.single", "test.session", "test.session.list", "test.list", "test.keyed", "test.chain", "test.hoc", "test.hoc.keyed",
	})
	mutations = nil

	var declarations []string
	unsubscribeDeclaration := registry.SubscribeDeclaration("test.detail", func() { declarations = append(declarations, "decl") })
	detailDispose := mustRegister(t, registry, slotsapi.RegisterOptions{
		Name:     "test.single",
		Children: slotsapi.ChildrenDecl{child("test.detail", slotsapi.KindSingle, slotsapi.ScopeRoot)},
	})
	if len(declarations) != 1 {
		t.Fatalf("declaration notifications = %d, want 1", len(declarations))
	}
	requireStrings(t, "parent mutation order", mutations, []string{"test.single", "test.detail"})
	mutations = nil
	mustRegister(t, registry, slotsapi.RegisterOptions{Name: "test.detail"})
	if len(declarations) != 1 {
		t.Fatalf("ordinary entry mutation notified declaration subscribers")
	}
	registry.Flush()

	// Registration subscribers are batched behind Flush.
	var notifications int
	unsubscribe := registry.Subscribe("test.list", func() { notifications++ })
	versionBefore := registry.Version("test.list")
	mustRegister(t, registry, slotsapi.RegisterOptions{Name: "test.list", ID: slotsapi.Ptr("a")})
	mustRegister(t, registry, slotsapi.RegisterOptions{Name: "test.list", ID: slotsapi.Ptr("b")})
	if notifications != 0 {
		t.Fatalf("subscriber ran before Flush")
	}
	if version := registry.Version("test.list"); version != versionBefore+2 {
		t.Fatalf("version = %d, want %d", version, versionBefore+2)
	}
	registry.Flush()
	if notifications != 1 {
		t.Fatalf("subscriber notifications = %d, want 1 after Flush", notifications)
	}
	registry.Flush()
	if notifications != 1 {
		t.Fatalf("empty Flush delivered %d notifications", notifications)
	}

	// A mutation from inside a flush schedules the next flush.
	var reentered bool
	var reentrantNotifications int
	unsubscribeReentrant := registry.Subscribe("test.list", func() {
		reentrantNotifications++
		if !reentered {
			reentered = true
			registry.Register(slotsapi.RegisterOptions{Name: "test.list", ID: slotsapi.Ptr("reentrant")}, nil)
		}
	})
	mustRegister(t, registry, slotsapi.RegisterOptions{Name: "test.list", ID: slotsapi.Ptr("c")})
	registry.Flush()
	if reentrantNotifications != 1 {
		t.Fatalf("reentrant listener notifications = %d, want 1", reentrantNotifications)
	}
	registry.Flush()
	if reentrantNotifications != 2 {
		t.Fatalf("reentrant listener notifications = %d, want 2", reentrantNotifications)
	}
	if entries := registry.Entries("test.list"); len(entries) != 4 {
		t.Fatalf("list entries = %d, want 4", len(entries))
	}

	// Unsubscribe stops delivery; declaration unsubscribe stops declaration
	// notifications.
	unsubscribe()
	unsubscribeReentrant()
	unsubscribeDeclaration()
	unsubscribeMutate()
	notifications = 0
	mustRegister(t, registry, slotsapi.RegisterOptions{Name: "test.list", ID: slotsapi.Ptr("d")})
	registry.Flush()
	if notifications != 0 {
		t.Fatalf("unsubscribed listener ran")
	}
	detailDispose()
	if len(declarations) != 1 {
		t.Fatalf("unsubscribed declaration listener ran")
	}
}

func TestEntryErrorsAndAbdication(t *testing.T) {
	registry := slotsapi.NewRegistry()
	frame := mountFrame(t, registry)
	defer frame()

	var reports []string
	unsubscribe := registry.OnEntryError(func(key string, registration any, err error, info slotsapi.EntryErrorInfo) {
		reports = append(reports, key)
		if info.Abdicated && key == "test.single" {
			if _, ok := registration.(*slotsapi.StoredEntry); !ok {
				t.Fatalf("registration = %T, want *StoredEntry", registration)
			}
		}
	})

	single := mustRegister(t, registry, slotsapi.RegisterOptions{Name: "test.single"})
	entry := registry.Entries("test.single")[0]
	crash := errors.New("crash")
	registry.ReportEntryError("test.single", entry, crash, true)
	if winners := registry.EntriesOfSlot("test.single"); len(winners) != 0 {
		t.Fatalf("abdicated entry still wins the cell: %d winners", len(winners))
	}
	if entries := registry.Entries("test.single"); len(entries) != 1 {
		t.Fatalf("abdication removed the ledger row: %d entries", len(entries))
	}
	if !entry.IsLive() {
		t.Fatal("abdicated entry reports not live")
	}
	// A repeated abdicating report is a no-op.
	registry.ReportEntryError("test.single", entry, crash, true)
	registry.Flush()
	if len(reports) != 1 {
		t.Fatalf("error reports = %d, want 1", len(reports))
	}
	if !strings.HasPrefix(reports[0], "test.single") {
		t.Fatalf("error report key = %q", reports[0])
	}
	// The registration still owns its lifecycle.
	single()
	if entry.IsLive() {
		t.Fatal("disposed entry reports live")
	}

	// Chain crashes do not abdicate: every entry stays in the projection.
	chainSelect := func(owner any) (any, bool) { return nil, false }
	chain := mustRegister(t, registry, slotsapi.RegisterOptions{Name: "test.chain", Select: chainSelect})
	chainEntry := registry.Entries("test.chain")[0]
	registry.ReportEntryError("test.chain", chainEntry, crash, false)
	if winners := registry.EntriesOfSlot("test.chain"); len(winners) != 1 {
		t.Fatalf("chain projection = %d, want 1", len(winners))
	}
	chain()

	// Factory crashes report under the "factory:<name>" key and never retire
	// the shared definition.
	removeFactory := mustRegisterFactory(t, registry, slotsapi.RegisterFactoryOptions{Name: "fx.boom", Scope: slotsapi.ScopeRoot})
	definition, _ := registry.Factory("fx.boom")
	reports = nil
	registry.ReportFactoryError("fx.boom", definition, crash)
	if len(reports) != 1 || reports[0] != "factory:fx.boom" {
		t.Fatalf("factory error reports = %q", reports)
	}
	if !definition.IsLive() {
		t.Fatal("factory crash retired the definition")
	}
	removeFactory()
	unsubscribe()
}

func TestInjectHooks(t *testing.T) {
	if name := slotsapi.StandardHookPropName("status"); name != "useStatus" {
		t.Fatalf("StandardHookPropName(status) = %q", name)
	}
	if name := slotsapi.StandardHookPropName(""); name != "use" {
		t.Fatalf("StandardHookPropName(\"\") = %q", name)
	}
	if name := slotsapi.StandardHookPropName("URL"); name != "useURL" {
		t.Fatalf("StandardHookPropName(URL) = %q", name)
	}

	status := newStringSource("ok")
	var subscribed int
	status.onSubscribe = func() { subscribed++ }
	entrySource := func(key string, member ...string) (slotsapi.HookSource, bool) {
		if key == "a" {
			return slotsapi.EraseHookSource(newStringSource("A")), true
		}
		return nil, false
	}
	face, err := slotsapi.ComposeInject(slotsapi.InjectResult{
		"title":      "Hello",
		"count":      3,
		"hooks":      slotsapi.HooksSources{"status": slotsapi.EraseHookSource(status)},
		"keyedHooks": slotsapi.KeyedHooksSources{"entry": entrySource},
	})
	if err != nil {
		t.Fatalf("ComposeInject: %v", err)
	}
	if face.Members["title"] != "Hello" || face.Members["count"] != 3 {
		t.Fatalf("members = %+v", face.Members)
	}
	if _, ok := face.Members[slotsapi.HooksKey]; ok {
		t.Fatal("reserved hooks member leaked into the props face")
	}
	props := face.Props()
	hook, ok := props["useStatus"].(slotsapi.SnapshotSelectorHook[any])
	if !ok {
		t.Fatalf("useStatus = %T, want selector hook", props["useStatus"])
	}
	if got := hook(func(value any) any { return value.(string) + "!" }); got != "ok!" {
		t.Fatalf("useStatus() = %v", got)
	}
	// The bound hook keeps the source's subscription side.
	unsubscribe := status.Subscribe(func() { subscribed++ })
	unsubscribe()
	if subscribed != 1 {
		t.Fatalf("source subscription did not pass through: %d", subscribed)
	}
	erased := slotsapi.EraseHookSource(status)
	erasedNotified := 0
	erased.Subscribe(func() { erasedNotified++ })
	status.emit()
	if erasedNotified != 1 {
		t.Fatalf("erased source subscription did not pass through: %d", erasedNotified)
	}
	keyed, ok := props["useEntry"].(slotsapi.KeyedSelectorHook)
	if !ok {
		t.Fatalf("useEntry = %T, want keyed selector hook", props["useEntry"])
	}
	if got, ok := keyed("a", func(value any) any { return strings.ToLower(value.(string)) }); !ok || got != "a" {
		t.Fatalf("useEntry(a) = %v, %v", got, ok)
	}
	if got, ok := keyed("a", nil); !ok || got != "A" {
		t.Fatalf("useEntry(a, nil) = %v, %v", got, ok)
	}
	if _, ok := keyed("b", nil); ok {
		t.Fatal("useEntry(b) reported a source")
	}
	requireStrings(t, "hook prop names", face.HookPropNames(), []string{"useEntry", "useStatus"})

	// The identical plain map types are accepted as well.
	alternate, err := slotsapi.ComposeInject(slotsapi.InjectResult{
		"hooks":      map[string]slotsapi.HookSource{"status": slotsapi.EraseHookSource(status)},
		"keyedHooks": map[string]slotsapi.KeyedStandardSource{"entry": entrySource},
	})
	if err != nil {
		t.Fatalf("ComposeInject(alternate maps): %v", err)
	}
	requireStrings(t, "alternate hook prop names", alternate.HookPropNames(), []string{"useEntry", "useStatus"})

	// keyedHooks wins over hooks when both synthesize the same prop name,
	// matching the upstream binding order.
	override, err := slotsapi.ComposeInject(slotsapi.InjectResult{
		"hooks":      slotsapi.HooksSources{"thing": slotsapi.EraseHookSource(newStringSource("source"))},
		"keyedHooks": slotsapi.KeyedHooksSources{"thing": entrySource},
	})
	if err != nil {
		t.Fatalf("ComposeInject override: %v", err)
	}
	if _, ok := override.Props()["useThing"].(slotsapi.KeyedSelectorHook); !ok {
		t.Fatalf("useThing = %T, want the keyed hook to win", override.Props()["useThing"])
	}

	// Unsupported reserved compartments fail loud instead of rendering broken.
	_, err = slotsapi.ComposeInject(slotsapi.InjectResult{"hooks": "not-a-table"})
	requireMessage(t, requireCode(t, err, slotsapi.CodeInjectFace), `"hooks"`, "HooksSources")
	_, err = slotsapi.ComposeInject(slotsapi.InjectResult{"keyedHooks": 42})
	requireCode(t, err, slotsapi.CodeInjectFace)
	nilSource, err := slotsapi.ComposeInject(slotsapi.InjectResult{"hooks": slotsapi.HooksSources{"x": nil}})
	if err == nil {
		t.Fatalf("nil hook source accepted: %+v", nilSource)
	}
	requireCode(t, err, slotsapi.CodeInjectFace)
}

func TestSlotInjectHooks(t *testing.T) {
	status := newStringSource("live")
	face, err := slotsapi.ComposeSlotInject(map[string]any{
		"capability": "shared",
		"hooks": map[string]any{
			"status": slotsapi.EraseHookSource(status),
			"turn": func(standard map[string]any, hookContext any) any {
				return func() any { return hookContext }
			},
		},
	})
	if err != nil {
		t.Fatalf("ComposeSlotInject: %v", err)
	}
	if face.Members["capability"] != "shared" {
		t.Fatalf("slot inject members = %+v", face.Members)
	}
	props := face.Props()
	hook, ok := props["useStatus"].(slotsapi.SnapshotSelectorHook[any])
	if !ok || hook(func(value any) any { return value }) != "live" {
		t.Fatalf("slot useStatus = %T", props["useStatus"])
	}
	if len(face.HookFactories) != 1 {
		t.Fatalf("hook factories = %d, want 1", len(face.HookFactories))
	}
	bound := face.BindHookFactories(map[string]any{"sessionId": "s"}, "occurrence")
	if bound["useTurn"] == nil {
		t.Fatal("deferred slot hook was not bound")
	}
	if got := bound["useTurn"].(func() any)(); got != "occurrence" {
		t.Fatalf("deferred slot hook context = %v", got)
	}
	if extra := (slotsapi.SlotInject{}).BindHookFactories(nil, nil); extra != nil {
		t.Fatalf("empty slot inject bound factories: %+v", extra)
	}

	_, err = slotsapi.ComposeSlotInject(map[string]any{"keyedHooks": slotsapi.KeyedHooksSources{}})
	requireMessage(t, requireCode(t, err, slotsapi.CodeInjectFace), "does not support")

	_, err = slotsapi.ComposeSlotInject(map[string]any{"hooks": map[string]any{"bad": 42}})
	requireMessage(t, requireCode(t, err, slotsapi.CodeInjectFace), "neither a source nor a hook factory")

	_, err = slotsapi.ComposeSlotInject(map[string]any{"hooks": 42})
	requireCode(t, err, slotsapi.CodeInjectFace)

	// Accepted hooks containers: HooksSources, a factory table, and no hooks.
	sourceOnly, err := slotsapi.ComposeSlotInject(map[string]any{
		"hooks": slotsapi.HooksSources{"status": slotsapi.EraseHookSource(status)},
	})
	if err != nil || sourceOnly.Props()["useStatus"] == nil {
		t.Fatalf("slot inject HooksSources form = %+v, %v", sourceOnly, err)
	}
	factoriesOnly, err := slotsapi.ComposeSlotInject(map[string]any{
		"hooks": map[string]slotsapi.SlotHookFactory{
			"turn": func(standard map[string]any, hookContext any) any { return "factory-hook" },
		},
	})
	if err != nil || len(factoriesOnly.HookFactories) != 1 {
		t.Fatalf("slot inject factory form = %+v, %v", factoriesOnly, err)
	}
	noHooks, err := slotsapi.ComposeSlotInject(map[string]any{"title": "plain", "hooks": nil})
	if err != nil || noHooks.Props()["title"] != "plain" || len(noHooks.HookProps) != 0 {
		t.Fatalf("slot inject without hooks = %+v, %v", noHooks, err)
	}
	_, err = slotsapi.ComposeSlotInject(map[string]any{
		"hooks": map[string]any{"turn": slotsapi.SlotHookFactory(nil)},
	})
	requireMessage(t, requireCode(t, err, slotsapi.CodeInjectFace), "is nil")
}

func TestStoreSeat(t *testing.T) {
	instance := &fakeStore{value: 2}
	seat := slotsapi.BindStoreSeat[int](instance)
	if got := seat.UseStore(func(value int) any { return value * 2 }); got != 4 {
		t.Fatalf("useStore = %v, want 4", got)
	}
	instance.value = 5
	if got := seat.UseStore(func(value int) any { return value * 2 }); got != 10 {
		t.Fatalf("useStore after update = %v, want 10", got)
	}
	if seat.Actions == nil {
		t.Fatal("store seat lost its actions table")
	}
	// The handle carries the spec and the engine factory input.
	handle := &slotsapi.StoreHandle[int]{
		Spec: slotsapi.StoreSpec[int]{
			Init:    func() int { return 1 },
			Persist: "view",
			Actions: slotsapi.ActionsDecl[int]{"inc": func(draft *int, params ...any) { *draft++ }},
		},
		Create: func(scopeKey ...string) slotsapi.StoreInstance[int] {
			return &fakeStore{}
		},
	}
	if handle.Spec.Persist != "view" || len(handle.Spec.Actions) != 1 {
		t.Fatalf("handle spec = %+v", handle.Spec)
	}
	if slotsapi.IsStoreFactory(handle) {
		t.Fatal("shared handle reported as store factory")
	}
	if !slotsapi.IsStoreFactory(slotsapi.StoreFactory(nil)) {
		t.Fatal("store factory not recognized")
	}
}

func TestSnapshotTopology(t *testing.T) {
	registry := slotsapi.NewRegistry()
	frame := mountFrame(t, registry)
	defer frame()
	pageDispose := mustRegister(t, registry, slotsapi.RegisterOptions{
		Name:       "test.single",
		Registrant: "pkg",
		Children:   slotsapi.ChildrenDecl{child("test.detail", slotsapi.KindList, slotsapi.ScopeRoot)},
	})
	defer pageDispose()
	mustRegister(t, registry, slotsapi.RegisterOptions{Name: "test.single", Priority: slotsapi.Ptr(5), Registrant: "shadow"})
	mustRegister(t, registry, slotsapi.RegisterOptions{Name: "test.detail", ID: slotsapi.Ptr("row"), Registrant: "row-owner"})
	mustRegisterFactory(t, registry, slotsapi.RegisterFactoryOptions{
		Name:       "fx.tree",
		Scope:      slotsapi.ScopeRoot,
		Registrant: "factory-owner",
		Children:   slotsapi.ChildrenDecl{child("fx.tree.item", slotsapi.KindSingle, slotsapi.ScopeRoot)},
	})
	mustRegister(t, registry, slotsapi.RegisterOptions{Name: "fx.tree.item"})

	roots := registry.Snapshot()
	if len(roots) == 0 || roots[0].Type != "slot" || roots[0].Name != "root" {
		t.Fatalf("snapshot roots = %+v", roots)
	}
	foundFactory := false
	for _, node := range roots {
		if node.Type == "factory" && node.Name == "fx.tree" {
			foundFactory = true
			if node.Scope != slotsapi.ScopeRoot || node.Registrant != "factory-owner" || len(node.Children) != 1 {
				t.Fatalf("factory node = %+v", node)
			}
			if node.Children[0].Name != "fx.tree.item" || node.Children[0].DeclaredBy != `factory "fx.tree" (factory-owner)` {
				t.Fatalf("factory child node = %+v", node.Children[0])
			}
		}
	}
	if !foundFactory {
		t.Fatal("factory node missing from snapshot")
	}

	rootTree := registry.SnapshotOf("root")
	if len(rootTree) != 1 || rootTree[0].Name != "root" {
		t.Fatalf("SnapshotOf(root) = %+v", rootTree)
	}
	rootNode := rootTree[0]
	if rootNode.DeclaredBy != "(built-in)" || len(rootNode.Occupants) != 1 || !rootNode.Occupants[0].Active {
		t.Fatalf("root node = %+v", rootNode)
	}
	var singleNode *slotsapi.LiveCompositionNode
	for index := range rootNode.Children {
		if rootNode.Children[index].Name == "test.single" {
			singleNode = &rootNode.Children[index]
		}
	}
	if singleNode == nil {
		t.Fatalf("test.single missing from root children: %+v", rootNode.Children)
	}
	if singleNode.DeclaredBy != `an entry in "root"` {
		t.Fatalf("test.single declaredBy = %q", singleNode.DeclaredBy)
	}
	if len(singleNode.Occupants) != 2 {
		t.Fatalf("test.single occupants = %+v, want the active entry and its shadow", singleNode.Occupants)
	}
	activeByRegistrant := make(map[string]bool, len(singleNode.Occupants))
	for _, occupant := range singleNode.Occupants {
		activeByRegistrant[occupant.Registrant] = occupant.Active
	}
	if !activeByRegistrant["pkg"] || activeByRegistrant["shadow"] {
		t.Fatalf("occupant activity = %+v", activeByRegistrant)
	}
	if len(singleNode.Children) != 1 || singleNode.Children[0].Name != "test.detail" {
		t.Fatalf("test.single children = %+v", singleNode.Children)
	}
	if node := registry.SnapshotOf("factory:fx.tree"); len(node) != 1 || node[0].Name != "fx.tree" {
		t.Fatalf("SnapshotOf(factory) = %+v", node)
	}
	if node := registry.SnapshotOf("missing"); node != nil {
		t.Fatalf("SnapshotOf(missing) = %+v", node)
	}
}

func newHandle() *slotsapi.StoreHandle[int] {
	return &slotsapi.StoreHandle[int]{
		Spec: slotsapi.StoreSpec[int]{Init: func() int { return 0 }},
		Create: func(scopeKey ...string) slotsapi.StoreInstance[int] {
			return &fakeStore{}
		},
	}
}

type fakeStore struct {
	value     int
	listeners []func()
}

func (f *fakeStore) GetSnapshot() int { return f.value }

func (f *fakeStore) Subscribe(fn func()) func() {
	f.listeners = append(f.listeners, fn)
	return func() {}
}

func (f *fakeStore) Actions() slotsapi.BakedActions {
	return slotsapi.BakedActions{
		"set": func(params ...any) {
			if len(params) == 1 {
				f.value = params[0].(int)
			}
		},
	}
}

func (f *fakeStore) ClearPersisted() {}

type stringSource struct {
	value       string
	listeners   []func()
	onSubscribe func()
}

func newStringSource(value string) *stringSource {
	return &stringSource{value: value}
}

func (s *stringSource) GetSnapshot() string { return s.value }

func (s *stringSource) Subscribe(fn func()) func() {
	if s.onSubscribe != nil {
		s.onSubscribe()
	}
	s.listeners = append(s.listeners, fn)
	return func() {}
}

func (s *stringSource) emit() {
	for _, listener := range s.listeners {
		listener()
	}
}
