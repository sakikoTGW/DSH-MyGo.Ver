package nativeplugin

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"dsh-mygo/internal/plugins/shared/slots"
	"github.com/egoist/mygo/ui"
)

// slot_test.go covers the `slot` node kind: the compiler lowers the official
// props.renderSlot(name, props) to it, and the runtime renders the owner content
// the host registered for that name, with the node's spreads merged into the
// content's owner props.

// ownerSlotContent is a host slot registry for tests: every name resolves to
// content showing the name and the owner props it was handed.
func ownerSlotContent(prefix string) func(name string) (SlotContribution, bool) {
	return func(name string) (SlotContribution, bool) {
		return SlotContribution{
			Plugin: "test-owner",
			Name:   name,
			Render: func(c *ui.Context, props map[string]any) {
				text := prefix + ":" + name + ":"
				if label, ok := props["label"].(string); ok {
					text += label
				}
				if index, ok := props["idx"]; ok {
					text += ":" + textOf(index)
				}
				ui.Text(c, text)
			},
		}, true
	}
}

// newHandRuntime parses one hand-written document and starts it.
func newHandRuntime(t *testing.T, document, logic string, options Options) *Runtime {
	t.Helper()
	ir, err := ParseIR([]byte(document))
	if err != nil {
		t.Fatalf("parse IR: %v", err)
	}
	runtime, err := New(ir, []byte(logic), options)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() { _ = runtime.Close() })
	return runtime
}

// slotContributorDocument declares one seat whose component renders the owner
// props it is handed, so a test can see what a slot node passed along.
const slotContributorDocument = `{
	"version": 0,
	"plugin": {"name": "@mygo-fixture/slot-contributor", "entry": "logic.js", "root": "r0"},
	"components": {"c0": {"render": "r0", "hooks": []}},
	"nodes": {"r0": {"kind": "text", "expr": "e0"}},
	"slots": [{"name": "conversation.approval.detail", "component": "c0", "title": "Approval"}]
}`

const slotContributorLogic = `(function () {
	globalThis.__np = {
		e0: function (ctx) {
			var index = ctx.props.idx === undefined ? 'x' : ctx.props.idx;
			return 'content:' + ctx.props.label + ':' + index;
		}
	};
})();`

// registerSlotContributor starts a plugin that contributes one seat and installs
// it on the host, returning the cleanup.
func registerSlotContributor(t *testing.T) *Runtime {
	t.Helper()
	runtime := newHandRuntime(t, slotContributorDocument, slotContributorLogic, sessionOptions())
	cleanup := runtime.RegisterSlots()
	t.Cleanup(cleanup)
	return runtime
}

// TestSlotNodeRendersRegisteredContentWithProps is the core case: a slot node
// reserves its seat, the host's registered contribution fills it, and the node's
// spread reaches the content as its owner props.
func TestSlotNodeRendersRegisteredContentWithProps(t *testing.T) {
	registerSlotContributor(t)
	document := `{
		"version": 0,
		"plugin": {"name": "@mygo-fixture/slot-consumer", "entry": "logic.js", "root": "r0"},
		"nodes": {
			"r0": {"kind": "element", "tag": "div", "children": ["r1", "r2"]},
			"r1": {"kind": "text", "value": "before"},
			"r2": {"kind": "slot", "name": "conversation.approval.detail", "spreads": ["e0"]}
		}
	}`
	logic := `(function () {
		globalThis.__np = { e0: function (ctx) { return {label: 'from-owner'}; } };
	})();`
	runtime := newHandRuntime(t, document, logic, sessionOptions())
	view := ui.NewTester(runtime.View, 600, 200)
	if !view.HasText("before") {
		t.Fatalf("content beside the slot did not render: texts = %q", view.Texts())
	}
	if !view.HasText("content:from-owner:x") {
		t.Fatalf("registered slot content did not render with the node props: texts = %q", view.Texts())
	}
	if problems := nonLogProblems(runtime); len(problems) != 0 {
		t.Fatalf("problems: %+v", problems)
	}
	if os.Getenv("NP_SHOTS") == "1" {
		writeScreenshot(t, view, "runtime-slot-node.png")
	}
}

