package app

// 官方：packages/client/ui-plugin-recommendations/src/client/Card.tsx:70-160 ——
// `enable_official_plugin` 卡片正文：插件目录里的标题与说明、详情入口、启用与忽略
// 及其结果。
// 官方：.../Card.module.css:1-13 —— 尺寸。
// 官方：.../locales.ts:2-58 —— 文案。
// 官方：.../mount.ts:23-42 —— 以 `enable_official_plugin` 注册正文，并说明详情页
// 打不开时只保留正文自带的控件。
//
// 卡片文案与资格由 pluginRecommendations/describe 提供；已记录阶段来自
// actionCards/view。插件目录仅在打开详情时读取。

import (
	"encoding/json"
	"strings"

	"github.com/egoist/mygo/ui"
)

const (
	pluginCardHeaderPadY     = float32(10)
	pluginCardBodyPad        = float32(20)
	pluginCardHeaderFont     = float32(12)
	pluginCardHeaderLine     = float32(18) // line-height 1.5
	pluginCardDetailsPad     = float32(8)
	pluginCardDetailsRadius  = float32(8) // --dsw-radius-sm
	pluginCardTitleSize      = float32(16)
	pluginCardTitleLine      = float32(24) // line-height 1.5
	pluginCardDescTop        = float32(8)
	pluginCardDescSize       = float32(13)
	pluginCardDescLine       = float32(22)  // line-height 1.7
	pluginCardSkeletonW      = float32(0.5) // 50% of the description width
	pluginCardSkeletonH      = float32(0.8) // 0.8em
	pluginCardSkeletonRadius = float32(4)   // --dsw-radius-xs
	pluginCardFooterTop      = float32(16)
	pluginCardFooterPad      = float32(16)
	pluginCardScopeSize      = float32(12)
	pluginCardScopeLine      = float32(18) // line-height 1.5
	pluginCardActionsGap     = float32(8)
	pluginCardStatusTop      = float32(16)
)

// pluginCardText resolves one string in the pluginRecommendations dictionary
// (locales.ts:2-58).
func pluginCardText(c *ui.Context, text string) string {
	return officialTextFrom(c, "@deepseek-ai/dsh-client-ui-plugin-recommendations", text)
}

// pluginCardDetails is Card.tsx:39's detailsSchema.
type pluginCardDetails struct {
	Name string `json:"name"`
}

// pluginCardDetailsOf validates a proposal's details (Card.tsx:73-74).
func pluginCardDetailsOf(card actionCard) (pluginCardDetails, bool) {
	var details pluginCardDetails
	if json.Unmarshal(card.Details, &details) != nil || strings.TrimSpace(details.Name) == "" {
		return pluginCardDetails{}, false
	}
	return details, true
}

