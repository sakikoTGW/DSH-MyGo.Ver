package workspace

import (
	"bytes"
	"reflect"
	"testing"
)

func TestClaimComposerDraftPersistsSelectionAndReferences(t *testing.T) {
	store, statePath, project := newDraftTestStore(t)
	want := DraftSnapshot{Text: "看 @文档", References: []DraftReference{{
		Kind: "file", ID: "doc-id", Title: "文档", Offset: 2, Length: 3,
		Source: "workspace", ClipboardText: "@文档",
	}}}
	if err := store.SetComposerDraft(project.Path, "", want); err != nil {
		t.Fatal(err)
	}
	if claimed, err := store.ClaimComposerDraft(project.Path, "first", want); err != nil || !claimed {
		t.Fatalf("claim = %v, err = %v", claimed, err)
	}
	reopened, err := Open(statePath)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []*Store{store, reopened} {
		got := draftTestProject(t, s, project.Path)
		if got.SessionID != "first" || got.Draft != want.Text {
			t.Fatalf("selection or current draft missing: %+v", got)
		}
		assertComposerDraft(t, got, "", DraftSnapshot{})
		assertComposerDraft(t, got, "first", want)
	}
}

func TestClaimComposerDraftRejectsConflictsWithoutChanges(t *testing.T) {
	draft := DraftSnapshot{Text: "@x", References: []DraftReference{{Kind: "file", ID: "x", Length: 2}}}
	other := cloneDraft(draft)
	other.References[0].ID = "different-file"
	for _, tc := range []struct {
		name, id         string
		expected, target DraftSnapshot
	}{
		{"changed text", "first", DraftSnapshot{Text: "@x!", References: draft.References}, DraftSnapshot{}},
		{"changed reference", "first", other, DraftSnapshot{}},
		{"empty id", "", draft, DraftSnapshot{}},
		{"empty snapshot", "first", DraftSnapshot{}, DraftSnapshot{}},
		{"occupied target", "first", draft, DraftSnapshot{Text: "existing draft"}},
		{"target reference differs", "first", draft, other},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store, statePath, project := newDraftTestStore(t)
			if err := store.SetComposerDraft(project.Path, "", draft); err != nil {
				t.Fatal(err)
			}
			if tc.target.Text != "" {
				if err := store.SetComposerDraft(project.Path, tc.id, tc.target); err != nil {
					t.Fatal(err)
				}
			}
			before, file := store.Snapshot(), readDraftTestFile(t, statePath)
			if claimed, err := store.ClaimComposerDraft(project.Path, tc.id, tc.expected); claimed || err != nil {
				t.Fatalf("claim = %v, err = %v", claimed, err)
			}
			if !reflect.DeepEqual(store.Snapshot(), before) || !bytes.Equal(readDraftTestFile(t, statePath), file) {
				t.Fatal("rejected claim changed memory or persisted state")
			}
		})
	}
}
