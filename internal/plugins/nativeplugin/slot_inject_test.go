package nativeplugin

import (
	"strings"
	"testing"

	"dsh-mygo/internal/plugins/shared/slotsapi"
	"github.com/egoist/mygo/ui"
)

// slot_inject_test.go covers the wait half of ctx.slots.inject
// (packages/client/ui-renderer/src/client/registry.ts:218-295):
//
//   - a call armed before the seat is declared waits, and the declaration commit
//     runs it;
//   - the disposer it returns tears the effect down (the cascade), and the
//     controller's own disposer cancels the wait;
//   - a collapse disposes the effect and a later declaration runs it again;
//   - the runtime's unload retires the wait and whatever the callback installed.

// injectFixtureDocument declares one extension seat contribution (which is what
// declares the seat) and a consumer node that renders it, so the seat exists only
// after the load's declaration pass.
func injectFixtureDocument(slot string) string {
	return `{
		"version": 0,
		"plugin": {"name": "@mygo-fixture/inject", "entry": "logic.js", "root": "r0"},
		"components": {
			"cBase": {"render": "rBase", "hooks": []},
			"cInjected": {"render": "rInjected", "hooks": []}
		},
		"nodes": {
			"r0": {"kind": "slot", "name": "` + slot + `"},
			"rBase": {"kind": "text", "value": "base-body"},
			"rInjected": {"kind": "text", "value": "injected-body"}
		},
		"slots": [{"name": "` + slot + `", "component": "cBase", "id": "base"}]
	}`
}

// injectFixtureLogic is the apply body: the inject call runs before any
// extension seat is declared, so it must wait, and its callback returns the
// disposer ctx.slots.register hands back.
const injectFixtureLogic = `(function () {
	globalThis.__np = {
		apply: function (ctx) {
			ctx.slots.inject('` + injectSlot + `', function () {
				return ctx.slots.register({name: '` + injectSlot + `', id: 'injected'}, 'cInjected');
			});
			return [];
		}
	};
})();`

const injectSlot = "conversation.inject.wait.card"

// TestSlotInjectWaitsForDeclarationThenSeats is the core case: the call is armed
// while the seat is undeclared, the declaration commit runs the callback, and the
// contribution it registers renders beside the one that declared the seat.
func TestSlotInjectWaitsForDeclarationThenSeats(t *testing.T) {
	runtime := newHandRuntime(t, injectFixtureDocument(injectSlot), injectFixtureLogic, Options{})
	if keys := runtime.slotInjectionKeys(); len(keys) != 1 || keys[0] != injectSlot {
		t.Fatalf("armed injections = %v, want the waiting seat", keys)
	}
	if spec, declared := runtime.ledger.liveSpec(injectSlot); !declared || spec.Kind == "" {
		t.Fatalf("the fixture did not declare the seat: %+v %v", spec, declared)
	}
	view := ui.NewTester(runtime.View, 600, 200)
	if !view.HasText("base-body") || !view.HasText("injected-body") {
		t.Fatalf("the injected contribution did not render beside its declaring sibling: texts = %q", view.Texts())
	}
	if problems := nonLogProblems(runtime); len(problems) != 0 {
		t.Fatalf("problems: %+v", problems)
	}
}

// TestSlotInjectDisposerCascades pins the cascade: the callback's returned
// disposer removes its contribution, and the controller's own disposer also
// cancels the wait.
func TestSlotInjectDisposerCascades(t *testing.T) {
	runtime := newHandRuntime(t, injectFixtureDocument(injectSlot), injectFixtureLogic, Options{})
	view := ui.NewTester(runtime.View, 600, 200)
	if !view.HasText("injected-body") {
		t.Fatalf("injected contribution missing before disposal: %q", view.Texts())
	}
	runtime.mu.Lock()
	injection := runtime.injections[0]
	runtime.mu.Unlock()
	runtime.disposeSlotInjection(injection)
	view = ui.NewTester(runtime.View, 600, 200)
	if view.HasText("injected-body") {
		t.Fatalf("the cascade did not remove the injected contribution: %q", view.Texts())
	}
	if !view.HasText("base-body") {
		t.Fatalf("the disposal removed the declaring sibling too: %q", view.Texts())
	}
	if keys := runtime.slotInjectionKeys(); len(keys) != 0 {
		t.Fatalf("disposal left armed injections: %v", keys)
	}
	// Idempotent: a second disposal is a no-op, not a second teardown.
	runtime.disposeSlotInjection(injection)
}

// TestSlotInjectUnloadRetiresInstalledEffects pins the unload half: the runtime's
// teardown disposes what the callback installed and drops the wait.
func TestSlotInjectUnloadRetiresInstalledEffects(t *testing.T) {
	document := `{
		"version": 0,
		"plugin": {"name": "@mygo-fixture/inject-unload", "entry": "logic.js", "root": "r0"},
		"components": {"c0": {"render": "r0", "hooks": []}},
		"nodes": {"r0": {"kind": "text", "value": "root"}}
	}`
	logic := `(function () {
		globalThis.__np = {
			apply: function (ctx) {
				ctx.slots.inject('conversation.inject.unload.card', function () {
					return ctx.commandUi.register({name: 'injected-command', label: function () { return 'Injected'; }});
				});
				return [];
			}
		};
	})();`
	runtime := newHandRuntime(t, document, logic, Options{})
	// The seat is never declared here, so the callback is still waiting and the
	// command has not been installed.
	if names := runtime.CommandNames(); len(names) != 0 {
		t.Fatalf("a waiting inject callback installed its effect early: %v", names)
	}
	runtime.disposeSlotInjections()
	if keys := runtime.slotInjectionKeys(); len(keys) != 0 {
		t.Fatalf("unload left armed injections: %v", keys)
	}
	// A declaration that commits after the unload never resumes the wait.
	runtime.pumpSlotInjections()
	if names := runtime.CommandNames(); len(names) != 0 {
		t.Fatalf("a retired injection ran after unload: %v", names)
	}
}

