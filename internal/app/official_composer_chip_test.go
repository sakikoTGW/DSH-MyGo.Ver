package app

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui/richtext"
)

// newComposerChipFixture is a desktop whose draft holds one reference chip and
// a trailing space, the state a pick from the @ menu leaves behind.
func newComposerChipFixture(t *testing.T) *desktop {
	t.Helper()
	a := &desktop{}
	a.insertComposerReference(composerReference{Kind: composerReferenceSession, ID: "session-child", Title: "子任务 A"})
	a.insertComposerDraftText(" ")
	return a
}

// TestComposerReferenceInsertShowsChipAndKeepsDraftText pins the pick's visible
// result: the document holds one attachment atom, while the draft text the
// store, the trigger menu and the send control read is the plain mention, as a
// text area would have held it.
func TestComposerReferenceInsertShowsChipAndKeepsDraftText(t *testing.T) {
	a := newComposerChipFixture(t)
	if got, want := a.draft, "@子任务 A "; got != want {
		t.Fatalf("draft = %q, want %q", got, want)
	}
	text := a.composerDraftDocument().Text()
	attachments := 0
	for _, paragraph := range text.Paragraphs() {
		for _, run := range paragraph.Runs {
			if _, ok := attachmentReference(run.Attributes.Attachment); ok {
				attachments++
				if got, want := run.Attributes.Attachment.Name, "子任务 A"; got != want {
					t.Fatalf("chip name = %q, want %q", got, want)
				}
				if got, want := run.Attributes.Attachment.URL, "dsh-session:InNlc3Npb24tY2hpbGQi"; got != want {
					t.Fatalf("chip URL = %q, want %q", got, want)
				}
			}
		}
	}
	if attachments != 1 {
		t.Fatalf("draft holds %d reference atoms, want 1", attachments)
	}
	refs := a.composerDraftReferences()
	if len(refs) != 1 || refs[0].ID != "session-child" || refs[0].Title != "子任务 A" {
		t.Fatalf("draft references = %+v, want the child session", refs)
	}
}

// TestComposerReferenceSendSerializesCanonicalMention pins what the model
// reads: the prompt carries the official canonical mention, not the chip's
// plain label and not an empty string.
func TestComposerReferenceSendSerializesCanonicalMention(t *testing.T) {
	a := newComposerChipFixture(t)
	a.insertComposerDraftText("请看看")
	if got, want := a.composerPromptText(), "@[子任务 A](dsh-session:InNlc3Npb24tY2hpbGQi) 请看看"; got != want {
		t.Fatalf("prompt = %q, want %q", got, want)
	}
	// PlainText is what a naive send would carry: it drops the atom, which is
	// exactly why the send path uses composerPromptText.
	if plain := a.composerDraftDocument().Text().PlainText(); strings.Contains(plain, "子任务 A") {
		t.Fatalf("PlainText kept the mention (%q); the send path must not rely on it", plain)
	}
}

// TestComposerReferenceDeleteLeavesNoResidue deletes the atom first and then
// the settling space; neither a replacement character nor the title may remain.
func TestComposerReferenceDeleteLeavesNoResidue(t *testing.T) {
	a := newComposerChipFixture(t)
	doc := a.composerDraftDocument()
	// The atom is one character in the document, whatever its label length.
	doc.Edit(func(edit *richtext.Edit) {
		edit.ReplaceString(0, 1, "", richtext.Attributes{})
	})
	a.syncComposerDraftFromDocument()
	if got, want := a.draft, " "; got != want {
		t.Fatalf("draft after deleting the chip = %q, want %q", got, want)
	}
	doc = a.composerDraftDocument()
	doc.Edit(func(edit *richtext.Edit) {
		edit.ReplaceString(0, 1, "", richtext.Attributes{})
	})
	a.syncComposerDraftFromDocument()
	if a.draft != "" {
		t.Fatalf("draft after deleting the space = %q, want empty", a.draft)
	}
	if strings.ContainsRune(a.draft, richtext.ObjectReplacement) {
		t.Fatalf("draft kept the object replacement character: %q", a.draft)
	}
	if refs := a.composerDraftReferences(); len(refs) != 0 {
		t.Fatalf("draft still lists %d references", len(refs))
	}
}

// TestComposerReferenceLeavesPlainTextAlone pins that ordinary typing keeps
// working next to a chip and that no attachment is invented from text.
func TestComposerReferenceLeavesPlainTextAlone(t *testing.T) {
	a := newComposerChipFixture(t)
	a.insertComposerDraftText("接着写")
	if got, want := a.draft, "@子任务 A 接着写"; got != want {
		t.Fatalf("draft = %q, want %q", got, want)
	}
	if refs := a.composerDraftReferences(); len(refs) != 1 {
		t.Fatalf("typing changed the reference count to %d", len(refs))
	}
	if got, want := a.composerPromptText(), "@[子任务 A](dsh-session:InNlc3Npb24tY2hpbGQi) 接着写"; got != want {
		t.Fatalf("prompt = %q, want %q", got, want)
	}
}

// TestComposerReferenceClearAfterSendDoesNotHang pins the send-success path: a
// draft holding a reference atom must clear as one edit, not stall the frame.
func TestComposerReferenceClearAfterSendDoesNotHang(t *testing.T) {
	a := newComposerChipFixture(t)
	a.insertComposerDraftText("正文")
	a.clearComposerDraft()
	if a.draft != "" {
		t.Fatalf("draft after clearing = %q, want empty", a.draft)
	}
	if refs := a.composerDraftReferences(); len(refs) != 0 {
		t.Fatalf("cleared draft still lists %d references", len(refs))
	}
	if a.composerPromptText() != "" {
		t.Fatalf("cleared draft still produces a prompt: %q", a.composerPromptText())
	}
}

// TestComposerReferenceMentionFallsBackToID pins the official displayTitle ??
// label fallback for a session without a title.
func TestComposerReferenceMentionFallsBackToID(t *testing.T) {
	if got, want := composerReferenceMention(composerReference{Kind: composerReferenceSession, ID: "session-x"}), "@[session-x](dsh-session:InNlc3Npb24teCI)"; got != want {
		t.Fatalf("mention = %q, want %q", got, want)
	}
}
