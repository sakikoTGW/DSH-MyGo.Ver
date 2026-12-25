package app

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// ui-conversation/src/client/contract/input.ts:40-55: a trigger source can
// claim the command mode and owns the submission of the claimed line.
func TestComposerNativeCommandClaimSubmitsOnEnterParity65(t *testing.T) {
	logic := func(outcome string) string {
		return `
globalThis.__np={apply:function(ctx){
 ctx.inputTriggers.registerSource({trigger:'/',name:'Claim source',order:-10,
 candidates:function(){return []},
 onPick:function(){return {text:'picked '}},
 matchSpace:function(){
   return {claim:{name:'plan',token:'/plan ',submit:function(args,session,attachments){
     ctx.log('submit:'+args+':'+session.sessionId+':'+attachments.length);
     return Promise.resolve({kind:` + outcome + `});
   }}};
 }
 });
}}`
	}
	t.Run("success clears the claimed line", func(t *testing.T) {
		a, view := inputTriggerComposer64(t)
		updates := composerAsync65(t, a)
		pluginRuntime := inputTriggerRuntime64(t, a, logic(`'success'`))
		view.Type("/plan")
		view.Frame()
		view.TypeKey(0, ui.KeySpace, " ")
		view.Frame()
		view.Type("review the report")
		view.Frame()
		if a.draft != "/plan review the report" {
			t.Fatalf("claimed draft = %q", a.draft)
		}
		view.Key(0, ui.KeyEnter)
		deadline := time.Now().Add(20 * time.Second)
		for time.Now().Before(deadline) {
			pumpComposerAsync65(pluginRuntime, view, updates)
			if a.draft == "" {
				break
			}

			time.Sleep(5 * time.Millisecond)
		}
		if a.draft != "" {
			t.Fatalf("successful claim left the draft %q; notice=%q", a.draft, a.notice)
		}
		found := false
		for _, problem := range pluginRuntime.Problems() {
			if strings.Contains(problem.Message, "submit:review the report:input-trigger-64:0") {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("claim submit did not receive args, session and attachments: %+v", pluginRuntime.Problems())
		}
	})
	t.Run("error keeps the claimed line", func(t *testing.T) {
		a, view := inputTriggerComposer64(t)
		updates := composerAsync65(t, a)
		pluginRuntime := inputTriggerRuntime64(t, a, logic(`'error',text:'plan refused'`))
		view.Type("/plan")
		view.Frame()
		view.TypeKey(0, ui.KeySpace, " ")
		view.Frame()
		view.Type("draft")
		view.Frame()
		view.Key(0, ui.KeyEnter)
		deadline := time.Now().Add(20 * time.Second)
		for time.Now().Before(deadline) {
			pumpComposerAsync65(pluginRuntime, view, updates)
			if strings.Contains(a.notice, "plan refused") {
				break
			}

			time.Sleep(5 * time.Millisecond)
		}
		if a.draft != "/plan draft" || !strings.Contains(a.notice, "plan refused") {
			t.Fatalf("failed claim must keep its line: draft=%q notice=%q", a.draft, a.notice)
		}
	})
}