// TestSlotInjectCollapseDisposesAndRedeclarationReruns pins the lifetime rule: a
// collapse tears the effect down, and a later declaration of the same key runs
// the callback again on the same controller.
func TestSlotInjectCollapseDisposesAndRedeclarationReruns(t *testing.T) {
	runtime := newHandRuntime(t, injectFixtureDocument(injectSlot), injectFixtureLogic, Options{})
	view := ui.NewTester(runtime.View, 600, 200)
	if !view.HasText("injected-body") || !view.HasText("base-body") {
		t.Fatalf("the first declaration lifetime did not install both bodies: %q", view.Texts())
	}
	// Collapse the extension seat declaration: the companion declaration entry
	// owns it, and disposing that entry retires the declaration and every entry
	// seated under it (the fixture's base contribution included).
	runtime.ledger.mu.Lock()
	extraShells := runtime.ledger.extraShells
	runtime.ledger.extraShells = nil
	runtime.ledger.mu.Unlock()
	for _, collapse := range extraShells {
		collapse()
	}
	runtime.pumpSlotInjections()
	if view := ui.NewTester(runtime.View, 600, 200); view.HasText("injected-body") {
		t.Fatal("the collapse kept the injected contribution")
	}
	if keys := runtime.slotInjectionKeys(); len(keys) != 1 {
		t.Fatalf("a collapse must keep the wait armed, got %v", keys)
	}
	// Re-declare the seat: the same controller runs its callback again.
	spec := slotsapi.SlotSpec{Kind: slotsapi.KindList, Scope: slotsapi.ScopeRoot}
	if err := runtime.ledger.declareExtras(map[string]slotsapi.SlotSpec{injectSlot: spec}); err != nil {
		t.Fatalf("re-declare: %v", err)
	}
	runtime.pumpSlotInjections()
	if view := ui.NewTester(runtime.View, 600, 200); !view.HasText("injected-body") {
		t.Fatalf("the re-declaration did not rerun the inject callback: %q", view.Texts())
	}
}

// TestSlotInjectFailureStopsPermanently pins the failure arm: a callback that
// throws retires the controller, so a later declaration never retries it. The
// first failure happens while the seat is already declared (the official
// synchronous throw) and reaches the apply replay as a reported problem.
func TestSlotInjectFailureStopsPermanently(t *testing.T) {
	document := `{
		"version": 0,
		"plugin": {"name": "@mygo-fixture/inject-failure", "entry": "logic.js", "root": "r0"},
		"components": {"c0": {"render": "r0", "hooks": []}},
		"nodes": {"r0": {"kind": "text", "value": "root"}}
	}`
	logic := `(function () {
		globalThis.__np = {
			apply: function (ctx) {
				ctx.slots.inject('conversation.chat.turnTail', function () { throw new Error('boom'); });
				return [];
			}
		};
	})();`
	runtime := newHandRuntime(t, document, logic, Options{})
	if keys := runtime.slotInjectionKeys(); len(keys) != 0 {
		t.Fatalf("a failing injection stayed armed: %v", keys)
	}
	found := false
	for _, problem := range runtime.Problems() {
		if strings.Contains(problem.Message, "boom") || strings.Contains(problem.Message, "inject") {
			found = true
		}
	}
	if !found {
		t.Fatalf("the failing inject callback was not reported: %+v", runtime.Problems())
	}
}

// TestSlotInjectRejectsUnsupportedSeat pins the loud half: a name with no host
// seat, a missing callback and a callback result that is not a disposer are
// reported instead of silently dropped.
func TestSlotInjectRejectsUnsupportedSeat(t *testing.T) {
	document := `{
		"version": 0,
		"plugin": {"name": "@mygo-fixture/inject-reject", "entry": "logic.js", "root": "r0"},
		"components": {"c0": {"render": "r0", "hooks": []}},
		"nodes": {"r0": {"kind": "text", "value": "root"}}
	}`
	logic := `(function () {
		globalThis.__np = {
			apply: function (ctx) {
				var failures = [];
				try { ctx.slots.inject('nonsense', function () { return function () {}; }); } catch (e) { failures.push(String(e)); }
				try { ctx.slots.inject('conversation.chat.turnTail'); } catch (e) { failures.push(String(e)); }
				try { ctx.slots.inject('conversation.chat.turnTail', function () { return 42; }); } catch (e) { failures.push(String(e)); }
				globalThis.__np.failures = function () { return failures; };
				return [];
			}
		};
	})();`
	runtime := newHandRuntime(t, document, logic, Options{})
	values, err := runtime.logic.Call("failures", Call{})
	if err != nil {
		t.Fatalf("read failures: %v", err)
	}
	failures, ok := values.([]any)
	if !ok || len(failures) != 3 {
		t.Fatalf("rejections = %#v, want three loud failures", values)
	}
	for index, failure := range failures {
		text, _ := failure.(string)
		switch index {
		case 0:
			if !strings.Contains(text, "no native host") {
				t.Fatalf("unsupported seat message = %q", text)
			}
		case 1:
			if !strings.Contains(text, "callback") {
				t.Fatalf("missing callback message = %q", text)
			}
		case 2:
			if !strings.Contains(text, "disposer") {
				t.Fatalf("bad result message = %q", text)
			}
		}
	}
}
