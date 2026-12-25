package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

// Subagent session navigation reproduces ui-subagent's session-header lineage:
//
//   - ui-subagent/src/client/SubagentHeaderLineage.tsx:209-245: a child Session
//     renders its parent as a breadcrumb and its own title as a sibling
//     switcher; a root Session renders nothing here.
//   - ui-subagent/src/client/SubagentCatalog.tsx / SubagentCatalog.module.css:
//     the switcher lists the parent's direct children (the `subagentCatalog`
//     projection) with the current row marked.
//
// Entering a child uses the runtime's continuable-child read
// (internal/dsh/dsh.go:792-799 OpenSubagent), and the parent crumb returns to
// the root Session, whose transcript is the main session path.
const (
	// subagentCrumbHeight is the 28px header action row the crumb rides.
	subagentCrumbHeight = float32(28)
	subagentCrumbPadX   = float32(6)
	subagentCrumbGap    = float32(4)
	subagentCrumbRadius = float32(8)
	subagentCrumbFont   = float32(13)
	subagentCrumbLine   = float32(20)
	subagentMenuRowMin  = float32(34)
)

// isSubagentSession reports whether the Session on screen is a child.
func (a *desktop) isSubagentSession() bool {
	return a.sessionMeta.ParentSession != "" || a.sessionMeta.Origin == subagentOrigin
}

// subagentChildren maps every direct child of the Session on screen to the
// label its parent catalog gives it ("" when no catalog row named it).
//
// The official test is `summary.origin === 'subagent' && summary.parentId ===
// session.id` (ui-reference/src/client/index.ts:125-139), but dsh.Session
// carries no parentId (internal/dsh/dsh.go:77-94). The same parent edge is
// already held here as an address: the router map openSession reads when it
// enters a child (a.team.parents, official_subagent_nav.go:292-300) and each
// child's own snapshot header (sessionMeta.ParentSession, session_meta.go:
// 675-678). The parent's subtree catalog names the same children even when no
// frame of theirs was ever read (sessionMeta.Subagents, session_meta.go:
// 767-768), which is the list a parent gets back after a restart.
func (a *desktop) subagentChildren() map[string]string {
	if a.sessionID == "" {
		return nil
	}
	children := map[string]string{}
	// A label the catalog supplies fills a slot the routing map only knew by
	// address; an existing label is never blanked by a later unnamed source.
	add := func(id, label string) {
		if id == "" || id == a.sessionID {
			return
		}
		if existing, ok := children[id]; !ok || label != "" && existing == "" {
			children[id] = label
		}
	}
	for _, entry := range a.sessionMeta.Subagents {
		if entry.Mode != "external" {
			add(entry.ID, entry.Label)
		}
	}
	if meta := a.sessionMetas[a.sessionID]; meta != nil {
		for _, entry := range meta.Subagents {
			if entry.Mode != "external" {
				add(entry.ID, entry.Label)
			}
		}
	}
	for child, parent := range a.team.parents {
		if parent == a.sessionID {
			add(child, "")
		}
	}
	for id, meta := range a.sessionMetas {
		if meta != nil && meta.ParentSession == a.sessionID {
			add(id, "")
		}
	}
	return children
}

// ensureSubagentSiblings loads the parent's subagent catalog once so the
// switcher can list this child's siblings. When the parent Session was opened
// in this process its `subagentCatalog` projection is already folded and no
// read is needed (session_meta.go setProjection "subagentCatalog").
func (a *desktop) ensureSubagentSiblings() {
	sessionID, client := a.sessionID, a.client
	parentID := a.sessionMeta.ParentSession
	if sessionID == "" || parentID == "" || client == nil || a.window == nil {
		return
	}
	meta := a.sessionState()
	if meta.SiblingsLoaded || meta.SiblingsLoading {
		return
	}
	if parent := a.sessionMetas[parentID]; parent != nil && parent.Subagents != nil {
		meta.Siblings = parent.Subagents
		meta.ParentTitle = a.sessionNameByID(parentID)
		meta.SiblingsLoaded = true
		a.syncSessionState(meta)
		return
	}
	meta.SiblingsLoading = true
	a.syncSessionState(meta)
	go func() {
		ctx, cancel := context.WithTimeout(a.appContext(), 15*time.Second)
		defer cancel()
		raw, err := client.Call(ctx, "subagents", "listChildren", map[string]any{"parentSessionId": parentID})
		a.window.Update(func() {
			m := a.sessionMetas[sessionID]
			if m == nil {
				return
			}
			m.SiblingsLoading = false
			if err != nil {
				return
			}
			var entries []sessionSubagent
			if json.Unmarshal(raw, &entries) != nil {
				return
			}
			m.Siblings = entries
			m.ParentTitle = a.sessionNameByID(parentID)
			m.SiblingsLoaded = true
			if a.sessionID == sessionID {
				a.sessionMeta = *m
			}
		})
	}()
}

