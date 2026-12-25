package nativeplugin

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dsh-mygo/internal/plugins/shared/slotsapi"
	"github.com/egoist/mygo/ui"
)

// slot_kinds_test.go covers the kind dispatch the runtime gained when the
// slotsapi ledger was wired in: the five official cardinalities, the key a keyed
// seat dispatches on, chain election order and `matched`, hoc layer nesting, the
// store and locale seats, the service declaration check, and the command/factory
// registration faces.

// countOf reads the `count` member of one store snapshot.
func countOf(t *testing.T, snapshot any) int {
	t.Helper()
	object, ok := snapshot.(map[string]any)
	if !ok {
		t.Fatalf("snapshot is %T, not an object", snapshot)
	}
	return numberOf(t, object["count"])
}

// numberOf converts one JSON-shaped number.
func numberOf(t *testing.T, value any) int {
	t.Helper()
	switch typed := value.(type) {
	case int:
		return typed
	case int64:
		return int(typed)
	case float64:
		return int(typed)
	}
	t.Fatalf("value %v (%T) is not a number", value, value)
	return 0
}

// seatProvider starts a plugin that contributes slots, seats them on the host,
// and returns the runtime. The document's slots carry the dispatch fields. These
// tests exercise the kind dispatch, not the scope gate, and most official seats
// are session-scoped, so the helper binds a session unless the caller supplied
// one; slot_scope_test.go covers the unbound case.
func seatProvider(t *testing.T, document, logic string, options Options) *Runtime {
	t.Helper()
	if options.Session == nil {
		options.Session = testSession("kind-dispatch")
	}
	runtime := newHandRuntime(t, document, logic, options)
	cleanup := runtime.RegisterSlots()
	t.Cleanup(cleanup)
	return runtime
}

// renderSeat renders one consumer document's root and returns its texts.
func renderSeat(t *testing.T, document, logic string, options Options) ([]string, *Runtime) {
	t.Helper()
	if options.Session == nil {
		options.Session = testSession("kind-dispatch")
	}
	runtime := newHandRuntime(t, document, logic, options)
	view := ui.NewTester(runtime.View, 600, 400)
	return view.Texts(), runtime
}

// seatConsumerDocument is a consumer plugin whose root renders one slot node,
// optionally with dispatch props and fallback content.
func seatConsumerDocument(slot, props, children string) string {
	if props != "" {
		props = `, "props": ` + props
	}
	declaration := `"r0": {"kind": "slot", "name": "` + slot + `"` + props
	if strings.TrimSpace(children) != "" {
		declaration += `, "children": [` + children + `]`
	}
	return `{
		"version": 0,
		"plugin": {"name": "@mygo-fixture/seat-consumer", "entry": "logic.js", "root": "r0"},
		"components": {"cFallback": {"render": "rFallback", "hooks": []}},
		"nodes": {
			` + declaration + `},
			"rFallback": {"kind": "text", "value": "owner-fallback"}
		}
	}`
}

// singleProviderDocument declares two contributions into one official single
// seat at different priorities: the lowest priority renders.
func singleProviderDocument() string {
	return `{
		"version": 0,
		"plugin": {"name": "@mygo-fixture/single-provider", "entry": "logic.js", "root": "r0"},
		"components": {
			"cLow": {"render": "rLow", "hooks": []},
			"cHigh": {"render": "rHigh", "hooks": []}
		},
		"nodes": {
			"r0": {"kind": "text", "value": "provider"},
			"rLow": {"kind": "text", "value": "low-priority"},
			"rHigh": {"kind": "text", "value": "high-priority"}
		},
		"slots": [
			{"name": "sidebar.brand.mark", "component": "cHigh", "priority": 5},
			{"name": "sidebar.brand.mark", "component": "cLow", "priority": 1}
		]
	}`
}

// TestSingleKindRendersPriorityWinner checks kind single: one occupant renders,
// the lowest priority wins even when it registered later.
func TestSingleKindRendersPriorityWinner(t *testing.T) {
	seatProvider(t, singleProviderDocument(), emptyLogic, Options{})
	texts, runtime := renderSeat(t, seatConsumerDocument("sidebar.brand.mark", "", ""), emptyLogic, Options{})
	if len(texts) != 1 || texts[0] != "low-priority" {
		t.Fatalf("single seat rendered %q, want only the lowest-priority entry", texts)
	}
	if problems := nonLogProblems(runtime); len(problems) != 0 {
		t.Fatalf("problems: %+v", problems)
	}
}

// TestKeyedKindDispatchesOnEntryKey checks kind keyed: the render site's entryKey
// selects exactly one entry, and a key with no entry falls back to the owner's
// content instead of rendering every keyed contribution.
func TestKeyedKindDispatchesOnEntryKey(t *testing.T) {
	document := `{
		"version": 0,
		"plugin": {"name": "@mygo-fixture/keyed-provider", "entry": "logic.js", "root": "r0"},
		"components": {
			"cText": {"render": "rText", "hooks": []},
			"cSession": {"render": "rSession", "hooks": []}
		},
		"nodes": {
			"r0": {"kind": "text", "value": "provider"},
			"rText": {"kind": "text", "value": "keyed-text"},
			"rSession": {"kind": "text", "value": "keyed-session"}
		},
		"slots": [
			{"name": "conversation.user.text.node", "component": "cText", "key": "text"},
			{"name": "conversation.user.text.node", "component": "cSession", "key": "session"}
		]
	}`
	seatProvider(t, document, emptyLogic, Options{})

	texts, _ := renderSeat(t, seatConsumerDocument("conversation.user.text.node", `{"entryKey": "session"}`, ""), emptyLogic, Options{})
	if len(texts) != 1 || texts[0] != "keyed-session" {
		t.Fatalf("keyed seat with entryKey session rendered %q", texts)
	}

	// No entry for this key: the owner's fallback renders.
	texts, _ = renderSeat(t, seatConsumerDocument("conversation.user.text.node", `{"entryKey": "unknown"}`, `"rFallback"`), emptyLogic, Options{})
	if len(texts) != 1 || texts[0] != "owner-fallback" {
		t.Fatalf("keyed miss rendered %q, want the owner fallback", texts)
	}
}

