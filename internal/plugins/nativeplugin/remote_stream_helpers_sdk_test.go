package nativeplugin

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"dsh-mygo/internal/host/dsh"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

type fullJobsObservedStream struct {
	RemoteStream
	closed *atomic.Int32
	once   sync.Once
}

func (s *fullJobsObservedStream) markClosed()  { s.once.Do(func() { s.closed.Add(1) }) }
func (s *fullJobsObservedStream) Close() error { s.markClosed(); return s.RemoteStream.Close() }
func (s *fullJobsObservedStream) Next(ctx context.Context) (any, bool, error) {
	value, done, err := s.RemoteStream.Next(ctx)
	if done || err != nil {
		s.markClosed()
	}
	return value, done, err
}
func (s *fullJobsObservedStream) CarrierDone() <-chan struct{} {
	return s.RemoteStream.(interface{ CarrierDone() <-chan struct{} }).CarrierDone()
}

func TestInstalledFullClientJobsNativeStreamHelper(t *testing.T) {
	fixture := newInstalledRemoteFixture(t)
	root := os.Getenv("DSH_MYGO_RUNTIME_ROOT")
	session, err := fixture.client.Create(fixture.ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	var opened, closed atomic.Int32
	var active atomic.Pointer[dsh.Client]
	active.Store(fixture.client)
	call := func(ctx context.Context, method string, payload any) (any, error) {
		parts := strings.SplitN(method, ".", 2)
		raw, err := active.Load().Call(ctx, parts[0], parts[1], payload)
		if err != nil {
			return nil, err
		}
		var value any
		err = json.Unmarshal(raw, &value)
		return value, err
	}
	fixture.host.HostCall = func(method string, payload any) (any, error) { return call(fixture.ctx, method, payload) }
	fixture.host.HostCallContext = call
	fixture.host.OpenRemoteStream = func(ctx context.Context, envelope map[string]any) (RemoteStream, error) {
		opened.Add(1)
		source, err := active.Load().Stream(ctx, envelope)
		if err != nil {
			return nil, err
		}
		return &fullJobsObservedStream{RemoteStream: source, closed: &closed}, nil
	}
	source := fullInstalledJobsSource(t, root)
	apply := `globalThis.__np={apply:function(ctx){
 globalThis.ctx=ctx;globalThis.helpers=[];globalThis.rosters=[];globalThis.helperErrors=[];
 globalThis.sdkScope=new installedCordis.Context();
 const remote=ctx.remote;
 sdkScope.provide('remote',{$stream:function(options){const helper=remote.$stream(options);helpers.push(helper);const take=helper[Symbol.asyncIterator];helper[Symbol.asyncIterator]=function(){const iterator=take.call(this),next=iterator.next;iterator.next=function(){return next.call(this).catch(function(error){helperErrors.push({message:String(error),stack:error.stack,cause:String(error.cause),causeStack:error.cause?.stack});throw error})};return iterator};return helper},job:remote.job});
 sdkScope.provide('remote.job',remote.job);
 sdkJobs.apply(sdkScope);
 const model=sdkScope.jobs.model,replace=model.rowsReplaced;
 model.rowsReplaced=function(sessionId,rows){rosters.push({sessionId,rows});return replace.call(this,sessionId,rows)};
 ctx.effect(()=>()=>sdkScope.fiber.dispose(),'full-installed-jobs');
 globalThis.watchFailure=undefined;
 try{globalThis.releaseRows=sdkScope.jobs.watchRows(SESSION);globalThis.releaseRows2=sdkScope.jobs.watchRows(SESSION)}catch(error){watchFailure=error}
}};`
	apply = strings.ReplaceAll(apply, "SESSION", string(mustRemoteJSON(t, session.ID)))
	runtime := newHandRuntime(t, commandCopyDocument, source+apply, Options{Host: fixture.host})
	defer runtime.Close()
	if p := runtime.Problems(); len(p) > 0 {
		t.Fatal(p)
	}
	host := runtime.logic.(*gojaHost)
	if !commandMenuJS(t, host, "watchFailure===undefined").ToBoolean() {
		t.Fatalf("FULL installed ClientJobs.watchRows/startRows failed on native root helper: %s", commandMenuJS(t, host, "String(watchFailure)").String())
	}
	remotePumpUntil(t, host, "rosters.length===1")
	if !commandMenuJS(t, host, "Array.isArray(rosters[0].rows)&&rosters[0].sessionId==="+string(mustRemoteJSON(t, session.ID))+"&&helpers.length===1&&sdkScope.jobs.rowsEntries.get("+string(mustRemoteJSON(t, session.ID))+").refs===2").ToBoolean() {
		t.Fatal("actual SDK roster/reference counting failed")
	}
	if opened.Load() != 1 {
		t.Fatalf("overlapping real SDK watchers opened %d streams", opened.Load())
	}
	commandMenuJS(t, host, "helpers[0].restart()")
	remotePumpUntil(t, host, "rosters.length===2")
	if opened.Load() != 2 {
		t.Fatalf("logical restart opened %d streams", opened.Load())
	}
	// Close an actual dsh.New bridge, then replace it with another actual bridge.
	// Desktop bridge recreation is explicit; restart() requests its replacement
	// generation through the same original ClientJobs consumer.
	commandMenuJS(t, host, "globalThis.carrierFailures=[];helpers[0].options.carrierFailed=function(error){carrierFailures.push(error.name)}")
	if err := fixture.client.Close(); err != nil {
		t.Fatal(err)
	}
	remotePumpUntil(t, host, "carrierFailures.length===1")
	if !commandMenuJS(t, host, "carrierFailures[0]==='RemoteStreamCarrierError'&&!helpers[0].signal.aborted&&!sdkScope.jobs.rowsEntries.get("+string(mustRemoteJSON(t, session.ID))+").stopped").ToBoolean() {
		t.Fatalf("real bridge close was not classified as a carrier retry wait: %s", commandMenuJS(t, host, "JSON.stringify({carrierFailures,helperErrors,aborted:helpers[0].signal.aborted,stopped:[...sdkScope.jobs.rowsEntries.values()][0].stopped})").String())
	}
	replacement, err := dsh.New(fixture.ctx, dsh.Config{RuntimeRoot: root, NodePath: os.Getenv("DSH_MYGO_TEST_NODE"), StateDir: t.TempDir(), WorkingDirectory: session.CWD})
	if err != nil {
		t.Fatal(err)
	}
	defer replacement.Close()
	active.Store(replacement)
	commandMenuJS(t, host, "helpers[0].restart()")
	remotePumpUntil(t, host, "rosters.length===3")
	if opened.Load() != 3 {
		t.Fatalf("physical replacement opened %d streams", opened.Load())
	}
	commandMenuJS(t, host, "releaseRows()")
	if !commandMenuJS(t, host, "!helpers[0].signal.aborted").ToBoolean() {
		t.Fatal("first watcher release disposed shared helper")
	}
	commandMenuJS(t, host, "releaseRows2()")
	remoteTake(t, host, "helpers[0].dispose()")
	if !commandMenuJS(t, host, "helpers[0].signal.aborted&&sdkScope.jobs.rowsEntries.size===0").ToBoolean() {
		t.Fatal("last release failed to stop actual SDK roster helper")
	}
	commandMenuJS(t, host, "globalThis.releaseBad=sdkScope.jobs.observe("+string(mustRemoteJSON(t, session.ID))+",'nonexistent-native-job')")
	remotePumpUntil(t, host, "sdkScope.jobs.observations.get('nonexistent-native-job').stopped")
	if !commandMenuJS(t, host, "helpers[1].signal.aborted").ToBoolean() {
		t.Fatal("real Host unknown-job failure leaked SDK helper")
	}
	commandMenuJS(t, host, "releaseBad()")
	remoteTake(t, host, "helpers[1].dispose()")
	if closed.Load() < 2 {
		t.Fatalf("native stream cleanup missing: %d", closed.Load())
	}
	commandMenuJS(t, host, "globalThis.releaseUnload=sdkScope.jobs.watchRows("+string(mustRemoteJSON(t, session.ID))+")")
	remotePumpUntil(t, host, "rosters.length===4")
	if err := runtime.Close(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for host.PendingHostCalls() != 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if host.PendingHostCalls() != 0 {
		t.Fatal("native workers remained after caller unload")
	}
	host.PumpHostCalls()
	host.completionMu.Lock()
	queued := len(host.hostCalls)
	host.completionMu.Unlock()
	if queued != 0 {
		t.Fatalf("%d callbacks retained on closed VM", queued)
	}
	if closed.Load() != opened.Load() {
		t.Fatalf("native cleanup %d for %d opened handles", closed.Load(), opened.Load())
	}
	t.Log("FULL original installed ClientJobs.apply/watchRows/startRows + model/Cordis/Store; shared roster; logical restart; actual bridge close + dsh.New replacement + explicit restart; real Host unknown-job failure; last release; caller unload with zero workers/queued callbacks")
}

func fullInstalledJobsSource(t *testing.T, root string) string {
	t.Helper()
	installedFile := func(name string) string {
		for _, directory := range []string{
			filepath.Join(root, "node_modules/@deepseek-ai/dsh/node_modules"),
			filepath.Join(root, "node_modules"),
		} {
			file := filepath.Join(directory, filepath.FromSlash(name))
			if _, err := os.Stat(file); err == nil {
				return file
			} else if !os.IsNotExist(err) {
				t.Fatal(err)
			}
		}
		t.Fatalf("installed SDK source not found: %s", name)
		return ""
	}
	read := func(name string) string {
		raw, err := os.ReadFile(installedFile(name))
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	cosmos := read("@deepseek-ai/cosmokit/lib/index.js")
	cosmos = cosmos[:strings.LastIndex(cosmos, "export {")] + "return {defineProperty,hyphenate,isNullable};"
	cordis := read("@deepseek-ai/cordis/lib/index.js")
	cordis = strings.Replace(cordis, `import { defineProperty, hyphenate, isNullable } from "@deepseek-ai/cosmokit";`, `const {defineProperty,hyphenate,isNullable}=installedCosmos;`, 1)
	cordis = strings.Replace(cordis, "export {", "return {", 1)
	cordis = strings.Replace(cordis, "const AsyncGeneratorFunction = async function* () {}.constructor;", `const AsyncGeneratorFunction = (()=>{try{return Function("return (async function* () {}).constructor")()}catch{return function UnsupportedAsyncGenerator(){}}})() ;`, 1)
	paths, err := filepath.Glob(filepath.Join(filepath.Dir(installedFile("@deepseek-ai/dsh-web-frontend/package.json")), "dist/assets/index-*.js"))
	if err != nil || len(paths) == 0 {
		t.Fatalf("installed frontend Store unavailable: %v", err)
	}
	raw, err := os.ReadFile(paths[0])
	if err != nil {
		t.Fatal(err)
	}
	store := installedStoreBody(t, string(raw))
	source := installedRemoteStreamConsumer(t, root) + "\nconst installedCosmos=(()=>{" + cosmos + "})();const installedCordis=(()=>{" + cordis + "})();const installedStore=(()=>{" + store + "})();" + `globalThis.window={__ModuleLoader__:{load:function(def){globalThis.sdkJobs=def.factory(function(name){if(name==='@deepseek-ai/cordis')return installedCordis;if(name==='@deepseek-ai/dsh-client-store')return installedStore;if(name==='@deepseek-ai/dsh-api-gateway/client')return {RemoteStream,RemoteStreamCarrierError};throw new Error('unexpected actual SDK import '+name)})}}};` + read("@deepseek-ai/dsh-api-job-controller/lib/client.js")
	input, output := filepath.Join(t.TempDir(), "full-jobs.js"), filepath.Join(t.TempDir(), "full-jobs.lowered.js")
	if err = os.WriteFile(input, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	compilerRoot, err := filepath.Abs("../../../tools/native-plugin-compiler")
	if err != nil {
		t.Fatal(err)
	}
	resolver := `const{createRequire}=require('node:module');const r=createRequire(process.argv[1]);const q=createRequire(r.resolve('esbuild/package.json'));console.log(q.resolve('@esbuild/win32-x64/esbuild.exe'));`
	exe, err := exec.Command(os.Getenv("DSH_MYGO_TEST_NODE"), "-e", resolver, filepath.Join(compilerRoot, "package.json")).CombinedOutput()
	if err != nil {
		t.Fatalf("installed compiler: %v %s", err, exe)
	}
	if log, err := exec.Command(strings.TrimSpace(string(exe)), input, "--target=es2017", "--outfile="+output).CombinedOutput(); err != nil {
		t.Fatalf("lower full installed jobs: %v %s", err, log)
	}
	lowered, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	return string(lowered)
}
