package app

import (
	"os"
	"strings"
	"testing"

	"dsh-mygo/internal/host/dsh"
	mygoui "dsh-mygo/packages/mygo-ui"
	"github.com/egoist/mygo/ui"
)

func TestSidebarChatArchiveShortcut(t *testing.T) {
	f := newWorkspaceNavigationFixture56(t)
	a := f.a
	a.setSessionPinned("lists-a", true)
	a.running["lists-a"] = true
	f.view.Frame()
	f.view.CodeDown(ui.Ctrl|ui.Shift, ui.CodeKeyA)
	f.view.CodeUp(ui.Ctrl|ui.Shift, ui.CodeKeyA)
	f.view.Frame()
	readingShot(t, f.view, "archive-shortcut")
	if !f.view.HasText("停止并归档") || a.archivedSessions["lists-a"] || !a.pinnedSessions["lists-a"] {
		t.Fatalf("shortcut bypassed running confirmation: archived=%t pinned=%t confirm=%s", a.archivedSessions["lists-a"], a.pinnedSessions["lists-a"], a.archiveConfirmID)
	}
	if err := f.view.Click("取消"); err != nil {
		t.Fatal(err)
	}
	f.view.Frame()
	assertWorkspaceNavigationPair56(t, f, f.first.Path, "lists-a", "甲独立草稿", "甲会话原有正文")
	delete(a.running, "lists-a")
	a.setComposerDraftText("取消归档后继续编辑的草稿")
	f.view.CodeDown(ui.Ctrl|ui.Shift, ui.CodeKeyA)
	f.view.CodeUp(ui.Ctrl|ui.Shift, ui.CodeKeyA)
	f.view.Frame()
	readingShot(t, f.view, "archive-quiet")
	if a.sessionID != "" || a.pinnedSessions["lists-a"] || !a.archivedSessions["lists-a"] || a.composerDraftText() != "" || f.view.HasText("甲会话原有正文") {
		t.Errorf("idle shortcut left session or pin selected: id=%s archived=%v pinned=%v", a.sessionID, a.archivedSessions, a.pinnedSessions)
	}
	for _, p := range a.store.Snapshot().Projects {
		if p.Path == f.first.Path && (p.SessionID != "" || p.ComposerDraft("lists-a").Text != "取消归档后继续编辑的草稿") {
			t.Errorf("archived session restored or draft lost: %q %q", p.SessionID, p.ComposerDraft("lists-a").Text)
		}
	}
}

func TestSidebarChatArchiveDuringOpen(t *testing.T) {
	f := newWorkspaceNavigationFixture56(t)
	a := f.a
	clickWorkspaceNavigation56(t, f, "sidebar", "乙缓存会话")
	request := nextWorkspaceNavigation56(t, f, "open")
	if err := f.view.RightClick("乙缓存会话"); err != nil {
		t.Fatal(err)
	}
	if err := f.view.Click("归档会话"); err != nil {
		t.Fatal(err, f.view.Texts())
	}
	f.view.Frame()
	if !a.archivedSessions["lists-b"] {
		t.Fatal("sidebar archive did not take effect")
	}
	if a.opening {
		t.Error("archived target still opening")
	}
	releaseWorkspaceNavigation56(t, f, request, "乙缓存会话", "已归档的内容不该出现")
	_ = f.requests(t)
	settleWorkspaceNavigation56(t, f, func() bool { return !a.opening })
	drainWorkspaceNavigation56(f)
	f.view.Frame()
	readingShot(t, f.view, "archive-late-open")
	for _, p := range a.store.Snapshot().Projects {
		if p.Path == f.second.Path && (p.SessionID != "" || p.ComposerDraft("lists-b").Text != "乙独立草稿") {
			t.Errorf("archived workspace would reopen %q, draft=%q", p.SessionID, p.ComposerDraft("lists-b").Text)
		}
	}
	assertWorkspaceNavigationPair56(t, f, f.first.Path, "lists-a", "甲独立草稿", "甲会话原有正文")
}

