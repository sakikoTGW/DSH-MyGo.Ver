package app

import (
	"slices"
	"strings"
	"unicode/utf8"

	"dsh-mygo/internal/core/workspace"
	"github.com/egoist/mygo/ui/richtext"
)

type composerDraftKey struct{ path, session string }

func (a *desktop) appendComposerDraftParagraph(text string) {
	doc := a.composerDraftDocument()
	if strings.TrimSpace(a.draft) != "" {
		text = "\n\n" + text
	}
	end := doc.Text().Len()
	doc.SetSelection(end, end)
	a.insertComposerDraftText(text)
	a.composerDraftChanged()
	a.focusInput = true
}

func (a *desktop) createComposerSessionDraft(prompt string) {
	if a.client == nil || a.project.Path == "" {
		a.appendComposerDraftParagraph(prompt)
		return
	}
	if a.opening || !a.flushDraft() {
		return
	}
	a.selectionAfterOpen = func() { a.appendComposerDraftParagraph(prompt) }
	a.newSession()
}

func composerSnapshotsEqual(a, b workspace.DraftSnapshot) bool {
	return a.Text == b.Text && slices.Equal(a.References, b.References)
}

func composerReferenceDraftText(ref composerReference) string {
	if ref.Source != "" {
		return ref.ClipboardText
	}
	if ref.Kind == composerReferenceFile || ref.Kind == composerReferenceFolder {
		return composerReferenceMention(ref)
	}
	return "@" + ref.Title
}

// Native persistence records rune spans in the clipboard projection, not labels
// searched back out of the string (upstream draft.ts and editor/runtime.ts).
func (a *desktop) composerDraftSnapshot() workspace.DraftSnapshot {
	text := a.composerDraftDocument().Text()
	var out strings.Builder
	var refs []workspace.DraftReference
	offset := 0
	for i, paragraph := range text.Paragraphs() {
		if i > 0 {
			out.WriteByte('\n')
			offset++
		}
		for _, run := range paragraph.Runs {
			if ref, ok := attachmentReference(run.Attributes.Attachment); ok && run.Text == string(richtext.ObjectReplacement) {
				projection := composerReferenceDraftText(ref)
				length := utf8.RuneCountInString(projection)
				refs = append(refs, workspace.DraftReference{Kind: ref.Kind, ID: ref.ID, Title: ref.Title, Offset: offset, Length: length, Source: ref.Source, ClipboardText: ref.ClipboardText})
				out.WriteString(projection)
				offset += length
			} else {
				out.WriteString(run.Text)
				offset += utf8.RuneCountInString(run.Text)
			}
		}
	}
	return workspace.DraftSnapshot{Text: out.String(), References: refs}
}

// Restore only explicit, matching occurrences. Plain @text stays ordinary text;
// an unsupported or damaged reference keeps its visible text instead of binding
// to another session with the same title.
func (a *desktop) restoreComposerDraft(snapshot workspace.DraftSnapshot) {
	runes := []rune(snapshot.Text)
	var text richtext.Text
	cursor := 0
	for _, occurrence := range snapshot.References {
		start, length := occurrence.Offset, occurrence.Length
		if start < cursor || length <= 0 || start > len(runes) || length > len(runes)-start {
			continue
		}
		ref := composerReference{Kind: occurrence.Kind, ID: occurrence.ID, Title: occurrence.Title, Source: occurrence.Source, ClipboardText: occurrence.ClipboardText}
		valid := ref.Kind == composerReferenceSession || ref.Kind == composerReferenceFile || ref.Kind == composerReferenceFolder ||
			ref.Source != "" && (ref.Kind == "" || ref.Kind == composerReferenceCommand)
		if ref.ID == "" || !valid {
			continue
		}
		if string(runes[start:start+length]) != composerReferenceDraftText(ref) {
			continue
		}
		text = text.Append(string(runes[cursor:start]), richtext.Attributes{})
		text = text.Append(string(richtext.ObjectReplacement), a.composerReferenceAttributes(ref))
		cursor = start + length
	}
	text = text.Append(string(runes[cursor:]), richtext.Attributes{})
	state := a.composerDraftState()
	state.doc.SetText(text)
	state.syncedText = state.doc.Text()
	state.synced, a.draft = snapshot.Text, snapshot.Text
}

func (a *desktop) restoreProjectComposerDraft(project workspace.Project) {
	state := a.composerDraftState()
	state.owner = composerDraftKey{project.Path, project.SessionID}
	snapshot := project.ComposerDraft(project.SessionID)
	a.restoreComposerDraft(snapshot)
	state.saved, a.savedDraft = snapshot, snapshot.Text
	state.bySession[state.owner] = snapshot
}

// Select a draft only after the Host opens its session. First-session creation
// carries an unassigned draft; opening an existing session restores its own.
func (a *desktop) activateComposerSession(id string, create bool) bool {
	state := a.composerDraftState()
	target := composerDraftKey{a.project.Path, id}
	if state.owner == target {
		return true
	}
	if !a.flushDraft() {
		return false
	}
	previous := state.owner
	snapshot, found := state.bySession[target]
	if !found && a.store != nil {
		for _, project := range a.store.Snapshot().Projects {
			if project.Path == target.path {
				snapshot = project.ComposerDraft(id)
				break
			}
		}
	}
	if create && previous.path == target.path && previous.session == "" {
		carried := state.bySession[previous]
		if a.store != nil && target.path != "" && !composerSnapshotsEqual(snapshot, carried) {
			if err := a.store.SetComposerDraft(target.path, target.session, carried); err != nil {
				a.notice = "保存草稿失败：" + err.Error()
				return false
			}
		}
		snapshot = carried
	}
	state.owner = target
	a.restoreComposerDraft(snapshot)
	state.saved, a.savedDraft = snapshot, snapshot.Text
	state.bySession[target] = snapshot
	a.composerDraftChanged()
	return true
}

// A send may settle after switching sessions or workspaces. Compare the entire
// semantic snapshot before clearing its saved draft, including same-label refs.
func (a *desktop) clearStoredComposerDraft(path, id string, expected workspace.DraftSnapshot) {
	state := a.composerDraftState()
	key := composerDraftKey{path, id}
	if cached, ok := state.bySession[key]; ok && !composerSnapshotsEqual(cached, expected) {
		return
	}
	if a.store != nil {
		cleared, err := a.store.ClearComposerDraft(path, id, expected)
		if err != nil {
			a.notice = "保存草稿失败：" + err.Error()
			return
		}
		if !cleared {
			return
		}
	}
	state.bySession[key] = workspace.DraftSnapshot{}
}
