package nativeplugin

import (
	"testing"

	"dsh-mygo/internal/plugins/shared/primitives"
	"github.com/egoist/mygo/ui"
)

// The compiled settings components commit fields and dispatch events from
// controls they draw inside their own element, so the runtime binding must
// satisfy the optional primitive interfaces. This assertion fails at compile
// time if either method changes shape.
var (
	_ primitives.EventDispatcher       = (*PrimitiveBinding)(nil)
	_ primitives.FieldCommitter        = (*PrimitiveBinding)(nil)
	_ primitives.ChangeValueDispatcher = (*PrimitiveBinding)(nil)
)

// primitiveProbeLogic logs what the runtime hands the plugin's handlers.
const primitiveProbeLogic = `(function(){
	globalThis.__np = {
		h2: function(ctx, ev){ if (typeof ev === 'string') { ev = arguments[2] || {}; } ctx.log('field:' + ev.field + '/' + ev.value); },
		h3: function(ctx){ ctx.log('clicked'); }
	};
})();`

func loadPrimitiveProbe(t *testing.T, events string) *Runtime {
	t.Helper()
	return loadPrimitiveProbeWithLogic(t, events, primitiveProbeLogic)
}

// registerProbePrimitive installs a primitive that commits one field and
// dispatches one event while it builds, as a settings field does when its save
// control is used.
func registerProbePrimitive(t *testing.T, commit bool) {
	t.Helper()
	cleanup := RegisterPrimitive("Probe", func(p *PrimitiveBinding) ui.Element {
		el := ui.Column(p.Context()).Key(p.Key()).FillWidth()
		if commit {
			p.CommitField("timeoutMs", "42")
			p.Dispatch(EventClick)
		}
		return el
	})
	t.Cleanup(cleanup)
}

func TestPrimitiveCommitFieldDispatchesChange(t *testing.T) {
	registerProbePrimitive(t, true)
	runtime := loadPrimitiveProbe(t, `,"events":{"onChange":"h2","onClick":"h3"}`)
	_ = ui.NewTester(runtime.View, 600, 400)
	logs := logLines(runtime)
	if !containsLine(logs, "field:timeoutMs/42") {
		t.Fatalf("CommitField did not reach the onChange handler, logs = %v", logs)
	}
	if !containsLine(logs, "clicked") {
		t.Fatalf("Dispatch did not reach the onClick handler, logs = %v", logs)
	}
	if problems := nonLogProblems(runtime); len(problems) != 0 {
		t.Fatalf("unexpected problems: %+v", problems)
	}
}

func TestPrimitiveCommitFieldWithoutHandlerIsQuiet(t *testing.T) {
	registerProbePrimitive(t, true)
	runtime := loadPrimitiveProbe(t, "")
	_ = ui.NewTester(runtime.View, 600, 400)
	if logs := logLines(runtime); len(logs) != 0 {
		t.Fatalf("a node without events dispatched anyway: %v", logs)
	}
	if problems := nonLogProblems(runtime); len(problems) != 0 {
		t.Fatalf("unexpected problems: %+v", problems)
	}
}

// TestHandlerReceivesEventNameAndValue pins the call form compiled handlers
// expect: (ctx, eventName, event). The compiler's first line handles the
// two-argument form, so this test uses the three-argument one only.
func TestHandlerReceivesEventNameAndValue(t *testing.T) {
	cleanup := RegisterPrimitive("Probe", func(p *PrimitiveBinding) ui.Element {
		p.CommitField("timeoutMs", "42")
		p.Dispatch(EventDiscard)
		return ui.Column(p.Context()).Key(p.Key()).FillWidth()
	})
	defer cleanup()
	runtime := loadPrimitiveProbeWithLogic(t,
		`,"events":{"onChange":"h2","onDiscard":"h4"}`,
		`(function(){
			globalThis.__np = {
				h2: function(ctx, name, ev){ ctx.log('event:' + name + '/' + ev.field + '/' + ev.value); },
				h4: function(ctx, name, ev){ ctx.log('discard:' + name); }
			};
		})();`)
	_ = ui.NewTester(runtime.View, 600, 400)
	logs := logLines(runtime)
	if !containsLine(logs, "event:onChange/timeoutMs/42") {
		t.Fatalf("handler did not receive (ctx, eventName, event), logs = %v", logs)
	}
	if !containsLine(logs, "discard:onDiscard") {
		t.Fatalf("onDiscard did not dispatch, logs = %v", logs)
	}
}

// loadPrimitiveProbeWithLogic loads the probe document with the given events and
// logic module.
func loadPrimitiveProbeWithLogic(t *testing.T, events, logic string) *Runtime {
	t.Helper()
	document := `{"version":0,"plugin":{"name":"probe","entry":"logic.js","root":"r0"},
		"nodes":{"r0":{"kind":"component","ref":"Probe"` + events + `}},
		"components":{"c0":{"render":"r0"}},
		"slots":[{"name":"settings.probe.section","component":"c0"}]}`
	ir, err := ParseIR([]byte(document))
	if err != nil {
		t.Fatalf("parse IR: %v", err)
	}
	runtime, err := New(ir, []byte(logic), Options{})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() { _ = runtime.Close() })
	return runtime
}
