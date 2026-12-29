package app

import (
	"encoding/json"
	"strings"

	"github.com/egoist/mygo/ui"
)

// webProviderInfo accepts both literal and localized descriptions. A registry
// id is the settings value, not necessarily the name of a contributing plugin.
type webProviderInfo struct {
	ID          string     `json:"id"`
	Title       string     `json:"title"`
	Description pluginText `json:"description"`
}

type webProviderList struct {
	Search []webProviderInfo `json:"search"`
	Fetch  []webProviderInfo `json:"fetch"`
}

// Each read owns its result. A provider change invalidates even a pending
// read, while an unsuccessful refresh keeps the last list from this Host.
type webProviderCatalog struct {
	epoch         uint64
	list          *webProviderList
	stale, failed bool
}

func (a *desktop) ensureWebProviders() *webProviderCatalog {
	prev := a.settings.webProviders
	if prev != nil && prev.epoch == a.admin.epoch && !prev.stale {
		return prev
	}
	current := &webProviderCatalog{epoch: a.admin.epoch}
	if prev != nil && prev.epoch == current.epoch {
		current.list = prev.list
	}
	a.settings.webProviders = current
	a.adminCall("remote", "invoke", optionalEnvelope(settingsWebLocale, "listProviders", nil), func(raw json.RawMessage, err error) {
		if current != a.settings.webProviders || current.stale || current.epoch != a.admin.epoch {
			return
		}
		var list webProviderList
		// Both arrays are required, even when the Host registers no providers.
		if err != nil || json.Unmarshal(raw, &list) != nil || list.Search == nil || list.Fetch == nil {
			current.failed = true
			return
		}
		current.list = &list
	})
	return current
}

// Both menus share the registry, so one retry refreshes both.
func (a *desktop) webProviderNotice(c *ui.Context, catalog *webProviderCatalog) {
	if catalog.failed {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			appText(c, settingsPageCopy(c, settingsWebSearchLocale, "无法读取提供方列表，此菜单可能不完整")).
				FontSize(13).FixedLineHeight(20).TextColor(c.Theme().TextMuted).Grow(1).MinWidth(0)
			if ui.Button(c.Key("web-provider-retry"), settingsPageCopy(c, settingsWebSearchLocale, "重试")).Height(32).Shrink(0).Clicked() {
				catalog.stale = true
				a.ensureWebProviders()
			}
		})
	} else if catalog.list == nil {
		settingsPageNote(c, settingsWebSearchLocale, localizedText(c, "正在读取提供方列表…", "Loading providers…"))
	}
}

func (p webProviderInfo) label(c *ui.Context) string {
	switch p.ID {
	case settingsWebSearchAPID:
		return "DeepSeek Search API"
	case settingsWebSearchLegacy:
		return settingsPageCopy(c, settingsWebSearchLocale, "DeepSeek 服务端搜索")
	case settingsWebFetchLocal:
		return settingsPageCopy(c, settingsWebSearchLocale, "本机直接获取")
	case settingsWebFetchAPI:
		return "DeepSeek Fetch API"
	}
	if p.Title != "" {
		return p.Title
	}
	return p.ID
}

type webProviderMenu struct {
	choices []settingsPageChoice
	hint    string
	missing bool
}

// Mirror the official controller's options(): the capability's registered
// defaults lead, followed by the rest in Host order. A nil list means we have
// no evidence yet that the current selection has disappeared.
func (list *webProviderList) menu(c *ui.Context, key, selected string, automatic bool) webProviderMenu {
	var menu webProviderMenu
	if automatic {
		menu.choices = append(menu.choices, settingsPageChoice{Label: settingsPageCopy(c, settingsWebSearchLocale, "自动选择")})
		if selected == "" && key == "searchProvider" {
			menu.hint = settingsPageCopy(c, settingsWebSearchLocale, "跟随当前会话的模型：DeepSeek 模型使用 DeepSeek 服务端搜索，搜索不按次收费；其他模型使用 DeepSeek Search API。")
		}
	}
	found := false
	if list != nil {
		registered, first, second := list.Search, settingsWebSearchAPID, settingsWebSearchLegacy
		if key == "fetchProvider" {
			registered, first, second = list.Fetch, settingsWebFetchLocal, settingsWebFetchAPI
		}
		add := func(p webProviderInfo) {
			menu.choices = append(menu.choices, settingsPageChoice{Value: p.ID, Label: p.label(c)})
			if selected == p.ID {
				found = true
				menu.hint = pluginCardResolveText(c, p.Description)
				if p.ID != first && p.ID != second {
					if menu.hint != "" {
						menu.hint += "\n"
					}
					menu.hint += settingsPageCopy(c, settingsWebSearchLocale, "请在该插件自己的设置中配置")
				}
			}
		}
		for _, id := range []string{first, second} {
			for _, p := range registered {
				if p.ID == id {
					add(p)
					break
				}
			}
		}
		for _, p := range registered {
			if p.ID != first && p.ID != second && p.ID != "" {
				add(p)
			}
		}
	}
	if selected != "" && !found {
		name := webProviderInfo{ID: selected}.label(c)
		if list != nil {
			menu.missing = true
			name = strings.ReplaceAll(settingsPageCopy(c, settingsWebSearchLocale, "{id}（未加载）"), "{id}", name)
		}
		menu.choices = append(menu.choices, settingsPageChoice{Value: selected, Label: name})
	}
	// The shared Select returns a label. Providers can have identical titles,
	// so disambiguate them before mapping a selection back to its registry id.
	count := make(map[string]int, len(menu.choices))
	for _, choice := range menu.choices {
		count[choice.Label]++
	}
	for i, choice := range menu.choices {
		if count[choice.Label] > 1 && choice.Value != "" {
			menu.choices[i].Label += " · " + choice.Value
		}
	}
	return menu
}
