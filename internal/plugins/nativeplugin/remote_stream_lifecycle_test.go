package nativeplugin

import (
	"context"
	_ "embed"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dsh-mygo/internal/host/dsh"
)

// This fixture mounts a genuine Cordis Service and compiled Typert descriptors.
// Describe, validation, invocation, cancellation and uplink use the installed Gateway.
//
//go:embed testdata/remote_stream_fixture.mjs
var remoteStreamHostFixture string

type installedRemoteFixture struct {
	ctx    context.Context
	client *dsh.Client
	host   HostServices
}

func newInstalledRemoteFixture(t *testing.T) installedRemoteFixture {
	t.Helper()
	root := os.Getenv("DSH_MYGO_RUNTIME_ROOT")
	if root == "" {
		t.Skip("set DSH_MYGO_RUNTIME_ROOT for installed SDK")
	}
	// Some lifecycle checks boot a replacement carrier under the same fixture.
	// Give both real SDK startups a budget while each New keeps its own deadline.
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	t.Cleanup(cancel)
	bridge := t.TempDir()
	sources, err := filepath.Glob("../../host/dsh/*.mjs")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range sources {
		name := filepath.Base(path)
		if (name == "bridge.mjs" || name == "administration.mjs") && os.Getenv("DSH_MYGO_REMOTE_STREAM_HOST_DIR") != "" {
			path = filepath.Join(os.Getenv("DSH_MYGO_REMOTE_STREAM_HOST_DIR"), name)
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if name == "bridge.mjs" {
			marker := "emit({ kind: \"ready\","
			if !strings.Contains(string(raw), marker) {
				t.Fatal("native ready marker missing")
			}
			raw = []byte(strings.Replace(string(raw), marker, remoteStreamHostFixture+"\n"+marker, 1))
		}
		if err := os.WriteFile(filepath.Join(bridge, name), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	client, err := dsh.New(ctx, dsh.Config{RuntimeRoot: root, NodePath: os.Getenv("DSH_MYGO_TEST_NODE"), StateDir: t.TempDir(), WorkingDirectory: t.TempDir(), BridgePath: filepath.Join(bridge, "bridge.mjs")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	call := func(callCtx context.Context, method string, payload any) (any, error) {
		parts := strings.SplitN(method, ".", 2)
		raw, err := client.Call(callCtx, parts[0], parts[1], payload)
		if err != nil {
			return nil, err
		}
		var value any
		err = json.Unmarshal(raw, &value)
		return value, err
	}
	return installedRemoteFixture{ctx, client, HostServices{HostCall: func(method string, payload any) (any, error) { return call(ctx, method, payload) }, HostCallContext: call, OpenRemoteStream: func(ctx context.Context, envelope map[string]any) (RemoteStream, error) {
		return client.Stream(ctx, envelope)
	}}}
}
func (fixture installedRemoteFixture) stats(t *testing.T, key string) map[string]any {
	t.Helper()
	raw, err := fixture.client.Call(fixture.ctx, "remote", "invoke", map[string]any{"namespace": "streamFixture", "method": "stats", "args": []any{key}})
	if err != nil {
		t.Fatal(err)
	}
	var value map[string]any
	if err = json.Unmarshal(raw, &value); err != nil {
		t.Fatal(err)
	}
	return value
}
func (fixture installedRemoteFixture) waitStat(t *testing.T, key, field string, wanted float64) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if fixture.stats(t, key)[field] == wanted {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("%s %s wanted %v: %#v", key, field, wanted, fixture.stats(t, key))
}
func (fixture installedRemoteFixture) runtime(t *testing.T) *Runtime {
	t.Helper()
	runtime := newHandRuntime(t, commandCopyDocument, "globalThis.__np={apply:function(ctx){globalThis.ctx=ctx}}", Options{Host: fixture.host})
	t.Cleanup(func() { _ = runtime.Close() })
	if p := runtime.Problems(); len(p) > 0 {
		t.Fatal(p)
	}
	return runtime
}
func remoteTake(t *testing.T, host *gojaHost, expression string) {
	t.Helper()
	commandMenuJS(t, host, "globalThis.readDone=false;globalThis.readError=undefined;globalThis.readValue=undefined;("+expression+").then(function(value){readValue=value;readDone=true},function(error){readError=error;readDone=true})")
	remotePumpUntil(t, host, "readDone")
}

func TestInstalledSDKRemoteStreamLifecycle(t *testing.T) {
	fixture := newInstalledRemoteFixture(t)
	t.Run("bounded pull and exhaustion", func(t *testing.T) {
		runtime := fixture.runtime(t)
		host := runtime.logic.(*gojaHost)
		commandMenuJS(t, host, "globalThis.stream=ctx.remote.streamFixture.sequence({key:'bounded',count:3,extra:'strip me'});globalThis.iterator=stream[Symbol.asyncIterator]()")
		// Pump until the eager prime has reached the real producer, then use a Host
		// request as an ordering barrier. No subsequent next() is permitted yet.
		deadline := time.Now().Add(5 * time.Second)
		for fixture.stats(t, "bounded")["pulls"] != float64(1) && time.Now().Before(deadline) {
			host.PumpHostCalls()
			time.Sleep(time.Millisecond)
		}
		fixture.waitStat(t, "bounded", "pulls", 1)
		for i := 0; i < 3; i++ {
			remoteTake(t, host, "iterator.next()")
			if !commandMenuJS(t, host, "!readError&&!readValue.done&&readValue.value.sequence==="+string(mustRemoteJSON(t, i))+"&&readValue.value.hasExtra===false&&!('ok' in readValue.value)").ToBoolean() {
				t.Fatalf("stream item %d: %s", i, commandMenuJS(t, host, "JSON.stringify({readValue,error:String(readError)})").String())
			}
			if got := fixture.stats(t, "bounded")["pulls"]; got != float64(i+1) {
				t.Fatalf("producer read ahead: %v after item %d", got, i)
			}
		}
		remoteTake(t, host, "iterator.next()")
		if !commandMenuJS(t, host, "!readError&&readValue.done").ToBoolean() {
			t.Fatal("normal exhaustion failed")
		}
		fixture.waitStat(t, "bounded", "returned", 1)
	})
	t.Run("return cancels pending read quietly", func(t *testing.T) {
		runtime := fixture.runtime(t)
		host := runtime.logic.(*gojaHost)
		commandMenuJS(t, host, "globalThis.stream=ctx.remote.streamFixture.sequence({key:'return',block:true});globalThis.iterator=stream[Symbol.asyncIterator]();globalThis.pendingDone=false;iterator.next().then(function(value){globalThis.pending=value;pendingDone=true},function(error){globalThis.pendingError=error;pendingDone=true})")
		deadline := time.Now().Add(5 * time.Second)
		for fixture.stats(t, "return")["pulls"] != float64(1) && time.Now().Before(deadline) {
			host.PumpHostCalls()
			time.Sleep(time.Millisecond)
		}
		fixture.waitStat(t, "return", "pulls", 1)
		remoteTake(t, host, "iterator.return()")
		remotePumpUntil(t, host, "pendingDone")
		if !commandMenuJS(t, host, "readValue.done&&pending.done&&!globalThis.pendingError").ToBoolean() {
			t.Fatal("return did not settle pending read quietly")
		}
		fixture.waitStat(t, "return", "aborted", 1)
		fixture.waitStat(t, "return", "returned", 1)
	})
	t.Run("supplied signal reaches stream and unary", func(t *testing.T) {
		runtime := fixture.runtime(t)
		host := runtime.logic.(*gojaHost)
		commandMenuJS(t, host, "globalThis.abort=new AbortController();globalThis.stream=ctx.remote.streamFixture.sequence({key:'signal',block:true},abort.signal);globalThis.iterator=stream[Symbol.asyncIterator]();globalThis.pendingDone=false;iterator.next().then(function(value){globalThis.pending=value;pendingDone=true},function(error){globalThis.pendingError=error;pendingDone=true})")
		deadline := time.Now().Add(5 * time.Second)
		for fixture.stats(t, "signal")["pulls"] != float64(1) && time.Now().Before(deadline) {
			host.PumpHostCalls()
			time.Sleep(time.Millisecond)
		}
		fixture.waitStat(t, "signal", "pulls", 1)
		commandMenuJS(t, host, "abort.abort(new Error('supplied'))")
		remotePumpUntil(t, host, "pendingDone")
		if !commandMenuJS(t, host, "pendingError===abort.signal.reason&&pendingError.message==='supplied'").ToBoolean() {
			t.Fatal("signal reason identity was not preserved for the iterator rejection")
		}
		fixture.waitStat(t, "signal", "aborted", 1)
		commandMenuJS(t, host, "globalThis.unaryAbort=new AbortController();globalThis.unaryDone=false;ctx.remote.streamFixture.wait({key:'unary'},unaryAbort.signal).then(function(value){globalThis.unary=value;unaryDone=true})")
		host.PumpHostCalls()
		fixture.waitStat(t, "unary", "opened", 1)
		commandMenuJS(t, host, "unaryAbort.abort()")
		remotePumpUntil(t, host, "unaryDone")
		if !commandMenuJS(t, host, "unary.ok===false&&unary.error.code==='gateway/cancelled'").ToBoolean() {
			t.Fatalf("unary cancellation: %s", commandMenuJS(t, host, "JSON.stringify(unary)").String())
		}
		fixture.waitStat(t, "unary", "aborted", 1)
		remoteTake(t, host, "ctx.remote.streamFixture.business({key:'business'})")
		if !commandMenuJS(t, host, "!readError&&readValue.ok===true&&readValue.value.ok===false&&readValue.value.error.code==='business/declined'").ToBoolean() {
			t.Fatal("unary business envelope was flattened")
		}
	})
	t.Run("structured abort reason crosses request cancel", func(t *testing.T) {
		runtime := fixture.runtime(t)
		host := runtime.logic.(*gojaHost)
		commandMenuJS(t, host, "globalThis.abort=new AbortController();globalThis.suppliedReason={kind:'custom',nested:{sequence:17}};globalThis.stream=ctx.remote.streamFixture.sequence({key:'structured',block:true},abort.signal);globalThis.iterator=stream[Symbol.asyncIterator]();globalThis.pendingDone=false;iterator.next().then(function(value){globalThis.pending=value;pendingDone=true},function(error){globalThis.pendingError=error;pendingDone=true})")
		deadline := time.Now().Add(5 * time.Second)
		for fixture.stats(t, "structured")["pulls"] != float64(1) && time.Now().Before(deadline) {
			host.PumpHostCalls()
			time.Sleep(time.Millisecond)
		}
		fixture.waitStat(t, "structured", "pulls", 1)
		commandMenuJS(t, host, "abort.abort(suppliedReason)")
		remotePumpUntil(t, host, "pendingDone")
		fixture.waitStat(t, "structured", "aborted", 1)
		stats := fixture.stats(t, "structured")
		reason, ok := stats["abortReason"].(map[string]any)
		nested, nestedOK := reason["nested"].(map[string]any)
		if !ok || !nestedOK || reason["kind"] != "custom" || nested["sequence"] != float64(17) {
			t.Fatalf("installed Host provider observed abort reason %#v (name=%v)", stats["abortReason"], stats["abortReasonName"])
		}
		if !commandMenuJS(t, host, "pendingError===suppliedReason").ToBoolean() {
			t.Fatal("iterator rejection did not retain the owner-local reason identity")
		}
	})
	t.Run("unary custom cause follows installed SDK phases", func(t *testing.T) {
		for _, preaborted := range []bool{false, true} {
			runtime := fixture.runtime(t)
			host := runtime.logic.(*gojaHost)
			key := "unary-custom"
			if preaborted {
				key = "unary-preaborted"
			}
			commandMenuJS(t, host, "globalThis.abort=new AbortController();globalThis.suppliedReason={kind:'custom',nested:{sequence:17}};")
			if preaborted {
				commandMenuJS(t, host, "abort.abort(suppliedReason)")
			}
			commandMenuJS(t, host, "globalThis.unaryDone=false;ctx.remote.streamFixture.wait({key:"+string(mustRemoteJSON(t, key))+"},abort.signal).then(function(value){globalThis.unary=value;unaryDone=true},function(error){globalThis.unaryRejected=error;unaryDone=true})")
			if !preaborted {
				host.PumpHostCalls()
				fixture.waitStat(t, key, "opened", 1)
				commandMenuJS(t, host, "abort.abort(suppliedReason)")
			}
			remotePumpUntil(t, host, "unaryDone")
			if !commandMenuJS(t, host, "!globalThis.unaryRejected&&unary.ok===false&&unary.error.code==='gateway/cancelled'&&unary.error.cause===suppliedReason&&Object.getOwnPropertyDescriptor(unary.error,'cause').enumerable===false").ToBoolean() {
				t.Fatalf("unary abort phase preaborted=%v: %s", preaborted, commandMenuJS(t, host, "JSON.stringify(unary)").String())
			}
			if !preaborted {
				fixture.waitStat(t, key, "aborted", 1)
				reason, _ := fixture.stats(t, key)["abortReason"].(map[string]any)
				if reason["kind"] != "custom" {
					t.Fatalf("unary Host reason %#v", reason)
				}
			}
		}
	})
	t.Run("abort between reads carries null reason", func(t *testing.T) {
		runtime := fixture.runtime(t)
		host := runtime.logic.(*gojaHost)
		commandMenuJS(t, host, "globalThis.abort=new AbortController();globalThis.stream=ctx.remote.streamFixture.sequence({key:'between-reads',count:3},abort.signal);globalThis.iterator=stream[Symbol.asyncIterator]()")
		remoteTake(t, host, "iterator.next()")
		if !commandMenuJS(t, host, "!readError&&!readValue.done").ToBoolean() {
			t.Fatal("stream did not open")
		}
		commandMenuJS(t, host, "abort.abort(null)")
		// No read request is alive now; the existing streamClose must deliver it.
		fixture.waitStat(t, "between-reads", "aborted", 1)
		stats := fixture.stats(t, "between-reads")
		if reason, has := stats["abortReason"]; !has || reason != nil {
			t.Fatalf("null Host reason lost: %#v", stats)
		}
		remoteTake(t, host, "iterator.next()")
		if !commandMenuJS(t, host, "readError===null&&readValue===undefined").ToBoolean() {
			t.Fatal("null iterator rejection identity lost")
		}
	})
	t.Run("function reason stays owner local and cancellation still reaches Host", func(t *testing.T) {
		runtime := fixture.runtime(t)
		host := runtime.logic.(*gojaHost)
		commandMenuJS(t, host, "globalThis.abort=new AbortController();globalThis.suppliedReason=function sentinel(){};globalThis.stream=ctx.remote.streamFixture.sequence({key:'function-reason',block:true},abort.signal);globalThis.iterator=stream[Symbol.asyncIterator]();globalThis.pendingDone=false;iterator.next().then(function(value){globalThis.pending=value;pendingDone=true},function(error){globalThis.pendingError=error;pendingDone=true})")
		deadline := time.Now().Add(5 * time.Second)
		for fixture.stats(t, "function-reason")["pulls"] != float64(1) && time.Now().Before(deadline) {
			host.PumpHostCalls()
			time.Sleep(time.Millisecond)
		}
		fixture.waitStat(t, "function-reason", "pulls", 1)
		commandMenuJS(t, host, "abort.abort(suppliedReason)")
		remotePumpUntil(t, host, "pendingDone")
		if !commandMenuJS(t, host, "pendingError===suppliedReason").ToBoolean() {
			t.Fatal("function reason identity lost")
		}
		fixture.waitStat(t, "function-reason", "aborted", 1)
		if got := fixture.stats(t, "function-reason")["abortReasonName"]; got != "AbortError" {
			t.Fatalf("unrepresentable function reason reached Host: %v", got)
		}
	})
	t.Run("default abort retains AbortError", func(t *testing.T) {
		runtime := fixture.runtime(t)
		host := runtime.logic.(*gojaHost)
		commandMenuJS(t, host, "globalThis.abort=new AbortController();globalThis.stream=ctx.remote.streamFixture.sequence({key:'default',block:true},abort.signal);globalThis.iterator=stream[Symbol.asyncIterator]();globalThis.pendingDone=false;iterator.next().then(function(value){globalThis.pending=value;pendingDone=true},function(error){globalThis.pendingError=error;pendingDone=true})")
		deadline := time.Now().Add(5 * time.Second)
		for fixture.stats(t, "default")["pulls"] != float64(1) && time.Now().Before(deadline) {
			host.PumpHostCalls()
			time.Sleep(time.Millisecond)
		}
		fixture.waitStat(t, "default", "pulls", 1)
		commandMenuJS(t, host, "abort.abort()")
		remotePumpUntil(t, host, "pendingDone")
		fixture.waitStat(t, "default", "aborted", 1)
		if !commandMenuJS(t, host, "pendingError===abort.signal.reason&&pendingError.name==='AbortError'").ToBoolean() {
			t.Fatalf("default abort rejection was not the original AbortError: %s", commandMenuJS(t, host, "String(pendingError)").String())
		}
		if got := fixture.stats(t, "default")["abortReasonName"]; got != "AbortError" {
			t.Fatalf("installed Host provider default abort reason name = %v", got)
		}
	})
	t.Run("uplink before first read and end", func(t *testing.T) {
		runtime := fixture.runtime(t)
		host := runtime.logic.(*gojaHost)
		commandMenuJS(t, host, "globalThis.stream=ctx.remote.streamFixture.duplex({key:'duplex'});stream.send('first');stream.end();globalThis.iterator=stream[Symbol.asyncIterator]()")
		remoteTake(t, host, "iterator.next()")
		if !commandMenuJS(t, host, "!readError&&!readValue.done&&readValue.value.echo==='first'").ToBoolean() {
			t.Fatalf("typed uplink: %s", commandMenuJS(t, host, "JSON.stringify({readValue,error:String(readError)})").String())
		}
		remoteTake(t, host, "iterator.next()")
		if !commandMenuJS(t, host, "!readError&&readValue.done").ToBoolean() {
			t.Fatal("uplink end did not terminate Host iteration")
		}
	})
	t.Run("lossless uplink and strict Host validation", func(t *testing.T) {
		runtime := fixture.runtime(t)
		host := runtime.logic.(*gojaHost)
		commandMenuJS(t, host, "globalThis.stream=ctx.remote.streamFixture.duplex({key:'invalid-uplink'});globalThis.refused=[NaN,Infinity,-0,{missing:undefined},new Date(),[,]].every(function(value){try{stream.send(value);return false}catch(error){return true}});globalThis.iterator=stream[Symbol.asyncIterator]();stream.send(42)")
		if !commandMenuJS(t, host, "refused").ToBoolean() {
			t.Fatal("uplink accepted lossy JSON")
		}
		remoteTake(t, host, "iterator.next()")
		if !commandMenuJS(t, host, "readError&&readError.code==='gateway/input-invalid'").ToBoolean() {
			t.Fatalf("strict Host uplink rejection: %s", commandMenuJS(t, host, "JSON.stringify({readValue,error:readError})").String())
		}
	})
	t.Run("caller close cancels Host without owner pump", func(t *testing.T) {
		runtime := fixture.runtime(t)
		host := runtime.logic.(*gojaHost)
		commandMenuJS(t, host, "globalThis.stream=ctx.remote.streamFixture.sequence({key:'caller-close',block:true})")
		deadline := time.Now().Add(5 * time.Second)
		for fixture.stats(t, "caller-close")["pulls"] != float64(1) && time.Now().Before(deadline) {
			host.PumpHostCalls()
			time.Sleep(time.Millisecond)
		}
		fixture.waitStat(t, "caller-close", "pulls", 1)
		if err := runtime.Close(); err != nil {
			t.Fatal(err)
		}
		fixture.waitStat(t, "caller-close", "aborted", 1)
		fixture.waitStat(t, "caller-close", "returned", 1)
	})
}