// TestSlotNodeMissingContentReportsAndKeepsSiblings checks the failure half: an
// unregistered seat draws an empty placeholder, records one diagnostic naming the
// slot and the node, and never blocks the rest of the tree.
func TestSlotNodeMissingContentReportsAndKeepsSiblings(t *testing.T) {
	document := `{
		"version": 0,
		"plugin": {"name": "@mygo-fixture/slot-missing", "entry": "logic.js", "root": "r0"},
		"nodes": {
			"r0": {"kind": "element", "tag": "div", "children": ["r1", "r2"]},
			"r1": {"kind": "text", "value": "still here"},
			"r2": {"kind": "slot", "name": "conversation.unregistered.card"}
		}
	}`
	runtime := newHandRuntime(t, document, `(function () { globalThis.__np = {}; })();`, Options{})
	view := ui.NewTester(runtime.View, 600, 200)
	if !view.HasText("still here") {
		t.Fatalf("a missing slot content blocked its siblings: texts = %q", view.Texts())
	}
	problems := nonLogProblems(runtime)
	if len(problems) != 1 {
		t.Fatalf("problems = %+v, want one slot diagnostic", problems)
	}
	problem := problems[0]
	if problem.Code != CodeSlotContent {
		t.Fatalf("problem code = %q, want %q", problem.Code, CodeSlotContent)
	}
	if problem.Where != "nodes.r2" {
		t.Fatalf("problem where = %q, want nodes.r2", problem.Where)
	}
	if !strings.Contains(problem.Message, "conversation.unregistered.card") || !strings.Contains(problem.Message, "placeholder") {
		t.Fatalf("problem message = %q, want the slot name and the placeholder note", problem.Message)
	}
	t.Logf("missing slot problem: %s at %s: %s", problem.Code, problem.Where, problem.Message)
	if view.HasText("conversation.unregistered.card") {
		t.Fatalf("the empty placeholder must stay empty: texts = %q", view.Texts())
	}
}

// TestSlotNodeInConditionalAndList checks that a slot node works in both
// positions the compiler emits it in a tree, including list-scope props.
func TestSlotNodeInConditionalAndList(t *testing.T) {
	registerSlotContributor(t)
	document := `{
		"version": 0,
		"plugin": {"name": "@mygo-fixture/slot-branches", "entry": "logic.js", "root": "r0"},
		"nodes": {
			"r0": {"kind": "element", "tag": "div", "children": ["r1", "r2"]},
			"r1": {"kind": "conditional", "expr": "e0", "children": ["r3"]},
			"r3": {"kind": "slot", "name": "conversation.approval.detail", "spreads": ["e1"]},
			"r2": {"kind": "list", "expr": "l0", "children": ["r4"], "item": "item", "index": "index"},
			"r4": {"kind": "slot", "name": "conversation.approval.detail", "spreads": ["e2"]}
		}
	}`
	logic := `(function () {
		globalThis.__np = {
			e0: function (ctx) { return true; },
			e1: function (ctx) { return {label: 'cond'}; },
			l0: function (ctx) { return ['a', 'b']; },
			e2: function (ctx) { return {label: ctx.item, idx: ctx.index}; }
		};
	})();`
	runtime := newHandRuntime(t, document, logic, sessionOptions())
	view := ui.NewTester(runtime.View, 600, 200)
	for _, want := range []string{"content:cond:x", "content:a:0", "content:b:1"} {
		if !view.HasText(want) {
			t.Fatalf("slot content %q missing: texts = %q", want, view.Texts())
		}
	}
	if problems := nonLogProblems(runtime); len(problems) != 0 {
		t.Fatalf("problems: %+v", problems)
	}
}

