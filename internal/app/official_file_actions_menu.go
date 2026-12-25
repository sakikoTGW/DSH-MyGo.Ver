package app

import (
	"context"
	"os"
	"strings"

	"dsh-mygo/internal/features/rightbar/dockkit"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

// fileActionState belongs to the desktop window, including its native association answers.
type fileActionState struct {
	saved               *fileActionSavedNotice
	applications        map[string]*fileActionApplication
	directories         *fileHeaderDirectoryApps
	downloadsDir        func() (string, error)
	menuRefreshCancel   context.CancelFunc
	associationAnswers  map[string]fileAssociationAnswer
	associationRevision uint64
	originals           *fileOriginalOperations
	sourcePolicy        fileSourcePolicy
	saveDialog          func(mygo.SaveDialogOptions) (string, error)
}

type fileActionSavedNotice struct {
	path, message string
}

func fileMenuText(c *ui.Context, text string) string {
	return officialTextFrom(c, "@deepseek-ai/dsh-client-ui-open-in-app", text)
}

func fileReferenceMenuText(c *ui.Context, text string) string {
	return officialTextFrom(c, "@deepseek-ai/dsh-client-ui-reference", text)
}

func (a *desktop) fileMenuRevealLabel(c *ui.Context) string {
	if a.window != nil {
		for _, app := range a.fileHeaderDirectoryApplications().apps {
			if app.ID == "finder" {
				return fileMenuText(c, "在 Finder 中显示")
			}
		}
	}
	return fileMenuText(c, "在文件夹显示")
}

func (a *desktop) fileMenuCanRevealDirectory() bool {
	if a.window == nil {
		return true
	}
	state := a.fileHeaderDirectoryApplications()
	if !state.ready {
		return true
	}
	for _, app := range state.apps {
		switch app.ID {
		case "finder", "explorer", "filemanager":
			return true
		}
	}
	return false
}

// fileMenuItems composes the official open-in-app, original-byte and reference contributions.
func (a *desktop) fileMenuItems(c *ui.Context, source fileActionSource, available bool) []fileActionItem {
	if fileActionHasOriginal(source) {
		return a.fileActionItems(c, source, available)
	}
	if source.DirectoryTarget {
		return []fileActionItem{
			{ID: "reveal", Label: a.fileMenuRevealLabel(c), IconKey: "folder-open-regular", Disabled: !a.fileMenuCanRevealDirectory()},
			{ID: "copyPath", Label: fileMenuText(c, "复制文件夹路径"), IconKey: "copy-outline-regular", Disabled: source.Path == ""},
		}
	}
	if source.ImageTarget {
		items := a.fileActionItems(c, source, available)
		items = append(items, fileActionItem{ID: "reveal", Label: a.fileMenuRevealLabel(c), IconKey: "folder-open-regular", SeparatorBefore: true, Disabled: !available})
		return items
	}
	current := source.SessionID == a.sessionID && source.ProjectPath == a.project.Path
	viewable := available && current && a.nativeWorkspaceAvailable()
	application := (*fileActionApplication)(nil)
	if available {
		application = a.fileMenuApplications(source.Path)
	}
	openLabel := fileMenuText(c, "使用默认应用打开")
	canOpen := available
	if application != nil {
		selected := application.cachedDefault()
		canOpen = !application.busy && (selected != nil || !application.cachedReady)
		if selected != nil {
			openLabel = strings.ReplaceAll(fileMenuText(c, "用 {app} 打开"), "{app}", selected.Name)
		}
	}
	items := []fileActionItem{
		{ID: "sidebar", Label: fileMenuText(c, "在侧边栏打开"), IconKey: "sidebar-right-outline-regular", Disabled: !viewable},
		{ID: "float", Label: fileMenuText(c, "在浮窗中打开"), IconKey: "open-outline-regular", Disabled: !viewable},
		{ID: "reveal", Label: a.fileMenuRevealLabel(c), IconKey: "folder-open-regular", Disabled: !available},
		{ID: "open", Label: openLabel, IconKey: "right-up-outline-regular", Disabled: !canOpen},
		{ID: "copyPath", Label: fileMenuText(c, "复制文件路径"), IconKey: "copy-outline-regular", Disabled: source.Path == ""},
	}
	items = append(items, a.fileActionItems(c, source, available)...)
	items = append(items, fileActionItem{ID: "addToChat", Label: fileReferenceMenuText(c, "添加到对话"), IconKey: "plus-outline-regular", SeparatorBefore: true, Disabled: !available || !a.fileMenuCanReference(source)})
	return items
}

// refreshFileMenuApplication is the ordinary-file context menu refresh entry.
func (a *desktop) refreshFileMenuApplication(path string) {
	if path != "" {
		if cancel := a.fileActions.menuRefreshCancel; cancel != nil {
			cancel()
		}
		state := a.fileMenuApplicationState(path)
		a.refreshFileApplications(path, state)
		a.fileActions.menuRefreshCancel = state.refreshCancel
	}
}

// fileHeaderDirectoryApps keeps the directory catalog, launch state, and deferred gesture.
type fileHeaderDirectoryApps struct {
	apps                 []openApp
	ready, pending, busy bool
	openAfterLoad        *fileActionSource
}

func (state *fileHeaderDirectoryApps) preferred(choice string) (openApp, bool) {
	for _, app := range state.apps {
		if app.ID == choice {
			return app, true
		}
	}
	if len(state.apps) == 0 {
		return openApp{}, false
	}
	return state.apps[0], true
}

func (a *desktop) fileHeaderDirectoryApplications() *fileHeaderDirectoryApps {
	a.loadClientPreferences()
	if a.fileActions.directories == nil {
		a.fileActions.directories = &fileHeaderDirectoryApps{}
	}
	state := a.fileActions.directories
	if state.ready || state.pending || a.window == nil {
		return state
	}
	a.loadDirectoryApplications(state)
	return state
}

// openWorkspaceInPreferredApp is the command entry for the current workspace.
// It shares the header catalog and choice, and defers a first gesture until the
// asynchronous directory application query has settled.
func (a *desktop) openWorkspaceInPreferredApp() {
	if a.project.Path == "" || a.window == nil {
		return
	}
	source := fileActionSource{Path: a.project.Path, DirectoryTarget: true, SessionID: a.sessionID, ProjectPath: a.project.Path}
	state := a.fileHeaderDirectoryApplications()
	if state.busy {
		return
	}
	if !state.ready {
		state.openAfterLoad = &source
		return
	}
	if app, ok := state.preferred(a.settings.openInAppChoice); ok {
		a.fileLaunchDirectory(source, app, state, officialTextForLocale("打开失败，请重试"), false)
	}
}

// chooseWorkspaceApplication owns the persisted directory choice independently of launch.
func (a *desktop) chooseWorkspaceApplication(appID string) {
	a.loadClientPreferences()
	if state := a.fileActions.directories; state != nil && state.busy {
		return
	}
	if a.settings.openInAppChoice == appID {
		return
	}
	a.settings.openInAppChoice = appID
	a.saveClientPreferences()
}

func (a *desktop) fileHeaderLaunchDirectory(c *ui.Context, source fileActionSource, app openApp, state *fileHeaderDirectoryApps) {
	a.fileLaunchDirectory(source, app, state, fileMenuText(c, "打开失败，请重试"), false)
}

func (a *desktop) fileLaunchDirectory(source fileActionSource, app openApp, state *fileHeaderDirectoryApps, failureLabel string, remember bool) {
	path, available := a.fileActionPath(source)
	if state.busy {
		return
	}
	if !available {
		a.notice = failureLabel
		return
	}
	state.busy = true
	opener, win := a.bridge.OpenIn, a.window
	go func() {
		err := opener.Open(a.appContext(), app.ID, path)
		win.Update(func() {
			state.busy = false
			if err != nil {
				a.notice = failureLabel
			} else if remember {
				a.chooseWorkspaceApplication(app.ID)
			}
		})
	}()
}

// fileHeaderOpenAction draws the shared compact action for Files and document headers.
func (a *desktop) fileHeaderOpenAction(c *ui.Context, source fileActionSource) {
	source.Path = a.fileActionAbsolute(source)
	if source.Path == "" {
		return
	}
	_, available := a.fileActionPath(source)
	if !source.DirectoryTarget {
		a.fileHeaderFileOpenAction(c, source, available)
		return
	}
	directory := a.fileHeaderDirectoryApplications()
	if len(directory.apps) == 0 {
		return
	}
	selected, _ := directory.preferred(a.settings.openInAppChoice)
	label := strings.ReplaceAll(fileMenuText(c, "用 {app} 打开"), "{app}", selected.Label)
	busy, hasMenu := directory.busy, len(directory.apps) > 1
	ui.Row(c).Height(24).Shrink(0).Radius(6).Clip().Border(.5, c.Theme().Border).Children(func() {
		primary := ui.ButtonBase(c).Size(24, 24).Center().Label(label).Tooltip(label).Disabled(!available || busy)
		if primary.Hovered() && !busy {
			primary.Background(c.Theme().SurfaceHover)
		}
		primary.Children(func() { glyph(c, "right-up-outline-regular", 13).TextColor(c.Theme().Text) })
		if primary.Clicked() {
			a.fileHeaderLaunchDirectory(c, source, selected, directory)
			c.Invalidate()
		}
		if !hasMenu {
			return
		}
		more := ui.ButtonBase(c).Size(24, 24).Center().Label(fileMenuText(c, "更多打开方式")).
			Tooltip(fileMenuText(c, "更多打开方式")).Disabled(!available || busy).
			BorderWidth(0, 0, 0, .5).BorderColor(c.Theme().Border)
		if more.Hovered() && !busy {
			more.Background(c.Theme().SurfaceHover)
		}
		more.Children(func() { glyph(c, "chevron-down-outline-regular", 10).TextColor(c.Theme().TextMuted) })
		more.Menu(func(m *ui.Menu) {
			for _, app := range directory.apps {
				name := app.Label
				if app.ID == selected.ID {
					name = strings.ReplaceAll(fileMenuText(c, "{app}（默认）"), "{app}", name)
				}
				if m.Item(name).ID(app.ID).Chosen() {
					a.fileLaunchDirectory(source, app, directory, fileMenuText(c, "打开失败，请重试"), true)
				}
			}
		})
	})
}

func (a *desktop) fileMenuCanReference(source fileActionSource) bool {
	return source.SessionID != "" && source.SessionID == a.sessionID && source.ProjectPath == a.project.Path &&
		!a.opening && !a.connecting && !a.sending[source.SessionID] && source.Path != "" && !hasMentionControlRune(source.Path)
}

func (a *desktop) runFileMenuAction(c *ui.Context, source fileActionSource, id string) bool {
	switch id {
	case "copyPath":
		if source.Path == "" {
			a.notice = fileMenuText(c, "无法复制，请检查内容是否可用后重试")
			return true
		}
		if err := mygo.Clipboard.Write(transfer.TextData(source.Path)); err != nil {
			a.notice = fileMenuText(c, "无法复制，请检查内容是否可用后重试")
		} else {
			a.notice = fileMenuText(c, "已复制")
		}
	case "reveal":
		if !source.DirectoryTarget && !source.ImageTarget {
			a.fileRunAssociationAction(c, source, "reveal", "")
			return true
		}
		if _, err := os.Stat(source.Path); err != nil {
			a.notice = fileActionText(c, "无法显示文件位置，请重试")
			return true
		}
		mygo.Shell.ShowItemInFolder(source.Path)
	case "open":
		application := ""
		if state := a.fileActions.applications[source.Path]; state != nil {
			if selected := state.cachedDefault(); selected != nil {
				application = selected.ID
			}
		}
		a.fileRunAssociationAction(c, source, "open", application)
	case "sidebar", "float":
		a.fileMenuOpenResource(c, source, id == "float")
	case "addToChat":
		_, available := a.fileActionPath(source)
		if !available || !a.fileMenuCanReference(source) {
			a.notice = fileReferenceMenuText(c, "无法添加文件，请返回对话后重试")
			return true
		}
		a.insertComposerFileReferences([]composerReference{composerLocalFileReference(source.Path, false)})
		a.focusInput = true
	default:
		return false
	}
	return true
}

// fileMenuOpenResource uses the existing resource registry and dock controller for both destinations.
func (a *desktop) fileMenuOpenResource(c *ui.Context, source fileActionSource, floating bool) {
	path, available := a.fileActionPath(source)
	if !available || source.SessionID != a.sessionID || source.ProjectPath != a.project.Path || !a.nativeWorkspaceAvailable() {
		a.notice = fileMenuText(c, "打开失败，请重试")
		return
	}
	state := a.rightbarPanelOwner()
	surface := a.rightbarDockSurface(state)
	expanded := surface.Expanded()
	tab := a.openRightbarRecord("text", path, false)
	if tab == nil {
		return
	}
	host, err := dockkit.FindTabPane(surface.Layout(), dockkit.TabID(tab.id))
	if err != nil {
		a.rightbarDockResult(c, state, err)
		return
	}
	if floating && host.Host == dockkit.HostDock {
		_, err = surface.FloatTab(dockkit.TabID(tab.id), nil)
		surface.Settle()
	} else if !floating && host.Host == dockkit.HostFloat {
		var destination dockkit.PaneID
		destination, err = surface.ActiveDockPaneID()
		if err == nil {
			pane, readErr := dockkit.GetPane(surface.Layout(), destination.NodeID())
			err = readErr
			if err == nil {
				err = a.rightbarDockPlace(state, dockkit.TabID(tab.id), destination, len(pane.Tabs))
			}
		}
	}
	if !floating {
		expanded = true
	}
	if pane := a.nativeWorkspace.sessions[a.sessionID]; pane != nil {
		pane.file, pane.open = path, expanded
	}
	surface.SetExpanded(expanded)
	a.rightbarDockResult(c, state, err)
}

func (a *desktop) fileActionSaved(c *ui.Context, path, message string) {
	a.notice = fileActionText(c, message)
	a.fileActions.saved = &fileActionSavedNotice{path: path, message: a.notice}
}

// fileActionNotice adds the official reveal action to the existing saved-file notification.
func (a *desktop) fileActionNotice(c *ui.Context) {
	saved := a.fileActions.saved
	if saved == nil {
		return
	}
	if a.notice != saved.message {
		a.fileActions.saved = nil
		return
	}
	if ui.ButtonBase(c.Key("saved-file-reveal")).Padding(4, 8).Radius(6).Label(a.fileMenuRevealLabel(c)).Children(func() {
		appText(c, a.fileMenuRevealLabel(c)).FontSize(13).TextColor(c.Theme().Accent)
	}).Clicked() {
		if _, err := os.Stat(saved.path); err != nil {
			a.fileActions.saved = nil
			a.notice = fileActionText(c, "无法显示文件位置，请重试")
		} else {
			mygo.Shell.ShowItemInFolder(saved.path)
		}
		c.Invalidate()
	}
}