// pluginCardBody renders the Host description and the recorded kind lifecycle.
func pluginCardBody(a *desktop, c *ui.Context, card actionCard, frame actionCardFrame) {
	details, ok := pluginCardDetailsOf(card)
	if !ok {
		frame.Fallback()
		return
	}
	draft := frame.Draft
	if draft == nil {
		draft = &actionCardDraft{}
	}
	dark := c.Theme().Dark
	if draft.PluginDirectory == nil || draft.PluginDirectory.Client != a.client || draft.PluginDirectory.Phase != draft.Decision || draft.PluginDirectory.Revision != a.plugins.Revision {
		a.loadPluginCardDirectory(card, draft)
	}
	directory := draft.PluginDirectory
	loading := directory.State == "loading"
	installable := directory.State == "installable"
	available := directory.State == "available" || installable
	phase := draft.Decision
	settled := phase != "" && phase != "failed" && phase != "unconfirmed"
	offered := !settled && !(available && directory.Enabled)
	busy := draft.Busy || loading
	viewReady := draft.HostView != nil && !draft.HostView.Loading && draft.HostView.Problem == ""

	ui.Row(c).FillWidth().Justify(ui.SpaceBetween).AlignItems(ui.Center).Gap(12).
		Padding(pluginCardHeaderPadY, actionCardBodyPadX, pluginCardHeaderPadY, actionCardBodyPadX).
		Background(actionCardModulePlatform(dark)).Children(func() {
		actionCardBareText(c, pluginCardText(c, "推荐插件"), pluginCardHeaderFont, pluginCardHeaderLine, labelSecondary)
		actionCardBareText(c, pluginCardText(c, "官方"), pluginCardHeaderFont, pluginCardHeaderLine, labelSecondary)
	})
	ui.Column(c).FillWidth().Padding(pluginCardBodyPad).Children(func() {
		title, description := card.Title, ""
		if available {
			title, description = pluginCardResolveText(c, directory.Title), pluginCardResolveText(c, directory.Description)
		}
		label := strings.ReplaceAll(pluginCardText(c, "查看详情：{title}"), "{title}", title)
		link := ui.ButtonBase(c).Column().FillWidth().AlignItems(ui.Stretch).Padding(pluginCardDetailsPad).Radius(pluginCardDetailsRadius).Label(label)
		link.Children(func() {
			appText(c, title).FontSize(pluginCardTitleSize).FixedLineHeight(pluginCardTitleLine).FontWeight(500).TextColor(c.Theme().Text)
			if loading {
				ui.Box(c).FillWidth().Height(pluginCardSkeletonH*pluginCardDescSize).Margin(pluginCardDescTop, 0, 0, 0).Children(func() {
					ui.Box(c).WidthPercent(pluginCardSkeletonW * 100).Height(pluginCardSkeletonH * pluginCardDescSize).Radius(pluginCardSkeletonRadius).Background(actionCardSkeleton(dark))
				})
			} else if description != "" {
				actionCardBareText(c, description, pluginCardDescSize, pluginCardDescLine, labelSecondary).Margin(pluginCardDescTop, 0, 0, 0)
			}
		})
		if link.Clicked() {
			a.loadPluginRecommendationDetails(details.Name)
		}
		if phase != "" {
			actionCardStatus(c, pluginCardDecisionStatus(c, phase, draft.DecisionData))
		} else if available && directory.Enabled {
			actionCardStatus(c, pluginCardText(c, "已在插件页开启，可查看详情了解运行状态"))
		}
		if !settled && directory.State == "error" {
			actionCardStatus(c, pluginCardText(c, "无法读取插件信息，请重试。"))
		} else if !settled && directory.State == "refused" {
			actionCardStatus(c, pluginCardReasonText(c, directory.Reason))
		}
		if offered && draft.Feedback != "" {
			actionCardStatus(c, pluginCardReasonText(c, draft.Feedback))
		}
		if !offered {
			return
		}
		if draft.HostView != nil && draft.HostView.Problem != "" {
			actionCardStatus(c, pluginCardReasonText(c, draft.HostView.Problem))
		}
		ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Justify(ui.SpaceBetween).
			Gap(12).Margin(pluginCardFooterTop, 0, 0, 0).Padding(pluginCardFooterPad, 0, 0, 0).
			BorderWidth(0.5, 0, 0, 0).BorderColor(officialBorderL1(dark)).Children(func() {
			actionCardBareText(c, pluginCardText(c, "启用后可在所有会话中使用"), pluginCardScopeSize, pluginCardScopeLine, labelSecondary).Shrink(1)
			ui.Row(c).Gap(pluginCardActionsGap).AlignItems(ui.Center).Shrink(0).Children(func() {
				if directory.State == "error" || directory.State == "refused" || draft.HostView != nil && draft.HostView.Problem != "" {
					if actionCardGhostButton(c, pluginCardText(c, "重试"), draft.Busy).Clicked() {
						a.loadActionCardDecision(card, draft)
						a.loadPluginCardDirectory(card, draft)
					}
				}
				dismissLabel := pluginCardText(c, "暂不需要")
				if draft.Pending == "dismiss" {
					dismissLabel = pluginCardCopy(c, "正在处理…", "Working…")
				}
				if actionCardGhostButton(c, dismissLabel, busy || !viewReady).Clicked() && !busy && viewReady {
					a.runActionCardVerb(card, draft, "dismiss", nil)
				}
				if available || loading {
					enableLabel := pluginCardText(c, "启用")
					if installable {
						enableLabel = pluginCardCopy(c, "安装并启用", "Install and enable")
					} else if phase != "" {
						enableLabel = pluginCardCopy(c, "重试启用", "Retry enabling")
					}
					if draft.Pending == "enable" {
						enableLabel = pluginCardCopy(c, "正在处理…", "Working…")
					}
					if actionCardPrimaryButton(c, enableLabel, busy || !available || !viewReady).Clicked() && !busy && available && viewReady {
						a.runActionCardVerb(card, draft, "enable", nil)
					}
				}
			})
		})
	})
}

