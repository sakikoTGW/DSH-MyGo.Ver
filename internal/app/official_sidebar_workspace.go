package app

import (
	"strings"

	"dsh-mygo/internal/core/workspace"
	"github.com/egoist/mygo/ui"
)

// Rows.tsx ProjectRow keeps its 24px controls visible while the menu is open.
func (a *desktop) workspaceRowActions(c *ui.Context, row ui.Element, project workspace.Project) {
	state := &a.nativeWorkspace.sidebar
	if !row.Hovered() && state.workspaceMenu != project.Path {
		return
	}
	ui.Row(c).Gap(13).Shrink(0).AlignItems(ui.Center).Children(func() {
		more := ui.ButtonBase(c).Size(24, 24).Margin(0, -4).Center().Radius(4).
			Label("工作区选项").Tooltip(officialText(c, "工作区选项")).Cursor(ui.CursorPointer)
		more.Children(func() { glyph(c, "ellipsis-outline-regular", 16).TextColor(c.Theme().TextMuted) })
		if more.Clicked() {
			if state.workspaceMenu == project.Path {
				state.workspaceMenu = ""
			} else {
				state.workspaceMenu = project.Path
			}
			resetHoverCardRest()
			resetWorkspaceHoverCardRest()
		}
		if state.workspaceMenu == project.Path {
			open := true
			ui.PopoverBase(c, more, &open, func(panel ui.Element) {
				panel.Column().Width(244).Padding(4).Gap(0).Radius(16).
					Background(a.adaptiveSurface(c, "#28282b")).Border(.5, c.Theme().Border).Label(officialText(c, "工作区菜单")).Children(func() {
					if accountMenuItem(c, "edit-outline-regular", "重命名").Disabled(a.store == nil).Clicked() {
						state.renamePath, state.renameDraft = project.Path, project.Name
						state.workspaceMenu = ""
					}
					source := fileActionSource{Path: project.Path, ProjectPath: project.Path, DirectoryTarget: true}
					for _, item := range a.fileMenuItems(c, source, true) {
						if accountMenuItem(c, item.IconKey, item.Label).Disabled(item.Disabled).Clicked() {
							a.runFileMenuAction(c, source, item.ID)
							state.workspaceMenu = ""
						}
					}
				})
			})
			if !open {
				state.workspaceMenu = ""
			}
		}
		label := a.shortcutHint(c, "新会话", "session.new")
		create := ui.ButtonBase(c).Size(24, 24).Margin(0, -4).Center().Radius(4).
			Label("在工作区中新建会话").Tooltip(label).Cursor(ui.CursorPointer).
			Disabled(a.store == nil || a.opening || a.connecting)
		create.Children(func() { glyph(c, "new-chat-outline-regular", 14).TextColor(c.Theme().TextMuted) })
		if create.Clicked() {
			a.newSessionInWorkspace(project.Path)
		}
	})
}

func (a *desktop) newSessionInWorkspace(path string) {
	if a.client != nil && path != a.project.Path {
		a.showConversationPage()
		a.openSessionTargetWithPreset(path, "", "", nil, nil, nil)
		return
	}
	if path == a.project.Path {
		a.newSession()
		return
	}
	if a.store == nil {
		return
	}
	state := &a.nativeWorkspace.sidebar
	previousCreateIn := state.createIn
	state.createIn = path
	a.selectProject(path)
	if a.project.Path != path && state.createIn == path {
		state.createIn = previousCreateIn
	}
}

func (a *desktop) workspaceRenameDialog(c *ui.Context) {
	state := &a.nativeWorkspace.sidebar
	if state.renamePath == "" {
		return
	}
	open := true
	ui.DialogBase(c, &open, func(backdrop, panel ui.Element) {
		backdrop.Background(ui.RGBA(0, 0, 0, .45))
		panel.Column().Width(360).Padding(20).Gap(14).Radius(16).Background(c.Theme().Surface).Children(func() {
			appText(c, officialText(c, "重命名工作区")).FontSize(18).Bold()
			ui.TextInput(c, &state.renameDraft).FillWidth().Label(officialText(c, "工作区名称"))
			name := strings.TrimSpace(state.renameDraft)
			valid := name != "" && a.store != nil
			for _, project := range a.projects {
				if project.Name == name {
					valid = false
				}
			}
			ui.Row(c).FillWidth().Justify(ui.End).Gap(8).Children(func() {
				if ui.Button(c, officialText(c, "取消")).Clicked() {
					open = false
				}
				if ui.Button(c, officialText(c, "保存")).Disabled(!valid).Clicked() {
					if err := a.store.Rename(state.renamePath, name); err != nil {
						a.notice = err.Error()
					} else {
						a.projects = a.store.Snapshot().Projects
						if a.project.Path == state.renamePath {
							a.project.Name = name
						}
						open = false
					}
				}
			})
		})
	})
	if !open {
		state.renamePath, state.renameDraft = "", ""
	}
}

func (a *desktop) toggleActiveSessionRead() {
	if a.sessionID == "" || a.client == nil {
		return
	}
	unread, _ := a.sidebarSessionReading(a.sessionID)
	a.markSidebarSession(a.project.Path, a.sessionID, !unread)
}
