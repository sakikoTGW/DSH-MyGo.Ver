package app

import (
	"github.com/egoist/mygo/ui"
)

// These are the installed clients' plugins.item registrations, in slot order.
// Availability follows configForms.whileServed, never the presence of a package.
// Sources: dsh-client-ui-settings-{subagent,web-search,agent-loop,shell}/lib/client.js.
type pluginConfiguration struct {
	ID, Title, Description, Owner string
	Namespaces, Required          []string
}

var pluginConfigurations = []pluginConfiguration{
	{"subagent", "子智能体", "设置子智能体的递归层级、数量和模型。", "dsh-client-ui-settings-subagent", []string{"subagent", "subagent-model-selection-settings"}, []string{"subagent", "subagent-model-selection-settings"}},
	{"web-search", "网页搜索与获取", "选择网页搜索与网页获取使用的提供方。", "dsh-client-ui-settings-web-search", []string{"web", "web-search-deepseek", "web-deepseek-api"}, []string{"web"}},
	{"agent-loop", "Agent 循环", "控制 Agent 派发工具调用的方式。", "dsh-client-ui-settings-agent-loop", []string{"agent-loop"}, []string{"agent-loop"}},
	{"shell", "终端", "限制每条命令最多能跑多久、最多输出多少内容。", "dsh-client-ui-settings-shell", []string{"bash-sandbox", "pwsh-sandbox"}, []string{"bash-sandbox", "pwsh-sandbox"}},
	{"ui-cua", "自动电脑操作", "允许智能体直接操作电脑上的应用程序。", "dsh-cua", []string{"ui-cua"}, []string{"ui-cua"}},
}

func (a *desktop) servedPluginConfigurations() []pluginConfiguration {
	var result []pluginConfiguration
	for _, item := range pluginConfigurations {
		served := false
		for _, ns := range item.Required {
			if _, ok := a.settingsNamespace(ns); ok {
				served = true
				break
			}
		}
		if served {
			result = append(result, item)
		}
	}
	return result
}

// The native profile deliberately omits browser UI fibers. The active Host
// service is the equivalent of the official Discover client's remote.pluginMarket
// injection. Installed bundles, disabled entries and pending/failed fibers do not
// establish availability.
func (p *pluginState) marketAvailable() bool {
	for _, entries := range [][]pluginEntry{p.Entries, p.Inventory.Entries} {
		for _, entry := range entries {
			if entry.ModuleName == "@deepseek-ai/dsh-plugin-market" && entry.Enabled && entry.FiberPhase == "active" {
				return true
			}
		}
	}
	return false
}

// pluginTabFill is --dsw-alias-bg-layer-3, the block behind the selected
// segmented tab: neutral-bluish-00 #ffffff in light and neutral-bluish-800
// #353638 in dark (ui-theme/src/styles/design-platform.css:183,335).
func pluginTabFill(dark bool) ui.Color {
	if dark {
		return ui.Hex("#353638")
	}
	return ui.Hex("#ffffff")
}

