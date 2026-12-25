package app

import (
	"encoding/json"
	"strings"

	"github.com/egoist/mygo/ui"
)

// Only an open plugin detail requests these observations. A new detail, profile
// revision or workspace owns a fresh snapshot, including any in-flight replies.
type computerUseState struct {
	generation uint64
	revision   int64
	loading    int
	changing   bool
	errors     []string
	notice     string
	input      *struct {
		Blocked  *bool
		Writable bool
	}
	preview, animations bool
	system              *struct {
		Platform                   string
		SessionLocked              *bool
		CaptureAvailable, Elevated bool
	}
	apps *struct {
		AllowedApps, BlockedApps []computerUseApp
		PersistentAvailable      bool
	}
}

type computerUseApp struct {
	ID, Name, ExecutablePath string
}

func (a *desktop) computerUseRequest(s *computerUseState, method string, args []any, result any, done func(error)) {
	a.optionalDispatchOwned(a.client, "remote", "invoke", optionalEnvelope("cuaAccess", method, args), func(raw json.RawMessage, err error) {
		if a.computerUse != s || s.generation != a.workspaceGeneration {
			return
		}
		if err == nil {
			if result == nil {
				err = optionalRemoteFailure(raw)
			} else {
				err = optionalDecode(raw, result)
			}
		}
		done(err)
	})
}

func (a *desktop) refreshComputerUse(revision int64) *computerUseState {
	s := &computerUseState{generation: a.workspaceGeneration, revision: revision}
	a.computerUse = s
	for _, query := range []struct {
		method string
		value  any
	}{
		{"applications", &s.apps},
		{"systemInputConfiguration", &s.input},
		{"previewAvailable", &s.preview},
		{"animationsAvailable", &s.animations},
		{"systemStatus", &s.system},
	} {
		s.loading++
		a.computerUseRequest(s, query.method, nil, query.value, func(err error) {
			s.loading--
			if err != nil {
				s.errors = append(s.errors, err.Error())
			}
		})
	}
	return s
}

// Both controls write through the same versioned settings form as the official
// client. Never turn an absent field into a writable default or save unrelated edits.
func (a *desktop) computerUseSwitch(c *ui.Context, entry settingsNamespaceView, key, label string, invert, disabled bool) {
	var values map[string]any
	_ = json.Unmarshal(entry.Value, &values)
	value, served := values[key].(bool)
	if key == "blockSystemInput" {
		s := a.computerUse
		if s == nil || s.input == nil || s.input.Blocked == nil {
			return
		}
		value = *s.input.Blocked
		disabled = disabled || !s.input.Writable
	}
	disabled = disabled || !served || a.generalSwitchDisabled(entry.NS) || len(a.settings.edits[entry.NS]) != 0
	on := served && value != invert
	if ui.Switch(c.Key("cua-"+key), &on).Label(label).Disabled(disabled).Changed() && !disabled {
		a.stageSetting(entry.NS, key, on != invert)
		a.saveSettingsNamespace(entry)
	}
}

func (a *desktop) computerUseEnableSwitch(c *ui.Context, entry settingsNamespaceView) {
	a.computerUseSwitch(c, entry, "enabled", localizedText(c, "启用自动电脑操作", "Enable computer use"), false, false)
}

