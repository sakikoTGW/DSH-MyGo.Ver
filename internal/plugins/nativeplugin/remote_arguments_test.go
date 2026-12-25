package nativeplugin

import (
	"reflect"
	"testing"

	"github.com/dop251/goja"
)

func TestNativeRemoteOptionalArgumentsAndBinaryResults(t *testing.T) {
	calls := make(chan map[string]any, 8)
	runtime := newHandRuntime(t, commandCopyDocument, "globalThis.__np={apply:function(ctx){globalThis.ctx=ctx}}", Options{Host: HostServices{HostCall: func(method string, payload any) (any, error) {
		switch method {
		case "remote.describe":
			return map[string]any{"context": nil, "mode": nil, "argumentCount": 2, "minimumArgumentCount": 1, "cancellation": true}, nil
		case "remote.invoke":
			calls <- payload.(map[string]any)
			return map[string]any{"data": []byte{0, 127, 255}, "pages": []any{map[string]any{"image": []byte{}}}, "ordinary": "AH//"}, nil
		default:
			t.Errorf("unexpected Host method %s", method)
			return nil, nil
		}
	}}})
	t.Cleanup(func() { _ = runtime.Close() })
	host := runtime.logic.(*gojaHost)
	for _, tc := range []struct {
		name, arguments string
		want            []any
	}{
		{"omitted", `'item'`, []any{"item"}},
		{"undefined", `'item',undefined`, []any{"item"}},
		{"null", `'item',null`, []any{"item", nil}},
		{"cancellation-slot", `'item',undefined,new AbortController().signal`, []any{"item"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			commandMenuJS(t, host, "globalThis.done=false;ctx.remote.fixture.read("+tc.arguments+").then(function(result){globalThis.result=result;done=true})")
			remotePumpUntil(t, host, "done")
			if !commandMenuJS(t, host, "result.ok&&result.value.data instanceof Uint8Array&&Array.from(result.value.data).join(',')==='0,127,255'&&result.value.pages[0].image instanceof Uint8Array&&result.value.pages[0].image.length===0&&result.value.ordinary==='AH//'").ToBoolean() {
				t.Fatalf("Remote binary result changed: %s", commandMenuJS(t, host, "JSON.stringify(result)").String())
			}
			select {
			case call := <-calls:
				if !reflect.DeepEqual(call["args"], tc.want) {
					t.Fatalf("args %#v, want %#v", call["args"], tc.want)
				}
			default:
				t.Fatal("successful Remote invocation did not reach Host")
			}
		})
	}
	for _, arguments := range []string{"", "'item',{},'extra','another'"} {
		commandMenuJS(t, host, "globalThis.done=false;ctx.remote.fixture.read("+arguments+").then(function(result){globalThis.result=result;done=true})")
		remotePumpUntil(t, host, "done")
		if !commandMenuJS(t, host, "!result.ok&&result.error.code==='gateway/arguments-invalid'").ToBoolean() {
			t.Fatalf("invalid argument count reached Host: %s", commandMenuJS(t, host, "JSON.stringify(result)").String())
		}
	}
	if len(calls) != 0 {
		t.Fatal("invalid counts unexpectedly invoked Host")
	}
}

func TestNativeRemoteArgumentMetadataCompatibility(t *testing.T) {
	for _, tc := range []struct {
		name     string
		minimum  any
		wantCode string
	}{
		{"old-descriptor", nil, "gateway/arguments-invalid"},
		{"invalid-bounds", 3, "gateway/result-invalid"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runtime := newHandRuntime(t, commandCopyDocument, "globalThis.__np={apply:function(ctx){globalThis.ctx=ctx}}", Options{Host: HostServices{HostCall: func(method string, _ any) (any, error) {
				if method != "remote.describe" {
					t.Errorf("invalid call reached %s", method)
				}
				value := map[string]any{"context": nil, "mode": nil, "argumentCount": 2, "cancellation": false}
				if tc.minimum != nil {
					value["minimumArgumentCount"] = tc.minimum
				}
				return value, nil
			}}})
			t.Cleanup(func() { _ = runtime.Close() })
			host := runtime.logic.(*gojaHost)
			commandMenuJS(t, host, "globalThis.done=false;ctx.remote.fixture.read('item').then(function(result){globalThis.result=result;done=true})")
			remotePumpUntil(t, host, "done")
			if got := commandMenuJS(t, host, "result.error.code").String(); got != tc.wantCode {
				t.Fatalf("code %s, want %s", got, tc.wantCode)
			}
		})
	}
}

func TestNativeWireValueByteIdentityAndOrdinaryObjects(t *testing.T) {
	vm := goja.New()
	original := []byte{1, 2, 255}
	value, err := nativeWireValue(vm, map[string]any{
		"bytes":    original,
		"nested":   []any{[]byte{}, map[string]any{"bytes": []byte{0}}},
		"nilBytes": []byte(nil),
		"ordinary": map[string]any{"encoded": "AQL/", "number": 7},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := vm.Set("value", value); err != nil {
		t.Fatal(err)
	}
	original[0] = 99
	result, err := vm.RunString(`value.bytes instanceof Uint8Array && value.bytes[0]===1 && value.bytes[2]===255 && value.nested[0] instanceof Uint8Array && value.nested[0].length===0 && value.nested[1].bytes instanceof Uint8Array && value.nilBytes===null && Object.getPrototypeOf(value.ordinary)===Object.prototype && Object.freeze(value.ordinary).encoded==='AQL/' && Object.isFrozen(value.ordinary) && value.ordinary.number===7`)
	if err != nil || !result.ToBoolean() {
		t.Fatalf("wire object identity = %v, error %v", result, err)
	}
}
