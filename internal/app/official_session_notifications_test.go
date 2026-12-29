package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"unicode/utf16"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

type notificationSample struct {
	title, body string
	click       func()
	closed      bool
}

func captureSessionNotifications(a *desktop) *[]*notificationSample {
	var shown []*notificationSample
	a.sessionAlerts.show = func(title, body string, click func()) (func(), error) {
		n := &notificationSample{title: title, body: body, click: click}
		shown = append(shown, n)
		return func() { n.closed = true }, nil
	}
	return &shown
}

func testSessionNotification(t *testing.T) (*desktop, *projectRuntime, *[]*notificationSample) {
	t.Helper()
	a := sidebarNavigationFixture()
	a.stateDir = t.TempDir()
	a.settings.locale, a.settings.theme = "zh-CN", "light"
	return a, &projectRuntime{}, captureSessionNotifications(a)
}

func notificationEnd(id string, turn int, kind string) dsh.Event {
	seq := int64(turn * 3)
	raw := fmt.Sprintf(`{"seq":%d,"type":"turn/end","data":{"turn":%d,"reason":{"kind":%q}}}`, seq, turn, kind)
	return dsh.Event{Type: "turn/end", SessionID: id, Seq: &seq, Raw: json.RawMessage(raw)}
}

func TestSessionNotificationResults(t *testing.T) {
	a, r, notes := testSessionNotification(t)
	const id = "other-session"
	send := func(e dsh.Event) { a.dispatchHostEvent(r, e) }
	send(dsh.Event{SessionID: id, Type: "error", Error: &dsh.RuntimeError{Code: "agent/error", Message: "镜像错误"}})
	if len(*notes) != 0 {
		t.Fatal("mirrored error was treated as a final result")
	}
	send(notificationEnd(id, 1, "error"))
	send(notificationEnd(id, 1, "error"))
	if len(*notes) != 1 || !strings.Contains((*notes)[0].body, "出错") || !a.failedSessions[id] || a.completedSessions[id] {
		t.Fatal("one failed turn must raise one error and no success", *notes)
	}
	send(notificationEnd(id, 2, "aborted"))
	if len(*notes) != 1 || !(*notes)[0].closed || !a.completedSessions[id] || a.failedSessions[id] || !a.sessionEndStopped(id) {
		t.Fatal("a stop must retain unread position without reporting success")
	}
	if status := a.sessionHoverStatuses(a.sessions[1], 0, false); len(status) != 1 || !strings.Contains(status[0].label, "已停止") {
		t.Fatal("stop status missing", status)
	}
	for i, kind := range []string{"blocked", "max-tokens", "forked", "interrupted", "unknown", ""} {
		send(notificationEnd(id, 3+i, kind))
	}
	send(dsh.Event{SessionID: id, Type: "turn/end"})
	if len(*notes) != 1 {
		t.Fatal("non-success reported as completion")
	}
	send(notificationEnd(id, 9, "completed"))
	send(notificationEnd(id, 10, "completed"))
	if len(*notes) != 3 || !(*notes)[1].closed || (*notes)[2].body != "会话已完成" || (*notes)[2].title != "另一个会话" || a.failedSessions[id] {
		t.Fatal("a second distinct rapid completion was lost")
	}
	send(notificationEnd(id, 1, "error"))
	if len(*notes) != 3 || a.failedSessions[id] {
		t.Fatal("stale failure overwrote the new turn")
	}
}

