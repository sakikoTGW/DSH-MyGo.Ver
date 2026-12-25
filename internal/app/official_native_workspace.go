package app

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const (
	nativeWorkspacePreviewLimit   = 256 * 1024
	nativeWorkspaceDirectoryLimit = 5000
)

var (
	errNativeWorkspacePreviewTooLarge = errors.New("file is too large to preview")
	errNativeWorkspacePreviewNotText  = errors.New("file is not UTF-8 text")
)

type nativeWorkspaceState struct {
	sidebar  sidebarState
	project  string
	sessions map[string]*nativeWorkspaceSession
}

// nativeWorkspaceSession is one Session's right-sidebar files pane. Directories
// load lazily as the tree expands; the selected file replaces the tree with its
// preview, as the official narrow pane shows the preview over its navigator.
type nativeWorkspaceSession struct {
	filesTab *rightbarTabRecord // nil for the Session's legacy workspace pane
	id       string
	open     bool
	dirs     map[string]*nativeWorkspaceDir
	expanded map[string]bool
	file     string
	text     string
	fileErr  error
	loading  bool
	revision uint64 // selected-file reads; invalidated on close or refresh
	list     ui.ListState
}

type nativeWorkspaceDir struct {
	loading, loaded bool
	entries         []nativeWorkspaceEntry
	err             error
}

type nativeWorkspaceContents struct {
	entries   []nativeWorkspaceEntry
	truncated bool
	text      string
	err       error
}

type nativeWorkspaceEntry struct {
	name string
	dir  bool
}

func nativeWorkspaceText(c *ui.Context, zh, en string) string {
	if officialLanguageID(c.Locale()) == "en" {
		return en
	}
	return zh
}

func (a *desktop) nativeWorkspaceAvailable() bool {
	return a.project.Path != "" && a.sessionID != "" && a.panel == ""
}

// A connected workspace has a draft before DSH gives it a Session. Only the
// local pane can use that scope. Session commands still need a real ID.
func (a *desktop) nativeWorkspacePaneAvailable() bool {
	return a.project.Path != "" && a.panel == "" && (a.sessionID != "" || a.client != nil && !a.connecting && !a.opening)
}

func (a *desktop) syncNativeWorkspace() {
	state := &a.nativeWorkspace
	if state.project != a.project.Path {
		*state = nativeWorkspaceState{project: a.project.Path, sidebar: state.sidebar}
	}
}

func (a *desktop) toggleNativeWorkspacePane(c *ui.Context) {
	if !a.nativeWorkspacePaneAvailable() {
		return
	}
	a.syncNativeWorkspace()
	// Hydrate first, then toggle the presentation the user can actually see.
	// Committing the gesture also retires any older occupant report.
	panel := a.rightbarPanelOwner()
	a.rightbarDockSurface(panel)
	open := !a.rightbarPaneOpen()
	a.nativeSidebarRightSetExpandedIn(panel, open)
	if open {
		// Opening the right panel dismisses the temporary narrow left sidebar
		// (ui-layout/stores.ts openRightbar). Its wide preference stays intact.
		if width, _ := c.Size(); width > 0 && width < 1024 {
			a.narrowExpanded = false
		}
		a.showNativeWorkspaceRoot(a.nativeWorkspace.sessions[panel.session])
	}
	c.Invalidate()
}

// showNativeWorkspaceRoot loads the workspace root on first open. A failed read
// stays reported until the reload control retries it, so rendering a broken
// directory does not start a request every frame.
func (a *desktop) showNativeWorkspaceRoot(pane *nativeWorkspaceSession) {
	if pane.dirs == nil {
		pane.dirs = make(map[string]*nativeWorkspaceDir)
	}
	if pane.expanded == nil {
		pane.expanded = make(map[string]bool)
	}
	if _, loaded := pane.dirs["."]; loaded {
		return
	}
	pane.expanded["."] = true
	a.loadNativeWorkspaceDir(pane, ".", false)
}

func (a *desktop) nativeWorkspaceShortcuts(c *ui.Context) {
	a.syncNativeWorkspace()
}

