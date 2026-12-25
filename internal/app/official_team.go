package app

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
)

type teamState struct {
	open     bool
	expanded map[string]bool
	parents  map[string]string
	modes    map[string]string
	leadID   string
	lead     *sessionTeam
	error    string
}

// The official TeamAction contributes a read-only roster and task board to
// the conversation header. Creation, ownership and messaging stay in the
// official conversation tools; no second, invented team store is maintained.
func (a *desktop) teamAction(c *ui.Context) {
	viewportWidth, viewportHeight := c.Size()
	trigger := ui.ButtonBase(c).Row().Height(28).Padding(3, 7).Gap(5).
		Justify(ui.Start).AlignItems(ui.Center).Radius(6).Label(officialText(c, "智能体团队")).
		Cursor(ui.CursorPointer).TextColor(c.Theme().TextMuted)
	if trigger.Hovered() {
		trigger.TextColor(c.Theme().Text)
	}
	trigger.Children(func() {
		glyph(c, "users-outline-regular", 14)
		appText(c, officialText(c, "智能体团队")).FontSize(12).SingleLine()
	})
	if trigger.Clicked() {
		a.team.open = !a.team.open
	}
	if a.team.expanded == nil {
		a.team.expanded = map[string]bool{}
	}
	team := a.sessionMeta.Team
	if a.sessionMeta.ParentSession != "" {
		if root := a.sessionMetas[a.sessionMeta.ParentSession]; root != nil {
			team = root.Team
		}
	}
	if team == nil && a.team.lead != nil && a.sessionMeta.ParentSession == a.team.leadID {
		team = a.team.lead
	}
	if team != nil {
		if a.team.parents == nil {
			a.team.parents = map[string]string{}
		}
		leadID := ""
		for _, member := range team.Members {
			if member.Role == "lead" {
				leadID = member.ID
				break
			}
		}
		if leadID != "" {
			for _, member := range team.Members {
				if member.Role == "teammate" {
					a.team.parents[member.ID] = leadID
				}
			}
		}
	}
	width := float32(500)
	if team != nil && len(team.Members) == 1 && len(team.Tasks) == 0 {
		width = 320
	}
	ui.PopoverBase(c, trigger, &a.team.open, func(panel ui.Element) {
		panel.Column().Width(min(width, viewportWidth-32)).MaxHeight(min(float32(680), viewportHeight-32)).
			Padding(8, 2, 0).Radius(12).Background(a.adaptiveSurface(c, "#252527")).Border(.5, c.Theme().Border).
			Label("智能体团队").Children(func() {
			ui.Scroll(c).MaxHeight(min(float32(640), viewportHeight-64)).FillWidth().Children(func() {
				ui.Column(c).FillWidth().Padding(0, 9, 16, 14).Gap(8).Children(func() {
					if a.team.error != "" {
						appText(c, a.team.error).FontSize(13).TextColor(c.Theme().Danger)
					}
					if team == nil {
						label := "Team 暂不可用"
						if a.opening || a.connecting {
							label = "正在加载团队…"
						}
						small(c, label).Padding(8, 4)
						return
					}
					if team.Failure != "" {
						appText(c, "团队持久记录无效："+team.Failure).FontSize(13).TextColor(c.Theme().Danger)
					}
					teamHeading(c, "成员", len(team.Members), len(team.Members) > 1)
					columns := 2
					if width == 320 {
						columns = 1
					}
					for i := 0; i < len(team.Members); i += columns {
						ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Stretch).Children(func() {
							for j := i; j < min(i+columns, len(team.Members)); j++ {
								a.teamMember(c, team.Members[j], len(team.Members))
							}
							if columns == 2 && i+1 >= len(team.Members) {
								ui.Box(c).Grow(1)
							}
						})
					}
					if len(team.Tasks) == 0 {
						small(c, officialText(c, "暂无共享任务，可以通过对话创建")).FontSize(12).Padding(4)
					} else {
						teamHeading(c, "共享任务", len(team.Tasks), true)
						for _, task := range team.Tasks {
							a.teamTask(c, task)
						}
					}
				})
			})
		})
	})
}

