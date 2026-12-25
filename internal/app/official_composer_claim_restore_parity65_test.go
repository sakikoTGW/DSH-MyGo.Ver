package app

import (
	"strings"
	"testing"
	"time"

	"dsh-mygo/internal/core/workspace"
	"github.com/egoist/mygo/ui"
)

// A persisted command chip restores as an atom and asks its source for the
// claim again before Enter (controller.ts:399-419, types.ts matchClaim).
func TestComposerRestoredCommandChipRearmsClaimParity65(t *testing.T) {
	a, view := inputTriggerComposer64(t)
	updates := composerAsync65(t, a)
	pluginRuntime := inputTriggerRuntime64(t, a, `
globalThis.__np={apply:function(ctx){
 ctx.inputTriggers.registerSource({trigger:'/',name:'Restore claim',order:-10,
 candidates:function(){return []},
 onPick:function(){return {text:'picked '}},
 matchClaim:function(session,token){
   ctx.log('claim:'+token+':'+session.sessionId);
   return {name:'plan',token:'/plan ',submit:function(args){
     ctx.log('submit:'+args);
     return Promise.resolve({kind:'success'});
   }};
 }
 });
}}`)
	snapshot := workspace.DraftSnapshot{
		Text: "/plan ",
		References: []workspace.DraftReference{{
			Kind: composerReferenceCommand, ID: "plan", Title: "/plan", Offset: 0, Length: 5,
			Source: "Restore claim", ClipboardText: "/plan",
		}},
	}
	a.restoreComposerDraft(snapshot)
	view.Frame()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		pumpComposerAsync65(pluginRuntime, view, updates)
		if a.composerClaim != nil {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if a.composerClaim == nil {
		t.Fatalf("restored chip did not re-arm its claim: draft=%q refs=%+v notice=%q problems=%+v", a.draft, a.composerDraftReferences(), a.notice, pluginRuntime.Problems())
	}
	if a.draft != "/plan " || len(a.composerDraftReferences()) != 1 {
		t.Fatalf("restored chip = draft %q refs %+v", a.draft, a.composerDraftReferences())
	}
	inputTriggerPNG64(t, view, "restored-command-chip")
	view.Type("do it")
	view.Frame()
	view.Key(0, ui.KeyEnter)
	for time.Now().Before(deadline) {
		pumpComposerAsync65(pluginRuntime, view, updates)
		if a.draft == "" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if a.draft != "" {
		t.Fatalf("restored claim did not submit: draft=%q notice=%q", a.draft, a.notice)
	}
	foundClaim, foundSubmit := false, false
	for _, problem := range pluginRuntime.Problems() {
		foundClaim = foundClaim || strings.Contains(problem.Message, "claim:/plan:input-trigger-64")
		foundSubmit = foundSubmit || strings.Contains(problem.Message, "submit:do it")
	}
	if !foundClaim || !foundSubmit {
		t.Fatalf("claim restore or submit missing: %+v", pluginRuntime.Problems())
	}
}

// A chip whose source cannot re-arm the claim becomes plain token text.
func TestComposerCommandChipDegradesWithoutClaimParity65(t *testing.T) {
	a, view := inputTriggerComposer64(t)
	updates := composerAsync65(t, a)
	pluginRuntime := inputTriggerRuntime64(t, a, `
globalThis.__np={apply:function(ctx){
 ctx.inputTriggers.registerSource({trigger:'/',name:'No claim',order:-10,
 candidates:function(){return []},
 onPick:function(){return {text:'picked '}}
 });
}}`)
	snapshot := workspace.DraftSnapshot{
		Text: "/plan ",
		References: []workspace.DraftReference{{
			Kind: composerReferenceCommand, ID: "plan", Title: "/plan", Offset: 0, Length: 5,
			Source: "No claim", ClipboardText: "/plan",
		}},
	}
	a.restoreComposerDraft(snapshot)
	view.Frame()
	for range 10 {
		pumpComposerAsync65(pluginRuntime, view, updates)
	}
	if a.composerClaim != nil || len(a.composerDraftReferences()) != 0 || a.draft != "/plan " {
		t.Fatalf("chip without a claim hook stayed a chip: draft=%q refs=%+v claim=%v", a.draft, a.composerDraftReferences(), a.composerClaim != nil)
	}
}