// loadNativeWorkspaceDir reads one directory level into the tree. A late answer
// is dropped once the Session's pane or the project changed.
func (a *desktop) loadNativeWorkspaceDir(pane *nativeWorkspaceSession, dir string, force bool) {
	if pane.dirs == nil {
		pane.dirs = make(map[string]*nativeWorkspaceDir)
	}
	target := pane.dirs[dir]
	if target == nil {
		target = &nativeWorkspaceDir{}
		pane.dirs[dir] = target
	}
	if target.loading || target.loaded && !force {
		return
	}
	target.loading, target.loaded, target.err = true, false, nil
	project := a.project.Path
	apply := func(contents nativeWorkspaceContents) {
		if project != a.project.Path || a.nativeWorkspace.sessions[pane.id] != pane {
			return
		}
		target.entries, target.err = contents.entries, contents.err
		target.loading, target.loaded = false, true
	}
	win := a.window
	if win == nil {
		apply(readNativeWorkspace(project, dir, ""))
		return
	}
	go func() {
		contents := readNativeWorkspace(project, dir, "")
		a.updateRightbarUI(func() { apply(contents) })
	}()
}

// refreshNativeWorkspace reloads the tree from its root, dropping the expanded
// children and the preview, as the files page's reload control does.
func (a *desktop) refreshNativeWorkspace(pane *nativeWorkspaceSession) {
	pane.revision++
	pane.dirs = make(map[string]*nativeWorkspaceDir)
	pane.expanded = map[string]bool{".": true}
	pane.file, pane.text, pane.fileErr = "", "", nil
	a.loadNativeWorkspaceDir(pane, ".", false)
}

// toggleNativeWorkspaceDir expands or collapses one tree folder, loading its
// children the first time it opens.
func (a *desktop) toggleNativeWorkspaceDir(c *ui.Context, pane *nativeWorkspaceSession, path string) {
	if pane.expanded[path] {
		pane.expanded[path] = false
	} else {
		pane.expanded[path] = true
		a.loadNativeWorkspaceDir(pane, path, false)
	}
	c.Invalidate()
}

// openNativeWorkspaceFile shows one file's text in place of the tree.
func (a *desktop) openNativeWorkspaceFile(pane *nativeWorkspaceSession, path string) {
	pane.revision++
	revision := pane.revision
	pane.file, pane.text, pane.fileErr, pane.loading = path, "", nil, true
	project := a.project.Path
	current := func() bool { return project == a.project.Path && a.nativeWorkspace.sessions[pane.id] == pane }
	if tab := pane.filesTab; tab != nil {
		owner := a.rightbarPanelOwner()
		// A read follows its retained tab across hosts; it must not settle into
		// another Files tab or depend on the main window's later selection.
		current = func() bool { return owner.record(tab.id) == tab && tab.filesPane == pane }
	}
	dir, name := filepath.Dir(path), filepath.Base(path)
	apply := func(contents nativeWorkspaceContents) {
		if pane.revision != revision || !current() || pane.file != path {
			return
		}
		pane.text, pane.fileErr, pane.loading = contents.text, contents.err, false
	}
	win := a.window
	if win == nil {
		apply(readNativeWorkspace(project, dir, name))
		return
	}
	go func() {
		contents := readNativeWorkspace(project, dir, name)
		a.updateRightbarUI(func() { apply(contents) })
	}()
}

// closeNativeWorkspaceFile returns the pane to the tree, as closing the
// preview tab does in the official sidebar.
func (a *desktop) closeNativeWorkspaceFile(c *ui.Context, pane *nativeWorkspaceSession) {
	pane.revision++
	pane.file, pane.text, pane.fileErr, pane.loading = "", "", nil, false
	c.Invalidate()
}

func readNativeWorkspace(project, dir, file string) nativeWorkspaceContents {
	return readNativeWorkspaceWithLimit(project, dir, file, nativeWorkspaceDirectoryLimit)
}

