package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"dsh-mygo/internal/host/dsh"
	"dsh-mygo/internal/host/sessionsearch"
	"github.com/egoist/mygo/ui"
	"golang.org/x/text/unicode/norm"
)

// sidebarState owns search, reading snapshots and persisted browser view choices.
type sidebarState struct {
	reading                 map[string]*sidebarReading
	search                  sidebarSearch
	viewing                 string
	workspaceMenu           string
	createIn                string
	renamePath, renameDraft string
	groupBy                 string
	viewOptionsOpen         bool
}

type sidebarReading struct {
	client            *dsh.Client
	items             map[string]sidebarReadRecord
	ready, loading    bool
	err               error
	nextRefresh       time.Time
	selected, entered string
}

type sidebarReadRecord struct {
	SessionID     string `json:"sessionId"`
	CompletedTurn int    `json:"completedTurn"`
	Failed        bool   `json:"failed"`
	ReadTurn      int    `json:"readTurn"`
	ManualUnread  bool   `json:"manualUnread"`
}

func (r sidebarReadRecord) unread() bool { return r.ManualUnread || r.CompletedTurn > r.ReadTurn }

type sidebarReadAction struct {
	Type        string `json:"type"`
	ThroughTurn *int   `json:"throughTurn,omitempty"`
}

type sidebarSearch struct {
	query    string
	ctx      context.Context
	cancel   context.CancelFunc
	ready    <-chan struct{}
	projects map[string]*sidebarSearchPage
}

type sidebarSearchPage struct {
	client           *dsh.Client
	items            []sidebarSearchHit
	hasMore, loading bool
	err              error
	revision         uint64
	sources          []sessionsearch.Source
}

type sidebarSearchHit = sessionsearch.Hit

type sidebarSearchRow struct {
	path, workspace, snippet string
	session                  dsh.Session
	score                    int
}

const sidebarSearchLimit = 20 // api/session-controller SESSION_SEARCH_RESULT_LIMIT.

func (a *desktop) sidebarClient(path string) *dsh.Client {
	client := a.client
	if path != a.project.Path {
		if a.isolateWorkspaces {
			client = nil
		}
		// Only a shared Host can query an unopened workspace.
		if r := a.runtimes[path]; r != nil && r.client != nil {
			client = r.client
		}
	}
	if client == nil {
		return nil
	}
	// A runtime has no usable request transport until its event channel exists.
	if client.Events() == nil {
		return nil
	}
	return client
}

func (a *desktop) sidebarProjectSessions(path string) []dsh.Session {
	if path == a.project.Path && a.sessions != nil {
		return a.sessions
	}
	return a.workspaceSessions[path]
}

// sidebarRequest returns results on the UI thread. A headless native test has
// no window and uses the same operation synchronously.
func (a *desktop) sidebarRequest(parent context.Context, work func(context.Context) (json.RawMessage, error), apply func(json.RawMessage, error)) {
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithTimeout(parent, 15*time.Second)
	if a.window == nil {
		defer cancel()
		raw, err := work(ctx)
		apply(raw, err)
		return
	}
	win := a.window
	go func() {
		defer cancel()
		raw, err := work(ctx)
		if parent.Err() != nil {
			return // Superseded query or closed application. No repaint needed.
		}
		win.Update(func() { apply(raw, err) })
	}()
}

func decodeSidebarReading(raw json.RawMessage) (map[string]sidebarReadRecord, error) {
	var value struct {
		Items *[]sidebarReadRecord `json:"items"`
	}
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil, err
	}
	if value.Items == nil {
		return nil, errors.New("sessionStatus snapshot has no items")
	}
	items := make(map[string]sidebarReadRecord, len(*value.Items))
	for _, item := range *value.Items {
		if item.SessionID == "" || item.ReadTurn < 0 || item.CompletedTurn < item.ReadTurn {
			return nil, errors.New("invalid sessionStatus record")
		}
		items[item.SessionID] = item
	}
	return items, nil
}

