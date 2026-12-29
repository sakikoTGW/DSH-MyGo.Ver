package app

import (
	"encoding/json"
	"runtime"
	"slices"
	"strings"
	"time"
	"unicode/utf16"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func (a *desktop) conversationPageOpen() bool {
	return !a.opening && a.panel == "" && a.nativeMainPanelKey == "" && a.activeTab == "" && a.platform.page == ""
}

func (a *desktop) viewingSession(id string) bool {
	return id != "" && id == a.sessionID && id == a.nativeWorkspace.sidebar.viewing && a.conversationPageOpen()
}

func (a *desktop) sessionEndStopped(id string) bool {
	m := a.sessionMetas[id]
	return m != nil && (m.lastEndReason == "aborted" || m.lastEndReason == "interrupted")
}

// A status-only signal must never open a session, enter the transcript or
// count as observed content for an automatic acknowledgement.
func (a *desktop) applyBackgroundActivity(r *projectRuntime, event dsh.Event) {
	id := event.SessionID
	if path, _ := a.notificationOwner(r, id); path == "" {
		return
	}
	start := event.Type == "native/session-start"
	if start {
		var e struct{ Data struct{ Turn int } }
		if json.Unmarshal(event.Raw, &e) != nil || e.Data.Turn <= 0 {
			return
		}
		m := a.cacheSessionMetadata(id, nil)
		if e.Data.Turn <= max(m.lastStartTurn, m.lastEndTurn) {
			return
		}
		m.lastStartTurn = e.Data.Turn
		a.sessionAlerts.dismiss(id)
	} else {
		if !a.observeSessionEnd(r, event) {
			return
		}
		a.finishTurnInteractions(id)
	}
	if a.running == nil {
		a.running = map[string]bool{}
	}
	a.running[id] = start
	if r.active == nil {
		r.active = map[string]struct{}{}
	}
	r.active[id] = struct{}{}
	if s := a.shelf; s != nil && s.window != nil && !s.closed {
		s.window.Invalidate()
	}
	a.refreshNativeUiSession()
}

// sessionStatus records every live end, including a stop, as a reading
// position. The fallback mirrors the latest end while the Host reconnects.
func (a *desktop) rememberSessionEnd(id string, failed bool) {
	a.markSessionRead(id)
	if a.viewingSession(id) {
		return
	}
	if failed {
		if a.failedSessions == nil {
			a.failedSessions = make(map[string]bool)
		}
		a.failedSessions[id] = true
	} else {
		if a.completedSessions == nil {
			a.completedSessions = make(map[string]bool)
		}
		a.completedSessions[id] = true
	}
}

// A repeated end can still supply missing transcript records, but must not
// finish a newer turn or dismiss its requests.
func (a *desktop) observeSessionEnd(r *projectRuntime, event dsh.Event) bool {
	var end struct {
		Seq  *int64
		Data struct {
			Turn   int
			Reason struct{ Kind string }
		}
	}
	if len(event.Raw) > 0 {
		if err := json.Unmarshal(event.Raw, &end); err != nil {
			return false
		}
	}
	id := event.SessionID
	seq := event.Seq
	if seq == nil {
		seq = end.Seq
	}
	if m := a.sessionMetas[id]; m != nil {
		if end.Data.Turn > 0 && (end.Data.Turn <= m.lastEndTurn || end.Data.Turn < m.lastStartTurn) {
			return false
		}
		if seq != nil {
			if _, seen := m.seenEvents[*seq]; seen {
				return false
			}
		}
	}
	if id == a.sessionID && seq != nil {
		t := &a.transcript
		if _, seen := t.seen[*seq]; seen || t.historyThrough != nil && *seq <= *t.historyThrough {
			return false
		}
	}
	kind := end.Data.Reason.Kind
	if event.Type == "native/session-result" {
		if end.Data.Turn <= 0 {
			return false
		}
		m := a.sessionMetas[id]
		if m == nil {
			m = a.cacheSessionMetadata(id, nil)
		}
		m.lastEndTurn, m.lastEndReason = end.Data.Turn, kind
	}
	a.rememberSessionEnd(id, kind == "error")
	// A mirror error, a detached stream or an unknown reason is not a
	// successful completion. Only the durable reason names a result.
	switch kind {
	case "aborted", "interrupted":
		a.sidebarMotion.rows.stopped(id, time.Now())
	case "completed":
		a.notifyBackgroundSession(r, id, "", localizedTextForLanguage(a.nativeLocale(), "会话已完成", "Conversation completed"))
	case "error":
		a.notifyBackgroundSession(r, id, "", localizedTextForLanguage(a.nativeLocale(), "运行出错，点击查看详情", "Run failed. Click to view details."))
	}
	return true
}

func (a *desktop) notifyInteraction(r *projectRuntime, event dsh.Event) {
	if r == nil || event.Status != "" || event.CallID == "" {
		return // Restored and continued questions are not new requests.
	}
	p, kind := a.sessionPendingIndicator(event.SessionID)
	if p == nil || p.ID != event.CallID || p.Continued {
		return
	}
	lang := a.nativeLocale()
	body := localizedTextForLanguage(lang, "等待你审批", "Approval needed")
	if kind == "plan-review" {
		body = localizedTextForLanguage(lang, "等待你审阅计划", "Plan review needed")
	} else if kind == "question" {
		body = localizedTextForLanguage(lang, "等待你回答", "Your answer is needed")
	}
	a.notifyBackgroundSession(r, event.SessionID, p.ID, body)
}

// Only the running Windows shell installs the delivery callback. The read
// model remains authoritative even when the OS declines a notification.
type sessionNotifications struct {
	show    func(title, body string, click func()) (close func(), err error)
	reveal  func()
	active  []*sessionNotification
	uncover string
}

type sessionNotification struct {
	path, id, request string
	close             func()
}

func (a *desktop) installSessionNotifications() {
	a.sessionAlerts.show = func(title, body string, click func()) (func(), error) {
		n := mygo.NewNotification(mygo.NotificationOptions{Title: title, Body: body})
		n.OnClick(click)
		if err := n.Show(); err != nil {
			return nil, err
		}
		return n.Close, nil
	}
	a.sessionAlerts.reveal = a.activate
	// A hidden or minimized window may not receive another frame for a while.
	left := func() { a.nativeWorkspace.sidebar.viewing = "" }
	a.window.OnBlur(left)
	a.window.OnHide(left)
	a.window.OnMinimize(left)
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) { a.sessionAlerts.dismiss("") })
}