// pluginHomeHeader draws the page head of PluginManagerPage.tsx:1737-1785: the
// 20/28 title over the 13/20 intro with its 20px info button, the toolbar at the
// trailing edge (Refresh, Add plugin — and nothing else, README.zh.md:38,50), and
// the Installed/Discover tabs in a 34px segmented control under the head
// (README.zh.md:38). PluginManagerPage.module.css:162-223 carries the geometry.
func (a *desktop) pluginHomeHeader(c *ui.Context) {
	p := &a.plugins
	ui.Column(c).FillWidth().Gap(16).Children(func() {
		ui.Row(c).FillWidth().Gap(16).AlignItems(ui.Start).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
				appText(c, officialText(c, "插件")).FontSize(20).FontWeight(500).FixedLineHeight(28)
				ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
					appText(c, officialText(c, "安装、启用和配置插件")).FontSize(13).TextColor(labelSecondary).FixedLineHeight(20)
					// PluginManagerPage.tsx:1742-1746 and module.css:205-211: a ghost 20px
					// square holding the 11px info glyph in label-caption, 4px past the
					// subtitle. It explains the page through its tooltip; it navigates nowhere.
					info := ui.ButtonBase(c).Size(20, 20).Center().Radius(6).Label(officialText(c, "插件说明")).
						Tooltip(officialText(c, "在这里配置官方插件，安装和管理其他插件。内置插件列表及运行状态可在「设置 → 内置插件」中查看")).
						Cursor(ui.CursorPointer).TextColor(labelCaption)
					if info.Hovered() {
						info.Background(c.Theme().SurfaceHover)
					}
					info.Children(func() { glyph(c, "info-outline-regular", 11) })
				})
			})
			if p.Tab != "installed" {
				return
			}
			// PluginManagerPage.tsx:1749-1768: the toolbar holds Refresh and Add plugin at
			// an 8px row / 16px column gap; no source-info or other action sits here.
			ui.Row(c).Gap(16).AlignItems(ui.Center).Children(func() {
				// module.css:616-625: 32px tall, 12px radius, 13/20 copy over 0 12 padding.
				refreshDisabled := p.Loading || p.Status != "ready" && p.Status != "error"
				refresh := ui.ButtonBase(c).Key("plugin-home-refresh").Row().Height(32).Padding(0, 12).Radius(12).
					Gap(4).AlignItems(ui.Center).Label(officialText(c, "刷新")).Cursor(ui.CursorPointer).
					Border(.5, c.Theme().Border).Disabled(refreshDisabled)
				if refresh.Hovered() && !refreshDisabled {
					refresh.Background(c.Theme().SurfaceHover)
				}
				refresh.Children(func() {
					glyph(c, "refresh-outline-regular", 13).TextColor(c.Theme().Text)
					appText(c, officialText(c, "刷新")).FontSize(13).FixedLineHeight(20)
				})
				if refresh.Clicked() {
					a.loadPlugins()
					a.ensureSettingsLoaded(true)
				}
				add := ui.PrimarySplitButton(c, "")
				add.Group.Height(32).Radius(12).Background(c.Theme().Text).Disabled(p.Status != "ready")
				// PluginManagerPage.tsx:83-110: the primary segment carries the 13px plus
				// over the label; the arrow is 32px wide and names the add method. Each
				// segment paints the button's own fill so its hover takes
				// --dsw-alias-button-primary-hover (neutral-bluish-750 dark / -100 light,
				// design-platform.css:216,368) instead of the theme accent the split
				// button inherits.
				fill, hover := c.Theme().Text, ui.Hex("#43454a")
				if !c.Theme().Dark {
					hover = ui.Hex("#ebeef2")
				}
				add.Button.Label(officialText(c, "添加插件")).Row().Gap(6).AlignItems(ui.Center).Padding(0, 12).Background(fill).Children(func() {
					glyph(c, "plus-outline-regular", 13).TextColor(c.Theme().AccentText)
					appText(c, officialText(c, "添加插件")).FontSize(13).FixedLineHeight(20).TextColor(c.Theme().AccentText)
				})
				if add.Button.Hovered() && p.Status == "ready" {
					add.Button.Background(hover)
				}
				add.Arrow.Label(officialText(c, "选择添加插件方式")).Width(32).TextColor(c.Theme().AccentText).Background(fill).Menu(func(m *ui.Menu) {
					if m.Item(officialText(c, "安装第三方插件")).
						Subtitle(officialText(c, "支持 npm 包、Git 仓库和本地目录")).Chosen() {
						a.openPluginInstall("", nil, true, false)
					}
				})
				if add.Arrow.Hovered() && p.Status == "ready" {
					add.Arrow.Background(hover)
				}
				if add.Button.Clicked() {
					a.openPluginInstall("", nil, true, false)
				}
			})
		})
		if !p.marketAvailable() {
			return
		}
		// The market plugin contributes the Discover tab beside Installed
		// (PluginManagerPage.tsx:1769-1785). module.css:213-223 leaves the toolbar
		// hidden on another tab; SegmentedTabs.module.css:51-59 draws the 34px
		// control: two 118px tabs in a 2px inset over the platform fill, the
		// selected one a 12px block of bg-layer-3 inside a hairline. The control
		// itself is content-wide (min 240px) inside the head's full-width row.
		ui.Row(c).FillWidth().Children(func() {
			ui.Row(c).Gap(0).Padding(2).Radius(14).MinWidth(240).Label(officialText(c, "插件视图")).
				Background(surfaceSelector(c.Theme().Dark)).Children(func() {
				for _, tab := range []struct{ id, label string }{{"installed", "已安装"}, {"discover", "发现"}} {
					selected := p.Tab == tab.id
					button := ui.ButtonBase(c).Width(118).Height(30).Padding(0, 12).Radius(12).Center().
						Label(officialText(c, tab.label)).Cursor(ui.CursorPointer)
					if selected {
						button.Background(pluginTabFill(c.Theme().Dark)).Border(.5, c.Theme().Border)
					}
					button.Children(func() {
						label := appText(c, officialText(c, tab.label)).FontSize(14).FixedLineHeight(20)
						if selected {
							label.FontWeight(500)
						} else {
							label.TextColor(labelSecondary)
						}
					})
					if button.Clicked() {
						p.Tab, p.More, p.MarketDetail = tab.id, false, ""
						if tab.id == "discover" && p.IndexStatus == "" {
							a.loadPluginIndexes()
						}
					}
				}
			})
		})
	})
}

