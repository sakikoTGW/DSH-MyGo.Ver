package app

import (
	"os"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func (a *desktop) workspaceIsolationRestart(c *ui.Context) {
	message := localizedText(c, "重启后使用独立目录，原有数据会保留。", "Restart to use separate directories. Your existing data will be retained.")
	if a.isolateWorkspaces {
		message = localizedText(c, "重启后恢复共享目录，隔离数据会保留。", "Restart to return to the shared directory. Isolated data will be retained.")
	}
	ui.Row(c).FillWidth().Padding(0, 0, 8, 62).AlignItems(ui.Center).Gap(12).Children(func() {
		appText(c, message).FontSize(12).FixedLineHeight(18).TextColor(c.Theme().TextMuted).Grow(1).MinWidth(0)
		if ui.Button(c, localizedText(c, "重启应用", "Restart app")).Height(30).Shrink(0).Disabled(a.importBusy).Clicked() {
			a.requestQuitWithAction(func() { mygo.App.Relaunch(os.Args[1:]...) })
		}
	})
}

func (a *desktop) workspaceIsolationDetail(c *ui.Context, enabled bool) {
	ui.Column(c).FillWidth().Gap(10).Children(func() {
		appText(c, localizedText(c, "每个工作区独立数据目录", "Separate data directory per workspace")).FontSize(14).FontWeight(500).FixedLineHeight(20)
		appText(c, localizedText(c,
			"开启后，各工作区分别保存 DSH 会话、设置和登录凭据。首次使用仅保留工作区列表，需分别登录或配置模型。不会复制、合并或删除两种模式下的数据。",
			"Each workspace keeps its own DSH sessions, settings and credentials. Only the workspace list is copied on first use. Sign in or configure models separately. Switching modes never moves or deletes existing data.")).FontSize(13).FixedLineHeight(20).TextColor(c.Theme().TextMuted).FillWidth()
		appText(c, localizedText(c,
			"这项设置不限制工具访问本机文件。桌面外观和快捷键仍由所有工作区共用。",
			"This does not restrict tools’ access to local files. Appearance and shortcuts are shared.")).FontSize(12).FixedLineHeight(18).TextColor(c.Theme().TextMuted).FillWidth()
		if a.isolateWorkspaces {
			appText(c, localizedText(c, "当前使用独立目录", "Currently using separate directories")).FontSize(13)
		} else {
			appText(c, localizedText(c, "当前使用共享目录", "Currently using the shared directory")).FontSize(13)
		}
		if path := a.project.Path; path != "" {
			mygoMetadata(c, localizedText(c, "工作区", "Workspace"), path)
			mygoMetadata(c, localizedText(c, "会话目录", "Sessions"), a.workspaceHome(path))
			mygoMetadata(c, localizedText(c, "管理目录", "Management"), a.workspaceAdminHome(path))
		}
		if enabled != a.isolateWorkspaces {
			a.workspaceIsolationRestart(c)
		}
	})
}
