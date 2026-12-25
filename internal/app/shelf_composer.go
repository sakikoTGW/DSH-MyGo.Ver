package app

import (
	"errors"
	"strings"

	"dsh-mygo/internal/features/conversation/attachmentdrop"
	"dsh-mygo/internal/features/shelf"
	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui/richtext"
)

type shelfDestination struct {
	client        *dsh.Client
	path, session string
	revision      uint64
}

func (a *desktop) shelfDestination() shelfDestination {
	return shelfDestination{a.client, a.project.Path, a.sessionID, a.selectRevision}
}

func (a *desktop) shelfDestinationMatches(target shelfDestination) bool {
	return a.shelfDestination() == target
}

func (a *desktop) shelfCanInsert() bool {
	return a.client != nil && a.project.Path != "" && !a.connecting && !a.opening &&
		!a.readOnlySession && !a.composerLocked() && !a.composerComposing &&
		!a.sending[a.sessionID] && !a.sendAfterOpen && a.selectionAfterOpen == nil &&
		a.pending[a.sessionID] == nil && !a.account.loginOpen && !a.account.signOutOpen &&
		!a.archivedSessions[a.sessionID]
}

func (s *shelfController) writeDraft(items shelf.Collection, intent shelfIntent) {
	a := s.app
	if !a.shelfCanInsert() {
		s.fail(errors.New(s.tr("请先切到可编辑的对话", "Choose an editable conversation first")))
		return
	}
	path, id := intent.path, intent.session
	if path == "" {
		path, id = a.project.Path, a.sessionID
	}
	if err := s.checkSessions(items, path, id); err != nil {
		s.fail(err)
		return
	}
	parts, err := shelf.Compose(shelf.Request{Items: items, Instruction: intent.instruction, Quote: intent.quote, English: s.english()})
	if err != nil {
		s.fail(err)
		return
	}

	// Keep the native image upload/inline-image rules. Never synthesize
	// attachment receipts or submit a turn from a drag-and-drop callback.
	var images []string
	var insert richtext.Text
	for _, p := range parts {
		if p.Ref == nil {
			insert = insert.Append(p.Text, richtext.Attributes{})
			continue
		}
		v := *p.Ref
		if v.Kind == shelf.Session {
			ref := composerReference{Kind: composerReferenceSession, ID: v.Origin.Session, Title: v.Text}
			insert = insert.Append(string(richtext.ObjectReplacement), a.composerReferenceAttributes(ref))
			continue
		}
		path := s.files.path(v)
		if path == "" || hasMentionControlRune(path) {
			s.fail(shelf.ErrPath)
			return
		}
		if v.Kind == shelf.Image && attachmentdrop.IsImageMediaType(attachmentdrop.MediaTypeForName(path)) {
			images = append(images, path)
			if intent.quote || intent.instruction != "" {
				insert = insert.Append(v.Title(), richtext.Attributes{})
			}
			continue
		}
		if v.Asset != "" && !v.Saved() && !s.book.KeepAll {
			s.fail(errors.New(s.tr("请先固定附件，以便下次打开草稿时仍可引用", "Pin this attachment before referencing it in a saved draft")))
			return
		}
		ref := composerLocalFileReference(path, v.Kind == shelf.Folder)
		insert = insert.Append(string(richtext.ObjectReplacement), a.composerReferenceAttributes(ref))
	}

	if id != "" && a.archivedSessions[id] {
		s.fail(errors.New(s.tr("无法写入已归档的对话", "This conversation is archived")))
		return
	}
	apply := func() {
		if !a.shelfCanInsert() || a.project.Path != path || id != "" && a.sessionID != id ||
			a.composerState != nil && a.composerState.owner.path != "" && a.composerState.owner != (composerDraftKey{a.project.Path, a.sessionID}) {
			s.fail(errors.New(s.tr("目标对话已变化，未写入草稿", "Destination changed. Draft left untouched.")))
			return
		}
		if err := s.checkSessions(items, a.project.Path, a.sessionID); err != nil {
			s.fail(err)
			return
		}
		a.showConversationPage()
		if strings.TrimSpace(insert.String()) != "" {
			a.insertShelfContent(insert)
		}
		if len(images) > 0 {
			a.addComposerFiles(nil, images)
		}
		a.focusInput = true
		if intent.question != "" && s.question == intent.question {
			s.question = ""
		}
		s.report(s.tr("已放入草稿，确认后再发送", "Draft ready for review"), false)
		s.focusConversation()
	}
	// A new conversation only needs a real session before staging images.
	// A sidebar drop explicitly chooses a target; the session-navigation
	// transaction discards stale callbacks if another navigation wins.
	if path != a.project.Path || id != a.sessionID || id == "" && len(images) > 0 {
		a.openSessionTargetWithPreset(path, id, "", apply, func(message string) { s.fail(errors.New(message)) }, nil)
		return
	}
	apply()
}

// Inserting several excerpts with their chips is a single undoable edit.
// Keep any selected draft text intact, as the desktop's file drop does.
func (a *desktop) insertShelfContent(content richtext.Text) {
	doc := a.composerDraftDocument()
	doc.Edit(func(edit *richtext.Edit) {
		anchor, caret := edit.Selection()
		at := max(anchor, caret)
		text := []rune(edit.Text().String())
		if at > 0 && !composerWhitespace(text[at-1]) {
			content = content.Insert(0, richtext.NewText("\n\n"))
		}
		if at < len(text) && !composerWhitespace(text[at]) {
			content = content.Append("\n\n", richtext.Attributes{})
		}
		edit.Replace(at, at, content)
		edit.Select(at+content.Len(), at+content.Len())
	})
	a.syncComposerDraftFromDocument()
	a.composerDraftChanged()
	a.prepareDraftSession()
}
