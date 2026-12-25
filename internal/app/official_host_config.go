package app

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type hostConfigTab struct{ id, zh, en, icon string }

// Static host source: hw mounts _k, hk, Hk, Nk, gk, xk respectively.
// Native actions below use this application's SDK and owned state, not Tauri IPC.
var hostConfigTabs = [...]hostConfigTab{
	{"application", "应用", "Application", "settings-nav"},
	{"appearance", "外观", "Appearance", "settings-nav"},
	{"profiles", "档案", "Profiles", "settings-nav"},
	{"plugins", "插件", "Plugins", "plugins-nav"},
	{"harness", "核心", "Harness", "settings-nav"},
	{"dataDir", "数据", "Data Directory", "folder-open"},
}

func hostConfigText(c *ui.Context, text string) string {
	if officialLanguageID(c.Locale()) == "en" {
		for _, tab := range hostConfigTabs {
			if tab.zh == text {
				return tab.en
			}
		}
		if translated := map[string]string{
			"运行配置": "Running", "关闭": "Close", "重启当前核心": "Restart Current Harness",
			"在文件管理器中显示": "Show in File Manager", "查看档案 YAML": "View Profile YAML",
			"管理 Agent 预设": "Manage Agent Presets", "打开核心目录": "Show Harness Directory",
			"当前档案": "Current Profile", "档案目录": "Profile Directory", "配置文件": "Configuration File",
			"核心版本": "Harness Version", "运行时目录": "Runtime Directory", "连接状态": "Connection Status",
			"数据目录": "Data Directory", "本机显示偏好": "Local Display Preferences",
		}[text]; translated != "" {
			return translated
		}
	}
	return officialText(c, text)
}

func (a *desktop) runtimeConfigView(c *ui.Context) {
	if a.runtimeConfigTab == "" {
		a.runtimeConfigTab = "application"
	}
	viewportWidth, viewportHeight := c.Size()
	if root := c.Root().Bounds(); root.W > 0 && root.H > 0 {
		viewportWidth, viewportHeight = root.W, root.H
	}
	height := min(float32(720), max(float32(0), viewportHeight-96))
	open := a.panel == "runtime-config"
	pageDialogBase(c.Key("host-runtime-config-dialog"), &open, func(backdrop, panel ui.Element) {
		backdrop.Background(ui.RGBA(0, 0, 0, .4))
		panel.Column().Width(840).MaxWidth(max(float32(0), viewportWidth-48)).Height(height).Radius(12).
			Background(c.Theme().Surface).Border(1, c.Theme().Border).Clip().Label(hostConfigText(c, "运行配置")).Children(func() {
			ui.Row(c).Height(56).FillWidth().Padding(0, 20).AlignItems(ui.Center).Gap(12).Children(func() {
				appText(c, hostConfigText(c, "运行配置")).FontSize(18).FontWeight(500).Grow(1)
				if iconButton(c, "close-outline-regular", hostConfigText(c, "关闭")).Clicked() {
					a.panel = ""
				}
			})
			horizontalRule(c)
			ui.Row(c).Fill().MinHeight(0).Children(func() {
				ui.Column(c).Width(164).Shrink(0).Padding(9, 16).Gap(1).Background(railChromeBackground).Children(func() {
					for _, tab := range hostConfigTabs {
						selected := a.runtimeConfigTab == tab.id
						button := ui.ButtonBase(c.Key("runtime-config/"+tab.id)).Row().Height(40).FillWidth().Padding(0, 12).Gap(8).Radius(8).
							Label(hostConfigText(c, tab.zh)).Justify(ui.Start).Cursor(ui.CursorPointer).Role(ui.RoleToggleButton).Checked(selected)
						if selected {
							button.Background(activeRow)
						} else if button.Hovered() {
							button.Background(c.Theme().SurfaceHover)
						}
						button.Children(func() { glyph(c, tab.icon, 16); appText(c, hostConfigText(c, tab.zh)).FontSize(13).FixedLineHeight(20) })
						if button.Clicked() {
							a.runtimeConfigTab = tab.id
						}
					}
				})
				ui.Scroll(c).Grow(1).MinWidth(0).FillHeight().Children(func() {
					ui.Column(c).FillWidth().Padding(24, 28).Gap(18).Children(func() { a.runtimeConfigPanel(c) })
				})
			})
		})
	})
	if !open {
		a.panel = ""
	}
}

