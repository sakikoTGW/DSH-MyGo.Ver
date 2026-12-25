package app

import (
	"strings"
	"testing"
)

// A trigger source's header publishes crumbs; a crumb routes back through its
// onPick with the drill action and the crumb's opaque value
// (ui-input-trigger/src/types.ts:79-101,180; controller.ts:617-637).
func TestComposerNativeHeaderCrumbParity65(t *testing.T) {
	a, view := inputTriggerComposer64(t)
	pluginRuntime := inputTriggerRuntime64(t, a, `
globalThis.__np={apply:function(ctx){
 ctx.inputTriggers.registerSource({trigger:'@',name:'Header source',order:-10,
 header:function(session,req){
   ctx.log('header:'+req.query+':'+req.position);
   return [{label:'Root crumb',value:'/src'},{label:'Src crumb',value:'/src/',current:true}];
 },
 candidates:function(){return [{name:'srcfile',label:'Source file'}]},
 onPick:function(pick){
   ctx.log('crumb:'+pick.candidate.name+':'+pick.candidate.value+':'+pick.action);
   return {text:'@src/'};
 }
 });
}}`)
	view.Type("@src")
	view.Frame()
	if !view.HasText("Root crumb") || !view.HasText("Src crumb") {
		t.Fatalf("source header crumbs did not render: %v", view.Texts())
	}
	inputTriggerPNG64(t, view, "native-header-crumbs")
	if err := view.Click("Root crumb"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if a.draft != "@src/" {
		t.Fatalf("crumb drill draft = %q, want %q; notice=%q texts=%v", a.draft, "@src/", a.notice, view.Texts())
	}
	found := false
	for _, problem := range pluginRuntime.Problems() {
		if strings.Contains(problem.Message, "crumb:Root crumb:/src:drill") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("crumb did not route through onPick drill: %+v", pluginRuntime.Problems())
	}
}
