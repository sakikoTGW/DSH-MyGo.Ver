package nativeplugin

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dop251/goja"
)

// Load the installed Store engine together with its bundled Immer and Zustand.
// The async result is consumed by the same freeze/update path as official clients.
func serviceWireOfficialStore(t *testing.T) string {
	t.Helper()
	root := os.Getenv("DSH_MYGO_RUNTIME_ROOT")
	if root == "" {
		root = "E:/DSH-Tauri-data/dependencies/dsh-0.2.1-rc.5-41234040595"
	}
	paths, err := filepath.Glob(filepath.Join(root, "node_modules/@deepseek-ai/dsh-web-frontend/dist/assets/index-*.js"))
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) == 0 {
		t.Skip("installed official frontend Store fixture unavailable")
	}
	data, err := os.ReadFile(paths[0])
	if err != nil {
		t.Fatal(err)
	}
	return "const serviceOfficialStore=(()=>{" + installedStoreBody(t, string(data)) + "})();\n"
}

func installedStoreBody(t *testing.T, bundle string) string {
	t.Helper()
	match := regexp.MustCompile(`[,;]([A-Za-z_$][A-Za-z0-9_$]*)={},([A-Za-z_$][A-Za-z0-9_$]*)=[A-Za-z_$][A-Za-z0-9_$]*=>{let [A-Za-z_$][A-Za-z0-9_$]*;const [A-Za-z_$][A-Za-z0-9_$]*=new Set`).FindStringIndex(bundle)
	if match == nil {
		t.Fatal("official Store engine dependency span not found")
	}
	start := match[0] + 1
	// 0.2.3 and later put the client-module manifest before the actual Store
	// export and more declarations after it, in the same const statement.
	// Stop at the frozen namespace itself, keeping the installed implementation.
	const jsID = `[A-Za-z_$][A-Za-z0-9_$]*`
	namespace := regexp.MustCompile(`(?:const |,)(` + jsID + `)=Object\.freeze\(Object\.defineProperty\(\{__proto__:null,` +
		`(?:__\$dsh_client_module_manifest:` + jsID + `,)?createSnapshotStore:` + jsID + `,defineStore:` + jsID +
		`,notifySubscribers:` + jsID + `,shallowEqual:` + jsID + `\},Symbol\.toStringTag,\{value:"Module"\}\)\)`)
	exported := namespace.FindStringSubmatchIndex(bundle[start:])
	if len(exported) != 4 {
		t.Fatal("real Store namespace export not found")
	}
	return "const " + bundle[start:start+exported[1]] + ";return " + bundle[start+exported[2]:start+exported[3]] + ";"
}

type serviceWireFixture struct {
	work     func(context.Context) (any, error)
	complete func(any, error)
	bound    func(*ServiceBinding, *goja.Object)
}

func (s *serviceWireFixture) BindNativeService(binding *ServiceBinding) any {
	face := binding.VM().NewObject()
	_ = face.Set("load", func() *goja.Promise {
		return binding.Async(s.work, s.complete)
	})
	if s.bound != nil {
		s.bound(binding, face)
	}
	return face
}

func serviceWireRuntime(t *testing.T, service *serviceWireFixture, program string) (*Runtime, *gojaHost) {
	t.Helper()
	runtime := newHandRuntime(t, commandCopyDocument, program+`
 globalThis.__np={apply(ctx){globalThis.service=ctx.get('wireFixture')}};
`, Options{Services: map[string]any{"wireFixture": service}})
	return runtime, runtime.logic.(*gojaHost)
}

type serviceWireRecord struct {
	ID      string   `json:"id"`
	Labels  []string `json:"labels"`
	Omitted string   `json:"omitted,omitempty"`
	Private string   `json:"-"`
}

type serviceWireRecords []serviceWireRecord
type serviceWireGroups map[string]serviceWireRecords

