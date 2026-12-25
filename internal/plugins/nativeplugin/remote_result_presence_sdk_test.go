package nativeplugin

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/dop251/goja"
)

// Exercise the actual Gateway, production administration/emitter, Go Client and
// Goja facade. The producer is real JavaScript; no Host result is substituted.
func TestInstalledSDKRemoteUndefinedResults(t *testing.T) {
	fixture := newInstalledRemoteFixture(t)
	call := func(ctx context.Context, method string, payload any) (any, error) {
		service, name, _ := strings.Cut(method, ".")
		return fixture.client.CallValue(ctx, service, name, payload)
	}
	fixture.host.HostCall = func(method string, payload any) (any, error) { return call(fixture.ctx, method, payload) }
	fixture.host.HostCallContext = call
	runtime := fixture.runtime(t)
	host := runtime.logic.(*gojaHost)
	t.Run("unary presence", func(t *testing.T) {
		remoteTake(t, host, "ctx.remote.streamFixture.presence('undefined')")
		if !commandMenuJS(t, host, "!readError&&readValue.ok&&readValue.value===undefined").ToBoolean() {
			t.Fatalf("undefined result changed before official consumer: %s", commandMenuJS(t, host, "JSON.stringify({readValue,error:String(readError)})").String())
		}
		remoteTake(t, host, "ctx.remote.streamFixture.presence('null')")
		if !commandMenuJS(t, host, "!readError&&readValue.ok&&readValue.value===null").ToBoolean() {
			t.Fatal("explicit null did not remain null")
		}
	})
	t.Run("nested presence and ordinary marker objects", func(t *testing.T) {
		remoteTake(t, host, "ctx.remote.streamFixture.presence('nested')")
		if !commandMenuJS(t, host, `!readError&&readValue.ok&&Object.prototype.hasOwnProperty.call(readValue.value,'absent')&&readValue.value.absent===undefined&&readValue.value.present===null&&readValue.value.items[0]===undefined&&readValue.value.items[1]===null&&readValue.value.ordinary.type==='undefined'&&Array.isArray(readValue.value.ordinary.undefined)&&readValue.value.bytes instanceof Uint8Array&&Array.from(readValue.value.bytes).join(',')==='0,127,255'`).ToBoolean() {
			t.Fatalf("nested undefined/null/bytes or ordinary marker shape changed: %s", commandMenuJS(t, host, "JSON.stringify(readValue)").String())
		}
	})
	t.Run("official unknown command admission", func(t *testing.T) {
		envelope := map[string]any{"namespace": "commands", "method": "execute", "args": []any{"not a slash command", []any{}}, "context": map[string]any{"name": "agent", "identity": "native-remote-stream-scope"}}
		value, err := fixture.client.CallValue(fixture.ctx, "remote", "invoke", envelope)
		if err != nil {
			t.Fatal(err)
		}
		wire, err := nativeWireValue(host.vm, value)
		if err != nil {
			t.Fatal(err)
		}
		if !goja.IsUndefined(wire) {
			t.Fatalf("official commands.execute admission miss became %s; official Session.command would report matched=true", wire.String())
		}
		// Session.command in the actual rc5 consumer tests result.value !== undefined.
		if err := host.vm.Set("commandAdmission", wire); err != nil {
			t.Fatal(err)
		}
		if commandMenuJS(t, host, "commandAdmission!==undefined").ToBoolean() {
			t.Fatal("unmatched official command was reported as matched")
		}
		raw, err := fixture.client.Call(fixture.ctx, "remote", "invoke", envelope)
		if err != nil || string(raw) != "null" {
			t.Fatalf("legacy Call JSON compatibility: %s, %v", raw, err)
		}
	})
	t.Run("stream presence", func(t *testing.T) {
		commandMenuJS(t, host, "globalThis.presenceIterator=ctx.remote.streamFixture.presenceStream()[Symbol.asyncIterator]()")
		for _, check := range []string{"readValue.value===undefined", "readValue.value===null", "readValue.value.items[0]===undefined&&readValue.value.present===null&&readValue.value.bytes instanceof Uint8Array"} {
			remoteTake(t, host, "presenceIterator.next()")
			if !commandMenuJS(t, host, "!readError&&readValue.done===false&&("+check+")").ToBoolean() {
				t.Fatalf("undefined/null stream item changed: %s", commandMenuJS(t, host, "JSON.stringify({readValue,error:String(readError)})").String())
			}
		}
		remoteTake(t, host, "presenceIterator.next()")
		if !commandMenuJS(t, host, "!readError&&readValue.done===true").ToBoolean() {
			t.Fatal("presence stream did not finish")
		}
	})
	t.Run("legacy JSON projection", func(t *testing.T) {
		raw, err := fixture.client.Call(fixture.ctx, "remote", "invoke", map[string]any{"namespace": "streamFixture", "method": "presence", "args": []any{"nested"}})
		if err != nil {
			t.Fatal(err)
		}
		var value map[string]json.RawMessage
		if err = json.Unmarshal(raw, &value); err != nil {
			t.Fatal(err)
		}
		if _, exists := value["absent"]; exists {
			t.Fatalf("legacy Call exposed omitted undefined property: %s", raw)
		}
		if string(value["present"]) != "null" || string(value["items"]) != "[null,null]" {
			t.Fatalf("legacy JSON null projection changed: %s", raw)
		}
	})
}
