package app

import (
	"encoding/json"
	"errors"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

// Both the model picker and the session panel belong to the root session.
// The catalog can identify a child before its header has been replayed.
func (a *desktop) teamModeAvailable() bool {
	if a.sessionID == "" || a.sessionMeta.Team == nil || a.isSubagentSession() || a.team.parents[a.sessionID] != "" {
		return false
	}
	for _, row := range a.sessions {
		if row.ID == a.sessionID {
			return row.Origin != subagentOrigin
		}
	}
	return true
}

type teamModeTarget struct {
	session string
	client  *dsh.Client
	failure string
}

func (a *desktop) teamModeLocked() bool {
	return a.client == nil || a.opening || a.readOnlySession || a.composerLocked() || a.modelPicker.teamChange != nil
}

func teamModeText(c *ui.Context, text string) string {
	return officialTextFrom(c, "dsh-client-ui-agent-team", text)
}

func (a *desktop) modelPickerTeamRow(c *ui.Context) {
	if !a.teamModeAvailable() {
		return
	}
	value := "关闭"
	if a.sessionMeta.Team.Enabled {
		value = "开启"
	}
	settingsMenuCellEnabled(c, teamModeText(c, "智能体团队协作"), teamModeText(c, value), !a.teamModeLocked(), func() {
		a.modelPicker.pane = "team"
	})
}

func (a *desktop) modelPickerTeamPane(c *ui.Context) {
	if !a.teamModeAvailable() {
		return
	}
	label := teamModeText(c, "开启智能体团队协作")
	ui.Row(c).FillWidth().MinHeight(34).Padding(0, 8).Gap(16).AlignItems(ui.Center).Children(func() {
		appText(c, label).FontSize(13).FixedLineHeight(20).TextColor(c.Theme().Text).Grow(1).MinWidth(0).Wrap()
		enabled := a.sessionMeta.Team.Enabled
		locked := a.teamModeLocked() || a.sessionMeta.ModelSelection == nil
		if ui.Switch(c, &enabled).Label(label).Disabled(locked).AutoFocus().Changed() && !locked {
			a.requestTeamMode(enabled)
		}
	})
	appText(c, teamModeText(c, "通过共享任务板协调多个智能体的分工与进度，复杂任务表现更佳，token 开销也相应更高。")).
		FontSize(12).FixedLineHeight(18).TextColor(settingsMenuTertiary(c)).Padding(4, 8).FillWidth().Wrap()
}

func (a *desktop) requestTeamMode(enabled bool) {
	if !a.teamModeAvailable() || a.teamModeLocked() || a.sessionMeta.ModelSelection == nil || a.sessionMeta.Team.Enabled == enabled {
		return
	}
	target := &teamModeTarget{session: a.sessionID, client: a.client}
	if !enabled && a.sessionMeta.ModelSelection.LastUsed != nil {
		a.modelPicker.open, a.modelPicker.pane = false, ""
		a.modelPicker.teamConfirm = target
		return
	}
	a.writeTeamMode(target, enabled)
}

func (a *desktop) writeTeamMode(target *teamModeTarget, enabled bool) {
	// setEnabled appends the selection before flushing. If only the flush
	// failed, the same confirmed choice must still be retryable.
	retry := !enabled && a.modelPicker.teamConfirm == target && target.failure != ""
	if a.client != target.client || a.sessionID != target.session || !a.teamModeAvailable() ||
		a.teamModeLocked() || a.sessionMeta.ModelSelection == nil || (!retry && a.sessionMeta.Team.Enabled == enabled) {
		return
	}
	const op = "切换智能体团队协作"
	a.clearSelectionFailure(op)
	target.failure = ""
	a.modelPicker.teamChange = target
	before := a.sessionMeta.Team
	// The native bridge projects the scoped parameter to agentId. Only
	// unscoped parameters belong in the positional argument list.
	args := []any{map[string]any{
		"namespace": "agentTeams", "method": "setEnabled",
		"context": map[string]any{"name": "agent", "identity": target.session},
		"args":    []any{enabled},
	}}
	a.optionalDispatchOwned(target.client, "remote", "invoke", args, func(raw json.RawMessage, err error) {
		if a.modelPicker.teamChange != target {
			return
		}
		a.modelPicker.teamChange = nil
		if a.client != target.client || a.sessionID != target.session || !a.teamModeAvailable() {
			if a.modelPicker.teamConfirm == target {
				a.modelPicker.teamConfirm = nil
			}
			return
		}
		// Native invoke unwraps a void return. Also handle an explicit
		// failure envelope without treating it as an acknowledgement.
		if err == nil {
			err = optionalRemoteFailure(raw)
		}
		if err == nil && len(raw) != 0 {
			var reply struct {
				OK    *bool
				Error struct{ Message string }
			}
			if err = json.Unmarshal(raw, &reply); err == nil && reply.OK != nil && !*reply.OK {
				err = errors.New(firstNonempty(reply.Error.Message, "DSH 未能保存设置，请重试。"))
			}
		}
		if err != nil {
			if a.modelPicker.teamConfirm == target {
				target.failure = selectionFailureNotice(op, err)
				return
			}
			a.modelPicker.open, a.modelPicker.pane = false, ""
			a.showSelectionFailure(op, err)
			return
		}
		if a.modelPicker.teamConfirm == target {
			a.modelPicker.teamConfirm = nil
		}
		// The Host can publish agentTeam before its reply, even if the
		// final persistence step fails. A new projection always wins.
		if a.sessionMeta.Team == before {
			before.Enabled = enabled
		}
	})
}

func (a *desktop) teamDisableConfirmation(c *ui.Context) {
	target := a.modelPicker.teamConfirm
	pending := a.modelPicker.teamChange == target
	if target == nil || target.session != a.sessionID || target.client != a.client ||
		!a.teamModeAvailable() || (!a.sessionMeta.Team.Enabled && !pending && target.failure == "") {
		a.modelPicker.teamConfirm = nil
		return
	}
	open := true
	width, _ := c.Size()
	title := teamModeText(c, "确认关闭智能体团队协作？")
	ui.DialogBase(c.Key("team-disable"), &open, func(backdrop, panel ui.Element) {
		backdrop.Background(ui.RGBA(0, 0, 0, .45))
		panel.Column().Width(min(float32(440), width-32)).Padding(24).Gap(12).Radius(16).
			Label(title).Background(c.Theme().Surface).Border(.5, c.Theme().Border).Children(func() {
			appText(c, title).FontSize(16).FontWeight(500).FillWidth().Wrap()
			appText(c, teamModeText(c, "对话过程中关闭智能体团队协作，将停止共享任务工具和团队协调指令。")).FontSize(14).FixedLineHeight(22).FillWidth().Wrap()
			appText(c, teamModeText(c, "关闭后可能影响缓存复用、增加后续 token 用量与开销，并影响当前任务的协作效果。")).FontSize(13).FixedLineHeight(20).TextColor(c.Theme().TextMuted).FillWidth().Wrap()
			confirm := teamModeText(c, "确认关闭")
			if target.failure != "" {
				appText(c, target.failure).FontSize(13).FixedLineHeight(20).TextColor(c.Theme().Danger).FillWidth().Wrap()
				confirm = officialText(c, "重试")
			}
			ui.Row(c).FillWidth().Gap(8).Children(func() {
				ui.Spacer(c).Grow(1)
				if ui.Button(c, teamModeText(c, "取消")).Disabled(pending).AutoFocus().Clicked() {
					open = false
				}
				if ui.Button(c, confirm).Disabled(a.teamModeLocked() || a.sessionMeta.ModelSelection == nil).Clicked() {
					a.writeTeamMode(target, false)
				}
			})
		})
	})
	if !open && a.modelPicker.teamChange != target {
		a.modelPicker.teamConfirm = nil
	}
}
