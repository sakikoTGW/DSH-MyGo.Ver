package app

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"dsh-mygo/internal/features/rightbar/dockkit"
	"dsh-mygo/internal/features/sidebar/sidebarfiles"
	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// sidebarFilesPane is one pane's ui-sidebar-files store and controller. File
// tabs in that pane share its query, expanded directories and scroll positions
// (pinned ui-sidebar-files/src/client/store.ts:1-7,145-167).
type sidebarFilesPane struct {
	state      *sidebarfiles.FilesState
	controller *sidebarfiles.Controller
	deps       sidebarfiles.Deps
	// Project, Session and DockKit pane identity scope the shared navigator.
	root      string
	sessionID string
	paneID    string
	// homes records tabs that last drew a navigator in this pane, including a
	// temporarily hidden tree (pinned face.ts:119-126,425-445).
	homes map[string]bool
	// Only previews opened from Files can show a tree automatically. The
	// pane store's explicit Open choice takes precedence over this default.
	autoShowTree bool
	// starting prevents a nested paint from taking the controller lock while
	// its first Windows WatchFiles call pumps messages under that same lock.
	starting bool
	// redraw follows the current window, including asynchronous watch/search
	// completions, without changing the controller's dependencies concurrently.
	redraw atomic.Value // func()
	// currentFile marks the file shown by the current preview.
	currentFile string
	// Rules stay local until close; immediate options still use the workspace book.
	searchSettingsOpen        bool
	searchSettingsInitialized bool
	searchSettingsRules       []sidebarfiles.ExclusionRule
	searchSettingsRulesDirty  bool
	searchRuleFocus           bool
	searchRuleDraft           string
	searchRuleError           sidebarfiles.InvalidReason
	// treeFocus asks the next frame's tree to take the keyboard focus.
	treeFocus   bool
	searchFocus bool
	// query is the search field's text; lastQuery is the value the controller
	// was last told about, so one frame's typing starts one search.
	query      string
	lastQuery  string
	searchOpen bool
	// treeView and searchTreeView keep each list's place and measured rows, so
	// a frame builds only the rows the window shows.
	treeView       *sidebarfiles.TreeView
	searchTreeView *sidebarfiles.TreeView
}

// sidebarFilesPage draws the Files page over its pane's shared navigator.
func (a *desktop) sidebarFilesPage(c *ui.Context) {
	a.sidebarFilesNavigator(c, true)
}

