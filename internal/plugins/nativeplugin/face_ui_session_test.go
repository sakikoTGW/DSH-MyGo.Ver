package nativeplugin

import (
	"dsh-mygo/internal/plugins/shared/slotsapi"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dop251/goja"
)

func newUiSessionHarness(t *testing.T, service *UiSessionService, logic string, services map[string]any) (*Runtime, *gojaHost) {
	t.Helper()
	if services == nil {
		services = map[string]any{}
	}
	services["uiSession"] = service
	runtime, err := LoadDocument([]byte(sessionsFaceDocument), []byte(logic), Options{Host: HostServices{Sessions: &fakeSessionsCatalog{}}, Services: services})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = runtime.Close() })
	if problems := runtime.Problems(); len(problems) > 0 {
		t.Fatalf("apply: %+v", problems)
	}
	host, ok := runtime.logic.(*gojaHost)
	if !ok {
		t.Fatal("missing Goja")
	}
	return runtime, host
}
func uiSessionJS(t *testing.T, host *gojaHost, source string) goja.Value {
	t.Helper()
	host.mu.Lock()
	defer host.mu.Unlock()
	leaveVM := host.enterVMExecution()
	defer leaveVM()
	host.executing.Store(true)
	defer host.executing.Store(false)
	value, err := host.vm.RunString(source)
	if err != nil {
		t.Fatalf("JS: %v\n%s", err, source)
	}
	return value
}

const uiSessionHarnessLogic = "globalThis.__np={apply:function(ctx){globalThis.ctx=ctx;globalThis.uiSession=ctx.uiSession;globalThis.sessions=ctx.sessions;}};"

func TestUiSessionPendingPriorityExactIdentityAndDisposal(t *testing.T) {
	service := NewUiSessionService(UiSessionOptions{})
	runtime, host := newUiSessionHarness(t, service, uiSessionHarnessLogic, nil)
	uiSessionJS(t, host, `
 var delegated=[];var approval=uiSession.registerPendingInteraction(()=>0),question=uiSession.registerPendingInteraction(x=>x.kind==='plan-review'?2:1);
 var a={key:'a',kind:'approval',sessionId:'s1'},b={key:'b',kind:'approval',sessionId:'s1'},q={key:'q',kind:'question',sessionId:'s1'},p={key:'p',kind:'plan-review',sessionId:'s1'};
 var offA=approval(a,()=>delegated.push('a'));
 if(uiSession.pendingInteractions.getSnapshot().get('s1')!==a)throw Error('lost exact approval');
 var offB=approval(b,()=>delegated.push('b'));
 if(uiSession.pendingInteractions.getSnapshot().get('s1')!==b)throw Error('latest equal-precedence request must win');
 var offQ=question(q,()=>delegated.push('q')),offP=question(p,()=>delegated.push('p'));
 if(uiSession.pendingInteractions.getSnapshot().get('s1')!==p)throw Error('plan priority');offP();offP();
 if(uiSession.pendingInteractions.getSnapshot().get('s1')!==q)throw Error('question priority');offQ();offB();
 if(uiSession.pendingInteractions.getSnapshot().get('s1')!==a)throw Error('independent removal');
 var duplicate=false;try{approval(a,()=>{})}catch(error){duplicate=true}if(!duplicate)throw Error('duplicate accepted');
 offA();var a2={key:'a',kind:'approval',sessionId:'s1'};offA=approval(a2,()=>delegated.push('a'));if(uiSession.pendingInteractions.getSnapshot().get('s1')!==a2)throw Error('replacement reused a retired exact object');
 if(uiSession.pendingInteractions.getSnapshot()!==uiSession.pendingInteractions.getSnapshot())throw Error('unchanged pending Map is unstable');
 `)
	closedVM := host.vm
	if err := runtime.Close(); err != nil {
		t.Fatal(err)
	}
	host.mu.Lock()
	defer host.mu.Unlock()
	value, err := closedVM.RunString("JSON.stringify(delegated)")
	if err != nil {
		t.Fatal(err)
	}
	if value.String() != `["a"]` {
		t.Fatalf("teardown delegation = %s", value.String())
	}
}
func TestUiSessionProvideSharesGenerationAndReleasesGenerationSource(t *testing.T) {
	service := NewUiSessionService(UiSessionOptions{})
	_, host := newUiSessionHarness(t, service, uiSessionHarnessLogic, nil)
	uiSessionJS(t, host, `
 var resolveCount=0;var hook={getSnapshot:()=>({text:'shared conversation'}),subscribe:()=>()=>{}};
 var off=uiSession.provide({hooks:['conversation'],props:['inputActions'],resolve:binding=>{resolveCount++;return {hooks:{conversation:hook},props:{inputActions:{sessionId:binding.sessionId}}}}});
 var first=sessions.retain('s1',{source:'first'}),second=sessions.retain('s1',{source:'second'});
 var source=uiSession.bindingSource(first),other=uiSession.bindingSource(second),before=source.getSnapshot();
 if(before.key!=='s1'||before.ctx!==first.binding.ctx)throw Error('scope identity or lifetime missing');
 if(before.hooks.conversation!==hook||before.props.inputActions.sessionId!=='s1')throw Error('provider contribution missing');
 if(source.getSnapshot()!==before)throw Error('binding snapshot identity changed without a registration');
 if(other.getSnapshot().hooks.conversation!==hook||resolveCount!==1)throw Error('same generation resolved twice');
 var changes=0;source.subscribe(()=>changes++);first.release();
 `)
	host.PumpHostCalls()
	uiSessionJS(t, host, `
 if(source!==other||changes!==0||source.getSnapshot().hooks.conversation!==hook)throw Error('one reference retired the generation');
 second.release();
 if(changes!==1||source.getSnapshot().hooks.conversation!==undefined)throw Error('final reference did not withdraw the generation');off();
 `)
}

