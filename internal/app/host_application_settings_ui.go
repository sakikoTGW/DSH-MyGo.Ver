package app

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
)

type hostApplicationSettingsUIState struct {
	stateDir                 string
	config                   HostApplicationConfig
	port, proxy, heap, error string
	loaded, saved            bool
}

func hostApplicationUIText(c *ui.Context, zh, en string) string {
	return localizedText(c, zh, en)
}

func (state *hostApplicationSettingsUIState) reload(stateDir string) {
	state.stateDir, state.saved = stateDir, false
	config, err := loadHostApplicationConfig(stateDir)
	if err != nil {
		state.loaded, state.error = false, err.Error()
		return
	}
	state.config, state.loaded, state.error = config, true, ""
	state.port, state.proxy = strconv.Itoa(config.Port), config.ProxyURL
	state.heap = ""
	if config.HeapMB != 0 {
		state.heap = strconv.Itoa(config.HeapMB)
	}
}

func (state *hostApplicationSettingsUIState) edited() { state.error, state.saved = "", false }

func (state *hostApplicationSettingsUIState) persist(config HostApplicationConfig) bool {
	state.saved = false
	if err := saveHostApplicationConfig(state.stateDir, config); err != nil {
		state.error = err.Error()
		return false
	}
	readBack, err := loadHostApplicationConfig(state.stateDir)
	if err != nil {
		state.loaded, state.error = false, err.Error()
		return false
	}
	state.config, state.loaded, state.error, state.saved = readBack, true, "", true
	return true
}

// This editor owns only configuration persistence. Runtime application remains
// separate, so the UI never presents the saved port as an active service URL.
// Rows use the official settings row metrics (16px vertical padding, 14px title,
// 12px description, control on the right).
func (a *desktop) hostApplicationSettingsView(c *ui.Context) {
	form := ui.Column(c.Key("host-application-settings")).FillWidth().Gap(0)
	state := ui.Local(form, "configuration", func() hostApplicationSettingsUIState {
		var initial hostApplicationSettingsUIState
		initial.reload(a.stateDir)
		return initial
	})
	if state.stateDir != a.stateDir {
		state.reload(a.stateDir)
	}
	text := func(zh, en string) string { return hostApplicationUIText(c, zh, en) }
	form.Children(func() {
		if state.loaded {
			hostApplicationInputRow(c.Key("port"), text("服务端口", "Port"),
				text("仅保存为配置；当前 stdio bridge 未提供 HTTP listener。", "Configuration only: the current stdio bridge has no HTTP listener."),
				&state.port, text("保存服务端口", "Save port"), "3080", state.edited, func() {
					state.edited()
					value, err := strconv.Atoi(strings.TrimSpace(state.port))
					if err != nil {
						state.error = text("服务端口必须是 1–65535 的整数。", "Port must be an integer between 1 and 65535.")
						return
					}
					next := state.config
					next.Port = value
					if state.persist(next) {
						state.port = strconv.Itoa(state.config.Port)
					}
				})
			hostApplicationInputRow(c.Key("proxy"), text("代理地址", "Proxy URL"),
				text("仅接受 HTTP/HTTPS。新建 DSH 核心时生效；已运行的核心需要重启。", "HTTP/HTTPS only. Applies to newly started DSH runtimes; restart running runtimes to use it."),
				&state.proxy, text("保存代理地址", "Save proxy URL"), "http://127.0.0.1:7897", state.edited, func() {
					state.edited()
					next := state.config
					next.ProxyURL = state.proxy
					if state.persist(next) {
						state.proxy = state.config.ProxyURL
					}
				})
			hostApplicationInputRow(c.Key("heap"), text("服务内存上限", "Service memory limit"),
				text("单位 MB；留空或 0 为自动。新建 DSH 核心时作为 Node.js 堆上限生效；已运行核心需重启。", "MB; blank or 0 means Auto. Sets Node.js heap size for new DSH runtimes; restart running runtimes to apply."),
				&state.heap, text("保存服务内存上限", "Save service memory limit"), text("自动", "Auto"), state.edited, func() {
					state.edited()
					value := 0
					if raw := strings.TrimSpace(state.heap); raw != "" {
						var err error
						value, err = strconv.Atoi(raw)
						if err != nil {
							state.error = text("内存上限必须留空、为 0，或为 1024–32768 MB 的整数。", "Memory limit must be blank, 0, or an integer between 1024 and 32768 MB.")
							return
						}
					}
					next := state.config
					next.HeapMB = value
					if state.persist(next) {
						state.heap = ""
						if state.config.HeapMB != 0 {
							state.heap = strconv.Itoa(state.config.HeapMB)
						}
					}
				})
			previousCLI := state.config.CLIEnabled
			hostApplicationSwitchRow(c.Key("cli"), text("启用 dsh 命令", "Enable dsh command"),
				text("仅保存本机偏好。", "Saves a local preference only."), &state.config.CLIEnabled, func() {
					state.edited()
					if !state.persist(state.config) {
						state.config.CLIEnabled = previousCLI
					}
				})
			previousUpdate := state.config.AutoUpdate
			hostApplicationSwitchRow(c.Key("auto-update"), text("自动更新", "Automatic updates"),
				text("仅保存本机偏好。", "Saves a local preference only."), &state.config.AutoUpdate, func() {
					state.edited()
					if !state.persist(state.config) {
						state.config.AutoUpdate = previousUpdate
					}
				})
		}
		if state.error != "" {
			appText(c, state.error).FontSize(12).TextColor(c.Theme().Danger).FillWidth().Selectable()
		}
		if state.saved {
			appText(c, text("已保存", "Saved")).FontSize(12).TextColor(c.Theme().TextMuted).FillWidth()
		}
		hostSettingRow(c, text("配置", "Configuration"), "", func() {
			if ui.Button(c, text("重新加载配置", "Reload configuration")).Height(32).Clicked() {
				state.reload(a.stateDir)
			}
		})
	})
}

// hostApplicationInputRow is one settings row whose control is a text field and
// its save button.
func hostApplicationInputRow(c *ui.Context, label, description string, value *string, saveLabel, placeholder string, edited, save func()) {
	hostSettingRow(c, label, description, func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			if ui.TextInput(c, value).Label(label).Placeholder(placeholder).Height(34).Width(180).MaxLength(2048).Changed() {
				edited()
			}
			if ui.Button(c, hostApplicationUIText(c, "保存", "Save")).Label(saveLabel).Height(34).Clicked() {
				save()
			}
		})
	})
}

// hostApplicationSwitchRow is one settings row whose control is a switch.
func hostApplicationSwitchRow(c *ui.Context, label, description string, value *bool, changed func()) {
	hostSettingRow(c, label, description, func() {
		if ui.Switch(c, value).Label(label).Changed() {
			changed()
		}
	})
}