// pluginItemCrumb is the leading crumb of a plugin's item page: the 12.5px
// label-tertiary 插件 button over the page, with the 14px outline-regular
// chevron turned 90deg so it points back, 6px beside the text. DetailTop is
// PluginManagerPage.tsx:505-524 and an item page opens with it at :639-671
// (:655-687 in the newer upstream); the crumb's own geometry is
// PluginManagerPage.module.css:1437-1463, and backToList/crumbRoot read
// 返回插件/插件 in the release's zh dictionary (locales.ts:72-73).
// Selecting it returns to the plugin list: this crumb closes the same overlay
// 关闭 does, and pluginSettingsOverlay clears the item state once it is closed.
func (a *desktop) pluginItemCrumb(c *ui.Context) {
	s := &a.settings
	color := c.Theme().TextMuted // --dsw-alias-label-tertiary
	crumb := ui.ButtonBase(c).Key("plugin-item-crumb").Row().Height(20).Gap(6).AlignItems(ui.Center).Justify(ui.Start).AlignSelf(ui.Start).
		Label(officialText(c, "返回插件")).Cursor(ui.CursorPointer)
	if crumb.Hovered() {
		color = c.Theme().Text // module.css:1450-1454
	}
	crumb.Children(func() {
		glyph(c, "chevron-down-outline-regular", 14).TextColor(color).Rotate(90)
		appText(c, officialText(c, "插件")).FontSize(12.5).FixedLineHeight(20).TextColor(color)
	})
	if crumb.Clicked() {
		s.dialogOpen = false
	}
}

// pluginItemDetailHead draws what an official plugin's item page shows under its
// crumb: DetailTop's .detailHead row and the .detailMain name block
// (PluginManagerPage.tsx:521-541,655-687). The row puts the pack's artwork at the
// leading edge and the page's actions at the trailing one, 32px under the crumb;
// the 20/28 name sits 20px under the row. PluginManagerPage.module.css:1472-1495
// carries that geometry, and CARD_ARTWORK_SIZE = 36 in a 48px .cardIcon is
// PluginManagerPage.tsx:210-228 with module.css:405-416.
//
// The official .detailActions holds the plugins.detail.actions entries
// (PluginManagerPage.tsx:665-671). None of the four shipped item registrations
// contributes one: the 0.2.1-rc.5 runtime's ui-settings-* bundles and the
// upstream packages register nothing into that slot, and the only registration
// in the tree is the Web test fixture. The head therefore shows no action
// control, and this port draws none rather than inventing one. The toolbar
// actions of the overlay (打开配置文件 and 关闭) stay in the dialog header where
// SettingsRoot renders them, not here.
func (a *desktop) pluginItemDetailHead(c *ui.Context) {
	id := a.plugins.SettingsPage
	var item pluginConfiguration
	found := false
	for _, candidate := range pluginConfigurations {
		if candidate.ID == id {
			item, found = candidate, true
			break
		}
	}
	if !found {
		return
	}
	// .detailHead: icon at one edge, actions at the other, 12px apart; the row
	// is 32px under the crumb (module.css:1472-1480).
	ui.Row(c).FillWidth().Margin(32, 0, 0).Gap(12).AlignItems(ui.Center).Children(func() {
		// .cardIcon: a 48px frame with the 0.5px l3 hairline and the 16px
		// radius-lg, centering the 36px artwork (module.css:405-416).
		ui.Box(c).Size(48, 48).Shrink(0).Radius(16).Border(.5, c.Theme().Border).Center().Children(func() {
			pluginConfigurationArtwork(c, item.ID)
		})
		// The trailing edge .detailActions owns; without a contribution it holds
		// nothing, so the spacer is all that reaches it.
		ui.Spacer(c)
	})
	// .detailMain: 20px under the head, and .detailTitle is 20/28 at 500
	// (module.css:1482-1495). The 8px under the title is .detailMain's gap to
	// the one-liner the page's own header draws next (module.css:1502-1507).
	ui.Column(c).FillWidth().Margin(20, 0, 0).Padding(0, 0, 8, 0).Children(func() {
		appText(c, settingsSectionName(c, item.ID)).FontSize(20).FontWeight(500).FixedLineHeight(28).
			Role(ui.RoleHeading).Level(3)
	})
}

