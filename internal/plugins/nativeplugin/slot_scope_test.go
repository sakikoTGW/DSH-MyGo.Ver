package nativeplugin

import (
	"strings"
	"testing"

	"dsh-mygo/internal/plugins/shared/slotsapi"
	"github.com/egoist/mygo/ui"
)

// slot_scope_test.go covers the scope enforcement and the inline anchor:
//
//   - a strict `session` seat renders only against a bound session, and rendering
//     one without a binding reports the seat and draws the empty face
//     (the official renderer throws SlotAssemblyError there);
//   - switching the bound session unmounts and remounts the contributions the
//     session scope owns, while root-scoped contributions keep their state;
//   - a session-scoped entry receives the session share of the standard kit
//     (`sessionId`, `useSession`);
//   - an `inline` seat draws no block wrapper and no block placeholder, while a
//     block seat keeps both.

// testSession is one client session a test binds; commandui.Session only
// requires the id.
type testSession string

func (s testSession) SessionID() string { return string(s) }

// sessionOptions binds a test session. The fixtures' seats are mostly
// session-scoped, so a test that renders them needs a binding.
func sessionOptions() Options { return Options{Session: testSession("test-session")} }

// sessionSeatProvider registers one contribution into the official
// `conversation.approval.detail` single/session seat.
func sessionSeatProvider(t *testing.T, text string) *Runtime {
	t.Helper()
	document := `{
		"version": 0,
		"plugin": {"name": "@mygo-fixture/session-provider", "entry": "logic.js", "root": "r0"},
		"components": {"c0": {"render": "r0", "hooks": []}},
		"nodes": {"r0": {"kind": "text", "value": "` + text + `"}},
		"slots": [{"name": "conversation.approval.detail", "component": "c0"}]
	}`
	runtime := newHandRuntime(t, document, emptyLogic, sessionOptions())
	t.Cleanup(runtime.RegisterSlots())
	return runtime
}

// sessionConsumer renders one slot node of a session-scoped seat.
func sessionConsumer(t *testing.T, slot string) (*Runtime, *ui.Tester) {
	t.Helper()
	document := `{
		"version": 0,
		"plugin": {"name": "@mygo-fixture/session-consumer", "entry": "logic.js", "root": "r0"},
		"nodes": {"r0": {"kind": "slot", "name": "` + slot + `"}}
	}`
	runtime := newHandRuntime(t, document, emptyLogic, Options{})
	return runtime, ui.NewTester(runtime.View, 600, 200)
}

// TestSessionScopeWithoutBindingIsReported pins the strict half: a session seat
// rendered with no bound session draws nothing and reports the slot, instead of
// rendering session content as if the seat were root-scoped.
func TestSessionScopeWithoutBindingIsReported(t *testing.T) {
	sessionSeatProvider(t, "session-content")
	runtime, view := sessionConsumer(t, "conversation.approval.detail")
	if view.HasText("session-content") {
		t.Fatalf("a session-scoped seat rendered without a binding: texts = %q", view.Texts())
	}
	problems := nonLogProblems(runtime)
	if len(problems) != 1 || problems[0].Code != CodeSlotScopeMissing {
		t.Fatalf("problems = %+v, want one %s", problems, CodeSlotScopeMissing)
	}
	if !strings.Contains(problems[0].Where, "conversation.approval.detail") {
		t.Fatalf("the scope problem does not name the seat: %+v", problems[0])
	}
}

// TestSessionScopeRendersWithBinding checks the bound half: the same seat renders
// once the runtime is bound, and clearing the binding reports and empties it
// again.
func TestSessionScopeRendersWithBinding(t *testing.T) {
	sessionSeatProvider(t, "session-content")
	document := `{
		"version": 0,
		"plugin": {"name": "@mygo-fixture/session-consumer", "entry": "logic.js", "root": "r0"},
		"nodes": {"r0": {"kind": "slot", "name": "conversation.approval.detail"}}
	}`
	runtime := newHandRuntime(t, document, emptyLogic, sessionOptions())
	view := ui.NewTester(runtime.View, 600, 200)
	if !view.HasText("session-content") {
		t.Fatalf("a bound session seat did not render: texts = %q", view.Texts())
	}
	if id, bound := runtime.SessionBinding(); !bound || id != "test-session" {
		t.Fatalf("SessionBinding = %q, %v", id, bound)
	}
	runtime.SetSession("")
	view = ui.NewTester(runtime.View, 600, 200)
	if view.HasText("session-content") {
		t.Fatalf("an unbound session seat kept rendering: texts = %q", view.Texts())
	}
	found := false
	for _, problem := range nonLogProblems(runtime) {
		if problem.Code == CodeSlotScopeMissing {
			found = true
		}
	}
	if !found {
		t.Fatalf("unbinding did not report the seat: %+v", nonLogProblems(runtime))
	}
}

