package app

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"dsh-mygo/internal/core/workspace"
	"dsh-mygo/internal/host/dsh"
	"github.com/dop251/goja"
)

// nativeComposerClaim is the command claim one trigger source returned with a
// matchSpace answer. The official client shows it as a command chip and submits
// it on Enter (ui-conversation/src/client/contract/input.ts:40-55); MyGo keeps
// the same token text and submits through the source callback.
type nativeComposerClaim struct {
	source      *nativeInputTriggerSource
	object      *goja.Object
	submit      goja.Callable
	name        string
	token       string
	attachments bool
	project     string
	session     string
	pending     bool
}

// adoptNativeCommandClaim validates a source's CommandClaim and makes it the
// draft's owner. Callers decide whether it becomes a chip (matchSpace) or
// submits at once (matchEnter).
func (a *desktop) adoptNativeCommandClaim(source *nativeInputTriggerSource, object *goja.Object) (*nativeComposerClaim, bool) {
	name, token := nativeTriggerString(object.Get("name")), nativeTriggerString(object.Get("token"))
	submit, ok := goja.AssertFunction(object.Get("submit"))
	if name == "" || token == "" || !ok {
		a.notice = fmt.Sprintf("input trigger source %q returned an invalid claim", source.name)
		return nil, false
	}
	claim := &nativeComposerClaim{
		source: source, object: object, submit: submit, name: name, token: token,
		attachments: nativeTriggerPresent(object.Get("attachments")) && object.Get("attachments").ToBoolean(),
		project:     a.project.Path, session: a.sessionID,
	}
	a.composerClaim = claim
	return claim, true
}

// claimNativeCommandSpace writes the claim token and remembers the owner for
// Enter. An invalid claim refuses the space instead of falling back to text.
func (a *desktop) claimNativeCommandSpace(source *nativeInputTriggerSource, claim *goja.Object, start, end int) bool {
	adopted, ok := a.adoptNativeCommandClaim(source, claim)
	if !ok {
		return true
	}
	label := strings.TrimSpace(adopted.token)
	ref := composerReference{
		Kind: composerReferenceCommand, ID: adopted.name, Title: label,
		Source: source.name, ClipboardText: label,
	}
	separator := strings.TrimPrefix(adopted.token, strings.TrimRightFunc(adopted.token, composerWhitespace))
	if !a.insertComposerCommandChip(start, end, ref, separator) {
		a.notice = fmt.Sprintf("input trigger source %q returned a claim that could not be inserted", source.name)
		return true
	}
	a.composerDraftChanged()
	return true
}

// nativeComposerClaimActive returns the claim that still owns the current
// draft, dropping one whose session, project or token no longer matches.
func (a *desktop) nativeComposerClaimActive() *nativeComposerClaim {
	claim := a.composerClaim
	if claim == nil {
		return nil
	}
	if claim.project != a.project.Path || claim.session != a.sessionID {
		a.composerClaim = nil
		a.claimRestoreKey = ""
		return nil
	}
	text := strings.TrimSpace(a.composerPromptText())
	if !strings.HasPrefix(text, strings.TrimSpace(claim.token)) {
		a.composerClaim = nil
		a.claimRestoreKey = ""
		return nil
	}
	return claim
}

// submitNativeCommandClaim consumes Enter for a claimed command line and starts
// the source's own submission. It returns false when no claim owns the line, so
// the ordinary command directory and send path keep their behavior.
func (a *desktop) submitNativeCommandClaim(accelerated bool) bool {
	claim := a.nativeComposerClaimActive()
	if claim == nil {
		return false
	}
	if claim.pending {
		return true
	}
	text := a.composerPromptText()
	args := commandArgsAfter(text, claim.token)
	attachments := a.readyComposerAttachments()
	if !claim.attachments && len(a.composerAttachmentList()) != 0 {
		a.refuseCommandAttachments(claim.name)
		return true
	}
	// Capture what this attempt submits: success clears only that prefix and
	// only the attachments it carried (machine.ts commit-draft retainSuffixOf).
	submission := &nativeClaimSubmission{
		snapshot: a.composerDraftSnapshot(), revisions: map[*composerAttachment]uint64{},
	}
	for _, item := range a.composerAttachmentList() {
		submission.revisions[item] = item.uploadRevision
	}
	claim.pending = true
	session := a.sessionID
	appctx := a.appContext()
	go func() {
		ctx, cancel := context.WithTimeout(appctx, 60*time.Second)
		defer cancel()
		outcome, err := invokeNativeClaimSubmit(ctx, claim, args, session, attachments)
		a.updateRuntimeUI(func() {
			claim.pending = false
			if a.composerClaim != claim || a.sessionID != session {
				return
			}
			if err != nil {
				a.notice = "命令提交失败：" + err.Error()
				return
			}
			if outcome.kind != "success" {
				// Only an explicit success may clear the claimed line; an error
				// (with or without text) keeps the draft for another attempt.
				notice := outcome.text
				if notice == "" {
					notice = "命令执行失败"
				}
				a.notice = notice
				return
			}
			a.composerClaim = nil
			a.claimRestoreKey = ""
			if suffix, ok := retainCommandDraftSuffix(a.composerDraftSnapshot(), submission.snapshot); ok {
				a.restoreComposerDraft(suffix)
			}
			a.releaseNativeClaimAttachments(session, submission.revisions)
			a.focusInput = true
			if outcome.text != "" {
				a.notice = outcome.text
			}
		})
	}()
	a.focusInput = true
	return true
}