func TestSessionNotificationUnopenedSession(t *testing.T) {
	a, r, notes := testSessionNotification(t)
	const id = "other-session"
	a.nativeWorkspace.sidebar.reading = map[string]*sidebarReading{
		a.project.Path: {ready: true, items: map[string]sidebarReadRecord{
			id: {SessionID: id, ReadTurn: 1, CompletedTurn: 1},
		}},
	}
	start := dsh.Event{Type: "native/session-start", SessionID: id, Raw: json.RawMessage(`{"data":{"turn":2}}`)}
	a.dispatchHostEvent(r, start)
	if !a.running[id] || len(*notes) != 0 || len(a.sessionMetas[id].turnStarts) != 0 {
		t.Fatal("starting a scheduled turn must not count as reading the prior turn")
	}
	result := dsh.Event{Type: "native/session-result", SessionID: id, Raw: json.RawMessage(`{"data":{"turn":2,"reason":{"kind":"error"}}}`)}
	a.dispatchHostEvent(r, result)
	a.dispatchHostEvent(r, result)
	a.dispatchHostEvent(r, start)
	if a.sessionRowRunning(dsh.Session{ID: id, State: "running"}) {
		t.Fatal("stale start or catalog resurrected a finished background turn")
	}
	if unread, failed := a.sidebarSessionReading(id); !unread || !failed || len(*notes) != 1 {
		t.Fatal("late snapshot masked an unopened session's failure or duplicate notified")
	}
	m := a.sessionMetas[id]
	if m == nil || len(m.turnEnds) != 0 || len(m.seenEvents) != 0 || a.opening || a.sessionID == id {
		t.Fatal("receiving a reminder must not open or acknowledge any content")
	}
	a.dispatchHostEvent(r, notificationEnd(id, 2, "error"))
	if _, ok := m.turnEnds[2]; !ok || len(*notes) != 1 {
		t.Fatal("real transcript must still arrive without another alert")
	}
	a.dispatchHostEvent(r, dsh.Event{Type: "native/session-result", SessionID: id, Raw: json.RawMessage(`{"data":{"turn":3,"reason":{"kind":"aborted"}}}`)})
	if !a.sessionEndStopped(id) || len(*notes) != 1 || a.failedSessions[id] {
		t.Fatal("unopened stop remained a failure or generated a success")
	}
}

func TestSessionNotificationLateEndKeepsNewApproval(t *testing.T) {
	a, r, notes := testSessionNotification(t)
	const id = "other-session"
	first := notificationEnd(id, 1, "completed")
	a.dispatchHostEvent(r, first)
	a.dispatchHostEvent(r, dsh.Event{SessionID: id, Type: "turn/start", Raw: json.RawMessage(`{"type":"turn/start","data":{"turn":3}}`)})
	a.dispatchHostEvent(r, dsh.Event{SessionID: id, Type: "approval", CallID: "approve-current"})
	current := a.pending[id]
	a.dispatchHostEvent(r, first)
	a.dispatchHostEvent(r, notificationEnd(id, 2, "error"))
	if current == nil || a.pending[id] != current || !a.running[id] || len(*notes) != 2 || (*notes)[1].closed {
		t.Fatal("an older end cancelled the new approval or its notification")
	}
}

func TestSessionNotificationForegroundAndReplay(t *testing.T) {
	a, r, notes := testSessionNotification(t)
	v := renderSidebar(a)
	id := a.sessionID
	a.dispatchHostEvent(r, notificationEnd(id, 1, "completed"))
	if unread, _ := a.sidebarSessionReading(id); unread || len(*notes) != 0 {
		t.Fatal("visible conversation notified")
	}
	v.SetWindowActive(false)
	v.Frame()
	a.dispatchHostEvent(r, notificationEnd(id, 2, "error"))
	if len(*notes) != 1 || !a.failedSessions[id] {
		t.Fatal("unfocused visible window swallowed error")
	}
	v.SetWindowActive(true)
	v.Frame()
	if !(*notes)[0].closed || a.failedSessions[id] {
		t.Fatal("foreground did not acknowledge error")
	}
	v.SetWindowHidden(true)
	v.Frame()
	a.dispatchHostEvent(r, notificationEnd(id, 3, "completed"))
	if len(*notes) != 2 || !a.completedSessions[id] {
		t.Fatal("hidden window cleared a completion")
	}
	v.SetWindowHidden(false)
	v.Frame()
	a.panel = "plugins"
	a.dispatchHostEvent(r, notificationEnd(id, 4, "completed"))
	if len(*notes) != 3 {
		t.Fatal("another panel is not the conversation")
	}
	a.applyEvent(notificationEnd(id, 5, "completed"))
	e := notificationEnd(id, 6, "completed")
	a.cacheSessionMetadata(id, json.RawMessage(`{"type":"snapshot","records":[{"event":`+string(e.Raw)+`}]}`))
	a.dispatchHostEvent(r, e)
	if len(*notes) != 3 {
		t.Fatal("buffered or snapshotted events generated a notification")
	}
}

