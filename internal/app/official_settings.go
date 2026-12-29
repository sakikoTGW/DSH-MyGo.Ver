package app

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"dsh-mygo/internal/plugins/shared/slots"
	"github.com/egoist/mygo/ui"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo"
)

// settingsDialogLayer is the official dialog card fill: --dsw-alias-bg-layer-2
// (SettingsRoot.module.css:123), which design-platform.css:334 resolves to
// neutral-bluish-850 #2c2c2e in dark and :182 to neutral-bluish-00 #ffffff in
// light. It is not the theme's control Surface, which is a shade lighter in
// dark and #f1f3f5 in light.
func settingsDialogLayer(c *ui.Context) ui.Color {
	if c.Theme().Dark {
		return ui.Hex("#2c2c2e")
	}
	return ui.Hex("#ffffff")
}

// settingsNavActive is the selected settings navigation cell:
// --dsw-specific-sidebar-nav-item-active (SettingsRoot.module.css:198-200),
// neutral-bluish-750 #43454a in dark (design-platform.css:473) and
// neutral-bluish-100 #ebeef2 in light (:322). The global activeRow is the
// palette selection and stays untouched.
func settingsNavActive(dark bool) ui.Color {
	if dark {
		return ui.Hex("#43454a")
	}
	return ui.Hex("#ebeef2")
}

// Official dialog mask. Dark --dsw-alias-bg-mask-1 is #00000080 (128/255 =
// .502); the 0.2.2 settings baseline reverse-solves to the same alpha.
const settingsDialogMaskAlpha = 128.0 / 255.0

