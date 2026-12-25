package app

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"time"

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
	files    *searchFilePage
	recent   map[string][]string
}

type searchFilePage struct {
	root, session, query        string
	client                      *dsh.Client
	cancel                      context.CancelFunc
	paths                       []string
	loading, incomplete, failed bool
}
type searchEntry struct {
	key, title, icon, hint, detail, group string
	run                                   func()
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
		if p.root == root && p.query == query && p.session == id && p.client == a.client {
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
	p := &searchFilePage{root: root, session: id, query: query, client: a.client, cancel: cancel, loading: true}
	s.files = p
	find := a.workspaceFilesSearch(root)
	prefs := a.sidebarFilesPrefs(&sidebarFilesPane{root: root})
	req := sidebarfiles.SearchRequestOf(filepath.ToSlash(query), prefs)
	win := a.window
	work := func() {
		if win != nil {
			select {
			case <-ctx.Done():
				return
			case <-time.After(160 * time.Millisecond):
			}
		}
		res, fail := find(id, req, ctx.Done())
		if ctx.Err() != nil {
			return
		}
		var paths []string
		for _, m := range res.Matches {
			if m.Kind != sidebarfiles.KindFile || !filepath.IsLocal(m.Path) || !prefs.ShowHidden && strings.Contains("/"+m.Path, "/.") {
				continue
			}
			paths = append(paths, m.Path)
		}
		settle := func() {
			if s.files != p || ctx.Err() != nil {
				return
			}
			p.paths, p.loading, p.incomplete, p.failed = paths, false, res.Truncated || res.Incomplete, fail != nil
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

func (a *desktop) searchEntries(c *ui.Context) (items []searchEntry, busy bool, status string) {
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
		for _, cmd := range mygoui.MatchCommands(slots.ShortcutCommands(a), q) {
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
		rows, more := a.sessionSearchRows(&s.history, q, s.tab == searchBody)
		if all && q == "" {
			rows = rows[:min(5, len(rows))]
		}
		for _, r := range rows {
			if a.archivedSessions[r.session.ID] {
				continue
			}
			title := sessionTitle(a.sessionDisplayTitle(r.session.ID, r.session.Title))
			items = append(items, searchEntry{key: "chat/" + r.session.ID, title: title, hint: r.workspace, detail: r.snippet, icon: "clock-outline-regular", group: tr("聊天", "Chats"), run: func() { a.navigateSessionTarget(r.path, r.session.ID, nil) }})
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
		root := a.project.Path
		paths := s.recent[root]
		group := tr("最近的文件", "Recent files")
		if q != "" {
			paths = nil
			group = tr("文件", "Files")
			if p := s.files; p != nil {
				paths = p.paths
				busy = busy || p.loading
				if p.failed {
					status = tr("文件搜索失败", "File search failed")
				} else if p.incomplete {
					status = tr("部分文件未显示，请细化关键词", "Some files omitted, refine the query")
				}
			}
		}
		for _, rel := range paths {
			folder := filepath.ToSlash(filepath.Dir(rel))
			if folder == "." {
				folder = a.project.Name
			}
			items = append(items, searchEntry{key: "file/" + rel, title: filepath.Base(rel), hint: folder, group: group, icon: "file", run: func() { a.revealSearchFile(root, rel) }})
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
	if all && q == "" && len(items) < 5 {
		items = append(items, actions[:min(len(actions), 5-len(items))]...)
	} else if !all || q != "" {
		items = append(items, actions...)
		items = append(items, settings...)
	}
	return
}
