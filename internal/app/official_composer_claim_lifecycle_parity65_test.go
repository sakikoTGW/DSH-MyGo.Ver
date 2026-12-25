package app

import (
	"strings"
	"testing"
	"time"

	"dsh-mygo/internal/plugins/nativeplugin"
	"github.com/egoist/mygo/ui"
)

// A claimed command line is one submission: a second Enter while the source is
// still settling must not call submit again, and an edit that leaves the token
// gives the line back to the ordinary send path.
func TestComposerNativeClaimLifecycleParity65(t *testing.T) {
	logic := `
globalThis.__np={apply:function(ctx){
 ctx.inputTriggers.registerSource({trigger:'/',name:'Lifecycle claim',order:-10,
 candidates:function(){return []},
 onPick:function(){return {text:'picked '}},
 matchSpace:function(){
   return {claim:{name:'plan',token:'/plan ',submit:function(args){
     ctx.log('submit:'+args);
     return new Promise(function(resolve){globalThis.resolveClaim=resolve});
   }}};
 }
 });
}}`
	a, view := inputTriggerComposer64(t)
	updates := composerAsync65(t, a)
	service := a.nativeInputTriggersFace()
	pluginRuntime := inputTriggerRuntime64(t, a, logic)
	claim := func() {
		view.Type("/plan")
		view.Frame()
		view.TypeKey(0, ui.KeySpace, " ")
		view.Frame()
	}
	claim()
	view.Type("review")
	view.Frame()
	pump := func() {
		pumpComposerAsync65(pluginRuntime, view, updates)
	}
	view.Key(0, ui.KeyEnter)
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) && claimSubmitCount(pluginRuntime) == 0 {
		pump()
		time.Sleep(5 * time.Millisecond)
	}
	if claimSubmitCount(pluginRuntime) != 1 {
		t.Fatalf("claim submit did not start: %+v", pluginRuntime.Problems())
	}
	view.Key(0, ui.KeyEnter)
	pump()
	if got := claimSubmitCount(pluginRuntime); got != 1 {
		t.Fatalf("pending claim submitted %d times, want 1", got)
	}
	inputTriggerJS64(t, service, `resolveClaim({kind:'success'})`)
	for time.Now().Before(deadline) {
		pump()
		if a.draft == "" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if a.draft != "" {
		t.Fatalf("settled claim left the draft %q", a.draft)
	}

	claim()
	view.Key(ui.Cmd, ui.KeyA)
	view.Type("hello")
	view.Frame()
	view.Key(0, ui.KeyEnter)
	pump()
	if got := claimSubmitCount(pluginRuntime); got != 1 {
		t.Fatalf("edited line still submitted its old claim: %d calls", got)
	}
	if a.draft != "hello" {
		t.Fatalf("ordinary text after dropping the claim = %q", a.draft)
	}
}

func claimSubmitCount(runtime *nativeplugin.Runtime) int {
	count := 0
	for _, problem := range runtime.Problems() {
		if strings.HasPrefix(problem.Message, "submit:") {
			count++
		}
	}
	return count
}
