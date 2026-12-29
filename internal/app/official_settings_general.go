package app

import (
	"encoding/json"

	"github.com/egoist/mygo/ui"
)

type settingsGeneralChoice struct {
	value string
	label string
}

// generalPreferenceValue uses the effective setting or a staged value without
// converting missing values into visible "<nil>" text or a durable empty string.
func (a *desktop) generalPreferenceValue(entry settingsNamespaceView, key, fallback string) string {
	var effective map[string]any
	_ = json.Unmarshal(entry.Value, &effective)
	value, _ := effective[key].(string)
	if draft := a.settings.drafts[entry.NS]; draft != nil {
		if staged, ok := draft[key].(string); ok {
			value = staged
		}
	}
	if value == "" {
		return fallback
	}
	return value
}

// General selection is an immediate settings mutation. Resolve the namespace
// again at the click boundary so its revision is the latest committed snapshot.
func (a *desktop) saveGeneralPreference(ns, key, value string) {
	if value == "" || !a.settings.writable || a.settings.saving[ns] {
		return
	}
	if ns == "permission" && key == "defaultPreset" && value == "danger-full-access" {
		a.confirmPermissionChange(value, true, func() { a.commitGeneralPreference(ns, key, value) })
		return
	}
	a.commitGeneralPreference(ns, key, value)
}

func (a *desktop) commitGeneralPreference(ns, key, value string) {
	if value == "" || !a.settings.writable || a.settings.saving[ns] {
		return
	}
	entry, ok := a.settingsNamespace(ns)
	if !ok {
		return
	}
	if a.settings.drafts == nil {
		a.settings.drafts = map[string]map[string]any{}
	}
	if a.settings.edits == nil {
		a.settings.edits = map[string]map[string]settingsPathOp{}
	}
	a.stageSetting(ns, key, value)
	// saveGeneralPreference confirmed the permission before staging it.
	a.commitSettingsNamespace(entry)
}

// Match the official PreferenceRow: 14/22 title, 12/18 description,
// 16px vertical padding, a bottom rule, and a borderless 180x36 selector.
// PreferenceRow.module.css:3-9 uses a 0.5px rule; the section stacks rows
// without a gap, so a full-pixel rule would accumulate a vertical offset.
func (a *desktop) settingsGeneralPreferenceRow(c *ui.Context, entry settingsNamespaceView, key, title, description, value string, choices []settingsGeneralChoice) {
	owner := settingsPreferenceOwner(entry.NS)
	title = officialTextFrom(c, owner, title)
	description = officialTextFrom(c, owner, description)
	unavailable := officialTextFrom(c, settingsPermissionLocale, "不可用")
	options := make([]settingsGeneralChoice, 0, len(choices))
	labels := make([]string, 0, len(choices))
	selected := unavailable
	for _, choice := range choices {
		if choice.value == "" || choice.label == "" {
			continue
		}
		if entry.NS == "ui-chat" || entry.NS == "ui-conversation" {
			choice.label = settingsPreferenceChoiceText(c, owner, key, choice.label)
		}
		options = append(options, choice)
		labels = append(labels, choice.label)
		if choice.value == value {
			selected = choice.label
		}
	}
	ui.Row(c.Key("general-"+entry.NS+"-"+key)).FillWidth().Padding(16, 0).Gap(8).AlignItems(ui.Center).BorderWidth(0, 0, .5, 0).BorderColor(c.Theme().Border).Children(func() {
		var heading ui.Element
		ui.Column(c).Grow(1).MinWidth(0).Gap(4).Padding(0, 48, 0, 0).Children(func() {
			heading = appText(c, title).FontSize(14).FixedLineHeight(22).FillWidth()
			if description != "" {
				small(c, description).FontSize(12).FixedLineHeight(18).FillWidth()
			}
		})
		if len(labels) == 0 {
			label := unavailable
			if entry.NS == "permission" && a.settings.permissionsLoading {
				label = officialTextFrom(c, settingsPermissionLocale, "加载中")
			}
			ui.Button(c, label).Label(title).LabelledBy(heading).Width(180).Height(36).BorderWidth(0).Disabled(true)
			return
		}
		selector := ui.Select(c, &selected, labels).Label(title).LabelledBy(heading).MinWidth(90).Height(36).Shrink(0).Padding(0, 14).Radius(12).BorderWidth(0).Background(surfaceSelector(c.Theme().Dark)).Disabled(!a.settings.writable || !a.settingsNamespaceServed(entry.NS) || a.settings.saving[entry.NS])
		if selector.Changed() {
			for _, option := range options {
				if option.label == selected {
					a.saveGeneralPreference(entry.NS, key, option.value)
					break
				}
			}
		}
	})
}