// readNativeWorkspaceWithLimit bounds work by raw directory entries, including
// entries the explorer omits. One lookahead entry distinguishes a full listing
// from a truncated one without scanning the rest of a large directory.
func readNativeWorkspaceWithLimit(project, dir, file string, limit int) nativeWorkspaceContents {
	root, err := os.OpenRoot(project)
	if err != nil {
		return nativeWorkspaceContents{err: err}
	}
	defer root.Close()
	if file != "" {
		text, err := readNativeWorkspaceFile(root, filepath.Join(dir, file))
		return nativeWorkspaceContents{text: text, err: err}
	}
	folder, err := root.Open(dir)
	if err != nil {
		return nativeWorkspaceContents{err: err}
	}
	defer folder.Close()
	limit = max(1, min(limit, nativeWorkspaceDirectoryLimit))
	entries, err := folder.ReadDir(limit + 1)
	if err != nil && !errors.Is(err, io.EOF) {
		return nativeWorkspaceContents{err: err}
	}
	truncated := len(entries) > limit
	if truncated {
		entries = entries[:limit]
	}
	out := make([]nativeWorkspaceEntry, 0, len(entries))
	for _, entry := range entries {
		// Do not follow links or open special files from the explorer.
		if entry.IsDir() || entry.Type().IsRegular() {
			out = append(out, nativeWorkspaceEntry{name: entry.Name(), dir: entry.IsDir()})
		}
	}
	slices.SortFunc(out, func(a, b nativeWorkspaceEntry) int {
		if a.dir != b.dir {
			if a.dir {
				return -1
			}
			return 1
		}
		return strings.Compare(a.name, b.name)
	})
	return nativeWorkspaceContents{entries: out, truncated: truncated}
}

func readNativeWorkspaceFile(root *os.Root, path string) (string, error) {
	info, err := root.Stat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", errNativeWorkspacePreviewNotText
	}
	if info.Size() > nativeWorkspacePreviewLimit {
		return "", errNativeWorkspacePreviewTooLarge
	}
	file, err := root.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	return readNativeWorkspacePreviewText(file)
}

// readNativeWorkspaceExternalFile applies the same regular-file and 256 KiB
// boundary to a message-linked file outside the workspace root. The workspace
// path already gets an os.Root containment check; this path is opened only when
// a user explicitly selects a linked local file for preview.
func readNativeWorkspaceExternalFile(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", errNativeWorkspacePreviewNotText
	}
	if info.Size() > nativeWorkspacePreviewLimit {
		return "", errNativeWorkspacePreviewTooLarge
	}
	return readNativeWorkspacePreviewText(file)
}

// readNativeWorkspacePreviewText reads at most one byte beyond the preview cap,
// even if the source grows after a metadata size check.
func readNativeWorkspacePreviewText(source io.Reader) (string, error) {
	data, err := io.ReadAll(io.LimitReader(source, nativeWorkspacePreviewLimit+1))
	if err != nil {
		return "", err
	}
	if len(data) > nativeWorkspacePreviewLimit {
		return "", errNativeWorkspacePreviewTooLarge
	}
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) != -1 {
		return "", errNativeWorkspacePreviewNotText
	}
	return string(data), nil
}

// nativeWorkspaceWidth follows ui-layout columns.ts: the requested right panel
// is 45% of the frame, clamped to at least 300px and at most 70% of the frame,
// and it keeps a 400px centre column. Without that room the right track closes
// instead of squeezing the conversation.
func (a *desktop) nativeWorkspaceWidth(c *ui.Context) float32 {
	frame := c.Root().Bounds().W
	if frame <= 0 {
		frame = 1448
	}
	available := frame - a.sidebarWidth(c) - 400
	if available < 300 {
		return 0
	}
	return max(300, min(frame*.45, frame*.7, available))
}

// The pane box and its tab strip live in official_rightbar.go (rightbarPane and
// rightbarTabStrip): ui-sidebar-right owns the strip and the tab-type registry,
// and this file keeps the files tab's body — the path row, the tree and the
// preview below (rightbarFilesBody).

