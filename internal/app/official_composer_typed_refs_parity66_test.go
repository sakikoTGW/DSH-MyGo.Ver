package app

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui/richtext"
)

// A typed mention whose name is on a source's lexicon is colored in place and
// opens through that source; the decoration leaves plain text alone otherwise
// (ui-conversation/src/client/input/decorations.ts scanTextRefs).
func TestComposerTypedLexiconReferenceParity66(t *testing.T) {
	a, view := inputTriggerComposer64(t)
	pluginRuntime := inputTriggerRuntime64(t, a, `
globalThis.__np={apply:function(ctx){
 ctx.inputTriggers.registerSource({trigger:'@',name:'Typed refs',order:-10,
 candidates:function(){return []},
 onPick:function(){return {text:'picked '}},
 lexicon:function(session){ctx.log('lexicon:'+session.sessionId);return ['alpha']},
 openReference:function(session,ref){ctx.log('open:'+ref.ref+':'+ref.appearance);return true}
 });
}}`)
	view.Type("ask @alpha please")
	view.Frame()
	view.Frame()
	text := a.composerDraftDocument().Text()
	link := typedReferenceLink("Typed refs", "alpha")
	if got := text.AttributesAt(4).Link; got != link {
		t.Fatalf("typed mention link = %q, want %q", got, link)
	}
	if got := text.AttributesAt(0).Link; got != "" {
		t.Fatalf("plain text was decorated: %q", got)
	}
	lexiconCalls := 0
	for _, problem := range pluginRuntime.Problems() {
		if strings.HasPrefix(problem.Message, "lexicon:") {
			lexiconCalls++
		}
	}
	if lexiconCalls != 1 {
		t.Fatalf("lexicon polled %d times across unchanged frames, want 1", lexiconCalls)
	}
	inputTriggerPNG64(t, view, "typed-lexicon-reference")

	// A boundary miss stays plain: x@alpha is not a token.
	view.Type(" ")
	view.Frame()
	if got := a.composerDraftDocument().Text().AttributesAt(10).Link; got != "" {
		t.Fatalf("trailing text inherited the mention link: %q", got)
	}
	if !a.openComposerTypedReference(link) {
		t.Fatal("typed link did not route")
	}
	foundOpen := false
	for _, problem := range pluginRuntime.Problems() {
		if strings.HasPrefix(problem.Message, "open:alpha:session") {
			foundOpen = true
		}
	}
	if !foundOpen {
		t.Fatalf("source openReference was not called: %+v", pluginRuntime.Problems())
	}
	// Editing the name out of the lexicon drops the decoration.
	doc := a.composerDraftDocument()
	doc.Edit(func(edit *richtext.Edit) {
		edit.ReplaceString(4, 10, "@other", richtext.Attributes{})
	})
	a.syncComposerDraftFromDocument()
	view.Frame()
	if got := a.composerDraftDocument().Text().AttributesAt(4).Link; got != "" {
		t.Fatalf("stale mention decoration stayed after editing: %q", got)
	}
}
