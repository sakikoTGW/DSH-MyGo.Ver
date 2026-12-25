package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"

	"dsh-mygo/internal/host/dsh"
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
	projects map[string]*sidebarSearchPage
}

type sidebarSearchPage struct {
	client           *dsh.Client
	items            []sidebarSearchHit
	hasMore, loading bool
	err              error
}

type sidebarSearchHit struct {
	SessionID string `json:"sessionId"`
	Snippet   string `json:"snippet"`
}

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
	if !a.opening && a.panel == "" && a.nativeMainPanelKey == "" && a.activeTab == "" && c.WindowActive() && !a.rightbarIsFullscreen(c) {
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
	if query != search.query {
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
	for _, project := range a.projects {
		path, client := project.Path, a.sidebarClient(project.Path)
		page := search.projects[path]
		if page != nil && page.client == client {
			continue
		}
		page = &sidebarSearchPage{client: client, loading: client != nil}
		search.projects[path] = page
		if client == nil {
			page.err = errors.New("工作区尚未连接，无法搜索会话历史")
			continue
		}
		parent := a.ctx
		if parent == nil {
			parent = context.Background()
		}
		// Each query owns one cancellation tree across its project reads.
		if search.cancel == nil {
			var cancel context.CancelFunc
			parent, cancel = context.WithCancel(parent)
			search.cancel = cancel
			search.ctx = parent
		} else {
			parent = search.ctx
		}
		a.sidebarRequest(parent, func(ctx context.Context) (json.RawMessage, error) {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(180 * time.Millisecond):
			}
			return client.Call(ctx, "session", "search", map[string]string{"query": query})
		}, func(raw json.RawMessage, err error) {
			if search.query != query || search.projects[path] != page || a.sidebarClient(path) != client {
				return
			}
			page.loading = false
			var value struct {
				Items   *[]sidebarSearchHit `json:"items"`
				HasMore bool                `json:"hasMore"`
			}
			if err == nil {
				err = json.Unmarshal(raw, &value)
			}
			if err == nil && value.Items == nil {
				err = errors.New("session search response has no items")
			}
			page.err = err
			if err == nil {
				page.items, page.hasMore = *value.Items, value.HasMore
			}
		})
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
	known := map[string]sidebarSearchRow{}
	var local []sidebarSearchRow
	for _, project := range a.projects {
		for _, session := range a.sidebarProjectSessions(project.Path) {
			if session.ID == "" || session.Origin == subagentOrigin || a.archivedSessions[session.ID] && !a.showArchived ||
				a.archiveOnly && !a.archivedSessions[session.ID] {
				continue
			}
			if _, exists := known[session.ID]; exists {
				continue
			}
			title := a.sessionDisplayTitle(session.ID, session.Title)
			row := sidebarSearchRow{path: project.Path, workspace: project.Name, session: session, score: sidebarSearchScore(query, title, project.Name, session.ID)}
			known[session.ID] = row
			if !bodyOnly && (query == "" || row.score > 0) {
				local = append(local, row)
			}
		}
	}
	sort.SliceStable(local, func(i, j int) bool {
		if local[i].score != local[j].score {
			return local[i].score > local[j].score
		}
		return local[i].session.UpdatedAt > local[j].session.UpdatedAt
	})
	ordered := append([]sidebarSearchRow(nil), local...)
	included, snippets := map[string]bool{}, map[string]string{}
	for _, row := range ordered {
		included[row.session.ID] = true
	}
	hasMore := false
	if query != "" && search.query == query {
		for _, project := range a.projects {
			page := search.projects[project.Path]
			if page == nil {
				continue
			}
			hasMore = hasMore || page.hasMore
			for _, hit := range page.items {
				row, exists := known[hit.SessionID]
				if !exists || row.path != project.Path {
					continue
				}
				if _, exists := snippets[hit.SessionID]; !exists {
					snippets[hit.SessionID] = hit.Snippet
				}
				if !included[hit.SessionID] {
					ordered = append(ordered, row)
					included[hit.SessionID] = true
				}
			}
		}
	}
	for i := range ordered {
		ordered[i].snippet = snippets[ordered[i].session.ID]
	}
	return ordered, hasMore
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
	total := 0
	for _, term := range strings.Fields(sidebarSearchFold(query)) {
		best := 0
		for _, text := range []string{title, workspace} {
			folded := sidebarSearchFold(text)
			score := 0
			if strings.HasPrefix(folded, term) {
				score = 4
			} else if strings.Contains(folded, term) {
				score = 3
			} else if sidebarWordSubsequence(term, folded) {
				score = 2
			}
			if score > best {
				best = score
			}
		}
		if best == 0 && strings.Contains(sidebarSearchFold(id), term) {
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
	want, chars := []rune(term), []rune(text)
	if len(want) == 0 {
		return false
	}
	for start, char := range chars {
		if char != want[0] || start > 0 && (unicode.IsLetter(chars[start-1]) || unicode.IsNumber(chars[start-1])) && !unicode.Is(unicode.Han, char) {
			continue
		}
		at := 0
		for _, char := range chars[start:] {
			if char == want[at] {
				at++
				if at == len(want) {
					return true
				}
			}
		}
	}
	return false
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
