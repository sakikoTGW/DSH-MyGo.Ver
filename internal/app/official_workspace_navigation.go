package app

import (
	"context"
	"path/filepath"
	"strings"
	"time"

	"dsh-mygo/internal/core/workspace"
	"dsh-mygo/internal/host/dsh"
)

// One UI-owned transaction covers request cancellation, callbacks and replay.
// project/session/composer remain the loaded pair until this owner commits.
type foregroundSessionNavigation struct {
	create                         bool
	client                         *dsh.Client
	source                         *dsh.Client // foreground client until an isolated switch commits
	path, id, preset, parent, mode string
	revision                       uint64
	ctx                            context.Context
	cancel                         context.CancelFunc
	after                          []func()
	failure                        []func(string)
	selection                      func()
	send                           bool
	firstDraft                     workspace.DraftSnapshot
	firstPrompt                    string
	list                           *workspaceSessionListRefresh
	events                         []dsh.Event
	eventBytes                     int
	overflow, resynced             bool
}

func (a *desktop) sessionNavigationCurrent(n *foregroundSessionNavigation) bool {
	if n == nil || a.sessionNavigation != n || a.selectRevision != n.revision {
		return false
	}
	if n.source != nil {
		return a.client == n.source
	}
	return a.client == n.client
}

func (a *desktop) cancelSessionNavigation() {
	if n := a.sessionNavigation; n != nil {
		n.cancel()
		a.selectRevision++
	}
	a.sessionNavigation = nil
	a.opening = false
	a.openingEvents = nil
	a.selectionAfterOpen = nil
	a.sendAfterOpen = false
}

// Only an explicit navigation gesture leaves a panel. A late RPC must not
// close a page the user selected while history was loading.
func (a *desktop) showConversationPage() {
	a.panel, a.activeTab = "", ""
	a.narrowExpanded = false
	if a.nativeMainPanelKey != "" || a.nativeLayout != nil && a.nativeLayout.panel != "" {
		_ = a.nativeLayoutFace().selectPanel(nil)
	} else if a.nativeLayout != nil {
		a.nativeLayout.cancelNavigation()
	}
}

func (a *desktop) navigateSessionTarget(path, id string, after func()) {
	if path == "" || id == "" || a.archivedSessions[id] {
		return
	}
	a.showConversationPage()
	if id == a.sessionID && path == a.project.Path && a.sessionNavigation == nil {
		if after != nil {
			after()
		}
		return
	}
	if a.client == nil && path != a.project.Path {
		a.requestedSession = id
		a.selectProject(path)
		a.selectionAfterOpen = after
		return
	}
	a.openSessionTargetWithPreset(path, id, "", after, nil, nil)
}