func TestSidebarChatSearchFailedOpenKeepsUnread(t *testing.T) {
	f := newWorkspaceNavigationFixture56(t)
	a := f.a
	a.workspaceQuery = "目标B"
	a.completedSessions = map[string]bool{"nav-b": true}
	a.failedSessions = map[string]bool{"nav-b": true}
	f.view.Frame()
	clickWorkspaceNavigation56(t, f, "sidebar", "同区目标B")
	request := nextWorkspaceNavigation56(t, f, "open")
	f.release(t, request, nil, "synthetic unavailable history")
	settleWorkspaceNavigation56(t, f, func() bool { return !a.opening })
	readingShot(t, f.view, "unread-open-failed")
	assertWorkspaceNavigationPair56(t, f, f.first.Path, "lists-a", "甲独立草稿", "甲会话原有正文")
	if unread, failed := a.sidebarSessionReading("nav-b"); !unread || !failed {
		t.Errorf("unseen search result lost its reminder after failure: unread=%v failed=%v", unread, failed)
	}
	clickWorkspaceNavigation56(t, f, "sidebar", "同区目标B")
	request = nextWorkspaceNavigation56(t, f, "open")
	releaseWorkspaceNavigation56(t, f, request, "同区目标B", "重试读取成功")
	settleWorkspaceNavigation56(t, f, func() bool { return !a.opening })
	finishWorkspaceNavigationList56(t, f, f.first.Path, "nav-b", "同区目标B")
	assertWorkspaceNavigationPair56(t, f, f.first.Path, "nav-b", "B独立草稿", "重试读取成功")
	if unread, failed := a.sidebarSessionReading("nav-b"); unread || failed {
		t.Error("visible result stayed unread after retry")
	}
}

func TestSidebarChatNewFromPanel(t *testing.T) {
	f := newWorkspaceNavigationFixture56(t)
	a := f.a
	a.settings.developerTools = true
	a.activeTab = "trajectory"
	a.scheduleEnsureProject()
	a.schedule.Status = "ready"
	clickWorkspaceNavigation56(t, f, "sidebar", "自动化任务")
	clickWorkspaceNavigation56(t, f, "sidebar", "新会话")
	f.release(t, nextWorkspaceNavigation56(t, f, "list"), []dsh.Session{}, "")
	create := nextWorkspaceNavigation56(t, f, "create")
	create.SessionID = "sidebar-fresh"
	f.release(t, create, dsh.Session{ID: create.SessionID, CWD: f.first.Path, Title: "侧栏新会话"}, "")
	settleWorkspaceNavigation56(t, f, func() bool { return !a.opening })
	finishWorkspaceNavigationList56(t, f, f.first.Path, create.SessionID, "侧栏新会话")
	readingShot(t, f.view, "new-from-panel")
	row, listed := f.view.AccessByRole(ui.RoleTreeItem, "侧栏新会话")
	if _, shown := f.view.Find("消息"); !shown || !listed || !row.Selected || a.activeTab != "" || a.composerDraftText() != "" {
		t.Errorf("new session created but hidden: panel=%q tab=%q id=%q composer=%t selected=%t", a.panel, a.activeTab, a.sessionID, shown, row.Selected)
	}
}

