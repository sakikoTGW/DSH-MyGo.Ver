package app

import (
	"errors"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"dsh-mygo/internal/host/dsh"

	"github.com/egoist/mygo/ui"
)

// Alpha2 session-reference/src/config.ts:5-6 defaults to 50; index.ts:237,311
// caps that source before ui-reference/src/client/index.ts:141-145 composes @.
// Drive composerCard itself so a second cap in tracking or rendering fails too.
func TestComposerMentionSessionCap21stMatchingSessionRendered(t *testing.T) {
	for _, mode := range []string{"keyboard", "scroll-pointer"} {
		t.Run(mode, func(t *testing.T) {
			a, view := mentionSessionCapFixture(t, 21)
			first, ok := view.Find(mentionSessionCapTitle(1))
			if !ok {
				t.Fatalf("first matching Session is not rendered: %v", view.Texts())
			}
			if mode == "keyboard" {
				for i := 0; i < 20; i++ {
					view.Key(0, ui.KeyDown)
					view.Frame()
				}
			} else {
				view.Scroll(first.X+first.W/2, first.Y+first.H/2, 0, 2000)
				view.Frame()
			}
			mentionSessionCapScreenshot(t, view, "21-"+mode+"-menu.png")
			last, ok := view.Find(mentionSessionCapTitle(21))
			items := a.composerTriggerItems(inputTriggerHit{trigger: '@', query: "Parity48"}, true)
			if !ok {
				t.Fatalf("21st matching Session %q is missing after %s; composed @ rows=%d; rendered=%v", mentionSessionCapTitle(21), mode, len(items), view.Texts())
			}
			if last.W <= 0 || last.H <= 0 || last.Y < 0 || last.Y+last.H > 700 {
				t.Fatalf("21st Session is outside the rendered viewport: %+v", last)
			}
			if len(items) != 21 || items[20].sessionID != mentionSessionCapID(21) || items[20].path != "" {
				t.Fatalf("composed @ list must retain 21 Session rows and their IDs: %+v", items)
			}
			if mode == "keyboard" {
				view.Key(0, ui.KeyEnter)
			} else if err := view.Click(mentionSessionCapTitle(21)); err != nil {
				t.Fatalf("21st Session is not pointer-selectable: %v", err)
			}
			view.Frame()
			assertComposerMentionReference(t, a, composerReference{Kind: composerReferenceSession, ID: mentionSessionCapID(21), Title: mentionSessionCapTitle(21)})
			mentionSessionCapScreenshot(t, view, "21-"+mode+"-selected.png")
			t.Logf("rendered %s selected Session 21 with own ID=%q; composed rows=%d; prompt=%q", mode, a.composerDraftReferences()[0].ID, len(items), a.composerPromptText())
		})
	}
}

func TestComposerMentionSessionCapRetains50UpperBoundRendered(t *testing.T) {
	a, view := mentionSessionCapFixture(t, 51)
	// Up from the first candidate wraps to the last supplied row. The actual
	// menu must end at Session 50 even though 51 Sessions match the query.
	view.Key(0, ui.KeyUp)
	view.Frame()
	mentionSessionCapScreenshot(t, view, "51-matches-last-menu.png")
	items := a.composerTriggerItems(inputTriggerHit{trigger: '@', query: "Parity48"}, true)
	if !view.HasText(mentionSessionCapTitle(50)) || view.HasText(mentionSessionCapTitle(51)) || len(items) != 50 {
		t.Fatalf("51 matching Sessions must render exactly 50 candidates; composed @ rows=%d; rendered=%v", len(items), view.Texts())
	}
	view.Key(0, ui.KeyEnter)
	view.Frame()
	assertComposerMentionReference(t, a, composerReference{Kind: composerReferenceSession, ID: mentionSessionCapID(50), Title: mentionSessionCapTitle(50)})
	mentionSessionCapScreenshot(t, view, "51-matches-selected-50.png")
	t.Logf("51 matching Sessions produced %d composed @ rows; wrapped keyboard pick retained last ID=%q", len(items), a.composerDraftReferences()[0].ID)
}

func TestComposerMentionSessionCapPreservesFileAndCommandLimits(t *testing.T) {
	a := &desktop{sessionID: "current", sessions: mentionSessionCapSessions(51)}
	a.project.Path = t.TempDir()
	for i := 1; i <= 21; i++ {
		path := filepath.Join(a.project.Path, fmt.Sprintf("file-%02d.txt", i))
		if err := os.WriteFile(path, []byte("candidate\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	items := a.composerTriggerItems(inputTriggerHit{trigger: '@'}, true)
	files, sessions := 0, 0
	for _, item := range items {
		if item.path != "" {
			files++
		}
		if item.sessionID != "" {
			sessions++
		}
	}
	if files != 20 || sessions != 50 || len(items) != 70 {
		t.Fatalf("composed @ must retain independent source caps, got files=%d Sessions=%d total=%d; want 20+50=70", files, sessions, len(items))
	}
	commands := make([]dsh.CommandDescriptor, 21)
	for i := range commands {
		commands[i].Name = fmt.Sprintf("command-%02d", i+1)
	}
	if got := len(hostSlashCandidates(commands, "", true, true, "")); got != 20 {
		t.Fatalf("unrelated / command candidate cap=%d, want 20", got)
	}
	t.Logf("composed @ retains files=%d + Sessions=%d = %d; / command source remains 20", files, sessions, len(items))
}

func mentionSessionCapFixture(t *testing.T, count int) (*desktop, *ui.Tester) {
	t.Helper()
	a := &desktop{sessionID: "parity48-current", sessions: mentionSessionCapSessions(count), focusInput: true}
	a.project.Path = t.TempDir()
	a.settings.locale = "en-US"
	entries, err := os.ReadDir(a.project.Path)
	if err != nil || len(entries) != 0 {
		t.Fatalf("Session-only menu requires an empty workspace: entries=%v err=%v", entries, err)
	}
	view := newComposerTester(a, 900, 700)
	view.SetLocale("en-US")
	view.Frame()
	view.Type("@Parity48")
	view.Frame()
	t.Logf("actual composerCard typed @Parity48 with %d matching Sessions and no workspace files", count)
	return a, view
}

func mentionSessionCapSessions(count int) []dsh.Session {
	sessions := make([]dsh.Session, count)
	for i := range sessions {
		sessions[i] = dsh.Session{ID: mentionSessionCapID(i + 1), Title: mentionSessionCapTitle(i + 1)}
	}
	return sessions
}

func mentionSessionCapID(index int) string { return fmt.Sprintf("parity48-session-id-%02d", index) }

func mentionSessionCapTitle(index int) string { return fmt.Sprintf("Parity48 Session %02d", index) }

func mentionSessionCapScreenshot(t *testing.T, view *ui.Tester, name string) {
	t.Helper()
	directory := os.Getenv("DSH_MENTION_SESSION_CAP_EVIDENCE")
	if directory == "" {
		directory = filepath.Join("..", "..", ".research", "evidence", "parity48", "mention-session-cap")
	}
	if err := os.MkdirAll(directory, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(directory, name)
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(png.Encode(file, view.Image()), file.Close()); err != nil {
		t.Fatal(err)
	}
	t.Logf("ui.Tester frame: %s", path)
}
