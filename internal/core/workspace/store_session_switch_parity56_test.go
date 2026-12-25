package workspace

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestSetSessionUnchangedAvoidsPersistenceParity56(t *testing.T) {
	for _, tc := range []struct {
		name, id string
		rich     bool
	}{
		{name: "rich-exact-id", id: " exact-session ", rich: true},
		{name: "empty-id", rich: true},
		{name: "no-current-draft", id: "session-without-draft"},
	} {
		for _, obstruction := range []string{"parent", "replacement"} {
			t.Run(tc.name+"/"+obstruction, func(t *testing.T) {
				store, statePath, project := newDraftTestStore(t)
				if err := store.SetSession(project.Path, tc.id); err != nil {
					t.Fatal(err)
				}
				if tc.rich {
					draft := DraftSnapshot{Text: "中🙂 @same\n", References: []DraftReference{{Kind: "session", ID: "source-session", Title: "same", Offset: 3, Length: 5}}}
					if err := store.SetComposerDraft(project.Path, tc.id, draft); err != nil {
						t.Fatal(err)
					}
				}
				if err := store.SetComposerDraft(project.Path, "background", DraftSnapshot{Text: "独立草稿"}); err != nil {
					t.Fatal(err)
				}
				before := store.Snapshot()
				persisted := readDraftTestFile(t, statePath)
				savedPath := obstructSessionStateParity56(t, statePath, obstruction)

				if err := store.SetSession(project.Path, tc.id); err != nil {
					t.Errorf("reselecting an unchanged Session required persistence: %v", err)
				}
				assertSessionStateUnchangedParity56(t, store, before, savedPath, persisted)
				if err := store.SetSession(project.Path, "changed-session"); err == nil {
					t.Error("changing the Session succeeded without a durable commit")
				}
				assertSessionStateUnchangedParity56(t, store, before, savedPath, persisted)
				if tc.id != "" {
					if err := store.SetSession(project.Path, ""); err == nil {
						t.Error("clearing the Session succeeded without a durable commit")
					}
					assertSessionStateUnchangedParity56(t, store, before, savedPath, persisted)
				}
				restarted, err := Open(savedPath)
				if err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(restarted.Snapshot(), before) {
					t.Fatal("previous file did not restore the original Session and drafts")
				}
			})
		}
	}
}

func TestSetSessionLegacySameIDMigratesParity56(t *testing.T) {
	for _, id := range []string{"original", ""} {
		name := id
		if name == "" {
			name = "empty-id"
		}
		t.Run(name, func(t *testing.T) {
			store, statePath, project := legacyDraftTestStore(t, id)
			before := readDraftTestFile(t, statePath)
			if err := store.SetSession(project.Path, id); err != nil {
				t.Fatal(err)
			}
			if bytes.Equal(readDraftTestFile(t, statePath), before) {
				t.Fatal("same-ID legacy draft was not migrated to durable per-Session storage")
			}
			restarted, err := Open(statePath)
			if err != nil {
				t.Fatal(err)
			}
			got := draftTestProject(t, restarted, project.Path)
			if got.Drafts == nil || got.SessionID != id || got.Draft != project.Draft {
				t.Fatalf("legacy same-ID migration lost the recoverable association: %+v", got)
			}
			assertComposerDraft(t, got, id, DraftSnapshot{Text: project.Draft})
			persisted := readDraftTestFile(t, statePath)
			beforeState := restarted.Snapshot()
			savedPath := obstructSessionStateParity56(t, statePath, "parent")
			if err := restarted.SetSession(project.Path, id); err != nil {
				t.Errorf("already-migrated same-ID selection attempted another commit: %v", err)
			}
			assertSessionStateUnchangedParity56(t, restarted, beforeState, savedPath, persisted)
		})
	}
}

func TestSetSessionLegacySameIDFailureIsAtomicParity56(t *testing.T) {
	for _, id := range []string{"original", ""} {
		for _, obstruction := range []string{"parent", "replacement"} {
			name := id
			if name == "" {
				name = "empty-id"
			}
			t.Run(name+"/"+obstruction, func(t *testing.T) {
				store, statePath, project := legacyDraftTestStore(t, id)
				before := store.Snapshot()
				persisted := readDraftTestFile(t, statePath)
				savedPath := obstructSessionStateParity56(t, statePath, obstruction)
				if err := store.SetSession(project.Path, id); err == nil {
					t.Error("legacy same-ID selection skipped its necessary migration commit")
				}
				assertSessionStateUnchangedParity56(t, store, before, savedPath, persisted)
			})
		}
	}
}

func TestSetSessionSwitchRestoresDraftsParity56(t *testing.T) {
	store, statePath, project := newDraftTestStore(t)
	drafts := map[string]DraftSnapshot{
		"first":  {Text: "中 @same", References: []DraftReference{{Kind: "file", ID: "first-file", Title: "same", Offset: 2, Length: 5}}},
		"second": {Text: "中 @same", References: []DraftReference{{Kind: "session", ID: "second-session", Title: "same", Offset: 2, Length: 5}}},
		"":       {Text: "未关联的草稿\n"},
	}
	for _, id := range []string{"first", "second", ""} {
		if err := store.SetComposerDraft(project.Path, id, drafts[id]); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"first", "second", "", "first", "first", "second", ""} {
		if err := store.SetSession(project.Path, id); err != nil {
			t.Fatal(err)
		}
		restarted, err := Open(statePath)
		if err != nil {
			t.Fatal(err)
		}
		got := draftTestProject(t, restarted, project.Path)
		if got.SessionID != id || got.Draft != drafts[id].Text {
			t.Fatalf("selected Session %q did not restore its text mirror: %+v", id, got)
		}
		for _, savedID := range []string{"first", "second", ""} {
			assertComposerDraft(t, got, savedID, drafts[savedID])
		}
		store = restarted
	}
}

// Both obstructions use actual filesystem failures without changing ACLs. The
// former prevents temporary-file creation; the latter blocks atomic replacement.
func obstructSessionStateParity56(t *testing.T, statePath, obstruction string) string {
	t.Helper()
	if obstruction == "parent" {
		configDir := filepath.Dir(statePath)
		backupDir := configDir + "-saved"
		if err := os.Rename(configDir, backupDir); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(configDir, []byte("block temporary-file parent"), 0600); err != nil {
			t.Fatal(err)
		}
		return filepath.Join(backupDir, filepath.Base(statePath))
	}
	if obstruction != "replacement" {
		t.Fatalf("unknown fixture obstruction %q", obstruction)
	}
	savedPath := statePath + ".saved"
	if err := os.Rename(statePath, savedPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(statePath, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(statePath, "occupied"), []byte("block replacement"), 0600); err != nil {
		t.Fatal(err)
	}
	return savedPath
}

func assertSessionStateUnchangedParity56(t *testing.T, store *Store, want State, savedPath string, persisted []byte) {
	t.Helper()
	if !reflect.DeepEqual(store.Snapshot(), want) {
		t.Error("Session selection changed memory without a committed durable change")
	}
	if !bytes.Equal(readDraftTestFile(t, savedPath), persisted) {
		t.Error("Session selection changed the previous durable state")
	}
}
