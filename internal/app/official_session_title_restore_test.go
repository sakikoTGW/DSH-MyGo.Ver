package app

import (
	"testing"

	"dsh-mygo/internal/host/dsh"
)

// TestShowSessionUsesKnownTitleWhenHostTitleIsMissing covers the saved
// Session reopen race: the list already has the title while the Host opens the
// Session with no title (or its untitled placeholder). The header must not stay
// on 新会话, while a genuinely new Host title must still win.
func TestShowSessionUsesKnownTitleWhenHostTitleIsMissing(t *testing.T) {
	for _, test := range []struct {
		name, hostTitle, rowTitle, want string
	}{
		{name: "empty host title", rowTitle: "恢复的会话标题", want: "恢复的会话标题"},
		{name: "untitled host placeholder", hostTitle: "新会话", rowTitle: "恢复的会话标题", want: "恢复的会话标题"},
		{name: "live host title wins", hostTitle: "新的真实标题", rowTitle: "旧列表标题", want: "新的真实标题"},
		{name: "no known title", want: ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			a, _, _ := workspaceSwitchFixture(t)
			a.window = nil
			a.running, a.sending = map[string]bool{}, map[string]bool{}
			a.sessionNames = map[string]string{}
			a.sessions = []dsh.Session{{ID: "saved", Title: test.rowTitle}}
			a.showSession(dsh.Session{ID: "saved", Title: test.hostTitle})
			if a.sessionTitle != test.want {
				t.Fatalf("sessionTitle = %q, want %q", a.sessionTitle, test.want)
			}
		})
	}
}

func TestKnownSessionTitleFallsBackToWorkspaceCache(t *testing.T) {
	a := &desktop{workspaceSessions: map[string][]dsh.Session{
		"project": {{ID: "saved", Title: "磁盘列表标题"}},
	}}
	if got := a.knownSessionTitle("saved"); got != "磁盘列表标题" {
		t.Fatalf("workspace cache title = %q, want 磁盘列表标题", got)
	}
	a.sessionNames = map[string]string{"saved": "重命名标题"}
	if got := a.knownSessionTitle("saved"); got != "重命名标题" {
		t.Fatalf("renamed title = %q, want 重命名标题", got)
	}
}