func (a *desktop) openSessionTargetWithPreset(path, id, preset string, after func(), failure func(string), list *workspaceSessionListRefresh) {
	fail := func(message string) {
		if failure != nil {
			failure(message)
		}
	}
	client := a.client
	if client == nil || path == "" {
		fail("当前没有打开项目，请先连接一个项目。")
		return
	}
	if n := a.sessionNavigation; n != nil && a.sessionNavigationCurrent(n) && n.path == path && n.id == id && n.preset == preset && id != "" {
		if after != nil {
			n.after = append(n.after, after)
		}
		if failure != nil {
			n.failure = append(n.failure, failure)
		}
		return
	}
	// Creation is not an idempotent navigation request. Never repeat it in flight.
	if a.opening && (id == "" || a.sessionNavigation == nil) {
		fail("正在打开项目，请稍候。")
		return
	}
	if !a.flushDraft() {
		fail(a.notice)
		return
	}
	if id != "" && path == a.project.Path && id == a.sessionID {
		if a.sessionNavigation != nil {
			a.cancelSessionNavigation()
		}
		if after != nil {
			after()
		}
		return
	}
	// Validate the target without selecting it or changing recent-workspace order.
	target := a.project
	if path != target.Path {
		target = workspace.Project{}
		if a.store != nil {
			for _, p := range a.store.Snapshot().Projects {
				if p.Path == path {
					target = p
					break
				}
			}
		}
		if target.Path == "" {
			fail("目标工作区尚未添加。")
			return
		}
	}
	selection, send := a.selectionAfterOpen, a.sendAfterOpen
	var prepared *draftSessionPreparation
	if id == "" && a.draftSession.matches(client, path, a.selectRevision) {
		prepared = a.draftSession
	}
	a.draftSession = nil
	if a.sessionNavigation != nil {
		a.cancelSessionNavigation()
		selection, send = nil, false
	}
	a.selectionAfterOpen, a.sendAfterOpen = nil, false
	a.selectRevision++
	ctx, cancel := context.WithCancel(a.appContext())
	n := &foregroundSessionNavigation{create: id == "", client: client, path: path, id: id, preset: preset, parent: a.team.parents[id], mode: a.team.modes[id], revision: a.selectRevision, ctx: ctx, cancel: cancel, selection: selection, send: send, list: list}
	if n.send {
		n.firstDraft, n.firstPrompt = a.composerDraftSnapshot(), a.composerPromptText()
	}
	if n.mode == "" {
		n.mode = "continuable"
	}
	if after != nil {
		n.after = append(n.after, after)
	}
	if failure != nil {
		n.failure = append(n.failure, failure)
	}
	if list != nil {
		list.revision = n.revision
	}
	a.sessionNavigation = n
	a.opening = true
	a.openingEvents = nil
	a.notice = ""
	var excluded map[string]bool
	if id == "" {
		excluded = a.draftSessionExclusions(path, n.send)
	}
	// Compatibility-log work uses an immutable target view, never the foreground
	// project which may change while its transport request is still finishing.
	history := &desktop{stateDir: a.stateDir, isolateWorkspaces: a.isolateWorkspaces, project: target, sessions: copyWorkspaceSessionRows(a.workspaceSessions[path])}
	var waitTarget func(context.Context) (*dsh.Client, error)
	if a.isolateWorkspaces && path != a.project.Path {
		n.source = client
		waitTarget = a.prepareNativeWorkspaceHost(path)
	}
	go func() {
		if waitTarget != nil {
			destination, err := waitTarget(n.ctx)
			if err != nil {
				a.updateRuntimeUI(func() { a.failSessionNavigation(n, "连接目标工作区失败："+err.Error()) })
				return
			}
			client = destination
		}
		requestCtx, done := context.WithTimeout(n.ctx, 25*time.Second)
		defer done()
		var session dsh.Session
		var err error
		if requestCtx.Err() != nil {
			return
		}
		if id != "" && n.parent == "" && !history.prepareMainSessionLog(id) {
			a.updateRuntimeUI(func() { a.rejectUnaddressedChild(n) })
			return
		}
		switch {
		case id == "":
			session, err = claimDraftSession(requestCtx, client, path, preset, excluded, prepared)
		default:
			session, err = client.OpenWindow(requestCtx, path, id, n.parent, n.mode)
		}
		migrated := false
		if err != nil && n.ctx.Err() == nil && id != "" && n.parent == "" && newerCatalogFact(err) && history.migrateImportedLog(id, err) {
			retry, stop := context.WithTimeout(n.ctx, 25*time.Second)
			session, err = client.OpenWindow(retry, path, id, n.parent, n.mode)
			stop()
			migrated = err == nil
		}
		readOnly := false
		if err != nil && n.ctx.Err() == nil && n.parent == "" {
			if recovered, ok := history.readOnlyHistory(id, err); ok {
				session, err, readOnly = recovered, nil, true
			}
		}
		a.updateRuntimeUI(func() {
			n.client = client
			a.finishSessionNavigation(n, session, err, readOnly, migrated)
		})
	}()
}

// A saved selection or a previously built menu can outlive a preview. Retire
// only the invalid target, keeping both the loaded conversation and its draft.
func (a *desktop) rejectUnaddressedChild(n *foregroundSessionNavigation) {
	if !a.sessionNavigationCurrent(n) {
		return
	}
	mark := func(rows []dsh.Session) {
		for i := range rows {
			if rows[i].ID == n.id {
				rows[i].Origin = subagentOrigin
			}
		}
	}
	mark(a.workspaceSessions[n.path])
	if a.project.Path == n.path {
		mark(a.sessions)
	}
	a.cancelSessionNavigation()
	if n.list != nil {
		n.list.revision = a.selectRevision
		a.finishWorkspaceOpenList(n.list)
	}
	a.refreshNativeSessionCatalog()
	for _, failure := range n.failure {
		failure("请从所属主会话打开子会话。")
	}
}

func (a *desktop) failSessionNavigation(n *foregroundSessionNavigation, message string) {
	if !a.sessionNavigationCurrent(n) {
		return
	}
	a.cancelSessionNavigation()
	a.notice = message
	for _, failure := range n.failure {
		failure(message)
	}
}

