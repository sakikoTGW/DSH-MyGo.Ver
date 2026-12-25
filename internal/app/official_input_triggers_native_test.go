package app

import (
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dsh-mygo/internal/plugins/nativeplugin"
	"github.com/egoist/mygo/ui"
)

func inputTriggerRuntime64(t *testing.T, a *desktop, logic string) *nativeplugin.Runtime {
	t.Helper()
	document, err := nativeplugin.ParseIR([]byte(nativeFileContextDocument))
	if err != nil {
		t.Fatal(err)
	}
	runtime, err := nativeplugin.New(document, []byte(logic), nativeplugin.Options{
		Host: nativeplugin.HostServices{Services: map[string]any{"inputTriggers": a.nativeInputTriggersFace()}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = runtime.Close() })
	for _, problem := range runtime.Problems() {
		if problem.Code != "plugin_log" {
			t.Fatalf("native apply failed: %+v", runtime.Problems())
		}
	}
	return runtime
}

func inputTriggerJS64(t *testing.T, service *nativeInputTriggersService, expression string) {
	t.Helper()
	service.mu.Lock()
	var source *nativeInputTriggerSource
	for _, candidate := range service.sources {
		if candidate.active {
			source = candidate
			break
		}
	}
	service.mu.Unlock()
	if source == nil {
		t.Fatal("no registered source owns a VM")
	}
	var runErr error
	if err := source.binding.Call(func() { _, runErr = source.binding.VM().RunString(expression) }); err != nil {
		t.Fatal(err)
	}
	if runErr != nil {
		t.Fatal(runErr)
	}
}

func inputTriggerComposer64(t *testing.T) (*desktop, *ui.Tester) {
	t.Helper()
	mentionIndexOwnerPreserve(t)
	a := &desktop{sessionID: "input-trigger-64", focusInput: true}
	a.settings.locale = "en-US"
	a.project.Path = t.TempDir()
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Padding(24).Children(func() {
			ui.Text(c, "Native input source").FontSize(20)
			if a.notice != "" {
				ui.Text(c, a.notice)
			}
			ui.Spacer(c)
			a.composerCard(c)
		})
	}, 1000, 700)
	view.SetLocale("en-US")
	view.Frame()
	return a, view
}

func inputTriggerPNG64(t *testing.T, view *ui.Tester, stage string) {
	t.Helper()
	dir := os.Getenv("DSH_INPUT_TRIGGER64_EVIDENCE")
	if dir == "" {
		dir = t.ArtifactDir()
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, strings.ReplaceAll(t.Name(), "/", "-")+"-"+stage+".png")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(png.Encode(file, view.Image()), file.Close()); err != nil {
		t.Fatal(err)
	}
	t.Logf("headless native composer PNG: %s", path)
}

