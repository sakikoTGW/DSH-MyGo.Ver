package app

import (
	"dsh-mygo/internal/core/workspace"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

// The desktop owns its live richtext document and per-session draft snapshots.
// draft is the clipboard projection; explicit reference spans retain identities
// for storage and canonical prompt serialization. App-written plain text and
// editor changes are reconciled against synced on the UI thread.
type composerDraft struct {
	doc *richtext.Document
	// synced is the plain text desktop.draft held when the document and the
	// field last agreed.
	synced string
	// The document owns immutable text snapshots. Selection, caret blinks
	// and streamed chat frames do not change the snapshot.
	syncedText richtext.Text
	owner      composerDraftKey
	saved      workspace.DraftSnapshot
	bySession  map[composerDraftKey]workspace.DraftSnapshot
	// height, textWidth, rootWidth and version are what the draft area was
	// last laid out at and for, and font is the editor's text font; the
	// composer asks for one more frame when a content, width or font change
	// makes a measurement from the editor's last layout stale. They are the UI
	// thread's.
	height, textWidth, rootWidth float32
	font                         ui.Font
	version                      uint64
}

func (a *desktop) composerDraftState() *composerDraft {
	if a.composerState == nil {
		a.composerState = &composerDraft{
			doc: richtext.NewDocument(richtext.NewText(a.draft)), synced: a.draft,
			owner:     composerDraftKey{a.project.Path, a.sessionID},
			saved:     workspace.DraftSnapshot{Text: a.savedDraft},
			bySession: make(map[composerDraftKey]workspace.DraftSnapshot),
		}
		a.composerState.syncedText = a.composerState.doc.Text()
	}
	return a.composerState
}

// composerDraftDocument returns the live draft document, first making
// desktop.draft and the document agree as described above.
func (a *desktop) composerDraftDocument() *richtext.Document {
	state := a.composerDraftState()
	if a.draft != state.synced {
		// The app wrote the draft (a project's saved draft, a creator prompt,
		// a send's clear): it takes the document, as a value a text area is
		// bound to would. SetText is not a step of undo and puts the caret at
		// the end, as restoring a draft does.
		a.setComposerDraftText(a.draft)
		return state.doc
	}
	// The plain view includes a reference atom as its plain mention, so the
	// draft keeps the characters a text area would have held.
	a.syncComposerDraftDocument(state)
	return state.doc
}

// composerDraftText returns the draft as the prompt text a send carries:
// richtext.Text.PlainText leaves out attachments, so a later chip contributes
// its mention text through the document to whatever the send builds.
func (a *desktop) composerDraftText() string {
	a.composerDraftDocument()
	return a.draft
}

// setComposerDraftText restores a draft the app owns, as a project switch or a
// creator prompt does: not a step of undo, caret at the end.
func (a *desktop) setComposerDraftText(text string) {
	state := a.composerDraftState()
	state.doc.SetText(richtext.NewText(text))
	state.syncedText = state.doc.Text()
	state.synced = text
	a.draft = text
}

// clearComposerDraft empties the draft after a command ran or a send settled.
// It is a step of undo like the text area's ReplaceText was, so undo brings the
// line back; an already empty draft is not a step.
func (a *desktop) clearComposerDraft() {
	state := a.composerDraftState()
	n := state.doc.Text().Len()
	if n > 0 {
		state.doc.Edit(func(edit *richtext.Edit) {
			edit.ReplaceString(0, n, "", richtext.Attributes{})
		})
	}
	a.syncComposerDraftDocument(state)
}

// replaceComposerDraftRange replaces the runes from start to end with text as
// one step of undo, as a trigger menu's pick does: the caret lands after text,
// as Element.ReplaceText leaves it, and desktop.draft mirrors the document at
// once.
func (a *desktop) replaceComposerDraftRange(start, end int, text string) {
	state := a.composerDraftState()
	state.doc.Edit(func(edit *richtext.Edit) {
		edit.ReplaceString(start, end, text, richtext.Attributes{})
	})
	a.syncComposerDraftDocument(state)
}

// insertComposerDraftText inserts text at the caret as one step of undo. The
// chip step inserts its attachment through composerDraftDocument instead,
// which needs the document but not a plain text form.
func (a *desktop) insertComposerDraftText(text string) {
	state := a.composerDraftState()
	state.doc.InsertText(text)
	a.syncComposerDraftDocument(state)
}

// syncComposerDraftFromDocument copies the document's plain text to
// desktop.draft, ready for the draft store, the send control and the trigger
// menu.
func (a *desktop) syncComposerDraftFromDocument() {
	a.syncComposerDraftDocument(a.composerDraftState())
}

func (a *desktop) syncComposerDraftDocument(state *composerDraft) {
	text := state.doc.Text()
	if !text.Same(state.syncedText) {
		state.syncedText = text
		state.synced = composerDraftPlainText(text)
	}
	a.draft = state.synced
}