// TestSlotNodeAsPluginRoot covers the compiler's other shape: a plugin whose
// whole render surface is owner-provided content (ui-approval compiles to it).
func TestSlotNodeAsPluginRoot(t *testing.T) {
	const document = `{
		"version": 0,
		"plugin": {"name": "@mygo-fixture/slot-root", "entry": "logic.js", "root": "r0"},
		"nodes": {"r0": {"kind": "slot", "name": "conversation.approval.detail", "spreads": ["e0"]}}
	}`
	logic := `(function () {
		globalThis.__np = { e0: function (ctx) { return {label: 'root-owner'}; } };
	})();`
	registerSlotContributor(t)
	runtime := newHandRuntime(t, document, logic, sessionOptions())
	view := ui.NewTester(runtime.View, 600, 200)
	if !view.HasText("content:root-owner:x") {
		t.Fatalf("a slot node root did not render its owner content: texts = %q", view.Texts())
	}
	if problems := nonLogProblems(runtime); len(problems) != 0 {
		t.Fatalf("problems: %+v", problems)
	}

	// The same document with no content for the seat still renders (an empty
	// root), reporting the missing seat instead of failing to load or build.
	missing := `{
		"version": 0,
		"plugin": {"name": "@mygo-fixture/slot-root-missing", "entry": "logic.js", "root": "r0"},
		"nodes": {"r0": {"kind": "slot", "name": "conversation.nothing.card"}}
	}`
	empty := newHandRuntime(t, missing, `(function () { globalThis.__np = {}; })();`, Options{})
	_ = ui.NewTester(empty.View, 600, 200)
	problems := nonLogProblems(empty)
	if len(problems) != 1 || problems[0].Code != CodeSlotContent {
		t.Fatalf("problems = %+v, want one missing-slot diagnostic", problems)
	}
}

// TestSlotNodeSelfReferenceIsReportedAndSkipped pins the recursion guard: a
// plugin that renders its own seat, whose content renders the same seat again,
// records one cycle diagnostic and stops instead of hanging the frame.
func TestSlotNodeSelfReferenceIsReportedAndSkipped(t *testing.T) {
	document := `{
		"version": 0,
		"plugin": {"name": "@mygo-fixture/slot-cycle", "entry": "logic.js", "root": "r0"},
		"components": {"c0": {"render": "r1", "hooks": []}},
		"nodes": {
			"r0": {"kind": "element", "tag": "div", "children": ["r2", "r3"]},
			"r1": {"kind": "slot", "name": "conversation.approval.detail"},
			"r2": {"kind": "text", "value": "outside"},
			"r3": {"kind": "slot", "name": "conversation.approval.detail"}
		},
		"slots": [{"name": "conversation.approval.detail", "component": "c0"}]
	}`
	runtime := newHandRuntime(t, document, `(function () { globalThis.__np = {}; })();`, sessionOptions())
	view := ui.NewTester(runtime.View, 600, 200)
	if !view.HasText("outside") {
		t.Fatalf("a slot cycle blocked the rest of the tree: texts = %q", view.Texts())
	}
	problems := nonLogProblems(runtime)
	if len(problems) != 1 || problems[0].Code != CodeSlotCycle {
		t.Fatalf("problems = %+v, want one slot cycle diagnostic", problems)
	}
	if !strings.Contains(problems[0].Message, "conversation.approval.detail") {
		t.Fatalf("cycle message = %q, want the slot name", problems[0].Message)
	}
	t.Logf("self-reference problem: %s at %s: %s", problems[0].Code, problems[0].Where, problems[0].Message)
}

