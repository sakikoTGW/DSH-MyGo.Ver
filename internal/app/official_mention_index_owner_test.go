package app

import (
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

// A nested match cannot come from the menu's live root-directory fallback.
// The workspace changes inside the TTL so only an owner change can refresh it.
func TestMentionIndexOwnerSessionSwitchUsesFreshNestedFiles(t *testing.T) {
	root := t.TempDir()
	mentionIndexOwnerPreserve(t)
	oldPath, newPath := "before/deep/needle-before.md", "after/deep/needle-after.md"
	mentionIndexRetryWrite(t, root, oldPath)
	a := &desktop{sessionID: "agent-before", focusInput: true}
	a.project.Path = root
	a.mentionIndex()
	mentionIndexRetryWait(t)
	view := newComposerTester(a, 900, 700)
	view.Frame()
	view.Type("@needle")
	view.Frame()
	if !view.HasText("needle-before.md") {
		t.Fatalf("original Agent did not show its nested file: %v", view.Texts())
	}
	mentionIndexOwnerImage(t, view, "session-before")

	// Remove only this test-owned absolute file, then replace the nested match.
	removed := filepath.Join(root, filepath.FromSlash(oldPath))
	if err := os.Remove(removed); err != nil {
		t.Fatal(err)
	}
	mentionIndexRetryWrite(t, root, newPath)
	a.sessionID = "agent-after"
	if entries := a.mentionIndex(); entries != nil {
		t.Fatalf("new Agent reused the previous Agent's warm index: %+v", entries)
	}
	mentionIndexRetryWait(t)
	view.Frame()
	if !view.HasText("needle-after.md") || view.HasText("needle-before.md") {
		t.Fatalf("new Agent's composer did not show its fresh nested match: %v", view.Texts())
	}
	mentionIndexOwnerImage(t, view, "session-after")
}

func TestMentionIndexOwnerHostSwitchDoesNotReuseSameSessionIndex(t *testing.T) {
	root := t.TempDir()
	mentionIndexOwnerPreserve(t)
	mentionIndexRetryWrite(t, root, "first/deep/needle-first.md")
	a := &desktop{client: &dsh.Client{}, sessionID: "same-session"}
	a.project.Path = root
	a.mentionIndex()
	mentionIndexRetryWait(t)
	mentionIndexRetryWrite(t, root, "second/deep/needle-second.md")

	// A stable owner still shares its warm traversal inside the refresh period.
	if got := mentionCandidates(root, "needle-second", a.mentionIndex()); len(got) != 0 {
		t.Fatalf("stable owner unexpectedly discarded its warm index: %+v", got)
	}
	a.client = &dsh.Client{}
	if entries := a.mentionIndex(); entries != nil {
		t.Fatalf("replacement Host reused the previous Host's index: %+v", entries)
	}
	mentionIndexRetryWait(t)
	mentionIndexRetryWantPath(t, root, a.mentionIndex(), "needle-second", "second/deep/needle-second.md")
}

func TestMentionIndexOwnerDisconnectedComposersDoNotShareIndex(t *testing.T) {
	root := t.TempDir()
	mentionIndexOwnerPreserve(t)
	mentionIndexRetryWrite(t, root, "first/deep/needle-first.md")
	a := &desktop{sessionID: "same-session"}
	a.project.Path = root
	a.mentionIndex()
	mentionIndexRetryWait(t)
	mentionIndexRetryWrite(t, root, "second/deep/needle-second.md")
	b := &desktop{sessionID: "same-session"}
	b.project.Path = root
	if entries := b.mentionIndex(); entries != nil {
		t.Fatalf("disconnected composer reused another composer's index: %+v", entries)
	}
	mentionIndexRetryWait(t)
	mentionIndexRetryWantPath(t, root, b.mentionIndex(), "needle-second", "second/deep/needle-second.md")
}

func mentionIndexOwnerPreserve(t *testing.T) {
	t.Helper()
	mentionLifecycleWaitBuilders(t, false)
	workspaceMentionIndex.Lock()
	project, entries := workspaceMentionIndex.project, workspaceMentionIndex.entries
	ready, building, built := workspaceMentionIndex.ready, workspaceMentionIndex.building, workspaceMentionIndex.built
	generation := workspaceMentionIndex.generation
	invalidations, settledAt := workspaceMentionIndex.invalidations, workspaceMentionIndex.settledAt
	owner, sessionID, standalone := workspaceMentionIndex.owner, workspaceMentionIndex.sessionID, workspaceMentionIndex.standalone
	workspaceMentionIndex.project, workspaceMentionIndex.entries = "", nil
	workspaceMentionIndex.ready, workspaceMentionIndex.building = false, false
	workspaceMentionIndex.built = time.Time{}
	workspaceMentionIndex.invalidations, workspaceMentionIndex.settledAt = 0, 0
	workspaceMentionIndex.owner, workspaceMentionIndex.sessionID = nil, ""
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
}

func mentionIndexOwnerImage(t *testing.T, view *ui.Tester, name string) {
	t.Helper()
	dir := os.Getenv("DSH_MYGO_MENTION_OWNER_EVIDENCE")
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
	t.Logf("mention owner evidence: %s", path)
}