type settingsState struct {
	saving                                 map[string]bool
	fieldTexts                             map[string]string
	fieldErrors                            map[string]string
	active, search, namespaceSearch        string
	loaded, loading, writable, hasDocument bool
	loadRetried                            bool
	error, notice, loadError               string
	namespaces                             []settingsNamespaceView
	drafts                                 map[string]map[string]any
	edits                                  map[string]map[string]settingsPathOp
	stale                                  map[string]bool
	// saveFailed marks the namespaces whose last mutation the Host did not
	// accept, so a contributed page can show the official save-failed copy
	// beside its save (SettingsForm.tsx:62).
	saveFailed                                    map[string]bool
	revision                                      uint64
	models                                        modelCatalogView
	modelsLoaded, modelsLoading                   bool
	modelsClient                                  *dsh.Client
	modelsInitializePending, modelsDefaultChecked bool
	modelsInitializeGeneration                    uint64
	modelsRevision                                uint64
	modelsError                                   string
	webProviders                                  *webProviderCatalog
	permissions                                   permissionCatalogView
	permissionsLoaded, permissionsLoading         bool
	permissionsError                              string
	presetDetails                                 map[string]*settingsAgentPresetDetailState
	// presetViewer holds the preset whose read-only composition viewer is open
	// (official AgentPresetSection.tsx:165-176 renders it as a modal).
	presetViewer string
	// presetGuide* hold the card's help dialog (模式说明 / 如何使用).
	presetGuideOpen               bool
	presetGuidePreset             string
	presetGuidePage               string
	presets                       []agentPresetView
	presetsLoaded, presetsLoading bool
	// pendingPresetDefault holds the newest card choice made while the
	// registry write was in flight; the settled write submits it next.
	pendingPresetDefault string
	// openedPanel is the shell panel a navigation row leaves settings for
	// (official 插件管理 closes the dialog and opens the plugin manager page);
	// it keeps the close handler from clearing that destination.
	openedPanel              string
	presetsError             string
	presetsStarted           time.Time
	fontSettingsOpen         bool
	dialogOpen, dialogActive bool
	permissionOpen           bool
	theme, locale            string
	openInAppChoice          string
	// The creation cost acknowledgement is shared by this client's Sessions.
	creationInfoDismissed bool
	// Desktop-owned General rows: update channel, update probe state and the
	// developer tools toggle all live in client preferences.
	updateChannel, updateStatus string
	updateLatest, updateError   string
	developerTools              bool
	// trajectoryAlways keeps the 轨迹 tab available even when the official
	// 显示代码工作视图 switch is off. Off unless the user opts in.
	trajectoryAlways bool
	trajectoryLoaded bool
	// Last confirmed ui-settings.enabled, independent of interactive HTML previews.
	codeView             *bool
	revealCodeView       bool
	pendingRuntimeDir    string
	runtimeDirPreference string
	shortcutsOpen        bool
	shortcutsQuery       string
	// modelSetupDismissed holds the provider routes whose first-run setup card
	// the user closed: dismissal is the card's own state, so the provider falls
	// back to an ordinary row for the rest of the session and reopens through
	// 编辑.
	// 官方：ModelsSection.tsx:270,298-308 —— dismissedSetup / closeSetup。
	modelSetupDismissed map[string]bool
	loadStarted         time.Time
}
type settingsNamespaceView struct {
	NS           string               `json:"ns"`
	Schema       json.RawMessage      `json:"schema"`
	Value        json.RawMessage      `json:"value"`
	Base         json.RawMessage      `json:"base"`
	AutoGenerate bool                 `json:"autoGenerate"`
	User         json.RawMessage      `json:"user"`
	Revision     int64                `json:"revision"`
	Secrets      []settingsSecretView `json:"secrets"`
}
type settingsSecretView struct {
	Path []string `json:"path"`
	Set  bool     `json:"set"`
}
type settingsDescribeView struct {
	Writable    bool                    `json:"writable"`
	HasDocument bool                    `json:"hasDocument"`
	Namespaces  []settingsNamespaceView `json:"namespaces"`
}
type settingsPathOp struct {
	Op    string   `json:"op"`
	Path  []string `json:"path"`
	Value any      `json:"value,omitempty"`
}
type modelCatalogView struct {
	Default struct {
		Provider        string `json:"provider"`
		Model           string `json:"model"`
		ReasoningEffort string `json:"reasoningEffort"`
	} `json:"default"`
	Groups []struct {
		ID     string `json:"id"`
		Name   string `json:"name"`
		Models []struct {
			ID        string `json:"id"`
			Name      string `json:"name"`
			Reasoning struct {
				DefaultEffort string `json:"defaultEffort"`
				Efforts       []struct {
					ID   string `json:"id"`
					Name string `json:"name"`
				} `json:"efforts"`
			} `json:"reasoning"`
		} `json:"models"`
	} `json:"groups"`
	Failures []struct {
		ID      string `json:"id"`
		Name    string `json:"name"`
		Message string `json:"message"`
	} `json:"failures"`
}
type permissionOptionView struct {
	Value       string `json:"value"`
	Name        string `json:"name"`
	Description string `json:"description"`
}
type permissionCatalogView struct {
	Options        []permissionOptionView `json:"options"`
	DefaultOptions []permissionOptionView `json:"defaultOptions"`
	DefaultPreset  string                 `json:"defaultPreset"`
}
type agentPresetView struct {
	ID          string `json:"id"`
	IsDefault   bool   `json:"isDefault"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Broken      string `json:"broken"`
}
type agentPresetListView struct {
	Presets []agentPresetView `json:"presets"`
}

func (a *desktop) openSettingsConfiguration(c *ui.Context) {
	path := a.nativeHostProfilePath()
	if _, err := os.Stat(path); err != nil {
		a.settings.error = fmt.Sprintf("%s: %v", settingsPageText(c, "无法打开配置文件"), err)
		return
	}
	if err := mygo.Shell.OpenPath(path); err != nil {
		a.settings.error = fmt.Sprintf("%s: %v", settingsPageText(c, "无法打开配置文件"), err)
	}
}

func (a *desktop) settingsDialogView(c *ui.Context) {
	s := &a.settings
	// Explicit plugin and namespace destinations remain valid outside the rail.
	if s.active == "" || !settingsSectionRegistered(s.active) && !strings.HasPrefix(s.active, "namespace:") {
		s.active = a.firstSettingsSection()
	}
	s.dialogOpen = true
	s.dialogActive = true
	viewportWidth, viewportHeight := c.Size()
	pageDialogBase(c, &s.dialogOpen, func(backdrop, panel ui.Element) {
		panel.Bind(&a.shortcutState().settingsDialog)
		backdrop.Background(ui.RGBA(0, 0, 0, settingsDialogMaskAlpha))
		// SettingsRoot.module.css:98-132,150-169,215-265: one 824x800 panel with
		// a 212px rail, a 54px title/header row and a 54px content header; the
		// options column pads 0 24 24 and scrolls on its own.
		panel.Column().Width(min(float32(824), viewportWidth-48)).Height(min(float32(800), viewportHeight-48)).
			MaxHeight(viewportHeight - 24).Radius(16).Clip().Background(settingsDialogLayer(c)).
			Label(settingsPageText(c, "设置"))
		panel.Children(func() {
			ui.Row(c).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
				// Rail column: the panel title shares the first row with the
				// content header; the cells start 10px under it.
				ui.Column(c).Width(min(float32(212), max(float32(144), viewportWidth-376))).Shrink(0).MinHeight(0).Children(func() {
					ui.Row(c).FillWidth().Height(54).Padding(22, 12, 8, 24).AlignItems(ui.Center).Children(func() {
						appText(c, settingsPageText(c, "设置")).FontSize(16).FontWeight(500).FixedLineHeight(24).Grow(1)
					})
					ui.Scroll(c).Grow(1).MinHeight(0).FillWidth().Children(func() {
						ui.Column(c).FillWidth().Padding(10, 12, 0).Gap(4).Children(func() { a.settingsNavRows(c, true) })
					})
				})
				// Content column: header actions and the compact close, then the
				// scrolling options body.
				ui.Column(c).Grow(1).MinWidth(0).MinHeight(0).Children(func() {
					ui.Row(c).FillWidth().Height(54).Padding(20, 14, 8, 10).AlignItems(ui.Start).Children(func() {
						ui.Spacer(c)
						// DesktopUpdateIndicator sits in the header actions before the
						// close control (SettingsRoot.tsx:103-108 renderSlot('settings.action')).
						a.settingsHeaderUpdateIndicator(c)
						profilePath := a.nativeHostProfilePath()
						_, profileErr := os.Stat(profilePath)
						// SettingsDocumentAction.tsx:35-49 renders the outline action only
						// once Host metadata confirms a document, so a deployment without
						// one shows no button at all. Outline sm: 32px high, 0 12 padding,
						// 13/20 copy, small radius, 0.5px l3 edge.
						if profileErr == nil {
							openConfig := ui.ButtonBase(c).Row().Height(32).Padding(0, 12).Radius(12).
								Border(.5, c.Theme().Border).AlignItems(ui.Center).Label(settingsPageText(c, "打开配置文件")).
								Cursor(ui.CursorPointer)
							if openConfig.Hovered() {
								openConfig.Background(c.Theme().SurfaceHover)
							}
							openConfig.Children(func() {
								appText(c, settingsPageText(c, "打开配置文件")).FontSize(13).FixedLineHeight(20)
							})
							if openConfig.Clicked() {
								a.openSettingsConfiguration(c)
							}
						}
						close := ui.ButtonBase(c).Size(28, 28).Center().Radius(8).Label(settingsPageText(c, "关闭")).
							Tooltip(settingsPageText(c, "关闭")).Cursor(ui.CursorPointer)
						if close.Hovered() {
							close.Background(c.Theme().SurfaceHover)
						}
						close.Children(func() { glyph(c, "close-outline-regular", 14) })
						if close.Clicked() {
							s.dialogOpen = false
						}
					})
					ui.Scroll(c).Grow(1).MinHeight(0).FillWidth().Children(func() {
						ui.Column(c).FillWidth().Padding(0, 24, 24).Children(func() {
							if id := a.plugins.SettingsPage; id != "" && id == a.settings.active {
								// A plugin item page opened over the plugin list opens
								// with DetailTop: its crumb, then the head row 32px
								// under it (PluginManagerPage.tsx:521-541; module.css
								// :1435-1480). Another settings destination visited
								// from the dialog's navigation leaves the item page.
								ui.Column(c).FillWidth().Children(func() { a.pluginItemCrumb(c) })
								a.pluginItemDetailHead(c)
							}
							a.settingsContent(c)
						})
					})
				})
			})
		})
	})
	s.dialogActive = false
	if !s.dialogOpen {
		destination := s.openedPanel
		a.closeSettings()
		if destination != "" {
			a.panel = destination
		}
	}
}

func (a *desktop) settingsView(c *ui.Context) {
	if a.settings.active == "" {
		a.settings.active = a.firstSettingsSection()
	}
	ui.Row(c).Grow(1).MinHeight(0).FillWidth().AlignItems(ui.Stretch).Children(func() {
		a.settingsNav(c)
		mainColor := c.Theme().Background
		mainRadius := float32(16)
		if a.settings.dialogActive {
			mainColor = settingsDialogLayer(c)
			mainRadius = 0
		}
		main := ui.Column(c).Grow(1).MinWidth(0).MinHeight(0).Radius(mainRadius, 0, 0, 0).Background(mainColor)
		main.Children(func() {
			ui.Scroll(c).Grow(1).MinHeight(0).FillWidth().Children(func() {
				ui.Column(c).FillWidth().AlignItems(ui.Center).Children(func() {
					maxWidth, padX, padTop, padBottom := float32(812), float32(36), float32(28), float32(36)
					if a.settings.dialogActive {
						// SettingsRoot.module.css:258-265: the options column pads
						// 0 24 24. The dialog's own 12px padding supplies the rest of
						// the 24px sides; the bottom is 12 + 12.
						maxWidth, padX, padTop, padBottom = 576, 12, 0, 12
					}
					body := ui.Column(c).FillWidth().MaxWidth(maxWidth).Padding(padTop, padX, padBottom).Gap(16).AlignItems(ui.Stretch)
					body.Children(func() { a.settingsContent(c) })
				})
			})
		})
	})
	a.settingsShortcutsDialog(c)
}
func (a *desktop) settingsNav(c *ui.Context) {
	s := &a.settings
	navWidth := float32(280)
	navColor := railChromeBackground
	if s.dialogActive {
		navWidth = 164
		navColor = settingsDialogLayer(c)
	}
	navTop, navHorizontal := float32(6), float32(12)
	if s.dialogActive {
		navTop, navHorizontal = 0, 0
	}
	nav := ui.Column(c).Width(navWidth).MinWidth(navWidth).MaxWidth(navWidth).FillHeight().Shrink(0).Padding(navTop, navHorizontal).Gap(14).Background(navColor)
	nav.Children(func() {
		if !s.dialogActive {
			closeLabel := settingsPageText(c, "关闭")
			back := ui.ButtonBase(c).Row().FillWidth().Height(36).Padding(6, 10).Gap(8).Radius(10).Label(closeLabel).Cursor(ui.CursorPointer).Justify(ui.Start)
			if back.Hovered() {
				back.Background(c.Theme().SurfaceHover)
			}
			back.Children(func() {
				glyph(c, "chevron-left-outline-regular", 16)
				appText(c, closeLabel).FontSize(14).FixedLineHeight(22)
			})
			if back.Clicked() {
				a.closeSettings()
			}
			searchLabel := settingsPageText(c, "搜索")
			search := ui.TextInputBase(c, &s.search).Label(searchLabel).Placeholder(searchLabel).FillWidth().Height(36).Padding(0, 10).Radius(8)
			search.Changed()
		}
		ui.Scroll(c).Grow(1).MinHeight(0).FillWidth().Children(func() {
			ui.Column(c).FillWidth().Gap(4).Children(func() { a.settingsNavRows(c, s.dialogActive) })
		})
	})
}

// settingsNavRows renders the section cells. SettingsRoot.module.css:171-200
// keeps the modal cells at 40px with 9/16/9/12 padding and a 12px radius; the
// full-page navigation keeps its wider sidebar-style row.
func (a *desktop) settingsNavRows(c *ui.Context, dialog bool) {
	s := &a.settings
	for _, row := range slots.SettingsSections() {
		// The official settings shell keeps its modal navigation to the sections
		// that live there. `openSettings('account')` from the account launcher
		// remains a supported destination, and the section joins that navigation
		// only while an account is signed in.
		if dialog && !a.settingsSectionVisible(row) {
			continue
		}
		label := settingsSectionName(c, row.ID)
		if label == row.ID && row.Title != "" {
			label = row.Title
		}
		if s.search != "" && !strings.Contains(strings.ToLower(label+" "+row.ID), strings.ToLower(s.search)) {
			continue
		}
		active := s.active == row.ID
		var button ui.Element
		if dialog {
			button = ui.ButtonBase(c).Row().FillWidth().Height(40).Padding(9, 16, 9, 12).Gap(8).Radius(12).Label(label).Cursor(ui.CursorPointer).Justify(ui.Start)
		} else {
			button = ui.ButtonBase(c).Row().FillWidth().Height(40).Padding(0, 12).Gap(8).Radius(12).Label(label).Cursor(ui.CursorPointer).Justify(ui.Start)
		}
		if active {
			button.Background(settingsNavActive(c.Theme().Dark))
		} else if button.Hovered() {
			button.Background(c.Theme().SurfaceHover)
		}
		button.Children(func() {
			if row.Icon != "" {
				glyph(c, row.Icon, 16)
			}
			// One line, ellipsized: a plugin ID can be longer than the
			// 212 DIP modal navigation, and a wrapped label overflows the fixed
			// 40 DIP row and covers its neighbours (and their hits).
			t := appText(c, label).FontSize(14).FixedLineHeight(22).SingleLine().Grow(1).MinWidth(0).Shrink(1)
			if active {
				t.FontWeight(500)
			}
		})
		if button.Clicked() {
			if row.OpensPanel != "" {
				if row.OpensPanel == "plugins" {
					a.openPluginsList()
				} else {
					a.closeSettings()
					a.panel = row.OpensPanel
				}
				return
			}
			a.navigateSettings(row.ID)
		}
	}
	if s.loaded {
		for _, entry := range s.namespaces {
			id := "namespace:" + entry.NS
			label := settingsNamespaceLabel(entry.NS)
			if s.search == "" || !strings.Contains(strings.ToLower(label+" "+entry.NS+" "+string(entry.Schema)), strings.ToLower(s.search)) {
				continue
			}
			if ui.Button(c.Key(id), label).Label(label + " " + entry.NS).FillWidth().Height(36).Clicked() {
				a.navigateSettings(id)
			}
		}
	}
}
func (a *desktop) settingsContent(c *ui.Context) {
	s := &a.settings
	if s.active == "" {
		s.active = a.firstSettingsSection()
	}
	rendered := false
	for _, section := range slots.SettingsSections() {
		if section.ID != s.active {
			continue
		}
		if s.active == "general" {
			// ui-settings-general GeneralSection.module.css:4-8: the General page
			// is one column of rows with no gap between them; each row carries
			// its own 16px vertical padding and its bottom rule.
			ui.Column(c).FillWidth().Children(func() { section.Render(c, a) })
		} else {
			section.Render(c, a)
		}
		rendered = true
		break
	}
	if !rendered {
		a.settingsNamespacePage(c, s.active)
	}
	if s.error != "" {
		appText(c, s.error).FontSize(13).TextColor(c.Theme().Danger).FillWidth().Selectable()
	}
	if s.notice != "" {
		appText(c, s.notice).FontSize(13).TextColor(c.Theme().Success).FillWidth()
	}
}

// HostRenderBuiltinSection renders the page bodies the shell still owns while
// MyGo-UI migrates them into its package. Registered sections bridge here.
func (a *desktop) HostRenderBuiltinSection(c *ui.Context, id string) bool {
	s := &a.settings
	switch id {
	case "general":
		if !s.dialogActive {
			appText(c, settingsSectionName(c, "general")).FontSize(18).FontWeight(500)
		}
		a.settingsChatImportRow(c)
		a.settingsGeneral(c)
		a.settingsDesktopRows(c)
	case "models":
		// ModelsSection.module.css:14-27: the page renders its own 16/24 title over
		// a 14/22 tertiary introduction.
		appText(c, settingsSectionName(c, "models")).FontSize(16).FixedLineHeight(24).FontWeight(500)
		if a.settingsLoadState(c) {
			a.settingsModels(c)
		}
	case "agent-presets":
		appText(c, settingsSectionName(c, "agent-presets")).FontSize(18).FontWeight(500)
		small(c, officialTextFrom(c, "dsh-client-ui-agent-preset", "选择 Agent 的工具和工作方式。日常任务用「标准模式」，扩展 DSH 的能力用「创造模式」。")).FontSize(13).FillWidth()
		a.settingsAgentPresets(c)
	case "plugins":
		appText(c, settingsSectionName(c, "plugins")).FontSize(18).FontWeight(500)
		a.settingsPluginForms(c)
	case "plugin-inventory":
		// ui-settings-plugins owns this page: PluginsSettingsSection.tsx:47-51 and
		// PluginsSettingsSection.module.css:3-21 put an 18/600 heading, its 13px
		// intro and the contributed tab panel in one column with a 12px gap
		// (`.section`), the panel itself 2px under the intro (`.panel`).
		ui.Column(c).FillWidth().Gap(12).Children(func() {
			appText(c, settingsSectionName(c, "plugin-inventory")).FontSize(18).FontWeight(600)
			small(c, officialTextFrom(c, "dsh-client-ui-settings-plugins", "查看内置部署的插件列表")).FontSize(13).FillWidth()
			ui.Column(c).FillWidth().Padding(2, 0, 0).Children(func() { a.settingsPluginManager(c) })
		})
	case "all-settings":
		appText(c, settingsSectionName(c, "all-settings")).FontSize(18).FontWeight(500)
		a.settingsAllForms(c)
	case "account":
		a.settingsChatImportRow(c)
		a.accountSettings(c)
	case "shell":
		// ui-settings-shell 的终端页：shell 命名空间的命令超时与单流输出上限。
		a.settingsTerminalPage(c)
	case "agent-loop":
		// ui-settings-agent-loop 的 Agent 循环页：agent-loop 命名空间的并行工具调用数。
		a.settingsAgentLoopPage(c)
	case "ui-cua":
		a.settingsComputerUse(c)
	case "subagent":
		// ui-settings-subagent 的子智能体页：subagent 与 subagent-model-selection-settings。
		a.settingsSubagentPage(c)
	case "web-search":
		// ui-settings-web-search 的网页搜索与获取页：web、web-deepseek-api、web-search-deepseek。
		a.settingsWebSearchPage(c)
	default:
		return false
	}
	return true
}
func (a *desktop) settingsGeneral(c *ui.Context) {
	if !a.settingsLoadState(c) {
		return
	}
	// The General page stacks its rows in settings.general.item order:
	// 权限 (-20) → 语言 (0) → 外观 (10) → 字号 (11) → 工作步骤 (12) →
	// 显示代码工作视图 (15) → 快捷键 (16) → 网页链接 (17) → 繁忙时发送 (20) →
	// 性能与用量 (30) → 个性化推荐 (40) → Session Log (90) → 更新渠道 (95) →
	// 当前版本 (100). The orders come from ui-permission-presets/src/client/index.ts:169-175
	// (permission -20), locale/src/client/index.ts:622-629 (language 0),
	// ui-theme/src/client/index.ts:630-637 (appearance 10) and :639-653
	// (font-size 11), ui-chat/src/client/apply.ts:201-227 (transcript 12), and
	// ui-settings-general/src/client/index.ts:86 (developer-tools 15),
	// :114-117 (desktop-update-channel 95), :102 (current-version 100); the web
	// baseline (official-reference/web-baseline/13-settings-general-0.2.2.png)
	// draws that order with row rules at 231/334/555/670/786/901/1017/1129
	// device pixels, and scripts/test-admin-desktop.mjs:334-339 checks the
	// windowed dialog for the 外观 row.
	//
	// Every one of those rows registers unconditionally and GeneralSection.tsx:14-19
	// renders every settings.general.item contribution, so none of them depends on
	// a window or on the Host serving its namespace. A namespace the Host does not
	// serve keeps its client-owned row with the official default and read-only
	// controls (AppearanceRow.tsx:42-63, LanguageRow.tsx:30-64,
	// PermissionRow.tsx:58-63) instead of leaving the column blank; only the
	// plugin-manager section reads a served document.
	a.settingsGeneralPermission(c, a.settingsGeneralEntry("permission"))
	a.settingsLanguageRow(c, a.settingsGeneralEntry("locale"))
	theme := a.settingsGeneralEntry("ui-theme")
	a.settingsAppearanceRow(c, theme)
	a.settingsOfficialTypography(c, theme)
	a.settingsGeneralConversationOptions(c)
	a.settingsTrajectoryRow(c)
}

// settingsGeneralEntry returns the Host-served namespace, or an empty entry when
// the document does not carry it. The row then renders its official default and
// settingsNamespaceServed keeps its controls read-only.
func (a *desktop) settingsGeneralEntry(ns string) settingsNamespaceView {
	if entry, ok := a.settingsNamespace(ns); ok {
		return entry
	}
	return settingsNamespaceView{NS: ns}
}

// settingsNamespaceServed reports whether settings.describe carried the
// namespace, so a default row cannot pretend to persist a Host-less write.
func (a *desktop) settingsNamespaceServed(ns string) bool {
	_, ok := a.settingsNamespace(ns)
	return ok
}
func (a *desktop) settingsNamespace(ns string) (settingsNamespaceView, bool) {
	for _, entry := range a.settings.namespaces {
		if entry.NS == ns {
			return entry, true
		}
	}
	return settingsNamespaceView{}, false
}

// settingsPluginManager renders the plugin-manager settings destination. The
// official entry shows the same manager sections as the plugin page: installed
// bundles, experimental bundles and the built-in inventory.
//
// The page carries no toolbar: PluginsSettingsSection.tsx:47-51 renders only the
// heading, the intro and the contributed tab panel, and the 0.2.2 baseline
// (official-reference/web-baseline/15-settings-builtin-0.2.2.png) shows the
// inventory page without Refresh, Add plugin or a source view. Those actions
// belong to the surfaces that own them — the plugin manager page's head toolbar
// (PluginManagerPage.tsx:1700-1731 in 0.2.2, :1737-1785 upstream) and a bundle's
// 来源信息 section (:356-370 SourceSection) — and the sources dialog keeps its
// own Discover entry (pluginDiscoverView).
func (a *desktop) settingsPluginManager(c *ui.Context) {
	p := &a.plugins
	if p.Status == "" {
		a.loadPlugins()
	}
	a.checkPluginInventoryTimeout(time.Now())
	if p.Error != "" {
		appText(c, "无法读取插件："+p.Error).FontSize(13).TextColor(c.Theme().Danger).FillWidth().Selectable()
	}
	if p.Loading {
		a.pluginInventorySkeleton(c)
		return
	}
	// Official settings page order: installed bundles, built-in configuration,
	// then experimental bundles.
	a.pluginBundleGroup(c, "已安装插件", p.listedBundles(false), false)
	settingsSectionTitle(c, "内置插件配置")
	a.pluginsInventoryView(c)
	a.pluginBundleGroup(c, "实验性插件", p.listedBundles(true), true)
}

func (a *desktop) settingsAgentPresets(c *ui.Context) {
	a.loadAgentPresets()
	s := &a.settings
	// The preset roster read never answers in a deployment whose bridge cannot
	// serve it; without a budget the page would sit on the loading row forever.
	// Report the official error row after the same 8s the settings document uses.
	if s.presetsLoading && !s.presetsStarted.IsZero() && time.Since(s.presetsStarted) > 8*time.Second {
		s.presetsLoading, s.presetsLoaded = false, true
		s.presetsError = "读取超时"
	}
	if s.presetsLoading && len(s.presets) == 0 {
		small(c, officialText(c, "正在读取 Agent 预设…"))
		return
	}
	if s.presetsError != "" && len(s.presets) == 0 {
		small(c, "无法读取 Agent 预设："+s.presetsError).FillWidth()
		if ui.Button(c, officialText(c, "重试")).Height(32).Clicked() {
			s.presetsLoaded, s.presetsError = false, ""
			a.loadAgentPresets()
		}
		return
	}
	if len(s.presets) == 0 {
		small(c, officialText(c, "当前部署没有提供 Agent 预设。")).FillWidth()
		return
	}
	// Official layout: built-in preset cards in a two-column grid, then the
	// custom group with its create entry. Selecting a card sets the new-session
	// default; the current default carries the 默认 badge.
	// AgentPresetSection.tsx:106 keeps the roster on screen and reports a
	// refresh failure above it instead of replacing the cards.
	if s.presetsError != "" {
		small(c, "无法刷新 Agent 预设："+s.presetsError).FillWidth()
		if ui.Button(c, officialText(c, "重试")).Height(32).Clicked() {
			s.presetsError = ""
			a.reloadAgentPresets()
		}
	}
	selected := a.settingsAgentPresetSelectedDefault()
	settingsSectionTitle(c, "内置")
	for i := 0; i < len(s.presets); i += 2 {
		index := i
		ui.Row(c).FillWidth().Gap(12).Margin(0, 0, 10).AlignItems(ui.Stretch).Children(func() {
			a.agentPresetCard(c, s.presets[index], s.presets[index].ID == selected)
			if index+1 < len(s.presets) {
				a.agentPresetCard(c, s.presets[index+1], s.presets[index+1].ID == selected)
			}
		})
	}
	// AgentPresetSection.tsx:150-156 puts the 查看配置 control inside each card's
	// foot, so the page renders no separate trigger row.
	settingsSectionTitle(c, "自定义")
	create := ui.ButtonBase(c).Row().FillWidth().Height(44).Radius(16).Center().
		Border(1, c.Theme().Border).BorderStyle(ui.BorderDashed).Label(officialText(c, "让 Agent 帮我创建预设模式")).Cursor(ui.CursorPointer)
	if create.Hovered() {
		create.Background(c.Theme().SurfaceHover)
	}
	create.Children(func() {
		appText(c, officialText(c, "+  让 Agent 帮我创建预设模式")).FontSize(14).FixedLineHeight(22)
	})
	if create.Clicked() {
		a.startAgentPresetCreator()
	}
	a.settingsAgentPresetViewer(c)
	a.settingsAgentPresetGuideDialog(c)
}

func (a *desktop) startAgentPresetCreator() {
	if a.client == nil || a.project.Path == "" {
		a.settings.error = "请先连接一个项目，再创建 Agent 预设。"
		return
	}
	if a.opening {
		a.settings.error = "正在打开项目，请稍候。"
		return
	}
	a.settings.notice, a.settings.error = "", ""
	a.sendAfterOpen = false
	a.openSessionWithPreset("", "cordis", func() {
		a.activeTab = ""
		a.closeSettings()
	}, func(message string) {
		a.settings.error = message
	})
}

func (a *desktop) settingsPluginsTabs(c *ui.Context) {
	ui.Row(c).FillWidth().Gap(6).Children(func() {
		config := ui.Button(c, officialText(c, "配置")).Height(32).Padding(0, 12)
		if a.settings.active == "plugins" {
			config.Background(c.Theme().SurfacePressed)
		}
		if config.Clicked() {
			a.navigateSettings("plugins")
		}
		inventory := ui.Button(c, officialText(c, "内置插件")).Height(32).Padding(0, 12)
		if a.settings.active == "plugin-inventory" {
			inventory.Background(c.Theme().SurfacePressed)
		}
		if inventory.Clicked() {
			a.navigateSettings("plugin-inventory")
		}
	})
}

func (a *desktop) settingsPluginForms(c *ui.Context) {
	s := &a.settings
	if !a.settingsLoadState(c) {
		return
	}
	if s.loading {
		small(c, officialText(c, "正在读取官方插件设置…"))
		return
	}
	known := make([]settingsNamespaceView, 0, len(s.namespaces))
	for _, item := range s.namespaces {
		if !settingsGeneralNamespace(item.NS) {
			known = append(known, item)
		}
	}
	if len(known) == 0 {
		small(c, officialText(c, "当前 profile 没有可编辑的官方插件设置。")).FillWidth()
		return
	}
	for _, item := range known {
		entry := item
		settingsSectionTitle(c, settingsNamespaceLabel(entry.NS))
		a.settingsNamespaceForm(c, entry)
	}
}
func settingsGeneralNamespace(ns string) bool {
	switch ns {
	case "ui-theme", "permission", "ui-chat", "ui-conversation", "locale", "ui-settings", "ui-settings-account":
		return true
	}
	return false
}
func settingsNamespaceLabel(ns string) string {
	switch ns {
	case "ui-cua":
		return "自动电脑操作"
	case "agent-loop":
		return "Agent 循环"
	case "permission":
		return "权限预设"
	case "agent-preset-registry":
		return "Agent 预设默认项"
	case "agent-default-model":
		return "默认模型"
	case "session-log-deepseek":
		return "Session Log"
	case "subagent", "subagent-model-selection-settings":
		return "子代理"
	case "web", "web-search-deepseek", "web-deepseek-api":
		return "网页搜索"
	case "ui-theme":
		return "外观与字号"
	case "ui-chat":
		return "对话显示"
	case "ui-conversation":
		return "输入行为"
	case "locale":
		return "语言"
	case "ui-settings", "ui-settings-account":
		return "界面设置"
	case "pwsh-sandbox":
		return "PowerShell 沙箱"
	case "plugin-market":
		return "插件市场"
	default:
		return strings.TrimPrefix(ns, "llm-")
	}
}
func settingsMap(value any) map[string]any                    { result, _ := value.(map[string]any); return result }
func settingsMeta(field map[string]any) map[string]any        { return settingsMap(field["meta"]) }
func settingsSchemaRefs(schema map[string]any) map[string]any { return settingsMap(schema["refs"]) }
func settingsSchemaNode(refs map[string]any, ref any) map[string]any {
	return settingsMap(refs[fmt.Sprint(ref)])
}
func settingsSchemaRoot(schema map[string]any) map[string]any {
	return settingsSchemaNode(settingsSchemaRefs(schema), schema["uid"])
}
func settingsFieldLabel(key string, field map[string]any) string {
	meta := settingsMeta(field)
	for _, name := range []string{"label", "title"} {
		if text, ok := meta[name].(string); ok && text != "" {
			return text
		}
	}
	return settingsLocalizedField(key)
}
func settingsFieldHint(field map[string]any) string {
	meta := settingsMeta(field)
	if text, ok := meta["description"].(string); ok {
		return text
	}
	if text, ok := meta["hint"].(string); ok {
		return text
	}
	return ""
}
func settingsUnionOptions(refs map[string]any, field map[string]any) []string {
	list, ok := field["list"].([]any)
	if !ok {
		return nil
	}
	result := make([]string, 0, len(list))
	for _, ref := range list {
		node := settingsSchemaNode(refs, ref)
		if value, ok := node["value"].(string); ok {
			result = append(result, value)
		}
	}
	return result
}
func settingsValueAt(root map[string]any, path []string) any {
	var value any = root
	for _, key := range path {
		switch object := value.(type) {
		case map[string]any:
			value = object[key]
		case []any:
			index, err := strconv.Atoi(key)
			if err != nil || index < 0 || index >= len(object) {
				return nil
			}
			value = object[index]
		default:
			return nil
		}
	}
	return value
}
func settingsSetValueAt(root map[string]any, path []string, value any) {
	settingsValueReplace(root, path, value)
}
func settingsSecretPath(secrets []settingsSecretView, path []string) bool {
	for _, secret := range secrets {
		if len(secret.Path) == len(path) {
			match := true
			for i, key := range path {
				if secret.Path[i] != key {
					match = false
					break
				}
			}
			if match {
				return true
			}
		}
	}
	return false
}
func settingsSecretSet(secrets []settingsSecretView, path []string) bool {
	for _, secret := range secrets {
		if len(secret.Path) == len(path) {
			match := true
			for i, key := range path {
				if secret.Path[i] != key {
					match = false
					break
				}
			}
			if match {
				return secret.Set
			}
		}
	}
	return false
}

func (a *desktop) settingsNamespaceForm(c *ui.Context, entry settingsNamespaceView, skip ...map[string]bool) {
	s := &a.settings
	if s.drafts == nil {
		s.drafts = map[string]map[string]any{}
	}
	if s.edits == nil {
		s.edits = map[string]map[string]settingsPathOp{}
	}
	schema := settingsOrderedSchema(entry.Schema)
	root := settingsSchemaRoot(schema)
	if s.drafts[entry.NS] == nil {
		var value map[string]any
		_ = json.Unmarshal(entry.Value, &value)
		if value == nil {
			value = map[string]any{}
		}
		s.drafts[entry.NS] = value
	}
	refs := settingsSchemaRefs(schema)
	if root == nil || root["type"] != "object" {
		// Unknown SDK schema versions still expose each effective property;
		// the official service remains responsible for validation on save.
		dict := map[string]any{}
		refs = map[string]any{}
		for key := range s.drafts[entry.NS] {
			dict[key], refs[key] = key, map[string]any{"type": "any"}
		}
		for _, secret := range entry.Secrets {
			if len(secret.Path) == 1 {
				key := secret.Path[0]
				dict[key], refs[key] = key, map[string]any{"type": "string"}
			}
		}
		root = map[string]any{"type": "object", "dict": dict}
	}
	dict := settingsMap(root["dict"])
	if len(dict) == 0 {
		small(c, officialText(c, "当前配置没有可编辑字段。"))
	}
	for _, key := range settingsSchemaKeys(root) {
		ref := dict[key]
		if len(skip) > 0 && skip[0][key] {
			continue
		}
		node := settingsSchemaNode(refs, ref)
		if node != nil {
			a.settingsSchemaField(c.Key(settingsPathKey(entry.NS, []string{key})), entry, refs, []string{key}, key, node, 0)
		}
	}
	if len(s.edits[entry.NS]) > 0 {
		ui.Row(c).FillWidth().Gap(8).Margin(8, 0, 0).Children(func() {
			if s.stale[entry.NS] {
				small(c, officialText(c, "服务端设置已变化，请放弃修改后重新载入。")).TextColor(c.Theme().Warning).Grow(1)
			} else {
				ui.Spacer(c)
			}
			if ui.Button(c, officialText(c, "放弃修改")).Height(32).Clicked() {
				delete(s.edits, entry.NS)
				a.clearSettingsFieldDrafts(entry.NS)
				delete(s.stale, entry.NS)
				a.ensureSettingsLoaded(true)
			}
			if ui.PrimaryButton(c, "保存").Height(32).Disabled(!s.writable || s.stale[entry.NS] || s.saving[entry.NS] || a.settingsFieldsInvalid(entry.NS)).Clicked() {
				a.saveSettingsNamespace(entry)
			}
		})
	} else if !s.writable {
		small(c, officialText(c, "此 profile 为只读，无法修改设置。"))
	}
}
func (a *desktop) settingsSchemaField(c *ui.Context, entry settingsNamespaceView, refs map[string]any, path []string, key string, node map[string]any, depth int) {
	s := &a.settings
	if settingsSecretPath(entry.Secrets, path) {
		ui.Column(c.Key(settingsPathKey(entry.NS, path))).FillWidth().Gap(4).Padding(8, 0).Disabled(!s.writable || s.saving[entry.NS]).Children(func() {
			appText(c, settingsFieldLabel(key, node)).FontSize(13).FontWeight(500)
			a.settingsSecretField(c, entry, path, key, node)
		})
		return
	}
	if depth > 12 {
		a.settingsJSONField(c, entry, path, settingsFieldLabel(key, node), depth)
		return
	}
	typ := fmt.Sprint(node["type"])
	if typ == "object" {
		dict := settingsMap(node["dict"])
		settingsSectionTitle(c, settingsFieldLabel(key, node))
		for _, child := range settingsSchemaKeys(node) {
			ref := dict[child]
			childNode := settingsSchemaNode(refs, ref)
			if childNode != nil {
				a.settingsSchemaField(c, entry, refs, append(append([]string{}, path...), child), child, childNode, depth+1)
			}
		}
		return
	}
	if typ == "const" {
		return
	}
	label := settingsFieldLabel(key, node)
	value := settingsValueAt(s.drafts[entry.NS], path)
	if value == nil {
		value = settingsMeta(node)["default"]
		if value == nil {
			value = node["value"]
		}
	}
	ui.Column(c).FillWidth().Gap(4).Padding(8, 0).Disabled(!s.writable || s.saving[entry.NS]).Children(func() {
		if typ != "boolean" {
			appText(c, label).FontSize(13).FontWeight(500)
		}
		switch typ {
		case "boolean":
			v, _ := value.(bool)
			if ui.Checkbox(c, &v, label).Changed() {
				a.stageSettingPath(entry.NS, path, v)
			}
		case "number", "integer":
			fallback := ""
			if value != nil {
				fallback = fmt.Sprint(value)
			}
			text := a.settingFieldText(entry.NS, path, fallback)
			input := ui.TextInput(c, &text).Label(label).FillWidth().Height(34)
			if input.Changed() {
				a.rememberSettingText(entry.NS, path, text)
				if number, err := settingsNumberValue(text, typ, node); err == nil {
					a.setSettingsFieldError(entry.NS, path, "")
					a.stageSettingPath(entry.NS, path, number)
				} else {
					a.setSettingsFieldError(entry.NS, path, err.Error())
				}
			}
		case "string":
			if choices := settingsUnionOptions(refs, node); len(choices) > 0 {
				selected := fmt.Sprint(value)
				input := ui.Select(c, &selected, choices).FillWidth().Height(34)
				if input.Changed() {
					a.stageSettingPath(entry.NS, path, selected)
				}
			} else {
				text, _ := value.(string)
				input := ui.TextInput(c, &text).Label(label).FillWidth().Height(34)
				if input.Changed() {
					a.stageSettingPath(entry.NS, path, text)
				}
			}
		case "union":
			a.settingsUnionField(c, entry, refs, path, key, node, depth)
		case "array":
			a.settingsArrayField(c, entry, refs, path, label, node, depth)
		case "dict":
			a.settingsDictionaryField(c, entry, refs, path, label, node, depth)
		default:
			a.settingsJSONField(c, entry, path, label, depth)
		}
		if message := s.fieldErrors[settingsPathKey(entry.NS, path)]; message != "" {
			appText(c, message).FontSize(12).TextColor(c.Theme().Danger)
		}
		var user map[string]any
		_ = json.Unmarshal(entry.User, &user)
		if settingsValueAt(user, path) != nil || settingsSecretSet(entry.Secrets, path) {
			if ui.Button(c, officialText(c, "恢复默认")).Label("恢复默认 " + label).Height(26).Clicked() {
				a.resetSettingPath(entry, path)
			}
		}
		if hint := settingsFieldHint(node); hint != "" {
			small(c, hint).FontSize(12).FillWidth().MaxLines(3)
		}
	})
}
func (a *desktop) settingsSecretField(c *ui.Context, entry settingsNamespaceView, path []string, key string, node map[string]any) {
	label := settingsFieldLabel(key, node)
	text := a.settingFieldText(entry.NS, path, "")
	input := ui.TextInput(c, &text).Password().Label(label).Placeholder(officialText(c, "留空则保持已存储的密钥")).FillWidth().Height(34)
	if input.Changed() {
		a.rememberSettingText(entry.NS, path, text)
		if text != "" {
			a.stageSettingPath(entry.NS, path, text)
		} else {
			delete(a.settings.edits[entry.NS], settingsPathKey(entry.NS, path))
		}
	}
	if settingsSecretSet(entry.Secrets, path) {
		small(c, officialText(c, "已配置密钥；留空保持不变。"))
		if ui.Button(c, officialText(c, "恢复默认")).Label("恢复默认 " + label).Height(26).Clicked() {
			a.resetSettingPath(entry, path)
		}
	}
}
func (a *desktop) stageSettingPath(ns string, path []string, value any) {
	if a.settings.edits == nil {
		a.settings.edits = map[string]map[string]settingsPathOp{}
	}
	if a.settings.edits[ns] == nil {
		a.settings.edits[ns] = map[string]settingsPathOp{}
	}
	if a.settings.drafts == nil {
		a.settings.drafts = map[string]map[string]any{}
	}
	if a.settings.drafts[ns] == nil {
		a.settings.drafts[ns] = map[string]any{}
	}
	root := a.settings.drafts[ns]
	opPath := append([]string{}, path...)
	for i := 0; i < len(path); i++ {
		if _, ok := settingsValueAt(root, path[:i]).([]any); ok {
			opPath = append([]string{}, path[:i]...)
			break
		}
	}
	settingsSetValueAt(root, path, value)
	if len(opPath) != len(path) {
		value = settingsValueAt(root, opPath)
	}
	for existingKey, existing := range a.settings.edits[ns] {
		if settingsPathPrefix(existing.Path, opPath) && existing.Op == "set" {
			existing.Value = settingsValueAt(root, existing.Path)
			a.settings.edits[ns][existingKey] = existing
			return
		}
		if settingsPathPrefix(opPath, existing.Path) {
			delete(a.settings.edits[ns], existingKey)
		}
	}
	key := settingsPathKey(ns, opPath)
	a.settings.edits[ns][key] = settingsPathOp{Op: "set", Path: opPath, Value: value}
}
func (a *desktop) stageSetting(ns, key string, value any) {
	a.stageSettingPath(ns, []string{key}, value)
}
func (a *desktop) saveSettingsNamespace(entry settingsNamespaceView) {
	if !a.settings.writable || a.settings.stale[entry.NS] || len(a.settings.edits[entry.NS]) == 0 || a.settings.saving[entry.NS] || a.settingsFieldsInvalid(entry.NS) {
		return
	}
	if entry.NS == "permission" {
		value := settingsValueAt(a.settings.drafts[entry.NS], []string{"defaultPreset"})
		if value == "danger-full-access" {
			a.confirmPermissionChange("danger-full-access", true, func() { a.commitSettingsNamespace(entry) })
			return
		}
	}
	a.commitSettingsNamespace(entry)
}

func (a *desktop) commitSettingsNamespace(entry settingsNamespaceView) {
	if !a.settings.writable || a.settings.stale[entry.NS] || len(a.settings.edits[entry.NS]) == 0 || a.settings.saving[entry.NS] || a.settingsFieldsInvalid(entry.NS) {
		return
	}
	if a.settings.saving == nil {
		a.settings.saving = map[string]bool{}
	}
	a.settings.saving[entry.NS] = true
	a.settings.notice, a.settings.error = "", ""
	delete(a.settings.saveFailed, entry.NS)
	ops := make([]settingsPathOp, 0, len(a.settings.edits[entry.NS]))
	for _, op := range a.settings.edits[entry.NS] {
		ops = append(ops, op)
	}
	a.adminCall("settings", "mutate", []any{entry.NS, ops, entry.Revision}, func(raw json.RawMessage, err error) {
		a.settings.saving[entry.NS] = false
		if err != nil {
			a.settings.error = err.Error()
			a.settingsPagesSaveFailed(entry.NS)
			return
		}
		updated, value, decodeErr := settingsMutationResult(raw, entry.NS)
		if decodeErr != nil {
			a.settings.error = "无法确认设置保存结果：" + decodeErr.Error()
			a.settingsPagesSaveFailed(entry.NS)
			return
		}
		for i := range a.settings.namespaces {
			if a.settings.namespaces[i].NS == updated.NS {
				a.settings.namespaces[i] = updated
			}
		}
		a.settings.drafts[updated.NS] = value
		a.clearSettingsFieldDrafts(updated.NS)
		a.syncOfficialClientPreferences()
		a.saveClientPreferences()
		delete(a.settings.edits, updated.NS)
		delete(a.settings.stale, updated.NS)
		delete(a.settings.saveFailed, updated.NS)
		a.settings.notice = "设置已保存。"
		a.publishNativeConfigForms()
	})
}

// settingsPagesSaveFailed records that the Host did not accept a namespace's
// last mutation, so the contributed page keeps showing the official copy for a
// refused save beside its drafts (SettingsForm.tsx:62, ui-primitives
// SettingsForm.module.css:23-30). The raw failure stays in settings.error.
func (a *desktop) settingsPagesSaveFailed(ns string) {
	// The plugin switches commit immediately. Never retry a rejected permission
	// change alongside a later, unrelated switch.
	if ns == "ui-cua" {
		delete(a.settings.edits, ns)
		delete(a.settings.drafts, ns)
	}
	if a.settings.saveFailed == nil {
		a.settings.saveFailed = map[string]bool{}
	}
	a.settings.saveFailed[ns] = true
}
func (a *desktop) clientThemePreference() string {
	if cfg := a.settings.drafts["ui-theme"]; cfg != nil {
		if theme, ok := cfg["preference"].(string); ok {
			switch theme {
			case "system", "light", "dark":
				return theme
			}
		}
	}
	if a.settings.theme == "" && a.stateDir != "" {
		a.loadClientPreferences()
	}
	switch a.settings.theme {
	case "system", "light", "dark":
		return a.settings.theme
	default:
		return "dark"
	}
}

func (a *desktop) clientTheme() string {
	if a.nativeTheme != nil {
		if scheme, ok := a.nativeTheme.customColorScheme(); ok {
			return scheme
		}
	}
	if cfg := a.settings.drafts["ui-theme"]; cfg != nil {
		if theme, ok := cfg["preference"].(string); ok {
			switch theme {
			case "dark", "light":
				return theme
			case "system":
				return nativeSystemTheme()
			}
		}
	}
	switch a.settings.theme {
	case "light":
		return "light"
	case "system":
		return nativeSystemTheme()
	}
	return "dark"
}
func (a *desktop) applyClientPreferences(c *ui.Context) {
	a.loadClientPreferences()
	if id := officialLanguageID(a.settings.locale); a.window != nil && id != "" && officialLanguageID(c.Locale()) != id {
		mygo.App.SetLocale(id)
	}
	if a.clientTheme() == "light" {
		applyOfficialClientChromeGlobals(c, false)
		t := *ui.LightTheme()
		t.Background = ui.Hex("#ffffff")
		t.Text = ui.Hex("#0f1115")
		t.TextMuted = ui.Hex("#62666d")
		t.Font = "Segoe UI, Microsoft YaHei"
		t.FontSize = bodySize
		t.Radius = smallRadius
		a.applyOfficialTypography(&t)
		c.SetTheme(&t)
		return
	}
	applyOfficialClientChromeGlobals(c, true)
	t := *workbenchTheme
	a.applyOfficialTypography(&t)
	c.SetTheme(&t)
}

// applyOfficialClientChromeGlobals publishes the shell-wide colour globals the
// chrome, sidebar and settings shell read before the host display palette runs.
// Each value is an official design-platform alias, not a literal of our own:
//
//   - railBackground / railChromeBackground: --dsw-specific-sidebar-fill
//     (design-platform.css:320 light neutral-bluish-50 #f9fafb, :471 dark
//     neutral-bluish-900 #1b1b1c).
//   - activeRow: --dsw-specific-sidebar-nav-item-active (:322 light
//     neutral-bluish-100 #ebeef2, :473 dark neutral-bluish-750 #43454a).
//   - labelSecondary / labelCaption: --dsw-alias-label-secondary and
//     --dsw-alias-label-caption (design-platform.css:260/250 light,
//     :412/402 dark) through the theme owner's hostDisplayAliases.
func applyOfficialClientChromeGlobals(c *ui.Context, dark bool) {
	aliases := hostDisplayAliases(dark)
	railBackground = settingsSidebarFill(dark)
	railChromeBackground = railBackground
	activeRow = settingsNavActive(dark)
	labelSecondary = aliases.LabelSecondary
	labelCaption = aliases.LabelCaption
}

// settingsSidebarFill is --dsw-specific-sidebar-fill for the active appearance:
// neutral-bluish-900 #1b1b1c dark, neutral-bluish-50 #f9fafb light.
func settingsSidebarFill(dark bool) ui.Color {
	if dark {
		return ui.Hex("#1b1b1c")
	}
	return ui.Hex("#f9fafb")
}
func (a *desktop) preferencesPath() string {
	return filepath.Join(a.stateDir, "client-preferences.json")
}
func (a *desktop) loadClientPreferences() {
	a.loadTrajectoryPreference()
	if a.settings.theme != "" {
		return
	}
	a.settings.theme = "dark"
	a.settings.locale = "zh-CN"
	if a.stateDir == "" {
		return
	}
	data, err := os.ReadFile(a.preferencesPath())
	if err != nil {
		return
	}
	var p struct {
		Theme                 string         `json:"theme"`
		Locale                string         `json:"locale"`
		UpdateChannel         string         `json:"updateChannel"`
		DeveloperTools        bool           `json:"developerTools"`
		CodeView              *bool          `json:"codeView,omitempty"`
		RuntimeDir            string         `json:"runtimeDir"`
		OpenInAppChoice       string         `json:"openInAppChoice"`
		SidebarFilesSearch    map[string]any `json:"sidebarFilesSearch"`
		CreationInfoDismissed bool           `json:"creationInfoDismissed"`
	}
	if json.Unmarshal(data, &p) != nil {
		return
	}
	if p.Theme == "system" || p.Theme == "light" || p.Theme == "dark" {
		a.settings.theme = p.Theme
	}
	if p.Locale != "" {
		a.settings.locale = p.Locale
	}
	if p.UpdateChannel == updateChannelStable || p.UpdateChannel == updateChannelNightly {
		a.settings.updateChannel = p.UpdateChannel
	}
	a.settings.developerTools = p.DeveloperTools
	a.settings.codeView = p.CodeView
	a.settings.runtimeDirPreference = p.RuntimeDir
	a.settings.openInAppChoice = p.OpenInAppChoice
	a.settings.creationInfoDismissed = p.CreationInfoDismissed
	a.loadFilesSearchPreferences(p.SidebarFilesSearch)
}

// loadTrajectoryPreference reads the desktop-only 始终显示轨迹 option once,
// independently of the theme guard in loadClientPreferences. Absent means off,
// which keeps the official code-view gate as the default.
func (a *desktop) loadTrajectoryPreference() {
	if a.settings.trajectoryLoaded {
		return
	}
	a.settings.trajectoryLoaded = true
	if a.stateDir == "" {
		return
	}
	data, err := os.ReadFile(a.preferencesPath())
	if err != nil {
		return
	}
	var p struct {
		TrajectoryAlways *bool `json:"trajectoryAlways"`
	}
	if json.Unmarshal(data, &p) != nil || p.TrajectoryAlways == nil {
		return
	}
	a.settings.trajectoryAlways = *p.TrajectoryAlways
}
func (a *desktop) saveClientPreferences() error {
	a.loadClientPreferences()
	return a.saveClientPreferencesWithUpdateChannel(a.settings.updateChannel)
}

// Channel callers pass the candidate separately: no in-memory selection is
// published until this atomic filesystem write has completed successfully.
func (a *desktop) saveClientPreferencesWithUpdateChannel(channel string) error {
	return a.saveClientPreferencesWithUpdateChannelAndPruneFilesSearch(channel, false)
}

func (a *desktop) saveClientPreferencesWithUpdateChannelAndPruneFilesSearch(channel string, pruneEmptyFilesSearch bool) error {
	a.loadClientPreferences()
	owner := a.rightbarWindowRoot()
	owner.loadClientPreferences()
	data, err := json.MarshalIndent(struct {
		Theme                 string         `json:"theme"`
		Locale                string         `json:"locale"`
		UpdateChannel         string         `json:"updateChannel,omitempty"`
		DeveloperTools        bool           `json:"developerTools"`
		CodeView              *bool          `json:"codeView,omitempty"`
		RuntimeDir            string         `json:"runtimeDir,omitempty"`
		OpenInAppChoice       string         `json:"openInAppChoice,omitempty"`
		SidebarFilesSearch    map[string]any `json:"sidebarFilesSearch,omitempty"`
		CreationInfoDismissed bool           `json:"creationInfoDismissed"`
		TrajectoryAlways      bool           `json:"trajectoryAlways"`
	}{a.settings.theme, a.settings.locale, channel, a.settings.developerTools, a.settings.codeView, a.settings.runtimeDirPreference, a.settings.openInAppChoice, a.savedFilesSearchPreferences(), owner.settings.creationInfoDismissed, a.settings.trajectoryAlways}, "", "  ")
	if err == nil {
		// Preserve deployment-owned and future fields (including mandatory policy)
		// rather than replacing them with this version's subset of preferences.
		data, err = mergeClientPreferenceFields(a.preferencesPath(), data)
	}
	if err == nil && pruneEmptyFilesSearch && len(a.savedFilesSearchPreferences()) == 0 {
		// An empty Files book means all workspaces are at defaults; unlike unknown
		// deployment fields, this app-owned override must be removed from disk.
		var fields map[string]json.RawMessage
		if err = json.Unmarshal(data, &fields); err == nil {
			delete(fields, "sidebarFilesSearch")
			data, err = json.MarshalIndent(fields, "", "  ")
		}
	}
	if err == nil {
		err = writeStateFile(a.preferencesPath(), data, 0o600)
	}
	if err != nil {
		a.settings.error = "保存本机显示偏好失败：" + err.Error()
	}
	return err
}
func settingsSectionTitle(c *ui.Context, title string) {
	ui.Column(c).FillWidth().Margin(12, 0, 0).Children(func() { appText(c, title).FontSize(15).FontWeight(500) })
	horizontalRule(c)
}

func (a *desktop) ensureSettingsLoaded(force bool) {
	s := &a.settings
	if s.loading || (s.loaded || s.loadError != "") && !force {
		return
	}
	s.loading = true
	s.loadError = ""
	s.loadStarted = time.Now()
	s.revision++
	rev := s.revision
	a.adminCall("settings", "describe", nil, func(raw json.RawMessage, err error) {
		if s.revision != rev {
			return
		}
		s.loading = false
		if err != nil {
			s.loadError = err.Error()
			return
		}
		var result settingsDescribeView
		if err := json.Unmarshal(raw, &result); err != nil {
			s.loadError = err.Error()
			return
		}
		s.writable, s.hasDocument = result.Writable, result.HasDocument
		s.namespaces = result.Namespaces
		if !a.settingsNamespaceServed(settingsWebLocale) {
			s.webProviders = nil
		}
		if s.drafts == nil {
			s.drafts = map[string]map[string]any{}
		}
		if s.edits == nil {
			s.edits = map[string]map[string]settingsPathOp{}
		}
		if s.stale == nil {
			s.stale = map[string]bool{}
		}
		for _, ns := range result.Namespaces {
			var value map[string]any
			_ = json.Unmarshal(ns.Value, &value)
			if len(s.edits[ns.NS]) == 0 {
				s.drafts[ns.NS] = value
			}
		}
		a.syncOfficialClientPreferences()
		s.loaded, s.loadRetried = true, false
		a.publishNativeConfigForms()
	})
}
func (a *desktop) settingsDocumentChanged() {
	a.refreshNativeConfigForms()
	a.invalidateModelCatalog()
	if !a.settings.loaded {
		return
	}
	for ns, edits := range a.settings.edits {
		if len(edits) > 0 {
			a.settings.stale[ns] = true
		}
	}
	a.settings.loaded = false
	a.ensureSettingsLoaded(true)
}
func (a *desktop) invalidateModelCatalog() {
	a.settings.modelsRevision++
	a.settings.modelsLoaded = false
	a.settings.modelsError = ""
}

// requestAccountDefaultModel uses the official login initializer; the Host owns
// API-key precedence and the account model's default reasoning effort.
func (a *desktop) requestAccountDefaultModel() {
	a.settings.modelsInitializePending = true
	a.settings.modelsInitializeGeneration = a.account.detailsGeneration
	a.invalidateModelCatalog()
	a.loadModelCatalog()
}

func (a *desktop) loadModelCatalog() {
	s := &a.settings
	if s.modelsClient != a.client {
		// Model capabilities belong to one Host generation, just like the
		// official ModelCatalogDirectory. A replaced Host must not reuse them.
		s.modelsClient = a.client
		s.models = modelCatalogView{}
		s.modelsLoaded, s.modelsLoading, s.modelsDefaultChecked = false, false, false
		a.invalidateModelCatalog()
	}
	if a.client == nil || s.modelsLoading {
		return
	}
	client := a.client
	if s.modelsInitializePending && s.modelsInitializeGeneration != a.account.detailsGeneration {
		s.modelsInitializePending = false
	}
	if s.modelsInitializePending {
		accountGeneration := s.modelsInitializeGeneration
		s.modelsInitializePending = false
		s.modelsDefaultChecked, s.modelsLoading = true, true
		a.adminCall("session", "initializeDefaultModel", nil, func(_ json.RawMessage, err error) {
			if client != a.client || client != s.modelsClient {
				return
			}
			s.modelsLoading = false
			a.invalidateModelCatalog()
			if err != nil && accountGeneration == a.account.detailsGeneration {
				s.modelsLoaded, s.modelsDefaultChecked = true, false
				s.modelsError = "默认模型初始化失败：" + err.Error()
				return
			}
			a.loadModelCatalog()
		})
		return
	}
	if s.modelsLoaded {
		return
	}
	s.modelsLoading = true
	revision := s.modelsRevision
	a.adminCall("session", "modelCatalog", nil, func(raw json.RawMessage, err error) {
		if client != a.client || client != s.modelsClient {
			return
		}
		s.modelsLoading = false
		if revision != s.modelsRevision {
			return
		}
		s.modelsLoaded = true
		if err != nil {
			s.modelsError = err.Error()
			return
		}
		var catalog modelCatalogView
		if err := json.Unmarshal(raw, &catalog); err != nil {
			s.modelsError = err.Error()
			return
		}
		s.models, s.modelsError = catalog, ""
		// Older native builds skipped the login initializer. Repair only an
		// unavailable deployment default, through the same official operation;
		// an explicit Session selection stays owned by the Session projection.
		if !s.modelsDefaultChecked && catalog.needsAccountDefaultInitialization() {
			a.requestAccountDefaultModel()
		}
	})
}

func (catalog modelCatalogView) needsAccountDefaultInitialization() bool {
	for _, failure := range catalog.Failures {
		if failure.ID == catalog.Default.Provider {
			return false
		}
	}
	accountAvailable := false
	for _, group := range catalog.Groups {
		if group.ID == "deepseek-account" && len(group.Models) > 0 {
			accountAvailable = true
		}
		for _, model := range group.Models {
			if group.ID == catalog.Default.Provider && model.ID == catalog.Default.Model {
				return false
			}
		}
	}
	return accountAvailable
}
func (a *desktop) selectModel(provider, model, effort string) {
	a.withChatSelectionSession("切换模型", func(sessionID string, client *dsh.Client) {
		a.runAdminRequest(client, a.modelSelectionRequest(sessionID, client, sessionSelectedModel{
			Provider: provider, Model: model, ReasoningEffort: effort,
		}))
	})
}

func (a *desktop) modelSelectionRequest(sessionID string, client *dsh.Client, choice sessionSelectedModel) adminRequest {
	previous := a.modelLabel
	arg := map[string]any{"sessionId": sessionID, "provider": choice.Provider, "model": choice.Model}
	if choice.ReasoningEffort != "" {
		arg["reasoningEffort"] = choice.ReasoningEffort
	}
	current := a.beginChatSelection(sessionID, client, "modelSelection", &a.modelRequest)
	return adminRequest{service: "session", method: "selectModel", args: []any{arg}, done: func(raw json.RawMessage, err error) {
		active, projected := current()
		if !active {
			return
		}
		if err != nil {
			a.showSelectionFailure("切换模型", err)
			return
		}
		var result struct {
			Selected sessionSelectedModel `json:"selected"`
		}
		if json.Unmarshal(raw, &result) != nil || result.Selected.Provider == "" || result.Selected.Model == "" {
			a.showSelectionFailure("切换模型", fmt.Errorf("DSH 未返回选中的模型"))
			return
		}
		selected := result.Selected
		meta := a.sessionState()
		if projected {
			if meta.ModelSelection == nil || meta.ModelSelection.Next == nil || *meta.ModelSelection.Next != selected {
				return
			}
		} else {
			if meta.ModelSelection == nil {
				meta.ModelSelection = &sessionModelSelection{}
			}
			meta.ModelSelection.Next = &selected
			a.syncSessionState(meta)
		}
		// DSH also saves the confirmed selection as the default for new sessions.
		a.settings.models.Default = selected
		a.modelLabel = selected.Model
		a.trackProductEvent("model_switch", map[string]any{
			"session_id": sessionID, "switch_from": previous, "switch_to": selected.Model,
		})
		a.clearSelectionFailure("切换模型")
	}}
}
func (a *desktop) loadPermissionCatalog() {
	s := &a.settings
	if s.permissionsLoaded || s.permissionsLoading {
		return
	}
	s.permissionsLoading = true
	a.adminCall("permissionPresets", "catalog", nil, func(raw json.RawMessage, err error) {
		s.permissionsLoading = false
		if err != nil {
			s.permissionsError = err.Error()
			return
		}
		if err := json.Unmarshal(raw, &s.permissions); err != nil {
			s.permissionsError = err.Error()
			return
		}
		s.permissionsLoaded = true
	})
}
func (a *desktop) loadAgentPresets() {
	s := &a.settings
	if s.presetsLoaded || s.presetsLoading {
		return
	}
	s.presetsLoading = true
	s.presetsStarted = time.Now()
	a.adminCall("agentPresets", "list", nil, func(raw json.RawMessage, err error) {
		s.presetsLoading = false
		if err != nil {
			// Stop retrying on every render; the retry button clears this.
			s.presetsLoaded = true
			s.presetsError = err.Error()
			return
		}
		var result agentPresetListView
		if err := json.Unmarshal(raw, &result); err != nil {
			s.presetsLoaded = true
			s.presetsError = err.Error()
			return
		}
		// A late answer still replaces the timeout row it raced with.
		s.presetsError = ""
		s.presets = result.Presets
		s.presetsLoaded = true
	})
}

// reloadAgentPresets re-reads the roster after a committed default write, as
// ui-agent-preset's section store does once its save lands
// (ui-agent-preset/src/client/section-store.ts:107-111). The cards keep
// rendering the roster read earlier while this read is in flight.
func (a *desktop) reloadAgentPresets() {
	if a.settings.presetsLoading {
		return
	}
	a.settings.presetsError = ""
	a.settings.presetsLoaded = false
	a.loadAgentPresets()
}
func (a *desktop) selectAgentPreset(id string) {
	a.withChatSelectionSession("切换 Agent 预设", func(sessionID string, client *dsh.Client) {
		a.runAdminRequest(client, a.agentPresetRequest(sessionID, client, id))
	})
}

func (a *desktop) agentPresetRequest(sessionID string, client *dsh.Client, id string) adminRequest {
	current := a.beginChatSelection(sessionID, client, "agentPreset", &a.presetRequest)
	return adminRequest{service: "agentPresets", method: "select", args: []any{sessionID, id}, done: func(raw json.RawMessage, err error) {
		active, projected := current()
		if !active {
			return
		}
		if err != nil {
			a.showSelectionFailure("切换 Agent 预设", err)
			return
		}
		var selected string
		if json.Unmarshal(raw, &selected) != nil || selected == "" {
			a.showSelectionFailure("切换 Agent 预设", fmt.Errorf("DSH 未返回选中的预设"))
			return
		}
		meta := a.sessionState()
		if projected && meta.AgentPreset != selected {
			return
		}
		meta.AgentPreset = selected
		a.syncSessionState(meta)
		a.settings.notice = "已为当前会话选择 Agent 预设。"
		a.clearSelectionFailure("切换 Agent 预设")
	}}
}

// agentPresetLabel is ui-agent-preset's AgentPresetLabel in the session header:
// read-only chrome that names the mode the Session runs (14px glyph, 12px
// tertiary text on the secondary fill, AgentPresetLabel.module.css). The choice
// itself belongs to the new-session screen, so the header offers no menu.
func (a *desktop) agentPresetLabel(c *ui.Context) {
	a.loadAgentPresets()
	preset := a.currentAgentPreset()
	if preset.ID == "" {
		return
	}
	label, description := localizedAgentPresetCopy(c, preset)
	// AgentPresetLabel.module.css: static chrome, never a control: 22px high,
	// 12/22 tertiary text, 14px glyph, 4px gap, 180px cap and the subtle
	// --dsw-alias-fill-tsp-secondary fill. A session's composition is fixed
	// once its conversation starts; the choice lives on the new-session screen.
	fill := ui.RGBA(0, 0, 0, 0.04)
	if c.Theme().Dark {
		fill = ui.RGBA(255, 255, 255, 0.06)
	}
	labelView := ui.Row(c).Height(22).MaxWidth(180).Padding(0, 2, 0, 0).Gap(4).
		Radius(4).AlignItems(ui.Center).Background(fill).Label(label)
	if description != "" {
		labelView.Tooltip(description)
	} else {
		labelView.Tooltip(label)
	}
	labelView.Children(func() {
		glyph(c, "agent-preset-outline-regular", 14).TextColor(labelCaption)
		appText(c, label).FontSize(12).FixedLineHeight(22).SingleLine().
			TextColor(c.Theme().TextMuted).MinWidth(0)
		if preset.isBuiltinChat() {
			appText(c, localizedText(c, "仅网页工具", "Web tools only")).FontSize(12).FixedLineHeight(22).
				SingleLine().TextColor(c.Theme().TextMuted).MinWidth(0)
		}
	})
}
func (a *desktop) permissionLabel(c *ui.Context) string {
	current := a.sessionMeta.PermissionPreset
	if current == "auto" {
		return officialTextFrom(c, settingsPermissionLocale, "自动审查")
	}
	for _, option := range a.settings.permissions.Options {
		if option.Value == current {
			name := option.Name
			if name == "" {
				name = current
			}
			return displayPermissionPreset(c, current, name, true)
		}
	}
	if current != "" {
		return displayPermissionPreset(c, current, current, true)
	}
	return officialTextFrom(c, settingsPermissionLocale, "权限")
}
func (a *desktop) permissionMenu(c *ui.Context) {
	s := &a.settings
	a.loadPermissionCatalog()
	current := a.sessionMeta.PermissionPreset
	label := a.permissionLabel(c)
	description := a.permissionDescription(c, current)
	trigger := ui.ButtonBase(c.Key("conversation-permission-selector")).Row().
		Height(28).Padding(0, 4, 0, 12).Gap(4).MaxWidth(220).Radius(8).
		AlignItems(ui.Center).Label(label).Cursor(ui.CursorPointer).
		TextColor(labelSecondary)
	if description != "" {
		trigger.Tooltip(description)
	}
	if trigger.Hovered() {
		// PermissionSelect.module.css:21-25 — interactive-bg-hover.
		trigger.Background(c.Theme().SurfaceHover)
	}
	trigger.Children(func() {
		// PermissionSelect.tsx:185-188: the trigger carries the Medium glyph at
		// the 16px size from .triggerIcon svg (PermissionSelect.module.css:42-45).
		if icon := permissionGlyphName(current, permissionSurfaceTrigger); icon != "" {
			glyph(c, icon, 16).TextColor(labelSecondary)
		}
		// PermissionSelect.module.css:87-97: the container is the composer
		// row, not the card; its content box is the card less the row's 8px
		// side padding. At 460px and below the mode text collapses and only
		// the icon stays.
		if a.composerCardWidth(c)-2*composerRowSidePad > composerPermissionLabelWidth {
			appText(c, label).FontSize(13).FontWeight(500).FixedLineHeight(20).
				MinWidth(0).Shrink(1).SingleLine().TextColor(labelSecondary)
		}
		// PermissionSelect.module.css:78-101: label-caption chevron that turns
		// 180° over 120ms while the menu is open.
		chevron := glyph(c, "chevron-down-outline-regular", 14).TextColor(labelCaption)
		target := float32(0)
		if s.permissionOpen {
			target = 180
		}
		chevron.Rotate(chevron.Animate("permission-chevron", target, 120*time.Millisecond))
	})
	if trigger.Clicked() {
		s.permissionOpen = !s.permissionOpen
	}
	open := s.permissionOpen
	a.permissionMenuCard(c, trigger, &open, current)
	s.permissionOpen = open
}

// permissionGlyphName maps a permission preset to the official artwork
// (PermissionSelect.tsx:30-40): menu rows carry the Regular stroke, the trigger
// the Medium one. Host-configured presets outside the shipped four get none.
type permissionSurface int

const (
	permissionSurfaceMenu permissionSurface = iota
	permissionSurfaceTrigger
)

func permissionGlyphName(value string, surface permissionSurface) string {
	var regular, medium string
	switch value {
	case "read-only":
		regular, medium = "permission-read-only-regular", "permission-read-only-medium"
	case "workspace-write":
		regular, medium = "permission-workspace-write", "permission-workspace-write-medium"
	case "danger-full-access":
		regular, medium = "permission-full-access-regular", "permission-full-access-medium"
	case "auto":
		regular, medium = "permission-auto-review-regular", "permission-auto-review-medium"
	default:
		return ""
	}
	if surface == permissionSurfaceTrigger {
		return medium
	}
	return regular
}

// permissionDescription is the trigger's tooltip: PermissionSelect.tsx:181
// passes optionDescription, the preset's own description, and the shipped Auto
// option's locale copy (ui-permission-presets locales.ts accessZh
// auto.description).
func (a *desktop) permissionDescription(c *ui.Context, value string) string {
	for _, option := range a.settings.permissions.Options {
		if option.Value == value && option.Description != "" {
			return option.Description
		}
	}
	if value == "auto" {
		return officialTextFrom(c, settingsPermissionLocale, "无沙箱运行；每次原生工具调用和 PTC 内层调用前由同一模型进行实验性审查。")
	}
	return ""
}

// permissionMenuCard is PermissionSelect's Menu (PermissionSelect.tsx:168-194):
// a MenuSurface card above the trigger with one checkable row per catalog
// option. The official menu shows icon + label + the Auto badge only; the
// option description is the trigger's tooltip, not a row subtitle
// (PermissionSelect.tsx:107-123).
func (a *desktop) permissionMenuCard(c *ui.Context, trigger ui.Element, open *bool, current string) {
	s := &a.settings
	ui.PopoverBase(c, trigger, open, func(panel ui.Element) {
		// Menu side="top" (PermissionSelect.tsx:174): above the trigger, 4px
		// clear of it (Menu.module.css:60-65).
		panel.AttachTo(trigger, ui.AnchorTopStart, ui.AnchorBottomStart).Margin(0, 0, 4, 0)
		viewportWidth, _ := c.Size()
		card := settingsMenuCard(c, panel).MinWidth(min(float32(144), viewportWidth-24)).
			MaxWidth(min(float32(360), viewportWidth-24))
		card.Children(func() {
			if !s.permissionsLoaded {
				settingsMenuNote(c, officialTextFrom(c, settingsPermissionLocale, "正在读取权限选项…"))
				return
			}
			if s.permissionsError != "" {
				settingsMenuNote(c, officialTextFrom(c, settingsPermissionLocale, "权限目录不可用：")+s.permissionsError)
				return
			}
			for _, option := range s.permissions.Options {
				item := option
				name := permissionOptionLabel(c, item)
				badge := ""
				if item.Value == "auto" {
					badge = officialTextFrom(c, settingsPermissionLocale, "EXP")
				}
				row := settingsMenuItemKeyed(c, item.Value, name, permissionGlyphName(item.Value, permissionSurfaceMenu), badge, current == item.Value)
				if row.Clicked() {
					*open = false
					if item.Value == current {
						return
					}
					a.selectPermissionPreset(item.Value)
				}
			}
		})
	})
}

// permissionOptionLabel is the menu row's copy: the locale-owned names of the
// shipped presets, and the catalog's name for host-configured ones
// (PermissionSelect.tsx:42-49, presentation.ts).
func permissionOptionLabel(c *ui.Context, option permissionOptionView) string {
	if option.Value == "auto" {
		return officialTextFrom(c, settingsPermissionLocale, "自动审查")
	}
	name := option.Name
	if name == "" {
		name = option.Value
	}
	return displayPermissionPreset(c, option.Value, name, true)
}

func (a *desktop) selectPermissionPreset(presetID string) {
	a.confirmPermissionChange(presetID, false, func() { a.commitPermissionPreset(presetID) })
}

func (a *desktop) commitPermissionPreset(presetID string) {
	a.withChatSelectionSession("切换权限", func(sessionID string, client *dsh.Client) {
		go func() {
			ctx, cancel := context.WithTimeout(a.appContext(), 60*time.Second)
			defer cancel()
			execution, err := executePermissionPresetCommand(ctx, client, sessionID, presetID)
			if a.ctx != nil && a.ctx.Err() != nil {
				return
			}
			a.window.Update(func() {
				if a.client != client || a.sessionID != sessionID {
					return
				}
				a.applyPermissionPresetCommandResult(sessionID, execution, err)
			})
		}()
	})
}

type permissionPresetCommandClient interface {
	ExecuteCommand(ctx context.Context, sessionID, line string, attachments []dsh.AttachmentRef) (*dsh.CommandExecution, error)
}

func executePermissionPresetCommand(ctx context.Context, client permissionPresetCommandClient, sessionID, presetID string) (*dsh.CommandExecution, error) {
	if client == nil {
		return nil, fmt.Errorf("DSH 尚未连接，无法执行权限切换命令")
	}
	// /permission carries no attachments; the empty list is what the official
	// client sends for a plain invocation (commands/index.ts:360-366).
	return client.ExecuteCommand(ctx, sessionID, "/permission "+presetID, nil)
}

func (a *desktop) applyPermissionPresetCommandResult(sessionID string, execution *dsh.CommandExecution, err error) {
	if err != nil {
		a.showSelectionFailure("切换权限", err)
		return
	}
	if execution == nil {
		a.showSelectionFailure("切换权限", fmt.Errorf("Host 未识别 /permission 命令"))
		return
	}
	if execution.Result.Kind == "error" {
		detail := strings.TrimSpace(execution.Result.Text)
		if detail == "" {
			detail = "Host 拒绝切换权限预设"
		}
		a.showSelectionFailure("切换权限", fmt.Errorf("%s", detail))
		return
	}
	if execution.Result.Kind != "success" {
		a.showSelectionFailure("切换权限", fmt.Errorf("无法确认权限切换结果：Host 返回未知结果类型 %q", execution.Result.Kind))
		return
	}

	if a.sessionMetas == nil {
		a.sessionMetas = make(map[string]*sessionMeta)
	}
	meta := a.sessionMetas[sessionID]
	if meta == nil {
		metaCopy := a.sessionMeta
		meta = &metaCopy
		a.sessionMetas[sessionID] = meta
	}
	if _, projected := meta.seqs["permissions"]; !projected {
		currentValue := permissionPresetReplyCurrentValue(execution.Result.Text)
		if currentValue == "" {
			a.showSelectionFailure("切换权限", fmt.Errorf("无法确认权限切换结果：Host 未返回权限投影或有效的 currentValue"))
			return
		}
		meta.PermissionPreset = currentValue
	}
	a.syncSessionState(meta)
	a.clearSelectionFailure("切换权限")
}

// Permission projections are authoritative when served. A Host without that
// projection may return the legacy confirmation shape in the command text.
func permissionPresetReplyCurrentValue(text string) string {
	var result struct {
		CurrentValue string `json:"currentValue"`
	}
	if json.Unmarshal([]byte(text), &result) != nil {
		return ""
	}
	return strings.TrimSpace(result.CurrentValue)
}
func (a *desktop) currentSelectedModel() sessionSelectedModel {
	if a.sessionMeta.ModelSelection != nil {
		if next := a.sessionMeta.ModelSelection.Next; next != nil {
			return *next
		}
	}
	return sessionSelectedModel{Provider: a.settings.models.Default.Provider, Model: a.settings.models.Default.Model, ReasoningEffort: a.settings.models.Default.ReasoningEffort}
}
func (a *desktop) modelMenu(c *ui.Context) {
	s := &a.settings
	a.loadModelCatalog()
	current := a.currentSelectedModel()
	if current.Model == "" {
		current.Provider, current.Model, current.ReasoningEffort = s.models.Default.Provider, s.models.Default.Model, s.models.Default.ReasoningEffort
	}
	// The official trigger names the directory's model and carries the
	// reasoning effort beside it (ModelSelect.tsx L440-452, .trigger/
	// .triggerEffort): 「DeepSeek-V4.1-Flash High」, never another provider's
	// metadata for a shared model ID.
	modelName, effortLabel := current.Model, ""
	if model, ok := a.selectedPickerModel(current); ok {
		modelName = model.name
		effort := current.ReasoningEffort
		if effort == "" {
			effort = model.defaultEffort
		}
		// The official directory retains a saved effort ID even when the
		// current adapter no longer advertises its display name.
		effortLabel = effort
		for _, level := range model.efforts {
			if level.ID != effort {
				continue
			}
			effortLabel = level.Name
			if effortLabel == "" {
				effortLabel = level.ID
			}
			break
		}
	}
	label := modelName
	if label == "" {
		if !s.modelsLoaded {
			label = officialTextFrom(c, "dsh-client-ui-model-selection", "正在加载模型…")
		} else {
			label = officialTextFrom(c, "dsh-client-ui-model-selection", "请选择模型")
		}
	}
	tooltip := label
	if modelName != "" && effortLabel != "" {
		tooltip = modelName + " · " + effortLabel
	}
	aria := label
	if modelName != "" {
		if effortLabel == "" {
			aria = strings.ReplaceAll(officialText(c, "选择模型，当前 {model}"), "{model}", modelName)
		} else {
			aria = strings.ReplaceAll(strings.ReplaceAll(officialText(c, "选择模型，当前 {model}，推理等级 {effort}"), "{model}", modelName), "{effort}", effortLabel)
		}
	}
	// ModelSelect.module.css:9-32,69-80: a 28px chip, padding 0 4 0 8, gap 4,
	// cap 360, radius 8, 13/20 in label-secondary. When the composer row cannot
	// hold the expanded trigger, the text is replaced by the model glyph while
	// the chevron and the accessible name stay.
	compact := a.composerModelCompact(c, label, effortLabel)
	button := ui.ButtonBase(c.Key("conversation-model-selector")).Row().Height(28).MaxWidth(360).
		MinWidth(0).Shrink(1).Padding(0, 4, 0, 8).Gap(4).Radius(8).AlignItems(ui.Center).Label(aria).
		Tooltip(tooltip).Cursor(ui.CursorPointer).TextColor(labelSecondary)
	if button.Hovered() {
		// ModelSelect.module.css:34-38 — interactive-bg-hover.
		button.Background(c.Theme().SurfaceHover)
	}
	button.Children(func() {
		if compact {
			// ModelSelect.module.css:69-73: the Models glyph replaces the text
			// when the composer row cannot fit it.
			glyph(c, "data-outline-regular", 16).TextColor(labelSecondary)
		} else {
			appText(c, label).FontSize(13).FontWeight(400).FixedLineHeight(20).
				MinWidth(0).Shrink(1).SingleLine().TextColor(labelSecondary)
			if modelName != "" && effortLabel != "" {
				// ModelSelect.module.css:60-67: the effort keeps the caption tone and
				// absorbs the whole deficit before the model name loses a pixel.
				appText(c, effortLabel).FontSize(13).FixedLineHeight(20).
					MinWidth(0).Shrink(1000).SingleLine().TextColor(labelCaption)
			}
		}
		// ModelSelect.module.css:82-90: label-caption chevron, 180° over 120ms
		// while the card is open.
		chevron := glyph(c, "chevron-down-outline-regular", 14).TextColor(labelCaption)
		target := float32(0)
		if a.modelPicker.open {
			target = 180
		}
		chevron.Rotate(chevron.Animate("model-chevron", target, 120*time.Millisecond))
	})
	// The trigger opens the model card (ModelSelect.tsx): 模型 / 推理等级 /
	// 智能体团队协作 rows, each with its own pane, instead of a flat menu.
	if button.Clicked() {
		a.modelPicker.open = !a.modelPicker.open
		a.modelPicker.pane, a.modelPicker.query = "", ""
	}
	open := a.modelPicker.open
	a.modelPickerCard(c, button, &open, current, effortLabel)
	if !open {
		a.modelPicker.open = false
		a.modelPicker.pane, a.modelPicker.query = "", ""
	}
}