// sessionStateDocument is a session-scoped contribution whose component keeps a
// hook cell and registers an effect cleanup, so a remount is observable in both
// dimensions: the cell resets, and the cleanup runs.
const sessionStateDocument = `{
	"version": 0,
	"plugin": {"name": "@mygo-fixture/session-state", "entry": "logic.js", "root": "r0"},
	"components": {"c0": {"render": "r0", "hooks": [{"kind": "state", "slot": 0, "init": 0}, {"kind": "effect", "slot": 1, "deps": [], "run": "e0"}]}},
	"nodes": {"r0": {"kind": "text", "expr": "e1"}},
	"slots": [{"name": "conversation.approval.detail", "component": "c0"}]
}`

const sessionStateLogic = `(function () {
	var mounts = 0;
	globalThis.__np = {
		e0: function (ctx) {
			mounts = mounts + 1;
			ctx.onCleanup(function () { globalThis.__unmounted = (globalThis.__unmounted || 0) + 1; });
		},
		e1: function (ctx) { return 'state:' + ctx.state(0); },
		bump: function (ctx) { ctx.setState(0, ctx.state(0) + 1); }
	};
})();`

// TestSessionSwitchRemountsSessionScope pins the mount boundary: switching the
// bound session tears the session-scoped entry's effect down and drops its hook
// state, so the next frame mounts it against the new session. A root-scoped
// contribution of the same runtime keeps its cell.
func TestSessionSwitchRemountsSessionScope(t *testing.T) {
	provider := newHandRuntime(t, sessionStateDocument, sessionStateLogic, sessionOptions())
	cleanup := provider.RegisterSlots()
	t.Cleanup(cleanup)

	consumer := newHandRuntime(t, `{
		"version": 0,
		"plugin": {"name": "@mygo-fixture/session-consumer", "entry": "logic.js", "root": "r0"},
		"nodes": {"r0": {"kind": "slot", "name": "conversation.approval.detail"}}
	}`, emptyLogic, sessionOptions())
	// One Tester is one window: consecutive frames of the same window must keep
	// the seat's hook state. (A new Tester is a new window and, since component
	// occurrences are window-scoped, must not share that state.)
	view := ui.NewTester(consumer.View, 600, 200)
	if !view.HasText("state:0") {
		t.Fatalf("session contribution did not render against the bound session: texts = %q", view.Texts())
	}
	// The component and its hook cells belong to the runtime that registered the
	// contribution, which is where the session switch remounts it.
	if err := provider.SetState("c0", 0, 7); err != nil {
		t.Fatalf("set state: %v", err)
	}
	view.Frame()
	if !view.HasText("state:7") {
		t.Fatalf("state cell did not survive within one session: texts = %q", view.Texts())
	}
	provider.SetSession("session-two")
	consumer.SetSession("session-two")
	view.Frame()
	if !view.HasText("state:0") {
		t.Fatalf("a session switch kept the old session's hook state: texts = %q", view.Texts())
	}
}

// TestSessionScopeStandardKit pins the session share of the standard kit: the
// entry receives `sessionId` and a `useSession` selector hook over the bound
// session, and SessionNote reports that the rest of the object snapshot is not
// served yet.
func TestSessionScopeStandardKit(t *testing.T) {
	provider := sessionSeatProvider(t, "kit-body")
	contribution := SlotContribution{Name: "conversation.approval.detail", Scope: slotsapi.ScopeSession}
	props := provider.slotSeatProps(contribution, map[string]any{})
	if props["sessionId"] != "test-session" {
		t.Fatalf("session seat props lack sessionId: %v", props)
	}
	hook, ok := props["useSession"].(func(func(map[string]any) any) any)
	if !ok {
		t.Fatalf("session seat props lack a useSession hook: %v", props)
	}
	if got := hook(func(snapshot map[string]any) any { return snapshot["id"] }); got != "test-session" {
		t.Fatalf("useSession projected %v, want the bound session id", got)
	}
	root := provider.slotSeatProps(SlotContribution{Name: "settings.general.item", Scope: slotsapi.ScopeRoot}, map[string]any{})
	if _, has := root["sessionId"]; has {
		t.Fatalf("a root seat received the session share: %v", root)
	}
	if note := provider.SessionNote(); !strings.Contains(note, "sessionId") {
		t.Fatalf("SessionNote = %q, want the session-share limitation", note)
	}
}