// openPluginSettings opens one official configuration page: the same
// settings.section the Settings dialog shows, opened over the Plugins page so the
// list is where the reader returns (PluginManagerPage.tsx:655-687 renders the
// item page through the shared settings.section view, and README.zh.md:92,104
// makes the plugin page and Settings list the same pages).
func (a *desktop) openPluginSettings(id string) {
	if id == "ui-cua" {
		a.computerUse = nil
	}
	p := &a.plugins
	p.SettingsPage = id
	a.settings.dialogOpen = true
	a.navigateSettings(id)
}

// pluginSettingsOverlay paints the settings dialog over the Plugins page and
// keeps the page as its return destination: the settings shell owns 关闭 and
// clears the panel when the dialog closes, so the Plugins panel is reasserted
// here (README.zh.md:104: the settings entry closes Settings and opens the
// plugin page).
func (a *desktop) pluginSettingsOverlay(c *ui.Context) {
	p := &a.plugins
	if p.SettingsPage == "" {
		return
	}
	a.settingsDialogView(c)
	if a.settings.dialogOpen {
		return
	}
	a.computerUse = nil
	p.SettingsPage = ""
	a.panel = "plugins"
}

// The installed client has no global command palette: its Ctrl+K searches
// sessions. The native command catalog lives on the Plugins page instead, as
// one grouped row beside the built-in plugin configurations, and opens the
// shared palette surface (slots.ShortcutCommands through mygoui.MatchCommands).
func (a *desktop) pluginCommandsGroup(c *ui.Context) {
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		appText(c, officialText(c, "命令")).FontSize(14).FontWeight(500).FixedLineHeight(22)
		row := ui.ButtonBase(c.Key("plugin-command-palette")).Row().FillWidth().Margin(0, -8).Padding(8).
			Gap(14).Radius(20).AlignItems(ui.Center).Label(officialText(c, "命令面板")).Cursor(ui.CursorPointer)
		if row.Hovered() {
			row.Background(c.Theme().SurfaceHover)
		}
		row.Children(func() {
			ui.Box(c).Size(48, 48).Shrink(0).Radius(16).Border(.5, c.Theme().Border).Center().Children(func() {
				glyph(c, "search-outline-regular", 24).TextColor(c.Theme().TextMuted)
			})
			ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
				appText(c, officialText(c, "命令面板")).FontSize(14).FontWeight(500).FixedLineHeight(20)
				appText(c, officialText(c, "搜索并运行命令，切换工作区或会话。")).FontSize(13).TextColor(c.Theme().TextMuted).FixedLineHeight(18).FillWidth()
			})
			glyph(c, "chevron-right-outline-regular", 14).TextColor(c.Theme().TextMuted)
		})
		if row.Clicked() {
			a.openPalette()
		}
	})
}

// pluginConfigurationGroup draws 内置插件配置: one card per served official
// plugins.item registration, in registration order (PluginManagerPage.tsx:1698-1700,
// 619-630). A card opens the same settings page the registration contributes
// (README.zh.md:92,104).
func (a *desktop) pluginConfigurationGroup(c *ui.Context) {
	items := a.servedPluginConfigurations()
	if len(items) == 0 {
		return
	}
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		appText(c, officialText(c, "内置插件配置")).FontSize(14).FontWeight(500).FixedLineHeight(22)
		ui.Column(c).FillWidth().Gap(2).Children(func() {
			for _, item := range items {
				item := item
				title := officialTextFrom(c, item.Owner, item.Title)
				description := officialTextFrom(c, item.Owner, item.Description)
				if item.ID == "ui-cua" {
					title = settingsSectionName(c, item.ID)
					description = localizedText(c, item.Description, "Allow the agent to operate desktop apps you approve.")
				}
				ui.Row(c.Key("plugin-row/" + item.ID)).FillWidth().AlignItems(ui.Center).Gap(16).Children(func() {
					// module.css:386-416: an 8px card inset, 14px between a 48px icon and
					// the name block, radius-xl 20, radius-lg 16 on the icon frame; the
					// name is 14/20 and the one-liner 13/18 in label-tertiary.
					row := ui.ButtonBase(c.Key("plugin-config/"+item.ID)).Row().Grow(1).MinWidth(0).Margin(0, -8).Padding(8).Gap(14).Radius(20).AlignItems(ui.Center).Label(title).Cursor(ui.CursorPointer)
					if row.Hovered() {
						row.Background(c.Theme().SurfaceHover)
					}
					row.Children(func() {
						ui.Box(c).Size(48, 48).Shrink(0).Radius(16).Border(.5, c.Theme().Border).Center().Children(func() { pluginConfigurationArtwork(c, item.ID) })
						ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
							appText(c, title).FontSize(14).FontWeight(500).FixedLineHeight(20).SingleLine()
							appText(c, description).FontSize(13).TextColor(c.Theme().TextMuted).FixedLineHeight(18).FillWidth().SingleLine()
						})
					})
					if row.Clicked() {
						a.openPluginSettings(item.ID)
					}
					if item.ID == "ui-cua" {
						entry, _ := a.settingsNamespace(item.ID)
						a.computerUseEnableSwitch(c, entry)
					}
				})
				if item.ID == "ui-cua" && a.settings.saveFailed[item.ID] {
					appText(c, localizedText(c, "设置未保存，请重试。", "Could not save. Try again.")).FontSize(13).TextColor(c.Theme().Danger)
				}
			}
		})
	})
}

