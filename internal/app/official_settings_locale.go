package app

import (
	"regexp"
	"strings"

	"github.com/egoist/mygo/ui"
)

const (
	settingsGeneralLocale    = "dsh-client-ui-settings-general"
	settingsThemeLocale      = "dsh-client-ui-theme"
	settingsPermissionLocale = "dsh-client-ui-permission-presets"
)

func settingsSectionName(c *ui.Context, id string) string {
	switch id {
	case "general":
		return officialTextFrom(c, settingsGeneralLocale, "通用设置") // general.nav
	case "models":
		// ui-settings-models/lib/client.js: nav is Models, model is Model.
		if c != nil && officialLanguageID(c.Locale()) == "en" {
			return "Models"
		}
		return "模型"
	case "plugins":
		// ui-plugin-manager locales.ts:11 settingsEntry zh 插件管理 / :315 en Plugins.
		if c != nil && officialLanguageID(c.Locale()) == "en" {
			return "Plugins"
		}
		return "插件管理"
	case "plugin-inventory":
		// ui-settings-plugins (0.2.2) owns this section: nav and title are both
		// 内置插件; the read-only inventory tab inside is 插件列表.
		return officialTextFrom(c, "dsh-client-ui-settings-plugins", "内置插件")
	case "all-settings":
		if c != nil && officialLanguageID(c.Locale()) == "en" {
			return "All settings"
		}
		return "全部设置"
	case "agent-presets":
		return officialTextFrom(c, "dsh-client-ui-agent-preset", "Agent 预设") // nav
	case "account":
		return officialTextFrom(c, "dsh-client-ui-settings-account", "账号与余额") // nav
	// The official plugin pages: each package names its page in `title`
	// (ui-settings-shell/locales.ts:32, ui-settings-agent-loop/locales.ts:29,
	// ui-settings-subagent/locales.ts:72, ui-settings-web-search/locales.ts:70).
	case "shell":
		return officialTextFrom(c, "dsh-client-ui-settings-shell", "终端")
	case "ui-cua":
		return localizedText(c, "自动电脑操作", "Computer use")
	case "agent-loop":
		return officialTextFrom(c, "dsh-client-ui-settings-agent-loop", "Agent 循环")
	case "subagent":
		return officialTextFrom(c, "dsh-client-ui-settings-subagent", "子智能体")
	case "web-search":
		return officialTextFrom(c, "dsh-client-ui-settings-web-search", "网页搜索与获取")
	default:
		return id
	}
}

// settingsPageText takes static settings chrome, never names or SDK messages.
func settingsPageText(c *ui.Context, zh string) string {
	switch zh {
	case "返回应用", "关闭":
		return officialTextFrom(c, settingsGeneralLocale, "关闭") // close
	case "搜索设置", "搜索":
		return officialTextFrom(c, "dsh-client-locale", "搜索") // common.search
	case "设置", "打开配置文件", "无法打开配置文件", "通用设置":
		return officialTextFrom(c, settingsGeneralLocale, zh)
	case "外观", "跟随系统", "深色", "浅色":
		return officialTextFrom(c, settingsThemeLocale, zh) // appearance.*
	case "加载中…":
		return officialTextFrom(c, "dsh-client-locale", zh) // common.loading
	default:
		return zh
	}
}

func settingsPreferenceOwner(ns string) string {
	switch ns {
	case "permission":
		return settingsPermissionLocale
	case "ui-chat", "ui-conversation":
		return "dsh-client-" + ns
	default:
		return ""
	}
}

func settingsPreferenceChoiceText(c *ui.Context, owner, key, zh string) string {
	// ui-conversation uses different copy for these labels in the composer.
	// Only the settings.enter.queue/steer message keys belong in this row.
	if owner == "dsh-client-ui-conversation" && key == "busyEnter" && c != nil && officialLanguageID(c.Locale()) == "en" {
		switch zh {
		case "排队发送":
			return "Queue"
		case "插话发送":
			return "Steer"
		}
	}
	return officialTextFrom(c, owner, zh)
}

var settingsPresetKebab = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// displayPermissionPreset mirrors ui-permission-presets presentation.js. The
// default in Settings is displayed without a translator; the composer localizes.
func displayPermissionPreset(c *ui.Context, value, name string, localized bool) string {
	var zh, en string
	switch value {
	case "read-only":
		zh, en = "仅可查看", "Read Only"
	case "workspace-write":
		zh, en = "工作区内修改", "Workspace Write"
	case "danger-full-access":
		zh, en = "完全权限", "Full access"
	}
	if en != "" && (name == value || name == en) {
		if localized && (c == nil || officialLanguageID(c.Locale()) != "en") {
			return zh
		}
		return en
	}
	if !settingsPresetKebab.MatchString(name) {
		return name
	}
	words := strings.Split(name, "-")
	for i, word := range words {
		words[i] = strings.ToUpper(word[:1]) + word[1:]
	}
	return strings.Join(words, " ")
}