func (a *desktop) finishSessionNavigation(n *foregroundSessionNavigation, session dsh.Session, err error, readOnly, migrated bool) {
	if !a.sessionNavigationCurrent(n) {
		return
	}
	if err != nil {
		a.failSessionNavigation(n, "打开会话失败："+err.Error())
		return
	}
	if n.source != nil {
		if owner := a.runtimes[n.path]; owner == nil || owner.client != n.client {
			a.failSessionNavigation(n, "目标工作区连接已变更，请重试。")
			return
		}
	}
	if session.ID == "" || n.id != "" && session.ID != n.id {
		a.failSessionNavigation(n, "打开会话失败：目标会话身份不匹配。")
		return
	}
	if a.archivedSessions[session.ID] {
		a.failSessionNavigation(n, "会话已归档，请先在侧栏取消归档。")
		return
	}
	if session.CWD != "" && !strings.EqualFold(filepath.Clean(session.CWD), filepath.Clean(n.path)) {
		a.failSessionNavigation(n, "打开会话失败：目标会话的工作区不匹配。")
		return
	}
	if session.CWD == "" {
		session.CWD = n.path
	}
	if n.overflow {
		if n.resynced {
			a.failSessionNavigation(n, "打开期间会话更新过多，请重新打开以同步完整内容。")
			return
		}
		// An unknown creation ID or an unusually busy target can exceed the bounded
		// staging buffer. Refresh once under this same owner instead of committing a
		// silently truncated transcript. No normal navigation performs this extra read.
		n.resynced, n.overflow = true, false
		n.id = session.ID
		n.events, n.eventBytes = nil, 0
		go func() {
			ctx, cancel := context.WithTimeout(n.ctx, 25*time.Second)
			defer cancel()
			latest, openErr := n.client.OpenWindow(ctx, n.path, session.ID, n.parent, n.mode)
			a.updateRuntimeUI(func() { a.finishSessionNavigation(n, latest, openErr, readOnly, migrated) })
		}()
		return
	}
	// The old composer remains editable while opening: save its latest semantic
	// snapshot before changing even the persisted selected workspace.
	if !a.flushDraft() {
		a.failSessionNavigation(n, a.notice)
		return
	}
	target := a.project
	cross := target.Path != n.path
	var carried *workspace.DraftSnapshot
	claimed := false
	if n.create && !cross && a.composerDraftState().owner == (composerDraftKey{n.path, ""}) {
		snapshot := a.composerDraftState().saved
		carried = &snapshot
	}
	if a.store != nil {
		if n.create && cross {
			for _, project := range a.store.Snapshot().Projects {
				if project.Path != n.path {
					continue
				}
				_, unassigned := project.Drafts[""]
				if unassigned || project.SessionID == "" {
					snapshot := project.ComposerDraft("")
					if !composerSnapshotsEqual(snapshot, project.ComposerDraft(session.ID)) {
						if err := a.store.SetComposerDraft(n.path, session.ID, snapshot); err != nil {
							a.failSessionNavigation(n, "保存草稿失败："+err.Error())
							return
						}
					}
					carried = &snapshot
				}
				break
			}
		}
		if n.parent == "" && !cross && carried != nil && carried.Text != "" {
			ok, err := a.store.ClaimComposerDraft(n.path, session.ID, *carried)
			if err != nil {
				a.failSessionNavigation(n, "保存草稿失败："+err.Error())
				return
			}
			if !ok {
				a.failSessionNavigation(n, "草稿已变化，为避免覆盖已保留原草稿，请检查后重试。")
				return
			}
			claimed = true
		} else if n.parent == "" {
			if err := a.store.SetSession(n.path, session.ID); err != nil {
				a.failSessionNavigation(n, "保存当前会话失败："+err.Error())
				return
			}
		}
		if cross {
			var activateErr error
			target, activateErr = a.store.Activate(n.path)
			if activateErr != nil {
				a.failSessionNavigation(n, "选择项目文件夹失败："+activateErr.Error())
				return
			}
		}
	}
	previousProject, previousSessions := a.project, a.sessions
	a.project = target
	if cross {
		a.sessions = copyWorkspaceSessionRows(a.workspaceSessions[n.path])
	}
	if carried != nil && (cross || claimed) {
		a.composerDraftState().bySession[composerDraftKey{n.path, session.ID}] = *carried
	}
	if !a.activateComposerSession(session.ID, n.create) {
		a.project, a.sessions = previousProject, previousSessions
		a.failSessionNavigation(n, a.notice)
		return
	}
	// The new session now owns its draft, even if the subsequent send fails.
	// Retire only the exact unassigned copy, never the outgoing workspace's draft.
	if claimed {
		a.composerDraftState().bySession[composerDraftKey{n.path, ""}] = workspace.DraftSnapshot{}
	} else if carried != nil && carried.Text != "" {
		a.clearStoredComposerDraft(n.path, "", *carried)
	}
	// Cancel the old owner's operations immediately. Waiting for IO and staged
	// export cleanup happens away from the UI; old callbacks check its cancelled ctx.
	a.retireNavigationFileSources()
	if cross {
		a.closeOptionalFeatures()
		a.schedule = scheduleState{}
		if a.isolateWorkspaces {
			a.switchWorkspaceServices(n.client)
		}
	}
	if a.store != nil {
		a.projects = a.store.Snapshot().Projects
	}
	for _, existing := range a.runtimes {
		if existing != nil && existing.client == n.client {
			a.runtimes[n.path] = existing
			if existing.active == nil {
				existing.active = map[string]struct{}{}
			}
			existing.active[session.ID] = struct{}{}
			break
		}
	}
	a.project.SessionID = session.ID
	a.readOnlySession = readOnly
	a.stopping = false
	a.sessionNavigation = nil
	a.opening = false
	a.openingEvents = n.events
	n.events = nil
	n.cancel()
	a.showSession(session)
	a.finishWorkspaceOpenList(n.list)
	if readOnly {
		a.notice = readOnlyHistoryNotice
	} else if migrated {
		a.notice = migratedHistoryNotice
	}
	if n.selection != nil {
		n.selection()
	}
	for _, after := range n.after {
		after()
	}
	if n.send && a.client == n.client && a.project.Path == n.path && a.sessionID == session.ID && a.sessionNavigation == nil {
		// The editor can already contain the next message.
		a.sendDraft(false, n.firstDraft, n.firstPrompt)
	}
}

