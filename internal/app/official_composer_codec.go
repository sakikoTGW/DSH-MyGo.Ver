package app

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"

	"dsh-mygo/internal/core/workspace"
	"dsh-mygo/internal/plugins/nativeplugin"
	"github.com/dop251/goja"
)

type composerCodecResult struct {
	index int
	text  string
	err   error
}

// serializeComposerDraft consumes one owned draft snapshot, never the live
// document. Plugin references require their current source's codec; failure or
// cancellation returns no prompt. The caller trims the resolved prompt and
// clears only the captured semantic revision after send acceptance.
func (a *desktop) serializeComposerDraft(ctx context.Context, snapshot workspace.DraftSnapshot) (string, error) {
	return serializeComposerDraft(ctx, snapshot, a.nativePlugins.InputTriggers)
}

func serializeComposerDraft(ctx context.Context, snapshot workspace.DraftSnapshot, service *nativeInputTriggersService) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	references := slices.Clone(snapshot.References)
	runes := []rune(snapshot.Text)
	texts := make([]string, len(references))
	owners := make([]*nativeInputTriggerSource, len(references))
	cursor := 0
	for index, occurrence := range references {
		start, length := occurrence.Offset, occurrence.Length
		if start < cursor || start > len(runes) || length <= 0 || length > len(runes)-start {
			return "", fmt.Errorf("composer reference %d has an invalid text span", index)
		}
		ref := composerReference{
			Kind: occurrence.Kind, ID: occurrence.ID, Title: occurrence.Title,
			Source: occurrence.Source, ClipboardText: occurrence.ClipboardText,
		}
		if ref.ID == "" || string(runes[start:start+length]) != composerReferenceDraftText(ref) {
			return "", fmt.Errorf("composer reference %d does not match its clipboard projection", index)
		}
		// A claimed command chip contributes its token text; the claim owns the
		// line, so the ordinary prompt serialization never sees it as a model
		// reference.
		if ref.Kind == composerReferenceCommand {
			texts[index] = ref.ClipboardText
			cursor = start + length
			continue
		}
		if ref.Source == "" {
			switch ref.Kind {
			case composerReferenceSession, composerReferenceFile, composerReferenceFolder:
				texts[index] = composerReferenceMention(ref)
			default:
				return "", fmt.Errorf("composer reference %d has unsupported appearance %q", index, ref.Kind)
			}
		} else {
			owners[index] = service.referenceOwner(ref.Source)
			if owners[index] == nil || owners[index].codec == nil {
				return "", fmt.Errorf("no serializer for reference source %q", ref.Source)
			}
		}
		cursor = start + length
	}
	attempt, cancel := context.WithCancel(ctx)
	defer cancel()
	settled := make(chan composerCodecResult, len(references))
	pending := 0
	for index, source := range owners {
		if source == nil {
			continue
		}
		pending++
		go func(index int, source *nativeInputTriggerSource, ref string) {
			text, err := source.serializeReference(attempt, ref)
			settled <- composerCodecResult{index: index, text: text, err: err}
		}(index, source, references[index].ID)
	}
	for range pending {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case result := <-settled:
			if result.err != nil {
				return "", result.err
			}
			texts[result.index] = result.text
		}
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	var out strings.Builder
	cursor = 0
	for index, occurrence := range references {
		out.WriteString(string(runes[cursor:occurrence.Offset]))
		out.WriteString(texts[index])
		cursor = occurrence.Offset + occurrence.Length
	}
	out.WriteString(string(runes[cursor:]))
	return out.String(), nil
}

// referenceOwner uses registration order, as the official source-name lookup
// does. Callers retain that registration across awaits, including replacement.
func (s *nativeInputTriggersService) referenceOwner(name string) *nativeInputTriggerSource {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, source := range s.sources {
		if source.active && source.name == name {
			return source
		}
	}
	return nil
}

