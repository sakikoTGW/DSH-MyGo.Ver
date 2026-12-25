package app

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// An error outcome without text still counts as a failure: the claimed line and
// its claim are kept, with the official fallback notice.
func TestComposerCommandClaimErrorKeepsDraftParity65(t *testing.T) {
	a, view := inputTriggerComposer64(t)
	updates := composerAsync65(t, a)
	pluginRuntime := inputTriggerRuntime64(t, a, `
globalThis.__np={apply:function(ctx){
 ctx.inputTriggers.registerSource({trigger:'/',name:'Failing claim',order:-10,
 candidates:function(){return []},
 onPick:function(){return {text:'picked '}},
 matchSpace:function(){return {claim:{name:'fail',token:'/fail ',submit:function(args){
   ctx.log('submit:'+args);return Promise.resolve({kind:'error'});
 }}}}
 });
}}`)
	view.Type("/fail")
	view.Frame()
	view.TypeKey(0, ui.KeySpace, " ")
	view.Frame()
	view.Type("now")
	view.Frame()
	view.Key(0, ui.KeyEnter)
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		pumpComposerAsync65(pluginRuntime, view, updates)
		if strings.Contains(a.notice, "命令执行失败") {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !strings.Contains(a.notice, "命令执行失败") || a.draft != "/fail now" || a.composerClaim == nil {
		t.Fatalf("error outcome did not keep the claim: draft=%q notice=%q claim=%v", a.draft, a.notice, a.composerClaim != nil)
	}
	found := false
	for _, problem := range pluginRuntime.Problems() {
		if strings.Contains(problem.Message, "submit:now") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("claim submit did not receive its args: %+v", pluginRuntime.Problems())
	}
}
