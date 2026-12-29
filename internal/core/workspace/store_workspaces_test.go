package workspace

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestActivateRestoredWorkspaceSkipsWriteAndOwnsDrafts(t *testing.T) {
	store, path, project := newDraftTestStore(t)
	draft := DraftSnapshot{Text: "@source", References: []DraftReference{{Kind: "session", ID: "source", Length: 7}}}
	if err := store.SetComposerDraft(project.Path, "chat", draft); err != nil {
		t.Fatal(err)
	}
	restarted, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	before := restarted.Snapshot()
	data := readDraftTestFile(t, path)
	saved := obstructSessionStateParity56(t, path, "parent")
	got, err := restarted.Activate(before.SelectedPath)
	if err != nil {
		t.Fatalf("restoring the same workspace required a write: %v", err)
	}
	assertComposerDraft(t, got, "chat", draft)
	got.Drafts["chat"].References[0].ID = "edited"
	got.Drafts["other"] = DraftSnapshot{Text: "new draft"}
	assertSessionStateUnchangedParity56(t, restarted, before, saved, data)

	if _, err := restarted.Activate(t.TempDir()); err == nil {
		t.Fatal("changing the workspace succeeded without a durable commit")
	}
	assertSessionStateUnchangedParity56(t, restarted, before, saved, data)
}

func TestActivateRestoredWorkspaceStillChecksDirectory(t *testing.T) {
	store, _, project := newDraftTestStore(t)
	if err := os.Remove(project.Path); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Activate(project.Path); err == nil {
		t.Fatal("restored a selected workspace whose directory no longer exists")
	}
}

func TestWorkspaceRegistryOrderAndSelectionAreIndependent(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "state.json")
	store, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	one := filepath.Join(root, "one")
	two := filepath.Join(root, "two")
	for _, dir := range []string{one, two} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := store.Select(one); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Add(two); err != nil {
		t.Fatal(err)
	}
	if err := store.SetComposerDraft(one, "session", DraftSnapshot{Text: "existing draft"}); err != nil {
		t.Fatal(err)
	}
	if err := store.InsertBefore(two, one); err != nil {
		t.Fatal(err)
	}
	restarted, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	state := restarted.Snapshot()
	if state.SelectedPath != one || state.Projects[0].Path != two || state.Projects[1].ComposerDraft("session").Text != "existing draft" {
		t.Fatalf("registration order altered selected project/draft: %+v", state)
	}
	if _, err := restarted.Activate(one); err != nil {
		t.Fatal(err)
	}
	if restarted.Snapshot().Projects[0].Path != two {
		t.Fatal("navigation reset manual workspace order")
	}
	if err := restarted.Delete(one); err != nil {
		t.Fatal(err)
	}
	again, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if again.Snapshot().SelectedPath != "" {
		t.Fatal("explicit empty selection was not persisted")
	}
	if _, err := os.Stat(one); err != nil {
		t.Fatal("registry deletion deleted directory", err)
	}
}
func TestWorkspaceLegacyMRUSelectionMigratesOnlyWhenFieldAbsent(t *testing.T) {
	root := t.TempDir()
	project := Project{Path: root, Name: "legacy"}
	for _, explicit := range []bool{false, true} {
		t.Run(map[bool]string{false: "legacy", true: "explicit empty"}[explicit], func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "workspace.json")
			document := map[string]any{"projects": []Project{project}}
			if explicit {
				document["selectedPath"] = ""
			}
			data, _ := json.Marshal(document)
			if err := os.WriteFile(path, data, 0600); err != nil {
				t.Fatal(err)
			}
			store, err := Open(path)
			if err != nil {
				t.Fatal(err)
			}
			want := root
			if explicit {
				want = ""
			}
			if store.Snapshot().SelectedPath != want {
				t.Fatalf("selected path=%q want=%q", store.Snapshot().SelectedPath, want)
			}
		})
	}
}