func (a *desktop) refreshSidebarReading(path string, reading *sidebarReading, actionID string, action sidebarReadAction) {
	if reading.loading || reading.client == nil {
		return
	}
	reading.loading = true
	client := reading.client
	a.sidebarRequest(a.ctx, func(ctx context.Context) (json.RawMessage, error) {
		if actionID != "" {
			if _, err := client.Call(ctx, "sessionStatus", "mark", actionID, action); err != nil {
				return nil, err
			}
		}
		return client.Call(ctx, "sessionStatus", "snapshot")
	}, func(raw json.RawMessage, err error) {
		if a.nativeWorkspace.sidebar.reading[path] != reading || a.sidebarClient(path) != client {
			return
		}
		reading.loading = false
		reading.nextRefresh = time.Now().Add(time.Second)
		var items map[string]sidebarReadRecord
		if err == nil {
			items, err = decodeSidebarReading(raw)
		}
		reading.err = err
		reading.ready = err == nil
		if err != nil {
			if actionID != "" {
				a.notice = "无法确认会话已读状态，请重新打开会话后重试：" + err.Error()
			}
			return
		}
		reading.items = items
	})
}

// syncSidebarReading keeps manual reminders until an actual Session switch.
// Automatic acknowledgements require that the completed turn reached the view.
func (a *desktop) syncSidebarReading(c *ui.Context) {
	a.nativeWorkspace.sidebar.viewing = ""
	if a.conversationPageOpen() && c.WindowActive() && !c.WindowHidden() && !a.rightbarIsFullscreen(c) {
		a.nativeWorkspace.sidebar.viewing = a.sessionID
		a.markSessionRead(a.sessionID)
	}
	if a.nativeWorkspace.sidebar.reading == nil {
		a.nativeWorkspace.sidebar.reading = map[string]*sidebarReading{}
	}
	for _, project := range a.projects {
		path := project.Path
		client := a.sidebarClient(path)
		reading := a.nativeWorkspace.sidebar.reading[path]
		if client == nil {
			if reading != nil {
				reading.ready = false
			}
			continue
		}
		if reading == nil || reading.client != client {
			reading = &sidebarReading{client: client}
			a.nativeWorkspace.sidebar.reading[path] = reading
		}
		selected := ""
		if path == a.project.Path {
			selected = a.sessionID
		}
		if selected != reading.selected {
			reading.selected, reading.entered = selected, selected
		}
		if !reading.loading && !time.Now().Before(reading.nextRefresh) {
			a.refreshSidebarReading(path, reading, "", sidebarReadAction{})
		}
		if reading.ready && !reading.loading && selected != "" && selected == a.nativeWorkspace.sidebar.viewing {
			record := reading.items[selected]
			if reading.entered == selected && !record.ManualUnread {
				reading.entered = ""
			}
			if action, ok := a.sidebarAcknowledgement(record, reading.entered == selected); ok {
				reading.entered = ""
				a.refreshSidebarReading(path, reading, selected, action)
			}
		}
		c.After(time.Second)
	}
}

func (a *desktop) sidebarAcknowledgement(record sidebarReadRecord, entered bool) (sidebarReadAction, bool) {
	if record.SessionID == "" || !record.unread() || !entered && record.CompletedTurn <= record.ReadTurn {
		return sidebarReadAction{}, false
	}
	turn := record.CompletedTurn
	if turn > 0 {
		received := false
		for observed := range a.sessionMeta.turnEnds {
			if observed >= turn {
				received = true
			}
		}
		for observed := range a.sessionMeta.turnStarts {
			if observed > turn {
				received = true
			}
		}
		if !received {
			return sidebarReadAction{}, false
		}
	}
	kind := "acknowledge"
	if entered {
		kind = "read"
	}
	return sidebarReadAction{Type: kind, ThroughTurn: &turn}, true
}

func (a *desktop) markSidebarSession(path, id string, unread bool) {
	reading := a.nativeWorkspace.sidebar.reading[path]
	if reading == nil || !reading.ready || reading.loading || reading.client != a.sidebarClient(path) || a.archivedSessions[id] {
		return
	}
	action := sidebarReadAction{Type: "unread"}
	if !unread {
		turn := reading.items[id].CompletedTurn
		action = sidebarReadAction{Type: "read", ThroughTurn: &turn}
	}
	// A manual mark on the open Session must not be consumed by the next frame.
	if id == reading.selected {
		reading.entered = ""
	}
	a.refreshSidebarReading(path, reading, id, action)
}

