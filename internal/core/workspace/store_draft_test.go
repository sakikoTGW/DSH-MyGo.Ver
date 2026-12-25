package workspace

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
)

func TestComposerDraftsSurviveRestartBySessionAndWorkspace(t *testing.T) {
	store, statePath, first := newDraftTestStore(t)
	const sessionID = " exact-session "
	if err := store.SetSession(first.Path, sessionID); err != nil {
		t.Fatal(err)
	}
	want := DraftSnapshot{
		Text: "中🙂@同 @同\n",
		References: []DraftReference{
			{Kind: "future-kind", ID: "opaque-id", Title: "title need not match text", Offset: 2, Length: 2},
			{Kind: "file", ID: "relative/or/absolute", Title: "@同", Offset: 5, Length: 2},
		},
	}
	if err := store.SetComposerDraft(first.Path, sessionID, want); err != nil {
		t.Fatal(err)
	}
	other := DraftSnapshot{Text: "另一个会话\n"}
	if err := store.SetComposerDraft(first.Path, "other", other); err != nil {
		t.Fatal(err)
	}
	secondPath := filepath.Join(filepath.Dir(first.Path), "second")
	if err := os.Mkdir(secondPath, 0700); err != nil {
		t.Fatal(err)
	}
	second, err := store.Select(secondPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetSession(second.Path, sessionID); err != nil {
		t.Fatal(err)
	}
	// Identical visible reference-looking text has no identity without spans.
	plain := DraftSnapshot{Text: want.Text}
	if err := store.SetComposerDraft(second.Path, sessionID, plain); err != nil {
		t.Fatal(err)
	}
	restarted, err := Open(statePath)
	if err != nil {
		t.Fatal(err)
	}
	projects := restarted.Snapshot().Projects
	if len(projects) != 2 || projects[0].Path != second.Path || projects[1].Path != first.Path {
		t.Fatalf("draft saves changed workspace order: %+v", projects)
	}
	assertComposerDraft(t, projects[1], sessionID, want)
	assertComposerDraft(t, projects[1], "other", other)
	assertComposerDraft(t, projects[0], sessionID, plain)
	assertComposerDraft(t, projects[0], "other", DraftSnapshot{})
	if projects[1].Draft != want.Text || projects[0].Draft != plain.Text {
		t.Fatal("legacy draft did not mirror each workspace's current session")
	}
	if err := restarted.SetSession(first.Path, "other"); err != nil {
		t.Fatal(err)
	}
	if got := draftTestProject(t, restarted, first.Path); got.Draft != other.Text {
		t.Fatalf("session switch did not restore its text mirror: %+v", got)
	}
	if err := restarted.SetSession(first.Path, sessionID); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(statePath)
	if err != nil {
		t.Fatal(err)
	}
	assertComposerDraft(t, draftTestProject(t, reopened, first.Path), sessionID, want)

	// The durable representation contains only the agreed semantic fields.
	var persisted struct {
		Projects []struct {
			Drafts map[string]json.RawMessage `json:"drafts"`
		} `json:"projects"`
	}
	if err := json.Unmarshal(readDraftTestFile(t, statePath), &persisted); err != nil {
		t.Fatal(err)
	}
	var snapshot map[string]json.RawMessage
	if err := json.Unmarshal(persisted.Projects[1].Drafts[sessionID], &snapshot); err != nil {
		t.Fatal(err)
	}
	if len(snapshot) != 2 || snapshot["text"] == nil || snapshot["references"] == nil {
		t.Fatalf("unexpected snapshot JSON fields: %v", snapshot)
	}
	var references []map[string]json.RawMessage
	if err := json.Unmarshal(snapshot["references"], &references); err != nil {
		t.Fatal(err)
	}
	if len(references) != 2 || len(references[0]) != 5 {
		t.Fatalf("unexpected reference JSON: %v", references)
	}
	for _, key := range []string{"kind", "id", "title", "offset", "length"} {
		if references[0][key] == nil {
			t.Fatalf("missing lower-camel reference field %q", key)
		}
	}
}

func TestComposerDraftStructuredReferenceCodecFieldsSurviveRestart(t *testing.T) {
	store, statePath, project := newDraftTestStore(t)
	const sessionID = "structured-reference"
	if err := store.SetSession(project.Path, sessionID); err != nil {
		t.Fatal(err)
	}
	want := DraftSnapshot{
		Text: "🙂@图标",
		References: []DraftReference{{
			Kind: "folder", ID: "source-owned-id", Title: "图标", Offset: 1, Length: 3,
			Source: "compiled-source", ClipboardText: "@图标",
		}},
	}
	if err := store.SetComposerDraft(project.Path, sessionID, want); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(statePath)
	if err != nil {
		t.Fatal(err)
	}
	assertComposerDraft(t, draftTestProject(t, reopened, project.Path), sessionID, want)
}

func TestComposerDraftCopiesInputsAndAllReadResults(t *testing.T) {
	store, statePath, project := newDraftTestStore(t)
	const sessionID = "session"
	if err := store.SetSession(project.Path, sessionID); err != nil {
		t.Fatal(err)
	}
	want := DraftSnapshot{Text: "中@a", References: []DraftReference{{Kind: "file", ID: "a", Title: "A", Offset: 1, Length: 2}}}
	input := DraftSnapshot{Text: want.Text, References: append([]DraftReference(nil), want.References...)}
	if err := store.SetComposerDraft(project.Path, sessionID, input); err != nil {
		t.Fatal(err)
	}
	input.References[0].ID = "caller changed input"
	assertComposerDraft(t, draftTestProject(t, store, project.Path), sessionID, want)

	snapshot := store.Snapshot()
	ownedProject := snapshot.Projects[0]
	ownedDraft := ownedProject.ComposerDraft(sessionID)
	ownedDraft.References[0].Title = "caller changed ComposerDraft return"
	if ownedProject.Drafts[sessionID].References[0].Title != "A" {
		t.Fatal("ComposerDraft shared references with its Project receiver")
	}
	snapshot.Projects[0].Drafts[sessionID].References[0].Title = "caller changed snapshot slice"
	snapshot.Projects[0].Drafts["injected"] = DraftSnapshot{Text: "not owned by store"}
	delete(snapshot.Projects[0].Drafts, sessionID)
	assertComposerDraft(t, draftTestProject(t, store, project.Path), sessionID, want)
	assertComposerDraft(t, draftTestProject(t, store, project.Path), "injected", DraftSnapshot{})

	selected, err := store.Select(project.Path)
	if err != nil {
		t.Fatal(err)
	}
	selected.Drafts[sessionID].References[0].Kind = "caller changed Select return"
	selected.Drafts[sessionID] = DraftSnapshot{Text: "caller replaced map entry"}
	assertComposerDraft(t, draftTestProject(t, store, project.Path), sessionID, want)
	before := store.Snapshot().Projects[0]
	if err := store.SetDraft(project.Path, "replacement"); err != nil {
		t.Fatal(err)
	}
	assertComposerDraft(t, before, sessionID, want)
	restarted, err := Open(statePath)
	if err != nil {
		t.Fatal(err)
	}
	assertComposerDraft(t, draftTestProject(t, restarted, project.Path), sessionID, DraftSnapshot{Text: "replacement"})
}

func TestLegacyComposerDraftMigratesBeforeSwitchingSessions(t *testing.T) {
	for _, originalID := range []string{"original", ""} {
		t.Run(fmt.Sprintf("original=%q", originalID), func(t *testing.T) {
			store, statePath, project := legacyDraftTestStore(t, originalID)
			before := readDraftTestFile(t, statePath)
			assertComposerDraft(t, project, originalID, DraftSnapshot{Text: "legacy @literal\n"})
			assertComposerDraft(t, project, "new", DraftSnapshot{})
			if project.Drafts != nil {
				t.Fatal("read-only legacy load unexpectedly migrated the map")
			}
			if !bytes.Equal(readDraftTestFile(t, statePath), before) {
				t.Fatal("opening a legacy draft rewrote the file")
			}
			if err := store.SetSession(project.Path, "new"); err != nil {
				t.Fatal(err)
			}
			restarted, err := Open(statePath)
			if err != nil {
				t.Fatal(err)
			}
			migrated := draftTestProject(t, restarted, project.Path)
			assertComposerDraft(t, migrated, originalID, DraftSnapshot{Text: "legacy @literal\n"})
			assertComposerDraft(t, migrated, "new", DraftSnapshot{})
			if migrated.SessionID != "new" || migrated.Draft != "" {
				t.Fatalf("old draft leaked into the new session: %+v", migrated)
			}
			newDraft := DraftSnapshot{Text: "@new", References: []DraftReference{{Kind: "session", ID: "new-id", Title: "new", Offset: 0, Length: 4}}}
			if err := restarted.SetComposerDraft(project.Path, "new", newDraft); err != nil {
				t.Fatal(err)
			}
			for _, id := range []string{originalID, "new", originalID} {
				if err := restarted.SetSession(project.Path, id); err != nil {
					t.Fatal(err)
				}
			}
			cleared, err := restarted.ClearComposerDraft(project.Path, originalID, DraftSnapshot{Text: "legacy @literal\n"})
			if err != nil || !cleared {
				t.Fatalf("clearing migrated legacy draft: cleared=%v err=%v", cleared, err)
			}
			if err := restarted.SetSession(project.Path, "new"); err != nil {
				t.Fatal(err)
			}
			if err := restarted.SetSession(project.Path, originalID); err != nil {
				t.Fatal(err)
			}
			again, err := Open(statePath)
			if err != nil {
				t.Fatal(err)
			}
			final := draftTestProject(t, again, project.Path)
			assertComposerDraft(t, final, originalID, DraftSnapshot{})
			assertComposerDraft(t, final, "new", newDraft)
			if final.Draft != "" {
				t.Fatal("switching sessions resurrected a cleared legacy draft")
			}
		})
	}
}

func TestComposerDraftMigratesLegacyBeforeSavingAnotherSession(t *testing.T) {
	store, statePath, project := legacyDraftTestStore(t, "old")
	if err := store.SetComposerDraft(project.Path, "background", DraftSnapshot{Text: "new draft"}); err != nil {
		t.Fatal(err)
	}
	restarted, err := Open(statePath)
	if err != nil {
		t.Fatal(err)
	}
	got := draftTestProject(t, restarted, project.Path)
	assertComposerDraft(t, got, "old", DraftSnapshot{Text: "legacy @literal\n"})
	assertComposerDraft(t, got, "background", DraftSnapshot{Text: "new draft"})
	if got.SessionID != "old" || got.Draft != "legacy @literal\n" {
		t.Fatal("saving an inactive draft changed the current session or its mirror")
	}
}

func TestComposerDraftMapPreventsLegacyFallback(t *testing.T) {
	for _, hasCurrent := range []bool{false, true} {
		t.Run(fmt.Sprintf("has-current=%v", hasCurrent), func(t *testing.T) {
			_, statePath, project := newDraftTestStore(t)
			project.SessionID = "current"
			project.Draft = "stale legacy"
			project.Drafts = map[string]DraftSnapshot{}
			want := DraftSnapshot{}
			if hasCurrent {
				want = DraftSnapshot{Text: "map owns the draft"}
				project.Drafts["current"] = want
			}
			assertComposerDraft(t, project, "current", want)
			data, err := json.Marshal(State{Projects: []Project{project}})
			if err != nil {
				t.Fatal(err)
			}
			if !hasCurrent {
				// An explicitly empty map is different from an absent legacy map.
				var fixture map[string]any
				if err := json.Unmarshal(data, &fixture); err != nil {
					t.Fatal(err)
				}
				fixture["projects"].([]any)[0].(map[string]any)["drafts"] = map[string]any{}
				data, err = json.Marshal(fixture)
				if err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(statePath, data, 0600); err != nil {
				t.Fatal(err)
			}
			store, err := Open(statePath)
			if err != nil {
				t.Fatal(err)
			}
			got := draftTestProject(t, store, project.Path)
			assertComposerDraft(t, got, "current", want)
			if got.Draft != want.Text {
				t.Fatal("legacy mirror took precedence over an existing draft map")
			}
			for _, id := range []string{"other", "current"} {
				if err := store.SetSession(project.Path, id); err != nil {
					t.Fatal(err)
				}
			}
			restarted, err := Open(statePath)
			if err != nil {
				t.Fatal(err)
			}
			assertComposerDraft(t, draftTestProject(t, restarted, project.Path), "current", want)
		})
	}
}

func TestSetDraftReplacesOnlyCurrentSessionReferences(t *testing.T) {
	store, statePath, project := newDraftTestStore(t)
	if err := store.SetSession(project.Path, "a"); err != nil {
		t.Fatal(err)
	}
	rich := DraftSnapshot{Text: "@file", References: []DraftReference{{Kind: "file", ID: "file-id", Title: "file", Offset: 0, Length: 5}}}
	for _, id := range []string{"a", "b"} {
		if err := store.SetComposerDraft(project.Path, id, rich); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.SetDraft(project.Path, rich.Text); err != nil {
		t.Fatal(err)
	}
	got := draftTestProject(t, store, project.Path)
	assertComposerDraft(t, got, "a", DraftSnapshot{Text: rich.Text})
	assertComposerDraft(t, got, "b", rich)
	if err := store.SetSession(project.Path, "b"); err != nil {
		t.Fatal(err)
	}
	if err := store.SetDraft(project.Path, ""); err != nil {
		t.Fatal(err)
	}
	restarted, err := Open(statePath)
	if err != nil {
		t.Fatal(err)
	}
	got = draftTestProject(t, restarted, project.Path)
	assertComposerDraft(t, got, "a", DraftSnapshot{Text: rich.Text})
	assertComposerDraft(t, got, "b", DraftSnapshot{})
	if got.Draft != "" {
		t.Fatal("plain-text clear did not update the legacy mirror")
	}
}

func TestClearComposerDraftRequiresCompleteSnapshot(t *testing.T) {
	store, statePath, project := newDraftTestStore(t)
	if err := store.SetSession(project.Path, "active"); err != nil {
		t.Fatal(err)
	}
	want := DraftSnapshot{Text: "@x@x", References: []DraftReference{
		{Kind: "file", ID: "first", Title: "X", Offset: 0, Length: 2},
		{Kind: "session", ID: "second", Title: "X", Offset: 2, Length: 2},
	}}
	if err := store.SetComposerDraft(project.Path, "active", want); err != nil {
		t.Fatal(err)
	}
	before := readDraftTestFile(t, statePath)
	for name, mutate := range map[string]func(*DraftSnapshot){
		"text":   func(d *DraftSnapshot) { d.Text += "new input" },
		"kind":   func(d *DraftSnapshot) { d.References[0].Kind = "future-kind" },
		"id":     func(d *DraftSnapshot) { d.References[0].ID = "other-id" },
		"title":  func(d *DraftSnapshot) { d.References[0].Title = "other title" },
		"offset": func(d *DraftSnapshot) { d.References[0].Offset++ },
		"length": func(d *DraftSnapshot) { d.References[0].Length-- },
		"order":  func(d *DraftSnapshot) { d.References[0], d.References[1] = d.References[1], d.References[0] },
		"count":  func(d *DraftSnapshot) { d.References = d.References[:1] },
	} {
		t.Run(name, func(t *testing.T) {
			expected := DraftSnapshot{Text: want.Text, References: append([]DraftReference(nil), want.References...)}
			mutate(&expected)
			cleared, err := store.ClearComposerDraft(project.Path, "active", expected)
			if err != nil || cleared {
				t.Fatalf("mismatched snapshot cleared: cleared=%v err=%v", cleared, err)
			}
			assertComposerDraft(t, draftTestProject(t, store, project.Path), "active", want)
			if !bytes.Equal(readDraftTestFile(t, statePath), before) {
				t.Fatal("mismatched clear rewrote persisted state")
			}
		})
	}
	newer := DraftSnapshot{Text: want.Text, References: append([]DraftReference(nil), want.References...)}
	newer.References[1].ID = "replaced-chip-with-identical-text"
	if err := store.SetComposerDraft(project.Path, "active", newer); err != nil {
		t.Fatal(err)
	}
	if cleared, err := store.ClearComposerDraft(project.Path, "active", want); err != nil || cleared {
		t.Fatalf("send completion erased newer reference identity: cleared=%v err=%v", cleared, err)
	}
	if cleared, err := store.ClearComposerDraft(project.Path, "active", newer); err != nil || !cleared {
		t.Fatalf("matching snapshot failed to clear: cleared=%v err=%v", cleared, err)
	}
	restarted, err := Open(statePath)
	if err != nil {
		t.Fatal(err)
	}
	got := draftTestProject(t, restarted, project.Path)
	assertComposerDraft(t, got, "active", DraftSnapshot{})
	if got.Draft != "" {
		t.Fatal("matching clear did not update legacy mirror")
	}
}

func TestClearComposerDraftIsSessionScopedAndAtomic(t *testing.T) {
	store, statePath, project := newDraftTestStore(t)
	if err := store.SetSession(project.Path, "active"); err != nil {
		t.Fatal(err)
	}
	if err := store.SetDraft(project.Path, "keep typing"); err != nil {
		t.Fatal(err)
	}
	background := DraftSnapshot{Text: "sent background draft", References: []DraftReference{}}
	if err := store.SetComposerDraft(project.Path, "background", background); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	results := make(chan bool, 2)
	errors := make(chan error, 2)
	for range 2 {
		wg.Go(func() {
			cleared, err := store.ClearComposerDraft(project.Path, "background", DraftSnapshot{Text: background.Text})
			results <- cleared
			errors <- err
		})
	}
	wg.Wait()
	close(results)
	close(errors)
	successes := 0
	for cleared := range results {
		if cleared {
			successes++
		}
	}
	for err := range errors {
		if err != nil {
			t.Fatal(err)
		}
	}
	if successes != 1 {
		t.Fatalf("concurrent matching clears committed %d times, want once", successes)
	}
	restarted, err := Open(statePath)
	if err != nil {
		t.Fatal(err)
	}
	got := draftTestProject(t, restarted, project.Path)
	assertComposerDraft(t, got, "background", DraftSnapshot{})
	assertComposerDraft(t, got, "active", DraftSnapshot{Text: "keep typing"})
	if got.SessionID != "active" || got.Draft != "keep typing" {
		t.Fatal("clearing background session changed the active session")
	}
}

func TestComposerDraftRejectsInvalidSpansWithoutChangingState(t *testing.T) {
	store, statePath, project := newDraftTestStore(t)
	if err := store.SetSession(project.Path, "active"); err != nil {
		t.Fatal(err)
	}
	if err := store.SetDraft(project.Path, "keep this"); err != nil {
		t.Fatal(err)
	}
	before := readDraftTestFile(t, statePath)
	maxInt := int(^uint(0) >> 1)
	for name, spans := range map[string][]DraftReference{
		"negative offset": {{Offset: -1, Length: 1}},
		"zero length":     {{Offset: 0, Length: 0}},
		"negative length": {{Offset: 0, Length: -1}},
		"past end":        {{Offset: 5, Length: 1}},
		"exceeds end":     {{Offset: 3, Length: 2}},
		"byte position":   {{Offset: len("中🙂"), Length: 1}},
		"overlap":         {{Offset: 0, Length: 2}, {Offset: 1, Length: 1}},
		"unordered":       {{Offset: 2, Length: 1}, {Offset: 0, Length: 1}},
		"overflow length": {{Offset: 1, Length: maxInt}},
		"overflow offset": {{Offset: maxInt, Length: 1}},
	} {
		t.Run(name, func(t *testing.T) {
			invalid := DraftSnapshot{Text: "中🙂ab", References: spans}
			if err := store.SetComposerDraft(project.Path, "active", invalid); err == nil {
				t.Fatal("invalid rune span was saved")
			}
			assertComposerDraft(t, draftTestProject(t, store, project.Path), "active", DraftSnapshot{Text: "keep this"})
			if !bytes.Equal(readDraftTestFile(t, statePath), before) {
				t.Fatal("invalid draft changed the previous file")
			}
			fixture := Project{Path: project.Path, Name: project.Name, SessionID: "active", Draft: "keep this", Drafts: map[string]DraftSnapshot{"background": invalid}}
			data, err := json.Marshal(State{Projects: []Project{fixture}})
			if err != nil {
				t.Fatal(err)
			}
			invalidPath := filepath.Join(t.TempDir(), "workspace.json")
			if err := os.WriteFile(invalidPath, data, 0600); err != nil {
				t.Fatal(err)
			}
			loaded, err := Open(invalidPath)
			if err == nil || loaded != nil || !strings.Contains(err.Error(), "reference") {
				t.Fatalf("invalid persisted span did not fail visibly: store=%v err=%v", loaded, err)
			}
			if !bytes.Equal(readDraftTestFile(t, invalidPath), data) {
				t.Fatal("opening invalid draft overwrote the user's data")
			}
		})
	}
}

func TestComposerDraftSaveFailuresDoNotCommit(t *testing.T) {
	for _, legacy := range []bool{false, true} {
		for _, replaceFailure := range []bool{false, true} {
			t.Run(fmt.Sprintf("legacy=%v/replace-failure=%v", legacy, replaceFailure), func(t *testing.T) {
				var store *Store
				var statePath string
				var project Project
				if legacy {
					store, statePath, project = legacyDraftTestStore(t, "active")
				} else {
					store, statePath, project = newDraftTestStore(t)
					if err := store.SetSession(project.Path, "active"); err != nil {
						t.Fatal(err)
					}
					if err := store.SetComposerDraft(project.Path, "active", DraftSnapshot{Text: "@x", References: []DraftReference{{Kind: "file", ID: "x", Offset: 0, Length: 2}}}); err != nil {
						t.Fatal(err)
					}
				}
				before := readDraftTestFile(t, statePath)
				independent, err := Open(statePath)
				if err != nil {
					t.Fatal(err)
				}
				want := independent.Snapshot()
				expected := draftTestProject(t, independent, project.Path).ComposerDraft("active")
				otherPath := filepath.Join(filepath.Dir(project.Path), "other")
				if err := os.Mkdir(otherPath, 0700); err != nil {
					t.Fatal(err)
				}
				savedPath := statePath + ".saved"
				if replaceFailure {
					// A nonempty directory prevents replacing the target after temp-file sync.
					if err := os.Rename(statePath, savedPath); err != nil {
						t.Fatal(err)
					}
					if err := os.Mkdir(statePath, 0700); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(filepath.Join(statePath, "occupied"), []byte("block replacement"), 0600); err != nil {
						t.Fatal(err)
					}
				} else {
					configDir := filepath.Dir(statePath)
					backupDir := configDir + "-saved"
					if err := os.Rename(configDir, backupDir); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(configDir, []byte("block parent directory"), 0600); err != nil {
						t.Fatal(err)
					}
					savedPath = filepath.Join(backupDir, filepath.Base(statePath))
				}
				stale := DraftSnapshot{Text: "not the current draft"}
				if cleared, err := store.ClearComposerDraft(project.Path, "active", stale); err != nil || cleared {
					t.Fatalf("mismatched clear attempted a save: cleared=%v err=%v", cleared, err)
				}
				for name, operation := range map[string]func() error{
					"set active": func() error { return store.SetComposerDraft(project.Path, "active", DraftSnapshot{Text: "new text"}) },
					"set other": func() error {
						return store.SetComposerDraft(project.Path, "background", DraftSnapshot{Text: "other text"})
					},
					"set plain": func() error { return store.SetDraft(project.Path, "plain replacement") },
					"switch":    func() error { return store.SetSession(project.Path, "another session") },
					"select":    func() error { _, err := store.Select(otherPath); return err },
					"clear": func() error {
						cleared, err := store.ClearComposerDraft(project.Path, "active", expected)
						if cleared {
							t.Fatal("failed clear reported a committed change")
						}
						return err
					},
				} {
					if err := operation(); err == nil {
						t.Fatalf("%s succeeded with an unusable state path", name)
					}
					if !reflect.DeepEqual(store.Snapshot(), want) {
						t.Fatalf("%s changed memory before persistence committed", name)
					}
					if !bytes.Equal(readDraftTestFile(t, savedPath), before) {
						t.Fatalf("%s changed the previous durable state", name)
					}
				}
				if replaceFailure {
					temporary, err := filepath.Glob(filepath.Join(filepath.Dir(statePath), ".workspace.json.*.tmp"))
					if err != nil || len(temporary) != 0 {
						t.Fatalf("failed replacement left temporary files: %v err=%v", temporary, err)
					}
				}
				restarted, err := Open(savedPath)
				if err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(restarted.Snapshot(), want) {
					t.Fatal("previous file could not restore the pre-failure state")
				}
			})
		}
	}
}

func TestComposerDraftRequiresSelectedWorkspace(t *testing.T) {
	store, statePath, _ := newDraftTestStore(t)
	before := readDraftTestFile(t, statePath)
	for _, path := range []string{"", filepath.Join(t.TempDir(), "unselected")} {
		if err := store.SetComposerDraft(path, "session", DraftSnapshot{Text: "unsaved"}); err == nil {
			t.Fatal("unselected workspace accepted a draft")
		}
		if cleared, err := store.ClearComposerDraft(path, "session", DraftSnapshot{}); err == nil || cleared {
			t.Fatalf("unselected workspace accepted a clear: cleared=%v err=%v", cleared, err)
		}
	}
	if !bytes.Equal(readDraftTestFile(t, statePath), before) {
		t.Fatal("failed workspace lookup changed persisted state")
	}
}

func newDraftTestStore(t *testing.T) (*Store, string, Project) {
	t.Helper()
	root := t.TempDir()
	projectPath := filepath.Join(root, "project")
	if err := os.Mkdir(projectPath, 0700); err != nil {
		t.Fatal(err)
	}
	statePath := filepath.Join(root, "config", "workspace.json")
	store, err := Open(statePath)
	if err != nil {
		t.Fatal(err)
	}
	project, err := store.Select(projectPath)
	if err != nil {
		t.Fatal(err)
	}
	return store, statePath, project
}

func legacyDraftTestStore(t *testing.T, sessionID string) (*Store, string, Project) {
	t.Helper()
	_, statePath, project := newDraftTestStore(t)
	data, err := json.Marshal(map[string]any{"projects": []any{map[string]any{
		"path": project.Path, "name": project.Name, "sessionId": sessionID, "draft": "legacy @literal\n",
	}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(statePath, data, 0600); err != nil {
		t.Fatal(err)
	}
	store, err := Open(statePath)
	if err != nil {
		t.Fatal(err)
	}
	return store, statePath, draftTestProject(t, store, project.Path)
}

func draftTestProject(t *testing.T, store *Store, path string) Project {
	t.Helper()
	for _, project := range store.Snapshot().Projects {
		if project.Path == path {
			return project
		}
	}
	t.Fatalf("selected project %q disappeared", path)
	return Project{}
}

func readDraftTestFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func assertComposerDraft(t *testing.T, project Project, sessionID string, want DraftSnapshot) {
	t.Helper()
	got := project.ComposerDraft(sessionID)
	if got.Text != want.Text || len(got.References) != len(want.References) {
		t.Fatalf("session %q draft = %+v, want %+v", sessionID, got, want)
	}
	for i := range want.References {
		if got.References[i] != want.References[i] {
			t.Fatalf("session %q reference %d = %+v, want %+v", sessionID, i, got.References[i], want.References[i])
		}
	}
}