func (a *desktop) runtimeConfigPanel(c *ui.Context) {
	for _, tab := range hostConfigTabs {
		if tab.id == a.runtimeConfigTab {
			appText(c, hostConfigText(c, tab.zh)).FontSize(22).FontWeight(500)
			break
		}
	}
	switch a.runtimeConfigTab {
	case "application":
		hostSettingRow(c, hostConfigText(c, "连接状态"), a.connectionDescription(), nil)
		if entry, ok := a.settingsNamespace("locale"); ok {
			hostSettingRow(c, hostConfigText(c, "界面语言"), "", func() { a.settingsLanguageRow(c, entry) })
		}
		hostSettingRow(c, hostConfigText(c, "当前核心"), "", func() {
			if ui.Button(c, hostConfigText(c, "重启核心")).Height(32).Clicked() {
				a.restartHostRuntime()
			}
		})
		a.hostApplicationSettingsView(c)
	case "appearance":
		a.settingsGeneral(c)
		a.hostDisplaySettingsView(c)
		a.hostConfigValue(c, "本机显示偏好", a.preferencesPath())
	case "profiles":
		profile := a.nativeHostProfilePath()
		a.hostConfigValue(c, "当前档案", "native-desktop")
		a.hostConfigValue(c, "档案目录", filepath.Dir(profile))
		a.hostConfigValue(c, "配置文件", profile)
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			if ui.Button(c, hostConfigText(c, "在文件管理器中显示")).Height(32).Clicked() {
				a.revealHostPath(filepath.Dir(profile))
			}
			if ui.Button(c, hostConfigText(c, "查看档案 YAML")).Height(32).Clicked() {
				a.openFilePreview(profile)
			}
		})
		if ui.Button(c, hostConfigText(c, "管理 Agent 预设")).Height(32).Clicked() {
			a.panel = "settings"
			a.settings.active = "agent-presets"
		}
	case "plugins":
		a.pluginsInventoryView(c)
	case "harness":
		version, err := readHostCoreVersion(a.runtimeDir)
		if err != nil {
			appText(c, "无法读取核心版本："+err.Error()).TextColor(c.Theme().Danger).FillWidth().Selectable()
		} else {
			a.hostConfigValue(c, "核心版本", version)
		}
		a.hostConfigValue(c, "运行时目录", a.runtimeDir)
		a.hostConfigValue(c, "Node.js", a.node)
		if ui.Button(c, hostConfigText(c, "打开核心目录")).Height(32).Clicked() {
			a.revealHostPath(a.runtimeDir)
		}
		if ui.Button(c, hostConfigText(c, "重启当前核心")).Height(32).Clicked() {
			a.restartHostRuntime()
		}
	case "dataDir":
		a.hostConfigValue(c, "数据目录", a.stateDir)
		if ui.Button(c, hostConfigText(c, "在文件管理器中显示")).Height(32).Clicked() {
			a.revealHostPath(a.stateDir)
		}
	}
	if a.notice != "" {
		appText(c, a.notice).FontSize(13).TextColor(c.Theme().Warning).FillWidth().Selectable()
	}
	if a.settings.error != "" {
		appText(c, a.settings.error).FontSize(13).TextColor(c.Theme().Danger).FillWidth().Selectable()
	}
}

// hostSettingRow draws one settings row the way the official settings pages do
// (DeveloperToolsRow / DesktopChannelRow): 16px vertical padding, a 14px title,
// an optional 12px description underneath, the control on the right with a 24px
// gap, and a hairline after the row. Callers pass nil for a row that is just a
// label and a value.
func hostSettingRow(c *ui.Context, title, description string, control func()) {
	ui.Row(c).FillWidth().Padding(16, 0).Gap(24).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
			appText(c, title).FontSize(14).LineHeight(22.0 / 14.0)
			if description != "" {
				small(c, description).FontSize(12).LineHeight(18.0 / 12.0).TextColor(c.Theme().TextMuted)
			}
		})
		if control != nil {
			control()
		}
	})
	horizontalRule(c)
}

func (a *desktop) hostConfigValue(c *ui.Context, name, value string) {
	ui.Column(c).FillWidth().Gap(6).Children(func() {
		small(c, hostConfigText(c, name)).FontSize(12)
		appText(c, value).FontSize(14).Selectable().FillWidth()
	})
}

func (a *desktop) nativeHostProfilePath() string {
	return filepath.Join(a.workspaceAdminHome(a.project.Path), "profiles", "native-desktop", "cordis.patch.yml")
}

func readHostCoreVersion(root string) (string, error) {
	if strings.TrimSpace(root) == "" {
		return "", fmt.Errorf("未配置运行时目录")
	}
	data, err := os.ReadFile(filepath.Join(root, "node_modules", "@deepseek-ai", "dsh", "package.json"))
	if err != nil {
		return "", err
	}
	var pkg struct {
		Version string `json:"version"`
	}
	if err = json.Unmarshal(data, &pkg); err != nil {
		return "", err
	}
	if strings.TrimSpace(pkg.Version) == "" {
		return "", fmt.Errorf("核心 package.json 缺少版本")
	}
	return pkg.Version, nil
}

func (a *desktop) revealHostPath(path string) {
	if strings.TrimSpace(path) == "" {
		a.notice = "尚未配置目录。"
		return
	}
	if _, err := os.Stat(path); err != nil {
		a.notice = "无法打开目录：" + err.Error()
		return
	}
	mygo.Shell.ShowItemInFolder(path)
}

func (a *desktop) hostRuntimeRestartBlocked() string {
	if a.project.Path == "" {
		return "请先打开工作区。"
	}
	if a.connecting || a.opening {
		return "正在连接或打开会话，请完成后再重启。"
	}
	for _, busy := range a.running {
		if busy {
			return "仍有任务正在运行；请等待完成后再重启核心。"
		}
	}
	for _, busy := range a.sending {
		if busy {
			return "消息正在发送，请稍后再重启核心。"
		}
	}
	if len(a.pending) > 0 {
		return "请先处理待确认的交互，再重启核心。"
	}
	return ""
}

func (a *desktop) restartHostRuntime() {
	if !a.flushDraft() {
		return
	}
	if reason := a.hostRuntimeRestartBlocked(); reason != "" {
		a.notice = reason
		return
	}
	path, client := a.project.Path, a.client
	if runtime := a.runtimes[path]; client == nil && runtime != nil {
		client = runtime.client
	}
	if client == nil {
		a.reconnect()
		return
	}
	// Remove ownership before Close so the old follower cannot reset a new client.
	for _, runtime := range a.runtimes {
		if runtime != nil && runtime.client == client {
			a.detachProjectRuntime(runtime)
			break
		}
	}
	a.client = nil
	a.draftSession = nil
	a.detachAdministration(client)
	a.connecting = true
	go func() {
		err := client.Close()
		a.window.Update(func() {
			if a.project.Path != path || a.client != nil {
				return
			}
			a.connecting = false
			a.reconnect()
			if err != nil {
				a.notice = "旧核心关闭时报告错误，正在重新连接：" + err.Error()
			}
		})
	}()
}
