package app

import (
	"context"
	"path/filepath"
	"slices"
	"strings"

	"dsh-mygo/internal/features/sidebar/sidebarfiles"
	"dsh-mygo/internal/host/dsh"
	"dsh-mygo/internal/plugins/shared/slots"
	mygoui "dsh-mygo/packages/mygo-ui"
	"github.com/egoist/mygo/ui"
)

type searchCategory int

const (
	searchAll searchCategory = iota
	searchChats
	searchActions
	searchProjects
	searchFiles
	searchBody
)

type globalSearchState struct {
	open     bool
	query    string
	tab      searchCategory
	index    int
	selected string
	list     ui.ListState
	history  sidebarSearch
	chats    sessionSearchIndex
	files    *searchFilePage
	recent   map[string][]string
}

type searchFilePage struct {
	revision                    uint64
	root, session, query        string
	client                      *dsh.Client
	cancel                      context.CancelFunc
	paths                       []string
	entries                     []searchEntry
	group, workspace            string
	loading, incomplete, failed bool
}
type searchEntry struct {
	key, title, icon, hint, detail, group string
	run                                   func()
}

// Files occupy one contiguous range, including on the All tab. Let the
// virtual list request labels for the visible rows instead of allocating a
// second list and a callback per match. Other groups keep their own actions.
type searchRows struct {
	fixed                  []searchEntry
	paths                  []string
	start                  int
	root, workspace, group string
}

func (r searchRows) len() int            { return len(r.fixed) + len(r.paths) }
func (r searchRows) lazyFile(i int) bool { return i >= r.start && i < r.start+len(r.paths) }

func (r searchRows) at(i int) searchEntry {
	if r.lazyFile(i) {
		return fileSearchLabel(r.workspace, r.group, r.paths[i-r.start])
	}
	if i >= r.start {
		i -= len(r.paths)
	}
	return r.fixed[i]
}

func (r searchRows) action(a *desktop, i int) func() {
	if r.lazyFile(i) {
		root, rel := r.root, r.paths[i-r.start]
		return func() { a.revealSearchFile(root, rel) }
	}
	return r.at(i).run
}

func (r searchRows) startsGroup(i int, group string) bool {
	if r.lazyFile(i - 1) {
		return group != r.group
	}
	return i == 0 || r.at(i-1).group != group
}

// Preserve selection across an asynchronous change in another group without
// building all file labels just to compare their keys.
func (r searchRows) matches(i int, key string) bool {
	if r.lazyFile(i) {
		rel, ok := strings.CutPrefix(key, "file/")
		return ok && rel == r.paths[i-r.start]
	}
	return r.at(i).key == key
}

func (a *desktop) openGlobalSearch() {
	s := &a.globalSearch
	s.close()
	*s = globalSearchState{open: true, recent: s.recent}
}
func (s *globalSearchState) close() {
	s.open = false
	if s.history.cancel != nil {
		s.history.cancel()
	}
	s.history = sidebarSearch{}
	s.chats = sessionSearchIndex{}
	if s.files != nil {
		s.files.cancel()
		s.files = nil
	}
	s.query, s.selected = "", ""
}
func (s *globalSearchState) resetSelection() {
	s.index, s.selected = 0, ""
	s.list = ui.ListState{}
}
func (a *desktop) rememberSearchFile(path string) {
	root := a.project.Path
	if root == "" || path == "" {
		return
	}
	rel, err := filepath.Rel(root, path)
	if err != nil || !filepath.IsLocal(rel) || rel == "." {
		return
	}
	rel = filepath.ToSlash(rel)
	s := &a.globalSearch
	if s.recent == nil {
		s.recent = make(map[string][]string)
	}
	files := s.recent[root]
	if i := slices.Index(files, rel); i >= 0 {
		files = slices.Delete(files, i, i+1)
	}
	s.recent[root] = slices.Insert(files, 0, rel)
}