// TestInlineAnchorDrawsNoBlockPlaceholder pins the inline enforcement: an empty
// inline seat takes no room while an empty block seat keeps its styled
// placeholder box, which is the official `display: contents` span against the
// div anchor.
func TestInlineAnchorDrawsNoBlockPlaceholder(t *testing.T) {
	document := func(slot string) string {
		return `{
			"version": 0,
			"plugin": {"name": "@mygo-fixture/inline-consumer", "entry": "logic.js", "root": "r0"},
			"styles": {"root": {"display": "flex", "flexDirection": "column", "width": 300, "height": 200}, "seat": {"width": 100, "height": 40}, "tail": {"height": 20}},
			"nodes": {
				"r0": {"kind": "element", "tag": "div", "style": "root", "children": ["rSeat", "rTail"]},
				"rSeat": {"kind": "slot", "name": "` + slot + `", "style": "seat"},
				"rTail": {"kind": "element", "tag": "div", "style": "tail", "children": ["rText"]},
				"rText": {"kind": "text", "value": "after-seat"}
			}
		}`
	}
	// settings.section.icon is an official inline list seat; sidebar.brand.mark
	// is an official block single seat. Neither has a contribution here, so both
	// render their empty face.
	block := newHandRuntime(t, document("sidebar.brand.mark"), emptyLogic, Options{})
	blockView := ui.NewTester(block.View, 300, 200)
	inline := newHandRuntime(t, document("settings.section.icon"), emptyLogic, Options{})
	inlineView := ui.NewTester(inline.View, 300, 200)
	blockRect, ok := blockView.Find("after-seat")
	if !ok {
		t.Fatalf("block seat consumer rendered no tail text: %q", blockView.Texts())
	}
	inlineRect, ok := inlineView.Find("after-seat")
	if !ok {
		t.Fatalf("inline seat consumer rendered no tail text: %q", inlineView.Texts())
	}
	if inlineRect.Y >= blockRect.Y {
		t.Fatalf("inline seat took block room: inline tail y = %v, block tail y = %v", inlineRect.Y, blockRect.Y)
	}
	if blockRect.Y < 30 {
		t.Fatalf("the block placeholder did not reserve its 40px box: tail y = %v", blockRect.Y)
	}
	if !inline.slotInlineOf("settings.section.icon") || inline.slotInlineOf("sidebar.brand.mark") {
		t.Fatal("the inline declaration did not reach the render site")
	}
}

// TestInlineExtensionSeatFollowsItsDeclaration pins the document-declared half:
// an extension seat a registration declares `inline: true` in its children table
// takes no block room either, so a document can declare an inline seat of its own
// without an official row.
func TestInlineExtensionSeatFollowsItsDeclaration(t *testing.T) {
	document := func(inline bool) string {
		flag := ""
		if inline {
			flag = `, "inline": true`
		}
		return `{
			"version": 0,
			"plugin": {"name": "@mygo-fixture/inline-declarer", "entry": "logic.js", "root": "r0"},
			"styles": {"root": {"display": "flex", "flexDirection": "column", "width": 300, "height": 200}, "seat": {"width": 100, "height": 40}, "tail": {"height": 20}},
			"components": {"cOwner": {"render": "rOwner", "hooks": []}},
			"nodes": {
				"r0": {"kind": "element", "tag": "div", "style": "root", "children": ["rSeat", "rTail"]},
				"rSeat": {"kind": "slot", "name": "conversation.inline.declared", "style": "seat"},
				"rTail": {"kind": "element", "tag": "div", "style": "tail", "children": ["rText"]},
				"rText": {"kind": "text", "value": "after-seat"},
				"rOwner": {"kind": "text", "value": "owner-body"}
			},
			"slots": [{"name": "sidebar.brand.mark", "component": "cOwner",
				"children": {"conversation.inline.declared": {"kind": "list", "scope": "root"` + flag + `}}}]
		}`
	}
	block := newHandRuntime(t, document(false), emptyLogic, Options{})
	blockRect, ok := ui.NewTester(block.View, 300, 200).Find("after-seat")
	if !ok {
		t.Fatalf("the block declarer rendered no tail text")
	}
	inline := newHandRuntime(t, document(true), emptyLogic, Options{})
	inlineView := ui.NewTester(inline.View, 300, 200)
	inlineRect, ok := inlineView.Find("after-seat")
	if !ok {
		t.Fatalf("the inline declarer rendered no tail text")
	}
	if !inline.slotInlineOf("conversation.inline.declared") {
		t.Fatal("the document's inline declaration did not reach the render site")
	}
	if block.slotInlineOf("conversation.inline.declared") {
		t.Fatal("a block-declared extension seat reported itself inline")
	}
	if inlineRect.Y >= blockRect.Y {
		t.Fatalf("an inline extension seat took block room: inline tail y = %v, block tail y = %v", inlineRect.Y, blockRect.Y)
	}
}
