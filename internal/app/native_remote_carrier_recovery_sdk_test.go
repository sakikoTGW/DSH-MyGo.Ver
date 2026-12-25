package app

import (
	"context"
	"dsh-mygo/internal/plugins/nativeplugin"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	goruntime "runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestNativeRemoteCarrierOwnedProjectRecoversFullClientJobs(t *testing.T) {
	root := os.Getenv("DSH_MYGO_RUNTIME_ROOT")
	if root == "" {
		t.Fatal("installed runtime is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	a := &desktop{ctx: ctx, window: &mygo.Window{}, stateDir: t.TempDir(), runtimeDir: root, node: os.Getenv("DSH_MYGO_TEST_NODE")}
	path := t.TempDir()
	hostRecovery.Lock()
	previousRecovery := hostRecovery.active
	hostRecovery.active = true
	hostRecovery.Unlock()
	t.Cleanup(func() { hostRecovery.Lock(); hostRecovery.active = previousRecovery; hostRecovery.Unlock() })
	uiCalls := make(chan func())
	a.runtimeUI = nativeCarrierTestDispatcher(ctx, uiCalls)
	wake := make(chan struct{}, 1)
	var runtime *nativeplugin.Runtime
	pump := func() {
		for {
			select {
			case fn := <-uiCalls:
				fn()
			default:
				if runtime != nil {
					runtime.PumpHostCalls()
				}
				return
			}
		}
	}
	await := func(label string, condition func() bool) {
		t.Helper()
		guard := time.NewTimer(60 * time.Second)
		defer guard.Stop()
		for {
			pump()
			if condition() {
				return
			}
			select {
			case fn := <-uiCalls:
				fn()
			case <-wake:
			case <-time.After(time.Millisecond):
			case <-guard.C:
				t.Fatalf("%s: selected client=%p runtimes=%d", label, a.client, len(a.runtimes))
			}
		}
	}
	t.Cleanup(func() {
		cancel()
		if runtime != nil {
			_ = runtime.Close()
		}
		a.hostStarts.Wait()
		if a.client != nil {
			_ = a.client.Close()
		}
		if a.admin.client != nil && a.admin.client != a.client {
			_ = a.admin.client.Close()
		}
	})
	a.project.Path = path
	firstWait := a.prepareNativeWorkspaceHost(path)
	secondWait := a.prepareNativeWorkspaceHost(path)
	await("initial actual app-owned dsh.New", func() bool { return a.client != nil })
	original, err := secondWait(ctx)
	if err != nil {
		t.Fatal(err)
	}
	same, err := firstWait(ctx)
	if err != nil || same != original || len(a.runtimes) != 1 {
		t.Fatal("shared owner startup future", err)
	}
	if a.client != original || a.admin.client != original || a.nativePluginAdminClient("remote") != original {
		t.Fatal("project, administration and plugin remote do not share the initial Host")
	}
	originalEpoch, originalDone := a.admin.epoch, original.CarrierDone()
	var published <-chan struct{}
	unsubscribe := a.subscribeNativeRemoteGeneration(func(done <-chan struct{}) { published = done })
	t.Cleanup(unsubscribe)
	if published != originalDone {
		t.Fatal("initial remote generation did not identify the shared Host")
	}
	session, err := original.Create(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	var opened atomic.Int32
	services := a.nativePluginHostServices()
	services.WakeFrame = func() {
		select {
		case wake <- struct{}{}:
		default:
		}
	}
	services.OpenRemoteStream = func(callCtx context.Context, envelope map[string]any) (nativeplugin.RemoteStream, error) {
		opened.Add(1)
		return a.nativePluginOpenRemoteStream(callCtx, envelope)
	}
	source := fullInstalledJobsSource(t, root)
	apply := `
 globalThis.__np={apply:function(ctx){
 globalThis.helpers=[];globalThis.rosters=[];globalThis.carrierFailures=[];globalThis.sdkScope=new installedCordis.Context();
 const remote=ctx.remote;
 sdkScope.provide('remote',{$stream:function(options){const prior=options.carrierFailed;options.carrierFailed=function(error){carrierFailures.push(error.name);if(prior)prior(error)};const helper=remote.$stream(options);helpers.push(helper);return helper},job:remote.job});
 sdkScope.provide('remote.job',remote.job);sdkJobs.apply(sdkScope);
 const model=sdkScope.jobs.model,replace=model.rowsReplaced;model.rowsReplaced=function(sessionId,rows){rosters.push({sessionId,rows});return replace.call(this,sessionId,rows)};
 ctx.effect(()=>()=>sdkScope.fiber.dispose(),'full-installed-jobs');
 globalThis.releaseOne=sdkScope.jobs.watchRows('native-carrier-fixture-session');globalThis.releaseTwo=sdkScope.jobs.watchRows('native-carrier-fixture-session');
 },releaseOne:function(){releaseOne()},releaseTwo:function(){releaseTwo()},watchAgain:function(){globalThis.releaseUnload=sdkScope.jobs.watchRows('native-carrier-fixture-session')},status:function(){return JSON.stringify({rosters:rosters.length,helpers:helpers.length,failures:carrierFailures.length,stopped:helpers[0].signal.aborted,refs:[...sdkScope.jobs.rowsEntries.values()].map(x=>x.refs)})}};
 `
	document := `{"version":0,"plugin":{"name":"carrier-owner-proof","entry":"logic.js","root":"root"},"components":{"root":{"render":"root","hooks":[]}},"nodes":{"root":{"kind":"element","tag":"div","children":["one","two","again","status"]},"one":{"kind":"element","tag":"button","events":{"onClick":"releaseOne"},"children":["oneLabel"]},"oneLabel":{"kind":"text","value":"Release one"},"two":{"kind":"element","tag":"button","events":{"onClick":"releaseTwo"},"children":["twoLabel"]},"twoLabel":{"kind":"text","value":"Release two"},"again":{"kind":"element","tag":"button","events":{"onClick":"watchAgain"},"children":["againLabel"]},"againLabel":{"kind":"text","value":"Watch again"},"status":{"kind":"text","expr":"status"}}}`
	apply = strings.ReplaceAll(apply, "native-carrier-fixture-session", session.ID)
	ir, err := nativeplugin.ParseIR([]byte(document))
	if err != nil {
		t.Fatal(err)
	}
	type loadedRuntime struct {
		value *nativeplugin.Runtime
		err   error
	}
	loaded := make(chan loadedRuntime, 1)
	go func() {
		value, err := nativeplugin.New(ir, []byte(source+apply), nativeplugin.Options{Host: services})
		loaded <- loadedRuntime{value, err}
	}()
	await("loader-worker synchronous descriptor and initial owner subscription", func() bool {
		select {
		case result := <-loaded:
			if result.err != nil {
				t.Fatal(result.err)
			}
			runtime = result.value
			return true
		default:
			return false
		}
	})
	runtime.SetSession("contribution-session")
	disposeSlots := runtime.RegisterSlots()
	t.Cleanup(disposeSlots)
	view := ui.NewTester(runtime.View, 700, 400)
	status := func() string { view.Frame(); return strings.Join(view.Texts(), "\n") }
	await("FULL original ClientJobs first shared roster", func() bool { return strings.Contains(status(), `"rosters":1`) })
	if opened.Load() != 1 || !strings.Contains(status(), `"refs":[2]`) {
		t.Fatalf("shared watchers %d %s", opened.Load(), status())
	}
	if err := original.Close(); err != nil {
		t.Fatal(err)
	}
	await("automatic app-owned replacement without explicit helper.restart", func() bool {
		return a.client != nil && a.client != original && strings.Contains(status(), `"rosters":2`)
	})
	if a.admin.client != a.client || a.admin.epoch <= originalEpoch || a.nativePluginAdminClient("remote") != a.client {
		t.Fatal("administration or plugin remote did not follow the replacement project Host")
	}
	select {
	case <-originalDone:
	default:
		t.Fatal("the old shared Host never signalled its exit")
	}
	replacementDone := a.client.CarrierDone()
	if replacementDone == nil || replacementDone == originalDone {
		t.Fatal("the replacement Host did not supply a fresh carrier")
	}
	await("remote generation published the replacement Host", func() bool { return published == replacementDone })
	select {
	case <-replacementDone:
		t.Fatal("the replacement shared Host has already stopped")
	default:
	}
	if len(a.runtimes) != 1 || a.runtimes[path] == nil || a.runtimes[path].client != a.client || opened.Load() != 2 || !strings.Contains(status(), `"helpers":1`) || !strings.Contains(status(), `"failures":1`) {
		t.Fatalf("replacement owner/consumer duplication: runtimes=%d opens=%d %s", len(a.runtimes), opened.Load(), status())
	}
	if err := view.Click("Release one"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(status(), `"stopped":true`) {
		t.Fatal("first release stopped shared consumer")
	}
	if err := view.Click("Release two"); err != nil {
		t.Fatal(err)
	}
	await("last release cancels full SDK helper", func() bool { return strings.Contains(status(), `"stopped":true`) && runtime.PendingHostCalls() == 0 })
	if err := view.Click("Watch again"); err != nil {
		t.Fatal(err)
	}
	await("active SDK watcher before unload", func() bool { return strings.Contains(status(), `"rosters":3`) && runtime.PendingHostCalls() > 0 })
	if err := runtime.Close(); err != nil {
		t.Fatal(err)
	}
	cancel()
	await("teardown unblocks workers", func() bool { return runtime.PendingHostCalls() == 0 })
	t.Log("Shared project and administration Host recovered once. The original ClientJobs watchers received a fresh roster on the new carrier and released all workers.")
}

// The injected actor mirrors RunOnMain's current-owner inline behavior without
// allowing a loader worker to inline merely because the UI is currently active.
func nativeCarrierTestGoroutineID() uint64 {
	var buffer [64]byte
	n := goruntime.Stack(buffer[:], false)
	id, _ := strconv.ParseUint(strings.Fields(string(buffer[:n]))[1], 10, 64)
	return id
}
func nativeCarrierTestDispatcher(ctx context.Context, calls chan func()) func(func()) {
	owner := nativeCarrierTestGoroutineID()
	return func(fn func()) {
		if nativeCarrierTestGoroutineID() == owner {
			if ctx.Err() == nil {
				fn()
			}
			return
		}
		done := make(chan struct{})
		select {
		case calls <- func() { defer close(done); fn() }:
			select {
			case <-done:
			case <-ctx.Done():
			}
		case <-ctx.Done():
		}
	}
}

func fullInstalledJobsSource(t *testing.T, root string) string {
	t.Helper()
	read := func(path string) string {
		raw, err := os.ReadFile(filepath.Join(root, "node_modules", filepath.FromSlash(path)))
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
	paths, err := filepath.Glob(filepath.Join(root, "node_modules/@deepseek-ai/dsh-web-frontend/dist/assets/index-*.js"))
	if err != nil || len(paths) == 0 {
		t.Fatalf("installed frontend Store unavailable: %v", err)
	}
	raw, err := os.ReadFile(paths[0])
	if err != nil {
		t.Fatal(err)
	}
	bundle := string(raw)
	startMatch := regexp.MustCompile(`[,;]([A-Za-z_$][A-Za-z0-9_$]*)={},([A-Za-z_$][A-Za-z0-9_$]*)=[A-Za-z_$][A-Za-z0-9_$]*=>{let [A-Za-z_$][A-Za-z0-9_$]*;const [A-Za-z_$][A-Za-z0-9_$]*=new Set`).FindStringSubmatchIndex(bundle)
	if startMatch == nil {
		t.Fatal("real Store start not found")
	}
	start := startMatch[0] + 1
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
	store := "const " + bundle[start:start+exported[1]] + ";return " + bundle[start+exported[2]:start+exported[3]] + ";"
	source := installedRemoteStreamConsumer(t, root) + "\nconst installedCosmos=(()=>{" + cosmos + "})();const installedCordis=(()=>{" + cordis + "})();const installedStore=(()=>{" + store + "})();" + `globalThis.window={__ModuleLoader__:{load:function(def){globalThis.sdkJobs=def.factory(function(name){if(name==='@deepseek-ai/cordis')return installedCordis;if(name==='@deepseek-ai/dsh-client-store')return installedStore;if(name==='@deepseek-ai/dsh-api-gateway/client')return {RemoteStream,RemoteStreamCarrierError};throw new Error('unexpected actual SDK import '+name)})}}};` + read("@deepseek-ai/dsh-api-job-controller/lib/client.js")
	input, output := filepath.Join(t.TempDir(), "full-jobs.js"), filepath.Join(t.TempDir(), "full-jobs.lowered.js")
	if err = os.WriteFile(input, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	compilerInput := os.Getenv("DSH_MYGO_COMPILER_ROOT")
	if compilerInput == "" {
		compilerInput = filepath.Join("tools", "native-plugin-compiler")
	}
	compilerRoot, err := filepath.Abs(compilerInput)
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
func installedRemoteStreamConsumer(t *testing.T, root string) string {
	t.Helper()
	read := func(name string) string {
		raw, err := os.ReadFile(filepath.Join(root, "node_modules/@deepseek-ai", name))
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	span := func(source, start, end string) string {
		a := strings.Index(source, start)
		if a < 0 {
			t.Fatal(start)
		}
		b := strings.Index(source[a:], end)
		if b < 0 {
			t.Fatal(end)
		}
		return source[a : a+b]
	}
	gateway := read("dsh-api-gateway/lib/client.node.js")
	remoteError := strings.ReplaceAll(read("dsh-typert-protocol/lib/types/remote-error.js"), "export ", "")
	// 0.3's RemoteError inherits the installed HarnessError. The fixture runs
	// as a script, so inline that module's definitions just like RemoteError.
	const harnessImport = `import { HarnessError } from '@deepseek-ai/dsh-error';`
	if strings.Contains(remoteError, harnessImport) {
		base, _, ok := strings.Cut(read("dsh-error/lib/index.js"), "export {")
		if !ok {
			t.Fatal("installed HarnessError export not found")
		}
		remoteError = strings.Replace(remoteError, harnessImport, base, 1)
	}
	source := remoteError + "\n" + span(gateway, "var RemoteStreamCarrierError =", "//#endregion") + "\n" + span(gateway, "//#region lib/types/client/remote-stream.js", "//#endregion")
	jobs := read("dsh-api-job-controller/lib/client.js")
	// Newer SDK builds minify this arrow function onto one line. Extract the
	// original expression in either layout, retaining its real call arguments.
	openMatch := regexp.MustCompile(`open:\s*((?:\(signal\)|signal)\s*=>\s*this\.remote\.job\.list\(\s*\{\s*sessionId\s*\}\s*,\s*signal\s*\))`).FindStringSubmatch(jobs)
	if len(openMatch) != 2 {
		t.Fatal("installed job.list stream opener not found")
	}
	opener := openMatch[1]
	source += "\nfunction openInstalledJobList(remote, sessionId, signal) { return (function() {return (" + opener + ")}).call({remote})(signal); }\n"
	// Lower async-iterator syntax with the already installed native compiler.
	// The SDK statements and control flow are unchanged.
	sourcePath, outputPath := filepath.Join(t.TempDir(), "consumer.js"), filepath.Join(t.TempDir(), "consumer.lowered.js")
	if err := os.WriteFile(sourcePath, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	compilerInput := os.Getenv("DSH_MYGO_COMPILER_ROOT")
	if compilerInput == "" {
		compilerInput = filepath.Join("tools", "native-plugin-compiler")
	}
	compilerRoot, err := filepath.Abs(compilerInput)
	if err != nil {
		t.Fatal(err)
	}
	resolver := `const{createRequire}=require('node:module');const r=createRequire(process.argv[1]);const q=createRequire(r.resolve('esbuild/package.json'));console.log(q.resolve('@esbuild/win32-x64/esbuild.exe'));`
	resolved, err := exec.Command(os.Getenv("DSH_MYGO_TEST_NODE"), "-e", resolver, filepath.Join(compilerRoot, "package.json")).CombinedOutput()
	if err != nil {
		t.Fatalf("resolve installed compiler: %v %s", err, resolved)
	}
	command := exec.Command(strings.TrimSpace(string(resolved)), sourcePath, "--target=es2017", "--outfile="+outputPath)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("lower installed consumer: %v %s", err, output)
	}
	output, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatal(err)
	}
	return string(output)
}