func (a *desktop) settingsComputerUse(c *ui.Context) {
	if !a.settingsLoadState(c) {
		return
	}
	entry, ok := a.settingsNamespace("ui-cua")
	if !ok {
		settingsPageNote(c, "dsh-cua", settingsPageUnavailableText)
		return
	}
	if !a.settings.writable {
		settingsPageNote(c, "dsh-cua", settingsPageReadOnlyText)
	}
	settingsPageForm(c, entry.NS, func() {
		settingsDesktopRow(c, "enable", localizedText(c, "启用自动电脑操作", "Enable computer use"),
			localizedText(c, "智能体只能操作你授权的应用。你可以随时在对话中点击停止。", "Only approved apps can be controlled. Use Stop in the conversation at any time."),
			func() { a.computerUseEnableSwitch(c, entry) })
		// Wait for a confirmed enable before contacting the native helper.
		var applied struct{ Enabled bool }
		if json.Unmarshal(entry.Value, &applied) != nil || !applied.Enabled {
			a.computerUse = nil
			return
		}
		s := a.computerUse
		if s == nil || s.generation != a.workspaceGeneration || s.revision != entry.Revision {
			s = a.refreshComputerUse(entry.Revision)
		}
		busy := s.changing || a.settings.saving[entry.NS]
		refreshing := busy || s.loading > 0
		status := localizedText(c, "正在检查桌面状态…", "Checking desktop…")
		if s.system != nil && s.system.Platform == "windows" {
			switch {
			case s.system.SessionLocked == nil:
				status = localizedText(c, "无法检测到可用桌面。请登录 Windows 后重试。", "No desktop detected. Sign in to Windows and retry.")
			case *s.system.SessionLocked:
				status = localizedText(c, "桌面已锁定，请解锁后重试。", "Unlock your desktop and retry.")
			case !s.system.CaptureAvailable:
				status = localizedText(c, "窗口截图不可用。请检查系统版本和显卡驱动。", "Window capture unavailable. Check Windows and graphics drivers.")
			case !s.system.Elevated:
				status = localizedText(c, "桌面已解锁，窗口截图可用。可能无法操作以管理员身份运行的应用。", "Desktop unlocked. Window capture available. Elevated apps may be inaccessible.")
			default:
				status = localizedText(c, "桌面已解锁，窗口截图可用。", "Desktop unlocked. Window capture available.")
			}
		} else if s.loading == 0 {
			status = localizedText(c, "无法确认桌面状态，请检查辅助程序后重试。", "Cannot check desktop status. Check the helper and retry.")
		}
		settingsDesktopRow(c, "status", localizedText(c, "Windows 桌面", "Windows desktop"), status, func() {
			if actionCardOutlineButton(c, localizedText(c, "刷新状态", "Refresh"), refreshing).Clicked() && !refreshing {
				a.refreshComputerUse(entry.Revision)
			}
		})
		for _, preference := range []struct {
			key, title, description string
			show                    bool
		}{
			{"blockSystemInput", localizedText(c, "允许请求使用系统鼠标和键盘", "Allow requests to use the mouse and keyboard"), localizedText(c, "开启后，每次会话仍需你手动确认才能接管鼠标和键盘。", "Each session still requires your approval before taking control."), s.input != nil && s.input.Blocked != nil},
			{"blockPreview", localizedText(c, "显示实时预览", "Show live preview"), localizedText(c, "在对话中实时显示智能体正在操作的应用窗口。", "Preview the window being operated in this conversation."), s.preview && computerPreviewSupported},
			{"blockAnimations", localizedText(c, "显示操作动画", "Show animations"), localizedText(c, "在目标应用上显示操作动画。", "Show actions on the target app."), s.animations},
		} {
			if preference.show {
				settingsDesktopRow(c, preference.key, preference.title, preference.description, func() {
					a.computerUseSwitch(c, entry, preference.key, preference.title, true, busy)
				})
			}
		}
		a.computerUseApplications(c, s, busy)
		if len(s.errors) > 0 {
			appText(c, strings.Join(s.errors, "\n")).Selectable().FillWidth().FontSize(12).FixedLineHeight(18).TextColor(c.Theme().Danger)
		}
	})
}

func (a *desktop) computerUseApplications(c *ui.Context, s *computerUseState, busy bool) {
	ui.Column(c).FillWidth().Padding(16, 0, 4).Gap(6).Children(func() {
		appText(c, localizedText(c, "已保存的应用权限", "Saved app permissions")).FontSize(14).FontWeight(500).FixedLineHeight(22)
		switch {
		case s.apps == nil && s.loading > 0:
			small(c, localizedText(c, "正在读取权限…", "Loading permissions…"))
		case s.apps == nil:
			small(c, localizedText(c, "无法读取权限，请刷新状态。", "Could not load permissions. Refresh to retry."))
		case !s.apps.PersistentAvailable:
			small(c, localizedText(c, "当前环境只能在会话中授权。", "Only session approvals are available."))
		case len(s.apps.AllowedApps)+len(s.apps.BlockedApps) == 0:
			small(c, localizedText(c, "暂无已保存的应用权限。首次访问时会在对话中询问。", "No saved permissions. You will be asked in the conversation on first access.")).FillWidth()
		}
		if s.notice != "" {
			small(c, s.notice).FillWidth()
		}
	})
	if s.apps == nil {
		return
	}
	for _, group := range []struct {
		method, label string
		apps          []computerUseApp
	}{
		{"revoke", localizedText(c, "始终允许", "Always allowed"), s.apps.AllowedApps},
		{"retryApproval", localizedText(c, "始终拒绝", "Always denied"), s.apps.BlockedApps},
	} {
		for _, app := range group.apps {
			if app.ID == "" {
				continue
			}
			name := app.Name
			if name == "" {
				name = app.ID
			}
			settingsDesktopRow(c, group.method+"/"+app.ID, name+" · "+group.label, app.ExecutablePath, func() {
				button := actionCardOutlineButton(c, localizedText(c, "再次询问", "Ask again"), busy).Label(localizedText(c, "再次询问 ", "Ask again for ") + name)
				if button.Clicked() && !busy {
					s.changing = true
					notice := localizedText(c, "下次访问 "+name+" 时会重新询问。", "You will be asked again for "+name+".")
					a.computerUseRequest(s, group.method, []any{app.ID}, nil, func(err error) {
						s.changing = false
						if err != nil {
							s.errors = []string{err.Error()}
							return
						}
						a.refreshComputerUse(s.revision).notice = notice
					})
				}
			})
		}
	}
}