// TestListKindRendersEveryContributionInOrder checks kind list: every row
// renders, in registration order refined by `order`. The seat is a plain list
// seat: a settings name is a page slot, whose one-page rule is covered by
// TestSlotSeatsOneSettingsPagePerName.
func TestListKindRendersEveryContributionInOrder(t *testing.T) {
	document := `{
		"version": 0,
		"plugin": {"name": "@mygo-fixture/list-provider", "entry": "logic.js", "root": "r0"},
		"components": {
			"cLate": {"render": "rLate", "hooks": []},
			"cEarly": {"render": "rEarly", "hooks": []}
		},
		"nodes": {
			"r0": {"kind": "text", "value": "provider"},
			"rLate": {"kind": "text", "value": "late"},
			"rEarly": {"kind": "text", "value": "early"}
		},
		"slots": [
			{"name": "sidebar.panellist", "component": "cLate", "id": "late", "order": 20},
			{"name": "sidebar.panellist", "component": "cEarly", "id": "early", "order": 10}
		]
	}`
	seatProvider(t, document, emptyLogic, Options{})
	texts, runtime := renderSeat(t, seatConsumerDocument("sidebar.panellist", "", ""), emptyLogic, Options{})
	if len(texts) != 2 || texts[0] != "early" || texts[1] != "late" {
		t.Fatalf("list seat rendered %q, want [early late]", texts)
	}
	if problems := nonLogProblems(runtime); len(problems) != 0 {
		t.Fatalf("problems: %+v", problems)
	}
}

// chainProviderDocument declares two chain entries into one official chain seat:
// the low priority selector matches a "tool" route, the other matches "text",
// and neither matches anything else.
func chainProviderDocument() string {
	return `{
		"version": 0,
		"plugin": {"name": "@mygo-fixture/chain-provider", "entry": "logic.js", "root": "r0"},
		"components": {
			"cTool": {"render": "rTool", "hooks": []},
			"cText": {"render": "rText", "hooks": []}
		},
		"nodes": {
			"r0": {"kind": "text", "value": "provider"},
			"rTool": {"kind": "text", "value": "chain-tool"},
			"rText": {"kind": "text", "value": "chain-text"}
		},
		"slots": [
			{"name": "conversation.chat.user.before", "component": "cTool", "select": "s0", "priority": 0},
			{"name": "conversation.chat.user.before", "component": "cText", "select": "s1", "priority": 1}
		]
	}`
}

const chainProviderLogic = `(function () {
	globalThis.__np = {
		s0: function (props) { return props.kind === 'tool' ? 'tool-matched' : null; },
		s1: function (props) { return props.kind === 'text' ? 'text-matched' : null; }
	};
})();`

// TestChainKindElectsInPriorityOrder checks kind chain: selectors run in
// priority order over the owner props, the first non-null match elects its
// entry, its result arrives as `matched`, and an all-decline falls back.
func TestChainKindElectsInPriorityOrder(t *testing.T) {
	provider := seatProvider(t, chainProviderDocument(), chainProviderLogic, Options{})

	texts, _ := renderSeat(t, seatConsumerDocument("conversation.chat.user.before", `{"kind": "text"}`, `"rFallback"`), emptyLogic, Options{})
	if len(texts) != 1 || texts[0] != "chain-text" {
		t.Fatalf("chain with kind=text rendered %q, want chain-text", texts)
	}

	texts, _ = renderSeat(t, seatConsumerDocument("conversation.chat.user.before", `{"kind": "other"}`, `"rFallback"`), emptyLogic, Options{})
	if len(texts) != 1 || texts[0] != "owner-fallback" {
		t.Fatalf("chain all-decline rendered %q, want the owner fallback", texts)
	}

	dispatch := provider.resolveSlot("conversation.chat.user.before", map[string]any{"kind": "tool"}, SlotRenderOptions{})
	if len(dispatch.Entries) != 1 || dispatch.Entries[0].Component != "cTool" {
		t.Fatalf("chain elected %+v, want cTool", dispatch.Entries)
	}
	if len(dispatch.Matched) != 1 || dispatch.Matched[0] != "tool-matched" {
		t.Fatalf("chain matched = %v, want tool-matched", dispatch.Matched)
	}
}

