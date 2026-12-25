package app

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"dsh-mygo/internal/plugins/nativeplugin"
	"github.com/dop251/goja"
)

// nativeEnterAttempt is one Enter adjudication over the registered sources, as
// ui-input-trigger's controller.ts:386-397 runs it: registration order, first
// non-undefined answer wins, and an empty answer keeps the ordinary send.
type nativeEnterAttempt struct {
	project, session, line string
	accelerated            bool
}

type nativeEnterOutcome struct {
	source    *nativeInputTriggerSource
	kind      string
	claim     *goja.Object
	text      string
	reference *composerReference
}

// startNativeEnterAdjudication consumes Enter when at least one source claims
// the line. It returns false so the Host command directory and the ordinary
// send keep their behavior when no source implements matchEnter.
func (a *desktop) startNativeEnterAdjudication(accelerated bool) bool {
	service := a.nativePlugins.InputTriggers
	if service == nil || a.enterAttempt != nil {
		return false
	}
	line := strings.TrimSpace(a.composerPromptText())
	if line == "" {
		return false
	}
	sources := service.all()
	applicable := false
	for _, source := range sources {
		if source.matchEnter != nil && strings.HasPrefix(line, string(source.trigger)) {
			applicable = true
			break
		}
	}
	if !applicable {
		return false
	}
	attempt := &nativeEnterAttempt{project: a.project.Path, session: a.sessionID, line: line, accelerated: accelerated}
	a.enterAttempt = attempt
	attachments := len(a.composerAttachmentList())
	go func() {
		ctx, cancel := context.WithTimeout(a.appContext(), 30*time.Second)
		defer cancel()
		outcome, err := invokeNativeEnter(ctx, sources, line, attempt.session, attachments)
		a.updateRuntimeUI(func() {
			if a.enterAttempt != attempt {
				return
			}
			a.enterAttempt = nil
			if a.project.Path != attempt.project || a.sessionID != attempt.session {
				return
			}
			if err != nil {
				a.notice = "命令裁决失败：" + err.Error()
				return
			}
			if strings.TrimSpace(a.composerPromptText()) != attempt.line {
				return
			}
			switch outcome.kind {
			case "":
				a.syncComposerDraftFromDocument()
				a.sendWithGesture(attempt.accelerated)
			case "handled":
				return
			case "claim":
				// The official machine begins the submission in the same Enter
				// (machine.ts onAdjudicated → begin-submit): no chip is planted
				// and the user does not press Enter twice.
				if _, ok := a.adoptNativeCommandClaim(outcome.source, outcome.claim); !ok {
					return
				}
				a.submitNativeCommandClaim(attempt.accelerated)
			case "text":
				start, end := nativeEnterTokenSpan(a.composerPromptText(), attempt.line)
				if end <= start {
					return
				}
				a.replaceComposerDraftRange(start, end, outcome.text)
				a.composerDraftChanged()
			case "insert":
				start, end := nativeEnterTokenSpan(a.composerPromptText(), attempt.line)
				if end <= start || outcome.reference == nil {
					a.notice = "命令裁决返回了无效的引用"
					return
				}
				if !a.replaceComposerDraftRangeWithReference(start, end, *outcome.reference) {
					a.notice = "input trigger reference could not be inserted into the current composer"
					return
				}
				a.composerDraftChanged()
			}
		})
	}()
	return true
}

// nativeEnterTokenSpan locates the leading trigger token inside the raw draft;
// the adjudication reads the trimmed line, so leading whitespace shifts it.
func nativeEnterTokenSpan(raw, line string) (start, end int) {
	runes := []rune(raw)
	trimmed := []rune(strings.TrimLeftFunc(raw, composerWhitespace))
	start = len(runes) - len(trimmed)
	end = start
	for index, r := range trimmed {
		if index > 0 && composerWhitespace(r) {
			break
		}
		end = start + index + 1
	}
	return start, end
}

