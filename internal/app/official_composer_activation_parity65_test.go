package app

import (
	"testing"

	"dsh-mygo/internal/core/workspace"
)

// ui-input-trigger/src/types.ts:233-239 and controller.ts:360-373 route a
// reference to the source that inserted it; an unmatched link keeps the
// built-in file behavior.
func TestComposerSourceOpenReferenceRoutesToOwnerParity65(t *testing.T) {
	a, view := inputTriggerComposer64(t)
	runtime := inputTriggerRuntime64(t, a, `
globalThis.__np={apply:function(ctx){
 ctx.inputTriggers.registerSource({trigger:'@',name:'Preview owner',
 candidates:function(){return []},
 onPick:function(){return {text:'picked '}},
 openReference:function(session,reference){
   ctx.log('open:'+session.sessionId+':'+reference.ref+':'+reference.appearance);
   return reference.ref==='r1';
 }
 });
}}`)
	snapshot := workspace.DraftSnapshot{
		Text: "@r1",
		References: []workspace.DraftReference{{
			Kind: "session", ID: "r1", Title: "R1", Offset: 0, Length: 3,
			Source: "Preview owner", ClipboardText: "@r1",
		}},
	}
	a.restoreComposerDraft(snapshot)
	view.Frame()
	if !a.openComposerSourceReference("@r1") {
		t.Fatal("a source-owned reference was not claimed by its owner")
	}
	found := false
	for _, problem := range runtime.Problems() {
		if problem.Message == "open:input-trigger-64:r1:session" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("owner openReference was not called: %+v", runtime.Problems())
	}
	if a.openComposerSourceReference("@missing") {
		t.Fatal("an unmatched link was claimed as a source reference")
	}
}