// sessionNameByID resolves one Session row's display title from the loaded
// session list.
func (a *desktop) sessionNameByID(id string) string {
	for _, session := range a.sessions {
		if session.ID == id {
			return sessionTitle(session.Title)
		}
	}
	if meta := a.sessionMetas[id]; meta != nil && meta.ParentTitle != "" {
		return meta.ParentTitle
	}
	if id == a.sessionID {
		return sessionTitle(a.sessionTitle)
	}
	return "主会话"
}

// subagentDisplayTitle is the child Session's own label: the parent catalog's
// entry name with the stored title as a fallback (SubagentHeaderLineage.tsx:
// 83-84 entryName/label).
func (a *desktop) subagentDisplayTitle() string {
	for _, entry := range a.sessionMeta.Siblings {
		if entry.ID == a.sessionID {
			if entry.Label != "" {
				return entry.Label
			}
			break
		}
	}
	return sessionTitle(a.sessionTitle)
}

// subagentBreadcrumb is the child Session's header lineage: the parent title
// as a back crumb, then this child's title as a sibling switcher. ok is false
// for a root Session, so the header keeps the plain title.
func (a *desktop) subagentBreadcrumb(c *ui.Context) (ui.Element, bool) {
	parentID := a.sessionMeta.ParentSession
	if parentID == "" || a.sessionID == "" {
		return ui.Element{}, false
	}
	a.ensureSubagentSiblings()
	title := a.subagentDisplayTitle()
	crumbs := ui.Row(c).Height(subagentCrumbHeight).Gap(subagentCrumbGap).AlignItems(ui.Center).Shrink(0)
	crumbs.Children(func() {
		parent := ui.ButtonBase(c).Row().Height(subagentCrumbHeight).
			Padding(0, subagentCrumbPadX).Gap(4).Radius(subagentCrumbRadius).
			AlignItems(ui.Center).Label(a.sessionNameByID(parentID)).
			Tooltip(officialStreamText(c, "返回主会话", "Back to the main session")).
			Cursor(ui.CursorPointer).TextColor(c.Theme().TextMuted)
		if parent.Hovered() {
			parent.Background(c.Theme().SurfaceHover).TextColor(c.Theme().Text)
		}
		parent.Children(func() {
			appText(c, a.sessionNameByID(parentID)).FontSize(subagentCrumbFont).
				FixedLineHeight(subagentCrumbLine).SingleLine().MaxWidth(180)
		})
		if parent.Clicked() {
			a.openParentSession(parentID)
		}
		glyph(c, "chevron-right-outline-regular", 12).TextColor(c.Theme().TextMuted)
		switcher := ui.ButtonBase(c).Row().Height(subagentCrumbHeight).
			Padding(0, subagentCrumbPadX).Gap(4).Radius(subagentCrumbRadius).
			AlignItems(ui.Center).
			Label(strings.ReplaceAll(officialText(c, "切换子智能体：{title}"), "{title}", title)).
			Tooltip(title).Cursor(ui.CursorPointer).TextColor(c.Theme().Text)
		if switcher.Hovered() {
			switcher.Background(c.Theme().SurfaceHover)
		}
		switcher.Children(func() {
			appText(c, title).FontSize(subagentCrumbFont).FixedLineHeight(subagentCrumbLine).
				FontWeight(500).SingleLine().MaxWidth(220)
			glyph(c, "chevron-down-outline-regular", 12).TextColor(c.Theme().TextMuted)
		})
		if switcher.Clicked() {
			a.setSubagentMenuOpen(!a.sessionMeta.SubagentMenuOpen)
		}
		open := a.sessionMeta.SubagentMenuOpen
		ui.PopoverBase(c, switcher, &open, func(panel ui.Element) {
			panel.Column().Width(260).Padding(4).Gap(2).Radius(12).
				Background(surfaceMenu(c.Theme().Dark)).Border(.5, c.Theme().Border).
				Label(officialText(c, "子智能体会话")).Children(func() {
				row := subagentSwitchRow(c, officialStreamText(c, "主会话", "Main session"), parentID == a.sessionID, "back")
				if row {
					a.setSubagentMenuOpen(false)
					a.openParentSession(parentID)
					return
				}
				for _, entry := range a.sessionMeta.Siblings {
					entry := entry
					active := entry.ID == a.sessionID
					label := entry.Label
					if label == "" {
						label = entry.ID
					}
					if subagentSwitchRow(c, label, active, entry.ID) {
						a.setSubagentMenuOpen(false)
						a.openSubagentSession(parentID, entry.ID, entry.Mode)
					}
				}
			})
		})
		if open != a.sessionMeta.SubagentMenuOpen {
			a.setSubagentMenuOpen(open)
		}
	})
	return crumbs, true
}

