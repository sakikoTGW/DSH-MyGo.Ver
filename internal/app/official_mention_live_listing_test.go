package app

import (
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestMentionLiveEmptyRootDoesNotStartWorkspaceIndex(t *testing.T) {
	root := t.TempDir()
	mentionLiveWrite(t, root, "visible-root.md")
	mentionLiveWrite(t, root, "src/deep/nested-only.md")
	a := mentionLiveDesktop(t, root)
	before := mentionLiveState()
	view := newComposerTester(a, 900, 700)
	view.Frame()
	view.Type("@")
	view.Frame()
	mentionLiveWantText(t, view, []string{"visible-root.md", "src/"}, []string{"deep/", "nested-only.md"})
	mentionLiveWantUnchangedIndex(t, before)
	mentionLiveImage(t, view, "cold-empty-root")
}

func TestMentionLiveRootReflectsFilesystemAfterWarmIndex(t *testing.T) {
	root := t.TempDir()
	mentionLiveWrite(t, root, "keep-root.md")
	removed := mentionLiveWrite(t, root, "removed-root.md")
	mentionLiveWrite(t, root, "src/deep/nested-only.md")
	a := mentionLiveDesktop(t, root)
	a.mentionIndex()
	warm := mentionLiveWait(t)
	if !warm.ready || len(mentionCandidates(root, "nested-only", warm.entries)) != 1 {
		t.Fatal("fixture did not warm the real nested workspace index")
	}
	view := newComposerTester(a, 900, 700)
	view.Frame()
	view.Type("@")
	view.Frame()
	mentionLiveWantText(t, view, []string{"keep-root.md", "removed-root.md", "src/"}, nil)
	mentionLiveImage(t, view, "root-before-mutation")

	if err := os.Remove(removed); err != nil {
		t.Fatal(err)
	}
	added := mentionLiveWrite(t, root, "added-root.md")
	view.Frame() // Same @ token: only the filesystem changed.
	mentionLiveImage(t, view, "root-after-mutation")
	mentionLiveWantText(t, view, []string{"added-root.md", "keep-root.md", "src/"}, []string{"removed-root.md", "nested-only.md", "deep/"})
	var rootPaths []string
	for _, item := range mentionCandidates(root, "", warm.entries) {
		rootPaths = append(rootPaths, item.path)
	}
	if !slices.Equal(rootPaths, []string{"src", "added-root.md", "keep-root.md"}) {
		t.Fatalf("empty query used the supplied old tree instead of the live root: %v", rootPaths)
	}
	mentionLiveWantUnchangedIndex(t, warm)

	row, ok := view.Find("added-root.md")
	if !ok {
		t.Fatal("newly added root row is not selectable")
	}
	view.Press(row.X+row.W/2, row.Y+row.H/2)
	view.Frame()
	view.Release(row.X+row.W/2, row.Y+row.H/2)
	view.Frame()
	assertComposerMentionReference(t, a, composerReference{Kind: "file", ID: added, Title: "added-root.md"})
	mentionLiveImage(t, view, "root-picked-added")
}

func TestMentionLiveDirectoryDoesNotStartOrRefreshWorkspaceIndex(t *testing.T) {
	for _, tc := range []struct {
		name, token string
		warm        bool
	}{
		{name: "cold-forward-slash", token: "@docs/"},
		{name: "expired-backslash", token: "@docs\\", warm: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			mentionLiveWrite(t, root, "docs/keep.md")
			removed := mentionLiveWrite(t, root, "docs/removed.md")
			mentionLiveWrite(t, root, "docs/sub/deeper-only.md")
			mentionLiveWrite(t, root, "elsewhere/unrelated-only.md")
			a := mentionLiveDesktop(t, root)
			if tc.warm {
				a.mentionIndex()
				mentionLiveWait(t)
				workspaceMentionIndex.Lock()
				workspaceMentionIndex.built = time.Now().Add(-mentionIndexRefresh - time.Second)
				workspaceMentionIndex.Unlock()
			}
			before := mentionLiveState()
			view := newComposerTester(a, 900, 700)
			view.Frame()
			view.Type(tc.token)
			view.Frame()
			mentionLiveWantText(t, view, []string{"keep.md", "removed.md", "sub/"}, []string{"deeper-only.md", "unrelated-only.md"})
			mentionLiveImage(t, view, tc.name+"-before-mutation")
			mentionLiveWantUnchangedIndex(t, before)

			if err := os.Remove(removed); err != nil {
				t.Fatal(err)
			}
			mentionLiveWrite(t, root, "docs/added.md")
			view.Frame()
			mentionLiveWantText(t, view, []string{"added.md", "keep.md", "sub/"}, []string{"removed.md", "deeper-only.md", "unrelated-only.md"})
			view.Type("added")
			view.Frame()
			mentionLiveWantText(t, view, []string{"added.md"}, []string{"keep.md", "sub/", "removed.md", "deeper-only.md", "unrelated-only.md"})
			mentionLiveImage(t, view, tc.name+"-live-fragment")
			mentionLiveWantUnchangedIndex(t, before)
		})
	}
}

