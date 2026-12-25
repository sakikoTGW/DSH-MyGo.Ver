package app

import (
	"strings"
	"unicode/utf8"

	"dsh-mygo/internal/core/workspace"
	"dsh-mygo/internal/host/dsh"
)

type submittedCommandAttachment struct {
	item     *composerAttachment
	revision uint64
}

// A command's display/editor snapshot is independent of its canonical wire line.
// The result crosses to the UI through completed; both mounted windows and
// native headless frames use the same settlement below.
type hostCommandSubmission struct {
	owner       composerDraftKey
	client      *dsh.Client
	draft       workspace.DraftSnapshot
	attachments []submittedCommandAttachment
	completed   chan hostCommandSettlement
}

type hostCommandSettlement struct {
	notice   string
	accepted bool
}

func (a *desktop) captureHostCommandSubmission() (*hostCommandSubmission, []dsh.AttachmentRef) {
	submission := &hostCommandSubmission{
		owner:     composerDraftKey{a.project.Path, a.sessionID},
		client:    a.client,
		draft:     a.composerDraftSnapshot(),
		completed: make(chan hostCommandSettlement, 1),
	}
	var attachments []dsh.AttachmentRef
	for _, item := range a.composerAttachmentList() {
		if item.Uploading || item.Err != "" {
			continue
		}
		var attachment dsh.AttachmentRef
		if item.InlineImage != nil {
			attachment = *item.InlineImage
		} else if item.ReceiptID != "" {
			attachment = dsh.AttachmentRef{Type: "file", ReceiptID: item.ReceiptID}
		} else {
			continue
		}
		attachments = append(attachments, attachment)
		submission.attachments = append(submission.attachments, submittedCommandAttachment{item, item.uploadRevision})
	}
	return submission, attachments
}

// retainCommandDraftSuffix removes only an unchanged semantic prefix. A new
// replacement, including a same-label reference with a different identity,
// stays editable. Reference offsets are runes in the display projection.
func retainCommandDraftSuffix(current, submitted workspace.DraftSnapshot) (workspace.DraftSnapshot, bool) {
	if composerSnapshotsEqual(current, submitted) {
		return workspace.DraftSnapshot{}, true
	}
	if submitted.Text == "" || !strings.HasPrefix(current.Text, submitted.Text) {
		return current, false
	}
	boundary := utf8.RuneCountInString(submitted.Text)
	var prefix, suffix []workspace.DraftReference
	for _, ref := range current.References {
		if ref.Offset < boundary {
			if ref.Offset+ref.Length > boundary {
				return current, false
			}
			prefix = append(prefix, ref)
		} else {
			ref.Offset -= boundary
			suffix = append(suffix, ref)
		}
	}
	if !composerSnapshotsEqual(workspace.DraftSnapshot{Text: submitted.Text, References: prefix}, submitted) {
		return current, false
	}
	return workspace.DraftSnapshot{Text: current.Text[len(submitted.Text):], References: suffix}, true
}

func (a *desktop) releaseCommandAttachments(submission *hostCommandSubmission) {
	submitted := make(map[*composerAttachment]uint64, len(submission.attachments))
	for _, attachment := range submission.attachments {
		submitted[attachment.item] = attachment.revision
	}
	items := a.composerFiles[submission.owner.session]
	kept := items[:0]
	for _, item := range items {
		if revision, ok := submitted[item]; ok && revision == item.uploadRevision {
			item.cancelComposerUpload()
		} else {
			kept = append(kept, item)
		}
	}
	if len(kept) == 0 {
		delete(a.composerFiles, submission.owner.session)
	} else {
		a.composerFiles[submission.owner.session] = kept
	}
}

func (a *desktop) acceptStoredCommandDraft(submission *hostCommandSubmission) {
	state := a.composerDraftState()
	current, found := state.bySession[submission.owner]
	if !found {
		return
	}
	remainder, changed := retainCommandDraftSuffix(current, submission.draft)
	if !changed {
		return
	}
	if a.store != nil {
		for _, project := range a.store.Snapshot().Projects {
			if project.Path != submission.owner.path {
				continue
			}
			if !composerSnapshotsEqual(project.ComposerDraft(submission.owner.session), current) {
				return
			}
			if err := a.store.SetComposerDraft(submission.owner.path, submission.owner.session, remainder); err != nil {
				a.notice = "保存草稿失败：" + err.Error()
				return
			}
			break
		}
	}
	state.bySession[submission.owner] = remainder
}

func (a *desktop) completeHostCommandSubmission(submission *hostCommandSubmission, result hostCommandSettlement, submittedDraft bool) bool {
	// A replaced or disposed runtime no longer owns this editor transaction.
	if a.project.Path == submission.owner.path {
		if a.client != submission.client {
			return false
		}
	} else if runtime := a.runtimes[submission.owner.path]; runtime == nil || runtime.client != submission.client {
		return false
	}
	current := submission.owner == (composerDraftKey{a.project.Path, a.sessionID})
	if current {
		a.notice = result.notice
	}
	if !result.accepted {
		return false
	}
	a.releaseCommandAttachments(submission)
	if !submittedDraft {
		return false
	}
	if !current {
		a.acceptStoredCommandDraft(submission)
		return false
	}
	remainder, changed := retainCommandDraftSuffix(a.composerDraftSnapshot(), submission.draft)
	if !changed {
		// Keep a newer replacement and its selection, while cutting history
		// that could otherwise restore this accepted command underneath it.
		doc := a.composerDraftDocument()
		anchor, caret := doc.Selection()
		doc.SetText(doc.Text())
		doc.SetSelection(anchor, caret)
		return false
	}
	// restoreComposerDraft cuts undo/redo history; a later Undo cannot restore
	// submitted atoms or the command prefix (editor/runtime.ts:426-439,508-509).
	a.restoreComposerDraft(remainder)
	a.flushDraft()
	return true
}

func (a *desktop) settleHostCommandSubmission(menu *composerTriggerMenu) bool {
	if menu.submission == nil {
		return false
	}
	select {
	case result := <-menu.submission.completed:
		submission := menu.submission
		menu.submission = nil
		if a.completeHostCommandSubmission(submission, result, true) {
			menu.dismiss()
		}
		return true
	default:
	}
	return false
}