func TestServiceBindingAsyncJSONFeedsOfficialStore(t *testing.T) {
	store := serviceWireOfficialStore(t)
	for _, test := range []struct {
		name   string
		value  any
		assert string
	}{
		{
			name: "typed map and slice with own proto key",
			value: map[string]any{
				"groups":    serviceWireGroups{"local": {{ID: "local-model", Labels: []string{"Local"}, Private: "hidden"}}},
				"__proto__": map[string]bool{"polluted": true},
			},
			assert: `const record=snapshot.groups.local[0];
if(Object.getPrototypeOf(snapshot)!==Object.prototype || Object.getPrototypeOf(snapshot.groups)!==Object.prototype || Object.getPrototypeOf(record)!==Object.prototype)throw Error('data has a Go host prototype');
if(!Object.prototype.hasOwnProperty.call(snapshot,'__proto__') || snapshot.__proto__.polluted!==true || snapshot.polluted!==undefined)throw Error('__proto__ changed the object prototype');
if(!Array.isArray(snapshot.groups.local) || !Array.isArray(record.labels) || record.id!=='local-model' || record.labels[0]!=='Local' || 'Private' in record || 'omitted' in record)throw Error('typed JSON values/tags changed');
if(!Object.isFrozen(snapshot) || !Object.isFrozen(snapshot.groups) || !Object.isFrozen(snapshot.groups.local) || !Object.isFrozen(record) || !Object.isFrozen(record.labels))throw Error('official Store did not deeply freeze result');
state.update(draft=>{draft.groups.local[0].labels.push('Updated')});
if(state.getSnapshot().groups.local[0].labels[1]!=='Updated' || snapshot.groups.local[0].labels.length!==1)throw Error('official Store draft update lost immutable snapshot');`,
		},
		{
			name:  "struct pointer JSON fields",
			value: &serviceWireRecord{ID: "record-1", Labels: []string{"Struct"}, Private: "hidden"},
			assert: `if(Object.getPrototypeOf(snapshot)!==Object.prototype || snapshot.id!=='record-1' || snapshot.labels[0]!=='Struct' || 'ID' in snapshot || 'Private' in snapshot || 'omitted' in snapshot)throw Error('struct JSON fields changed');
if(!Object.isFrozen(snapshot) || !Object.isFrozen(snapshot.labels))throw Error('official Store did not freeze struct result');
state.update(draft=>{draft.id='record-2'});
if(state.getSnapshot().id!=='record-2' || snapshot.id!=='record-1')throw Error('official Store struct update changed old snapshot');`,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			release := make(chan struct{})
			service := &serviceWireFixture{work: func(ctx context.Context) (any, error) {
				select {
				case <-release:
					return test.value, nil
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			}}
			_, host := serviceWireRuntime(t, service, store)
			commandMenuJS(t, host, `globalThis.wireProof='pending';service.load().then(value=>{
// 0.2.1 freezes in set, later versions do so on the first Immer update.
// Compare set with an ordinary JS value, then exercise both freeze paths.
const state=serviceOfficialStore.createSnapshotStore(null);
const control=serviceOfficialStore.createSnapshotStore(null);
control.set({nested:[]});
state.set(value);
const snapshot=state.getSnapshot();
if(Object.isFrozen(snapshot)!==Object.isFrozen(control.getSnapshot()) ||
   Object.isFrozen(snapshot.groups || snapshot.labels)!==Object.isFrozen(control.getSnapshot().nested))throw Error('set treated wire data differently from JS data');
state.update(()=>{});
if(state.getSnapshot()!==snapshot)throw Error('no-op update replaced the official Store snapshot');
`+test.assert+`
wireProof='ok';}).catch(error=>{wireProof=String(error)});`)
			if commandMenuJS(t, host, "wireProof").String() != "pending" {
				t.Fatal("async result settled before native work completed")
			}
			close(release)
			pumpSessionsUntil(t, host, "wireProof!=='pending'")
			if result := commandMenuJS(t, host, "wireProof").String(); result != "ok" {
				t.Fatalf("public Async result cannot feed official Store: %s", result)
			}
		})
	}
}

type serviceWireHandle struct{ count int }

type serviceWireEmbedded struct {
	Handle *serviceWireHandle `json:"handle"`
}

type serviceWireEmbeddedResult struct{ serviceWireEmbedded }

func (h *serviceWireHandle) Advance() int { h.count++; return h.count }