// TestHocKindWrapsOwnerContent checks kind hoc: the layers of the dispatch
// render outermost first around the owner's content, and an exact-key layer
// replaces the wildcard layer with the same id.
func TestHocKindWrapsOwnerContent(t *testing.T) {
	document := `{
		"version": 0,
		"plugin": {"name": "@mygo-fixture/hoc-provider", "entry": "logic.js", "root": "r0"},
		"components": {
			"cOuter": {"render": "rOuter", "hooks": []},
			"cInner": {"render": "rInner", "hooks": []}
		},
		"nodes": {
			"r0": {"kind": "text", "value": "provider"},
			"rOuter": {"kind": "text", "value": "layer-outer"},
			"rInner": {"kind": "text", "value": "layer-inner"}
		},
		"slots": [
			{"name": "conversation.hero.frame", "component": "cInner", "id": "inner", "order": 5},
			{"name": "conversation.hero.frame", "component": "cOuter", "id": "outer", "order": 1}
		]
	}`
	provider := seatProvider(t, document, emptyLogic, Options{})
	texts, _ := renderSeat(t, seatConsumerDocument("conversation.hero.frame", "", `"rFallback"`), emptyLogic, Options{})
	if len(texts) != 3 {
		t.Fatalf("hoc seat rendered %q, want two layers and the owner content", texts)
	}
	if texts[0] != "layer-outer" || texts[1] != "layer-inner" || texts[2] != "owner-fallback" {
		t.Fatalf("hoc order = %q, want [layer-outer layer-inner owner-fallback]", texts)
	}
	dispatch := provider.resolveSlot("conversation.hero.frame", nil, SlotRenderOptions{EntryKey: "x", HasEntryKey: true})
	if len(dispatch.Entries) != 2 {
		t.Fatalf("hoc wildcard layers = %+v, want both", dispatch.Entries)
	}
}

// TestKeyedRegistrationWithoutKeyFailsLoud checks the fail-loud rule for the
// keyed kind: a registration with no key is an error that names the document
// line, and it never silently renders every contribution into one cell.
func TestKeyedRegistrationWithoutKeyFailsLoud(t *testing.T) {
	document := `{
		"version": 0,
		"plugin": {"name": "@mygo-fixture/keyless", "entry": "logic.js", "root": "r0"},
		"components": {"c0": {"render": "r0", "hooks": []}},
		"nodes": {"r0": {"kind": "text", "value": "content"}},
		"slots": [{"name": "conversation.chat.node", "component": "c0"}]
	}`
	runtime, err := LoadDocument([]byte(document), []byte(emptyLogic), Options{})
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	defer func() { _ = runtime.Close() }()
	problems := nonLogProblems(runtime)
	found := false
	for _, problem := range problems {
		if problem.Code != CodeSlotKeyMissing {
			continue
		}
		found = true
		if !strings.Contains(problem.Message, "conversation.chat.node") || !strings.Contains(problem.Message, "keyed") {
			t.Fatalf("keyed error does not name the slot and kind: %+v", problem)
		}
		if !strings.Contains(problem.Where, IRFileName+":") {
			t.Fatalf("keyed error has no file:line: %+v", problem)
		}
	}
	if !found {
		t.Fatalf("no keyed-missing-key problem, problems = %+v", problems)
	}
}

// TestUnsupportedKindFailsAtLoad checks that a document asking for a kind the
// runtime does not implement fails to load with the document line, rather than
// rendering by accident.
func TestUnsupportedKindFailsAtLoad(t *testing.T) {
	document := `{
		"version": 0,
		"plugin": {"name": "@mygo-fixture/bad-kind", "entry": "logic.js", "root": "r0"},
		"components": {"c0": {"render": "r0", "hooks": []}},
		"nodes": {"r0": {"kind": "text", "value": "content"}},
		"slots": [{"name": "settings.section", "component": "c0", "kind": "grid"}]
	}`
	_, err := LoadDocument([]byte(document), []byte(emptyLogic), Options{})
	if err == nil {
		t.Fatal("a document with an unsupported slot kind loaded")
	}
	if !strings.Contains(err.Error(), "grid") || !strings.Contains(err.Error(), IRFileName+":6") {
		t.Fatalf("error does not name the kind and line: %v", err)
	}
}

// TestChainRegistrationWithoutSelectFailsLoud checks the chain half of the same
// rule.
func TestChainRegistrationWithoutSelectFailsLoud(t *testing.T) {
	document := `{
		"version": 0,
		"plugin": {"name": "@mygo-fixture/no-select", "entry": "logic.js", "root": "r0"},
		"components": {"c0": {"render": "r0", "hooks": []}},
		"nodes": {"r0": {"kind": "text", "value": "content"}},
		"slots": [{"name": "conversation.composer", "component": "c0"}]
	}`
	runtime, err := LoadDocument([]byte(document), []byte(emptyLogic), Options{})
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	defer func() { _ = runtime.Close() }()
	found := false
	for _, problem := range nonLogProblems(runtime) {
		if problem.Code == CodeSlotSelectMissing && strings.Contains(problem.Message, "conversation.composer") {
			found = true
		}
	}
	if !found {
		t.Fatalf("no select-missing problem, problems = %+v", nonLogProblems(runtime))
	}
}

