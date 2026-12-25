package app

import (
	"errors"
	"image/png"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// The root and its parked sibling are owned by this test. A nested-only match
// cannot come from mentionCandidates' live workspace-root fallback.
func TestMentionIndexFailedRefreshKeepsStaleNestedAndRetriesImmediately(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "workspace")
	parked := filepath.Join(parent, "parked-workspace")
	oldPath := "old/deep/needle-old.md"
	newPath := "replacement/deep/needle-new.md"
	mentionIndexRetryWrite(t, root, oldPath)
	a := mentionIndexRetryDesktop(t, root)
	a.mentionIndex()
	warm := mentionIndexRetryWait(t)
	mentionIndexRetryWantPath(t, root, a.mentionIndex(), "needle", oldPath)

	a.focusInput = true
	view := newComposerTester(a, 900, 700)
	view.Frame()
	view.Type("@needle")
	view.Frame()
	if !view.HasText("needle-old.md") {
		t.Fatalf("warm nested candidate missing from composer: %v", view.Texts())
	}

	staleBuilt := time.Now().Add(-mentionIndexRefresh - time.Second)
	workspaceMentionIndex.Lock()
	workspaceMentionIndex.built = staleBuilt
	workspaceMentionIndex.Unlock()
	if err := os.Rename(root, parked); err != nil {
		t.Fatal(err)
	}
	mentionIndexRetryWantPath(t, root, a.mentionIndex(), "needle", oldPath)
	failed := mentionIndexRetryWait(t)
	if !failed.ready || !failed.built.Equal(staleBuilt) || !slices.Equal(failed.entries, warm.entries) {
		t.Fatalf("failed refresh replaced settled index: ready=%v built=%v entries=%+v", failed.ready, failed.built, failed.entries)
	}
	mentionIndexRetryWantPath(t, root, failed.entries, "needle", oldPath)
	view.Frame()
	if !view.HasText("needle-old.md") {
		t.Fatalf("failed refresh hid stale nested candidate: %v", view.Texts())
	}
	mentionIndexRetryImage(t, view, "stale-nested")
	mentionIndexRetryWait(t)

	// Replace the missing root with different nested content. One query must
	// launch the retry; the wait below only observes the in-flight build.
	mentionIndexRetryWrite(t, root, newPath)
	mentionIndexRetryWantPath(t, root, a.mentionIndex(), "needle", oldPath)
	recovered := mentionIndexRetryWait(t)
	mentionIndexRetryWantPath(t, root, recovered.entries, "needle", newPath)
	if !recovered.ready || !recovered.built.After(staleBuilt) {
		t.Fatalf("successful retry did not settle: ready=%v built=%v", recovered.ready, recovered.built)
	}
	view.Frame()
	if !view.HasText("needle-new.md") || view.HasText("needle-old.md") {
		t.Fatalf("recovered composer did not replace stale nested result: %v", view.Texts())
	}
	mentionIndexRetryImage(t, view, "recovered-nested")
}

func TestMentionIndexFirstBuildFailureRetriesImmediately(t *testing.T) {
	root := filepath.Join(t.TempDir(), "workspace")
	if entries, err := scanMentionWorkspaceWithError(root); !errors.Is(err, fs.ErrNotExist) || entries != nil {
		t.Fatalf("missing root scan = %+v, %v; want original missing-root error", entries, err)
	}
	a := mentionIndexRetryDesktop(t, root)
	if got := a.mentionIndex(); got != nil {
		t.Fatalf("first failed build returned an index: %+v", got)
	}
	failed := mentionIndexRetryWait(t)
	if failed.ready || failed.entries != nil || !failed.built.IsZero() {
		t.Fatalf("first failure settled an index: ready=%v built=%v entries=%+v", failed.ready, failed.built, failed.entries)
	}
	mentionIndexRetryWantPath(t, root, failed.entries, "needle", "")

	want := "restored/deep/needle-first.md"
	mentionIndexRetryWrite(t, root, want)
	a.mentionIndex()
	recovered := mentionIndexRetryWait(t)
	mentionIndexRetryWantPath(t, root, recovered.entries, "needle", want)
	if !recovered.ready || recovered.built.IsZero() {
		t.Fatalf("retry did not make the first index ready: ready=%v built=%v", recovered.ready, recovered.built)
	}
}