// setSubagentMenuOpen publishes the switcher's open state on the Session
// record, the stable owner across frames.
func (a *desktop) setSubagentMenuOpen(open bool) {
	meta := a.sessionState()
	meta.SubagentMenuOpen = open
	a.syncSessionState(meta)
}

// subagentSwitchRow draws one switcher row and reports whether it was clicked.
func subagentSwitchRow(c *ui.Context, label string, active bool, key string) bool {
	row := ui.ButtonBase(c.Key("subagent-switch/"+key)).Row().FillWidth().
		MinHeight(subagentMenuRowMin).Padding(6, 8).Gap(6).Radius(12).
		AlignItems(ui.Center).Label(label).Cursor(ui.CursorPointer)
	if row.Hovered() {
		row.Background(c.Theme().SurfaceHover)
	}
	row.Children(func() {
		appText(c, label).FontSize(13).FixedLineHeight(20).TextColor(c.Theme().Text).
			Grow(1).MinWidth(0).SingleLine()
		if active {
			glyph(c, "check-outline-regular", 14).TextColor(c.Theme().Accent)
		}
	})
	return row.Clicked()
}

// openParentSession opens the parent Session. When the parent is itself a
// child (nested delegation) its own direct parent is recorded first, so
// openSession reads it under the validated address instead of as a root.
func (a *desktop) openParentSession(parentID string) {
	if parentID == "" {
		return
	}
	if parent := a.sessionMetas[parentID]; parent != nil && parent.ParentSession != "" {
		if a.team.parents == nil {
			a.team.parents = map[string]string{}
		}
		if a.team.modes == nil {
			a.team.modes = map[string]string{}
		}
		a.team.parents[parentID] = parent.ParentSession
		mode := a.team.modes[parentID]
		if grandparent := a.sessionMetas[parent.ParentSession]; grandparent != nil {
			for _, entry := range grandparent.Subagents {
				if entry.ID == parentID && entry.Mode != "" {
					mode = entry.Mode
					break
				}
			}
		}
		if mode == "" {
			mode = "unknown"
		}
		a.team.modes[parentID] = mode
	}
	a.openSession(parentID)
}

// openSubagentSession opens one child under its direct parent. The parent map
// is what makes openSession use the runtime's OpenSubagent path
// (desktop.go:304-321), so a child's history is read under its validated
// address instead of as a top-level Session.
func (a *desktop) openSubagentSession(parentID, childID string, modes ...string) {
	if parentID == "" || childID == "" || childID == a.sessionID {
		return
	}
	if a.team.parents == nil {
		a.team.parents = map[string]string{}
	}
	if a.team.modes == nil {
		a.team.modes = map[string]string{}
	}
	mode := "continuable"
	if len(modes) != 0 && modes[0] != "" {
		mode = modes[0]
	} else if parent := a.sessionMetas[parentID]; parent != nil {
		for _, entry := range parent.Subagents {
			if entry.ID == childID && entry.Mode != "" {
				mode = entry.Mode
				break
			}
		}
	}
	a.team.parents[childID] = parentID
	a.team.modes[childID] = mode
	a.openSession(childID)
}

// forkSession creates an independent ordinary Session from the source's latest
// completed turn. Like the official sidebar action, it keeps the current
// conversation and draft on screen and refreshes the project catalog.
func (a *desktop) forkSession(id string) {
	a.forkSessionAt(id, 0)
}