func TestSessionNotificationRequests(t *testing.T) {
	a, r, notes := testSessionNotification(t)
	const id = "other-session"
	approval := dsh.Event{Type: "approval", SessionID: id, CallID: "call1", ToolName: "shell", Reason: "不应出现在系统通知里"}
	a.dispatchHostEvent(r, approval)
	a.dispatchHostEvent(r, approval)
	if len(*notes) != 1 || (*notes)[0].body != "等待你审批" {
		t.Fatal("duplicate or over-detailed approval notice")
	}
	q := dsh.Event{Type: "question", SessionID: id, CallID: "call2", Questions: json.RawMessage(`[{"question":"选择文件"}]`)}
	a.dispatchHostEvent(r, q)
	if len(*notes) != 2 || (*notes)[1].body != "等待你回答" || !(*notes)[0].closed || a.pending[id].ID != "call1" {
		t.Fatal("question indicator must not reorder approval")
	}
	p := dsh.Event{Type: "question", SessionID: id, CallID: "call3", Questions: json.RawMessage(`[{"question":"审阅","intent":{"kind":"plan-review","approve":"同意"},"options":[{"label":"同意"}],"detail":"检查安装包"}]`)}
	a.dispatchHostEvent(r, p)
	if len(*notes) != 3 || (*notes)[2].body != "等待你审阅计划" || a.pending[id].ID != "call1" || a.sessionPendingStatus(id).label != "等待审阅计划" {
		t.Fatal("review did not take indicator priority")
	}
	a.dispatchHostEvent(r, dsh.Event{Type: "approval-resolved", SessionID: id, CallID: "call1"})
	if (*notes)[2].closed {
		t.Fatal("unrelated receipt closed a newer request")
	}
	p.Status = "continued"
	a.dispatchHostEvent(r, p)
	q.Status, q.CallID = "open", "restored"
	a.dispatchHostEvent(r, q)
	if len(*notes) != 3 || !(*notes)[2].closed {
		t.Fatal("restored or continued request notified")
	}
}

func TestSessionNotificationScopesAndCleanup(t *testing.T) {
	a, r, notes := testSessionNotification(t)
	a.archivedSessions = map[string]bool{"archive": true}
	a.sessions = append(a.sessions, dsh.Session{ID: "archive"}, dsh.Session{ID: "child", Origin: subagentOrigin})
	for _, id := range []string{"archive", "child", "missing"} {
		a.dispatchHostEvent(r, notificationEnd(id, 1, "completed"))
	}
	if len(*notes) != 0 {
		t.Fatal("notification for hidden or unresolvable conversation")
	}
	for i := range 7 {
		id := fmt.Sprint(i)
		a.sessions = append(a.sessions, dsh.Session{ID: id, Title: strings.Repeat("😀", 42) + "\n用户"})
		a.dispatchHostEvent(r, notificationEnd(id, 1, "completed"))
	}
	if len(a.sessionAlerts.active) != 4 || len(*notes) != 7 || !(*notes)[2].closed {
		t.Fatal("live handles were not bounded")
	}
	title := (*notes)[0].title
	if len(utf16.Encode([]rune(title))) > 63 || !strings.HasSuffix(title, "…") || strings.ContainsRune(title, '\uFFFD') {
		t.Fatal("broken notification title", title)
	}
	a.sessionAlerts.show = func(string, string, func()) (func(), error) { return nil, errors.New("disabled by Windows") }
	a.dispatchHostEvent(r, notificationEnd("other-session", 1, "error"))
	if !a.failedSessions["other-session"] {
		t.Fatal("OS failure lost in-app reminder")
	}
}