func TestMentionIndexReadableEmptyRootSettlesSuccessfully(t *testing.T) {
	root := t.TempDir()
	entries, err := scanMentionWorkspaceWithError(root)
	if err != nil || entries == nil || len(entries) != 0 {
		t.Fatalf("readable empty root scan = %+v, %v; want a successful empty index", entries, err)
	}
	a := mentionIndexRetryDesktop(t, root)
	a.mentionIndex()
	settled := mentionIndexRetryWait(t)
	if !settled.ready || settled.built.IsZero() || settled.entries == nil || len(settled.entries) != 0 {
		t.Fatalf("empty root did not settle: ready=%v built=%v entries=%+v", settled.ready, settled.built, settled.entries)
	}
	if got := a.mentionIndex(); got == nil || len(got) != 0 {
		t.Fatalf("ready empty root lost its cached empty result: %+v", got)
	}
	if current := mentionIndexRetryState(); current.building || !current.built.Equal(settled.built) {
		t.Fatalf("fresh empty index triggered another build: building=%v built=%v", current.building, current.built)
	}
}

type mentionIndexRetrySnapshot struct {
	project  string
	entries  []mentionEntry
	ready    bool
	building bool
	built    time.Time
}

func mentionIndexRetryState() mentionIndexRetrySnapshot {
	workspaceMentionIndex.Lock()
	defer workspaceMentionIndex.Unlock()
	return mentionIndexRetrySnapshot{
		project: workspaceMentionIndex.project, entries: workspaceMentionIndex.entries,
		ready: workspaceMentionIndex.ready, building: workspaceMentionIndex.building,
		built: workspaceMentionIndex.built,
	}
}

func mentionIndexRetryWait(t *testing.T) mentionIndexRetrySnapshot {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		state := mentionIndexRetryState()
		if !state.building {
			return state
		}
		if time.Now().After(deadline) {
			t.Fatalf("mention index build did not finish for %q", state.project)
		}
		time.Sleep(time.Millisecond)
	}
}

func mentionIndexRetryDesktop(t *testing.T, root string) *desktop {
	t.Helper()
	// Tests in this package do not use t.Parallel. Preserve the shared cache and
	// wait for each build before restoring it so no test-owned scan leaks out.
	saved := mentionIndexRetryWait(t)
	workspaceMentionIndex.Lock()
	workspaceMentionIndex.project, workspaceMentionIndex.entries = root, nil
	workspaceMentionIndex.ready, workspaceMentionIndex.building = false, false
	workspaceMentionIndex.built = time.Time{}
	workspaceMentionIndex.Unlock()
	t.Cleanup(func() {
		mentionIndexRetryWait(t)
		workspaceMentionIndex.Lock()
		workspaceMentionIndex.project, workspaceMentionIndex.entries = saved.project, saved.entries
		workspaceMentionIndex.ready, workspaceMentionIndex.building = saved.ready, saved.building
		workspaceMentionIndex.built = saved.built
		workspaceMentionIndex.Unlock()
	})
	a := &desktop{}
	a.project.Path = root
	return a
}

func mentionIndexRetryWrite(t *testing.T, root, relative string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(relative))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("mention index retry fixture\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func mentionIndexRetryWantPath(t *testing.T, root string, entries []mentionEntry, query, want string) {
	t.Helper()
	items := mentionCandidates(root, query, entries)
	if want == "" {
		if len(items) != 0 {
			t.Fatalf("query %q returned %+v; want no candidates", query, items)
		}
		return
	}
	if len(items) != 1 || items[0].path != want {
		t.Fatalf("query %q returned %+v; want only %q", query, items, want)
	}
}

func mentionIndexRetryImage(t *testing.T, view *ui.Tester, name string) {
	t.Helper()
	dir := os.Getenv("DSH_MYGO_MENTION_RETRY_EVIDENCE")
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
	t.Logf("mention retry evidence: %s", path)
}
