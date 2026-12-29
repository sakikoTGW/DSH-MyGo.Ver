package app

import (
	"context"
	"slices"
	"time"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

// sessionArchiveActivity names one running piece of work that blocks archiving,
// mirroring the Host's workspace/session-active details.
type sessionArchiveActivity struct {
	Kind string
}

// archiveSession applies the official archive flow (workspace README:101):
// running work refuses the archive unless the caller confirmed stopping it, and
// a successful archive clears the pin, saves the state and leaves the main
// selection when it archived the open Session.
//
// It returns the blocking activity when the archive needs confirmation.
func (a *desktop) archiveSession(id string, stopActivity bool) ([]sessionArchiveActivity, error) {
	if id == "" {
		return nil, nil
	}
	a.existsOrInitSessionState()
	if a.archivedSessions == nil {
		a.archivedSessions = map[string]bool{}
	}
	path, session, known := a.knownSessionOwner(id)
	if !known {
		return nil, &archiveError{code: "session/not-found", message: "session 不在已注册的工作区里"}
	}
	activity := a.sessionArchiveActivity(id, session)
	if len(activity) > 0 && !stopActivity {
		return activity, nil
	}
	if len(activity) > 0 {
		client := a.client
		if client == nil {
			return nil, &archiveError{code: "session/owner-offline", message: "会话所属工作区未连接，无法停止任务"}
		}
		ctx, cancel := context.WithTimeout(a.appContext(), 15*time.Second)
		defer cancel()
		if err := client.Cancel(ctx, id); err != nil {
			return nil, &archiveError{code: "session/cancel-failed", message: "停止任务失败：" + err.Error()}
		}
	}
	return nil, a.commitSessionArchive(path, id, true)
}

// The sidebar and uiWorkspace must retire the same selection. A different
// workspace can still remember this row even when it isn't currently displayed.
func (a *desktop) commitSessionArchive(path, id string, clearSelection bool) error {
	current := clearSelection && path == a.project.Path && (a.sessionID == id || a.sessionID == "" && a.project.SessionID == id)
	if current && !a.flushDraft() {
		return &archiveError{code: "workspace/save-draft", message: a.notice}
	}
	// Persist the proposed document without publishing it to the sidebar or
	// retiring the file owner. A failed write must leave the live page usable.
	document := a.sessionStateDocument()
	document.PinnedSessions = slices.DeleteFunc(document.PinnedSessions, func(pinned string) bool { return pinned == id })
	if index, found := slices.BinarySearch(document.ArchivedSessions, id); !found {
		document.ArchivedSessions = slices.Insert(document.ArchivedSessions, index, id)
	}
	if err := a.writeSessionState(document); err != nil {
		return &archiveError{code: "workspace/save-archive", message: "保存会话状态失败。" + err.Error()}
	}
	if clearSelection && a.store != nil && path != "" {
		for _, p := range a.store.Snapshot().Projects {
			if p.Path != path || p.SessionID != id {
				continue
			}
			if err := a.store.SetSession(path, ""); err != nil {
				message := "清除当前会话失败：" + err.Error()
				if rollback := a.writeSessionState(a.sessionStateDocument()); rollback != nil {
					message += "。恢复归档状态失败：" + rollback.Error()
				}
				return &archiveError{code: "workspace/save-selection", message: message}
			}
			a.projects = a.store.Snapshot().Projects
			if path == a.project.Path {
				for _, updated := range a.projects {
					if updated.Path == path {
						a.project = updated
						break
					}
				}
			}
			break
		}
	}
	if current {
		if err := a.leaveArchivedSession(); err != nil {
			return err
		}
	}
	if n := a.sessionNavigation; n != nil && n.path == path && n.id == id {
		a.cancelSessionNavigation()
	}
	if a.requestedSession == id {
		a.requestedSession = ""
	}
	if a.archivedSessions == nil {
		a.archivedSessions = map[string]bool{}
	}
	a.archivedSessions[id] = true
	a.sessionAlerts.dismiss(id)
	a.unpinSession(id)
	a.refreshNativeWorkspaces()
	return nil
}

// Retire file operations only once the outgoing draft and selection are safe.
func (a *desktop) leaveArchivedSession() error {
	if !a.activateComposerSession("", false) {
		return &archiveError{code: "workspace/save-draft", message: a.notice}
	}
	a.retireNavigationFileSources()
	// An empty selection after archive is a new draft in this window. Keep
	// first-run screens dismissed without changing saved onboarding progress.
	a.welcomeDismissed = true
	a.project.SessionID = ""
	a.sessionID, a.sessionTitle, a.activeTab = "", "", ""
	a.readOnlySession, a.stopping = false, false
	a.notice = ""
	a.resetConversationView()
	invalidateHostCommands()
	a.refreshNativeSessionCatalog()
	a.focusInput = true
	return nil
}

// archiveError is one archive refusal with the Host's error-code shape.
type archiveError struct {
	code    string
	message string
}

func (e *archiveError) Error() string { return e.message }

// Prefer the foreground list over its cached copy for all session actions.
func (a *desktop) knownSessionOwner(id string) (string, dsh.Session, bool) {
	for _, session := range a.sessions {
		if session.ID == id {
			return a.project.Path, session, true
		}
	}
	for path, rows := range a.workspaceSessions {
		for _, row := range rows {
			if row.ID == id {
				return path, row, true
			}
		}
	}
	return "", dsh.Session{}, false
}

// sessionArchiveActivity lists the running work that blocks an archive, in the
// official priority order (turn, subagent, job, schedule).
func (a *desktop) sessionArchiveActivity(id string, session dsh.Session) []sessionArchiveActivity {
	var activity []sessionArchiveActivity
	if a.sessionRowRunning(session) || a.sending[id] {
		activity = append(activity, sessionArchiveActivity{Kind: "turn"})
	}
	if session.RunningSubagentCount > 0 {
		activity = append(activity, sessionArchiveActivity{Kind: "subagent"})
	}
	return activity
}

// requestSessionArchive runs the quiet path, or asks for confirmation when work
// is running.
func (a *desktop) requestSessionArchive(id string) {
	activity, err := a.archiveSession(id, false)
	if err != nil {
		a.notice = err.Error()
		return
	}
	if len(activity) == 0 {
		a.archiveConfirmID, a.archiveActivity = "", nil
		return
	}
	a.archiveConfirmID, a.archiveActivity = id, activity
}

// unarchiveSession restores an archived Session without restoring its pin.
func (a *desktop) unarchiveSession(id string) {
	if id == "" {
		return
	}
	a.existsOrInitSessionState()
	delete(a.archivedSessions, id)
	a.saveSessionState()
}

// sessionArchiveOverlay asks the user to confirm stopping running work before
// the archive, as the official flow does.
func (a *desktop) sessionArchiveOverlay(c *ui.Context) {
	if a.archiveConfirmID == "" {
		return
	}
	viewportWidth, _ := c.Size()
	open := true
	pageDialogBase(c, &open, func(backdrop, panel ui.Element) {
		backdrop.Background(ui.RGBA(0, 0, 0, .5))
		panel.Column().Width(min(float32(420), viewportWidth-48)).Padding(24).Gap(16).Radius(16).
			Background(a.adaptiveSurface(c, "#252527")).Border(.5, c.Theme().Border).
			Label(officialText(c, "归档会话")).Children(func() {
			appText(c, officialText(c, "这个会话有正在运行的任务")).FontSize(16).FontWeight(500)
			lines := ""
			for _, item := range a.archiveActivity {
				switch item.Kind {
				case "turn":
					lines += "· 正在进行的轮次\n"
				case "subagent":
					lines += "· 正在运行的子智能体\n"
				case "job":
					lines += "· 后台任务\n"
				case "schedule":
					lines += "· 定时任务\n"
				}
			}
			appText(c, stringsTrimSpace(lines)).FontSize(13).FixedLineHeight(20).TextColor(c.Theme().TextMuted).FillWidth()
			ui.Row(c).FillWidth().Justify(ui.End).Gap(12).Children(func() {
				if accountButton(c, "取消", false).Clicked() {
					a.archiveConfirmID, a.archiveActivity = "", nil
				}
				if accountButton(c, "停止并归档", true).Clicked() {
					id := a.archiveConfirmID
					a.archiveConfirmID, a.archiveActivity = "", nil
					if _, err := a.archiveSession(id, true); err != nil {
						a.notice = err.Error()
					}
				}
			})
		})
	})
	if !open {
		a.archiveConfirmID, a.archiveActivity = "", nil
	}
}