func (a *desktop) retireNavigationFileSources() {
	operations := a.fileActions.originals
	a.fileActions.originals = nil
	if operations == nil {
		return
	}
	operations.mu.Lock()
	operations.closed = true
	operations.cancel()
	operations.mu.Unlock()
	operations.drags.mu.Lock()
	operations.drags.closed = true
	operations.drags.cancel()
	operations.drags.mu.Unlock()
	go func() { _ = operations.Close() }()
}

const navigationEventLimit56 = 1024
const navigationEventByteLimit56 = 8 * 1024 * 1024

func (a *desktop) queueOpeningEvent(event dsh.Event) {
	n := a.sessionNavigation
	if !a.opening || !a.sessionNavigationCurrent(n) || event.SessionID == "" || n.id != "" && event.SessionID != n.id {
		return
	}
	if event.Type == "snapshot" {
		// A new snapshot is the authoritative replacement for this stream's earlier
		// frames. Global interaction/running state is applied live by follow as well.
		if n.id != "" {
			// A long history can exceed the live update budget on every Open.
			// Keep one bridge-bounded snapshot first, then budget the deltas.
			// Preserve any prior overflow: a window may not cover a gap.
			n.events = []dsh.Event{event}
			n.eventBytes = 0
			return
		}
		// Until Create returns the ID, snapshots from multiple sessions share
		// the same budget. A retry will have a known target.
		kept := n.events[:0]
		n.eventBytes = 0
		for _, previous := range n.events {
			if previous.SessionID != event.SessionID {
				kept = append(kept, previous)
				n.eventBytes += navigationEventBytes56(previous)
			}
		}
		n.events = kept
	}
	bytes := navigationEventBytes56(event)
	if n.overflow || len(n.events) >= navigationEventLimit56 || n.eventBytes+bytes > navigationEventByteLimit56 {
		n.overflow = true
		return
	}
	n.events = append(n.events, event)
	n.eventBytes += bytes
}

func navigationEventBytes56(event dsh.Event) int {
	size := 256 + len(event.Raw) + len(event.Text) + len(event.Questions) + len(event.Reason) + len(event.CallID) + len(event.ToolName) + len(event.SessionID) + len(event.Type) + len(event.Status)
	if event.Error != nil {
		size += len(event.Error.Code) + len(event.Error.Message) + len(event.Error.Details)
	}
	return size
}