func (a *desktop) sidebarFilesNavigator(c *ui.Context, page bool) {
	root := a.project.Path
	if root == "" {
		a.rightbarNote(c, rightbarCopy(c, "没有可浏览的工作区。", "No workspace to browse."))
		return
	}
	tab := a.rightbarCurrentTab()
	if tab == nil {
		return
	}
	files := a.sidebarFilesPaneForTab(tab)
	if files == nil {
		return
	}
	relative := func(path string) string {
		if path == "" || path == root {
			return "."
		}
		if rel, err := filepath.Rel(root, path); err == nil {
			return rel
		}
		return path
	}
	search := a.indexedWorkspaceFilesSearch(root)
	created := files.controller == nil
	if created {
		files.starting = true
		deps := sidebarfiles.Deps{
			// List answers one directory level from the same filesystem reader the
			// pane's older tree used, so paths and failures stay comparable.
			List: func(dir string) (sidebarfiles.DirLevel, error) {
				contents := readNativeWorkspace(root, relative(dir), "")
				if contents.err != nil {
					return sidebarfiles.DirLevel{}, contents.err
				}
				level := sidebarfiles.DirLevel{Truncated: contents.truncated}
				for _, entry := range contents.entries {
					kind := sidebarfiles.KindFile
					if entry.dir {
						kind = sidebarfiles.KindDirectory
					}
					level.Entries = append(level.Entries, sidebarfiles.WorkspaceDirectoryEntry{Name: entry.name, Type: kind})
				}
				return level, nil
			},
			// Watch drives the automatic reread the official page gets from its
			// directory watch (face.ts:44-80, directory-node.ts:118-132). The
			// watcher reports batches, so a burst of edits rereads once.
			Watch: func(dir string, changed func()) (func(), error) {
				// Views rendered without a running shell (unit tests, previews)
				// carry no desktop context; the watcher still needs a live one.
				parent := a.ctx
				if parent == nil {
					parent = context.Background()
				}
				ctx, cancel := context.WithCancel(parent)
				watcher, err := mygo.WatchFiles(ctx, dir, mygo.FileWatchOptions{
					Debounce:   150 * time.Millisecond,
					MaxEntries: 4096,
				})
				if err != nil {
					cancel()
					return nil, err
				}
				go func() {
					for {
						events, err := watcher.Next(ctx)
						if err != nil {
							return
						}
						if len(events) > 0 {
							changed()
						}
					}
				}()
				return func() {
					cancel()
					watcher.Close()
				}, nil
			},
			Open: func(entry sidebarfiles.TreeEntry) {
				if files.deps.Open != nil {
					files.deps.Open(entry)
				}
			},
			Redraw: func() {
				if redraw, ok := files.redraw.Load().(func()); ok {
					redraw()
				}
			},
		}
		files.controller = sidebarfiles.NewController(deps, files.state, a.sessionID, files.paneID, root)
		// The pane and controller are published before Start: WatchFiles can
		// synchronously repaint another window from that call.
	}
	files.redraw.Store(c.Invalidate)
	if files.starting && !created {
		return
	}
	// Drawing callbacks belong to this frame and host. The controller keeps
	// only stable listing/watch callbacks while its tab moves between windows.
	deps := files.controller.Deps
	deps.Theme, deps.Glyph = c.Theme(), glyph
	deps.FileIcon = func(path string, size float32) ui.Element {
		if path == "folder" {
			return fileTypeImage(c, "folder", size)
		}
		return fileTypeIcon(c, path, size)
	}
	deps.Open = func(entry sidebarfiles.TreeEntry) {
		files.currentFile = entry.Path
		// A new draft has no Session address for the plugin router.
		if files.sessionID == "" && a.sessionID == "" && root == a.project.Path && a.nativeWorkspacePaneAvailable() {
			a.openRightbarRecord("text", a.documentPreviewAbsolute(entry.Path), false)
			c.Invalidate()
			return
		}
		options := map[string]any{}
		state := a.rightbarPanelOwner()
		if page {
			if host, err := dockkit.FindTabPane(state.dock.Layout(), dockkit.TabID(tab.id)); err == nil && host.Host == dockkit.HostDock {
				options["paneId"] = files.paneID
			}
		} else {
			options["replaceTab"] = tab.id
		}
		if err := a.nativeSidebarRightService().openIn(state, sidebarfiles.SessionFileAddress(files.sessionID, entry.Path), options); err != nil {
			a.notice = err.Error()
		} else if selected := state.active(); selected != nil && selected.kind == "text" {
			// Revealing an existing resource may select a different pane. Only
			// update its navigator, and only after the open succeeded.
			if shown := a.sidebarFilesPaneForTab(selected); shown != nil {
				if page {
					shown.autoShowTree = true
				}
				layout := a.filesPreviewLayout(c, shown)
				if !layout.push && shown.treeShown(layout) {
					shown.showPreviewTree(false)
				}
			}
		}
		c.Invalidate()
	}
	deps.FileMenu = func(frame *ui.Context, target ui.Element, entry sidebarfiles.TreeEntry) {
		a.mountShelfTreeEntry(frame, target, files.sessionID, entry.Path, false)
	}
	deps.DirectoryMenu = func(frame *ui.Context, target ui.Element, entry sidebarfiles.TreeEntry) {
		a.mountShelfTreeEntry(frame, target, files.sessionID, entry.Path, true)
	}
	deps.FocusSearch = func() {
		files.searchOpen = true
		files.searchFocus = true
		c.Invalidate()
	}
	deps.SetSearchBarOpen = func(open bool) {
		files.searchOpen = open
		c.Invalidate()
	}
	deps.ClearSearch = func() {
		files.query = ""
		c.Invalidate()
	}
	deps.ToggleHiddenEntries = func() {
		preferences := a.sidebarFilesPrefs(files)
		preferences.ShowHidden = !preferences.ShowHidden
		a.setFilesSearchPrefs(files, preferences)
		c.Invalidate()
	}
	deps.RetrySearch = func() { files.controller.RetrySearch(search, a.sidebarFilesPrefs(files)) }
	deps.Toggle = func(entry sidebarfiles.TreeEntry, expand bool) { files.controller.Toggle(entry, expand) }
	// The search result tree toggles its own expansion; the workspace tree keeps
	// the controller's real directory state (FileNavigator.tsx:265-270).
	deps.SearchToggle = func(entry sidebarfiles.TreeEntry) { files.state.SearchToggled(files.paneID, entry.Path) }
	deps.OpenSearchSettings = func() {
		if files.searchSettingsOpen {
			a.closeFilesSearchSettings(files)
		} else {
			files.searchSettingsOpen = true
		}
		c.Invalidate()
	}
	deps.FocusTree = func() {
		files.treeFocus = true
		c.Invalidate()
	}
	deps.Reload = func() {
		files.controller.Reload()
		if strings.TrimSpace(files.query) != "" {
			files.controller.RetrySearch(search, a.sidebarFilesPrefs(files))
		}
	}
	deps.SetAutoRefresh = func(enabled bool) { files.controller.SetAutoRefresh(enabled) }
	files.deps = deps
	if created {
		files.controller.Start()
		files.starting = false
	}
	autoRefresh := true
	var record *sidebarfiles.FilesPaneState
	if record = files.state.Pane(files.paneID); record != nil && record.Tree != nil {
		autoRefresh = record.Tree.AutoRefresh
	}
	// Typing starts one search per changed query, as the official navigator does
	// when its query moves (FileNavigator.tsx:764-781).
	if trimmed := strings.TrimSpace(files.query); trimmed != files.lastQuery {
		files.lastQuery = trimmed
		files.state.Queried(files.paneID, trimmed)
		if trimmed == "" {
			files.controller.CancelSearch()
		} else {
			files.controller.Search(search, a.sidebarFilesPrefs(files))
		}
	}
	preferences := a.sidebarFilesPrefs(files)
	files.controller.SetShowHidden(preferences.ShowHidden)
	if !page {
		files.currentFile = a.documentPreviewAbsolute(tab.resource)
	}
	treeInput := files.controller.TreeInput(files.currentFile)
	viewHost := "preview"
	if page {
		viewHost = "page"
	}
	navigator := sidebarfiles.NavigatorInput{
		// The surrounding preview helper supplies the card/overlay geometry.
		Page:           true,
		ViewHost:       viewHost,
		Tree:           treeInput,
		TreeView:       files.treeView,
		Query:          &files.query,
		ShowHidden:     preferences.ShowHidden,
		SearchBarOpen:  files.searchOpen,
		FocusSearch:    files.searchFocus,
		SearchTreeView: files.searchTreeView,
	}
	if record != nil {
		navigator.Search = record.Search
	}
	navigator.SearchTree = files.controller.SearchTreeInput(files.currentFile)
	if files.treeFocus {
		visible := navigator.Tree
		if navigator.Search != nil {
			visible = navigator.SearchTree
		}
		if visible != nil {
			visible.FocusList = true
		}
		files.treeFocus = false
	}
	files.searchFocus = false
	if page {
		sidebarfiles.Page(c, files.deps, sidebarfiles.PageInput{
			Workspace:   root,
			AutoRefresh: &autoRefresh,
			Navigator:   navigator,
			Actions: func(frame *ui.Context) {
				a.fileHeaderOpenAction(frame, fileActionSource{Path: root, DirectoryTarget: true, SessionID: files.sessionID, ProjectPath: root})
			},
		})
	} else {
		navigator.SearchBarOpen = true
		sidebarfiles.Navigator(c, files.deps, navigator)
	}
	a.filesSearchSettingsOverlay(c, files)
}