func TestSidebarChatScheduleTarget(t *testing.T) {
	f := newWorkspaceNavigationFixture56(t)
	a := f.a
	a.scheduleEnsureProject()
	a.schedule.Status, a.schedule.SelectedID = "ready", "local-task"
	a.schedule.Catalog = []scheduleCatalogEntry{{scheduleRecord: scheduleRecord{ID: "local-task", Title: "关联会话检查", Target: scheduleTarget{Kind: "session", SessionID: "lists-b"}}, Status: "active"}}
	clickWorkspaceNavigation56(t, f, "sidebar", "自动化任务")
	const linked = "关联会话：打开原会话: 乙缓存会话"
	if got := scheduleTargetWorkspaceLabel(a, a.schedule.Catalog[0].Target); got != f.second.Name {
		t.Fatalf("wrong associated workspace label: %q", got)
	}
	a.schedule.Dirty, a.schedule.Form.Prompt = true, "尚未保存的任务"
	clickWorkspaceNavigation56(t, f, "sidebar", linked)
	if a.opening || a.panel != "schedules" || a.schedule.Form.Prompt != "尚未保存的任务" || a.schedule.Error == "" {
		t.Fatal("task edit was discarded by a cross-workspace link")
	}
	a.schedule.Dirty, a.schedule.Error = false, ""
	clickWorkspaceNavigation56(t, f, "sidebar", linked)
	open := nextWorkspaceNavigation56(t, f, "open")
	if open.CWD != f.second.Path || open.SessionID != "lists-b" {
		t.Errorf("linked session opened in wrong workspace: cwd=%q target=%q", open.CWD, open.SessionID)
	}
	f.release(t, open, dsh.Session{ID: "lists-b", CWD: f.second.Path, Title: "乙缓存会话", Messages: []dsh.Message{{ID: "1", Role: "assistant", Text: "乙自动化任务正文"}}}, "")
	settleWorkspaceNavigation56(t, f, func() bool { return !a.opening })
	readingShot(t, f.view, "schedule-target")
	assertWorkspaceNavigationPair56(t, f, f.second.Path, "lists-b", "乙独立草稿", "乙自动化任务正文")
	finishWorkspaceNavigationList56(t, f, f.second.Path, "lists-b", "乙缓存会话")
}

func TestSidebarChatBackgroundCompletion(t *testing.T) {
	f := newWorkspaceNavigationFixture56(t)
	a := f.a
	b := dsh.Session{ID: "nav-b", CWD: f.first.Path, Title: "同区目标B", State: "running"}
	a.applyEvent(dsh.Event{SessionID: b.ID, Type: "turn/start"})
	a.refreshSessionList()
	list := nextWorkspaceNavigation56(t, f, "list")
	a.applyEvent(dsh.Event{SessionID: b.ID, Type: "turn/end"})
	f.release(t, list, []dsh.Session{a.sessions[0], b}, "")
	f.apply(t)
	a.requestSessionArchive(b.ID)
	if a.archiveConfirmID != "" || !a.archivedSessions[b.ID] {
		t.Error("pre-completion list resurrected running status of a finished background turn")
	}
	assertWorkspaceNavigationPair56(t, f, f.first.Path, "lists-a", "甲独立草稿", "甲会话原有正文")
}

func TestSidebarChatRemindersBehindPanel(t *testing.T) {
	a := sidebarNavigationFixture()
	a.stateDir = t.TempDir()
	a.panel = "plugins"
	a.applyEvent(dsh.Event{Type: "turn/end", SessionID: a.sessionID})
	a.applyEvent(dsh.Event{Type: "error", SessionID: "other-session"})
	a.nativeWorkspace.sidebar.reading = map[string]*sidebarReading{a.project.Path: {items: map[string]sidebarReadRecord{"other-session": {SessionID: "other-session", CompletedTurn: 1, ReadTurn: 1}}}}
	view := renderSidebar(a)
	if unread, _ := a.sidebarSessionReading(a.sessionID); !unread {
		t.Error("plugins hid an unseen completion and cleared its unread marker")
	}
	if unread, failed := a.sidebarSessionReading("other-session"); !unread || !failed {
		t.Error("failed reading refresh suppressed the next background error")
	}
	a.panel = ""
	view.Frame()
	if unread, _ := a.sidebarSessionReading(a.sessionID); unread {
		t.Error("visible session did not clear its local reminder")
	}
}