// TestSlotNodeCrossPluginCycleIsReportedAndSkipped is the same guard across two
// plugins: each one's seat renders the other's, so following the content would
// never end.
func TestSlotNodeCycleAcrossPluginsIsReportedAndSkipped(t *testing.T) {
	const documentA = `{
		"version": 0,
		"plugin": {"name": "@mygo-fixture/cycle-a", "entry": "logic.js", "root": "r0"},
		"components": {"cA": {"render": "r1", "hooks": []}},
		"nodes": {
			"r0": {"kind": "slot", "name": "conversation.cycle.a"},
			"r1": {"kind": "slot", "name": "conversation.cycle.b"}
		},
		"slots": [{"name": "conversation.cycle.a", "component": "cA"}]
	}`
	const documentB = `{
		"version": 0,
		"plugin": {"name": "@mygo-fixture/cycle-b", "entry": "logic.js", "root": "r0"},
		"components": {"cB": {"render": "r1", "hooks": []}},
		"nodes": {
			"r0": {"kind": "slot", "name": "conversation.cycle.b"},
			"r1": {"kind": "slot", "name": "conversation.cycle.a"}
		},
		"slots": [{"name": "conversation.cycle.b", "component": "cB"}]
	}`
	runtimeA := newHandRuntime(t, documentA, emptyLogic, Options{})
	t.Cleanup(runtimeA.RegisterSlots())
	runtimeB := newHandRuntime(t, documentB, emptyLogic, Options{})
	t.Cleanup(runtimeB.RegisterSlots())
	_ = ui.NewTester(runtimeA.View, 400, 200)
	// The cycle closes while the second plugin follows the first one's content,
	// so that runtime records the diagnostic and both frames finish.
	problems := nonLogProblems(runtimeB)
	if len(problems) != 1 || problems[0].Code != CodeSlotCycle {
		t.Fatalf("problems = %+v, want one cross-plugin cycle diagnostic", problems)
	}
	if !strings.Contains(problems[0].Message, "conversation.cycle.a") {
		t.Fatalf("cycle message = %q, want the seat it closed on", problems[0].Message)
	}
	t.Logf("cross-plugin cycle problem: %s at %s: %s", problems[0].Code, problems[0].Where, problems[0].Message)
}

// TestSlotNodePropsMergeInOrder checks that a slot node's static props and its
// spreads reach the content as owner props, later spreads winning.
func TestSlotNodePropsMergeInOrder(t *testing.T) {
	registerSlotContributor(t)
	document := `{
		"version": 0,
		"plugin": {"name": "@mygo-fixture/slot-merge", "entry": "logic.js", "root": "r0"},
		"nodes": {
			"r0": {"kind": "slot", "name": "conversation.approval.detail",
				"props": {"label": "static"}, "spreads": ["e0", "e1"]}
		}
	}`
	logic := `(function () {
		globalThis.__np = {
			e0: function (ctx) { return {label: 'first', extra: 'kept'}; },
			e1: function (ctx) { return {label: 'second'}; }
		};
	})();`
	runtime := newHandRuntime(t, document, logic, sessionOptions())
	view := ui.NewTester(runtime.View, 600, 200)
	if !view.HasText("content:second:x") {
		t.Fatalf("spread merge order is wrong: texts = %q", view.Texts())
	}
	if problems := nonLogProblems(runtime); len(problems) != 0 {
		t.Fatalf("problems: %+v", problems)
	}
}

// TestSlotNodeRejectsMissingName covers the load-time half: the compiler's slot
// node needs a name, and an empty or blank one is a document error.
func TestSlotNodeRejectsMissingName(t *testing.T) {
	for _, name := range []string{``, `   `} {
		document := `{
			"version": 0,
			"plugin": {"name": "@mygo-fixture/slot-nameless", "entry": "logic.js", "root": "r0"},
			"nodes": {"r0": {"kind": "slot", "name": "` + name + `"}}
		}`
		_, err := ParseIR([]byte(document))
		assertCode(t, err, CodeMissingField)
		if !strings.Contains(err.Error(), "nodes.r0.name") {
			t.Fatalf("error %v does not name the slot node's name field", err)
		}
	}
}

// TestSlotNodeRejectsCyclicNodeProp covers the graph half: a slot node whose own
// node-valued prop nests back into the slot would materialize forever.
func TestSlotNodeRejectsCyclicNodeProp(t *testing.T) {
	document := `{
		"version": 0,
		"plugin": {"name": "@mygo-fixture/slot-prop-cycle", "entry": "logic.js", "root": "r0"},
		"components": {"c0": {"render": "r0", "hooks": []}},
		"nodes": {
			"r0": {"kind": "slot", "name": "conversation.approval.detail", "props": {"icon": {"node": "r0"}}}
		}
	}`
	_, err := ParseIR([]byte(document))
	assertCode(t, err, CodeCycle)
}