// Closing Files also dismisses the embedded tree in that pane. Retain the
// controller while another tab still needs the query, scroll or directories.
func (a *desktop) closeSidebarFiles(owner *rightbarPanelState, tabID, filesPaneID string) {
	filesByPane := a.rightbarWindowRoot().sidebarFiles
	for key, files := range filesByPane {
		if files.root != owner.project || files.sessionID != owner.session {
			continue
		}
		if filesPaneID != "" && files.paneID == filesPaneID {
			files.showPreviewTree(false)
		}
		delete(files.homes, tabID)
		if len(files.homes) != 0 || sidebarFilesPaneHasTab(owner, files.paneID) {
			continue
		}
		delete(filesByPane, key)
		if files.controller != nil {
			files.controller.Close()
		}
	}
}

// sweepSidebarFiles forgets a pane only after its last attached tab closes or
// draws the navigator elsewhere. Moving an unrendered tab keeps its old home
// until its destination draws (pinned face.ts:119-126,425-445).
func (a *desktop) sweepSidebarFiles(sessionID string) {
	a.sidebarFiles = a.rightbarWindowRoot().sidebarFiles
	owner := a.rightbarPanelOwner()
	for key, files := range a.sidebarFiles {
		if files.sessionID != sessionID || files.root != owner.project {
			continue
		}
		for id := range files.homes {
			if owner.record(id) == nil {
				delete(files.homes, id)
			}
		}
		if len(files.homes) != 0 || sidebarFilesPaneHasTab(owner, files.paneID) {
			continue
		}
		if files.controller != nil {
			files.controller.Close()
		}
		delete(a.sidebarFiles, key)
	}
}

