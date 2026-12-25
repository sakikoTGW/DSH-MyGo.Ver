package nativeplugin

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/dop251/goja"
	"github.com/egoist/mygo/ui"
)

const nativePrimitiveChangeLogic = `(function(){
	globalThis.__np = {
		h1: function(ctx, eventName, ev) { ctx.log(typeof ev.value + ':' + JSON.stringify(ev.value)); }
	};
})();`

func nativePrimitiveChangeRuntime(t *testing.T, ref, props string) *Runtime {
	t.Helper()
	refJSON, err := json.Marshal(ref)
	if err != nil {
		t.Fatal(err)
	}
	document := `{"version":0,"plugin":{"name":"native-change-probe","entry":"logic.js","root":"r0"},` +
		`"nodes":{"r0":{"kind":"component","ref":` + string(refJSON) +
		`,"props":` + props + `,"events":{"onChange":"h1"}}},"components":{},"slots":[]}`
	ir, err := ParseIR([]byte(document))
	if err != nil {
		t.Fatalf("parse IR: %v", err)
	}
	runtime, err := New(ir, []byte(nativePrimitiveChangeLogic), Options{})
	if err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	t.Cleanup(func() { _ = runtime.Close() })
	return runtime
}

func TestNativeEventsKeepEmptyStringForEventsWithoutValues(t *testing.T) {
	vm := goja.New()
	value := nativeControlEventValue(vm, Event{Type: EventClick}).ToObject(vm).Get("value").Export()
	if value != "" {
		t.Fatalf("event.value = %#v, want an empty string", value)
	}
}

func TestNativePrimitiveOnChangeCarriesTheNewValue(t *testing.T) {
	cases := []struct {
		name, ref, props, control, want string
	}{
		{"switch", "Switch", `{"label":"Enabled","checked":false}`, "Enabled", "boolean:true"},
		{"checkbox", "Checkbox", `{"label":"Enabled","checked":false}`, "Enabled", "boolean:true"},
		{"select", "Select", `{"label":"Size","value":"small","options":[{"value":"small","label":"Small"},{"value":"large","label":"Large"}]}`, "Large", `string:"large"`},
		{"tabs", "Tabs", `{"selected":0,"tabs":[{"label":"First"},{"label":"Second"}]}`, "Second", "number:1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			runtime := nativePrimitiveChangeRuntime(t, tc.ref, tc.props)
			view := ui.NewTester(runtime.View, 360, 180)
			if tc.ref == "Select" {
				if err := view.Click("Size"); err != nil {
					t.Fatalf("open select: %v", err)
				}
			}
			if err := view.Click(tc.control); err != nil {
				t.Fatalf("change control: %v", err)
			}
			if tc.ref == "Select" && os.Getenv("DSH_MYGO_NATIVE_CONTROL_SHOTS") == "1" {
				writeScreenshot(t, view, "native-control-change-select.png")
			}
			logs := logLines(runtime)
			if !containsLine(logs, tc.want) {
				t.Fatalf("handler did not receive %q; logs=%v problems=%+v", tc.want, logs, runtime.Problems())
			}
			if tc.ref == "Switch" || tc.ref == "Checkbox" {
				view.Key(0, ui.KeySpace)
				if logs := logLines(runtime); !containsLine(logs, "boolean:false") {
					t.Fatalf("keyboard toggle did not dispatch its new false value; logs=%v", logs)
				}
			}
			if problems := nonLogProblems(runtime); len(problems) != 0 {
				t.Fatalf("unexpected runtime problems: %+v", problems)
			}
		})
	}
}