// A result belongs to one workspace and one session. Switching, clearing or
// closing cancels the Host query and also invalidates any queued completion.
func (a *desktop) syncSearchFiles(query string) {
	s := &a.globalSearch
	root, id := a.project.Path, a.sessionID
	if p := s.files; p != nil {
		if p.root == root && p.query == query && p.session == id && p.client == a.client && (p.loading || p.revision == a.fileIndex.revision()) {
			return
		}
		p.cancel()
		s.files = nil
	}
	if root == "" || query == "" {
		return
	}
	parent := a.ctx
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancel(parent)
	p := &searchFilePage{root: root, session: id, query: query, client: a.client, cancel: cancel, loading: true, revision: a.fileIndex.revision()}
	s.files = p
	prefs := a.sidebarFilesPrefs(&sidebarFilesPane{root: root})
	req := sidebarfiles.SearchRequestOf(filepath.ToSlash(query), prefs)
	win := a.window
	filter := func(res sidebarfiles.WorkspaceSearchAnswer) []string {
		paths := make([]string, 0, len(res.Matches))
		for _, m := range res.Matches {
			if m.Kind != sidebarfiles.KindFile || !filepath.IsLocal(m.Path) || !prefs.ShowHidden && strings.Contains("/"+m.Path, "/.") {
				continue
			}
			paths = append(paths, filepath.ToSlash(m.Path))
		}
		return paths
	}
	// In the common case the results are already available in this frame.
	// Never wait on a directory scan or a watch refresh on the UI thread.
	var redraw func()
	if win != nil {
		redraw = win.Invalidate
	}
	opts := a.workspaceFileOptions(root)
	if res, ok := a.fileIndex.trySearch(opts, req, ctx.Done(), redraw); ok {
		p.paths, p.loading, p.incomplete = filter(res), false, res.Truncated || res.Incomplete
		return
	}
	find := a.indexedWorkspaceFilesSearch(root)
	work := func() {
		res, fail := find(id, req, ctx.Done())
		if ctx.Err() != nil {
			return
		}
		paths := filter(res)
		settle := func() {
			if s.files != p || ctx.Err() != nil {
				return
			}
			p.paths, p.loading, p.incomplete, p.failed = paths, false, res.Truncated || res.Incomplete, fail != nil
			p.entries = nil
		}
		if win != nil {
			win.Update(settle)
		} else {
			settle()
		}
	}
	if win != nil {
		go work()
	} else {
		work()
	}
}

func fileSearchLabel(workspace, group, rel string) searchEntry {
	folder, name := workspace, rel
	if i := strings.LastIndexByte(rel, '/'); i >= 0 {
		folder, name = rel[:i], rel[i+1:]
	}
	return searchEntry{key: "file/" + rel, title: name, hint: folder, group: group, icon: "file"}
}

// Without the memory plugin, keep the original per-page cache.
func (a *desktop) searchFileEntries(root, group string, paths []string) []searchEntry {
	items := make([]searchEntry, 0, len(paths))
	for _, rel := range paths {
		entry := fileSearchLabel(a.project.Name, group, rel)
		entry.run = func() { a.revealSearchFile(root, rel) }
		items = append(items, entry)
	}
	return items
}

func (a *desktop) revealSearchFile(root, rel string) {
	if root != a.project.Path || !filepath.IsLocal(rel) {
		return
	}
	a.showConversationPage()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if a.openRightbarFileNoContext(path) {
		return
	}
	if a.nativeWorkspacePaneAvailable() {
		if a.openRightbarRecord("text", path, false) != nil {
			a.rightbarDockSurface(a.rightbarPanelOwner()).SetExpanded(true)
		}
		return
	}
	a.openFilePreview(path)
}