type uiSessionApprovalRemote struct{}

func (*uiSessionApprovalRemote) BindNativeService(binding *ServiceBinding) any {
	object := binding.vm.NewObject()
	_ = object.Set("$on", func(call goja.FunctionCall) goja.Value {
		if call.Argument(0).String() != "approval/request" {
			panic(binding.vm.NewTypeError("unexpected event"))
		}
		_ = binding.vm.Set("approvalListener", call.Argument(1))
		return binding.vm.ToValue(func() {})
	})
	return object
}

// The external transport and TSX-only rendering are replaced; the official
// approval apply, PendingApproval, locale, sessions and UiSession execute intact.
func officialUiApprovalProgram(t *testing.T) string {
	t.Helper()
	baseline, err := filepath.Abs(filepath.Join("..", "..", "..", ".research", "upstream", "dsh-full"))
	if err != nil {
		t.Fatal(err)
	}
	program := `const fs=require('fs'),path=require('path');const root=process.argv[1],ts=require(path.join(root,'node_modules/typescript/lib/typescript.js'));const files=['index.ts','contract/slots.ts','locales.ts'],result={};for(const file of files){result[file]=ts.transpileModule(fs.readFileSync(path.join(root,'packages/client/ui-approval/src/client',file),'utf8'),{compilerOptions:{target:ts.ScriptTarget.ES2018,module:ts.ModuleKind.CommonJS}}).outputText}process.stdout.write(JSON.stringify(result));`
	command := exec.Command("node", "-e", program, baseline)
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("transpile fixed official approval: %v\n%s", err, output)
	}
	var modules map[string]string
	if err := json.Unmarshal(output, &modules); err != nil {
		t.Fatal(err)
	}
	var build strings.Builder
	build.WriteString("var officialApprovalModules={};\n")
	for _, file := range []string{"contract/slots.ts", "locales.ts", "index.ts"} {
		key, _ := json.Marshal(file)
		build.WriteString("officialApprovalModules[")
		build.Write(key)
		build.WriteString("]=(function(exports,require){\n")
		build.WriteString(modules[file])
		build.WriteString("\nreturn exports;})({},function(name){if(name==='./contract/slots.ts')return officialApprovalModules['contract/slots.ts'];if(name==='./locales.ts')return officialApprovalModules['locales.ts'];if(name==='./ApprovalCard.tsx')return {ApprovalCard:'approval-card-fixture'};if(name==='./ApprovalPanel.tsx')return {ApprovalPanel:'approval-panel-fixture'};throw Error('unexpected module '+name)});\n")
	}
	build.WriteString("globalThis.__np={apply:function(ctx){globalThis.ctx=ctx;globalThis.uiSession=ctx.uiSession;globalThis.sessions=ctx.sessions;globalThis.approvalRenderers=[];ctx.slots={registerFactory:function(){return function(){}},inject:function(name,install){return install()},register:function(options,component){approvalRenderers.push(options);return function(){}}};officialApprovalModules['index.ts'].apply(ctx)}};")
	return build.String()
}
func TestUiSessionOfficialApprovalAnswersAbortsAndDelegates(t *testing.T) {
	service := NewUiSessionService(UiSessionOptions{})
	runtime, host := newUiSessionHarness(t, service, officialUiApprovalProgram(t), map[string]any{"remote": &uiSessionApprovalRemote{}})
	uiSessionJS(t, host, `
 var ref=sessions.retain('s1',{source:'mainView'}),outcome,delegations=0;
 approvalListener.call(ref.binding.ctx,{toolName:'shell',callId:'tool-1'},()=>{delegations++;return Promise.resolve('fallthrough')}).then(value=>outcome=value);
 var pending=uiSession.pendingInteractions.getSnapshot().get('s1');
 if(!(pending instanceof officialApprovalModules['contract/slots.ts'].PendingApproval)||pending.toolName!=='shell')throw Error('official approval did not reach Session source');
 if(approvalRenderers[0].select({pendingInteraction:pending})!==pending)throw Error('official composer election lost exact PendingApproval');
 pending.answer('allowed-once');
 `)
	pumpSessionsUntil(t, host, "outcome==='allowed-once'")
	uiSessionJS(t, host, `
 if(uiSession.pendingInteractions.getSnapshot().has('s1')||delegations!==0)throw Error('answered approval leaked');
 var controller=new AbortController(),abortReason=Error('closed transport'),aborted;
 approvalListener.call(ref.binding.ctx,{toolName:'edit',signal:controller.signal},()=>Promise.resolve('unexpected')).catch(error=>aborted=error);
 controller.abort(abortReason);
 `)
	pumpSessionsUntil(t, host, "aborted===abortReason")
	uiSessionJS(t, host, `
 if(uiSession.pendingInteractions.getSnapshot().has('s1'))throw Error('aborted approval leaked');
 approvalListener.call(ref.binding.ctx,{toolName:'shell'},()=>{delegations++;return Promise.resolve('fallthrough')}).then(value=>outcome=value);
 if(!uiSession.pendingInteractions.getSnapshot().has('s1'))throw Error('pending lost before unload');
 `)
	closedVM := host.vm
	if err := runtime.Close(); err != nil {
		t.Fatal(err)
	}
	host.mu.Lock()
	defer host.mu.Unlock()
	value, err := closedVM.RunString("outcome==='fallthrough'&&delegations===1")
	if err != nil {
		t.Fatal(err)
	}
	if !value.ToBoolean() {
		t.Fatal("official unanswered request did not delegate on unload")
	}
}
func TestUiSessionContributionsReachAnotherVMNativeSeatAndDispose(t *testing.T) {
	service := NewUiSessionService(UiSessionOptions{})
	_, producer := newUiSessionHarness(t, service, uiSessionHarnessLogic, nil)
	consumerRuntime, consumer := newUiSessionHarness(t, service, uiSessionHarnessLogic, nil)
	uiSessionJS(t, producer, `
 var sourceState={text:'first'},sourceListeners=new Set(),scopeDisposed=0;
 uiSession.provide({hooks:['conversation'],props:['inputActions'],resolve:binding=>{
 binding.ctx.effect(()=>()=>scopeDisposed++);
 return {hooks:{conversation:{getSnapshot:()=>sourceState,subscribe:listener=>{sourceListeners.add(listener);return()=>sourceListeners.delete(listener)}}},props:{inputActions:{setText:async text=>{sourceState={text};for(const listener of sourceListeners)listener();return 'set:'+text}}}};
 }});
 `)
	uiSessionJS(t, consumer, `var ref=sessions.retain('s1',{source:'consumer'}),binding=uiSession.bindingSource(ref);if(binding.getSnapshot().hooks.conversation.getSnapshot().text!=='first')throw Error('cross-VM initial source');`)
	props := consumerRuntime.sessionSeatProps(SlotContribution{Scope: slotsapi.ScopeSession}, map[string]any{"sessionId": "s1"})
	consumer.mu.Lock()
	_ = consumer.vm.Set("seat", props)
	consumer.mu.Unlock()
	uiSessionJS(t, consumer, `
 if(seat.useConversation(value=>value.text)!=='first')throw Error('native seat hook missing');
 var actionResult;binding.getSnapshot().props.inputActions.setText('second').then(value=>actionResult=value);
 `)
	pumpSessionsUntil(t, consumer, "actionResult==='set:second'")
	uiSessionJS(t, consumer, `if(seat.useConversation(value=>value.text)!=='second')throw Error('native seat stale after other-VM action');ref.release();`)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		producer.PumpHostCalls()
		consumer.PumpHostCalls()
		if uiSessionJS(t, producer, "scopeDisposed===1").ToBoolean() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("last consumer did not dispose the materialized provider binding")
}
