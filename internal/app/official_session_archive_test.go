package app

import (
	"testing"

	"dsh-mygo/internal/core/workspace"
	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

// Render the whole window. The welcome and onboarding gates run before the
// conversation pane, so rendering just the composer cannot catch this regression.
func TestArchiveCurrentSessionKeepsWorkbench(t *testing.T) {
	for _, status := range []string{"signed-out", "credential-stored"} {
		t.Run(status, func(t *testing.T) {
			a := readingDesktop(t, readingMessages(1))
			a.sidebarCollapsed = false
			a.settings.modelsClient = a.client
			a.account.view = &accountView{Status: status}
			a.welcomeKeyForm().presenceChecked = true
			a.sessions = []dsh.Session{{ID: a.sessionID, Title: a.sessionTitle, State: "ready"}}
			a.project.SessionID = a.sessionID
			if err := a.store.SetSession(a.project.Path, a.sessionID); err != nil {
				t.Fatal(err)
			}
			view := ui.NewTester(a.view, 1200, 780)
			view.SetLocale("zh-CN")
			view.Frame()
			if !view.HasText("核对版本记录") {
				t.Fatalf("session not visible before archive: %q", view.Texts())
			}
			view.CodeDown(ui.Ctrl|ui.Shift, ui.CodeKeyA)
			view.CodeUp(ui.Ctrl|ui.Shift, ui.CodeKeyA)
			view.Frame()
			view.Frame()
			readingShot(t, view, "archive-"+status)
			if !a.archivedSessions["reading"] || a.sessionID != "" {
				t.Fatalf("archive did not retire the session: %q", a.notice)
			}
			if _, ok := view.Find("消息"); !ok || !view.HasText("新会话") || a.welcomeActive() || a.onboardingActive() {
				t.Fatalf("archive replaced the workbench: %q", view.Texts())
			}
			if a.account.view.Status != status || a.readOnboardingProgress().Completion != "" {
				t.Fatal("archive changed account or onboarding progress")
			}
		})
	}
}

func TestArchiveOtherSessionPreservesCurrentConversation(t *testing.T) {
	a := readingDesktop(t, readingMessages(1))
	a.sessions = []dsh.Session{{ID: "reading"}, {ID: "other"}}
	a.setComposerDraftText("还没发出的消息")
	a.requestSessionArchive("other")
	if !a.archivedSessions["other"] || a.sessionID != "reading" || !a.hasChatHistory() ||
		a.composerDraftText() != "还没发出的消息" || a.welcomeDismissed {
		t.Fatal("archiving a background conversation changed the active workbench")
	}
}

// TestArchiveSessionClearsPinAndSelection proves a quiet archive clears the pin,
// saves the archive, and leaves the open Session (official workspace README:66,
// :101).
func TestArchiveSessionClearsPinAndSelection(t *testing.T) {
	a := &desktop{project: workspace.Project{Path: "/w"}}
	a.sessions = []dsh.Session{{ID: "s1", State: "ready"}}
	a.sessionID = "s1"
	a.pinnedSessions = map[string]bool{"s1": true}
	a.pinnedOrder = []string{"s1"}
	a.transcript.rows = []transcriptMessage{{ID: "x"}}

	if _, err := a.archiveSession("s1", false); err != nil {
		t.Fatalf("archive: %v", err)
	}
	if !a.archivedSessions["s1"] {
		t.Fatal("the Session was not archived")
	}
	if a.pinnedSessions["s1"] {
		t.Fatal("archiving kept the pin")
	}
	if a.sessionID != "" || len(a.transcript.rows) != 0 {
		t.Fatalf("the archived Session stayed open: id=%q rows=%d", a.sessionID, len(a.transcript.rows))
	}
}

// TestArchiveSessionRefusesRunningWork proves running work blocks the archive
// instead of hiding it.
func TestArchiveSessionRefusesRunningWork(t *testing.T) {
	a := &desktop{}
	a.sessions = []dsh.Session{{ID: "s1", State: "running"}}
	activity, err := a.archiveSession("s1", false)
	if err != nil {
		t.Fatalf("archive: %v", err)
	}
	if len(activity) == 0 {
		t.Fatal("running work did not block the archive")
	}
	if a.archivedSessions["s1"] {
		t.Fatal("the Session was archived while running")
	}
}

// TestRequestArchiveAsksForConfirmation proves the blocked path opens the
// confirmation instead of dropping the request.
func TestRequestArchiveAsksForConfirmation(t *testing.T) {
	a := &desktop{}
	a.sessions = []dsh.Session{{ID: "s1", State: "running"}}
	a.requestSessionArchive("s1")
	if a.archiveConfirmID != "s1" {
		t.Fatalf("confirm = %q, want s1", a.archiveConfirmID)
	}
	if len(a.archiveActivity) == 0 {
		t.Fatal("the confirmation lists no activity")
	}
}

// TestUnarchiveSessionKeepsThePinCleared proves unarchiving does not restore a
// pin that the archive cleared.
func TestUnarchiveSessionKeepsThePinCleared(t *testing.T) {
	a := &desktop{}
	a.archivedSessions = map[string]bool{"s1": true}
	a.pinnedSessions = map[string]bool{}
	a.unarchiveSession("s1")
	if a.archivedSessions["s1"] {
		t.Fatal("the Session stayed archived")
	}
	if a.pinnedSessions["s1"] {
		t.Fatal("unarchiving restored the pin")
	}
}