func TestInputTriggerRegisterCandidatesPickDisposeParity64(t *testing.T) {
	a, view := inputTriggerComposer64(t)
	runtime := inputTriggerRuntime64(t, a, `
globalThis.__np={apply:function(ctx){
  globalThis.source={trigger:'@',name:'Workspace tools',order:-10,
    warm:function(session){ctx.log('warm:'+session.sessionId)},
    candidates:async function(session,req){
      return [{name:'native64',label:'Insert greeting',description:'Registered native source',value:'hello '+session.sessionId}];
    },
    onPick:function(pick){
      ctx.log('pick:'+pick.session.sessionId+':'+pick.candidate.name+':'+pick.action+':'+pick.via);
      return {text:pick.candidate.value+' '};
    }};
  globalThis.removeSource=ctx.inputTriggers.registerSource(source);
  try { ctx.inputTriggers.registerSource(source); } catch(error) { ctx.log('duplicate:'+error.message); }
}}`)
	view.Type("@nat")
	view.Frame()
	if !view.HasText("Insert greeting") || !view.HasText("Workspace tools") {
		t.Fatalf("real native source was not displayed: %q", view.Texts())
	}
	inputTriggerPNG64(t, view, "registered-candidates")
	if err := view.Click("Insert greeting"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if want := "hello input-trigger-64 "; a.draft != want {
		t.Fatalf("source pick draft=%q want=%q", a.draft, want)
	}
	foundPick, foundDuplicate, foundWarm := false, false, false
	for _, problem := range runtime.Problems() {
		foundPick = foundPick || problem.Message == "pick:input-trigger-64:native64:pick:menu"
		foundWarm = foundWarm || problem.Message == "warm:input-trigger-64"
		foundDuplicate = foundDuplicate || strings.Contains(problem.Message, "already registered")
	}
	if !foundPick || !foundDuplicate || !foundWarm {
		t.Fatalf("actual callbacks missing: %+v", runtime.Problems())
	}
	inputTriggerPNG64(t, view, "picked-text")
	view.Key(ui.Cmd, ui.KeyA)
	view.Type("@nat")
	view.Frame()
	if !view.HasText("Insert greeting") {
		t.Fatal("source did not reopen for a new token")
	}
	if err := runtime.Close(); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if view.HasText("Insert greeting") || a.draft != "@nat" {
		t.Fatalf("VM disposal left source or changed editor: draft=%q text=%q", a.draft, view.Texts())
	}
	inputTriggerPNG64(t, view, "disposed")
}

func TestInputTriggerAsyncRefinementStaleFailureParity64(t *testing.T) {
	a, view := inputTriggerComposer64(t)
	inputTriggerRuntime64(t, a, `
globalThis.pending={};globalThis.signals={};globalThis.picked=[];
globalThis.__np={apply:function(ctx){
  ctx.inputTriggers.registerSource({trigger:'@',name:'Async provider',order:-20,
    candidates:function(session,req){signals[req.query]=req.signal;return new Promise(function(resolve,reject){pending[req.query]={resolve:resolve,reject:reject}})},
    onPick:function(pick){picked.push(pick.candidate.name);return {text:'selected:'+pick.candidate.value+' '}}
  });
  ctx.inputTriggers.registerSource({trigger:'@',name:'Faulty provider',
    candidates:async function(){throw Error('candidate service unavailable')},
    onPick:function(){throw Error('failed source must never be picked')}
  });
}}`)
	view.Type("@n")
	view.Frame()
	inputTriggerJS64(t, a.nativePlugins.InputTriggers, `pending.n.resolve([{name:'old',label:'Old result',value:'old'}])`)
	view.Frame()
	if !view.HasText("Old result") {
		t.Fatalf("async settlement absent: %q", view.Texts())
	}
	view.Type("e")
	view.Frame()
	if !view.HasText("Old result") {
		t.Fatalf("pending refinement must retain old rows: %q", view.Texts())
	}
	if err := view.Click("Old result"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if a.draft != "@ne" {
		t.Fatalf("stale pending row picked: %q", a.draft)
	}
	inputTriggerJS64(t, a.nativePlugins.InputTriggers, `if(!signals.n.aborted)throw Error('old candidate signal not aborted');if(picked.length)throw Error('stale candidate invoked onPick')`)
	inputTriggerPNG64(t, view, "pending-old-not-pickable")
	view.Type("w")
	view.Frame()
	inputTriggerJS64(t, a.nativePlugins.InputTriggers, `pending.ne.resolve([{name:'late',label:'Late stale result',value:'wrong'}]);pending.new.resolve([{name:'new',label:'Current result',value:'current'}])`)
	view.Frame()
	if view.HasText("Late stale result") || !view.HasText("Current result") {
		t.Fatalf("generation fence failed: %q", view.Texts())
	}
	if err := view.Click("Current result"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if a.draft != "selected:current " {
		t.Fatalf("async pick result=%q", a.draft)
	}
	inputTriggerPNG64(t, view, "current-result-picked")
}

func TestInputTriggerLiveRosterIdentityAndOrderParity64(t *testing.T) {
	a, view := inputTriggerComposer64(t)
	inputTriggerRuntime64(t, a, `
globalThis.__np={apply:function(ctx){
 globalThis.addSource=function(label,order){
  return ctx.inputTriggers.registerSource({trigger:'@',name:label,order:order,
   candidates:async function(){return [{name:label,label:label+' result',value:label}]},
   onPick:function(pick){return {text:pick.candidate.value+' '}}
  });
 };
 globalThis.removeAnchor=addSource('Anchor',10);
}}`)
	view.Type("@dyn")
	view.Frame()
	inputTriggerJS64(t, a.nativePlugins.InputTriggers, `globalThis.removeEarly=addSource('Early',-10)`)
	view.Frame()
	if !view.HasText("Early result") {
		t.Fatalf("late source did not join open menu: %q", view.Texts())
	}
	early, _ := view.Find("Early result")
	anchor, _ := view.Find("Anchor result")
	if early.Y >= anchor.Y {
		t.Fatalf("source priority did not order rows: early=%+v anchor=%+v", early, anchor)
	}
	inputTriggerPNG64(t, view, "late-registration-order")
	inputTriggerJS64(t, a.nativePlugins.InputTriggers, `removeEarly();globalThis.removeEarly=addSource('Early',-10)`)
	view.Frame()
	if !view.HasText("Early result") {
		t.Fatal("same-name replacement failed to fetch")
	}
	inputTriggerJS64(t, a.nativePlugins.InputTriggers, `removeEarly()`)
	view.Frame()
	if view.HasText("Early result") || !view.HasText("Anchor result") {
		t.Fatalf("source disposal removed another owner or retained rows: %q", view.Texts())
	}
	if err := view.Click("Anchor result"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if a.draft != "Anchor " {
		t.Fatalf("remaining source pick=%q", a.draft)
	}
}

func TestInputTriggerEditorOwnershipAndSourceIdentityParity64(t *testing.T) {
	a, view := inputTriggerComposer64(t)
	inputTriggerRuntime64(t, a, `
globalThis.__np={apply:function(ctx){
 globalThis.removeOwner=ctx.inputTriggers.registerSource({trigger:'@',name:'Owner',
 candidates:async function(){return [{name:'owner',label:'Owned row'}]},
 onPick:function(){ctx.log('owner picked');return {text:'wrong '}}
 });
}}`)
	view.Type("@o")
	view.Frame()
	// Retain the actual row produced through native apply and the real editor,
	// then move ownership before its queued pointer settlement can apply.
	var pick *nativeInputTriggerPick
	service := a.nativePlugins.InputTriggers
	service.mu.Lock()
	for controller := range service.controllers {
		rows := controller.items(nil, a.richComposerMenuOwner(a.composerDraftDocument()), a.draft, true)
		for _, row := range rows {
			if row.nativePick != nil {
				pick = row.nativePick
				break
			}
		}
	}
	service.mu.Unlock()
	if pick == nil {
		t.Fatal("actual candidate missing")
	}
	menu := &composerTriggerMenu{nativeController: pick.controller, owner: pick.owner, open: true, trigger: '@', start: 0, end: 2, query: "o"}
	a.sessionID = "different-session"
	if !a.pickNativeTrigger(triggerItem{nativePick: pick}, menu, false) || a.draft != "@o" {
		t.Fatal("old session row mutated current editor")
	}
	a.sessionID = "input-trigger-64"
	inputTriggerJS64(t, service, `removeOwner();ctx=undefined`)
	if a.pickNativeTrigger(triggerItem{nativePick: pick}, menu, false) != true || a.draft != "@o" {
		t.Fatal("disposed source row mutated editor")
	}
}

// ui-commands/src/client/service.ts:250 keeps a hinted (argument-taking)
// command out of the inline "/" menu while the leading menu lists it.
func TestInputTriggerInlineMenuHidesHintedCommandsParity64(t *testing.T) {
	logic := `
globalThis.__np={apply:function(ctx){
 ctx.inputTriggers.registerSource({trigger:'/',name:'Hint commands',order:-10,
 candidates:function(session,req){
   var rows=[{name:'args',label:'Command with arguments',hint:'<path>'},{name:'bare',label:'Bare command'}];
   return req.position==='leading'?rows:rows.filter(function(row){return !row.hint});
 },
 onPick:function(pick){return {text:pick.candidate.name+' '}}
 });
}}`
	for _, tc := range []struct {
		name         string
		draft        string
		hinted, bare bool
	}{
		{name: "leading", draft: "/", hinted: true, bare: true},
		{name: "inline", draft: "say /", hinted: false, bare: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, view := inputTriggerComposer64(t)
			inputTriggerRuntime64(t, a, logic)
			view.Type(tc.draft)
			view.Frame()
			if got := view.HasText("Command with arguments"); got != tc.hinted {
				t.Fatalf("hinted command visible=%t, want %t; texts=%q", got, tc.hinted, view.Texts())
			}
			if got := view.HasText("Bare command"); got != tc.bare {
				t.Fatalf("bare command visible=%t, want %t; texts=%q", got, tc.bare, view.Texts())
			}
			inputTriggerPNG64(t, view, tc.name)
		})
	}
}

// Verify the VM binding carries native values without replacing callbacks with
// Go maps; the original candidate object is observed by the source onPick.
func TestInputTriggerCandidateObjectIdentityParity64(t *testing.T) {
	a, view := inputTriggerComposer64(t)
	inputTriggerRuntime64(t, a, `
globalThis.item={name:'identity',label:'Identity row',value:'identity'};
globalThis.__np={apply:function(ctx){
 ctx.inputTriggers.registerSource({trigger:'@',name:'Identity',
 candidates:async function(){return [item]},
 onPick:function(p){if(p.candidate!==item)throw Error('candidate object was copied');return {text:'identity preserved '}}
 });
}}`)
	view.Type("@id")
	view.Frame()
	if err := view.Click("Identity row"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if a.draft != "identity preserved " {
		t.Fatalf("identity callback failed: draft=%q notice=%q", a.draft, a.notice)
	}
}
