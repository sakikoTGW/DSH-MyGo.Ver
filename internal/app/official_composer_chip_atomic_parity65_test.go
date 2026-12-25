package app

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

// A command chip is one atom: Backspace removes it whole, and a long token is
// clipped to the reference chip's 240px cap (ReferenceChip.module.css `.chip`).
func TestComposerCommandChipIsAtomicAndCappedParity65(t *testing.T) {
	longToken := "/" + strings.Repeat("x", 300) + " "
	a, view := inputTriggerComposer64(t)
	inputTriggerRuntime64(t, a, `
globalThis.__np={apply:function(ctx){
 ctx.inputTriggers.registerSource({trigger:'/',name:'Long claim',order:-10,
 candidates:function(){return []},
 onPick:function(){return {text:'picked '}},
 matchSpace:function(){return {claim:{name:'long',token:'`+longToken+`',submit:function(){return Promise.resolve({kind:'success'})}}}}
 });
}}`)
	view.Type("/long")
	view.Frame()
	view.TypeKey(0, ui.KeySpace, " ")
	view.Frame()
	var chip *richtext.Attachment
	for _, paragraph := range a.composerDraftDocument().Text().Paragraphs() {
		for _, run := range paragraph.Runs {
			if attachment := run.Attributes.Attachment; attachment != nil {
				if ref, ok := attachment.Data.(composerReference); ok && ref.Kind == composerReferenceCommand {
					chip = attachment
				}
			}
		}
	}
	if chip == nil {
		t.Fatalf("claim did not render a command chip: draft=%q", a.draft)
	}
	if chip.Width > 240 {
		t.Fatalf("command chip is %.1fpx wide, want at most 240", chip.Width)
	}
	view.Key(0, ui.KeyBackspace)
	view.Frame()
	view.Key(0, ui.KeyBackspace)
	view.Frame()
	if a.draft != "" || len(a.composerDraftReferences()) != 0 {
		t.Fatalf("backspace did not remove the chip atom: draft=%q refs=%+v", a.draft, a.composerDraftReferences())
	}
}