func sidebarFilesPaneHasTab(owner *rightbarPanelState, paneID string) bool {
	if owner.dock == nil {
		return false
	}
	pane, err := dockkit.GetPane(owner.dock.Layout(), dockkit.NodeID(paneID))
	if err != nil {
		return false
	}
	for _, id := range pane.Tabs {
		if tab := owner.record(string(id)); tab != nil && (tab.kind == "files" || tab.kind == "text") {
			return true
		}
	}
	return false
}

// rightbarContentPaneKey names the actual docked or floating pane whose file
// tabs share one navigator (pinned store.ts:1-7).
func (a *desktop) rightbarContentPaneKey() string {
	state := a.rightbarPanel()
	if state.dock == nil {
		return ""
	}
	tab := a.rightbarCurrentTab()
	if tab == nil {
		return ""
	}
	pane, err := dockkit.FindTabPane(state.dock.Layout(), dockkit.TabID(tab.id))
	if err != nil {
		return ""
	}
	return string(pane.ID)
}

// sidebarFilesPrefs reads the shared workspace book without caching it per tab.
func (a *desktop) sidebarFilesPrefs(files *sidebarFilesPane) sidebarfiles.SearchPreferences {
	owner := a.rightbarWindowRoot()
	owner.loadClientPreferences()
	if saved, ok := owner.searchPrefs[sidebarfiles.WorkspaceKey(files.root)]; ok {
		saved.Rules = append([]sidebarfiles.ExclusionRule(nil), saved.Rules...)
		return saved
	}
	return sidebarfiles.DefaultSearchPreferences()
}

// setFilesSearchPrefs publishes the workspace choice and refreshes every retained
// occurrence, including another Session or floating window on the same root.
func (a *desktop) setFilesSearchPrefs(files *sidebarFilesPane, preferences sidebarfiles.SearchPreferences) {
	owner := a.rightbarWindowRoot()
	owner.loadClientPreferences()
	if owner.searchPrefs == nil {
		owner.searchPrefs = map[string]sidebarfiles.SearchPreferences{}
	}
	preferences.Rules = append([]sidebarfiles.ExclusionRule(nil), preferences.Rules...)
	key := sidebarfiles.WorkspaceKey(files.root)
	owner.searchPrefs[key] = preferences
	if sidebarfiles.WorkspaceKey(owner.project.Path) == key {
		owner.fileIndex.close()
	}
	if owner.stateDir != "" {
		owner.saveClientPreferencesWithUpdateChannelAndPruneFilesSearch(owner.settings.updateChannel, true)
	}
	update := func(pane *sidebarFilesPane) {
		if sidebarfiles.WorkspaceKey(pane.root) != key {
			return
		}
		if pane.controller != nil {
			pane.controller.SetShowHidden(preferences.ShowHidden)
			if strings.TrimSpace(pane.query) != "" {
				pane.controller.RetrySearch(a.indexedWorkspaceFilesSearch(pane.root), preferences)
			}
		}
		if redraw, ok := pane.redraw.Load().(func()); ok {
			redraw()
		}
	}
	update(files)
	for _, pane := range owner.sidebarFiles {
		if pane != files {
			update(pane)
		}
	}
}