func (a *desktop) searchEntries(c *ui.Context) (rows searchRows, busy bool, status string) {
	var items []searchEntry
	s := &a.globalSearch
	q := strings.TrimSpace(s.query)
	all := s.tab == searchAll
	chats := all || s.tab == searchChats || s.tab == searchBody
	files := all || s.tab == searchFiles
	tr := func(zh, en string) string { return localizedText(c, zh, en) }
	if chats {
		a.syncSessionSearch(&s.history, q)
	} else {
		a.syncSessionSearch(&s.history, "")
	}
	if files {
		a.syncSearchFiles(q)
	} else {
		a.syncSearchFiles("")
	}
	var actions, settings []searchEntry
	if all || s.tab == searchActions {
		// Use the same live contributions as the plugin command palette.
		for _, cmd := range mygoui.MatchCommands(slots.ShortcutActions(a), q) {
			if strings.HasPrefix(cmd.ID, mygoui.CommandSelectWorkspace+":") || strings.HasPrefix(cmd.ID, mygoui.CommandSelectSession+":") || cmd.Run == nil {
				continue
			}
			icon := "terminal"
			quick := true
			switch cmd.ID {
			case mygoui.CommandNewSession:
				icon = "new-chat-outline-medium"
			case mygoui.CommandOpenWorkspace:
				icon = "folder-close-regular"
			case mygoui.CommandConnect:
				icon = "refresh-outline-regular"
			default:
				quick = false
			}
			entry := searchEntry{key: "action/" + cmd.ID, title: officialText(c, cmd.Label), icon: icon, hint: cmd.Shortcut, run: cmd.Run, group: tr("操作", "Actions")}
			if quick {
				entry.group = tr("快捷操作", "Quick actions")
				items = append(items, entry)
			} else {
				actions = append(actions, entry)
			}
		}
		if !all || q != "" {
			for _, section := range slots.SettingsSections() {
				if !a.settingsSectionVisible(section) {
					continue
				}
				label := settingsSectionName(c, section.ID)
				if label == section.ID && section.Title != "" {
					label = section.Title
				}
				if q != "" && sidebarSearchScore(q, label, tr("设置", "Settings"), section.ID) == 0 {
					continue
				}
				settings = append(settings, searchEntry{key: "settings/" + section.ID, title: label, icon: firstNonempty(section.Icon, "settings-outline-regular"), group: tr("设置", "Settings"), run: func() {
					switch section.OpensPanel {
					case "":
						a.openSettings(section.ID)
					case "plugins":
						a.openPluginsList()
					default:
						a.panel = section.OpensPanel
					}
				}})
			}
		}
	}
	if chats {
		matches, more := s.chats.find(a, &s.history, q, s.tab == searchBody, all && q == "")
		items = slices.Grow(items, len(matches))
		group := tr("聊天", "Chats")
		for _, m := range matches {
			r := &s.chats.docs[m.index]
			if a.archivedSessions[r.id] {
				continue
			}
			path, id := r.path, r.id
			items = append(items, searchEntry{key: "chat/" + id, title: r.title, hint: r.workspace, detail: m.snippet, icon: "clock-outline-regular", group: group, run: func() { a.navigateSessionTarget(path, id, nil) }})
		}
		for _, page := range s.history.projects {
			busy = busy || page.loading
			if page.err != nil {
				status = tr("部分工作区的聊天正文不可用", "Some chat history is unavailable")
			}
		}
		if more {
			status = tr("还有匹配内容，请细化关键词", "More matches, refine the query")
		}
	}
	if files {
		root, p := a.project.Path, s.files
		paths, group := s.recent[root], tr("最近的文件", "Recent files")
		if q != "" {
			paths, group = nil, tr("文件", "Files")
		}
		if p != nil {
			paths = p.paths
			busy = busy || p.loading
			if p.failed {
				status = tr("文件搜索失败", "File search failed")
			} else if p.incomplete {
				status = tr("部分文件未显示，请细化关键词", "Some files omitted, refine the query")
			}
		}
		if a.searchMemoryEnabled() {
			rows.start, rows.paths = len(items), paths
			rows.root, rows.workspace, rows.group = root, a.project.Name, group
			if p != nil {
				p.entries = nil
			}
		} else {
			var entries []searchEntry
			if p == nil {
				entries = a.searchFileEntries(root, group, paths)
			} else {
				if p.entries == nil || p.group != group || p.workspace != a.project.Name {
					p.entries = a.searchFileEntries(root, group, paths)
					p.group, p.workspace = group, a.project.Name
				}
				entries = p.entries
			}
			if !all {
				return searchRows{fixed: entries}, busy, status
			}
			items = append(items, entries...)
		}
	}
	if all && q != "" || s.tab == searchProjects {
		for _, project := range a.projects {
			if q != "" && sidebarSearchScore(q, project.Name, project.Path, "") == 0 {
				continue
			}
			items = append(items, searchEntry{key: "project/" + project.Path, group: tr("工作区", "Workspaces"), title: project.Name, hint: project.Path, icon: "folder-close-regular", run: func() {
				a.showConversationPage()
				if project.Path != a.project.Path {
					a.selectProject(project.Path)
				}
			}})
		}
	}
	if n := len(items) + len(rows.paths); all && q == "" && n < 5 {
		items = append(items, actions[:min(len(actions), 5-n)]...)
	} else if !all || q != "" {
		items = append(items, actions...)
		items = append(items, settings...)
	}
	rows.fixed = items
	return
}