// nativeWorkspacePathRow is FilesBody's header: the workspace's absolute path,
// then the reload and search controls (FilesBody.module.css .header/.path/.tool).
func (a *desktop) nativeWorkspacePathRow(c *ui.Context, pane *nativeWorkspaceSession) {
	ui.Row(c).Height(38).FillWidth().Shrink(0).Padding(0, 6, 0, 16).Gap(4).AlignItems(ui.Center).
		BorderWidth(0, 0, .5, 0).BorderColor(c.Theme().Border).Children(func() {
		path := appText(c, a.project.Path).FontSize(13).FixedLineHeight(20).SingleLine().Grow(1).MinWidth(0).
			Margin(0, 12, 0, 0).TextColor(c.Theme().TextMuted).Tooltip(a.project.Path)
		a.mountShelfTreeEntry(c, path, pane.id, a.project.Path, true)
		reload := ui.ButtonBase(c).Size(28, 28).Center().Radius(8).Label(officialText(c, "重新读取")).
			Tooltip(officialText(c, "重新读取")).Cursor(ui.CursorPointer).TextColor(c.Theme().TextMuted)
		if reload.Hovered() {
			reload.Background(c.Theme().SurfaceHover).TextColor(c.Theme().Text)
		}
		reload.Children(func() { glyph(c, "refresh-outline-regular", 15) })
		if reload.Clicked() {
			a.refreshNativeWorkspace(pane)
			c.Invalidate()
		}
		// File search is a separate surface this pane does not ship yet; the
		// control keeps the official header's order without promising a result.
		search := ui.ButtonBase(c).Size(28, 28).Center().Radius(8).Label(officialText(c, "搜索文件")).
			Tooltip(officialText(c, "搜索文件")).Disabled(true).TextColor(c.Theme().TextMuted)
		search.Children(func() { glyph(c, "search-outline-regular", 15) })
		// FilesBody's directory-actions seat: open the workspace folder in the
		// system file manager.
		open := ui.ButtonBase(c).Size(28, 28).Center().Radius(8).Label(officialText(c, "在文件管理器中显示")).
			Tooltip("在文件管理器中显示").Cursor(ui.CursorPointer).TextColor(c.Theme().TextMuted)
		if open.Hovered() {
			open.Background(c.Theme().SurfaceHover).TextColor(c.Theme().Text)
		}
		open.Children(func() { glyph(c, "folder-close-regular", 16) })
		if open.Clicked() {
			if err := mygo.Shell.OpenPath(a.project.Path); err != nil {
				a.notice = err.Error()
			}
		}
	})
}

// nativeWorkspaceTree draws the workspace root as a lazily expanded tree
// (ui-sidebar-files FileTree: 6px glyph gap, 22px level indent, 5px 10px rows).
func (a *desktop) nativeWorkspaceTree(c *ui.Context, pane *nativeWorkspaceSession) {
	a.showNativeWorkspaceRoot(pane)
	root := pane.dirs["."]
	switch {
	case root == nil || root.loading && len(root.entries) == 0:
		a.nativeWorkspaceMessage(c, nativeWorkspaceText(c, "读取中…", "Reading…"))
	case root.err != nil:
		a.nativeWorkspaceMessage(c, root.err.Error())
	case len(root.entries) == 0:
		a.nativeWorkspaceMessage(c, nativeWorkspaceText(c, "空目录", "Empty directory"))
	default:
		ui.Scroll(c).Grow(1).MinHeight(0).FillWidth().Children(func() {
			ui.Column(c).FillWidth().Padding(8, 0, 8, 8).Children(func() {
				a.nativeWorkspaceRows(c, pane, ".", 0)
			})
		})
	}
}

// nativeWorkspaceRows draws one directory level, recursing under expanded
// folders. Entries arrive sorted (folders first) from readNativeWorkspace.
func (a *desktop) nativeWorkspaceRows(c *ui.Context, pane *nativeWorkspaceSession, dir string, depth int) {
	level := pane.dirs[dir]
	if level == nil {
		return
	}
	for i := range level.entries {
		entry := level.entries[i]
		path := entry.name
		if dir != "." {
			path = filepath.Join(dir, entry.name)
		}
		path = filepath.ToSlash(path)
		row := ui.ButtonBase(c).Key("native-workspace-"+path).Row().FillWidth().Height(30).
			Padding(0, 10, 0, float32(10+depth*22)).Gap(6).Radius(12).AlignItems(ui.Center).
			Label(entry.name).Cursor(ui.CursorPointer)
		a.mountShelfTreeEntry(c, row, pane.id, path, entry.dir)
		if row.Hovered() {
			row.Background(c.Theme().SurfaceHover)
		}
		row.Children(func() {
			icon := "file"
			if entry.dir {
				icon = "folder"
			}
			glyph(c, icon, 16).TextColor(c.Theme().TextMuted)
			appText(c, entry.name).FontSize(13).FixedLineHeight(19).SingleLine().Grow(1).MinWidth(0)
		})
		if row.Clicked() {
			if entry.dir {
				a.toggleNativeWorkspaceDir(c, pane, path)
			} else {
				a.openNativeWorkspaceFile(pane, path)
				c.Invalidate()
			}
		}
		if !entry.dir || !pane.expanded[path] {
			continue
		}
		children := pane.dirs[path]
		switch {
		case children == nil || children.loading && len(children.entries) == 0:
			a.nativeWorkspaceRowNote(c, nativeWorkspaceText(c, "读取中…", "Reading…"), depth+1)
		case children.err != nil:
			a.nativeWorkspaceRowNote(c, children.err.Error(), depth+1)
		case len(children.entries) == 0:
			a.nativeWorkspaceRowNote(c, nativeWorkspaceText(c, "空目录", "Empty directory"), depth+1)
		default:
			a.nativeWorkspaceRows(c, pane, path, depth+1)
		}
	}
}

