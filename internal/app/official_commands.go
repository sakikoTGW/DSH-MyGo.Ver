package app

import (
	"dsh-mygo/internal/plugins/shared/slots"
	mygoui "dsh-mygo/packages/mygo-ui"
	"github.com/egoist/mygo"
)

// Publish live plugin commands through the palette's existing dynamic catalogue.
func init() {
	slots.RegisterShortcutCommands(slots.ShortcutCommandsContribution{ID: "native-command-ui", Owner: "native-command-ui", Order: 90, Provide: func(host slots.CommandHost) []slots.Command {
		a, ok := host.(*desktop)
		if !ok {
			return nil
		}
		return a.nativeCommandPaletteItems()
	}})
}

func (a *desktop) HostCommandSummary() slots.CommandContext {
	return slots.CommandContext{
		CanPickProject: a.store != nil,
		Connected:      a.client != nil,
		Connecting:     a.connecting,
		Running:        a.isRunning(),
		ProjectPath:    a.project.Path,
		SessionID:      a.sessionID,
	}
}

func (a *desktop) HostCommandContext() slots.CommandContext {
	state := a.HostCommandSummary()
	state.Projects = make([]slots.CommandTarget, 0, len(a.projects))
	state.Sessions = make([]slots.CommandTarget, 0, len(a.sessions))
	for _, project := range a.projects {
		state.Projects = append(state.Projects, slots.CommandTarget{ID: project.Path, Title: project.Name})
	}
	for _, session := range a.sessions {
		if session.ID == "" || session.Origin == subagentOrigin || a.archivedSessions[session.ID] {
			continue
		}
		state.Sessions = append(state.Sessions, slots.CommandTarget{ID: session.ID, Title: a.sessionDisplayTitle(session.ID, session.Title)})
	}
	return state
}

func (a *desktop) HostRunCommand(id, target string) {
	switch id {
	case mygoui.CommandOpenWorkspace:
		if a.store != nil {
			a.pickProject()
		}
	case mygoui.CommandNewSession:
		if a.client != nil && a.project.Path != "" {
			a.newSession()
		}
	case mygoui.CommandConnect:
		if a.client == nil && a.project.Path != "" && !a.connecting {
			a.reconnect()
		}
	case mygoui.CommandFocusComposer:
		if a.sessionID != "" {
			a.showConversationPage()
			a.focusInput = true
		}
	case mygoui.CommandShowConversation:
		a.showConversationPage()
	case mygoui.CommandShowTrajectory:
		a.showConversationPage()
		a.showTrajectoryOrSettings("")
	case mygoui.CommandOpenSettings:
		a.openSettings(target)
	case mygoui.CommandToggleSidebar:
		width := 0
		if a.window != nil {
			width, _ = a.window.Size()
		}
		if width > 0 && width < 1024 {
			a.narrowExpanded = !a.narrowExpanded
		} else {
			a.toggleExpandedSidebar()
		}
	case mygoui.CommandToggleWorkspace:
		a.toggleNativeWorkspacePane(nil)
	case mygoui.CommandRuntimeConfig:
		a.panel = "runtime-config"
	case mygoui.CommandAbout:
		a.panel = "about"
	case mygoui.CommandQuit:
		mygo.App.Quit()
	case mygoui.CommandInterrupt:
		if a.isRunning() {
			a.stop()
		}
	case mygoui.CommandSelectWorkspace:
		a.selectProject(target)
	case mygoui.CommandSelectSession:
		a.navigateSessionTarget(a.project.Path, target, nil)
	}
}