// TestSlotsServiceQueryFace checks the ctx.slots query face the ledger exposes: a
// seated keyed registration is readable as entries and the declared spec of an
// official key is its contract row.
func TestSlotsServiceQueryFace(t *testing.T) {
	document := `{
		"version": 0,
		"plugin": {"name": "@mygo-fixture/query-face", "entry": "logic.js", "root": "r0"},
		"components": {"c0": {"render": "r0", "hooks": []}},
		"nodes": {"r0": {"kind": "text", "expr": "e0"}},
		"slots": [
			{"name": "conversation.chat.node", "component": "c0", "key": "tool", "priority": 2, "id": "seat"}
		]
	}`
	logic := `(function () {
		globalThis.__np = {
			e0: function (ctx) {
				var rows = ctx.slots.entries('conversation.chat.node');
				var spec = ctx.slots.spec('conversation.chat.node');
				var row = rows[0] || {};
				return row.key + '/' + row.priority + '/' + row.component + '/' + spec.kind + '/' + spec.scope;
			}
		};
	})();`
	runtime := newHandRuntime(t, document, logic, Options{})
	view := ui.NewTester(runtime.View, 600, 200)
	if !view.HasText("tool/2/c0/keyed/session") {
		t.Fatalf("slots query face = %q", view.Texts())
	}
	if got := runtime.SlotNames(); len(got) != 1 || got[0] != "conversation.chat.node" {
		t.Fatalf("SlotNames = %v", got)
	}
}

// TestDeclaredServiceMissingIsReported checks the inject seat: a declared service
// the host does not serve is reported with its name and document line, an
// access to it throws a structured error, and a host-provided service satisfies
// the same declaration.
func TestDeclaredServiceMissingIsReported(t *testing.T) {
	document := `{
		"version": 0,
		"plugin": {
			"name": "@mygo-fixture/inject-user",
			"entry": "logic.js",
			"root": "r0",
			"inject": ["configForms", "slots"]
		},
		"components": {"c0": {"render": "r0", "hooks": []}},
		"nodes": {"r0": {"kind": "text", "expr": "e0"}}
	}`
	logic := `(function () {
		globalThis.__np = {
			e0: function (ctx) {
				try { ctx.inject('configForms'); } catch (err) { return 'threw:' + (err && err.message ? err.message : String(err)); }
				return 'no-throw';
			}
		};
	})();`
	runtime, err := LoadDocument([]byte(document), []byte(logic), Options{})
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	defer func() { _ = runtime.Close() }()
	if got := runtime.MissingServices(); len(got) != 1 || got[0] != "configForms" {
		t.Fatalf("MissingServices = %v", got)
	}
	// The default severity is a ServiceNote (see services.go): the plugin still
	// renders, the missing service is listed, and touching it fails.
	notes := runtime.ServiceNotes()
	if len(notes) != 1 || notes[0].Code != CodeServiceMissing {
		t.Fatalf("ServiceNotes = %+v", notes)
	}
	if len(nonLogProblems(runtime)) != 0 {
		t.Fatalf("a declared service became a Problem without StrictServices: %+v", nonLogProblems(runtime))
	}
	// StrictServices reports the same fact as a Problem with the service name
	// and the document line.
	strict, err := LoadDocument([]byte(document), []byte(logic), Options{StrictServices: true})
	if err != nil {
		t.Fatalf("load strict: %v", err)
	}
	defer func() { _ = strict.Close() }()
	injectProblem := Problem{}
	for _, problem := range nonLogProblems(strict) {
		if problem.Code == CodeServiceMissing {
			injectProblem = problem
		}
	}
	if injectProblem.Code == "" {
		t.Fatalf("strict mode reported no service_missing problem: %+v", nonLogProblems(strict))
	}
	if !strings.Contains(injectProblem.Message, "configForms") || !strings.Contains(injectProblem.Where, IRFileName+":") {
		t.Fatalf("service_missing lacks name or file:line: %+v", injectProblem)
	}
	view := ui.NewTester(runtime.View, 600, 200)
	thrown := false
	for _, text := range view.Texts() {
		if strings.HasPrefix(text, "threw:") && strings.Contains(text, "configForms") && strings.Contains(text, "served services") {
			thrown = true
		}
	}
	if !thrown {
		t.Fatalf("ctx.inject did not throw a structured error: %q", view.Texts())
	}

	// A host provider satisfies the same declaration: no diagnostic.
	provided, err := LoadDocument([]byte(document), []byte(logic), Options{Services: map[string]any{"configForms": struct{}{}}})
	if err != nil {
		t.Fatalf("load with provider: %v", err)
	}
	defer func() { _ = provided.Close() }()
	if got := provided.MissingServices(); len(got) != 0 {
		t.Fatalf("a provided service was still reported missing: %v", got)
	}
	if got := provided.ServiceNotes(); len(got) != 0 {
		t.Fatalf("a provided service still has a note: %+v", got)
	}
}