// generalPreferenceBool reads a staged or effective boolean setting.
func (a *desktop) generalPreferenceBool(entry settingsNamespaceView, key string, fallback bool) bool {
	var effective map[string]any
	_ = json.Unmarshal(entry.Value, &effective)
	value, ok := effective[key].(bool)
	if draft := a.settings.drafts[entry.NS]; draft != nil && !a.settings.saveFailed[entry.NS] {
		if staged, exists := draft[key].(bool); exists {
			value, ok = staged, true
		}
	}
	if !ok {
		return fallback
	}
	return value
}

// An absent namespace has neither a persisted value nor a mutation target.
func (a *desktop) generalSwitchDisabled(ns string) bool {
	return !a.settings.writable || !a.settingsNamespaceServed(ns) || a.settings.stale[ns] || a.settings.saving[ns]
}

func (a *desktop) settingsBoolRowAlways(c *ui.Context, key, ns, setting, title, description string, fallback bool) {
	entry, ok := a.settingsNamespace(ns)
	enabled := ok && a.generalPreferenceBool(entry, setting, fallback)
	description = officialText(c, description)
	if !ok {
		description = localizedText(c, "当前运行时没有提供此设置。", "This setting is unavailable in the current runtime.")
	}
	settingsDesktopRow(c, key, officialText(c, title), description, func() {
		next := enabled
		toggle := ui.Switch(c, &next).Label(officialText(c, title)).Disabled(a.generalSwitchDisabled(ns))
		if toggle.Changed() && !a.generalSwitchDisabled(ns) {
			a.stageSetting(ns, setting, next)
			a.commitSettingsNamespace(entry)
		}
	})
}

// settingsBoolRow renders a switch row bound to one boolean settings key and
// hides itself when the Host does not serve that namespace, matching the
// official conditional slot rows.
func (a *desktop) settingsBoolRow(c *ui.Context, key, ns, setting, title, description string, fallback bool) {
	if a.settingsNamespaceServed(ns) {
		a.settingsBoolRowAlways(c, key, ns, setting, title, description, fallback)
	}
}

// settingsCodeViewRow is the official DeveloperToolsRow (order 15): a 16/0 row
// with a 14/20 title and a 4px margin above its 12/18 description
// (ui-settings-general/src/client/DeveloperToolsRow.module.css:1-18), toggling
// ui-settings.enabled (zh copy: ui-settings-general/locales.ts:55-57).
func (a *desktop) settingsCodeViewRow(c *ui.Context) {
	entry, ok := a.settingsNamespace("ui-settings")
	enabled := ok && a.generalPreferenceBool(entry, "enabled", true)
	title := officialText(c, "显示代码工作视图")
	description := officialText(c, "开启后，显示轨迹、本轮代码差异，可选择完整的 Agent 预设切换")
	if !ok {
		description = localizedText(c, "当前运行时没有提供此设置。", "This setting is unavailable in the current runtime.")
	}
	ui.Row(c.Key("general-code-view")).FillWidth().Padding(16, 0).Gap(24).AlignItems(ui.Center).
		BorderWidth(0, 0, .5, 0).BorderColor(c.Theme().Border).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Children(func() {
			appText(c, title).FontSize(14).FixedLineHeight(20).FillWidth()
			ui.Column(c).Padding(4, 0, 0).Children(func() {
				small(c, description).FontSize(12).FixedLineHeight(18).FillWidth()
			})
		})
		next := enabled
		toggle := ui.Switch(c, &next).Label(title).Disabled(a.generalSwitchDisabled("ui-settings"))
		if a.settings.revealCodeView {
			a.settings.revealCodeView = false
			toggle.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollCenter})
			if !a.generalSwitchDisabled("ui-settings") {
				toggle.Focus()
			}
		}
		if toggle.Changed() && !a.generalSwitchDisabled("ui-settings") {
			a.stageSetting("ui-settings", "enabled", next)
			a.commitSettingsNamespace(entry)
		}
	})
}

// settingsGeneralOptions remains the combined surface used by the focused native tests.
func (a *desktop) settingsGeneralOptions(c *ui.Context) {
	if entry, ok := a.settingsNamespace("permission"); ok {
		a.settingsGeneralPermission(c, entry)
	}
	a.settingsGeneralConversationOptions(c)
}

func (a *desktop) settingsGeneralPermission(c *ui.Context, entry settingsNamespaceView) {
	a.loadPermissionCatalog()
	choices := make([]settingsGeneralChoice, 0, len(a.settings.permissions.DefaultOptions))
	for _, option := range a.settings.permissions.DefaultOptions {
		if option.Value == "" {
			continue
		}
		label := option.Name
		if label == "" {
			label = option.Value
		}
		// The installed Settings page localizes the stored preset identity; only
		// the raw enum travels over the wire.
		choices = append(choices, settingsGeneralChoice{option.Value, displayPermissionPreset(c, option.Value, label, true)})
	}
	value := a.generalPreferenceValue(entry, "defaultPreset", a.settings.permissions.DefaultPreset)
	a.settingsGeneralPreferenceRow(c, entry, "defaultPreset", "权限", "选择新会话的默认权限模式", value, choices)
	if a.settings.permissionsError != "" {
		small(c, "无法读取权限模式："+a.settings.permissionsError).FontSize(12).TextColor(c.Theme().Danger).FillWidth()
	}
}