// Terminal and loop paths are the release's PluginArtworkTerminal/Loop (web
// frontend index-BXV-oxvX.js). Search keeps its exact ring/handle geometry and uses
// a native SVG gradient because the browser artwork's foreignObject conic fill
// is not supported by the software SVG renderer.
var pluginConfigArtwork = func() map[string]*ui.SVG {
	const terminal = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 36 36" fill="none"><path d="M10 11L16.606 17.606C16.6841 17.6841 16.6841 17.8107 16.606 17.8888L10 24.4948" stroke="#679EFE" stroke-width="3.5"/><path d="M20.1211 24.4946H26.8685" stroke="#679EFE" stroke-width="3.5"/></svg>`
	const loop = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 36 36" fill="none"><path d="M18.0486 28.4901C12.0858 28.4901 7.25195 23.6562 7.25195 17.6934C13.2148 17.6934 18.0486 22.5272 18.0486 28.4901Z" fill="#A797FC"/><path d="M18.0486 6.89667C12.0858 6.89667 7.25195 11.7305 7.25195 17.6934C13.2148 17.6934 18.0486 12.8595 18.0486 6.89667Z" fill="url(#a)"/><path d="M18.0485 28.4901C24.0114 28.4901 28.8452 23.6562 28.8452 17.6934C22.8824 17.6934 18.0485 22.5272 18.0485 28.4901Z" fill="#4561EE"/><path d="M18.0485 6.89667C24.0114 6.89667 28.8452 11.7305 28.8452 17.6934C22.8824 17.6934 18.0485 12.8595 18.0485 6.89667Z" fill="#658EFF"/><defs><linearGradient id="a" x1="16.7911" y1="16.1655" x2="8.98192" y2="8.74289" gradientUnits="userSpaceOnUse"><stop stop-color="#A23AE7"/><stop offset="1" stop-color="#E2E2E2"/></linearGradient></defs></svg>`
	const search = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 36 36" fill="none"><path d="M26.5362 26.9865L22.3813 22.8317" stroke="#658EFF" stroke-width="3"/><circle cx="15.7661" cy="16.2159" r="6.2056" stroke="url(#a)" stroke-width="4"/><defs><linearGradient id="a" x1="9" y1="10" x2="23" y2="22" gradientUnits="userSpaceOnUse"><stop stop-color="#41e1ac"/><stop offset="1" stop-color="#658eff"/></linearGradient></defs></svg>`
	const computer = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 36 36" fill="none"><rect x="4" y="6" width="28" height="20" rx="4" fill="#679EFE"/><path d="M11 30H23" stroke="#679EFE" stroke-width="3" stroke-linecap="round"/><path d="M17 13L24 31L26 23L34 21Z" fill="#254B94" stroke="#FFFFFF" stroke-width="1.5" stroke-linejoin="round"/></svg>`
	result := map[string]*ui.SVG{}
	for id, source := range map[string]string{"shell": terminal, "agent-loop": loop, "web-search": search, "ui-cua": computer} {
		image, err := ui.ParseSVG([]byte(source))
		if err != nil {
			panic(err)
		}
		result[id] = image
	}
	return result
}()

func pluginConfigurationArtwork(c *ui.Context, id string) {
	if image := pluginConfigArtwork[id]; image != nil {
		ui.Image(c, image).Size(36, 36).Fit(ui.Contain)
		return
	}
	glyph(c, "plugin-artwork-subagent", 36)
}
