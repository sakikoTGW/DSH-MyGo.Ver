package app

import (
	"context"
	"fmt"
	"sync"
	"time"

	"dsh-mygo/internal/core/workspace"
	"dsh-mygo/internal/plugins/nativeplugin"
	"github.com/dop251/goja"
)

// nativeClaimRestore re-arms a persisted command chip through its source's
// matchClaim hook (ui-input-trigger/src/client/controller.ts:399-419).
type nativeClaimRestore struct {
	source   *nativeInputTriggerSource
	project  string
	session  string
	token    string
	snapshot workspace.DraftSnapshot
}

// restoreComposerCommandClaim asks the source that owns a restored command chip
// for its claim again. It runs once per project/session/token.
func (a *desktop) restoreComposerCommandClaim() {
	if a.composerClaim != nil || a.claimRestore != nil || a.sessionID == "" {
		return
	}
	service := a.nativePlugins.InputTriggers
	if service == nil {
		return
	}
	var ref composerReference
	for _, candidate := range a.composerDraftReferences() {
		if candidate.Kind == composerReferenceCommand && candidate.Source != "" {
			ref = candidate
			break
		}
	}
	if ref.ID == "" || ref.ClipboardText == "" {
		return
	}
	key := a.project.Path + "\x00" + a.sessionID + "\x00" + ref.ClipboardText
	if a.claimRestoreKey == key {
		return
	}
	source := service.referenceOwner(ref.Source)
	if source == nil || source.matchClaim == nil {
		// No owner can re-arm the claim: keep the token as plain text rather
		// than a chip that looks claimed but submits nothing.
		a.claimRestoreKey = key
		a.degradeComposerCommandChips()
		return
	}
	a.claimRestoreKey = key
	attempt := &nativeClaimRestore{source: source, project: a.project.Path, session: a.sessionID, token: ref.ClipboardText, snapshot: a.composerDraftSnapshot()}
	a.claimRestore = attempt
	go func() {
		ctx, cancel := context.WithTimeout(a.appContext(), 15*time.Second)
		defer cancel()
		claim, err := invokeNativeMatchClaim(ctx, source, ref.ClipboardText, attempt.session)
		a.updateRuntimeUI(func() {
			if a.claimRestore != attempt {
				return
			}
			a.claimRestore = nil
			if err != nil || claim == nil || a.project.Path != attempt.project || a.sessionID != attempt.session {
				if a.project.Path == attempt.project && a.sessionID == attempt.session && (err != nil || claim == nil) {
					a.degradeComposerCommandChips()
				}
				return
			}
			if !composerSnapshotsEqual(a.composerDraftSnapshot(), attempt.snapshot) {
				// The line changed while the source answered; arming now could
				// run the wrong command with the new text as its arguments.
				return
			}
			name, token := nativeTriggerString(claim.Get("name")), nativeTriggerString(claim.Get("token"))
			submit, ok := goja.AssertFunction(claim.Get("submit"))
			if !ok || name == "" || token == "" {
				return
			}
			a.composerClaim = &nativeComposerClaim{
				source: source, object: claim, submit: submit, name: name, token: token,
				project: attempt.project, session: attempt.session,
			}
		})
	}()
}

func invokeNativeMatchClaim(ctx context.Context, source *nativeInputTriggerSource, token, session string) (*goja.Object, error) {
	type settled struct {
		claim *goja.Object
		err   error
	}
	done := make(chan settled, 1)
	var once sync.Once
	finish := func(claim *goja.Object, err error) {
		once.Do(func() { done <- settled{claim: claim, err: err} })
	}
	signal := nativeplugin.NewLifetimeSignal()
	stopAbort := context.AfterFunc(ctx, func() { signal.Abort(ctx.Err().Error()) })
	defer stopAbort()
	defer signal.Abort(nil)
	callErr := source.binding.Call(func() {
		vm := source.binding.VM()
		value, err := source.matchClaim(source.object,
			vm.ToValue(map[string]any{"sessionId": session}),
			vm.ToValue(token),
			vm.ToValue(signal.BindNativeService(source.binding)))
		if err != nil {
			finish(nil, err)
			return
		}
		settle := func(value goja.Value) {
			if !nativeTriggerPresent(value) {
				finish(nil, nil)
				return
			}
			claim, ok := value.(*goja.Object)
			if !ok {
				finish(nil, fmt.Errorf("source %q returned an invalid claim", source.name))
				return
			}
			finish(claim, nil)
		}
		if nativeTriggerPresent(value) {
			object := value.ToObject(vm)
			if then, ok := goja.AssertFunction(object.Get("then")); ok {
				_, err := then(object,
					vm.ToValue(func(call goja.FunctionCall) goja.Value {
						settle(call.Argument(0))
						return goja.Undefined()
					}),
					vm.ToValue(func(call goja.FunctionCall) goja.Value {
						finish(nil, fmt.Errorf("source %q claim restore failed: %s", source.name, call.Argument(0).String()))
						return goja.Undefined()
					}))
				if err != nil {
					finish(nil, err)
				}
				return
			}
		}
		settle(value)
	})
	if callErr != nil {
		finish(nil, callErr)
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case result := <-done:
		return result.claim, result.err
	}
}

// degradeComposerCommandChips turns command chips back into their token text
// when no source can re-arm their claim, so Enter takes the ordinary path.
func (a *desktop) degradeComposerCommandChips() {
	snapshot := a.composerDraftSnapshot()
	kept := make([]workspace.DraftReference, 0, len(snapshot.References))
	changed := false
	for _, ref := range snapshot.References {
		if ref.Kind == composerReferenceCommand {
			changed = true
			continue
		}
		kept = append(kept, ref)
	}
	if !changed {
		return
	}
	snapshot.References = kept
	a.restoreComposerDraft(snapshot)
	a.composerDraftChanged()
}
