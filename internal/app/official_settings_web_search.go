package app

import (
	"encoding/json"
	"strings"

	"github.com/egoist/mygo/ui"
)

// ui-settings-web-search owns the 网页搜索与获取 page: one provider menu per
// capability over the `web` namespace, the DeepSeek Search and Fetch APIs'
// result count and billing over `web-deepseek-api`, and the legacy server-side
// search's key, endpoint and search limit over `web-search-deepseek`
// (ui-settings-web-search/src/client/index.ts:40-75, README.zh.md:12,28-36).
const (
	settingsWebSearchLocale = "dsh-client-ui-settings-web-search"
	settingsWebLocale       = "web"
	settingsWebAPILocale    = "web-deepseek-api"
	settingsWebLegacyLocale = "web-search-deepseek"
	// Provider ids of the official providers this page edits
	// (web-search-card-controller.ts:50-56).
	settingsWebSearchAPID   = "deepseek-search-api"
	settingsWebSearchLegacy = "deepseek-official"
	settingsWebFetchLocal   = "http"
	settingsWebFetchAPI     = "deepseek-fetch-api"
	settingsWebDefaultKey   = "DEEPSEEK_API_KEY"
)

// settingsWebSearchPage is the 网页搜索与获取 settings page: a provider menu per
// capability, each opening the selected provider's own controls in one gray
// panel (WebSearchCard.tsx:56-133, WebSearchCard.module.css:82-102).
func (a *desktop) settingsWebSearchPage(c *ui.Context) {
	settingsPageHeader(c, settingsWebSearchLocale, "网页搜索与获取", "选择网页搜索与网页获取使用的提供方。", a.settings.dialogActive)
	if !a.settingsLoadState(c) {
		return
	}
	web, ok := a.settingsNamespace(settingsWebLocale)
	api, hasAPI := a.settingsNamespace(settingsWebAPILocale)
	legacy, hasLegacy := a.settingsNamespace(settingsWebLegacyLocale)
	settingsPageForm(c, "web-search", func() {
		if !ok {
			settingsPageNote(c, settingsWebSearchLocale, settingsPageUnavailableText)
			return
		}
		if !a.settings.writable {
			settingsPageNote(c, settingsWebSearchLocale, settingsPageReadOnlyText)
		}
		providers := a.ensureWebProviders()
		a.webProviderNotice(c, providers)
		entries := []settingsNamespaceView{web}
		search := settingsPageString(a.settingsPageValue(web, "searchProvider"))
		fetch := settingsPageString(a.settingsPageValue(web, "fetchProvider"))
		var base map[string]string
		_ = json.Unmarshal(web.Base, &base)
		searchMenu := providers.list.menu(c, "searchProvider", search, base["searchProvider"] == "")
		fetchMenu := providers.list.menu(c, "fetchProvider", fetch, base["fetchProvider"] == "")

		settingsPageSection(c, "web-search-provider", settingsPageCopy(c, settingsWebSearchLocale, "网页搜索提供方"), false, func() {
			a.settingsPageChoiceRow(c, web, "searchProvider", settingsPageCopy(c, settingsWebSearchLocale, "网页搜索提供方"),
				searchMenu.hint, searchMenu.choices, true)
			if searchMenu.missing {
				return
			}
			if search == "" || (search == settingsWebSearchAPID && hasAPI) {
				a.webGuideLink(c)
			}
			if search == settingsWebSearchAPID && hasAPI {
				entries = append(entries, api)
				a.webPanel(c, func() {
					a.settingsPageNumberRow(c, api, settingsWebSearchLocale, "count",
						"每次搜索结果数", "每次搜索返回的结果条数，1–50，默认 10。",
						"请填 1–50 的整数；留空表示使用默认值。", 1, 50, true, true)
					a.webBillingRow(c, api, "searchBilling", "search", false)
				})
			}
			if search == settingsWebSearchLegacy && hasLegacy {
				entries = append(entries, legacy)
				a.webPanel(c, func() {
					// The official control writes the credential reference's value
					// through the credentials domain (README.zh.md:32). The native
					// Host exposes it as this namespace's secret path; without one
					// there is no control that could store a key safely.
					if settingsSecretPath(legacy.Secrets, []string{"apiKey"}) {
						a.settingsPageSecretRow(c, legacy, settingsWebSearchLocale, "apiKey",
							settingsPageCopy(c, settingsWebSearchLocale, "API Key"), a.webLegacyKeyHint(c, legacy), true)
					}
					a.settingsPageTextRow(c, legacy, settingsWebSearchLocale, "baseURL", "Base URL",
						strings.ReplaceAll(officialText(c, "填写含 API 前缀的地址；留空时使用官方地址；程序追加 {path}"), "{path}", "/messages"), false)
					a.settingsPageNumberRow(c, legacy, settingsWebSearchLocale, "maxUses",
						"单次请求最多搜索次数", "每次 Messages 请求允许的服务端搜索次数上限，须为正整数，默认 5",
						"请填正整数；留空表示使用默认值", 1, settingsPageNoBound(), true, false)
				})
			}
		})

		settingsPageSectionBreak(c)
		settingsPageSection(c, "web-fetch-provider", settingsPageCopy(c, settingsWebSearchLocale, "网页获取提供方"), false, func() {
			a.settingsPageChoiceRow(c, web, "fetchProvider", settingsPageCopy(c, settingsWebSearchLocale, "网页获取提供方"),
				fetchMenu.hint, fetchMenu.choices, true)
			if !fetchMenu.missing && fetch == settingsWebFetchAPI && hasAPI {
				entries = append(entries, api)
				a.webPanel(c, func() {
					a.webBillingRow(c, api, "fetchBilling", "fetch", true)
				})
			}
		})
		a.settingsPageFooter(c, settingsWebSearchLocale, false, entries...)
	})
}