func (a *desktop) sidebarSessionReading(id string) (unread, failed bool) {
	for _, project := range a.projects {
		reading := a.nativeWorkspace.sidebar.reading[project.Path]
		if reading == nil || reading.items == nil {
			continue
		}
		for _, session := range a.sidebarProjectSessions(project.Path) {
			if session.ID == id {
				record, exists := reading.items[id]
				unread := record.ManualUnread || id != a.nativeWorkspace.sidebar.viewing && record.CompletedTurn > record.ReadTurn
				if m := a.sessionMetas[id]; m != nil && m.lastEndTurn > record.CompletedTurn && (a.completedSessions[id] || a.failedSessions[id]) {
					// The latest live turn can beat a previous Host snapshot.
					return true, a.failedSessions[id]
				}
				if !reading.ready || !exists {
					return unread || a.completedSessions[id] || a.failedSessions[id], unread && record.Failed || a.failedSessions[id]
				}
				return unread, unread && record.Failed
			}
		}
	}
	return a.completedSessions[id] || a.failedSessions[id], a.failedSessions[id]
}

func (a *desktop) syncSidebarSearch() {
	a.syncSessionSearch(&a.nativeWorkspace.sidebar.search, strings.TrimSpace(a.workspaceQuery))
}

func (a *desktop) syncSessionSearch(search *sidebarSearch, query string) {
	if query != search.query || a.messageCatalogChanged(search) {
		if search.cancel != nil {
			search.cancel()
		}
		*search = sidebarSearch{query: query}
	}
	if query == "" {
		return
	}
	if search.projects == nil {
		search.projects = map[string]*sidebarSearchPage{}
	}
	// session/search takes only a query. Workspaces on the same Host share
	// one page, and sessionSearchRows assigns its hits to their owning paths.
	var hosts map[*dsh.Client]*sidebarSearchPage
	for _, project := range a.projects {
		path, client := project.Path, a.sidebarClient(project.Path)
		page := search.projects[path]
		if page != nil && page.client == client {
			continue
		}
		if client == nil {
			search.projects[path] = &sidebarSearchPage{err: errors.New("工作区尚未连接，无法搜索会话历史")}
			continue
		}
		if hosts == nil {
			hosts = make(map[*dsh.Client]*sidebarSearchPage)
			for _, existing := range search.projects {
				if existing != nil && existing.client != nil {
					hosts[existing.client] = existing
				}
			}
		}
		if existing := hosts[client]; existing != nil {
			search.projects[path] = existing
			continue
		}
		page = &sidebarSearchPage{client: client, loading: true}
		search.projects[path], hosts[client] = page, page
		// Local searches don't start a process or issue an RPC. Let them
		// overlap the input frame. Legacy transports keep the shared timer.
		if search.cancel == nil {
			parent := a.ctx
			if parent == nil {
				parent = context.Background()
			}
			ctx, cancel := context.WithCancel(parent)
			search.ctx, search.cancel = ctx, cancel
		}
		index := client.MessageIndex()
		if index != nil {
			page.sources = a.messageSources(client)
			page.revision = index.Revision()
			if win := a.window; win != nil {
				parent := search.ctx
				index.OnChange(func() {
					if parent.Err() == nil {
						win.Invalidate()
					}
				})
			}
		} else if search.ready == nil {
			ready := make(chan struct{})
			search.ready = ready
			timer := time.AfterFunc(18*time.Millisecond, func() { close(ready) })
			cancel := search.cancel
			search.cancel = func() {
				cancel()
				timer.Stop()
			}
		}
		parent, ready := search.ctx, search.ready
		a.requestMessageHits(parent, page, query, ready, func(hits []sidebarSearchHit, more bool, err error) {
			if search.query != query || search.ctx != parent || parent.Err() != nil {
				return
			}
			// The first workspace may have switched Hosts during the read.
			active := false
			for _, project := range a.projects {
				if search.projects[project.Path] == page && a.sidebarClient(project.Path) == client {
					active = true
					break
				}
			}
			if !active {
				for path, stale := range search.projects {
					if stale == page {
						delete(search.projects, path)
					}
				}
				return
			}
			page.loading = false
			page.items, page.hasMore, page.err = hits, more, err
		})
	}
	if len(search.projects) > len(a.projects) {
		current := make(map[string]*sidebarSearchPage, len(a.projects))
		for _, project := range a.projects {
			current[project.Path] = search.projects[project.Path]
		}
		search.projects = current
	}
}

// sidebarSearchResults follows tree.ts deriveSearchResults: local matches lead,
// content-only rows retain Host order, duplicate Sessions acquire one snippet.
func (a *desktop) sidebarSearchResults() ([]sidebarSearchRow, bool) {
	query := strings.TrimSpace(a.workspaceQuery)
	if query == "" {
		return nil, false
	}
	ordered, more := a.sessionSearchRows(&a.nativeWorkspace.sidebar.search, query, false)
	if len(ordered) > sidebarSearchLimit {
		return ordered[:sidebarSearchLimit], true
	}
	return ordered, more
}