func teamHeading(c *ui.Context, label string, count int, showCount bool) {
	ui.Row(c).FillWidth().Gap(8).Padding(8, 4, 0).AlignItems(ui.Center).Children(func() {
		appText(c, label).FontSize(13).FontWeight(500)
		if showCount {
			small(c, fmt.Sprint(count)).FontSize(12)
		}
	})
}
func (a *desktop) teamMember(c *ui.Context, member sessionTeamMember, count int) {
	current := member.ID == a.sessionID
	status, label := "inactive", "未运行"
	if member.Phase == "provisioning" {
		status, label = "provisioning", "准备中"
	} else if member.Phase == "failed" {
		status, label = "failed", "失败"
	} else if a.running[member.ID] {
		status, label = "running", "运行中"
	}
	for _, session := range a.sessions {
		if session.ID == member.ID && session.State == "running" && member.Phase == "active" {
			status, label = "running", "运行中"
			break
		}
	}
	inert := current || status == "failed" || status == "provisioning"
	row := ui.ButtonBase(c).Row().Grow(1).MinWidth(0).Padding(10).Gap(8).AlignItems(ui.Start).Justify(ui.Start).
		Radius(8).Background(c.Theme().Surface).Border(.5, c.Theme().Border).Label(member.Name).
		Description(label).Disabled(inert).Tooltip(officialText(c, "打开成员会话"))
	if current && count > 1 {
		row.BorderColor(c.Theme().Accent.Alpha(.5))
	}
	if row.Hovered() && !inert {
		row.Background(c.Theme().SurfaceHover)
	}
	row.Children(func() {
		if status == "inactive" {
			glyph(c, "user-outline-regular", 14).Margin(2, 0, 0).TextColor(c.Theme().TextMuted)
		} else {
			color := c.Theme().Accent
			if status == "failed" {
				color = c.Theme().Danger
			}
			ui.Box(c).Size(6, 6).Radius(3).Background(color).Margin(6, 4, 0)
		}
		ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
			ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
				appText(c, member.Name).FontSize(13).FontWeight(500).SingleLine().Shrink(1)
				if current {
					appText(c, officialText(c, "当前会话")).FontSize(10).TextColor(c.Theme().Accent).Padding(1, 4).Radius(4).Background(c.Theme().Accent.Alpha(.10))
				}
			})
			small(c, label).FontSize(12)
			if member.Error != "" {
				appText(c, member.Error).FontSize(12).TextColor(c.Theme().Danger).MaxLines(4)
			}
		})
	})
	if row.Clicked() && !inert {
		a.team.lead = a.sessionMeta.Team
		a.team.leadID = a.sessionID
		if a.sessionMeta.ParentSession != "" {
			a.team.leadID = a.sessionMeta.ParentSession
			if root := a.sessionMetas[a.team.leadID]; root != nil {
				a.team.lead = root.Team
			}
		}
		a.team.open = false
		a.openSession(member.ID)
	}
}
func (a *desktop) teamTask(c *ui.Context, task sessionTeamTask) {
	label := map[string]string{"pending": "待处理", "in_progress": "进行中", "completed": "已完成"}[task.Status]
	if label == "" {
		label = task.Status
	}
	ui.Column(c).FillWidth().Padding(10).Gap(6).Radius(8).Background(c.Theme().Surface).Border(.5, c.Theme().Border).Children(func() {
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			appText(c, task.Subject).FontSize(13).FontWeight(500).Grow(1).MinWidth(0)
			small(c, label).FontSize(12)
		})
		text := appText(c, task.Description).FontSize(12).FixedLineHeight(18).TextColor(c.Theme().TextMuted).FillWidth()
		if !a.team.expanded[task.ID] {
			text.MaxLines(2)
		}
		ui.Row(c).Wrap().FillWidth().Gap(8).Children(func() {
			toggle := "展开"
			if a.team.expanded[task.ID] {
				toggle = "收起"
			}
			if ui.ButtonBase(c).Padding(0).Label(toggle + " " + task.Subject).Children(func() { small(c, toggle).FontSize(11) }).Clicked() {
				a.team.expanded[task.ID] = !a.team.expanded[task.ID]
			}
			owner := task.OwnerName
			if owner == "" {
				owner = "未分配"
			}
			small(c, task.ID).FontSize(11)
			small(c, "Owner: "+owner).FontSize(11)
			if task.Status == "pending" {
				readiness := "被依赖阻塞"
				if task.Ready {
					readiness = "可开始"
				}
				small(c, readiness).FontSize(11)
			}
			if len(task.BlockedBy) > 0 {
				small(c, "依赖: "+strings.Join(task.BlockedBy, ", ")).FontSize(11)
			}
			if len(task.WriteScopes) > 0 {
				small(c, "写入范围: "+strings.Join(task.WriteScopes, ", ")).FontSize(11)
			}
			for _, warning := range task.WriteScopeWarnings {
				appText(c, warning).FontSize(11).TextColor(c.Theme().Warning)
			}
		})
	})
}
