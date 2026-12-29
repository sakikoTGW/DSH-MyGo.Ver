package app

import (
	"encoding/json"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

// inputDeliveryMode follows the busy-Enter preference only while a session is
// running. A child with an absent or unknown parent capability cannot steer.
func (a *desktop) inputDeliveryMode(accelerated bool) string {
	if !a.isRunning() || !a.canManageQueue() {
		return "queue"
	}
	preferred := "queue"
	if entry, ok := a.settingsNamespace("ui-conversation"); ok {
		var effective struct {
			BusyEnter string `json:"busyEnter"`
		}
		if json.Unmarshal(entry.Value, &effective) == nil && effective.BusyEnter == "steer" {
			preferred = "steer"
		}
	}
	if draft, ok := a.settings.drafts["ui-conversation"]["busyEnter"].(string); ok {
		preferred = "queue"
		if draft == "steer" {
			preferred = "steer"
		}
	}
	if accelerated {
		if preferred == "queue" {
			return "steer"
		}
		return "queue"
	}
	return preferred
}

func (a *desktop) canManageQueue() bool {
	parentID := a.sessionMeta.ParentSession
	if parentID == "" {
		return true
	}
	if parent := a.sessionMetas[parentID]; parent != nil {
		for _, child := range parent.Subagents {
			if child.ID == a.sessionID {
				return child.Mode == "continuable"
			}
		}
	}
	return false
}

type composerGestureState struct {
	pending, accelerated, composing bool
	submitted                       composerTriggerOwner
	recall                          *composerPromptPosition
}

// composerSubmitGesture keeps the original two-key contract for callers that
// have no inline menu attached.
func composerSubmitGesture(input ui.Element) (submit, accelerated bool) {
	return composerKeyGesture(input, nil)
}

// composerMenuKey gives the open trigger menu the keys it owns: Up/Down move
// its highlight, Tab drills into a directory (otherwise settles), Enter settles,
// and Escape dismisses it (ui-input-trigger/src/client/controller.ts:255-313).
// The text-input and richtext key paths share one menu owner.
func composerMenuKey(menu *composerTriggerMenu, key ui.Key, mods ui.Modifiers) bool {
	if menu == nil || !menu.open {
		return false
	}
	if key == ui.KeyEnter && (mods == 0 || mods == ui.Cmd) || key == ui.KeyTab && mods == 0 {
		if menu.highlight >= 0 && menu.highlight < len(menu.items) && menu.items[menu.highlight].pending {
			return true
		}
		if menu.highlight < 0 || menu.highlight >= len(menu.items) {
			for _, item := range menu.items {
				if item.pending {
					return true
				}
			}
		}
	}
	switch key {
	case ui.KeyUp:
		if mods == 0 {
			menu.moveHighlight(-1)
			return true
		}
	case ui.KeyDown:
		if mods == 0 {
			menu.moveHighlight(1)
			return true
		}
	case ui.KeyEscape:
		if mods == 0 {
			menu.dismiss()
			return true
		}
	case ui.KeyTab:
		if mods == ui.Shift {
			menu.dismiss()
			return true
		}
		if mods == 0 && menu.pickHighlighted() {
			menu.drill = menu.items[menu.pick].dir
			return true
		}
	case ui.KeyEnter:
		if (mods == 0 || mods == ui.Cmd) && menu.pickHighlighted() {
			return true
		}
	}
	return false
}

func composerMenuSubmitCommand(menu *composerTriggerMenu, accelerated bool) bool {
	if menu == nil || menu.submitCommand == nil {
		return false
	}
	menu.submitAccelerated = accelerated
	defer func() { menu.submitAccelerated = false }()
	return menu.submitCommand()
}

// composerKeyGesture owns the composer's Enter and the inline trigger menu's
// keys. MyGo's textarea consumes Enter before shortcut routing, so OnTextKey
// takes the chords before editing and queues the result for this frame.
// Shift+Enter keeps its native newline. While a trigger menu is open, Up/Down
// move its highlight, Tab drills a directory, Enter settles, and Escape
// dismisses it (ui-input-trigger/src/client/controller.ts:255-313).
func composerKeyGesture(input ui.Element, menu *composerTriggerMenu) (submit, accelerated bool) {
	state := ui.Local(input, "composer-submit-gesture", func() composerGestureState { return composerGestureState{} })
	input.OnTextKey(func(key ui.TextKey) bool {
		if state.composing {
			return false
		}
		if composerMenuKey(menu, key.Key, key.Mods) {
			return true
		}
		if key.Key == ui.KeyEnter && (key.Mods == 0 || key.Mods == ui.Cmd) && menu != nil && menu.submitCommand != nil {
			// The official Enter column adjudicates a leading Host command line
			// through commands/execute before the composer submits
			// (ui-commands/src/client/service.ts:321-368). A draft that is not a
			// Host command falls through to the normal send gesture.
			if composerMenuSubmitCommand(menu, key.Mods == ui.Cmd) {
				return true
			}
		}
		if key.Key != ui.KeyEnter || key.Mods != 0 && key.Mods != ui.Cmd {
			return false
		}
		state.pending, state.accelerated = true, key.Mods == ui.Cmd
		return true
	})
	accelerated = input.Shortcut(ui.Cmd, ui.KeyEnter)
	plain := input.Shortcut(0, ui.KeyEnter)
	submit = plain || accelerated || state.pending
	accelerated = accelerated || state.pending && state.accelerated
	state.pending, state.accelerated = false, false
	state.composing = input.Composing()
	if state.composing {
		return false, false
	}
	return submit, accelerated
}

// composerRichKey is composerKeyGesture's richtext form: richtext's
// EditorOptions.OnKey runs before the editor acts on a key, as OnTextKey does
// for a text input, and true keeps the key from the editor. The richtext
// composition callback supplies the recall guard through composerComposing.
func (a *desktop) composerRichKey(menu *composerTriggerMenu, state *composerGestureState, key ui.Key, mods ui.Modifiers) bool {
	if state == nil {
		return false
	}
	// A pending claimed-space strip belongs to the platform character that
	// follows that key; another key means it never came (an input method took
	// it), so it must not strip a later space.
	a.pendingComposerSpaceStrip = false
	if key == ui.KeyEnter && (mods == 0 || mods == ui.Cmd) && (a.composerComposing || a.sending[a.sessionID]) {
		return true
	}
	// The richtext editor pastes text itself and takes Cmd+V in its own key
	// handling (ui/richtext/input.go:376-386), before any window shortcut sees
	// the key: ask for the clipboard's file list here first, as InputBar's
	// onPaste does, so a file list never pastes as its text or vanishes.
	if key == ui.KeyV && mods == ui.Cmd && a.pasteComposerFiles(nil) {
		return true
	}
	if a.composerSpaceKey(key, mods) {
		return true
	}
	if composerMenuKey(menu, key, mods) {
		return true
	}
	if mods == 0 && (key == ui.KeyUp || key == ui.KeyDown) {
		return a.recallComposerPrompt(menu, state, key == ui.KeyUp)
	}
	if key != ui.KeyEnter || mods != 0 && mods != ui.Cmd {
		return false
	}
	if a.composerCommandHandled(menu, mods == ui.Cmd) {
		return true
	}
	// Bind the pending key to the live editor at keydown, not the previous
	// paint. A navigation or new edit before consumption must not be sent.
	state.submitted = a.richComposerMenuOwner(a.composerDraftDocument())
	state.pending, state.accelerated = true, mods == ui.Cmd
	return true
}

// InputBar and the editor both submit through the same command machine.
// Only slash drafts need the Host menu's revision-sensitive callback. For
// plain text the last input event can legitimately be newer than the menu.
func (a *desktop) composerCommandHandled(menu *composerTriggerMenu, accelerated bool) bool {
	doc := a.composerDraftDocument()
	if menu != nil && menu.owner.doc != nil && (menu.owner.doc != doc ||
		menu.owner.draft != (composerDraftKey{a.project.Path, a.sessionID})) {
		return true
	}
	if a.composerSubmissionLocked() || a.sending[a.sessionID] || a.submitNativeCommandClaim(accelerated) {
		return true
	}
	if _, _, slash := splitCommandLine(a.draft); slash && composerMenuSubmitCommand(menu, accelerated) {
		return true
	}
	return a.startNativeEnterAdjudication(accelerated)
}

// composerRichGesture reports the Enter composerRichKey queued, after the
// editor was built this frame, as composerKeyGesture reports a text input's.
func composerRichGesture(state *composerGestureState) (submit, accelerated bool) {
	if state == nil {
		return false, false
	}
	submit, accelerated = state.pending, state.pending && state.accelerated
	state.pending, state.accelerated = false, false
	return submit, accelerated
}

func (a *desktop) richComposerMenuOwner(doc *richtext.Document) composerTriggerOwner {
	return composerTriggerOwner{draft: composerDraftKey{a.project.Path, a.sessionID}, doc: doc, revision: doc.Version()}
}

func (a *desktop) bindRichComposerMenu(doc *richtext.Document, menu *composerTriggerMenu) {
	owner := a.richComposerMenuOwner(doc)
	if menu.owner != owner {
		preserveDrill := menu.open && menu.trigger == '@' && menu.drilled &&
			menu.owner.doc == doc && menu.owner.draft == owner.draft
		preserveHighlight := menu.open && menu.owner.doc == doc && menu.owner.draft == owner.draft
		items, highlight, trigger := menu.items, menu.highlight, menu.trigger
		nativeController := menu.nativeController
		if preserveHighlight {
			menu.nativeController = nil
		}
		menu.resetInteraction()
		menu.owner = owner
		menu.drilled = preserveDrill
		if preserveHighlight {
			// Queued picks never survive a document edit; only the source/index
			// highlight is carried into this revision's candidate settlement.
			menu.open, menu.items, menu.highlight, menu.trigger = true, items, highlight, trigger
			menu.nativeController = nativeController
		}
	}
}

// currentRichComposerMenu refuses queued work before it can use a restored
// document or a token span from an earlier revision. Offsets are document runes,
// so explicit reference atoms before the token still occupy exactly one rune.
func (a *desktop) currentRichComposerMenu(doc *richtext.Document, menu *composerTriggerMenu) bool {
	if menu.owner == a.richComposerMenuOwner(doc) && menu.open && menu.start >= 0 && menu.end >= menu.start && menu.end <= doc.Text().Len() {
		if menu.sticky {
			if menu.start == menu.end {
				return true
			}
		} else if hit, ok := detectInputTrigger(doc.Text().String(), menu.end); ok &&
			hit.trigger == menu.trigger && hit.start == menu.start && hit.end == menu.end && hit.query == menu.query && hit.quoted == menu.quoted {
			return true
		}
	}
	menu.resetInteraction()
	return false
}

// applyRichComposerMenuPick consumes pointer crumbs and row picks through the
// same owner check before the frame tracks candidates for the current draft.
func (a *desktop) applyRichComposerMenuPick(doc *richtext.Document, menu *composerTriggerMenu) bool {
	if menu.crumbPick == 0 && menu.pick < 0 {
		return false
	}
	if !a.currentRichComposerMenu(doc, menu) {
		return false
	}
	if menu.crumbPick != 0 {
		if a.applyRichComposerMentionCrumb(doc, menu) {
			menu.owner.revision = doc.Version()
			return true
		}
	}
	return a.applyRichComposerTriggerPick(menu)
}

// toggleRichCommandList is toggleCommandList's richtext form: the add control
// toggles the same list, anchored on the document's caret. It stays open until
// a row is picked, Escape dismisses it, or the composer loses its focus.
func (a *desktop) toggleRichCommandList(doc *richtext.Document, input ui.Element, menu *composerTriggerMenu) {
	a.bindRichComposerMenu(doc, menu)
	if menu.open && menu.sticky {
		menu.dismiss()
		return
	}
	_, caret := doc.Selection()
	items := a.composerTriggerItems(inputTriggerHit{trigger: '/'}, tokenAtLeading(doc.Text().String(), caret))
	if len(items) == 0 {
		return
	}
	menu.open, menu.sticky, menu.trigger, menu.start, menu.end, menu.query = true, true, '/', caret, caret, ""
	menu.items, menu.highlight = items, 0
	input.Focus()
}

// applyRichComposerTriggerPick is applyComposerTriggerPick's richtext form: the
// same claim/run/mention settlement, writing through the document (one step of
// undo) instead of a text input.
func (a *desktop) applyRichComposerTriggerPick(menu *composerTriggerMenu) (changed bool) {
	doc := a.composerDraftDocument()
	if !a.currentRichComposerMenu(doc, menu) {
		return false
	}
	index, drill := menu.pick, menu.drill
	menu.pick, menu.drill = -1, false
	if index < 0 || index >= len(menu.items) {
		return false
	}
	item := menu.items[index]
	if item.disabled || item.pending {
		return false
	}
	if a.pickNativeTrigger(item, menu, drill) {
		return true
	}
	menu.stopNativeTrigger()
	start, end := menu.start, menu.end
	drilledDirectory := menu.trigger == '@' && item.dir && drill
	menu.dismissed = triggerTokenKey(menu.trigger, menu.query, start, end)
	menu.open, menu.items, menu.highlight, menu.sticky = false, nil, 0, false
	if item.activate != nil {
		item.activate(a.nativeCommandSegment(start, end))
		return true
	}
	if drilledDirectory {
		menu.drilled = true
	} else {
		menu.clearMentionNavigation()
	}
	if item.claim != "" {
		a.replaceComposerDraftRange(start, end, item.claim)
		a.composerDraftChanged()
		return true
	}
	if item.run != nil {
		a.replaceComposerDraftRange(start, end, "")
		a.composerDraftChanged()
		item.run()
		return true
	}
	// Settling references inserts an atom and its separator in the same undo
	// step as token removal (ui-reference/src/client/index.ts:150-180). Only a
	// directory drill keeps the literal completion text and the open menu.
	var ref composerReference
	if item.sessionID != "" {
		ref = composerReference{Kind: composerReferenceSession, ID: item.sessionID, Title: item.name}
	} else if item.path != "" && !(item.dir && drill) {
		var ok bool
		ref, ok = item.localReference(a.project.Path)
		if !ok {
			return false
		}
	}
	if ref.ID != "" {
		doc := a.composerDraftDocument()
		inserted := richtext.NewText("").Append(string(richtext.ObjectReplacement), a.composerReferenceAttributes(ref)).
			Append(" ", richtext.Attributes{})
		doc.Edit(func(edit *richtext.Edit) {
			edit.Replace(start, end, inserted)
			edit.Select(start+inserted.Len(), start+inserted.Len())
		})
		a.syncComposerDraftFromDocument()
		a.composerDraftChanged()
		return true
	}
	if item.mention != "" {
		a.replaceComposerDraftRange(start, end, item.mention)
		a.composerDraftChanged()
		return true
	}
	text, ok := item.mentionText(menu.trigger == '@' && drill && menu.quoted)
	if !ok {
		text = ""
	}
	a.replaceComposerDraftRange(start, end, text)
	if drilledDirectory {
		// This accepted edit is the next hit of the same directory descent.
		menu.owner.revision = doc.Version()
	}
	a.composerDraftChanged()
	return true
}

// trackRichComposerTrigger is trackComposerTrigger's richtext form: the same
// live-token detection and menu state machine, reading the draft and its caret
// from the document instead of a text input's buffer. A draft change or command
// settlement requests another frame to repaint and remeasure.
//
// The trigger menu's file keeps the text-input form for the standalone
// composerSubmitGesture path; the two forms must change together.
func (a *desktop) trackRichComposerTrigger(doc *richtext.Document, input ui.Element, menu *composerTriggerMenu) (changed bool) {
	a.bindRichComposerMenu(doc, menu)
	// A claimed command line that no longer starts with its token has lost its
	// owner: drop it before the menu reads the draft.
	a.nativeComposerClaimActive()
	// A restored draft may carry a command chip; ask its source for the claim.
	a.restoreComposerCommandClaim()
	// Enter on a leading Host command line is adjudicated here, before the
	// draft reaches the send path: the official client's matchEnter claims or
	// executes it through commands/execute (service.ts:321-368).
	owner := menu.owner
	menu.submitCommand = func() bool {
		if menu.owner != owner || a.richComposerMenuOwner(a.composerDraftDocument()) != owner {
			// A key handler from the previous frame must not submit the new draft.
			menu.resetInteraction()
			return true
		}
		return a.submitHostCommandLine(input, menu)
	}
	if a.settleHostCommandEnterAttempt(doc, input, menu) {
		return true
	}
	beforeSettlement := a.composerDraftText()
	if a.settleHostCommandSubmission(menu) {
		if a.composerDraftText() != beforeSettlement {
			menu.dismissed = ""
		}
		a.focusInput = true
		return true
	}
	// A list opened by the add control has no draft token to track: it stays
	// open until a row is picked, Escape dismisses it, or the composer loses
	// the focus it took (the official menu closes when the pointer leaves).
	if menu.open && menu.sticky {
		if input.Focused() {
			menu.stickyFocused = true
			return false
		}
		if menu.stickyFocused {
			menu.dismiss()
		}
		return false
	}
	// Trigger spans use document rune offsets: expanding earlier atoms to
	// their clipboard mentions would shift the caret and replacement range.
	a.stripClaimedComposerSpace(doc)
	draft := a.typedRefDraft
	if doc != a.typedRefDoc || doc.Version() != a.typedRefVersion {
		draft = doc.Text().String()
	}
	if draft == "" || !input.Focused() {
		menu.stopNativeTrigger()
		if draft == "" {
			menu.dismissed = ""
		}
		menu.open, menu.items, menu.pick, menu.highlight = false, nil, -1, 0
		menu.clearMentionNavigation()
		return false
	}
	_, caret := doc.Selection()
	// Binding resets these fields whenever the draft or document revision
	// changes. Candidate items still refresh when a source replies.
	if version := doc.Version(); !menu.scanned || menu.scanCaret != caret || menu.scanVersion != version {
		menu.scanHit, menu.scanOK = detectInputTrigger(draft, caret)
		menu.scanCaret, menu.scanVersion, menu.scanned = caret, version, true
	}
	hit, ok := menu.scanHit, menu.scanOK
	if !ok {
		menu.stopNativeTrigger()
		menu.dismissed = ""
		menu.open, menu.items, menu.highlight = false, nil, 0
		menu.clearMentionNavigation()
		return false
	}
	if menu.dismissed == triggerTokenKey(hit.trigger, hit.query, hit.start, hit.end) {
		menu.stopNativeTrigger()
		menu.open, menu.items = false, nil
		return false
	}
	menu.dismissed = ""
	items := a.composerTriggerItems(hit, tokenAtLeading(draft, hit.start))
	items = a.nativeTriggerItems(menu, hit, tokenAtLeading(draft, hit.start), composerBuiltinTriggerSources(items, hit.trigger))
	crumbs := composerMentionBreadcrumbs(hit.query, menu.drilled)
	if menu.drilled && len(crumbs) > 0 {
		for i := range items {
			if items[i].path != "" {
				items[i].description = ""
			}
		}
	}
	if len(items) == 0 {
		menu.open, menu.items, menu.highlight = false, nil, 0
		menu.clearMentionNavigation()
		return false
	}
	menu.settleTriggerItems(hit, items)
	return false
}

// composerDraftChanged persists a draft change through the app's debounce. A
// headless test renders the composer without a window; the draft still lives in
// the desktop and no timer may reach a nil window.
func (a *desktop) composerDraftChanged() {
	if a.window != nil {
		a.scheduleDraft()
	}
}
