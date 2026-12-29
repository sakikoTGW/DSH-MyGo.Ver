package app

import "github.com/egoist/mygo/ui"

// settingsTrajectoryRow is the desktop-only option for reading the trajectory
// while the official 显示代码工作视图 switch is off. It defaults to off so the
// official gate and its tests remain the default behavior.
func (a *desktop) settingsTrajectoryRow(c *ui.Context) {
	a.loadClientPreferences()
	on := a.settings.trajectoryAlways
	title := localizedText(c, "始终显示轨迹", "Always show the trajectory")
	description := localizedText(c,
		"即使关闭“显示代码工作视图”，也显示轨迹页签，用于查看 Agent 的工具调用与过程。默认关闭。",
		"Show the trajectory tab even when “Show coding view” is off, so tool calls and process details stay reachable. Off by default.")
	settingsDesktopRow(c, "general-trajectory-always", title, description, func() {
		next := on
		toggle := ui.Switch(c, &next).Label(title)
		if !toggle.Changed() || next == on {
			return
		}
		a.settings.trajectoryAlways = next
		if err := a.saveClientPreferences(); err != nil {
			a.notice = localizedText(c, "保存轨迹选项失败："+err.Error(), "Could not save the trajectory option: "+err.Error())
			return
		}
		if !next && !a.codeViewEnabled() && a.activeTab == "trajectory" {
			a.activeTab, a.trajectoryFocus = "", ""
		}
		a.settings.notice = localizedText(c, "轨迹显示选项已保存", "Trajectory option saved")
	})
}
