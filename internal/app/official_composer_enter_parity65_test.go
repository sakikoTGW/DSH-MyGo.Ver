package app

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// ui-input-trigger/src/client/controller.ts:386-397 adjudicates Enter over the
// registered sources; a claim submits in the same Enter, an empty answer keeps the
// ordinary send.
func TestComposerNativeEnterAdjudicationParity65(t *testing.T) {
	logic := `
globalThis.__np={apply:function(ctx){
 ctx.inputTriggers.registerSource({trigger:'/',name:'Enter claim',order:-10,
 candidates:function(){return []},
 onPick:function(){return {text:'picked '}},
 matchEnter:function(session,line){
   ctx.log('enter:'+line+':'+session.sessionId);
   if(line==='/run'||line.indexOf('/run ')===0)return {claim:{name:'run',token:'/run ',submit:function(args){
     ctx.log('submit:'+args);return Promise.resolve({kind:'success'});
   }}};
   if(line==='/ref')return {insert:{source:'Enter claim',ref:'r1',label:'Note',clipboardText:'@note',appearance:'session'}};
   if(line==='/slow')return new Promise(function(resolve){globalThis.resolveEnter=resolve});
   return undefined;
 }
 });
}}`
	a, view := inputTriggerComposer64(t)
	updates := composerAsync65(t, a)
	pluginRuntime := inputTriggerRuntime64(t, a, logic)
	view.Type("/run all checks")
	view.Frame()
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
		t.Fatalf("enter claim did not submit in the same Enter: draft=%q notice=%q", a.draft, a.notice)
	}
	foundEnter, foundSubmit := false, false
	for _, problem := range pluginRuntime.Problems() {
		foundEnter = foundEnter || strings.Contains(problem.Message, "enter:/run all checks:input-trigger-64")
		foundSubmit = foundSubmit || strings.Contains(problem.Message, "submit:all checks")
	}
	if !foundEnter || !foundSubmit {
		t.Fatalf("enter adjudication or submit missing: %+v", pluginRuntime.Problems())
	}

	t.Run("insert result becomes a reference", func(t *testing.T) {
		a, view := inputTriggerComposer64(t)
		updates := composerAsync65(t, a)
		pluginRuntime := inputTriggerRuntime64(t, a, logic)
		view.Type("/ref")
		view.Frame()
		view.Key(0, ui.KeyEnter)
		deadline := time.Now().Add(20 * time.Second)
		for time.Now().Before(deadline) {
			pumpComposerAsync65(pluginRuntime, view, updates)
			if a.draft == "@note " {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		refs := a.composerDraftReferences()
		if a.draft != "@note " || len(refs) != 1 || refs[0].Source != "Enter claim" || refs[0].ID != "r1" {
			t.Fatalf("enter insert outcome = draft %q refs %+v notice %q", a.draft, refs, a.notice)
		}
	})

	t.Run("second enter waits for the running adjudication", func(t *testing.T) {
		a, view := inputTriggerComposer64(t)
		updates := composerAsync65(t, a)
		service := a.nativeInputTriggersFace()
		pluginRuntime := inputTriggerRuntime64(t, a, logic)
		view.Type("/slow")
		view.Frame()
		view.Key(0, ui.KeyEnter)
		for range 20 {
			pumpComposerAsync65(pluginRuntime, view, updates)
			time.Sleep(5 * time.Millisecond)
		}
		view.Key(0, ui.KeyEnter)
		inputTriggerJS64(t, service, `resolveEnter(undefined)`)
		for range 40 {
			pumpComposerAsync65(pluginRuntime, view, updates)
			time.Sleep(5 * time.Millisecond)
		}
		count := 0
		for _, problem := range pluginRuntime.Problems() {
			if strings.Contains(problem.Message, "enter:/slow:") {
				count++
			}
		}
		if count != 1 {
			t.Fatalf("enter adjudicated %d times, want 1: %+v", count, pluginRuntime.Problems())
		}
		if a.draft != "/slow" {
			t.Fatalf("waiting enter changed the draft: %q", a.draft)
		}
	})

	t.Run("undefined keeps the ordinary line", func(t *testing.T) {
		a, view := inputTriggerComposer64(t)
		updates := composerAsync65(t, a)
		pluginRuntime := inputTriggerRuntime64(t, a, logic)
		view.Type("/other")
		view.Frame()
		view.Key(0, ui.KeyEnter)
		for range 20 {
			pumpComposerAsync65(pluginRuntime, view, updates)
			time.Sleep(5 * time.Millisecond)
		}
		if a.composerClaim != nil || a.draft != "/other" {
			t.Fatalf("empty adjudication changed the line: draft=%q claim=%v notice=%q", a.draft, a.composerClaim != nil, a.notice)
		}
	})
}