func (s *nativeInputTriggerSource) serializeReference(ctx context.Context, ref string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if s.codec == nil || !s.current() {
		return "", fmt.Errorf("no serializer for reference source %q", s.name)
	}
	signal := nativeplugin.NewLifetimeSignal()
	stopAbort := context.AfterFunc(ctx, func() { signal.Abort(ctx.Err().Error()) })
	defer func() {
		stopAbort()
		if err := ctx.Err(); err != nil {
			signal.Abort(err.Error())
		} else {
			signal.Abort(nil)
		}
	}()
	result := make(chan composerCodecResult, 1)
	var once sync.Once
	complete := func(text string, err error) {
		once.Do(func() { result <- composerCodecResult{text: text, err: err} })
	}
	err := s.binding.Call(func() {
		if !s.current() {
			complete("", fmt.Errorf("reference source %q was disposed", s.name))
			return
		}
		vm := s.binding.VM()
		settle := func(value goja.Value) {
			if nativeTriggerPresent(value) {
				if text, ok := value.Export().(string); ok {
					complete(text, nil)
					return
				}
			}
			complete("", fmt.Errorf("reference source %q serializer must resolve to a string", s.name))
		}
		value, err := s.codec.serialize(s.codec.object, vm.ToValue(ref), vm.ToValue(signal.BindNativeService(s.binding)))
		if err != nil {
			complete("", fmt.Errorf("reference source %q serialization failed: %w", s.name, err))
			return
		}
		if object, ok := value.(*goja.Object); ok {
			if then, ok := goja.AssertFunction(object.Get("then")); ok {
				_, err := then(object, vm.ToValue(func(call goja.FunctionCall) goja.Value {
					settle(call.Argument(0))
					return goja.Undefined()
				}), vm.ToValue(func(call goja.FunctionCall) goja.Value {
					complete("", fmt.Errorf("reference source %q serialization failed: %s", s.name, call.Argument(0).String()))
					return goja.Undefined()
				}))
				if err != nil {
					complete("", fmt.Errorf("reference source %q serialization failed: %w", s.name, err))
				}
				return
			}
		}
		settle(value)
	})
	if err != nil {
		complete("", err)
	}
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case <-s.disposed:
		return "", fmt.Errorf("reference source %q was disposed", s.name)
	case outcome := <-result:
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if !s.current() {
			return "", fmt.Errorf("reference source %q was disposed", s.name)
		}
		return outcome.text, outcome.err
	}
}

// nativeTriggerReference reads fields on the VM lane. The insert's clipboard
// projection is authoritative; a source codec may expose a different projection
// for its own callers and is consulted separately for model serialization.
func nativeTriggerReference(value goja.Value) (composerReference, error) {
	object, ok := value.(*goja.Object)
	if !ok {
		return composerReference{}, fmt.Errorf("input trigger insert requires a reference object")
	}
	ref := composerReference{Kind: composerReferenceSession}
	for _, field := range []struct {
		name   string
		target *string
	}{
		{"source", &ref.Source}, {"ref", &ref.ID}, {"label", &ref.Title}, {"clipboardText", &ref.ClipboardText},
	} {
		value := object.Get(field.name)
		if !nativeTriggerPresent(value) {
			return composerReference{}, fmt.Errorf("input trigger reference requires string %q", field.name)
		}
		text, ok := value.Export().(string)
		if !ok {
			return composerReference{}, fmt.Errorf("input trigger reference requires string %q", field.name)
		}
		*field.target = text
	}
	if ref.Source == "" || ref.ID == "" || ref.ClipboardText == "" {
		return composerReference{}, fmt.Errorf("input trigger reference requires source, ref, and clipboard text")
	}
	if appearance := object.Get("appearance"); nativeTriggerPresent(appearance) {
		kind, ok := appearance.Export().(string)
		if !ok || kind != composerReferenceSession && kind != composerReferenceFile && kind != composerReferenceFolder {
			return composerReference{}, fmt.Errorf("input trigger reference has unsupported appearance")
		}
		ref.Kind = kind
	}
	return ref, nil
}