func (s *sessionNotifications) dismiss(id string) {
	if len(s.active) == 0 {
		return
	}
	s.active = slices.DeleteFunc(s.active, func(n *sessionNotification) bool {
		if id != "" && n.id != id {
			return false
		}
		n.close()
		return true
	})
}

func (s *sessionNotifications) dismissRequest(id, call string) {
	for _, n := range s.active {
		if n.id == id && n.request != "" && (call == "" || n.request == call) {
			s.dismiss(id)
			return
		}
	}
}

func (a *desktop) sessionNotificationsEnabled() bool {
	a.loadClientPreferences()
	p := a.settings.sessionNotifications
	return p == nil || *p
}

func (a *desktop) settingsSessionNotifications(c *ui.Context) {
	if runtime.GOOS != "windows" {
		return
	}
	owner := a.rightbarWindowRoot()
	enabled := owner.sessionNotificationsEnabled()
	label := localizedText(c, "后台会话通知", "Background conversation notifications")
	detail := localizedText(c, "后台会话完成、失败或需要你处理时，显示系统通知。", "Notify me when a background conversation finishes, fails, or needs my input.")
	settingsDesktopRow(c, "general-session-notifications", label, detail, func() {
		if !ui.Switch(c, &enabled).Label(label).Changed() {
			return
		}
		old := owner.settings.sessionNotifications
		owner.settings.sessionNotifications = &enabled
		if err := owner.saveClientPreferences(); err != nil {
			owner.settings.sessionNotifications = old
			a.settings.error = localizedText(c, "无法保存通知设置，请检查数据目录是否可写。", "Couldn’t save notifications. Check that the data folder is writable.")
			return
		}
		if !enabled {
			owner.sessionAlerts.dismiss("")
		}
	})
}

// Windows NOTIFYICONDATAW.szInfoTitle has room for 63 UTF-16 units and NUL.
func sessionNotificationTitle(title string) string {
	title = strings.Join(strings.Fields(title), " ")
	if title == "" {
		return desktopProductName
	}
	units, cut := 0, 0
	for i, r := range title {
		if units <= 62 {
			cut = i
		}
		units += utf16.RuneLen(r)
		if units > 63 {
			return title[:cut] + "…"
		}
	}
	return title
}

// A shared Host can own many workspaces. Never infer a destination from
// the workspace that started the Host or the one open at click time.
func (a *desktop) notificationOwner(r *projectRuntime, id string) (string, string) {
	if id == "" || a.archivedSessions[id] {
		return "", ""
	}
	path, row, known := a.knownSessionOwner(id)
	if id == a.sessionID && a.project.Path != "" {
		path = a.project.Path
		if !known {
			row = dsh.Session{ID: id, Title: a.sessionTitle, Origin: a.sessionMeta.Origin}
		}
	}
	if path == "" || row.Origin == subagentOrigin {
		return "", ""
	}
	if a.isolateWorkspaces && a.runtimes[path] != r {
		return "", ""
	}
	return path, a.sessionDisplayTitle(id, row.Title)
}

func (a *desktop) notifyBackgroundSession(r *projectRuntime, id, request, body string) {
	s := &a.sessionAlerts
	if r == nil || s.show == nil || id == "" || body == "" || a.viewingSession(id) || !a.sessionNotificationsEnabled() {
		return
	}
	path, title := a.notificationOwner(r, id)
	if path == "" {
		return
	}
	// Each handle owns a callback in MyGo. Keep one per conversation and a
	// bounded total even when Windows leaves older balloons in its center.
	s.dismiss(id)
	if len(s.active) >= 4 {
		s.dismiss(s.active[0].id)
	}
	n := &sessionNotification{path: path, id: id, request: request}
	closeNotice, err := s.show(sessionNotificationTitle(title), body, func() {
		if !slices.Contains(s.active, n) {
			return
		}
		s.dismiss(n.id)
		a.openSessionNotification(n.path, n.id)
	})
	if err == nil && closeNotice != nil {
		n.close = closeNotice
		s.active = append(s.active, n)
	}
}

// Only a direct click navigates. Use the same draft-preserving transaction
// as the sidebar, including its checks when the asynchronous open commits.
func (a *desktop) openSessionNotification(path, id string) {
	if path == "" || id == "" || a.archivedSessions[id] || a.hostsAreClosing() || a.appContext().Err() != nil {
		return
	}
	projects := a.projects
	if a.store != nil {
		projects = a.store.Snapshot().Projects
	}
	found := false
	for _, project := range projects {
		if project.Path == path {
			found = true
			break
		}
	}
	if !found {
		return
	}
	if owner, _, ok := a.knownSessionOwner(id); ok && owner != path {
		return
	}
	if a.sessionAlerts.reveal != nil {
		a.sessionAlerts.reveal()
	}
	a.navigateSessionTarget(path, id, func() {
		a.sessionAlerts.uncover = id
	})
}
