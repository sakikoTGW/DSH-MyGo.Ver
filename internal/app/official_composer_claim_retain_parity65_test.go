package app

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

// A claim submits exactly the official argsAfter slice: a token with a
// non-space separator keeps everything after that separator, including its
// leading whitespace (ui-conversation machine.ts:23-32).
func TestComposerClaimArgsUseOfficialSeparatorParity65(t *testing.T) {
	a, view := inputTriggerComposer64(t)
	updates := composerAsync65(t, a)
	pluginRuntime := inputTriggerRuntime64(t, a, `
globalThis.__np={apply:function(ctx){
 ctx.inputTriggers.registerSource({trigger:'/',name:'Colon claim',order:-10,
 candidates:function(){return []},
 onPick:function(){return {text:'picked '}},
 matchEnter:function(session,line){
   if(line.indexOf('/colon:')!==0)return undefined;
   return {claim:{name:'colon',token:'/colon:',submit:function(args){
     ctx.log('submit:'+args);return Promise.resolve({kind:'success'});
   }}};
 }
 });
}}`)
	view.Type("/colon: all checks")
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
	found := false
	for _, problem := range pluginRuntime.Problems() {
		if problem.Message == "submit: all checks" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("claim args did not follow argsAfter: %+v", pluginRuntime.Problems())
	}
}

// Success clears only the submitted prefix and the attachments that attempt
// carried; text typed while the command settles stays in the draft.
func TestComposerClaimSuccessRetainsConcurrentSuffixParity65(t *testing.T) {
	a, view := inputTriggerComposer64(t)
	updates := composerAsync65(t, a)
	service := a.nativeInputTriggersFace()
	pluginRuntime := inputTriggerRuntime64(t, a, `
globalThis.__np={apply:function(ctx){
 ctx.inputTriggers.registerSource({trigger:'/',name:'Slow claim',order:-10,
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
		found := false
		for _, problem := range pluginRuntime.Problems() {
			if strings.HasPrefix(problem.Message, "submit:arg") {
				found = true
				break
			}
		}
		if found {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	// The composer is read-only while the attempt is pending, so a concurrent
	// change arrives from the app/draft side rather than the editor. Appending
	// keeps the claim chip, matching a draft edit that adds a suffix.
	doc := a.composerDraftDocument()
	end := doc.Text().Len()
	doc.Edit(func(edit *richtext.Edit) {
		edit.Replace(end, end, richtext.NewText(" tail"))
		edit.Select(end+5, end+5)
	})
	a.syncComposerDraftFromDocument()
	a.composerDraftChanged()
	view.Frame()
	inputTriggerJS64(t, service, `resolveClaim({kind:'success'})`)
	for time.Now().Before(deadline) {
		pumpComposerAsync65(pluginRuntime, view, updates)
		if strings.TrimSpace(a.draft) == "tail" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if strings.TrimSpace(a.draft) != "tail" {
		t.Fatalf("success did not retain the concurrent suffix: draft=%q notice=%q", a.draft, a.notice)
	}
}
