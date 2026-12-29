package app

import "github.com/egoist/mygo/ui"

func (a *desktop) settingsTrajectoryRow(c *ui.Context) {
	owner := a.rightbarWindowRoot()
	owner.loadClientPreferences()
	s := &owner.settings
	title := localizedText(c, "始终显示轨迹", "Always show the trajectory")
	detail := localizedText(c, "关闭代码工作视图后，仍可查看会话轨迹。", "Keep the Trajectory tab visible when coding view is off.")
	settingsDesktopRow(c, "general-trajectory-always", title, detail, func() {
		next := s.trajectoryAlways
		if !ui.Switch(c, &next).Label(title).Changed() || next == s.trajectoryAlways {
			return
		}
		previous, priorError := s.trajectoryAlways, s.error
		s.trajectoryAlways = next
		// Report a failed write at the control without losing another
		// settings error or closing the user's current trajectory.
		s.trajectorySaveFailed = owner.saveClientPreferences() != nil
		if s.trajectorySaveFailed {
			s.trajectoryAlways, s.error = previous, priorError
			return
		}
		owner.closeHiddenTrajectory()
	})
	if s.trajectorySaveFailed {
		appText(c, localizedText(c, "无法保存轨迹设置，请检查数据目录是否可写。", "Couldn’t save the trajectory setting. Check that the data folder is writable.")).
			FontSize(13).TextColor(c.Theme().Danger).FillWidth().Wrap()
	}
}
