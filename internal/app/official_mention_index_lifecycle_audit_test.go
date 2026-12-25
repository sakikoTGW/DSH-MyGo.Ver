package app

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// These focused audit cases park a real scan at the cache's publication mutex.
// The fixture supplies a newer settled cache, matching the state after a
// workspace switch, without changing the production scanner or publisher.
func TestMentionIndexLifecycleOldWorkspaceBuildCannotReplaceDifferentWorkspace(t *testing.T) {
	oldRoot, currentRoot := t.TempDir(), t.TempDir()
	mentionLifecycleWrite(t, oldRoot, "old/deep/needle-old.md")
	const currentPath = "current/deep/needle-current.md"
	mentionLifecycleWrite(t, currentRoot, currentPath)
	currentEntries := mentionLifecycleScan(t, currentRoot)
	a := mentionLifecycleDesktop(t, oldRoot)
	release := mentionLifecycleParkPublish(t, a)
	mentionLifecycleSetSettled(currentRoot, currentEntries)
	release()
	mentionLifecycleWaitBuilders(t, false)

	a.project.Path = currentRoot
	mentionLifecycleWant(t, a, "needle", currentPath)
	t.Log("late A scan was discarded while the current workspace remained B")
}

func TestMentionIndexLifecycleOldBuildCannotReplaceReturnedWorkspaceGeneration(t *testing.T) {
	root, interimRoot := t.TempDir(), t.TempDir()
	mentionLifecycleWrite(t, root, "old/deep/needle-old.md")
	a := mentionLifecycleDesktop(t, root)
	release := mentionLifecycleParkPublish(t, a)

	// The old A scan has already read its files and is blocked at publication.
	// Install the B switch state, then the successful A2 result after return.
	mentionLifecycleSetSettled(interimRoot, []mentionEntry{})
	const currentPath = "new/deep/needle-current.md"
	mentionLifecycleWrite(t, root, currentPath)
	currentEntries := mentionLifecycleScan(t, root)
	mentionLifecycleSetSettled(root, currentEntries)
	before := workspaceMentionIndex.built
	release()
	mentionLifecycleWaitBuilders(t, false)

	mentionLifecycleWant(t, a, "needle-current", currentPath)
	workspaceMentionIndex.Lock()
	after := workspaceMentionIndex.built
	workspaceMentionIndex.Unlock()
	if !after.Equal(before) {
		t.Fatalf("an old A build changed the successful A2 timestamp: before=%v after=%v", before, after)
	}
	t.Log("late A1 scan did not replace the already settled A2 result")
}

func mentionLifecycleDesktop(t *testing.T, root string) *desktop {
	t.Helper()
	mentionLifecycleWaitBuilders(t, false)
	workspaceMentionIndex.Lock()
	project, entries := workspaceMentionIndex.project, workspaceMentionIndex.entries
	ready, building, built := workspaceMentionIndex.ready, workspaceMentionIndex.building, workspaceMentionIndex.built
	generation := workspaceMentionIndex.generation
	invalidations, settledAt := workspaceMentionIndex.invalidations, workspaceMentionIndex.settledAt
	owner, sessionID, standalone := workspaceMentionIndex.owner, workspaceMentionIndex.sessionID, workspaceMentionIndex.standalone
	a := &desktop{}
	a.project.Path = root
	workspaceMentionIndex.owner, workspaceMentionIndex.sessionID, workspaceMentionIndex.standalone = nil, "", a.composerDraftState()
	workspaceMentionIndex.project, workspaceMentionIndex.entries = root, nil
	workspaceMentionIndex.ready, workspaceMentionIndex.building = false, true
	workspaceMentionIndex.built = time.Time{}
	workspaceMentionIndex.invalidations, workspaceMentionIndex.settledAt = 0, 0
	workspaceMentionIndex.Unlock()
	t.Cleanup(func() {
		mentionLifecycleWaitBuilders(t, false)
		workspaceMentionIndex.Lock()
		workspaceMentionIndex.project, workspaceMentionIndex.entries = project, entries
		workspaceMentionIndex.ready, workspaceMentionIndex.building, workspaceMentionIndex.built = ready, building, built
		workspaceMentionIndex.generation = generation
		workspaceMentionIndex.invalidations, workspaceMentionIndex.settledAt = invalidations, settledAt
		workspaceMentionIndex.owner, workspaceMentionIndex.sessionID, workspaceMentionIndex.standalone = owner, sessionID, standalone
		workspaceMentionIndex.Unlock()
	})
	return a
}

func mentionLifecycleParkPublish(t *testing.T, a *desktop) func() {
	t.Helper()
	workspaceMentionIndex.Lock()
	locked := true
	release := func() {
		if locked {
			locked = false
			workspaceMentionIndex.Unlock()
		}
	}
	t.Cleanup(release)
	workspaceMentionIndex.generation++
	a.buildMentionIndex(a.project.Path, workspaceMentionIndex.generation)
	mentionLifecycleWaitBuilders(t, true)
	return release
}

// The caller holds the cache mutex; this is a settled-state fixture, not a
// replacement implementation of the production publication condition.
func mentionLifecycleSetSettled(root string, entries []mentionEntry) {
	workspaceMentionIndex.generation++
	workspaceMentionIndex.project, workspaceMentionIndex.entries = root, entries
	workspaceMentionIndex.ready, workspaceMentionIndex.building = true, false
	workspaceMentionIndex.built = time.Now()
	workspaceMentionIndex.settledAt = workspaceMentionIndex.invalidations
}

func mentionLifecycleWaitBuilders(t *testing.T, parked bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		buffer := make([]byte, 1<<20)
		trace := string(buffer[:runtime.Stack(buffer, true)])
		active, blocked := 0, 0
		for _, stack := range strings.Split(trace, "\n\n") {
			if !strings.Contains(stack, "(*desktop).buildMentionIndex.func1()") {
				continue
			}
			active++
			if strings.Contains(stack, "Mutex).Lock") && !strings.Contains(stack, "scanMentionWorkspaceWithError") {
				blocked++
			}
		}
		if parked && active == 1 && blocked == 1 || !parked && active == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("index workers did not reach publication state: wantParked=%v active=%d blocked=%d\n%s", parked, active, blocked, trace)
		}
		runtime.Gosched()
	}
}

func mentionLifecycleWrite(t *testing.T, root, relative string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(relative))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("mention lifecycle fixture\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func mentionLifecycleScan(t *testing.T, root string) []mentionEntry {
	t.Helper()
	entries, err := scanMentionWorkspaceWithError(root)
	if err != nil {
		t.Fatal(err)
	}
	return entries
}

func mentionLifecycleWant(t *testing.T, a *desktop, query, want string) {
	t.Helper()
	entries := a.mentionIndex()
	items := mentionCandidates(a.project.Path, query, entries)
	if len(items) != 1 || items[0].path != want {
		t.Fatalf("current candidate lost after a prior build completed: project=%q query=%q items=%+v entries=%+v; want only %q", a.project.Path, query, items, entries, want)
	}
}
