package app

import "testing"

func TestSessionNotificationNavigationPreservesDraftAcrossWorkspaces(t *testing.T) {
	f := newWorkspaceNavigationFixture56(t)
	assertSavedDraft := func(want string) {
		t.Helper()
		for _, project := range f.a.store.Snapshot().Projects {
			if project.Path == f.first.Path {
				if got := project.ComposerDraft("lists-a").Text; got != want {
					t.Fatalf("source draft saved as %q, want %q", got, want)
				}
				return
			}
		}
		t.Fatal("source workspace disappeared")
	}

	f.a.setComposerDraftText("先核对版本号")
	notes := captureSessionNotifications(f.a)
	f.a.dispatchHostEvent(&projectRuntime{client: f.client}, notificationEnd("lists-b", 1, "completed"))
	if len(*notes) != 1 || (*notes)[0].title != "乙缓存会话" || f.a.opening {
		t.Fatal("background event failed to identify the workspace or navigated without a click")
	}
	(*notes)[0].click()
	if !(*notes)[0].closed {
		t.Fatal("clicked notification was retained")
	}
	open := nextWorkspaceNavigation56(t, f, "open")
	if open.CWD != f.second.Path || open.SessionID != "lists-b" {
		t.Fatalf("notification opened the wrong target: %+v", open)
	}
	assertSavedDraft("先核对版本号")
	if f.a.store.Snapshot().SelectedPath != f.first.Path {
		t.Fatal("notification selected the target before the Host replied")
	}
	f.a.setComposerDraftText("先核对版本号，再检查安装包")
	assertWorkspaceNavigationPair56(t, f, f.first.Path, "lists-a", "先核对版本号，再检查安装包", "甲会话原有正文")

	releaseWorkspaceNavigation56(t, f, open, "乙缓存会话", "乙会话目标正文")
	settleWorkspaceNavigation56(t, f, func() bool { return !f.a.opening && f.a.sessionID == "lists-b" })
	assertWorkspaceNavigationPair56(t, f, f.second.Path, "lists-b", "乙独立草稿", "乙会话目标正文")
	assertSavedDraft("先核对版本号，再检查安装包")
	finishWorkspaceNavigationList56(t, f, f.second.Path, "lists-b", "乙缓存会话")
	if got := f.requests(t); len(got) != 2 {
		t.Fatalf("expected only open and list for the notification target, got %+v", got)
	}
}

func TestSessionNotificationNavigationRejectsStaleTargets(t *testing.T) {
	for _, target := range []string{"archived-session", "removed-workspace"} {
		t.Run(target, func(t *testing.T) {
			f := newWorkspaceNavigationFixture56(t)
			if target == "archived-session" {
				f.a.archivedSessions = map[string]bool{"lists-b": true}
			} else {
				// Keep the cached session row to verify it cannot resurrect the workspace.
				if err := f.a.store.Delete(f.second.Path); err != nil {
					t.Fatal(err)
				}
				f.a.projects = f.a.store.Snapshot().Projects
			}
			f.a.setComposerDraftText("保留这份草稿")
			f.a.openSessionNotification(f.second.Path, "lists-b")
			if f.a.opening || f.a.sessionNavigation != nil || f.a.store.Snapshot().SelectedPath != f.first.Path {
				t.Fatal("stale notification started a navigation or changed the selected workspace")
			}
			assertWorkspaceNavigationPair56(t, f, f.first.Path, "lists-a", "保留这份草稿", "甲会话原有正文")
			if got := f.requests(t); len(got) != 0 {
				t.Fatalf("stale notification reached the Host: %+v", got)
			}
		})
	}
}