// TestStoreSeatReadsAndWrites checks the store seat end to end: a declared store
// mints one instance, an action writes through the declared logic function, the
// selector reads the new state, and a slot entry declaring an unknown store is
// reported.
func TestStoreSeatReadsAndWrites(t *testing.T) {
	document := `{
		"version": 0,
		"plugin": {"name": "@mygo-fixture/store-user", "entry": "logic.js", "root": "r0"},
		"components": {"c0": {"render": "r0", "hooks": []}},
		"nodes": {"r0": {"kind": "text", "value": "content"}},
		"slots": [{"name": "settings.general.item", "component": "c0", "id": "rows", "store": "e0"}]
	}`
	logic := `(function () {
		globalThis.__np = {
			e0: function (ctx) { return 'view'; },
			inc: function (ctx) {
				var draft = ctx.props.draft;
				draft.count = draft.count + 1;
				return draft;
			},
			sel: function (ctx) { return ctx.props.state.count * 10; }
		};
	})();`
	runtime := newHandRuntime(t, document, logic, Options{})
	seat, err := runtime.defineStoreFromLogic(storeSpec{
		Name:    "view",
		Init:    map[string]any{"count": 0},
		Actions: map[string]string{"inc": "inc"},
	})
	if err != nil {
		t.Fatalf("define store: %v", err)
	}
	if got := runtime.Stores(); len(got) != 1 || got[0] != "view" {
		t.Fatalf("Stores = %v", got)
	}
	if snapshot, ok := runtime.storeSnapshot("view"); !ok || countOf(t, snapshot) != 0 {
		t.Fatalf("initial snapshot = %v", snapshot)
	}
	seat.instance.Actions()["inc"]()
	if snapshot, _ := runtime.storeSnapshot("view"); countOf(t, snapshot) != 1 {
		t.Fatalf("after inc snapshot = %v", snapshot)
	}
	if got := runtime.storeSelect(seat, "sel"); numberOf(t, got) != 10 {
		t.Fatalf("selector read %v, want 10", got)
	}
	props := runtime.slotSeatProps(SlotContribution{Name: "settings.general.item", Store: "view"}, map[string]any{})
	if _, ok := props["useStore"]; !ok {
		t.Fatalf("store seat props lack useStore: %v", props)
	}
	if actions, ok := props["actions"].(map[string]any); !ok || actions["inc"] == nil {
		t.Fatalf("store seat props lack actions.inc: %v", props)
	}

	// A registration naming a store nobody declared is reported.
	runtime.slotSeatProps(SlotContribution{Name: "settings.general.item", Store: "missing"}, map[string]any{})
	found := false
	for _, problem := range nonLogProblems(runtime) {
		if problem.Code == CodeSlotStoreInvalid && strings.Contains(problem.Message, "missing") {
			found = true
		}
	}
	if !found {
		t.Fatalf("unknown store not reported: %+v", nonLogProblems(runtime))
	}
}

