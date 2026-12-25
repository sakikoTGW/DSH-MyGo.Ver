// Package mygoui contributes the default DSH-MyGo interface. Settings sections
// and commands are registered here; page bodies still use the host adapter while
// they are migrated into this package.
package mygoui

import (
	"github.com/egoist/mygo/ui"

	"dsh-mygo/internal/plugins/shared/slots"
)

// ID is the surface identity published in mygo.plugin.json.
const ID = "com.dsh.mygo.ui.mygo-ui"

func init() { Register() }

// Register installs the default surface's contributions for one lifetime.
func Register() func() {
	dispose := []func(){registerCommands()}
	for _, section := range []slots.SettingsSection{
		// Orders are the official settings.section registrations:
		// account -10 (ui-settings-account index.ts:327), general 0
		// (ui-settings-general apply spec), models 10 (ui-settings-models
		// index.ts:146), 插件管理 15 (ui-plugin-manager index.ts:176-180),
		// Agent 预设 20 (ui-agent-preset index.ts:284-286).
		{ID: "account", Icon: "account-nav", Title: "账号与余额", Order: -10, AccountOnly: true, Render: builtin("account")},
		{ID: "general", Icon: "settings-nav", Title: "通用设置", Order: 0, Render: builtin("general")},
		{ID: "models", Icon: "models", Title: "模型", Order: 10, Render: builtin("models")},
		// 插件管理: selecting the row leaves settings and opens the plugin manager
		// page, exactly as the official section registration does.
		{ID: "plugins", Icon: "plugins-nav", Title: "插件管理", Order: 15, OpensPanel: "plugins", Render: builtin("plugin-inventory")},
		{ID: "agent-presets", Icon: "agent", Title: "Agent 预设", Order: 20, Render: builtin("agent-presets")},
		// 内置插件: the plugin manager's read-only inventory tab keeps its own
		// settings destination (ui-settings-plugins 内置插件 nav, between Agent
		// 预设 and the plugin pages).
		{ID: "plugin-inventory", Icon: "plugin", Title: "内置插件", Order: 25, Render: builtin("plugin-inventory")},
		// Plugin settings pages are `plugins.item` rows on the plugin
		// manager page (subagent index.ts:85-92, web-search:73, agent-loop:48,
		// shell:51); they are not settings navigation entries.
		{ID: "subagent", Icon: "plugin-artwork-subagent", Title: "子智能体", Order: 31, DialogHidden: true, Render: builtin("subagent")},
		{ID: "web-search", Icon: "search", Title: "网页搜索与获取", Order: 32, DialogHidden: true, Render: builtin("web-search")},
		{ID: "agent-loop", Icon: "gauge-outline-regular", Title: "Agent 循环", Order: 33, DialogHidden: true, Render: builtin("agent-loop")},
		{ID: "shell", Icon: "terminal", Title: "终端", Order: 34, DialogHidden: true, Render: builtin("shell")},
		{ID: "ui-cua", Icon: "plugin", Title: "自动电脑操作", Order: 35, DialogHidden: true, Render: builtin("ui-cua")},
		{ID: "all-settings", Icon: "settings-nav", Title: "全部设置", Order: 40, DialogHidden: true, Render: builtin("all-settings")},
	} {
		section.Owner = ID
		dispose = append(dispose, slots.RegisterSettingsSection(section))
	}
	return func() {
		for i := len(dispose) - 1; i >= 0; i-- {
			dispose[i]()
		}
	}
}

// builtin bridges a registered built-in section to the host renderer while the
// page bodies still live beside the shell.
func builtin(id string) func(c *ui.Context, host slots.SettingsSectionHost) {
	return func(c *ui.Context, host slots.SettingsSectionHost) {
		host.HostRenderBuiltinSection(c, id)
	}
}