// workspaceFilesSearch prefers the official Host's workspaceFiles.search. If
// that method is not wired yet or the Host call fails, it explicitly falls back
// to localWorkspaceSearch; the local walk is only a compatibility fallback and
// does not implement all ripgrep ignore sources (details below).
func (a *desktop) workspaceFilesSearch(root string) sidebarfiles.SearchWorkspace {
	var client workspaceFilesSearchClient
	if a.client != nil {
		client = a.client
	}
	return workspaceFilesSearchWithClient(client, a.localWorkspaceSearch(root))
}

type workspaceFilesSearchClient interface {
	SearchWorkspaceFiles(context.Context, string, dsh.WorkspaceFilesSearchRequest) (dsh.WorkspaceFilesSearchResult, error)
}

// workspaceFilesSearchWithClient keeps the Host boundary injectable for tests;
// a nil client represents a runtime that cannot provide workspaceFiles.search.
func workspaceFilesSearchWithClient(client workspaceFilesSearchClient, local sidebarfiles.SearchWorkspace) sidebarfiles.SearchWorkspace {
	return func(sessionID string, request sidebarfiles.WorkspaceSearchRequest, canceled <-chan struct{}) (sidebarfiles.WorkspaceSearchAnswer, *sidebarfiles.RemoteFailure) {
		if searchWasCanceled(canceled) {
			return sidebarfiles.WorkspaceSearchAnswer{}, nil
		}
		if client == nil {
			return local(sessionID, request, canceled)
		}
		ctx, cancel := context.WithCancel(context.Background())
		watchDone := make(chan struct{})
		if canceled != nil {
			go func() {
				select {
				case <-canceled:
					cancel()
				case <-watchDone:
				}
			}()
		}
		defer func() {
			close(watchDone)
			cancel()
		}()
		hostResult, err := client.SearchWorkspaceFiles(ctx, sessionID, dsh.WorkspaceFilesSearchRequest{
			Query:            request.Query,
			ExcludedPaths:    request.ExcludedPaths,
			IncludeHidden:    request.IncludeHidden,
			RespectGitignore: request.RespectGitignore,
		})
		if err != nil {
			if searchWasCanceled(canceled) {
				return sidebarfiles.WorkspaceSearchAnswer{}, nil
			}
			return local(sessionID, request, canceled)
		}
		answer := sidebarfiles.WorkspaceSearchAnswer{
			Truncated:  hostResult.Truncated,
			Incomplete: hostResult.Incomplete,
			Matches:    make([]sidebarfiles.SearchMatch, 0, len(hostResult.Matches)),
		}
		for _, match := range hostResult.Matches {
			// Search keys are workspace-relative. Reject remote and absolute
			// names before BuildSearchTree strips leading slashes and makes
			// them look like local files with the same name.
			path := strings.ReplaceAll(match.Path, `\`, "/")
			if !fs.ValidPath(path) || !filepath.IsLocal(path) || strings.ContainsAny(path, ":\x00\r\n") {
				continue
			}
			kind := sidebarfiles.KindOther
			switch match.Kind {
			case sidebarfiles.KindFile.String():
				kind = sidebarfiles.KindFile
			case sidebarfiles.KindDirectory.String():
				kind = sidebarfiles.KindDirectory
			case sidebarfiles.KindOther.String():
				kind = sidebarfiles.KindOther
			}
			answer.Matches = append(answer.Matches, sidebarfiles.SearchMatch{Path: path, Kind: kind})
		}
		return answer, nil
	}
}

func searchWasCanceled(canceled <-chan struct{}) bool {
	if canceled == nil {
		return false
	}
	select {
	case <-canceled:
		return true
	default:
		return false
	}
}

// localWorkspaceSearch answers a Files search from the local filesystem when
// the Host method is unavailable or its request fails. It remains a partial
// fallback, not a ripgrep-equivalent implementation:
//
// The official Host leaves ignore files to ripgrep's native rules
// (packages/api/workspace-files/src/search.ts:77-88): nested and parent
// `.gitignore` files, `.git/info/exclude`, global Git excludes, and `.ignore`,
// with `--no-ignore` when `respectGitignore` is false, and case-sensitive
// matching because `core.ignorecase` is not read (types.ts:144-150). VCS
// metadata is excluded either way (search.ts:36,82).
//
// When fallback runs, .git files or directories activate Git ignore rules.
// A root or ancestor repository supplies its repository root; a first repository
// below a nonrepository workspace gets its own Git scope. Global Git rules are
// anchored at the search root and use the runtime's home/XDG configuration. The
// complete .ignore ancestor chain crosses repository boundaries and overrides
// Git rules before a directory is pruned. The explicit search root is not pruned.
// Explicit whitelists can admit hidden entries in the API answer; the Files UI
// still applies its own hidden preference to displayed rows.
//
// Linked worktrees use the common directory's info/exclude, anchored to the
// worktree root. A plain gitdir pointer without commondir does not supply a
// private exclude, matching the pinned ripgrep behavior.
func (a *desktop) localWorkspaceSearch(root string) sidebarfiles.SearchWorkspace {
	return func(_ string, request sidebarfiles.WorkspaceSearchRequest, canceled <-chan struct{}) (sidebarfiles.WorkspaceSearchAnswer, *sidebarfiles.RemoteFailure) {
		query := strings.TrimSpace(request.Query)
		if query == "" {
			return sidebarfiles.WorkspaceSearchAnswer{}, nil
		}
		// Root metadata faults reject (workspace-files/src/index.ts:395-400;
		// fs-local/src/fsio.ts:243-254). Preserve the shared filesystem codes
		// for access and I/O failures (fs/src/errno.ts:25-31).
		rootFailure := func(err error) *sidebarfiles.RemoteFailure {
			code, message := "FS_IO_ERROR", err.Error()
			if os.IsNotExist(err) {
				code, message = "workspace-file/not-found", `no entry at "`+root+`"`
			} else if os.IsPermission(err) {
				code = "FS_PERMISSION_DENIED"
			}
			return &sidebarfiles.RemoteFailure{Code: code, Message: message}
		}
		rootInfo, rootErr := os.Stat(root)
		if rootErr != nil {
			return sidebarfiles.WorkspaceSearchAnswer{}, rootFailure(rootErr)
		}
		if !rootInfo.IsDir() {
			return sidebarfiles.WorkspaceSearchAnswer{}, &sidebarfiles.RemoteFailure{
				Code: "workspace-file/not-directory", Message: `"` + root + `" is not a directory`,
			}
		}
		// The Host lists a bounded file set, then matches names or paths and
		// trims the matches; a search past the file cap is incomplete rather
		// than silently shorter (search.ts:44-60,112-120).
		const maxEntries, maxResults = 100000, 512
		type ignoreScope struct {
			root    string
			matcher *sidebarfiles.IgnoreMatcher
		}
		var scopes map[string]*ignoreScope
		var dotMatcher, globalMatcher *sidebarfiles.IgnoreMatcher
		hasGitMarker := func(dir string) bool {
			marker, err := os.Stat(filepath.Join(dir, ".git"))
			return err == nil && (marker.IsDir() || marker.Mode().IsRegular())
		}
		if request.RespectGitignore {
			scopes = make(map[string]*ignoreScope)
			if dir, err := filepath.Abs(root); err == nil {
				for {
					if hasGitMarker(dir) {
						scopes[root] = &ignoreScope{root: dir, matcher: sidebarfiles.NewGitIgnoreMatcher(dir)}
						break
					}
					parent := filepath.Dir(dir)
					if parent == dir {
						break
					}
					dir = parent
				}
			}
			dotMatcher = sidebarfiles.NewDotIgnoreMatcher(root)
			home, _ := os.UserHomeDir()
			configHome := os.Getenv("XDG_CONFIG_HOME")
			if a.stateDir != "" {
				home = a.workspaceHome(root)
				configHome = filepath.Join(home, "config")
			}
			globalMatcher = sidebarfiles.NewGlobalGitIgnoreMatcher(root, home, configHome)
		}
		excluded := func(rel string) bool {
			for _, path := range request.ExcludedPaths {
				path = strings.Trim(path, "/")
				if path == "" {
					continue
				}
				// A rule with a `/` excludes that exact workspace-relative path
				// and what is below it; a rule without one excludes that name
				// at any depth (workspace-files/src/types.ts:136-141).
				if path == rel || strings.HasPrefix(rel, path+"/") {
					return true
				}
				if strings.Contains(path, "/") {
					continue
				}
				if strings.HasSuffix(rel, "/"+path) || strings.Contains(rel, "/"+path+"/") {
					return true
				}
			}
			return false
		}
		answer := sidebarfiles.WorkspaceSearchAnswer{}
		files := make([]string, 0, 256)
		walkErr := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				if path == root {
					return err
				}
				// A directory the walk cannot read leaves part of the workspace
				// unsearched (search.ts:48-53,119).
				answer.Incomplete = true
				if path != "" && path != root {
					if entry != nil && entry.IsDir() {
						return filepath.SkipDir
					}
				}
				return nil
			}
			if path == root {
				return nil
			}
			select {
			case <-canceled:
				return filepath.SkipAll
			default:
			}
			// rg --files omits file and broken symlinks (search-rg.spec.ts:111-117).
			if entry.Type()&fs.ModeSymlink != 0 {
				return nil
			}
			// A version-control directory never contributes entries, hidden
			// entries shown or not (search.ts:36,82).
			if vcsMetadataNames[entry.Name()] {
				if entry.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			relative, relErr := filepath.Rel(root, path)
			if relErr != nil {
				return nil
			}
			slash := filepath.ToSlash(relative)
			if skip := excluded(slash); skip {
				if entry.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			match := sidebarfiles.IgnoreMatchNone
			if request.RespectGitignore {
				scope := scopes[filepath.Dir(path)]
				if entry.IsDir() {
					if scope == nil && hasGitMarker(path) {
						scope = &ignoreScope{root: path, matcher: sidebarfiles.NewGitIgnoreMatcher(path)}
					}
					scopes[path] = scope
				}
				segments := strings.Split(slash, "/")
				for i := 1; i <= len(segments); i++ {
					ancestor := strings.Join(segments[:i], "/")
					isDir := i < len(segments) || entry.IsDir()
					match = sidebarfiles.IgnoreMatchNone
					if scope != nil {
						match = globalMatcher.Match(ancestor, isDir)
						absolute := filepath.Join(root, filepath.FromSlash(ancestor))
						if gitPath, err := filepath.Rel(scope.root, absolute); err == nil && gitPath != ".." && !strings.HasPrefix(gitPath, ".."+string(filepath.Separator)) {
							if gitMatch := scope.matcher.Match(filepath.ToSlash(gitPath), isDir); gitMatch != sidebarfiles.IgnoreMatchNone {
								match = gitMatch
							}
						}
					}
					if dotMatch := dotMatcher.Match(ancestor, isDir); dotMatch != sidebarfiles.IgnoreMatchNone {
						match = dotMatch
					}
					// Whitelists from higher-priority sources apply before pruning.
					// The explicit search root and its ancestors are not walk entries.
					if match == sidebarfiles.IgnoreMatchIgnored {
						break
					}
				}
			}
			if match == sidebarfiles.IgnoreMatchIgnored {
				if entry.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if !request.IncludeHidden && sidebarfiles.IsHiddenEntry(entry.Name()) && match != sidebarfiles.IgnoreMatchWhitelisted {
				if entry.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if entry.IsDir() {
				return nil
			}
			if len(files) >= maxEntries {
				answer.Incomplete = true
				return filepath.SkipAll
			}
			files = append(files, slash)
			return nil
		})
		if walkErr != nil {
			return sidebarfiles.WorkspaceSearchAnswer{}, rootFailure(walkErr)
		}
		if searchWasCanceled(canceled) {
			return sidebarfiles.WorkspaceSearchAnswer{}, nil
		}
		matches := sidebarfiles.SearchMatchList(query, files)
		if len(matches) > maxResults {
			matches = matches[:maxResults]
			answer.Truncated = true
		}
		answer.Matches = matches
		return answer, nil
	}
}

// vcsMetadataNames are the version-control directories a workspace search
// never lists, hidden entries shown or not (search.ts:36).
var vcsMetadataNames = map[string]bool{
	".git": true, ".svn": true, ".hg": true, ".bzr": true, ".jj": true, ".sl": true,
}
