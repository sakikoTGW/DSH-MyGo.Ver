package app

import (
	"fmt"

	"github.com/dop251/goja"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

// adjudicateComposerSpace asks the registered sources to claim a space typed
// right after a leading trigger token, as ui-input-trigger's controller.ts:321-334
// does: only the leading position participates, registration order decides, and
// the first non-undefined answer wins. Claim outcomes stay unsupported until the
// command chip carries them; text and reference outcomes apply in place.
func (a *desktop) adjudicateComposerSpace() bool {
	service := a.nativePlugins.InputTriggers
	if service == nil {
		return false
	}
	doc := a.composerDraftDocument()
	if doc == nil {
		return false
	}
	draft := doc.Text().String()
	_, caret := doc.Selection()
	hit, ok := detectInputTrigger(draft, caret)
	if !ok || !tokenAtLeading(draft, hit.start) {
		return false
	}
	token := string(hit.trigger) + hit.query
	for _, source := range service.roster(hit.trigger) {
		if source.matchSpace == nil {
			continue
		}
		var outcome goja.Value
		var callbackErr error
		err := source.binding.Call(func() {
			vm := source.binding.VM()
			value, callErr := source.matchSpace(source.object,
				vm.ToValue(map[string]any{"sessionId": a.sessionID}),
				vm.ToValue(token))
			if callErr != nil {
				callbackErr = callErr
				return
			}
			outcome = value
		})
		if err != nil {
			callbackErr = err
		}
		if callbackErr != nil {
			a.notice = callbackErr.Error()
			return true
		}
		if !nativeTriggerPresent(outcome) {
			continue
		}
		if text, ok := outcome.Export().(string); ok {
			if text == "handled" {
				return true
			}
			a.notice = fmt.Sprintf("input trigger source %q returned unsupported space result %q", source.name, text)
			return true
		}
		object, ok := outcome.(*goja.Object)
		if !ok {
			a.notice = fmt.Sprintf("input trigger source %q returned an invalid space outcome", source.name)
			return true
		}
		if value := object.Get("claim"); nativeTriggerPresent(value) {
			claim, ok := value.(*goja.Object)
			if !ok {
				a.notice = fmt.Sprintf("input trigger source %q returned an invalid claim", source.name)
				return true
			}
			return a.claimNativeCommandSpace(source, claim, hit.start, hit.end)
		}
		if value := object.Get("text"); nativeTriggerPresent(value) {
			a.replaceComposerDraftRange(hit.start, hit.end, value.String())
			a.composerDraftChanged()
			return true
		}
		if value := object.Get("insert"); nativeTriggerPresent(value) {
			reference, err := nativeTriggerReference(value)
			if err != nil {
				a.notice = fmt.Sprintf("input trigger source %q: %v", source.name, err)
				return true
			}
			if !a.replaceComposerDraftRangeWithReference(hit.start, hit.end, reference) {
				a.notice = "input trigger reference could not be inserted into the current composer"
				return true
			}
			a.composerDraftChanged()
			return true
		}
		a.notice = fmt.Sprintf("input trigger source %q returned an invalid space outcome", source.name)
		return true
	}
	return false
}

// stripClaimedComposerSpace removes the one space character that follows a
// claimed space key. The key is consumed, but the platform's text event still
// inserts it (Windows WM_CHAR after WM_KEYDOWN), so the composer strips exactly
// that character before the next trigger track reads the draft.
func (a *desktop) stripClaimedComposerSpace(doc *richtext.Document) bool {
	if !a.pendingComposerSpaceStrip {
		return false
	}
	runes := []rune(doc.Text().String())
	_, caret := doc.Selection()
	// The platform's character may arrive after the next frame; keep the
	// pending strip until the caret sits right after the claimed space.
	if caret != a.pendingComposerSpaceCaret+1 || caret <= 0 || caret > len(runes) || runes[caret-1] != ' ' {
		return false
	}
	a.pendingComposerSpaceStrip = false
	doc.Edit(func(edit *richtext.Edit) {
		edit.Replace(caret-1, caret, richtext.NewText(""))
		edit.Select(caret-1, caret-1)
	})
	a.syncComposerDraftFromDocument()
	a.composerDraftChanged()
	return true
}

// composerSpaceKey runs before the editor: a claimed space consumes the key
// and asks a later frame to drop the platform's text character.
func (a *desktop) composerSpaceKey(key ui.Key, mods ui.Modifiers) bool {
	if key != ui.KeySpace || mods != 0 {
		return false
	}
	if !a.adjudicateComposerSpace() {
		return false
	}
	doc := a.composerDraftDocument()
	if doc == nil {
		return true
	}
	a.pendingComposerSpaceStrip = true
	_, a.pendingComposerSpaceCaret = doc.Selection()
	return true
}
