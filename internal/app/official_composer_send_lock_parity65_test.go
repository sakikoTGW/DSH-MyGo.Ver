package app

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// While the composer is locked, the Send control must not send the raw draft
// around the claim (the official composer is read-only during the attempt).
func TestComposerSendIgnoresLockedClaimParity65(t *testing.T) {
	a, view := inputTriggerComposer64(t)
	updates := composerAsync65(t, a)
	client, _ := composerWireBridge(t)
	a.ctx = context.Background()
	a.client = client
	a.sending = map[string]bool{}
	a.runtimes = map[string]*projectRuntime{a.project.Path: {client: client}}
	service := a.nativeInputTriggersFace()
	pluginRuntime := inputTriggerRuntime64(t, a, `
globalThis.__np={apply:function(ctx){
 ctx.inputTriggers.registerSource({trigger:'/',name:'Send lock claim',order:-10,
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
	a.sendWithGesture(false)
	if a.sending[a.sessionID] {
		t.Fatal("Send started an ordinary prompt while the claim was still submitting")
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
		t.Fatalf("claim did not settle: %q", a.draft)
	}
}
