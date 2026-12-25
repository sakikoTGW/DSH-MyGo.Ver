package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// The Host command directory answers Enter before a native source's matchEnter:
// an unrelated source returning undefined must not turn "/plan ..." into an
// ordinary prompt (the official roster polls the command source first).
func TestCommandEnterRunsHostDirectoryBeforeNativeSourcesParity65(t *testing.T) {
	f := newCommandCleanupFixture(t)
	inputTriggerRuntime64(t, f.a, `
globalThis.__np={apply:function(ctx){
 ctx.inputTriggers.registerSource({trigger:'/',name:'Undefined enter',order:-100,
 candidates:function(){return []},
 onPick:function(){return {text:'picked '}},
 matchEnter:function(){globalThis.__undefinedEnter=true;return undefined}
 });
}}`)
	f.view.Type("/plan Review the report")
	f.view.Frame()
	f.view.Key(0, ui.KeyEnter)
	args := f.submitted(t)
	if len(args) == 0 {
		t.Fatal("Host command directory did not receive the Enter")
	}
	if got := commandDirectorySendCalls(t, f.bridge); got != 0 {
		t.Fatalf("native enter adjudication bypassed the command directory: %d ordinary sends", got)
	}
}
