package app

import (
	"errors"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

// Alpha2 session-reference/index.ts:234-237,474-477 ranks same-directory,
// directory-less, then other-directory Sessions before applying the source cap.
func TestComposerMentionWorkspaceAffinityPrecedesRelevance(t *testing.T) {
	for _, mode := range []string{"keyboard", "pointer"} {
		t.Run(mode, func(t *testing.T) {
			a, view := mentionAffinityFixture52(t, func(root string) []dsh.Session {
				return []dsh.Session{
					{ID: "foreign", Title: "Needle foreign", CWD: filepath.Join(root, "other")},
					{ID: "unknown", Title: "Discuss Needle unknown"},
					{ID: "local", Title: "Discuss Needle local", CWD: root},
				}
			})
			mentionAffinityImage52(t, view, "ranked-menu")
			rows := a.sessionCandidates("needle")
			if got := triggerItemNames(rows); !reflect.DeepEqual(got, []string{"Discuss Needle local", "Discuss Needle unknown", "Needle foreign"}) {
				t.Fatalf("@ must prefer directory affinity over title relevance: %q", got)
			}
			local, localOK := view.Find("Discuss Needle local")
			unknown, unknownOK := view.Find("Discuss Needle unknown")
			foreign, foreignOK := view.Find("Needle foreign")
			if !localOK || !unknownOK || !foreignOK || !(local.Y < unknown.Y && unknown.Y < foreign.Y) {
				t.Fatalf("rendered @ order must match affinity: local=%+v unknown=%+v foreign=%+v visible=%v", local, unknown, foreign, view.Texts())
			}
			if mode == "keyboard" {
				view.Key(0, ui.KeyEnter)
			} else if err := view.Click("Discuss Needle local"); err != nil {
				t.Fatal(err)
			}
			view.Frame()
			assertComposerMentionReference(t, a, composerReference{Kind: composerReferenceSession, ID: "local", Title: "Discuss Needle local"})
			mentionAffinityImage52(t, view, "local-selected")
		})
	}
}

func TestComposerMentionWorkspaceAffinityRanksBeforeSourceCap(t *testing.T) {
	a, view := mentionAffinityFixture52(t, func(root string) []dsh.Session {
		rows := make([]dsh.Session, 0, 51)
		for i := 1; i <= 50; i++ {
			rows = append(rows, dsh.Session{ID: fmt.Sprintf("unknown-%02d", i), Title: fmt.Sprintf("Needle unknown %02d", i)})
		}
		return append(rows, dsh.Session{ID: "local-last", Title: "Discuss Needle local last", CWD: root})
	})
	mentionAffinityImage52(t, view, "bounded-menu")
	rows := a.sessionCandidates("needle")
	if len(rows) != 50 || rows[0].sessionID != "local-last" || rows[49].sessionID != "unknown-49" {
		t.Fatalf("a same-directory Session must survive the 50-row source cap: rows=%+v", rows)
	}
	if !view.HasText("Discuss Needle local last") {
		t.Fatalf("highest-affinity Session is missing from the real menu: %v", view.Texts())
	}
	view.Key(0, ui.KeyEnter)
	view.Frame()
	assertComposerMentionReference(t, a, composerReference{Kind: composerReferenceSession, ID: "local-last", Title: "Discuss Needle local last"})
	mentionAffinityImage52(t, view, "bounded-selected")
}

func TestComposerMentionWorkspaceAffinityRetainsRelevanceAndStableTies(t *testing.T) {
	a, view := mentionAffinityFixture52(t, func(root string) []dsh.Session {
		return []dsh.Session{
			{ID: "local-substring", Title: "Discuss Needle", CWD: root},
			{ID: "unknown-prefix", Title: "Needle unknown"},
			{ID: "local-prefix-first", Title: "Needle first", CWD: root},
			{ID: "local-prefix-second", Title: "Needle second", CWD: root},
		}
	})
	mentionAffinityImage52(t, view, "relevance-menu")
	rows := a.sessionCandidates("needle")
	if got := triggerItemNames(rows); !reflect.DeepEqual(got, []string{"Needle first", "Needle second", "Discuss Needle", "Needle unknown"}) {
		t.Fatalf("affinity groups must retain title relevance and source order on ties: %q", got)
	}
	view.Key(0, ui.KeyDown)
	view.Frame()
	view.Key(0, ui.KeyDown)
	view.Frame()
	view.Key(0, ui.KeyEnter)
	view.Frame()
	assertComposerMentionReference(t, a, composerReference{Kind: composerReferenceSession, ID: "local-substring", Title: "Discuss Needle"})
	mentionAffinityImage52(t, view, "substring-selected")
}

func mentionAffinityFixture52(t *testing.T, sessions func(string) []dsh.Session) (*desktop, *ui.Tester) {
	t.Helper()
	mentionIndexOwnerPreserve(t)
	a := &desktop{sessionID: "affinity-current", focusInput: true}
	a.project.Path = t.TempDir()
	a.settings.locale = "en-US"
	a.sessions = append([]dsh.Session{{ID: a.sessionID, Title: "Needle current", CWD: a.project.Path}}, sessions(a.project.Path)...)
	view := newComposerTester(a, 900, 700)
	view.SetLocale("en-US")
	view.Frame()
	view.Type("@needle")
	view.Frame()
	return a, view
}

func mentionAffinityImage52(t *testing.T, view *ui.Tester, stage string) {
	t.Helper()
	directory := os.Getenv("DSH_MYGO_MENTION_AFFINITY_EVIDENCE")
	if directory == "" {
		directory = filepath.Join(t.ArtifactDir(), "mention-affinity")
	}
	if err := os.MkdirAll(directory, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(directory, strings.ReplaceAll(t.Name(), "/", "-")+"-"+stage+".png")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(png.Encode(file, view.Image()), file.Close()); err != nil {
		t.Fatal(err)
	}
	t.Logf("real composer ui.Tester frame: %s", path)
}
