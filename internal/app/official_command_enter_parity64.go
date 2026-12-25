package app

import (
	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

// hostCommandEnterAttempt owns one Enter while the command directory settles.
// Continuation is permitted only for this editor revision and attachment rail.
type hostCommandEnterAttempt struct {
	submission  *hostCommandSubmission
	doc         *richtext.Document
	revision    uint64
	attachments []dsh.AttachmentRef
	accelerated bool
}

func (a *desktop) beginHostCommandEnterAttempt(menu *composerTriggerMenu) {
	if menu == nil {
		return
	}
	if a.commandEnter != nil && a.hostCommandEnterAttemptCurrent(a.commandEnter, menu.owner.doc) {
		return
	}
	submission, attachments := a.captureHostCommandSubmission()
	attempt := &hostCommandEnterAttempt{
		submission:  submission,
		doc:         menu.owner.doc,
		attachments: append([]dsh.AttachmentRef(nil), attachments...),
		accelerated: menu.submitAccelerated,
	}
	if attempt.doc != nil {
		attempt.revision = attempt.doc.Version()
	}
	a.commandEnter = attempt
}

func (a *desktop) hostCommandEnterAttemptCurrent(attempt *hostCommandEnterAttempt, doc *richtext.Document) bool {
	if attempt == nil || attempt.submission == nil || attempt.doc != doc ||
		attempt.submission.owner != (composerDraftKey{a.project.Path, a.sessionID}) || attempt.submission.client != a.client {
		return false
	}
	if doc != nil && doc.Version() != attempt.revision {
		return false
	}
	if !composerSnapshotsEqual(a.composerDraftSnapshot(), attempt.submission.draft) {
		return false
	}
	items := a.composerAttachmentList()
	if len(items) != len(attempt.submission.attachments) {
		return false
	}
	for i, submitted := range attempt.submission.attachments {
		item := items[i]
		if item != submitted.item || item.uploadRevision != submitted.revision || item.Uploading || item.Err != "" {
			return false
		}
	}
	current := a.readyComposerAttachments()
	if len(current) != len(attempt.attachments) {
		return false
	}
	for i := range current {
		if current[i] != attempt.attachments[i] {
			return false
		}
	}
	return true
}

// settleHostCommandEnterAttempt resumes the original Enter only after the real
// catalog settles. A failed read remains an error; a miss follows ordinary send.
func (a *desktop) settleHostCommandEnterAttempt(doc *richtext.Document, input ui.Element, menu *composerTriggerMenu) bool {
	attempt := a.commandEnter
	if attempt == nil {
		return false
	}
	if !a.hostCommandEnterAttemptCurrent(attempt, doc) {
		a.commandEnter = nil
		return false
	}
	_, failure, ready := a.hostCommandSnapshotState()
	if !ready && failure == "" {
		return false
	}
	a.commandEnter = nil
	if failure != "" {
		a.notice = failure
		return true
	}
	if !a.submitHostCommandLine(input, menu) {
		a.sendWithGesture(attempt.accelerated)
	}
	return true
}
