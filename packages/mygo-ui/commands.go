package mygoui

import (
	"fmt"

	"dsh-mygo/internal/plugins/shared/slots"
)

const (
	CommandOpenWorkspace    = "mygo.workspace.open"
	CommandNewSession       = "mygo.session.new"
	CommandConnect          = "mygo.runtime.connect"
	CommandFocusComposer    = "mygo.conversation.focus"
	CommandShowConversation = "mygo.conversation.show"
	CommandShowTrajectory   = "mygo.trajectory.show"
	CommandOpenSettings     = "mygo.settings.open"
	CommandToggleSidebar    = "mygo.layout.sidebar.toggle"
	CommandToggleWorkspace  = "mygo.layout.workspace.toggle"
	CommandRuntimeConfig    = "mygo.runtime.configure"
	CommandAbout            = "mygo.app.about"
	CommandQuit             = "mygo.app.quit"
	CommandInterrupt        = "mygo.session.interrupt"
	CommandSelectWorkspace  = "mygo.workspace.select"
	CommandSelectSession    = "mygo.session.select"
)

func registerCommands() func() {
	dispose := []func(){
		slots.RegisterShortcutCommands(slots.ShortcutCommandsContribution{
			ID: ID + ".commands", Owner: ID, Order: 0, Provide: defaultCommands,
		}),
		slots.RegisterShortcutCommands(slots.ShortcutCommandsContribution{
			ID: ID + ".workspaces", Owner: ID, Order: 100, NavigationTargets: true, Provide: workspaceCommands,
		}),
		slots.RegisterShortcutCommands(slots.ShortcutCommandsContribution{
			ID: ID + ".sessions", Owner: ID, Order: 200, NavigationTargets: true, Provide: sessionCommands,
		}),
	}
	return func() {
		for i := len(dispose) - 1; i >= 0; i-- {
			dispose[i]()
		}
	}
}

func command(host slots.CommandHost, id, label, shortcut string) slots.Command {
	if hints, ok := host.(interface{ HostShortcutLabel(string) (string, bool) }); ok {
		if value, mapped := hints.HostShortcutLabel(id); mapped {
			shortcut = value
		}
	}
	return slots.Command{
		ID: id, Label: label, Shortcut: shortcut,
		Run: func() { host.HostRunCommand(id, "") },
	}
}

func defaultCommands(host slots.CommandHost) []slots.Command {
	var state slots.CommandContext
	if summary, ok := host.(interface{ HostCommandSummary() slots.CommandContext }); ok {
		state = summary.HostCommandSummary()
	} else {
		state = host.HostCommandContext()
	}
	commands := make([]slots.Command, 0, 13)
	if state.CanPickProject {
		commands = append(commands, command(host, CommandOpenWorkspace, "打开项目文件夹", "Ctrl+O"))
	}
	if state.Connected && state.ProjectPath != "" {
		commands = append(commands, command(host, CommandNewSession, "新建会话", "Ctrl+N"))
	} else if state.ProjectPath != "" && !state.Connecting {
		commands = append(commands, command(host, CommandConnect, "连接 DSH", ""))
	}
	if state.SessionID != "" {
		commands = append(commands, command(host, CommandFocusComposer, "聚焦消息输入框", "Ctrl+L"))
	}
	commands = append(commands,
		command(host, CommandShowConversation, "显示对话", ""),
		command(host, CommandShowTrajectory, "显示轨迹", ""),
		// Desktop uses the official settings.open primary+Comma binding.
		// 官方：apps/desktop/src/main.ts; ui-settings-general/src/client/index.ts:214-223.
		command(host, CommandOpenSettings, "设置", "Ctrl+,"),
		command(host, CommandToggleSidebar, "切换侧边栏", ""),
		command(host, CommandToggleWorkspace, "显示/隐藏右侧面板", "Ctrl+Alt+B"),
		command(host, CommandRuntimeConfig, "运行时配置", ""),
		command(host, CommandAbout, "关于 DSH-MyGo", ""),
		command(host, CommandQuit, "退出", ""),
	)
	if state.Running {
		commands = append(commands, command(host, CommandInterrupt, "中断当前会话", "Esc"))
	}
	return commands
}

func workspaceCommands(host slots.CommandHost) []slots.Command {
	targets := host.HostCommandContext().Projects
	commands := make([]slots.Command, 0, len(targets))
	for _, target := range targets {
		commands = append(commands, slots.Command{
			ID:    CommandSelectWorkspace + ":" + target.ID,
			Label: fmt.Sprintf("项目 · %s", target.Title),
			Run:   func() { host.HostRunCommand(CommandSelectWorkspace, target.ID) },
		})
	}
	return commands
}

func sessionCommands(host slots.CommandHost) []slots.Command {
	targets := host.HostCommandContext().Sessions
	commands := make([]slots.Command, 0, len(targets))
	for _, target := range targets {
		title := target.Title
		if title == "" {
			title = "新会话"
		}
		commands = append(commands, slots.Command{
			ID:    CommandSelectSession + ":" + target.ID,
			Label: fmt.Sprintf("会话 · %s", title),
			Run:   func() { host.HostRunCommand(CommandSelectSession, target.ID) },
		})
	}
	return commands
}