func (a *desktop) sessionSearchRows(search *sidebarSearch, query string, bodyOnly bool) ([]sidebarSearchRow, bool) {
	var idx sessionSearchIndex
	matches, more := idx.find(a, search, query, bodyOnly, false)
	rows := make([]sidebarSearchRow, 0, len(matches))
	for _, m := range matches {
		d := &idx.docs[m.index]
		rows = append(rows, sidebarSearchRow{path: d.path, workspace: d.workspace,
			session: a.sidebarProjectSessions(d.path)[d.position], score: m.score, snippet: m.snippet})
	}
	return rows, more
}

func sidebarSearchFold(value string) string {
	return strings.ToLower(norm.NFKC.String(strings.Map(func(r rune) rune {
		if r >= 0x0300 && r <= 0x036f {
			return -1
		}
		return r
	}, norm.NFKD.String(value))))
}

func sidebarSearchScore(query, title, workspace, id string) int {
	return foldedSearchScore(strings.Fields(sidebarSearchFold(query)), sidebarSearchFold(title), sidebarSearchFold(workspace), sidebarSearchFold(id))
}

func foldedSearchScore(terms []string, title, workspace, id string) int {
	total := 0
	for _, term := range terms {
		best := 0
		for _, folded := range []string{title, workspace} {
			score := 0
			if strings.HasPrefix(folded, term) {
				best = 4
				break
			} else if strings.Contains(folded, term) {
				score = 3
			} else if sidebarWordSubsequence(term, folded) {
				score = 2
			}
			if score > best {
				best = score
			}
		}
		if best == 0 && strings.Contains(id, term) {
			best = 1
		}
		if best == 0 {
			return 0
		}
		total += best
	}
	return total
}

func sidebarWordSubsequence(term, text string) bool {
	if term == "" {
		return false
	}
	// Only the first rune needs a word boundary. Starting at the earliest
	// eligible position leaves every possible suffix for the remaining runes.
	for i, r := range term {
		at := strings.IndexRune(text, r)
		if i == 0 && at > 0 && !unicode.Is(unicode.Han, r) {
			for at > 0 {
				prev, _ := utf8.DecodeLastRuneInString(text[:at])
				if !unicode.IsLetter(prev) && !unicode.IsNumber(prev) {
					break
				}
				_, size := utf8.DecodeRuneInString(text[at:])
				next := at + size
				offset := strings.IndexRune(text[next:], r)
				if offset < 0 {
					return false
				}
				at = next + offset
			}
		}
		if at < 0 {
			return false
		}
		_, size := utf8.DecodeRuneInString(text[at:])
		text = text[at+size:]
	}
	return true
}

func (a *desktop) sidebarSearchView(c *ui.Context) {
	rows, hasMore := a.sidebarSearchResults()
	for _, row := range rows {
		ui.Column(c).FillWidth().Gap(0).Children(func() {
			a.workspaceSession(c, row.path, row.session)
			if row.snippet != "" {
				small(c, row.snippet).FontSize(12).Padding(0, 8, 4, 31).FillWidth().SingleLine().Tooltip(row.snippet)
			}
		})
	}
	pending, failed := false, false
	for _, project := range a.projects {
		page := a.nativeWorkspace.sidebar.search.projects[project.Path]
		if page == nil {
			continue
		}
		pending = pending || page.loading
		if page.err != nil {
			failed = true
			small(c, nativeWorkspaceText(c, "会话历史搜索失败：", "Session history search failed: ")+project.Name).FontSize(12).Padding(8).Tooltip(page.err.Error())
		}
	}
	if pending {
		small(c, nativeWorkspaceText(c, "正在搜索会话历史…", "Searching session history…")).FontSize(12).Padding(8)
	}
	if len(rows) == 0 && !pending && !failed {
		small(c, nativeWorkspaceText(c, "无匹配会话", "No matching sessions")).FontSize(12).Padding(8)
	}
	if hasMore {
		small(c, nativeWorkspaceText(c, fmt.Sprintf("仅显示前 %d 条结果，请缩小搜索范围。", sidebarSearchLimit), fmt.Sprintf("Showing the first %d results. Narrow your search.", sidebarSearchLimit))).FontSize(12).Padding(8)
	}
}