func TestSessionNotificationDisabledAcrossWorkspaceSwitch(t *testing.T) {
	a, r, samples := testSessionNotification(t)
	disabled := false
	a.settings.sessionNotifications = &disabled
	if err := a.saveClientPreferences(); err != nil {
		t.Fatal(err)
	}
	a.switchWorkspaceServices(nil)
	a.dispatchHostEvent(r, notificationEnd("other-session", 1, "completed"))
	if a.sessionNotificationsEnabled() || len(*samples) != 0 || !a.completedSessions["other-session"] {
		t.Fatal("a workspace change re-enabled notifications or discarded the unread result")
	}
	if err := a.saveClientPreferences(); err != nil {
		t.Fatal(err)
	}
	if (&desktop{stateDir: a.stateDir}).sessionNotificationsEnabled() {
		t.Fatal("saving another preference after switching lost the notification preference")
	}
}

func TestSessionNotificationSettings(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows notification setting")
	}
	for _, w := range []int{1280, 520} {
		t.Run(fmt.Sprint(w), func(t *testing.T) {
			a := settingsSelectsFixture(t)
			a.settings.locale = "zh-CN"
			a.settings.theme = "light"
			h := 820
			a.account.loaded, a.admin.connecting = true, true
			a.settings.modelsLoaded, a.settings.presetsLoaded, a.modelEditor.loaded = true, true, true
			if w == 520 {
				h = 600
				a.sidebarCollapsed = true
				a.settings.theme = "dark"
			} else {
				a.settings.drafts["ui-theme"]["preference"] = "light"
				for i := range a.settings.namespaces {
					if a.settings.namespaces[i].NS == "ui-theme" {
						a.settings.namespaces[i].Value = json.RawMessage(`{"preference":"light","fontSize":14}`)
					}
				}
			}
			v := ui.NewTesterWith(a.view, w, h, ui.TesterOptions{Dark: w == 520, Preferences: ui.Preferences{ReduceMotion: true, HighContrast: w == 520}})
			v.SetLocale("zh-CN")
			v.Frame()
			for range 12 {
				sw, ok := v.AccessByRole(ui.RoleSwitch, "后台会话通知")
				if ok && !sw.Offscreen && sw.Bounds.Y < float32(h)-160 {
					break
				}
				v.Scroll(float32(w)*.65, 300, 0, 130)
				v.Frame()
			}
			saveInteractionParityImage(t, fmt.Sprintf("notification-%d", w)+".png", v)
			sw, ok := v.AccessByRole(ui.RoleSwitch, "后台会话通知")
			if !ok || sw.Offscreen || !sw.Checked || sw.Disabled || sw.Bounds.X+sw.Bounds.W > float32(w) {
				t.Fatal("setting not visible", sw)
			}
			click := func() { v.ClickAt(sw.Bounds.X+sw.Bounds.W/2, sw.Bounds.Y+sw.Bounds.H/2); v.Frame() }
			samples := captureSessionNotifications(a)
			a.sessions = []dsh.Session{{ID: "test"}}
			a.project.Path = "project"
			a.dispatchHostEvent(&projectRuntime{}, notificationEnd("test", 1, "completed"))
			click()
			check := &desktop{stateDir: a.stateDir}
			if check.sessionNotificationsEnabled() || len(*samples) != 1 || !(*samples)[0].closed {
				t.Fatal("disabled preference not applied and persisted")
			}
			a.dispatchHostEvent(&projectRuntime{}, notificationEnd("test", 2, "completed"))
			if len(*samples) != 1 || !a.completedSessions["test"] {
				t.Fatal("disabled setting affected local unread")
			}
			a.stateDir = filepath.Join(t.TempDir(), "file")
			if err := os.WriteFile(a.stateDir, []byte("not a directory"), 0600); err != nil {
				t.Fatal(err)
			}
			click()
			if a.sessionNotificationsEnabled() || a.settings.error == "" {
				t.Fatal("failed preference write showed success")
			}
		})
	}
}