func TestSidebarChatArchiveFileOwner(t *testing.T) {
	f := newWorkspaceNavigationFixture56(t)
	a := f.a
	ops := a.originalFileOperations()
	ops.drags.root = t.TempDir()
	t.Cleanup(func() { _ = ops.Close() })
	handle, err := ops.drags.prepare(t.Context(), fileActionSource{Bytes: []byte("属于原对话的内容"), Name: "chat.txt"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, finish, err := ops.operation(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer finish()
	a.running["lists-a"] = true
	a.requestSessionArchive("lists-a")
	if ctx.Err() != nil {
		t.Fatal("requesting confirmation cancelled the displayed file operation")
	}
	delete(a.running, "lists-a")
	a.requestSessionArchive("lists-a")
	if ctx.Err() == nil {
		t.Error("archiving did not cancel the old file operation")
	}
	if _, err := a.takeNativeFileDrag(t.Context(), handle); err == nil {
		t.Error("blank session can still use a previous session's drag")
	}
}

func TestSidebarChatCollapsedReading(t *testing.T) {
	a := sidebarNavigationFixture()
	a.stateDir = t.TempDir()
	a.sidebarCollapsed = true
	a.completedSessions = map[string]bool{a.sessionID: true, "other-session": true}
	view := ui.NewTester(a.view, 890, 670)
	view.SetLocale("zh-CN")
	view.Frame()
	if _, visible := view.Find("消息"); !visible {
		t.Fatal("missing collapsed conversation")
	}
	if a.completedSessions[a.sessionID] || !a.completedSessions["other-session"] || a.nativeWorkspace.sidebar.viewing != a.sessionID {
		t.Fatal("visible conversation requires an expanded sidebar to acknowledge its reminder")
	}
	a.reportNativeRightbarPresentation(true, false, true)
	a.completedSessions[a.sessionID] = true
	view.Frame()
	if !a.completedSessions[a.sessionID] || a.nativeWorkspace.sidebar.viewing != "" {
		t.Error("fullscreen rightbar acknowledged hidden content")
	}
}

func TestSidebarChatArchiveFailureAndOtherNavigation(t *testing.T) {
	f := newWorkspaceNavigationFixture56(t)
	a := f.a
	a.setSessionPinned("lists-a", true)
	ops := a.originalFileOperations()
	t.Cleanup(func() { _ = ops.Close() })
	clickWorkspaceNavigation56(t, f, "sidebar", "同区目标C")
	request := nextWorkspaceNavigation56(t, f, "open")
	intent := a.sessionNavigation
	a.setComposerDraftText("必须保留的编辑")
	restore := breakWorkspaceNavigationStore56(t, f)
	a.requestSessionArchive("lists-a")
	if !strings.Contains(a.notice, "保存草稿失败") || a.archivedSessions["lists-a"] || !a.pinnedSessions["lists-a"] || ops.ctx.Err() != nil || a.sessionNavigation != intent {
		t.Fatalf("failed archive changed draft owner or navigation: %q", a.notice)
	}
	a.requestSessionArchive("lists-b")
	reloaded := &desktop{stateDir: a.stateDir}
	reloaded.loadSessionState()
	if !strings.Contains(a.notice, "清除当前会话失败") || reloaded.archivedSessions["lists-b"] || !reloaded.pinnedSessions["lists-a"] || a.sessionNavigation != intent {
		t.Fatalf("failed selection write changed the persisted sidebar or interrupted navigation: %q", a.notice)
	}
	restore()
	a.requestSessionArchive("lists-b")
	if !a.archivedSessions["lists-b"] || ops.ctx.Err() != nil || a.sessionNavigation != intent {
		t.Fatal("archiving B disrupted C or retired A")
	}
	releaseWorkspaceNavigation56(t, f, request, "同区目标C", "保留中的导航已完成")
	settleWorkspaceNavigation56(t, f, func() bool { return !a.opening })
	finishWorkspaceNavigationList56(t, f, f.first.Path, "nav-c", "同区目标C")
	assertWorkspaceNavigationPair56(t, f, f.first.Path, "nav-c", "C独立草稿", "保留中的导航已完成")
}

func TestSidebarChatArchiveStateWriteFailure(t *testing.T) {
	f := newWorkspaceNavigationFixture56(t)
	a := f.a
	a.stateDir = t.TempDir()
	if err := os.Mkdir(a.sessionStatePath(), 0700); err != nil {
		t.Fatal(err)
	}
	a.pinnedSessions["lists-a"] = true
	a.pinnedOrder = []string{"lists-a", "nav-c"}
	ops := a.originalFileOperations()
	defer ops.Close()
	a.requestSessionArchive("lists-a")
	if !strings.Contains(a.notice, "保存会话状态失败") || a.archivedSessions["lists-a"] || !a.pinnedSessions["lists-a"] || ops.ctx.Err() != nil || a.sessionID != "lists-a" {
		t.Errorf("failed state write hid the conversation or orphaned its files: %q", a.notice)
	}
	for _, p := range a.store.Snapshot().Projects {
		if p.Path == a.project.Path && p.SessionID != "lists-a" {
			t.Error("failed archive cleared the saved selection")
		}
	}
}

func TestSidebarChatRestoreOldArchive(t *testing.T) {
	f := newWorkspaceNavigationFixture56(t)
	a := f.a
	a.archivedSessions["lists-b"] = true
	a.selectProject(f.second.Path)
	if a.opening || a.sessionID != "" || a.composerDraftText() != "" || a.composerDraftState().owner.session != "" {
		t.Errorf("restored a previously archived row or exposed its draft in a new session: opening=%t draft=%q", a.opening, a.composerDraftText())
	}
	for _, p := range a.store.Snapshot().Projects {
		if p.Path == f.second.Path && p.ComposerDraft("lists-b").Text != "乙独立草稿" {
			t.Fatal("discarded archived draft")
		}
	}
}

func TestSidebarChatSharedHostUnopenedWorkspace(t *testing.T) {
	const fallback = " }else{\n  respond(q,{});\n }\n}\n"
	replacement := ` }else if(q.op==='call'&&q.service==='sessionStatus'&&q.method==='snapshot'){
  respond(q,{items:[{sessionId:'lists-b',completedTurn:2,readTurn:0,manualUnread:true}]});
 }else if(q.op==='call'&&q.service==='session'&&q.method==='search'){
  respond(q,{items:[{sessionId:'lists-b',snippet:'共享 Host 的正文命中'}],hasMore:false});
 }else{
  respond(q,{});
 }
}
`
	carrier := strings.Replace(workspaceListsCarrier56, fallback, replacement, 1)
	if carrier == workspaceListsCarrier56 {
		t.Fatal("shared Host carrier setup did not replace the fallback response")
	}
	f := newWorkspaceNavigationFixture56(t, carrier)
	a := f.a
	// Keep sidebar requests synchronous in this headless test; the real Host
	// client and workspace owner remain intact.
	a.window = nil
	a.nativeWorkspace.sidebar.reading = nil
	a.nativeWorkspace.sidebar.search = sidebarSearch{}
	a.workspaceQuery = "共享"
	f.view.Frame()
	if got := a.sidebarClient(f.second.Path); got != f.client {
		t.Errorf("unopened workspace did not use the shared Host client: %v", got)
	}
	reading := a.nativeWorkspace.sidebar.reading[f.second.Path]
	if reading == nil || !reading.ready {
		t.Errorf("unopened workspace reading was not loaded: %#v", reading)
	}
	if unread, _ := a.sidebarSessionReading("lists-b"); !unread {
		t.Error("unopened workspace lost the Host unread state")
	}
	page := a.nativeWorkspace.sidebar.search.projects[f.second.Path]
	if page == nil || !page.loading && page.err != nil || len(page.items) != 1 {
		t.Errorf("unopened workspace search did not reach the shared Host: %#v", page)
	}
	if !f.view.HasText("共享 Host 的正文命中") {
		t.Errorf("shared Host content snippet was not shown: %q", f.view.Texts())
	}
}

func TestSidebarChatPaletteFollowsVisibleRows(t *testing.T) {
	a := sidebarNavigationFixture()
	a.stateDir = t.TempDir()
	a.client = &dsh.Client{}
	a.loadSessionState()
	a.sessionNames[a.sessionID] = "左侧栏改过的标题"
	a.requestSessionArchive("other-session")
	a.panel = "schedules"
	if title := commandByID(t, a, mygoui.CommandSelectSession+":"+a.sessionID).Label; title != "会话 · 左侧栏改过的标题" {
		t.Errorf("palette ignores sidebar rename: %s", title)
	}
	a.HostRunCommand(mygoui.CommandSelectSession, a.sessionID)
	if a.panel != "" {
		t.Error("selecting the loaded conversation did not leave the tasks panel")
	}
	noCommandID(t, a, mygoui.CommandSelectSession+":other-session")
}