func (a *desktop) settingsGeneralConversationOptions(c *ui.Context) {
	// Order 12: ui-chat registers 工作步骤展示 + 工作步骤收起时机 + 收起后显示的
	// 回复 as one settings.general.item row set (ui-chat/src/client/apply.ts:201-227,
	// these three PreferenceRows are TranscriptViewRow.tsx:65-90; copy at
	// locale.ts:114-123). 收起后显示的回复 is hidden in 完全展开 mode
	// (TranscriptViewRow.tsx:81). ui-chat registers the set unconditionally and
	// GeneralSection.tsx:14-19 renders every contribution, so the windowed dialog
	// keeps it: scripts/test-admin-desktop.mjs reads these rows back on the
	// General page.
	if entry, ok := a.settingsNamespace("ui-chat"); ok {
		mode := a.generalPreferenceValue(entry, "transcriptView", "standard")
		// Saved two-mode values remain readable, never offered or written back.
		switch mode {
		case "normal", "expanded":
			mode = "detailed"
		case "compact", "standard", "detailed", "verbose":
		default:
			mode = "standard"
		}
		a.settingsGeneralPreferenceRow(c, entry, "transcriptView", "工作步骤展示", "选择希望看到多少工具调用细节", mode, []settingsGeneralChoice{
			{"compact", "简洁"}, {"standard", "标准"}, {"detailed", "详细"}, {"verbose", "完全展开"},
		})
		a.settingsGeneralPreferenceRow(c, entry, "collapseTiming", "工作步骤收起时机", "选择何时自动收起工作步骤", a.generalPreferenceValue(entry, "collapseTiming", "completion"), []settingsGeneralChoice{
			{"completion", "回答结束后"}, {"next-input", "下次有新消息时"},
		})
		if mode != "verbose" {
			a.settingsGeneralPreferenceRow(c, entry, "foldedReplies", "收起后显示的回复", "工作步骤收起后，保留哪些助手回复", a.generalPreferenceValue(entry, "foldedReplies", "all"), []settingsGeneralChoice{
				{"all", "全部回复"}, {"final", "仅最终回答"},
			})
		}
	}
	// Order 15: ui-settings-general 的「显示代码工作视图」开关（ui-settings.enabled）。
	a.settingsCodeViewRow(c)
	// Order 16: ui-shortcuts 的「快捷键」行，按钮打开速查卡片。ui-shortcuts
	// registers this row on its own, so it does not depend on the ui-chat
	// namespace being served.
	a.settingsShortcutsRow(c)
	if entry, ok := a.settingsNamespace("ui-chat"); ok {
		a.settingsGeneralPreferenceRow(c, entry, "linkOpening", "网页链接默认打开方式", "对话中网页链接的打开位置", a.generalPreferenceValue(entry, "linkOpening", "sidebar"), []settingsGeneralChoice{
			{"sidebar", "应用内侧边栏"}, {"new-tab", "默认浏览器"},
		})
	}
	if entry, ok := a.settingsNamespace("ui-conversation"); ok {
		a.settingsGeneralPreferenceRow(c, entry, "busyEnter", "繁忙时的发送行为", "智能体运行时 Enter 键和发送按钮的行为；Cmd/Ctrl+Enter 使用另一行为", a.generalPreferenceValue(entry, "busyEnter", "queue"), []settingsGeneralChoice{
			{"queue", "排队发送"}, {"steer", "插话发送"},
		})
	}
	// The official page orders 性能与用量 after 繁忙时的发送行为.
	if entry, ok := a.settingsNamespace("ui-chat"); ok {
		a.settingsGeneralPreferenceRow(c, entry, "performanceUsage", "性能与用量", "选择性能与用量信息展示的详细程度", a.generalPreferenceValue(entry, "performanceUsage", "detailed"), []settingsGeneralChoice{
			{"compact", "简洁"}, {"detailed", "详细"},
		})
	}
	a.settingsTrajectoryRow(c)
	a.settingsSessionNotifications(c)
	// Order 40: 个性化推荐 keeps its place on the desktop page even when the Host
	// does not serve action-cards; order 90: Session Log row.
	a.settingsBoolRowAlways(c, "general-action-cards", "action-cards", "enabled", "个性化推荐",
		"针对你对 DSH 的个性化需求，在回答下方展示推荐卡片", true)
	a.settingsBoolRow(c, "general-session-log", "session-log-deepseek", "enabled", "在使用官方模型 API 时上传 Session Log",
		"帮助改进 DeepSeek 模型与产品", true)
}
