package app

import "dsh-mygo/internal/core/workspace"

// Clear only the semantic revision the Host accepted. Display text alone loses
// reference identity; serialized prompt text alone loses the display revision.
// A committed clear cuts undo history (editor/runtime.ts:430-439,507-509).
func (a *desktop) clearAcceptedComposerDraft(displaySnapshot, promptSnapshot string) bool {
	if a.draft != displaySnapshot || a.composerPromptText() != promptSnapshot {
		return false
	}
	a.setComposerDraftText("")
	return true
}

// clearAcceptedComposerSnapshot applies the same acceptance rule to drafts that
// include source-owned references whose model serialization is asynchronous.
func (a *desktop) clearAcceptedComposerSnapshot(expected workspace.DraftSnapshot) bool {
	if !composerSnapshotsEqual(a.composerDraftSnapshot(), expected) {
		return false
	}
	a.setComposerDraftText("")
	return true
}