func pluginCardCopy(c *ui.Context, zh, en string) string {
	if officialLanguageID(c.Locale()) == "en" {
		return en
	}
	return pluginCardText(c, zh)
}

func pluginCardResolveText(c *ui.Context, text pluginText) string {
	var literal string
	if json.Unmarshal(text, &literal) == nil {
		return literal
	}
	var translations map[string]string
	if json.Unmarshal(text, &translations) != nil {
		return ""
	}
	language := officialLanguageID(c.Locale())
	if language == "" {
		language = "zh"
	}
	for _, locale := range []string{c.Locale(), language, "en", "zh"} {
		if value := translations[locale]; value != "" {
			return value
		}
	}
	return text.text()
}

func pluginCardReasonText(c *ui.Context, reason string) string {
	switch reason {
	case "unknown":
		return pluginCardCopy(c, "找不到这条推荐，请重新打开会话。", "This recommendation is unavailable. Reopen the conversation.")
	case "not-live-root":
		return pluginCardCopy(c, "请在原会话中操作这条推荐。", "Use this recommendation in its original conversation.")
	case "access-denied":
		return pluginCardCopy(c, "没有修改此配置的权限。", "You do not have permission to change this profile.")
	case "closing":
		return pluginCardCopy(c, "服务正在重载，请稍后重试。", "The service is reloading. Try again shortly.")
	case "transport":
		return pluginCardCopy(c, "无法确认操作结果，请刷新后重试。", "Could not confirm the result. Refresh and try again.")
	default:
		return pluginCardText(c, "这个插件当前无法启用，请在插件页检查。")
	}
}

func pluginCardDecisionStatus(c *ui.Context, phase string, raw json.RawMessage) string {
	var data struct {
		Application, ErrorCode string
		PendingBuilds          []string
	}
	_ = json.Unmarshal(raw, &data)
	switch phase {
	case "dismissed":
		return pluginCardCopy(c, "已忽略", "Dismissed")
	case "enabled":
		if data.Application == "restart-required" {
			return pluginCardCopy(c, "已保存，重启 DSH 后生效", "Saved. Restart DSH to apply.")
		}
		return pluginCardCopy(c, "已启用", "Enabled")
	case "already-enabled":
		return pluginCardText(c, "已在插件页开启，可查看详情了解运行状态")
	case "failed":
		if len(data.PendingBuilds) > 0 || data.ErrorCode == "build-blocked" {
			return pluginCardCopy(c, "安装脚本需要批准，请前往插件页确认。", "Installation scripts need approval. Review them in Plugins.")
		}
		if data.ErrorCode == "incompatible-version" {
			return pluginCardCopy(c, "插件与当前 DSH 版本不兼容，请更新 DSH 后重试。", "This plugin is incompatible with this DSH version. Update DSH and retry.")
		}
		if data.ErrorCode != "" {
			return pluginCardCopy(c, "无法启用插件，请打开详情检查错误后重试。", "Could not enable the plugin. Open its details to check the error and retry.")
		}
		return pluginCardCopy(c, "启用失败。可重试或在插件页检查。", "Could not enable. Retry or check Plugins.")
	case "unconfirmed":
		return pluginCardCopy(c, "无法确认插件是否已启用，可重试确认。", "Could not confirm whether the plugin was enabled. Retry to check.")
	default:
		return pluginCardText(c, "这个插件当前无法启用，请在插件页检查。")
	}
}

func init() {
	registerOfficialActionCardBody(actionCardBody{Action: "enable_official_plugin", Locale: "pluginRecommendations", Render: pluginCardBody})
}