type sessionForkKey struct {
	client        *dsh.Client
	path, session string
}

func (a *desktop) forkingSession(id string) bool {
	return a.pendingForks[sessionForkKey{a.client, a.project.Path, id}]
}

func (a *desktop) forkingInWorkspace() bool {
	for key := range a.pendingForks {
		if key.client == a.client && key.path == a.project.Path {
			return true
		}
	}
	return false
}

// forkSessionAt creates an independent Session from the source at one durable
// message boundary. Zero lets the Host choose its latest completed turn;
// a message-level branch passes the real turn/end seq it already has.
func (a *desktop) forkSessionAt(id string, boundary int64) {
	client, path := a.client, a.project.Path
	if client == nil || path == "" || id == "" || a.window == nil || a.opening || a.forkingSession(id) {
		return
	}
	if a.pendingForks == nil {
		a.pendingForks = make(map[sessionForkKey]bool)
	}
	key := sessionForkKey{client, path, id}
	a.pendingForks[key] = true
	a.notice = ""
	a.window.Invalidate()
	go func() {
		ctx, cancel := context.WithTimeout(a.appContext(), 30*time.Second)
		defer cancel()
		result := requestSessionFork(ctx, client, path, id, boundary)
		a.window.Update(func() {
			delete(a.pendingForks, key)
			notice := a.notice
			a.completeSessionFork(client, path, result)
			if result.err == nil && result.refreshErr == nil {
				a.notice = notice
			}
		})
	}()
}

// messageBoundarySeq reads the durable event seq a transcript row is keyed by.
// Multi-block assistant rows append a block index, which is not part of the seq.
func messageBoundarySeq(id string) int64 {
	if index := strings.IndexByte(id, ':'); index >= 0 {
		id = id[:index]
	}
	seq, _ := strconv.ParseInt(id, 10, 64)
	return seq
}

type sessionForkResult struct {
	id         string
	sessions   []dsh.Session
	err        error
	refreshErr error
}

// requestSessionFork sends one official request object; omitting atSeq lets
// the Host choose its completed-turn boundary. No local transcript is copied.
func requestSessionFork(ctx context.Context, client *dsh.Client, path, id string, atSeq int64) sessionForkResult {
	request := map[string]any{"sessionId": id, "allowMigration": false}
	if atSeq > 0 {
		request["atSeq"] = atSeq
	}
	raw, err := client.Call(ctx, "session", "fork", request)
	if err != nil {
		return sessionForkResult{err: err}
	}
	var created struct {
		SessionID string `json:"sessionId"`
	}
	if err := json.Unmarshal(raw, &created); err != nil {
		return sessionForkResult{err: fmt.Errorf("decode session/fork: %w", err)}
	}
	if strings.TrimSpace(created.SessionID) == "" || created.SessionID == id {
		return sessionForkResult{err: errors.New("session/fork returned no distinct session identity")}
	}
	result := sessionForkResult{id: created.SessionID}
	result.sessions, result.refreshErr = client.List(ctx, path)
	if result.refreshErr == nil {
		for _, session := range result.sessions {
			if session.ID == result.id {
				return result
			}
		}
		result.refreshErr = errors.New("the created session is not in the Host session catalog")
	}
	return result
}

func (a *desktop) completeSessionFork(client *dsh.Client, path string, result sessionForkResult) {
	if a.client != client || a.project.Path != path {
		return
	}
	if result.err != nil {
		var rejection *dsh.RequestError
		if errors.As(result.err, &rejection) && rejection.Code == "session/migration-required" {
			a.notice = "请先打开原会话完成迁移，再创建分支：" + result.err.Error()
		} else if errors.As(result.err, &rejection) && rejection.Code == "session/workspace-attach-failed" {
			a.notice = "会话已分叉，但未能关联到工作区：" + result.err.Error()
		} else {
			a.notice = "无法分叉会话，请重试：" + result.err.Error()
		}
		return
	}
	if result.refreshErr != nil {
		a.notice = "会话已分叉（" + result.id + "），但刷新会话列表失败：" + result.refreshErr.Error()
		return
	}
	a.sessions = result.sessions
	if a.workspaceSessions == nil {
		a.workspaceSessions = map[string][]dsh.Session{}
	}
	a.workspaceSessions[path] = result.sessions
	a.notice = ""
}