func TestMentionLiveBareQueryStillBuildsWorkspaceIndex(t *testing.T) {
	root := t.TempDir()
	mentionLiveWrite(t, root, "src/deep/needle-global.md")
	a := mentionLiveDesktop(t, root)
	view := newComposerTester(a, 900, 700)
	view.Frame()
	view.Type("@needle-global")
	view.Frame()
	settled := mentionLiveWait(t)
	if !settled.ready {
		t.Fatal("non-empty bare query did not build the workspace index")
	}
	view.Frame()
	mentionLiveWantText(t, view, []string{"needle-global.md"}, nil)
	items := a.composerTriggerItems(inputTriggerHit{trigger: '@', query: "needle-global"}, true)
	if len(items) != 1 || items[0].path != "src/deep/needle-global.md" {
		t.Fatalf("bare query did not find the nested indexed file: %+v", items)
	}
	mentionLiveImage(t, view, "bare-global-query")
}

type mentionLiveIndexSnapshot struct {
	project    string
	entries    []mentionEntry
	ready      bool
	building   bool
	built      time.Time
	generation uint64
}

func mentionLiveState() mentionLiveIndexSnapshot {
	workspaceMentionIndex.Lock()
	defer workspaceMentionIndex.Unlock()
	return mentionLiveIndexSnapshot{
		project: workspaceMentionIndex.project, entries: workspaceMentionIndex.entries,
		ready: workspaceMentionIndex.ready, building: workspaceMentionIndex.building,
		built: workspaceMentionIndex.built, generation: workspaceMentionIndex.generation,
	}
}

func mentionLiveWait(t *testing.T) mentionLiveIndexSnapshot {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		state := mentionLiveState()
		if !state.building {
			return state
		}
		if time.Now().After(deadline) {
			t.Fatalf("test-owned mention scan did not complete for %q", state.project)
		}
		time.Sleep(time.Millisecond)
	}
}

func mentionLiveDesktop(t *testing.T, root string) *desktop {
	t.Helper()
	// Package tests are serial. Wait before replacing or restoring the shared
	// cache so a test-owned scan cannot publish into another fixture.
	saved := mentionLiveWait(t)
	workspaceMentionIndex.Lock()
	workspaceMentionIndex.project, workspaceMentionIndex.entries = root, nil
	workspaceMentionIndex.ready, workspaceMentionIndex.building = false, false
	workspaceMentionIndex.built = time.Time{}
	workspaceMentionIndex.Unlock()
	t.Cleanup(func() {
		mentionLiveWait(t)
		workspaceMentionIndex.Lock()
		workspaceMentionIndex.project, workspaceMentionIndex.entries = saved.project, saved.entries
		workspaceMentionIndex.ready, workspaceMentionIndex.building = saved.ready, saved.building
		workspaceMentionIndex.built, workspaceMentionIndex.generation = saved.built, saved.generation
		workspaceMentionIndex.Unlock()
	})
	a := &desktop{focusInput: true}
	a.project.Path = root
	return a
}

func mentionLiveWantUnchangedIndex(t *testing.T, before mentionLiveIndexSnapshot) {
	t.Helper()
	after := mentionLiveState()
	if before.project != after.project || before.ready != after.ready || before.building != after.building ||
		before.generation != after.generation || !before.built.Equal(after.built) || !slices.Equal(before.entries, after.entries) {
		t.Fatalf("live directory query started or refreshed an unrelated workspace traversal: before=%+v after=%+v", before, after)
	}
}

func mentionLiveWrite(t *testing.T, root, relative string) string {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(relative))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("live mention listing fixture\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func mentionLiveWantText(t *testing.T, view *ui.Tester, present, absent []string) {
	t.Helper()
	for _, text := range present {
		if !view.HasText(text) {
			t.Fatalf("live candidate %q is missing: %v", text, view.Texts())
		}
	}
	for _, text := range absent {
		if view.HasText(text) {
			t.Fatalf("non-current candidate %q is visible: %v", text, view.Texts())
		}
	}
}

func mentionLiveImage(t *testing.T, view *ui.Tester, name string) {
	t.Helper()
	dir := os.Getenv("DSH_MYGO_MENTION_ROOT_EVIDENCE")
	if dir == "" {
		dir = t.ArtifactDir()
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name+".png")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(png.Encode(file, view.Image()), file.Close()); err != nil {
		t.Fatal(err)
	}
	t.Logf("live mention evidence: %s", path)
}