func invokeNativeEnter(ctx context.Context, sources []*nativeInputTriggerSource, line, session string, attachments int) (nativeEnterOutcome, error) {
	var zero nativeEnterOutcome
	for _, source := range sources {
		if source.matchEnter == nil || !strings.HasPrefix(line, string(source.trigger)) {
			continue
		}
		if err := ctx.Err(); err != nil {
			return zero, err
		}
		outcome, err := invokeNativeEnterSource(ctx, source, line, session, attachments)
		if err != nil {
			return zero, err
		}
		if outcome.kind == "" {
			continue
		}
		outcome.source = source
		return outcome, nil
	}
	return zero, nil
}

func invokeNativeEnterSource(ctx context.Context, source *nativeInputTriggerSource, line, session string, attachments int) (nativeEnterOutcome, error) {
	type settled struct {
		outcome nativeEnterOutcome
		err     error
	}
	done := make(chan settled, 1)
	var once sync.Once
	finish := func(outcome nativeEnterOutcome, err error) {
		once.Do(func() { done <- settled{outcome: outcome, err: err} })
	}
	signal := nativeplugin.NewLifetimeSignal()
	stopAbort := context.AfterFunc(ctx, func() { signal.Abort(ctx.Err().Error()) })
	defer stopAbort()
	defer signal.Abort(nil)
	callErr := source.binding.Call(func() {
		vm := source.binding.VM()
		value, err := source.matchEnter(source.object,
			vm.ToValue(map[string]any{"sessionId": session}),
			vm.ToValue(line),
			vm.ToValue(signal.BindNativeService(source.binding)),
			vm.ToValue(map[string]any{"attachments": attachments}))
		if err != nil {
			finish(nativeEnterOutcome{}, err)
			return
		}
		settle := func(value goja.Value) {
			outcome, err := nativeEnterOutcomeValue(source, value)
			finish(outcome, err)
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
						finish(nativeEnterOutcome{}, fmt.Errorf("source %q enter adjudication failed: %s", source.name, call.Argument(0).String()))
						return goja.Undefined()
					}))
				if err != nil {
					finish(nativeEnterOutcome{}, err)
				}
				return
			}
		}
		settle(value)
	})
	if callErr != nil {
		finish(nativeEnterOutcome{}, callErr)
	}
	select {
	case <-ctx.Done():
		return nativeEnterOutcome{}, ctx.Err()
	case result := <-done:
		return result.outcome, result.err
	}
}

func nativeEnterOutcomeValue(source *nativeInputTriggerSource, value goja.Value) (nativeEnterOutcome, error) {
	if !nativeTriggerPresent(value) {
		return nativeEnterOutcome{}, nil
	}
	if text, ok := value.Export().(string); ok {
		if text == "handled" {
			return nativeEnterOutcome{kind: "handled"}, nil
		}
		return nativeEnterOutcome{}, fmt.Errorf("source %q returned unsupported enter result %q", source.name, text)
	}
	object, ok := value.(*goja.Object)
	if !ok {
		return nativeEnterOutcome{}, fmt.Errorf("source %q returned an invalid enter outcome", source.name)
	}
	if claim, ok := object.Get("claim").(*goja.Object); ok && nativeTriggerPresent(claim) {
		return nativeEnterOutcome{kind: "claim", claim: claim}, nil
	}
	if text := object.Get("text"); nativeTriggerPresent(text) {
		return nativeEnterOutcome{kind: "text", text: text.String()}, nil
	}
	if insert := object.Get("insert"); nativeTriggerPresent(insert) {
		reference, err := nativeTriggerReference(insert)
		if err != nil {
			return nativeEnterOutcome{}, fmt.Errorf("source %q: %w", source.name, err)
		}
		return nativeEnterOutcome{kind: "insert", reference: &reference}, nil
	}
	return nativeEnterOutcome{}, fmt.Errorf("source %q returned an invalid enter outcome", source.name)
}