func (a *desktop) nativeWorkspaceRowNote(c *ui.Context, text string, depth int) {
	appText(c, text).FontSize(12).FixedLineHeight(18).Padding(3, 10, 3, float32(32+depth*22)).
		TextColor(c.Theme().TextMuted)
}

// nativeWorkspacePreview shows the chosen file in place of the tree, the way
// the narrow official pane lays its preview over the navigator.
func (a *desktop) nativeWorkspacePreview(c *ui.Context, pane *nativeWorkspaceSession) {
	ui.Row(c).Height(34).FillWidth().Shrink(0).Padding(0, 8, 0, 12).Gap(6).AlignItems(ui.Center).Children(func() {
		back := ui.ButtonBase(c).Size(28, 28).Center().Radius(8).Label(officialText(c, "关闭预览")).
			Tooltip("关闭预览").Cursor(ui.CursorPointer).TextColor(c.Theme().TextMuted)
		if back.Hovered() {
			back.Background(c.Theme().SurfaceHover).TextColor(c.Theme().Text)
		}
		back.Children(func() { glyph(c, "chevron-left-outline-regular", 16) })
		if back.Clicked() {
			a.closeNativeWorkspaceFile(c, pane)
		}
		fileTypeImage(c, "other", 16).TextColor(c.Theme().TextMuted)
		label := appText(c, pane.file).FontSize(13).FixedLineHeight(20).SingleLine().Grow(1).MinWidth(0).Tooltip(pane.file)
		a.mountShelfTreeEntry(c, label, pane.id, pane.file, false)
	})
	switch {
	case pane.loading:
		a.nativeWorkspaceMessage(c, nativeWorkspaceText(c, "读取中…", "Reading…"))
	case errors.Is(pane.fileErr, errNativeWorkspacePreviewTooLarge):
		a.nativeWorkspaceMessage(c, nativeWorkspaceText(c, "文件超过 256 KiB，无法预览。", "This file exceeds the 256 KiB preview limit."))
	case errors.Is(pane.fileErr, errNativeWorkspacePreviewNotText):
		a.nativeWorkspaceMessage(c, nativeWorkspaceText(c, "只能预览 UTF-8 文本文件。", "Only UTF-8 text files can be previewed."))
	case pane.fileErr != nil:
		a.nativeWorkspaceMessage(c, pane.fileErr.Error())
	case pane.text == "":
		a.nativeWorkspaceMessage(c, nativeWorkspaceText(c, "文件为空", "Empty file"))
	default:
		ui.Scroll(c.Key("native-workspace-file-" + pane.file)).Grow(1).MinHeight(0).FillWidth().Children(func() {
			font := a.chatFonts()
			appText(c, pane.text).Selectable().Font(font.codeFamily).FontSize(font.codeSize).FillWidth().Padding(12).LineHeight(1.5)
		})
	}
}

func (a *desktop) nativeWorkspaceMessage(c *ui.Context, text string) {
	appText(c, text).FillWidth().Padding(12, 10, 12, 10).FontSize(13).LineHeight(1.6).
		TextColor(c.Theme().TextMuted).Selectable()
}