// webPanel is the gray panel holding the selected provider's controls: the
// module-platform fill, 16px side padding and no vertical padding of its own
// (WebSearchCard.module.css:82-102).
func (a *desktop) webPanel(c *ui.Context, body func()) {
	ui.Column(c).FillWidth().Padding(0, 16).Radius(12).
		Background(surfaceSelector(c.Theme().Dark)).Children(body)
}

// webGuideLink is the 网页搜索与获取指南 link the page puts under the search
// menu while DeepSeek search runs, official or automatic.
// 官方：WebSearchCard.tsx:78-80; locales.ts:92-93 searchGuide/searchGuideUrl.
func (a *desktop) webGuideLink(c *ui.Context) {
	label := settingsPageCopy(c, settingsWebSearchLocale, "网页搜索与获取指南")
	url := "https://api-docs.deepseek.com/zh-cn/guides/search"
	if officialLanguageID(c.Locale()) == "en" {
		url = "https://api-docs.deepseek.com/guides/search"
	}
	ui.Row(c).FillWidth().Padding(0, 0, 8, 0).Children(func() {
		externalLinkButton(c, label, url, func(e ui.Element) ui.Element {
			return e.FontSize(12).TextColor(c.Theme().Text).Underline().UnderlineOffset(2)
		}, func(err error) { a.notice = "无法打开搜索指南：" + err.Error() })
	})
}

// webLegacyKeyHint names the credential reference the server-side search key is
// stored under (WebSearchCard.tsx:95-106, locales.ts:76).
func (a *desktop) webLegacyKeyHint(c *ui.Context, entry settingsNamespaceView) string {
	reference := settingsPageString(a.settingsPageValue(entry, "apiKeyEnv"))
	if reference == "" {
		reference = settingsWebDefaultKey
	}
	// Resolve the template before substituting, so the dictionary key this line
	// was written from still matches in English.
	return strings.ReplaceAll(officialText(c, "账号模型发起的请求使用已登录账号；其他请求使用此 API Key（{ref}），默认与「模型」页共用"), "{ref}", reference)
}

// webBillingRow is one capability's billing menu with the selected mode's
// explanation. While the capability's own endpoint fields override billing, a
// tag names them and the menu is locked
// (WebSearchCard.tsx:210-241, web-search-card-controller.ts:473-479).
func (a *desktop) webBillingRow(c *ui.Context, entry settingsNamespaceView, key, capability string, first bool) {
	override := a.webAdvancedOverride(entry, capability)
	value := settingsPageString(a.settingsPageValue(entry, key))
	if value != "account" && value != "api-key" {
		value = "auto"
	}
	choices := []settingsPageChoice{
		{Value: "auto", Label: officialText(c, "自动")},
		{Value: "account", Label: officialText(c, "已登录的 DeepSeek 账号")},
		{Value: "api-key", Label: "DeepSeek API Key"},
	}
	labels := make([]string, 0, len(choices))
	shown := choices[0].Label
	for _, choice := range choices {
		labels = append(labels, choice.Label)
		if choice.Value == value {
			shown = choice.Label
		}
	}
	disabled := !a.settings.writable || a.settings.saving[entry.NS] || len(override) > 0
	billing := settingsPageCopy(c, settingsWebSearchLocale, "计费方式")
	settingsPageRow(c, key, first, func() {
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			appText(c, billing).FontSize(13).FontWeight(500).
				FixedLineHeight(20).Grow(1).MinWidth(0)
			if len(override) > 0 {
				fields := strings.Join(override, "、")
				if c != nil && officialLanguageID(c.Locale()) == "en" {
					fields = strings.Join(override, ", ")
				}
				appText(c, strings.ReplaceAll(officialText(c, "已被 {fields} 覆盖"), "{fields}", fields)).
					FontSize(11).FontWeight(500).FixedLineHeight(17).Padding(1, 8).Radius(999).Shrink(0).
					Background(surfaceSelector(c.Theme().Dark)).TextColor(labelSecondary)
			}
		})
		if selector := ui.Select(c, &shown, labels).Label(billing).FillWidth().Height(34).Disabled(disabled); selector.Changed() {
			for _, choice := range choices {
				if choice.Label == shown {
					a.settingsPageStageChoiceDefault(entry, key, choice.Value, "auto")
					break
				}
			}
		}
		settingsPageHint(c, a.webBillingHint(value))
	})
}

// webBillingHint is the selected billing mode's explanation
// (locales.ts:108-113).
func (a *desktop) webBillingHint(value string) string {
	switch value {
	case "account":
		return "需要先登录 DeepSeek 账号。"
	case "api-key":
		return "使用「模型」页配置的 API Key，需要先配置。"
	default:
		return "跟随当前会话的 DeepSeek 账号或 API Key；会话用其他模型时，优先用 API Key，没有则用已登录账号。"
	}
}

// webAdvancedOverride names the capability's own endpoint fields, base URL
// first, while any is set: the provider then ignores billing
// (web-search-card-controller.ts:476-477).
func (a *desktop) webAdvancedOverride(entry settingsNamespaceView, capability string) []string {
	var names []string
	for _, key := range []string{capability + "BaseURL", capability + "ApiKeyEnv"} {
		if settingsPageString(a.settingsPageValue(entry, key)) != "" {
			names = append(names, key)
		}
	}
	return names
}
