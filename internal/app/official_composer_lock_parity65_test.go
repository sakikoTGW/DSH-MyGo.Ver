package app

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// While a claimed command submits, the composer is read-only (ui-conversation
// facade.ts:105-108): typing cannot change the line the attempt is sending.
func TestComposerLocksDuringClaimSubmitParity65(t *testing.T) {
	a, view := inputTriggerComposer64(t)
	updates := composerAsync65(t, a)
	service := a.nativeInputTriggersFace()
	pluginRuntime := inputTriggerRuntime64(t, a, `
globalThis.__np={apply:function(ctx){
 ctx.inputTriggers.registerSource({trigger:'/',name:'Lock claim',order:-10,
 candidates:function(){return []},
 onPick:function(){return {text:'picked '}},
 matchSpace:function(){return {claim:{name:'slow',token:'/slow ',submit:function(args){
   ctx.log('submit:'+args);
   return new Promise(function(resolve){globalThis.resolveClaim=resolve});
 }}}}
 });
}}`)
	view.Type("/slow")
	view.Frame()
	view.TypeKey(0, ui.KeySpace, " ")
	view.Frame()
	view.Type("arg")
	view.Frame()
	view.Key(0, ui.KeyEnter)
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		pumpComposerAsync65(pluginRuntime, view, updates)
		started := false
		for _, problem := range pluginRuntime.Problems() {
			if strings.HasPrefix(problem.Message, "submit:arg") {
				started = true
				break
			}
		}
		if started {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	editor, ok := view.AccessByRole(ui.RoleTextField, "Message")
	if !ok || !editor.ReadOnly {
		t.Fatalf("composer did not lock during submit: found=%t readOnly=%t access=%+v", ok, editor.ReadOnly, view.AccessAll())
	}
	view.Type("x")
	view.Frame()
	if a.draft != "/slow arg" {
		t.Fatalf("typing changed a locked draft: %q", a.draft)
	}
	inputTriggerJS64(t, service, `resolveClaim({kind:'success'})`)
	for time.Now().Before(deadline) {
		pumpComposerAsync65(pluginRuntime, view, updates)
		if a.draft == "" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if a.draft != "" {
		pending := false
		if a.composerClaim != nil {
			pending = a.composerClaim.pending
		}
		t.Fatalf("successful claim did not clear the submitted line: %q claimPending=%t problems=%+v", a.draft, pending, pluginRuntime.Problems())
	}
	view.Frame()
	editor, ok = view.AccessByRole(ui.RoleTextField, "Message")
	if !ok || editor.ReadOnly {
		t.Fatalf("composer stayed locked after settlement: found=%t readOnly=%t claim=%v enter=%v", ok, editor.ReadOnly, a.composerClaim, a.enterAttempt != nil)
	}
}