func TestServiceBindingAsyncPreservesCapabilitiesAndJSIdentity(t *testing.T) {
	for _, test := range []string{"js value", "nested js value", "Go handle", "function face", "nested handle", "embedded handle", "cyclic object"} {
		t.Run(test, func(t *testing.T) {
			service := &serviceWireFixture{bound: func(binding *ServiceBinding, face *goja.Object) {
				var value any
				switch test {
				case "js value":
					object := binding.VM().NewObject()
					_ = object.Set("advance", func() int { return 42 })
					value = object
				case "nested js value":
					object := binding.VM().NewObject()
					_ = object.Set("advance", func() int { return 42 })
					_ = object.Set("toJSON", func() any { panic("VM capability must not be JSON-serialized") })
					value = map[string]any{"nested": object}
				case "Go handle":
					value = &serviceWireHandle{}
				case "function face":
					count := 0
					value = map[string]any{"advance": func() int { count++; return count }}
				case "nested handle":
					value = map[string]any{"nested": &serviceWireHandle{}}
				case "embedded handle":
					value = serviceWireEmbeddedResult{serviceWireEmbedded{Handle: &serviceWireHandle{}}}
				case "cyclic object":
					object := map[string]any{}
					object["self"] = object
					value = object
				}
				_ = face.Set("original", value)
				serviceResult := value
				face.Set("load", func() *goja.Promise {
					return binding.Async(func(context.Context) (any, error) { return serviceResult, nil })
				})
			}}
			_, host := serviceWireRuntime(t, service, "")
			checks := map[string]string{
				"js value":        "value===service.original && value.advance()===42",
				"nested js value": "value.nested===service.original.nested && value.nested.advance()===42",
				"embedded handle": "value.handle.advance()===1 && service.original.handle.advance()===2",
				"Go handle":       "value===service.original && value.advance()===1 && service.original.advance()===2",
				"function face":   "value.advance()===1 && service.original.advance()===2",
				"nested handle":   "value.nested===service.original.nested && value.nested.advance()===1 && service.original.nested.advance()===2",
				"cyclic object":   "(value.self.marker=42,value.marker===42 && service.original.marker===42)",
			}
			commandMenuJS(t, host, "globalThis.wireProof='pending';service.load().then(value=>{if(!("+checks[test]+"))throw Error('capability or identity changed');wireProof='ok'}).catch(error=>{wireProof=String(error)})")
			pumpSessionsUntil(t, host, "wireProof!=='pending'")
			if got := commandMenuJS(t, host, "wireProof").String(); got != "ok" {
				t.Fatalf("Async changed %s: %s", test, got)
			}
		})
	}
}

func TestServiceBindingAsyncPreservesOriginalRejection(t *testing.T) {
	original := errors.New("service operation failed")
	var completed error
	service := &serviceWireFixture{
		work:     func(context.Context) (any, error) { return nil, original },
		complete: func(_ any, err error) { completed = err },
	}
	_, host := serviceWireRuntime(t, service, "")
	commandMenuJS(t, host, "globalThis.wireProof='pending';service.load().then(()=>{wireProof='unexpected success'},error=>{globalThis.wireError=error;wireProof=error instanceof Error && error.message==='service operation failed'?'ok':String(error)})")
	pumpSessionsUntil(t, host, "wireProof!=='pending'")
	if got := commandMenuJS(t, host, "wireProof").String(); got != "ok" || completed != original {
		t.Fatalf("Async changed rejection: JS=%s completion=%v", got, completed)
	}
	if value := commandMenuJS(t, host, "wireError").ToObject(host.vm).Get("value").Export(); value != original {
		t.Fatalf("Async replaced original Go error: %v", value)
	}
}

func TestServiceBindingAsyncCloseCancelsAndSuppressesQueuedSettlement(t *testing.T) {
	for _, queued := range []bool{false, true} {
		t.Run(map[bool]string{false: "pending work", true: "queued result"}[queued], func(t *testing.T) {
			started, canceled := make(chan struct{}), make(chan struct{})
			var completions atomic.Int32
			service := &serviceWireFixture{
				work: func(ctx context.Context) (any, error) {
					close(started)
					if queued {
						return map[string]string{"id": "late"}, nil
					}
					<-ctx.Done()
					close(canceled)
					return nil, ctx.Err()
				},
				complete: func(any, error) { completions.Add(1) },
			}
			runtime, host := serviceWireRuntime(t, service, "")
			commandMenuJS(t, host, "globalThis.wireProof='pending';service.load().then(()=>{wireProof='settled'},()=>{wireProof='rejected'})")
			select {
			case <-started:
			case <-time.After(3 * time.Second):
				t.Fatal("service work did not start")
			}
			if queued {
				waitSessionsQueued(t, host)
			}
			vm := host.vm
			if err := runtime.Close(); err != nil {
				t.Fatal(err)
			}
			if !queued {
				select {
				case <-canceled:
				case <-time.After(3 * time.Second):
					t.Fatal("Close did not cancel pending service work")
				}
			}
			host.PumpHostCalls()
			if completions.Load() != 0 || vm.Get("wireProof").String() != "pending" {
				t.Fatal("disposed Async delivered a late completion or JS settlement")
			}
		})
	}
}