// TestLocaleSeatTranslates checks the locale seat: dictionaries interpolate
// `{name}` parameters, the active language wins, `common` is the fallback
// namespace, and a `locale:` registration without a dictionary is reported.
func TestLocaleSeatTranslates(t *testing.T) {
	runtime := newHandRuntime(t, seatConsumerDocument("settings.general.item", "", ""), emptyLogic, Options{Host: HostServices{Locale: "zh"}})
	tables := runtime.locale
	if err := tables.register("settings", "zh", map[string]string{"rows": "{count} 行"}); err != nil {
		t.Fatalf("register zh: %v", err)
	}
	if err := tables.register("settings", "en", map[string]string{"rows": "{count} rows"}); err != nil {
		t.Fatalf("register en: %v", err)
	}
	if err := tables.register("common", "zh", map[string]string{"more": "更多"}); err != nil {
		t.Fatalf("register common: %v", err)
	}
	if got := runtime.localeText("settings")("rows", map[string]any{"count": 3}); got != "3 行" {
		t.Fatalf("t(rows) = %q", got)
	}
	if got := runtime.localeText("settings")("more", nil); got != "更多" {
		t.Fatalf("common fallback = %q", got)
	}
	tables.SetLanguage("en")
	if got := runtime.localeText("settings")("rows", map[string]any{"count": 3}); got != "3 rows" {
		t.Fatalf("t(rows) after language switch = %q", got)
	}
	props := runtime.slotSeatProps(SlotContribution{Name: "settings.general.item", Locale: "settings"}, map[string]any{})
	if _, ok := props["t"]; !ok {
		t.Fatalf("locale seat props lack t: %v", props)
	}
	// A namespace nobody registered is noted (not a Problem: compiled documents
	// carry only the namespace, never the dictionaries).
	runtime.slotSeatProps(SlotContribution{Name: "settings.general.item", Locale: "missingNS"}, map[string]any{})
	found := false
	for _, note := range runtime.LocaleNotes() {
		if note.Code == CodeSlotLocaleMissing && strings.Contains(note.Message, "missingNS") {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing namespace not noted: %+v", runtime.LocaleNotes())
	}
	if problems := nonLogProblems(runtime); len(problems) != 0 {
		t.Fatalf("a locale gap became a Problem: %+v", problems)
	}
}

// TestCommandRegistrationReachesQuery checks the command wiring: an apply replay
// registers a client command through ctx.commandUi, the query face lists it with
// its copy, and a duplicate name fails loudly.
func TestCommandRegistrationReachesQuery(t *testing.T) {
	document := `{
		"version": 0,
		"plugin": {"name": "@mygo-fixture/command-user", "entry": "logic.js", "root": "r0"},
		"components": {"c0": {"render": "r0", "hooks": []}},
		"nodes": {"r0": {"kind": "text", "value": "content"}},
		"commands": [{"name": "static", "label": "Static", "description": "from the document", "icon": "bolt"}]
	}`
	logic := `(function () {
		globalThis.__np = {
			apply: function (ctx) {
				ctx.commandUi.register({name: 'compact', label: function () { return 'Compact'; }, description: 'Shrink the view'});
				ctx.commandUi.decorate({name: 'new', label: 'New'});
				return [];
			}
		};
	})();`
	runtime, err := LoadDocument([]byte(document), []byte(logic), Options{})
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	defer func() { _ = runtime.Close() }()
	if problems := nonLogProblems(runtime); len(problems) > 0 {
		t.Fatalf("load problems: %+v", problems)
	}
	names := runtime.CommandNames()
	if len(names) != 2 {
		t.Fatalf("command names = %v, want compact and static", names)
	}
	candidates, err := runtime.Commands()
	if err != nil {
		t.Fatalf("commands: %v", err)
	}
	labels := map[string]string{}
	for _, candidate := range candidates {
		labels[candidate.Name] = candidate.Label
	}
	if labels["compact"] != "Compact" || labels["static"] != "Static" {
		t.Fatalf("command copy = %v", labels)
	}
	if runtime.CommandNote() == "" {
		t.Fatal("command copy limitation is not noted")
	}
}

// TestFactoryRegistrationAndRender checks the factory wiring: registerFactory
// seats the definition, the query face lists it, a render site mounts the
// definition component with the occurrence input, a local Component position
// resolves through the occurrence, and an unknown local slot is reported.
func TestFactoryRegistrationAndRender(t *testing.T) {
	document := `{
		"version": 0,
		"plugin": {"name": "@mygo-fixture/factory-user", "entry": "logic.js", "root": "r0"},
		"components": {
			"cBase": {"render": "rBase", "hooks": []},
			"cDefault": {"render": "rDefault", "hooks": []},
			"cCustom": {"render": "rCustom", "hooks": []}
		},
		"nodes": {
			"r0": {"kind": "text", "value": "content"},
			"rBase": {"kind": "element", "tag": "div", "children": ["rBody", "rSlot"]},
			"rBody": {"kind": "text", "value": "content"},
			"rSlot": {"kind": "slot", "name": "factory:accessory"},
			"rDefault": {"kind": "text", "value": "default-accessory"},
			"rCustom": {"kind": "text", "value": "custom-accessory"}
		}
	}`
	logic := `(function () {
		globalThis.__np = {
			apply: function (ctx) {
				ctx.slots.registerFactory({name: 'workspace.picker', scope: 'root', slots: {accessory: 'cDefault'}}, 'cBase');
				return [];
			}
		};
	})();`
	runtime, err := LoadDocument([]byte(document), []byte(logic), Options{})
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	defer func() { _ = runtime.Close() }()
	if problems := nonLogProblems(runtime); len(problems) > 0 {
		t.Fatalf("load problems: %+v", problems)
	}
	factories := runtime.Factories()
	if len(factories) != 1 || factories[0] != "workspace.picker" {
		t.Fatalf("Factories = %v", factories)
	}
	component, locals, ok := runtime.Factory("workspace.picker")
	if !ok || component != "cBase" || len(locals) != 1 || locals[0] != "accessory" {
		t.Fatalf("Factory query = %q, %v, %v", component, locals, ok)
	}
	view := ui.NewTester(func(c *ui.Context) {
		if !runtime.RenderFactory(c, "workspace.picker", map[string]any{}, nil) {
			t.Error("RenderFactory returned false")
		}
	}, 400, 200)
	texts := view.Texts()
	if !view.HasText("content") || !view.HasText("default-accessory") {
		t.Fatalf("factory occurrence rendered %q, want the body and the default local component", texts)
	}
	// The caller's selection wins over the definition's default.
	view = ui.NewTester(func(c *ui.Context) {
		runtime.RenderFactory(c, "workspace.picker", map[string]any{}, map[string]string{"accessory": "cCustom"})
	}, 400, 200)
	if !view.HasText("custom-accessory") || view.HasText("default-accessory") {
		t.Fatalf("caller-selected local component did not render: %q", view.Texts())
	}
	if runtime.RenderFactory(nil, "workspace.picker", map[string]any{}, map[string]string{"nope": "cBase"}) {
		t.Fatal("an undeclared local slot rendered")
	}
	found := false
	for _, problem := range nonLogProblems(runtime) {
		if problem.Code == CodeSlotOptionInvalid && strings.Contains(problem.Message, "local slot") {
			found = true
		}
	}
	if !found {
		t.Fatalf("undeclared local slot not reported: %+v", nonLogProblems(runtime))
	}
}

// TestConversationChainFactoryFixtureWithProvider renders the compiler's real
// chain+factory fixture with another plugin as the provider: the chain seat elects
// the provider's entry over the fixture's own fallback, and the fixture's factory
// render node mounts the definition the fixture itself registered (definition
// body + caller-selected local component). It is the end-to-end proof that neither
// lowering is silently dropped.
func TestConversationChainFactoryFixtureWithProvider(t *testing.T) {
	dir := filepath.Join(fixtureRoot, "ui-conversation-chain-factory", "expected")
	if _, err := os.Stat(filepath.Join(dir, IRFileName)); err != nil {
		t.Skip("compiler fixture ui-conversation-chain-factory is not present")
	}
	consumer, err := LoadDir(dir, Options{Session: testSession("chain-factory")})
	if err != nil {
		t.Fatalf("load fixture: %v", err)
	}
	defer func() { _ = consumer.Close() }()

	// The fixture's own apply replay must have registered the factory definition
	// and its default local Component.
	factories := consumer.Factories()
	found := false
	for _, name := range factories {
		if name == "conversation.content" {
			found = true
		}
	}
	if !found {
		t.Fatalf("fixture's registerFactory replay did not seat a definition: Factories = %v", factories)
	}
	component, locals, ok := consumer.Factory("conversation.content")
	if !ok || component != "comp4" || len(locals) != 1 || locals[0] != "accessory" {
		t.Fatalf("factory query = %q, %v, %v; want comp4 with accessory", component, locals, ok)
	}

	// Another plugin fills the chain seat the fixture declares: the chain elects
	// that entry instead of the fixture's fallback.
	providerDocument := `{
		"version": 0,
		"plugin": {"name": "@mygo-fixture/chain-provider", "entry": "logic.js", "root": "rRoot"},
		"components": {"cElected": {"render": "rElected", "hooks": []}},
		"nodes": {
			"rRoot": {"kind": "text", "value": "provider"},
			"rElected": {"kind": "text", "value": "elected-chain"}
		},
		"slots": [
			{"name": "conversation.composer", "component": "cElected", "select": "s0"}
		]
	}`
	providerLogic := `(function () {
		globalThis.__np = { s0: function (ctx) { return 'elected'; } };
	})();`
	provider, err := LoadDocument([]byte(providerDocument), []byte(providerLogic), Options{Session: testSession("chain-factory")})
	if err != nil {
		t.Fatalf("load provider: %v", err)
	}
	defer func() { _ = provider.Close() }()
	unregister := provider.RegisterSlots()
	defer unregister()
	if problems := nonLogProblems(provider); len(problems) != 0 {
		t.Fatalf("provider problems: %+v", problems)
	}

	view := ui.NewTester(consumer.View, 600, 400)
	if !view.HasText("elected-chain") {
		t.Fatalf("chain seat did not elect the provider's entry; texts = %q", view.Texts())
	}
	// The factory render node mounts the definition; a caller-selected local
	// Component resolves through the occurrence and the call reports success.
	occurrence := ui.NewTester(func(c *ui.Context) {
		if !consumer.RenderFactory(c, "conversation.content", nil, map[string]string{"accessory": "comp3"}) {
			t.Error("RenderFactory returned false for the fixture's own definition")
		}
	}, 400, 200)
	_ = occurrence
	if consumer.LastFrame().Nodes == 0 {
		t.Fatal("factory occurrence built no nodes")
	}
	if problems := nonLogProblems(consumer); len(problems) != 0 {
		t.Fatalf("consumer problems: %+v", problems)
	}
}

// TestJobsStoreFixtureSeat exercises the store seat on the compiler's real
// ui-jobs-store-locale fixture: the apply replay's ctx.defineStore lands as a
// store, the registration names it, props.useStore projects the snapshot through
// the compiled selector, and props.actions.<name> writes the draft through the
// compiled action and commits a new snapshot.
func TestJobsStoreFixtureSeat(t *testing.T) {
	dir := filepath.Join(fixtureRoot, "ui-jobs-store-locale", "expected")
	if _, err := os.Stat(filepath.Join(dir, IRFileName)); err != nil {
		t.Skip("compiler fixture ui-jobs-store-locale is not present")
	}
	// The real compiled inject factory reads its declared jobs service. A host
	// missing it must receive a diagnostic, while the native store seat survives.
	missing, err := LoadDir(dir, Options{Session: testSession("jobs-missing-service")})
	if err != nil {
		t.Fatalf("load missing-service fixture: %v", err)
	}
	t.Cleanup(func() { _ = missing.Close() })
	missingSeats := ownSlotContributions(missing.Slots(), "conversation.session.panel.section")
	if len(missingSeats) != 1 {
		t.Fatalf("missing-service seats = %+v", missingSeats)
	}
	missingProps := missing.slotSeatProps(missingSeats[0], map[string]any{})
	if problems := nonLogProblems(missing); len(problems) != 1 || problems[0].Code != CodeLogicCall || !strings.Contains(missing.ProblemsText(), "slots.conversation.session.panel.section.inject") || !strings.Contains(missing.ProblemsText(), "state") {
		t.Fatalf("missing jobs factory must report its failure: %+v", problems)
	}
	missingProps["actions"].(map[string]any)["settledOpened"].(func(...any))(true)
	if got := missingProps["useStore"].(func(any) any)("e1"); got != true {
		t.Fatalf("inject failure lost the actual store/action seat: %v", got)
	}
	runtime, err := LoadDir(dir, Options{Session: testSession("jobs-store-fixture"), Services: map[string]any{"jobs": map[string]any{"state": map[string]any{}}}})
	if err != nil {
		t.Fatalf("load fixture: %v", err)
	}
	defer func() { _ = runtime.Close() }()
	stores := runtime.Stores()
	if len(stores) != 1 || stores[0] != "createJobsSectionStore" {
		t.Fatalf("Stores = %v, want the apply replay's store", stores)
	}
	seats := ownSlotContributions(runtime.Slots(), "conversation.session.panel.section")
	if len(seats) != 1 {
		t.Fatalf("seats = %+v", seats)
	}
	if seats[0].Store != "createJobsSectionStore" {
		t.Fatalf("registration store = %q", seats[0].Store)
	}
	props := runtime.slotSeatProps(seats[0], map[string]any{})
	useStore, ok := props["useStore"].(func(any) any)
	if !ok {
		t.Fatalf("store seat props lack useStore: %v", props)
	}
	actions, ok := props["actions"].(map[string]any)
	if !ok {
		t.Fatalf("store seat props lack actions: %v", props)
	}
	if got := useStore("e1"); got != false {
		t.Fatalf("initial selector = %v, want false", got)
	}
	settledOpened, ok := actions["settledOpened"].(func(params ...any))
	if !ok {
		t.Fatalf("actions.settledOpened = %T, want a callable", actions["settledOpened"])
	}
	settledOpened(true)
	if got := useStore("e1"); got != true {
		t.Fatalf("selector after action = %v, want true", got)
	}
	if snapshot := useStore(nil); snapshot == nil {
		t.Fatal("store snapshot missing")
	} else if object, ok := snapshot.(map[string]any); !ok || object["settledOpen"] != true {
		t.Fatalf("snapshot after action = %v", snapshot)
	}
	// The fixture's copy declares namespace "job" and now carries its
	// dictionaries in the document (`locale`), so the seat translates instead of
	// falling back to the key: no locale note, and the English copy renders with
	// the default active language.
	if problems := nonLogProblems(runtime); len(problems) != 0 {
		t.Fatalf("problems: %+v", problems)
	}
	if notes := runtime.LocaleNotes(); len(notes) != 0 {
		t.Fatalf("locale notes = %+v, want none (the document carries the job dictionaries)", notes)
	}
	view := ui.NewTester(func(c *ui.Context) {
		runtime.RenderSlot(c, "conversation.session.panel.section", nil)
	}, 600, 200)
	if !view.HasText("Background jobs") {
		t.Fatalf("the document's job dictionary did not translate: %q", view.Texts())
	}
}

// TestDocumentLocalesLoadDictionaries checks the IR dictionary form: a document
// carrying `locale` registers its namespaces at start, so the `t` seat translates
// instead of falling back to the key; the single-language shorthand uses the
// active language.
func TestDocumentLocalesLoadDictionaries(t *testing.T) {
	document := `{
		"version": 0,
		"plugin": {"name": "@mygo-fixture/locale-doc", "entry": "logic.js", "root": "r0"},
		"locale": {
			"settings": {
				"zh": {"rows": "{count} 行"},
				"en": {"rows": "{count} rows"}
			},
			"flat": {"only": "单语言"}
		},
		"components": {"c0": {"render": "r0", "hooks": []}},
		"nodes": {"r0": {"kind": "text", "expr": "e0"}},
		"slots": [{"name": "settings.general.item", "component": "c0", "id": "rows", "locale": "settings"}]
	}`
	logic := `(function () {
		globalThis.__np = {
			e0: function (ctx) { return ctx.props.t('rows', {count: 2}); }
		};
	})();`
	runtime, err := LoadDocument([]byte(document), []byte(logic), Options{Host: HostServices{Locale: "en"}})
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	defer func() { _ = runtime.Close() }()
	view := ui.NewTester(func(c *ui.Context) {
		runtime.RenderSlot(c, "settings.general.item", nil)
	}, 600, 200)
	if !view.HasText("2 rows") {
		t.Fatalf("document dictionaries did not translate: %q", view.Texts())
	}
	if got := runtime.localeText("flat")("only", nil); got != "单语言" {
		t.Fatalf("single-language shorthand = %q", got)
	}
	if notes := runtime.LocaleNotes(); len(notes) != 0 {
		t.Fatalf("locale notes = %+v", notes)
	}
}

// TestLedgerContractSpecs checks the contract table the ledger declares: every
// official kind the audit names has its declaration, the bare frame keys are
// seats, and a name outside every domain has no seat.
func TestLedgerContractSpecs(t *testing.T) {
	cases := []struct {
		name  string
		kind  slotsapi.SlotKind
		scope slotsapi.SlotScope
	}{
		{"conversation.chat.node", slotsapi.KindKeyed, slotsapi.ScopeSession},
		{"conversation.composer", slotsapi.KindChain, slotsapi.ScopeSession},
		{"conversation.hero.frame", slotsapi.KindHoc, slotsapi.ScopeRoot},
		{"settings.section", slotsapi.KindList, slotsapi.ScopeRoot},
		{"main.conversation", slotsapi.KindSingle, slotsapi.ScopeSessionMaybe},
		{"main", slotsapi.KindKeyed, slotsapi.ScopeRoot},
		{"contextMenu.icon", slotsapi.KindKeyed, slotsapi.ScopeRoot},
		{"deliverables.file.actions", slotsapi.KindList, slotsapi.ScopeSession},
		{"rightbar", slotsapi.KindSingle, slotsapi.ScopeRoot},
		{"workspace.toast", slotsapi.KindKeyed, slotsapi.ScopeRoot},
	}
	for _, testCase := range cases {
		spec, ok := slotSpecFor(testCase.name)
		if !ok {
			t.Fatalf("%s has no declared spec", testCase.name)
		}
		if spec.Kind != testCase.kind || spec.Scope != testCase.scope {
			t.Fatalf("%s = %s/%s, want %s/%s", testCase.name, spec.Kind, spec.Scope, testCase.kind, testCase.scope)
		}
	}
	if supportedSlot("nonsense") || supportedSlot("nonsense.thing") {
		t.Fatal("a name outside every domain was accepted")
	}
	if !supportedSlot("main") || !supportedSlot("rightbar") || !supportedSlot("sidebar") {
		t.Fatal("a bare official frame key has no seat")
	}
	if !supportedSlot("deliverables.nope") {
		t.Fatal("an undeclared name in a supported domain was rejected")
	}
}
