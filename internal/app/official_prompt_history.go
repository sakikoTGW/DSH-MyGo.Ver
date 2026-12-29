package app

import (
	"encoding/json"
	"strings"

	"dsh-mygo/internal/features/conversation/trajectory"
)

// A position belongs to an unedited recall in one session's document. Selection
// moves leave it valid; edits, undo and draft restoration change its revision.
type composerPromptPosition struct {
	owner composerTriggerOwner
	seq   int64
}

type composerLoadedPrompt struct {
	text           string
	newest, oldest int64
}

// loadedComposerPrompts mirrors ui-conversation/input/facade.ts:151-162. The
// durable events are oldest first; skipped events do not split repeated prompts.
func loadedComposerPrompts(events []trajectory.Event) []composerLoadedPrompt {
	var prompts []composerLoadedPrompt
	for i := len(events) - 1; i >= 0; i-- {
		event := events[i]
		if event.Type != "user/message" {
			continue
		}
		var message struct {
			Source struct {
				Kind string `json:"kind"`
			} `json:"source"`
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		}
		if json.Unmarshal(event.Data, &message) != nil || message.Source.Kind != "user" {
			continue
		}
		var joined strings.Builder
		for _, block := range message.Content {
			if block.Type == "text" {
				joined.WriteString(block.Text)
			}
		}
		text := joined.String()
		if strings.TrimFunc(text, composerWhitespace) == "" {
			continue
		}
		if last := len(prompts) - 1; last >= 0 && prompts[last].text == text {
			prompts[last].oldest = event.Seq
		} else {
			prompts = append(prompts, composerLoadedPrompt{text: text, newest: event.Seq, oldest: event.Seq})
		}
	}
	return prompts
}

// recallComposerPrompt reads the live loaded window, preserving its position by
// sequence range when another prompt or a duplicate arrives. Only an empty draft
// starts browsing; a still-unedited recall may continue in either direction.
func (a *desktop) recallComposerPrompt(menu *composerTriggerMenu, state *composerGestureState, older bool) bool {
	if a.composerComposing || state.composing || a.opening || a.readOnlySession || a.sending[a.sessionID] ||
		menu != nil && menu.submission != nil && menu.submission.owner == (composerDraftKey{a.project.Path, a.sessionID}) {
		return false
	}
	doc := a.composerDraftDocument()
	anchor, caret := doc.Selection()
	if anchor != caret || caret != doc.Text().Len() {
		return false
	}
	position := state.recall
	recalling := position != nil && position.owner == a.richComposerMenuOwner(doc)
	// Ordinary cursor movement in an edited draft should not decode the
	// entire loaded prompt history, nor should Down on an empty composer.
	if !recalling && (a.draft != "" || !older) {
		return false
	}
	prompts := loadedComposerPrompts(a.trajectoryLog.EventsOfType("user/message"))
	index := -1 // The empty draft immediately before the newest prompt.
	if recalling {
		for i, prompt := range prompts {
			if prompt.oldest <= position.seq && position.seq <= prompt.newest {
				index = i
				break
			}
		}
		if index < 0 {
			return false
		}
	}
	if older {
		index++
	} else {
		index--
	}
	if index < -1 || index >= len(prompts) {
		return false
	}
	text := ""
	if index >= 0 {
		text = prompts[index].text
	}
	// ReplaceString produces plain text in one undo step. Existing attachments
	// stay in their rail, and history text never infers reference atoms.
	a.replaceComposerDraftRange(0, doc.Text().Len(), text)
	if index < 0 {
		state.recall = nil
	} else {
		state.recall = &composerPromptPosition{owner: a.richComposerMenuOwner(doc), seq: prompts[index].newest}
	}
	a.composerDraftChanged()
	return true
}
