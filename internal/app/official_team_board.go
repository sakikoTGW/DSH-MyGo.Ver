package app

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

// The shared-tasks source in ui-agent-team/mount.ts belongs to the Session
// panel only. Membership and session navigation stay in the subagent tree.
func init() {
	registerSessionPanelSection(sessionPanelSection{
		ID: "shared-tasks", Order: 250, Owner: "@deepseek-ai/dsh-client-ui-agent-team",
		Label: "共享任务", English: "Shared tasks",
		Visible: teamBoardVisible, Render: renderTeamBoard,
	})
}

func teamBoardVisible(a *desktop) bool {
	if !a.teamModeAvailable() || !a.sessionMeta.Team.Enabled {
		return false
	}
	team := a.sessionMeta.Team
	for i := range team.Tasks {
		if team.Tasks[i].Status != "deleted" {
			return true
		}
	}
	return team.Failure != ""
}

type teamBoardState struct {
	expanded string
	unfolded bool
}

func renderTeamBoard(a *desktop, c *ui.Context) {
	team := a.sessionMeta.Team
	board := ui.Column(c.Key("shared-tasks/" + a.sessionID)).FillWidth().Shrink(0)
	state := ui.Local(board, a.project.Path, func() teamBoardState { return teamBoardState{} })
	board.Children(func() {
		// TeamBoard.tsx supplies no activity timestamps. ActivitySection places
		// attention first, then running, waiting and done in projection order.
		// Count without copying tasks or sorting the Host-owned slice.
		total, active := 0, 0
		if team.Failure != "" {
			total, active = 1, 1
			teamBoardFailure(c, team.Failure)
		}
		found := false
		for i := range team.Tasks {
			task := &team.Tasks[i]
			if task.Status == "deleted" {
				continue
			}
			total++
			if task.Status != "completed" {
				active++
			}
			found = found || task.ID == state.expanded
		}
		if !found {
			state.expanded = ""
		}
		// The native panel budgets each section independently. Apply the
		// activity panel's ten-item budget and four-active-row fold here.
		limit := total
		if total > 10 && !state.unfolded {
			limit = min(4, active)
		}
		shown := 0
		if team.Failure != "" {
			shown++
		}
		for _, status := range [...]string{"in_progress", "pending", "completed"} {
			for i := 0; i < len(team.Tasks) && shown < limit; i++ {
				if team.Tasks[i].Status == status {
					teamBoardRow(c, state, &team.Tasks[i])
					shown++
				}
			}
		}
		if total > 10 {
			label := localizedText(c, "展开共享任务", "Expand shared tasks")
			if state.unfolded {
				label = localizedText(c, "收起共享任务", "Collapse shared tasks")
			}
			jobsFoldRow(c.Key("shared-tasks-fold"), label, state.unfolded, func() {
				state.unfolded = !state.unfolded
				c.Invalidate()
			})
		}
	})
}

func teamBoardFailure(c *ui.Context, reason string) {
	message := strings.Replace(localizedText(c, "任务记录无效：{message}", "Invalid persisted task record: {message}"), "{message}", reason, 1)
	ui.Row(c).FillWidth().Padding(4, sessionPanelRowInset).Gap(sessionPanelRowGap).
		AlignItems(ui.Start).Children(func() {
		glyph(c, "warning-triangle-outline-regular", sessionPanelIconSize).Shrink(0).Margin(2, 0, 0).TextColor(c.Theme().Danger)
		appText(c, message).Grow(1).MinWidth(0).Wrap().Selectable().FontSize(13).FixedLineHeight(20)
	})
}

func teamBoardRow(c *ui.Context, state *teamBoardState, task *sessionTeamTask) {
	owner := task.OwnerName
	if owner == "" {
		owner = task.OwnerID
	}
	if owner == "" {
		owner = localizedText(c, "未分配", "Unowned")
	}
	ownerLine := strings.Replace(localizedText(c, "负责人：{name}", "Owner: {name}"), "{name}", owner, 1)
	icon, color := "clock-outline-regular", c.Theme().TextMuted
	status := localizedText(c, "待处理", "Pending")
	switch task.Status {
	case "in_progress":
		icon, color = "loading-outline-regular", c.Theme().Accent
		status = localizedText(c, "进行中", "In progress")
	case "completed":
		icon = "check-circle-outline-regular"
		status = localizedText(c, "已完成", "Completed")
	case "pending":
		if !task.Ready {
			color = c.Theme().Warning
			status = localizedText(c, "被依赖阻塞", "Blocked by dependencies")
		}
	}
	details := status + "\n" + ownerLine
	if task.Description != "" {
		details += "\n" + task.Description
	}
	open := task.ID == state.expanded
	row := sessionPanelRow(c.Key("team-task/"+task.ID), task.Subject).Expanded(open).Description(details)
	if !open {
		row.Tooltip(task.Subject + "\n" + details)
	}
	if row.Hovered() {
		row.Background(c.Theme().SurfaceHover)
	}
	row.Children(func() {
		glyph(c, icon, sessionPanelIconSize).Shrink(0).TextColor(color)
		appText(c, task.Subject).Grow(1).MinWidth(0).SingleLine().FontSize(13).FixedLineHeight(20)
		glyph(c, jobsChevron(open), 14).Shrink(0).TextColor(c.Theme().TextMuted)
	})
	if row.Clicked() {
		state.expanded = task.ID
		if open {
			state.expanded = ""
		}
		c.Invalidate()
	}
	if !open {
		return
	}
	const indent = sessionPanelRowInset + sessionPanelIconSize + sessionPanelRowGap
	ui.Column(c.Key("team-details/"+task.ID)).FillWidth().Padding(0, sessionPanelRowInset, 8, indent).
		Gap(6).Children(func() {
		if task.Status == "pending" && !task.Ready {
			appText(c, status).FillWidth().Wrap().FontSize(12).FixedLineHeight(18).TextColor(c.Theme().TextMuted)
		}
		if task.Description != "" {
			appText(c, task.Description).FillWidth().Wrap().Selectable().FontSize(12).FixedLineHeight(18).TextColor(c.Theme().TextMuted)
		}
		appText(c, ownerLine).FillWidth().SingleLine().Tooltip(ownerLine).FontSize(12).FixedLineHeight(18).TextColor(c.Theme().TextMuted)
	})
}