// TestStructureFixtureSlotNodes is the real-compiler case: the structure fixture
// now carries slot nodes and a node-valued prop, loads, and renders its owner
// content through the host registry; without content the same tree still renders
// and reports one diagnostic per unregistered seat.
func TestStructureFixtureSlotNodes(t *testing.T) {
	dir := filepath.Join(fixtureRoot, "structure", "expected")
	if _, err := os.Stat(filepath.Join(dir, IRFileName)); err != nil {
		t.Skip("compiler fixture structure is not present")
	}
	ir, source, _, err := readPlugin(dir)
	if err != nil {
		t.Fatal(err)
	}
	seats := 0
	nodeProps := 0
	for _, node := range ir.Nodes {
		if node.Kind == KindSlot {
			seats++
		}
		for _, value := range node.Props {
			if _, ok := nodePropReference(value); ok {
				nodeProps++
			}
		}
	}
	if seats == 0 {
		t.Skip("compiler fixture structure has no slot nodes yet")
	}
	if nodeProps == 0 {
		t.Fatalf("structure fixture carries no node-valued prop; the runtime contract is untested")
	}

	// With owner content for every seat the fixture names, the whole tree
	// renders without a diagnostic.
	selectedTab := ""
	actions := map[string]any{"setTab": func(tab string) { selectedTab = tab }}
	runtime, err := New(ir, source, Options{
		SlotContent: ownerSlotContent("owner"), SyncHostCalls: true,
		Host: HostServices{HostCall: func(method string, payload any) (any, error) {
			if method != "props.actions.setTab" || payload != `["installed"]` {
				t.Fatalf("unexpected owner action: %s %v", method, payload)
			}
			actions["setTab"].(func(string))("installed")
			return nil, nil
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = runtime.Close() }()
	props := map[string]any{
		"actions": actions,
		"__hooks": map[string]any{
			"projection": map[string]any{
				"plan": map[string]any{"mode": "list", "rows": []any{"row-a"}},
			},
		},
	}
	view := ui.NewTesterWith(func(c *ui.Context) {
		runtime.RenderSlot(c, "settings.general.item", props)
	}, 900, 700, ui.TesterOptions{Dark: true})
	if selectedTab != "installed" {
		t.Fatalf("original structure effect selected %q, want installed", selectedTab)
	}
	if !view.HasText("owner:structure.slot:") {
		t.Fatalf("the fixture's slot node did not render owner content: texts = %q", view.Texts())
	}
	if problems := nonLogProblems(runtime); len(problems) != 0 {
		t.Fatalf("problems with content for every seat: %+v", problems)
	}
	if os.Getenv("NP_SHOTS") == "1" {
		writeScreenshot(t, view, "runtime-structure-slots.png")
	}

	// Without content the same load succeeds, the rest of the tree renders, and
	// each unregistered seat is reported once.
	bare, err := New(ir, source, Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = bare.Close() }()
	bareView := ui.NewTesterWith(func(c *ui.Context) {
		bare.RenderSlot(c, "settings.general.item", props)
	}, 900, 700, ui.TesterOptions{Dark: true})
	if !bareView.HasText("heading") || !bareView.HasText("toggle") {
		t.Fatalf("missing slot content blocked the fixture tree: texts = %q", bareView.Texts())
	}
	missing := 0
	for _, problem := range nonLogProblems(bare) {
		if problem.Code != CodeSlotContent {
			t.Fatalf("an unregistered seat failed the fixture some other way: %+v", problem)
		}
		named := false
		for _, node := range ir.Nodes {
			if node.Kind == KindSlot && strings.Contains(problem.Message, node.Name) {
				named = true
				break
			}
		}
		if !named {
			t.Fatalf("missing-slot diagnostic %q does not name a slot node of the fixture", problem.Message)
		}
		missing++
	}
	if missing < 1 {
		t.Fatalf("the fixture rendered its unregistered seats without a diagnostic: %+v", nonLogProblems(bare))
	}
}

// textIndex returns the position of the first text in a rendered frame that
// contains want, or -1.
func textIndex(texts []string, want string) int {
	for index, text := range texts {
		if strings.Contains(text, want) {
			return index
		}
	}
	return -1
}

// multiContributorDocument is one plugin that contributes one seat rendering a
// fixed text, so two of them can fill one slot name from two owners.
func multiContributorDocument(plugin, slot, text string) string {
	return `{
		"version": 0,
		"plugin": {"name": "` + plugin + `", "entry": "logic.js", "root": "r0"},
		"components": {"c0": {"render": "r0", "hooks": []}},
		"nodes": {"r0": {"kind": "text", "value": "` + text + `"}},
		"slots": [{"name": "` + slot + `", "component": "c0", "title": "` + text + `"}]
	}`
}

// TestSlotNodeRendersEveryContributionInRegistrationOrder is the core of the
// list model: one slot name seats every contribution registered for it, in
// registration order, instead of one winner swallowing the others.
func TestSlotNodeRendersEveryContributionInRegistrationOrder(t *testing.T) {
	const slot = "conversation.multi.order.card"
	first := newHandRuntime(t, multiContributorDocument("@mygo-fixture/multi-first", slot, "first-body"), emptyLogic, Options{})
	t.Cleanup(first.RegisterSlots())
	second := newHandRuntime(t, multiContributorDocument("@mygo-fixture/multi-second", slot, "second-body"), emptyLogic, Options{})
	t.Cleanup(second.RegisterSlots())

	contributions := 0
	for _, contribution := range ConversationContributions() {
		if contribution.Name == slot {
			contributions++
		}
	}
	if contributions != 2 {
		t.Fatalf("the conversation catalog seats %d contributions for %q, want both owners", contributions, slot)
	}

	document := `{
		"version": 0,
		"plugin": {"name": "@mygo-fixture/multi-consumer", "entry": "logic.js", "root": "r0"},
		"nodes": {"r0": {"kind": "slot", "name": "` + slot + `"}}
	}`
	consumer := newHandRuntime(t, document, emptyLogic, Options{})
	view := ui.NewTester(consumer.View, 600, 200)
	firstAt := textIndex(view.Texts(), "first-body")
	secondAt := textIndex(view.Texts(), "second-body")
	if firstAt < 0 || secondAt < 0 {
		t.Fatalf("both contributions must render: texts = %q", view.Texts())
	}
	if firstAt > secondAt {
		t.Fatalf("contributions rendered out of registration order: texts = %q", view.Texts())
	}
	if problems := nonLogProblems(consumer); len(problems) != 0 {
		t.Fatalf("problems: %+v", problems)
	}
}

// multiApplyDocument declares one contribution and __np.apply registers it
// again plus a second contribution for the same name, so the registry sees a
// duplicate seat and a sibling body.
const multiApplyDocument = `{
	"version": 0,
	"plugin": {"name": "@mygo-fixture/multi-apply", "entry": "logic.js", "root": "r0"},
	"components": {
		"cA": {"render": "rA", "hooks": []},
		"cB": {"render": "rB", "hooks": []}
	},
	"nodes": {
		"r0": {"kind": "slot", "name": "conversation.multi.apply.card"},
		"rA": {"kind": "text", "value": "alpha-body"},
		"rB": {"kind": "text", "value": "beta-body"}
	},
	"slots": [{"name": "conversation.multi.apply.card", "component": "cA", "id": "declared", "title": "Declared"}]
}`

const multiApplyLogic = `(function () {
	globalThis.__np = {
		apply: function (ctx) {
			ctx.slots.register({name: 'conversation.multi.apply.card', id: 'applied', title: 'Applied', order: 2}, 'cA');
			ctx.slots.register({name: 'conversation.multi.apply.card', id: 'sibling'}, 'cB');
		}
	};
})();`

// TestSlotSeatsMultipleContributionsAndDedupesOne checks the seating model on
// one plugin: a repeated (name, component) registration folds into the earlier
// seat and is noted, while a second component of the same name stays a
// contribution of its own, in registration order.
func TestSlotSeatsMultipleContributionsAndDedupesOne(t *testing.T) {
	runtime := loadApplyFixture(t, multiApplyDocument, multiApplyLogic)
	const slot = "conversation.multi.apply.card"
	want := []SlotDecl{
		{Name: slot, Component: "cA", ID: "applied", Title: "Applied", Order: 2},
		{Name: slot, Component: "cB", ID: "sibling"},
	}
	if got := runtime.effectiveSlots(); !reflect.DeepEqual(got, want) {
		t.Fatalf("seated slots = %+v, want %+v", got, want)
	}
	if got := runtime.SlotNames(); !reflect.DeepEqual(got, []string{slot}) {
		t.Fatalf("SlotNames = %q, want one entry for the shared name", got)
	}
	notes := runtime.SlotSeatNotes()
	if len(notes) != 1 || !strings.Contains(notes[0], "duplicate") || !strings.Contains(notes[0], "cA") {
		t.Fatalf("duplicate-registration info = %q, want one note naming component cA", notes)
	}
	contributions := runtime.Slots()
	if len(contributions) != 2 {
		t.Fatalf("Slots returned %d contributions, want both bodies", len(contributions))
	}
	for _, contribution := range contributions {
		if contribution.Owner != runtime.PluginName() || contribution.Name != slot {
			t.Fatalf("contribution lost its owner or name: %+v", contribution)
		}
	}
	view := ui.NewTester(func(c *ui.Context) {
		runtime.RenderSlot(c, slot, nil)
	}, 600, 200)
	if got := strings.Count(strings.Join(view.Texts(), "|"), "alpha-body"); got != 1 {
		t.Fatalf("the deduplicated body rendered %d times, want once: texts = %q", got, view.Texts())
	}
	alphaAt := textIndex(view.Texts(), "alpha-body")
	betaAt := textIndex(view.Texts(), "beta-body")
	if alphaAt < 0 || betaAt < 0 || alphaAt > betaAt {
		t.Fatalf("both bodies must render in registration order: texts = %q", view.Texts())
	}
	if problems := nonLogProblems(runtime); len(problems) != 0 {
		t.Fatalf("problems: %+v", problems)
	}
}

// TestSlotNodeCycleInOneContributionKeepsSibling pins the per-contribution
// guard: one body that renders its own seat is reported and skipped, while the
// sibling contribution of the same name still renders.
func TestSlotNodeCycleInOneContributionKeepsSibling(t *testing.T) {
	const document = `{
		"version": 0,
		"plugin": {"name": "@mygo-fixture/multi-cycle", "entry": "logic.js", "root": "r0"},
		"components": {
			"cLoop": {"render": "rLoop", "hooks": []},
			"cSibling": {"render": "rSibling", "hooks": []}
		},
		"nodes": {
			"r0": {"kind": "slot", "name": "conversation.multi.cycle.card"},
			"rLoop": {"kind": "slot", "name": "conversation.multi.cycle.card"},
			"rSibling": {"kind": "text", "value": "sibling-body"}
		},
		"slots": [
			{"name": "conversation.multi.cycle.card", "component": "cLoop"},
			{"name": "conversation.multi.cycle.card", "component": "cSibling"}
		]
	}`
	runtime := newHandRuntime(t, document, emptyLogic, Options{})
	view := ui.NewTester(runtime.View, 600, 200)
	if !view.HasText("sibling-body") {
		t.Fatalf("one cycling contribution hid its sibling: texts = %q", view.Texts())
	}
	problems := nonLogProblems(runtime)
	cycles := 0
	for _, problem := range problems {
		if problem.Code == CodeSlotCycle {
			cycles++
		}
	}
	if cycles != 1 {
		t.Fatalf("problems = %+v, want one slot cycle diagnostic", problems)
	}
}

// TestSlotSeatsOneSettingsPagePerName pins the one-page rule: a settings name is
// one page, so the kernel settings registry holds one registration per
// "<plugin>:<slot>" and rendering follows the same page. The winner is the
// higher Priority, the later registration breaking a tie — the kernel registry's
// own rule (internal/kernel/slots/registry.go:55-78) — and the dropped
// contribution is recorded as an informational note.
func TestSlotSeatsOneSettingsPagePerName(t *testing.T) {
	const slot = "settings.general.multi"
	document := func(slots string) string {
		return `{
			"version": 0,
			"plugin": {"name": "@mygo-fixture/settings-multi", "entry": "logic.js", "root": "r0"},
			"components": {
				"cFirst": {"render": "rFirst", "hooks": []},
				"cSecond": {"render": "rSecond", "hooks": []},
				"cHigh": {"render": "rHigh", "hooks": []}
			},
			"nodes": {
				"r0": {"kind": "text", "value": "root"},
				"rFirst": {"kind": "text", "value": "first-page"},
				"rSecond": {"kind": "text", "value": "second-page"},
				"rHigh": {"kind": "text", "value": "high-page"}
			},
			"slots": [` + slots + `]
		}`
	}
	// A higher priority wins even though it registered first.
	runtime := newHandRuntime(t, document(
		`{"name": "`+slot+`", "component": "cHigh", "id": "high", "priority": 5},
		 {"name": "`+slot+`", "component": "cFirst", "id": "first"},
		 {"name": "`+slot+`", "component": "cSecond", "id": "second"}`), emptyLogic, Options{})
	if got := len(runtime.Slots()); got != 3 {
		t.Fatalf("the model keeps %d contributions, want all three (one-page seating is a publish rule)", got)
	}
	notes := runtime.SlotSeatNotes()
	if len(notes) != 1 || !strings.Contains(notes[0], slot) || !strings.Contains(notes[0], "settings section") {
		t.Fatalf("settings seating info = %q, want one note about the section name", notes)
	}
	view := ui.NewTester(func(c *ui.Context) {
		runtime.RenderSlot(c, slot, nil)
	}, 600, 200)
	if view.HasText("first-page") || view.HasText("second-page") || !view.HasText("high-page") {
		t.Fatalf("the settings page is not the priority winner: texts = %q", view.Texts())
	}

	unregister := runtime.RegisterSlots()
	defer unregister()
	var pages []slots.SettingsSection
	for _, section := range slots.SettingsSections() {
		if section.ID == runtime.PluginName()+":"+slot {
			pages = append(pages, section)
		}
	}
	if len(pages) != 1 {
		t.Fatalf("kernel registry seats %d pages for %q, want one", len(pages), slot)
	}
	page := ui.NewTester(func(c *ui.Context) { pages[0].Render(c, noSettingsHost{}) }, 600, 200)
	if !page.HasText("high-page") {
		t.Fatalf("the registered settings page is not the priority winner: texts = %q", page.Texts())
	}
	published := 0
	for _, contribution := range Contributions("settings") {
		if contribution.Name != slot {
			continue
		}
		published++
		if contribution.Component != "cHigh" {
			t.Fatalf("the settings catalog published %q, want the page the kernel holds", contribution.Component)
		}
	}
	if published != 1 {
		t.Fatalf("the settings catalog publishes %d contributions for one name, want one page", published)
	}

	// Equal priorities fall to the later registration, the kernel's own tie-break.
	tie := newHandRuntime(t, document(
		`{"name": "`+slot+`", "component": "cFirst", "id": "first"},
		 {"name": "`+slot+`", "component": "cSecond", "id": "second"}`), emptyLogic, Options{})
	tieView := ui.NewTester(func(c *ui.Context) { tie.RenderSlot(c, slot, nil) }, 600, 200)
	if tieView.HasText("first-page") || !tieView.HasText("second-page") {
		t.Fatalf("an equal-priority tie did not fall to the later registration: texts = %q", tieView.Texts())
	}
}