// composerLocked reports the official submit-phase freeze: the editor is
// read-only while a claim submits or an enter adjudication runs
// (ui-conversation facade.ts:105-108).
func (a *desktop) composerLocked() bool {
	return a.enterAttempt != nil || a.composerClaim != nil && a.composerClaim.pending
}

// nativeClaimSubmission is the draft and attachment generation one claim
// attempt submits, so only that generation is cleared on success.
type nativeClaimSubmission struct {
	snapshot  workspace.DraftSnapshot
	revisions map[*composerAttachment]uint64
}

// commandArgsAfter slices the claimed command's arguments exactly as
// machine.ts:23-32 does: the token with its separator, else the bare token and
// exactly one following whitespace.
func commandArgsAfter(draft, token string) string {
	s := strings.TrimLeftFunc(draft, composerWhitespace)
	if strings.HasPrefix(s, token) {
		return s[len(token):]
	}
	base := strings.TrimRightFunc(token, composerWhitespace)
	if !strings.HasPrefix(s, base) {
		return ""
	}
	rest := s[len(base):]
	first, size := utf8.DecodeRuneInString(rest)
	if size > 0 && composerWhitespace(first) {
		return rest[size:]
	}
	return rest
}

// releaseNativeClaimAttachments frees only the attachments whose upload
// revision this attempt submitted; later additions stay in the rail.
func (a *desktop) releaseNativeClaimAttachments(session string, revisions map[*composerAttachment]uint64) {
	items := a.composerFiles[session]
	if len(items) == 0 {
		return
	}
	kept := items[:0]
	for _, item := range items {
		if revision, ok := revisions[item]; ok && revision == item.uploadRevision {
			item.cancelComposerUpload()
			continue
		}
		kept = append(kept, item)
	}
	if len(kept) == 0 {
		delete(a.composerFiles, session)
	} else {
		a.composerFiles[session] = kept
	}
}

type nativeClaimOutcome struct {
	kind string
	text string
}

// invokeNativeClaimSubmit calls the source's submit(args, actx, attachments)
// and waits for its Promise on the VM completion lane.
func invokeNativeClaimSubmit(ctx context.Context, claim *nativeComposerClaim, args, session string, attachments []dsh.AttachmentRef) (nativeClaimOutcome, error) {
	type settled struct {
		outcome nativeClaimOutcome
		err     error
	}
	done := make(chan settled, 1)
	var once sync.Once
	finish := func(outcome nativeClaimOutcome, err error) {
		once.Do(func() { done <- settled{outcome: outcome, err: err} })
	}
	callErr := claim.source.binding.Call(func() {
		vm := claim.source.binding.VM()
		rows := make([]any, 0, len(attachments))
		for _, attachment := range attachments {
			// The official SubmitAttachment union is `{type:'file',receiptId}`
			// or `{type:'image',mediaType,data,name?}` (contract/input.ts:18-27).
			if attachment.Type == "image" {
				rows = append(rows, map[string]any{
					"type": "image", "mediaType": attachment.MediaType,
					"data": attachment.Data, "name": attachment.Name,
				})
				continue
			}
			rows = append(rows, map[string]any{"type": "file", "receiptId": attachment.ReceiptID})
		}
		value, err := claim.submit(claim.object,
			vm.ToValue(args),
			vm.ToValue(map[string]any{"sessionId": session}),
			vm.ToValue(rows))
		if err != nil {
			finish(nativeClaimOutcome{}, err)
			return
		}
		settle := func(value goja.Value) {
			object, ok := value.(*goja.Object)
			if !ok {
				finish(nativeClaimOutcome{}, fmt.Errorf("command claim %q must resolve to an outcome", claim.name))
				return
			}
			out := nativeClaimOutcome{
				kind: nativeTriggerString(object.Get("kind")),
				text: nativeTriggerString(object.Get("text")),
			}
			if out.kind == "" {
				out.kind = "success"
			}
			finish(out, nil)
		}
		if object, ok := value.(*goja.Object); ok {
			if then, ok := goja.AssertFunction(object.Get("then")); ok {
				_, err := then(object,
					vm.ToValue(func(call goja.FunctionCall) goja.Value {
						settle(call.Argument(0))
						return goja.Undefined()
					}),
					vm.ToValue(func(call goja.FunctionCall) goja.Value {
						finish(nativeClaimOutcome{}, fmt.Errorf("command claim %q failed: %s", claim.name, call.Argument(0).String()))
						return goja.Undefined()
					}))
				if err != nil {
					finish(nativeClaimOutcome{}, err)
				}
				return
			}
		}
		settle(value)
	})
	if callErr != nil {
		finish(nativeClaimOutcome{}, callErr)
	}
	select {
	case <-ctx.Done():
		return nativeClaimOutcome{}, ctx.Err()
	case result := <-done:
		return result.outcome, result.err
	}
}
