package app

import (
	"path/filepath"
	"reflect"
	"testing"

	"dsh-mygo/internal/core/workspace"
)

func composerPersistenceFixture(t *testing.T) (*desktop, string) {
	t.Helper()
	root := t.TempDir()
	statePath := filepath.Join(root, "state.json")
	store, err := workspace.Open(statePath)
	if err != nil {
		t.Fatal(err)
	}
	project, err := store.Select(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetSession(project.Path, "one"); err != nil {
		t.Fatal(err)
	}
	return &desktop{store: store, project: store.Snapshot().Projects[0], sessionID: "one"}, statePath
}

func TestComposerSessionDraftsKeepReferenceIdentity(t *testing.T) {
	a, statePath := composerPersistenceFixture(t)
	one := composerReference{Kind: composerReferenceSession, ID: "ref-one", Title: "同名"}
	two := composerReference{Kind: composerReferenceSession, ID: "ref-two", Title: "同名"}
	a.insertComposerReference(one)
	if !a.activateComposerSession("two", false) {
		t.Fatal(a.notice)
	}
	a.sessionID = "two"
	if a.composerDraftText() != "" {
		t.Fatal("new session inherited another session's draft")
	}
	a.insertComposerReference(two)
	if !a.activateComposerSession("one", false) {
		t.Fatal(a.notice)
	}
	a.sessionID = "one"
	if got := a.composerDraftReferences(); !reflect.DeepEqual(got, []composerReference{one}) {
		t.Fatalf("same visible text restored the wrong reference: %+v", got)
	}
	// Replace just the semantic identity while keeping exactly the same text.
	doc := a.composerDraftDocument()
	doc.SetSelection(0, doc.Text().Len())
	a.insertComposerReference(two)
	if !a.flushDraft() {
		t.Fatal(a.notice)
	}
	reopened, err := workspace.Open(statePath)
	if err != nil {
		t.Fatal(err)
	}
	restored := &desktop{store: reopened, runtimes: map[string]*projectRuntime{a.project.Path: {}}}
	restored.selectProject(a.project.Path)
	if got := restored.composerDraftReferences(); !reflect.DeepEqual(got, []composerReference{two}) {
		t.Fatalf("same-label replacement was not persisted: %+v", got)
	}
	// The restored chip is still a single editable atom.
	restored.composerDraftDocument().SetSelection(0, 1)
	restored.insertComposerDraftText("")
	if restored.composerDraftText() != "" || len(restored.composerDraftReferences()) != 0 {
		t.Fatal("delete left a hidden reference")
	}
	restored.composerDraftDocument().Undo()
	restored.syncComposerDraftFromDocument()
	if got := restored.composerDraftReferences(); !reflect.DeepEqual(got, []composerReference{two}) {
		t.Fatalf("undo lost restored identity: %+v", got)
	}
}

func TestComposerAcceptedSendClearsOnlyItsSessionSnapshot(t *testing.T) {
	a, _ := composerPersistenceFixture(t)
	one := composerReference{Kind: composerReferenceSession, ID: "ref-one", Title: "同名"}
	two := composerReference{Kind: composerReferenceSession, ID: "ref-two", Title: "同名"}
	a.insertComposerReference(one)
	sent := a.composerDraftSnapshot()
	if !a.activateComposerSession("two", false) {
		t.Fatal(a.notice)
	}
	a.sessionID = "two"
	a.insertComposerReference(two)
	if !a.flushDraft() {
		t.Fatal(a.notice)
	}
	a.clearStoredComposerDraft(a.project.Path, "one", sent)
	project := a.store.Snapshot().Projects[0]
	if project.ComposerDraft("one").Text != "" {
		t.Fatal("accepted hidden-session draft was not cleared")
	}
	if got := a.composerDraftReferences(); !reflect.DeepEqual(got, []composerReference{two}) {
		t.Fatalf("late acknowledgement touched selected draft: %+v", got)
	}
	if len(project.ComposerDraft("two").References) != 1 {
		t.Fatal("late acknowledgement erased the other stored draft")
	}
	// A late acknowledgement of an earlier identity cannot clear a new draft
	// whose display text happens to be identical.
	if !a.activateComposerSession("one", false) {
		t.Fatal(a.notice)
	}
	a.sessionID = "one"
	a.insertComposerReference(two)
	if !a.activateComposerSession("two", false) {
		t.Fatal(a.notice)
	}
	a.sessionID = "two"
	a.clearStoredComposerDraft(a.project.Path, "one", sent)
	if got := a.store.Snapshot().Projects[0].ComposerDraft("one"); len(got.References) != 1 || got.References[0].ID != two.ID {
		t.Fatalf("stale acknowledgement cleared a changed identity: %+v", got)
	}
}

func TestComposerRestoreDoesNotInferReferencesFromText(t *testing.T) {
	a := &desktop{}
	text := "🙂 @同名 @\"C:/literal path.txt\""
	a.restoreComposerDraft(workspace.DraftSnapshot{Text: text})
	if a.composerDraftText() != text || len(a.composerDraftReferences()) != 0 {
		t.Fatal("plain text was promoted to hidden references")
	}
	a.restoreComposerDraft(workspace.DraftSnapshot{Text: text, References: []workspace.DraftReference{{Kind: "session", ID: "wrong", Title: "不同名", Offset: 2, Length: 3}}})
	if a.composerDraftText() != text || len(a.composerDraftReferences()) != 0 {
		t.Fatal("mismatched occurrence changed visible text or created a reference")
	}
}

func TestComposerStructuredReferenceCodecFieldsSurviveRestart(t *testing.T) {
	a, statePath := composerPersistenceFixture(t)
	ref := composerReference{
		Kind: composerReferenceFolder, ID: "opaque-folder-id", Title: "Reference folder",
		Source: "compiled-source", ClipboardText: "@folder-copy",
	}
	a.insertComposerReference(ref)
	a.insertComposerDraftText(" ")
	if !a.flushDraft() {
		t.Fatal(a.notice)
	}
	reopened, err := workspace.Open(statePath)
	if err != nil {
		t.Fatal(err)
	}
	restored := &desktop{store: reopened, runtimes: map[string]*projectRuntime{a.project.Path: {}}}
	restored.selectProject(a.project.Path)
	if got := restored.composerDraftReferences(); !reflect.DeepEqual(got, []composerReference{ref}) {
		t.Fatalf("structured reference changed after restart: %+v", got)
	}
	if got := restored.composerPromptText(); got != "@folder-copy " {
		t.Fatalf("structured reference clipboard projection=%q", got)
	}
}

func TestComposerSemanticDraftSurvivesProjectRestart(t *testing.T) {
	root := t.TempDir()
	statePath := filepath.Join(root, "workspace.json")
	store, err := workspace.Open(statePath)
	if err != nil {
		t.Fatal(err)
	}
	project, err := store.Select(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetSession(project.Path, "draft-owner"); err != nil {
		t.Fatal(err)
	}
	project = store.Snapshot().Projects[0]
	a := &desktop{store: store, project: project, sessionID: "draft-owner"}
	a.setComposerDraftText("🙂 同名文字 @同名\n")
	refs := []composerReference{
		{Kind: composerReferenceSession, ID: "session-A", Title: "同名"},
		composerLocalFileReference(filepath.Join(root, "带 空格.txt"), false),
		{Kind: composerReferenceSession, ID: "session-B", Title: "同名"},
		composerLocalFileReference(filepath.Join(root, "资料目录"), true),
	}
	for _, ref := range refs {
		a.insertComposerReference(ref)
		a.insertComposerDraftText(" ")
	}
	a.insertComposerDraftText("\n后续正文")
	wantText, wantPrompt := a.composerDraftText(), a.composerPromptText()
	if !a.flushDraft() {
		t.Fatal(a.notice)
	}
	reopened, err := workspace.Open(statePath)
	if err != nil {
		t.Fatal(err)
	}
	// An inert existing runtime keeps this test on the real project-selection
	// path without starting a Host process. Storage and editor are not mocked.
	restored := &desktop{store: reopened, runtimes: map[string]*projectRuntime{project.Path: {}}}
	restored.selectProject(project.Path)
	if got := restored.composerPromptText(); got != wantPrompt {
		t.Fatalf("restart changed reference identities: got %q, want %q", got, wantPrompt)
	}
	if restored.composerDraftText() != wantText || !reflect.DeepEqual(restored.composerDraftReferences(), refs) {
		t.Fatalf("restart lost atomic references or changed ordinary text: %q / %+v", restored.composerDraftText(), restored.composerDraftReferences())
	}
}
