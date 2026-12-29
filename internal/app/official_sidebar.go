package app

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"dsh-mygo/internal/host/dsh"
	"dsh-mygo/internal/ui/entrycustom"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// localBuildVersion is the build string beside 「DSH 本地构建」. The official
// badge formats its injected client version, commit and dirty flag
// (SidebarRoot.tsx localBuildVersion); this shell has no commit metadata, so it
// uses the injected application version and otherwise the bundled runtime
// manifest's version, the same source the updates screen reports.
func (a *desktop) localBuildVersion() string {
	if appVersion != "" && appVersion != "dev" {
		return appVersion
	}
	return a.runtimeVersion()
}

// newSessionColors are the New Session bar's fill, border and hover fill for one
// appearance, from ui-sidebar SidebarRoot.module.css L443-471:
// background --dsw-alias-button-elevated-fill, border .5 --dsw-alias-border-l3,
// :hover --dsw-alias-button-floating-hover. The values are design-platform.css's
// dark / light aliases: border l3 L350 / L198, elevated-fill L358 / L206
// (bluish-750 #43454a / bluish-00 #ffffff), floating-hover L360 / L208
// (bluish-800 #353638 / bluish-75 #f1f3f5).
func newSessionColors(dark bool) (fill, border, hover ui.Color) {
	if dark {
		return ui.Hex("#43454a"), ui.RGBA(255, 255, 255, 41.0/255.0), ui.Hex("#353638")
	}
	return ui.Hex("#ffffff"), ui.RGBA(0, 0, 0, 31.0/255.0), ui.Hex("#f1f3f5")
}

// SidebarRoot and WorkspaceBrowser are mounted by Desktop's web-profile bundle;
// preload-windows.ts selects their Windows titlebar adaptation.
func (a *desktop) sidebar(c *ui.Context) {
	a.loadSessionState()
	a.sidebarSessionDragActive = false
	a.refreshSubagentBadges()
	a.syncSidebarReading(c)
	collapsed := a.sidebarTargetWidth(c) <= 56
	if collapsed {
		// The Windows shell folds to zero; the narrow rail keeps the account
		// launcher reachable while the caption owns the sidebar toggle.
		if width, _ := c.Size(); width > 0 && width < 1024 {
			a.collapsedSidebar(c)
			return
		}
		ui.Box(c).Width(a.sidebarPanelWidth()).Shrink(0).FillHeight().Background(railChromeBackground)
		return
	}
	opacity := float32(1)
	if width, _ := c.Size(); a.sidebarMotion.trackReady && a.sidebarMotion.viewport == width && a.sidebarMotion.trackAt.Equal(c.Now()) {
		opacity = a.sidebarMotion.wideOpacity
	}
	ui.Column(c).Width(a.sidebarPanelWidth()).Shrink(0).FillHeight().Padding(6, 8, 6, 8).
		Opacity(opacity).Background(railChromeBackground).Children(func() {
		// ui-sidebar .logoRow with [data-windows-titlebar]: a 40px row with no
		// vertical padding, the 24px brand mark, then the local-build name over
		// its build-version pill (SidebarRoot.module.css L46-78, L245-437). The
		// caption owns the sidebar toggle; the trailing action opens search.
		// the brand group keeps the official 8px start padding.
		brand := ui.Row(c).Height(40).FillWidth().Padding(0).AlignItems(ui.Center)
		brand.Children(func() {
			// SidebarRoot.tsx brand identity: the official FishLogo mark plus the
			// name wordmark without its own mark (OfficialBrandMark/OfficialBrandName
			// in ui-brand-official/src/client/Brand.tsx).
			ui.Row(c).Grow(1).FillHeight().DragWindow().Padding(0, 0, 0, 8).Gap(6).AlignItems(ui.Center).Children(func() {
				fishLogo(c, 24).TextColor(c.Theme().Text).Translate(1, 0)
				brandWordmarkNameDraw(c, 24).TextColor(c.Theme().Text)
			})
			if mygoExtras {
				a.globalSearchButton(c)
			}
		})
		// ui-sidebar .newSession (SidebarRoot.module.css L443-471): 38px bar,
		// radius --dsw-radius-md 12, padding 8 12, border .5
		// --dsw-alias-border-l3, background --dsw-alias-button-elevated-fill,
		// color --dsw-alias-label-primary, 14/500/22; hover
		// --dsw-alias-button-floating-hover. The label role is the theme's text
		// colour, so a host display palette keeps its own primary label.
		newSessionFill, newSessionBorder, newSessionHover := newSessionColors(c.Theme().Dark)
		button := ui.ButtonBase(c).Row().Height(38).FillWidth().Shrink(0).Margin(0, 4, 6).
			Padding(8, 12).Radius(12).Border(.5, newSessionBorder).Background(newSessionFill).
			Gap(6).AlignItems(ui.Center).Justify(ui.Center).Label(officialText(c, "新会话")).Tooltip(a.shortcutHint(c, "新会话", "session.new")).
			TextColor(c.Theme().Text).Cursor(ui.CursorPointer)
		if button.Hovered() {
			button.Background(newSessionHover)
		}
		button.Children(func() {
			glyph(c, "new-chat-outline-medium", 14)
			appText(c, officialText(c, "新会话")).FontSize(14).FontWeight(500).FixedLineHeight(22).TextColor(c.Theme().Text)
		})
		if button.Clicked() {
			a.newSession()
		}
		ui.Column(c).FillWidth().Gap(2).Margin(0, 0, 8).Children(func() {
			a.sidebarPanelRow(c, "plugin", officialTextFrom(c, "dsh-client-ui-plugin-manager", "插件"), "plugins")
			a.sidebarPanelRow(c, "clock", officialTextFrom(c, "dsh-client-ui-schedule", "自动化任务"), "schedules")
			a.sidebarMoreMenu(c)
		})
		ui.Column(c).Grow(1).MinHeight(0).FillWidth().Children(func() {
			a.workspaceHeader(c)
			a.syncSidebarSearch()
			ui.Scroll(c).Grow(1).MinHeight(0).FillWidth().Children(func() {
				list := ui.Column(c).Key(struct {
					Group string
					View  sidebarListIdentity
				}{a.workspaceViewGroupBy(), sidebarListIdentity{a.workspaceQuery, a.workspaceSort, a.showArchived, a.archiveOnly, c.Preferences().ReduceMotion, a.connecting}}).Role(ui.RoleTree).FillWidth().Gap(2).Padding(0, 0, 16)
				a.beginSidebarRows(c, list)
				list.Children(func() {
					if strings.TrimSpace(a.workspaceQuery) != "" {
						a.sidebarSearchView(c)
						return
					}
					a.sidebarWorkspaceGroups(c)
				})
			})
		})
		// Workspace rename belongs to the workspace browser, which owns its local state.
		a.workspaceRenameDialog(c)
		a.accountFooter(c, true)
	})
}
func (a *desktop) sidebarPanelRow(c *ui.Context, icon, label, panel string) ui.Element {
	// SidebarRoot.module.css .panelRow: min-height 32, padding 5px 9px (row-padding
	// 12 minus paint-inset 3), label-gap 6, radius md.
	row := ui.ButtonBase(c).Row().Height(32).FillWidth().Padding(5, 9).Gap(6).Radius(12).
		AlignItems(ui.Center).Justify(ui.Start).Label(label).Cursor(ui.CursorPointer)
	if row.Hovered() || row.FocusVisible() || panel != "" && a.panel == panel {
		row.Background(c.Theme().SurfaceHover)
	}
	row.FocusRingOffset(-2)
	if panel != "" && a.panel == panel {
		row.Current(ui.CurrentPage)
	}
	row.Children(func() { glyph(c, icon, 16); appText(c, label).FontSize(14).LineHeight(22.0 / 14.0) })
	if row.Clicked() && panel != "" {
		a.panel = panel
		a.narrowExpanded = false
	}
	return row
}

// The panel-list More row's flyout state. The official More is a menu whose
// rows come from the `sidebar.panellist.actions` slot
// (entry-customization EntryMenuContent): this client registers no extra
// panels, so the flyout holds only the two official plugin actions.
var sidebarMoreFlyout struct {
	open   bool
	leftAt time.Time
}

// sidebarMoreMenu uses SidebarRoot.tsx PanelMoreMenu's click toggle. Pointer
// departure never dismisses it; selection, Escape, and an outside press do.
func (a *desktop) sidebarMoreMenu(c *ui.Context) {
	row := a.sidebarPanelRow(c, "apps-add-outline-regular", officialTextFrom(c, "dsh-client-ui-sidebar", "更多"), "")
	if row.Clicked() {
		sidebarMoreFlyout.open = !sidebarMoreFlyout.open
	}
	if !sidebarMoreFlyout.open {
		return
	}
	row.Background(activeRow)
	open := true
	ui.PopoverBase(c, row, &open, func(panel ui.Element) {
		// The official More menu is 288px wide and opens below its row, over the
		// workspace rows (SidebarRoot .moreMenu), on the menu layer surface.
		menuSurface := ui.Hex("#2c2c2e")
		menuBorder := ui.RGBA(255, 255, 255, 18.0/255.0)
		if !c.Theme().Dark {
			menuSurface = ui.Hex("#ffffff")
			menuBorder = ui.RGBA(0, 0, 0, 18.0/255.0)
		}
		panel.Column().Width(288).Padding(6).Gap(2).Radius(12).
			Background(menuSurface).Border(.5, menuBorder).Label(officialText(c, "更多")).Children(func() {
			menu := entrycustom.BuildMenu(entrycustom.RegionSidebar,
				entrycustom.PanelsToEntries(entrycustom.SortPanels(a.sidebarPanels(c)), a.ensurePins(), a.panel),
				true, a.entryLang(c))
			for _, row := range menu.Rows {
				row := row
				if row.SeparatorBefore {
					ui.Box(c).FillWidth().Height(1).Margin(4, 0).Background(menuBorder)
				}
				switch row.Kind {
				case entrycustom.RowEntry:
					selected, pinned := sidebarMoreEntryRow(c, sidebarPanelIcon(row.EntryID), row, func() {
						open = false
						a.panel = row.EntryID
					}, func() {
						a.ensurePins().SetPinned(row.EntryID, true)
						open = false
					})
					if selected {
						open = false
						a.panel = row.EntryID
					}
					_ = pinned
				case entrycustom.RowBrowse:
					if sidebarMoreItem(c, "plugin-pinwheel-outline-regular", row.Label) {
						open = false
						a.openPluginsList()
					}
				case entrycustom.RowCreate:
					if sidebarMoreItem(c, "plus-medium", row.Label) {
						open = false
						a.createPluginDraftFor("sidebar")
					}
				}
			}
		})
	})
	sidebarMoreFlyout.open = open
}

// sidebarPanels is the owner list the sidebar More menu manages
// (ui-entry-customization sidebar region: the registered panel entries).
func (a *desktop) sidebarPanels(c *ui.Context) []entrycustom.Panel {
	return []entrycustom.Panel{
		{ID: "plugins", Label: officialText(c, "插件")},
		{ID: "schedules", Label: officialText(c, "自动化任务")},
	}
}

// sidebarPanelIcon maps an owner panel id to the glyph its More row draws.
func sidebarPanelIcon(id string) string {
	switch id {
	case "schedules":
		return "clock"
	default:
		return "plugin"
	}
}

// entryLang is the More menu's locale for its pin and footer copy.
func (a *desktop) entryLang(c *ui.Context) entrycustom.Lang {
	if officialLanguageID(c.Locale()) == "zh" {
		return entrycustom.LangZH
	}
	return entrycustom.LangEN
}

// ensurePins is the in-memory pin state the official plugin keeps per client
// (panel-pins.ts:21-35).
func (a *desktop) ensurePins() *entrycustom.Pins {
	if a.pins == nil {
		a.pins = entrycustom.NewPins()
	}
	return a.pins
}

// sidebarMoreEntryRow draws one panel row: glyph, label, trailing check on the
// current panel, and the pin control (EntryMenuContent.tsx:41-60). It returns
// whether the row was chosen.
func sidebarMoreEntryRow(c *ui.Context, icon string, row entrycustom.Row, choose, pin func()) (selected bool, pinned bool) {
	ui.Row(c).FillWidth().Height(40).Gap(4).AlignItems(ui.Center).Children(func() {
		main := ui.ButtonBase(c).Row().Grow(1).Height(40).Padding(0, 10).Gap(10).Radius(8).
			AlignItems(ui.Center).Justify(ui.Start).Label(row.Label).Cursor(ui.CursorPointer)
		if main.Hovered() {
			main.Background(c.Theme().SurfaceHover)
		}
		main.Children(func() {
			glyph(c, icon, 16)
			appText(c, row.Label).FontSize(14).FixedLineHeight(22).Grow(1).MinWidth(0).SingleLine()
			if row.Active {
				glyph(c, "check-outline-regular", 16)
			}
		})
		if main.Clicked() {
			selected = true
			choose()
		}
		if row.Pinnable {
			button := ui.ButtonBase(c).Size(22, 22).Center().Radius(6).Label(row.PinLabel).
				Tooltip(row.PinTooltip).Cursor(ui.CursorPointer)
			if button.Hovered() {
				button.Background(c.Theme().SurfaceHover)
			}
			button.Children(func() { glyph(c, "pin-outline-regular", 14) })
			if button.Clicked() {
				pinned = true
				pin()
			}
		}
	})
	return selected, pinned
}

// sidebarMoreItem is one 40px row of the More flyout's menu layer: a 16px icon,
// a 14px primary label, and the hover fill (MenuItemButton).
func sidebarMoreItem(c *ui.Context, icon, label string) bool {
	row := ui.ButtonBase(c).Row().FillWidth().Height(40).Padding(0, 10).Gap(10).Radius(8).
		AlignItems(ui.Center).Justify(ui.Start).Label(label).Cursor(ui.CursorPointer)
	if row.Hovered() {
		row.Background(c.Theme().SurfaceHover)
	}
	row.Children(func() {
		glyph(c, icon, 16)
		appText(c, label).FontSize(14).FixedLineHeight(22)
	})
	return row.Clicked()
}

// pluginCreationPrompts are entry-customization's per-region creator requests
// (src/client/locales.ts:18-20): the panel list and workspace menus use the
// sidebar request, the conversation area the conversation one and a right
// sidebar area the rightbar one.
var pluginCreationPrompts = map[string]string{
	"sidebar":      "创建一个带左侧栏入口的 DSH 插件。",
	"conversation": "创建一个 DSH 会话视图插件。",
	"rightbar":     "创建一个带右侧栏入口的 DSH 插件。",
}

// createPluginDraft starts a blank Session with the official sidebar creator
// request in its draft, without sending it.
func (a *desktop) createPluginDraft() { a.createPluginDraftFor("sidebar") }

// createPluginDraftFor is the More menu's 创建你的插件 for one navigation region:
// a blank Session or reusable blank Session whose draft carries the region's
// request, appended after existing text as a new paragraph and never sent
// (ui-entry-customization/src/client/index.ts:47-51, locales.ts:18-20).
func (a *desktop) createPluginDraftFor(region string) {
	prompt := pluginCreationPrompts[region]
	if prompt == "" {
		prompt = pluginCreationPrompts["sidebar"]
	}
	a.createComposerSessionDraft(prompt)
}

func (a *desktop) collapsedSidebar(c *ui.Context) {
	// SidebarRoot.module.css `.collapsed .panelList { gap: 12px; margin-bottom:
	// 12px }`, `.collapsed .panelRow { width/height: 36px; padding: 0 }` and
	// `.collapsed .newSession { 28x28; radius-sm }`. The rail's buttons therefore
	// fill a 36px square while the new-session control keeps 28px.
	rail := func(name, label string) ui.Element {
		b := ui.ButtonBase(c).Size(36, 36).Center().Shrink(0).Radius(12).Label(label).Tooltip(label).
			Cursor(ui.CursorPointer).TextColor(c.Theme().TextMuted)
		if b.Hovered() {
			b.Background(c.Theme().SurfaceHover).TextColor(c.Theme().Text)
		}
		b.Children(func() { glyph(c, name, 16) })
		return b
	}
	ui.Column(c).FillWidth().Gap(12).Children(func() {
		// The caption's toggle expands the rail on Windows, so the rail itself
		// carries no second expand button (SidebarRoot.module.css keeps the
		// toggle out of the collapsed logo row).
		fresh := ui.ButtonBase(c).Size(28, 28).Center().Shrink(0).Radius(8).
			Label("新会话").Tooltip(a.shortcutHint(c, "新会话", "session.new")).Cursor(ui.CursorPointer)
		fresh.Children(func() { glyph(c, "new-chat-outline-regular", 16) })
		if fresh.Clicked() {
			a.newSession()
		}
		for _, entry := range []struct{ icon, label, panel string }{{"plugin", officialTextFrom(c, "dsh-client-ui-plugin-manager", "插件"), "plugins"}, {"clock", officialTextFrom(c, "dsh-client-ui-schedule", "自动化任务"), "schedules"}} {
			if rail(entry.icon, entry.label).Clicked() {
				a.panel = entry.panel
			}
		}
	})
	ui.Scroll(c).Grow(1).MinHeight(0).FillWidth().Children(func() {
		for _, project := range a.projects {
			button := rail("folder-close-regular", project.Name)
			if project.Path == a.project.Path {
				button.Background(activeRow)
			}
			if button.Clicked() {
				a.selectProject(project.Path)
			}
		}
	})
	a.accountFooter(c, false)
}

func (a *desktop) workspaceHeader(c *ui.Context) {
	row := ui.Row(c).Key("workspace-toolbar").FillWidth().Height(36).AlignItems(ui.Center)
	target := float32(0)
	if a.workspaceSearching {
		target = 1
	}
	geometry, opacity := target, target
	if c.Preferences().ReduceMotion {
		row.Jump("search-geometry", target)
		row.Jump("search-opacity", target)
	} else {
		geometry = row.AnimateTo("search-geometry", target, ui.Animation{Duration: 180 * time.Millisecond, Ease: sidebarEase})
		opacity = row.AnimateTo("search-opacity", target, ui.Animation{Duration: 120 * time.Millisecond, Ease: sidebarEase})
	}
	row.Gap(4*(1-geometry)).Padding(0, 1+3*geometry, 0, 12-8*geometry).Margin(0, -4*(1-geometry), 0, 0)
	justOpened := a.workspaceSearching && !a.sidebarMotion.searchWasOpen
	a.sidebarMotion.searchWasOpen = a.workspaceSearching
	label := a.workspaceViewTitle(c)
	labelWidth, _ := c.MeasureText(0, ui.Span{Text: label, Font: c.Theme().Font, Size: 14})
	labelWidth = min(labelWidth, .45*(a.sidebarPanelWidth()-16))
	row.Children(func() {
		ui.Box(c).Width(labelWidth*(1-geometry)).Shrink(0).Clip().Opacity(1-opacity).Translate(-4*geometry, 0).Children(func() {
			appText(c, label).FontSize(14).FixedLineHeight(20).SingleLine()
		})
		ui.Spacer(c)
		width := a.sidebarPanelWidth() - 24
		ui.Row(c).Key("workspace-search").Width(28+(width-28)*geometry).Height(28+4*geometry).Shrink(0).AlignItems(ui.Center).
			Border(.5*geometry, c.Theme().Border).Radius(8+4*geometry).Padding(0, 4*geometry, 0, 0).Clip().Children(func() {
			search := ui.ButtonBase(c.Key("search-button")).Size(28, 28+4*geometry).Shrink(0).Center().Radius(8).
				Label(officialText(c, "搜索会话")).Expanded(a.workspaceSearching).Cursor(ui.CursorPointer)
			if search.Hovered() && !a.workspaceSearching {
				search.Background(c.Theme().SurfaceHover)
			}
			search.Children(func() {
				size := float32(14)
				if a.workspaceSearching {
					size = 11
				}
				glyph(c, "search-outline-regular", size).TextColor(c.Theme().TextMuted)
			})
			if search.Clicked() {
				a.workspaceSearching = true
			}
			input := ui.TextInputBase(c.Key("workspace-search-input"), &a.workspaceQuery).Label(officialText(c, "搜索会话名称")).Placeholder(officialText(c, "搜索会话名称")).
				Grow(1).MinWidth(0).Height(30).FontSize(13).Padding(0).Opacity(opacity).Disabled(!a.workspaceSearching).TabStop(a.workspaceSearching)
			if justOpened || a.workspaceSearching && search.Clicked() {
				input.Focus()
			}
			if a.workspaceSearching {
				clear := ui.ButtonBase(c.Key("clear-search")).Size(24, 24).Shrink(0).Center().Radius(8).Label(officialText(c, "清除搜索")).Cursor(ui.CursorPointer)
				if clear.Hovered() {
					clear.Background(c.Theme().SurfaceHover)
				}
				clear.Children(func() { glyph(c, "close-fill-regular", 14).TextColor(c.Theme().TextMuted) })
				if clear.Clicked() {
					a.workspaceQuery = ""
					a.workspaceSearching = false
					search.Focus()
				}
			}
		})
		ui.Row(c).Key("workspace-header-actions").Width(60*(1-geometry)).Shrink(0).Gap(4).Clip().Opacity(1-opacity).Translate(4*geometry, 0).Disabled(a.workspaceSearching).Children(func() {
			a.workspaceViewOptions(c)
			add := iconButton(c, "project-add-outline-regular", a.shortcutHint(c, "添加或导入工作区", "workspace.add")).Disabled(a.store == nil || a.picking)
			// Two ways in: bring another client's workspaces over, or add one
			// folder here. The import path exists because the assets that make
			// this client worth using already live in someone else's home.
			add.Menu(func(m *ui.Menu) {
				if m.Item(officialText(c, "导入…")).ID("workspace/import").Chosen() {
					a.openImport()
				}
				if m.Item(officialText(c, "添加工作区…")).ID("workspace/add").Chosen() {
					a.pickProject()
				}
			})
		})
	})
}

func (a *desktop) workspaceSession(c *ui.Context, path string, session dsh.Session) {
	a.workspaceSessionAtLevel(c, path, session, 2)
}

func (a *desktop) workspaceSessionAtLevel(c *ui.Context, path string, session dsh.Session, level int) {
	active := path == a.project.Path && session.ID == a.sessionID
	opening := a.sessionNavigation != nil && a.sessionNavigation.path == path && a.sessionNavigation.id == session.ID
	selected := active && a.nativeMainPanelKey == "" && (a.panel == "" || a.panel == "settings" || a.panel == "runtime-config")
	pinned := a.pinnedSessions[session.ID]
	archived := a.archivedSessions[session.ID]
	// An archived row never reads as pinned (tree.ts sessionNode: pinned is the
	// pin set minus the archive set); the gestures below keep the raw
	// membership, which is the pin set the Host syncs.
	pinShown := pinned && !archived
	// Official Rows.tsx runningSubagentCount: direct children whose own Agent
	// is running. It ranks below a pending interaction and the Session's own
	// activity and above the unread completion reminder.
	subagents := a.runningSubagents(session)
	var primary hoverCardStatus
	if !archived {
		primary = a.sessionPendingStatus(session.ID)
		if primary.state == "" {
			if a.sessionRowRunning(session) || subagents > 0 {
				primary = hoverCardStatus{state: "ongoing", label: "进行中"}
			} else {
				primary = a.sessionUnreadStatus(session.ID)
			}
		}
	}
	title := a.sessionDisplayTitle(session.ID, session.Title)
	// Rows.module.css .sessionRow: height 32, padding 0 8px with inline start
	// 9px (row padding 12 minus paint inset 3); .title margin 0 12px 0 6px.
	row := a.sidebarAnimatedRow(c, "session:"+session.ID).Row().FillWidth().Height(32).Padding(0, 8, 0, 9).Gap(0).Radius(12).
		AlignItems(ui.Center).Role(ui.RoleTreeItem).Level(level).AccessSelected(selected).Label(title).Cursor(ui.CursorPointer).FocusRingOffset(-2)
	if primary.label != "" {
		row.Description(sessionStatusText(c, primary.label))
	}
	// Rows.tsx: a listed Session row is a drag source, and an archived row keeps
	// its in-place grayed slot instead of moving (Rows.tsx:629-634, 677-686).
	// The drag carries the block it started in, so a pinned row can only land
	// among pinned rows (WorkspaceBrowser.tsx compatibleTarget:580-583).
	if !archived && session.ID != "" {
		row.Drag(sidebarSessionDrag{project: a.workspaceViewOrderAccount(path), id: session.ID, pinned: pinShown, path: path, title: title})
	}
	if a.sessionMenu == session.ID {
		row.Background(c.Theme().SurfaceHover)
	}
	if selected || opening || row.Hovered() {
		row.Background(c.Theme().SurfaceHover)
	}
	var quoting bool
	row.Children(func() {
		hint := a.sidebarSessionDropTarget(c, row, path, session, pinShown)
		quoting = hint.label != ""
		ui.Box(c).Size(16, 20).Center().Shrink(0).Children(func() {
			// Rows.tsx:620-628: archived rows reserve the slot without a marker;
			// live status and the archived note stay on their hover card.
			if quoting {
				hint.marker(c, row)
				return
			}
			if archived {
				return
			}
			if opening {
				ui.Spinner(c).Size(12, 12).Label(nativeWorkspaceText(c, "正在打开会话", "Opening conversation"))
				return
			}
			if row.Hovered() && session.ID != "" && a.shelfEnabled() {
				a.shelfSessionHandle(c, path, session.ID, title)
				return
			}
			if primary.state != "" {
				sessionStatusMark(c, primary, surfaceIsDark(railChromeBackground))
			} else if pinShown {
				glyph(c, "pin-fill-regular", 12).TextColor(c.Theme().TextMuted)
			}
		})
		text := appText(c, title).FontSize(14).LineHeight(20.0/14.0).Margin(0, 12, 0, 6).Grow(1).MinWidth(0).SingleLine()
		if archived {
			text.TextColor(c.Theme().TextMuted)
		}
		if subagents > 0 && !archived {
			// Official status label (locales.ts status.subagentsRunning.*) renders
			// as "N 个子智能体运行中"; the row keeps it as a compact count pill at
			// the title's right, sized from the row's 10/16 caption step.
			status := sessionSubagentLabel(c, subagents)
			badge := ui.Box(c).Height(16).MinWidth(16).Padding(0, 4).Radius(8).Shrink(0).Center().
				Margin(0, 6, 0, 0).Background(c.Theme().SurfaceHover).Label(status).Tooltip(status)
			badge.Children(func() {
				appText(c, fmt.Sprint(subagents)).FontSize(10).FixedLineHeight(16).TextColor(c.Theme().TextMuted)
			})
		}
		// Hovering replaces the time with the row actions (Rows.tsx: time swaps to
		// action buttons; the ellipsis opens the session menu). An archived row
		// keeps only unarchive and the menu: the official pin button and menu item
		// are absent there (PinSession.tsx, context-menus.tsx).
		// Rows.module.css:322-332 shows the actions on :hover, an open menu, or
		// keyboard focus; its @media (hover: none) branch (Rows.module.css:340-345)
		// shows them permanently only when no pointer can hover. Hover() is the
		// primary device: Windows reports a touchscreen convertible as a coarse
		// primary even while a mouse is in use (internal/windows/system.go
		// pointingDevices), which left every row showing its actions on a machine
		// the browser still treats as hover:hover. AnyHover() is true whenever any
		// pointing device can hover (the mouse here) and false on a touch-only
		// screen, which is the distinction the official media query makes.
		if !quoting && (row.Hovered() || a.sidebarMotion.keyboard && row.FocusWithin() || !c.Preferences().AnyHover() || a.sessionMenu == session.ID) {
			ui.Row(c).Gap(13).Shrink(0).AlignItems(ui.Center).Children(func() {
				if sessionActionButton(c, "ellipsis", "会话选项") {
					if a.sessionMenu == session.ID {
						a.sessionMenu = ""
					} else {
						a.sessionMenu = session.ID
					}
				}
				archiveIcon, archiveLabel := "archive-outline", "归档会话"
				if archived {
					archiveIcon, archiveLabel = "unarchive-outline", "取消归档"
				}
				if sessionActionButton(c, archiveIcon, archiveLabel) {
					if archived {
						a.unarchiveSession(session.ID)
					} else {
						a.requestSessionArchive(session.ID)
					}
				}
				if !archived {
					pinIcon, pinLabel := "pin-outline-regular", "置顶会话"
					if pinned {
						pinIcon, pinLabel = "pin-fill", "取消置顶"
					}
					if sessionActionButton(c, pinIcon, pinLabel) {
						a.setSessionPinned(session.ID, !pinned)
					}
				}
			})
			return
		}
		if primary.compact != "" {
			appText(c, sessionStatusText(c, primary.compact)).FontSize(12).FixedLineHeight(16).Shrink(0).TextColor(c.Theme().Text)
		} else if session.UpdatedAt > 0 {
			small(c, relativeSessionTime(c, session.UpdatedAt, false)).FontSize(10).LineHeight(1.6).Shrink(0)
		}
	})
	// One hover card for every row; see sessionHoverCard for its dwell and body.
	// The official one is disabled while a row drag is in flight
	// (Rows.tsx:776), which keeps it from covering the insert marker.
	if !a.sidebarSessionDragActive && !quoting {
		a.sessionHoverCard(c, row, session, title, hoverCardPath(path, session), subagents, archived)
	}
	if row.RightClicked() {
		a.sessionMenu = session.ID
	}
	// The row's menu opens from the keyboard too: the context-menu key or
	// Shift+F10 while the row has focus (context-menu README:30).
	row.HandleInput(func(input ui.InputEvent) bool {
		if input.Kind != ui.InputKeyDown {
			return false
		}
		if input.Key == ui.KeyContextMenu && input.Mods == 0 || input.Key == ui.KeyF10 && input.Mods&ui.Shift != 0 {
			a.sessionMenu = session.ID
			c.Invalidate()
			return true
		}
		return false
	})
	if a.sessionMenu == session.ID {
		a.sessionContextMenu(c, row, path, session.ID, title, pinned, archived)
	}
	// Double-clicking a row opens its rename dialog, the official double-click
	// on the title (Rows.tsx); an archived row keeps only the menu entry.
	if row.DoubleClicked() && !archived {
		a.renameSessionID = session.ID
		a.renameDraft = title
		a.renameError = ""
	}
	if row.Clicked() && !archived {
		a.navigateSessionTarget(path, session.ID, nil)
	}
}

// existsOrInitSessionState loads the persisted interaction maps on first use and
// is otherwise a no-op; the maps themselves are the loaded marker.
func (a *desktop) existsOrInitSessionState() {
	a.loadSessionState()
}

// Row controls match Rows.module.css: 24px hit boxes, -4px margins, 13px gaps.
func sessionActionButton(c *ui.Context, icon, label string) bool {
	button := ui.ButtonBase(c).Size(24, 24).Margin(0, -4).Center().Radius(4).Label(label).Tooltip(label).Cursor(ui.CursorPointer)
	if button.Hovered() {
		button.Background(ui.RGBA(255, 255, 255, 26.0/255.0))
	}
	size := float32(14)
	if icon == "ellipsis" {
		size = 16
	}
	button.Children(func() { glyph(c, icon, size).TextColor(c.Theme().TextMuted) })
	return button.Clicked()
}

// sessionContextMenu mirrors the official session menu
// (ui-workspace/src/client/session-actions/context-menus.tsx): pin at order 100,
// rename at 200, reading state at 250, fork at 300, copy Session id at 450,
// and archive at 600. Copy and archive begin separated groups. Width and
// max-width follow SidebarRoot.module.css `.moreMenu` (288px, 100vw - 24px).
func (a *desktop) sessionContextMenu(c *ui.Context, anchor ui.Element, path, id, title string, pinned, archived bool) {
	open := true
	width := float32(288)
	if root := c.Root().Bounds().W; root > 0 && root-24 < width {
		width = root - 24
	}
	separator := func() {
		// Menu.module.css:377-381: 0.5px rule with margin 3px 8px.
		ui.Box(c).FillWidth().Height(.5).Margin(3, 8).Background(c.Theme().Border)
	}
	ui.PopoverBase(c, anchor, &open, func(panel ui.Element) {
		// Menu.module.css `.list`: padding 4, gap 0, radius-lg 16 (base.css:21);
		// `.moreMenu` only sets the 288px width (SidebarRoot.module.css).
		panel.Column().Width(width).Padding(4).Gap(0).Radius(16).Background(a.adaptiveSurface(c, "#28282b")).Border(.5, c.Theme().Border).Label(officialText(c, "会话选项")).Children(func() {
			if !archived {
				pinLabel := "置顶会话"
				if pinned {
					pinLabel = "取消置顶"
				}
				if accountMenuItem(c, "pin-fill", pinLabel).Clicked() {
					a.setSessionPinned(id, !pinned)
					a.sessionMenu = ""
				}
			}
			if accountMenuItem(c, "document", "重命名").Clicked() {
				a.renameSessionID = id
				a.renameDraft = title
				a.sessionMenu = ""
			}
			if !archived {
				unread, _ := a.sidebarSessionReading(id)
				label, icon := nativeWorkspaceText(c, "标为未读", "Mark as unread"), "mail-unread-outline-regular"
				if unread {
					label, icon = nativeWorkspaceText(c, "标为已读", "Mark as read"), "mail-read-outline-regular"
				}
				reading := a.nativeWorkspace.sidebar.reading[path]
				disabled := reading == nil || !reading.ready || reading.loading || reading.client == nil || reading.client != a.sidebarClient(path)
				item := accountMenuItem(c, icon, label).Disabled(disabled)
				if disabled {
					reason := nativeWorkspaceText(c, "会话已读状态尚未同步", "Session reading state is not synchronized")
					if reading != nil && reading.err != nil {
						reason += ": " + reading.err.Error()
					}
					item.Tooltip(reason)
				}
				if item.Clicked() {
					a.markSidebarSession(path, id, !unread)
					a.sessionMenu = ""
				}
			}
			if accountMenuItem(c, "branch-outline-regular", nativeWorkspaceText(c, "分支会话", "Fork session")).Disabled(path != a.project.Path || a.client == nil || a.window == nil || a.opening || id == "" || a.forkingSession(id)).Clicked() {
				a.forkSession(id)
				a.sessionMenu = ""
			}
			separator()
			if !archived && a.shelfEnabled() && id != "" {
				label := localizedText(c, "暂存会话引用", "Collect conversation reference")
				if accountMenuItem(c, "layers-outline-regular", label).Clicked() {
					a.sessionMenu = ""
					a.localShelf().gather(shelfSessionDrag(path, id, title))
				}
			}
			if accountMenuItem(c, "copy-outline-regular", officialText(c, "会话 ID")).Clicked() {
				mygo.Clipboard.WriteText(id)
				a.notice = officialText(c, "已复制会话 ID")
				a.showNativeWorkspaceToast(map[string]any{"kind": "sessionIdCopied"})
				a.sessionMenu = ""
			}
			separator()
			archiveMenuItemIcon := "archive-outline"
			archiveLabel := "归档会话"
			if archived {
				archiveLabel = "取消归档"
				archiveMenuItemIcon = "unarchive-outline"
			}
			if accountMenuItem(c, archiveMenuItemIcon, archiveLabel).Clicked() {
				a.sessionMenu = ""
				if archived {
					a.unarchiveSession(id)
				} else {
					a.requestSessionArchive(id)
				}
			}
		})
	})
	if !open {
		a.sessionMenu = ""
	}
}
func sessionMatches(sessions []dsh.Session, query string) bool {
	for _, session := range sessions {
		// A subagent child is not a row, so it cannot make its group match.
		if session.Origin == subagentOrigin {
			continue
		}
		if strings.Contains(strings.ToLower(sessionTitle(session.Title)), strings.ToLower(query)) {
			return true
		}
	}
	return false
}

// ui-primitives/relative-time.ts. A row and its hover card use the same
// buckets. Only the latter adds the relative suffix.
func relativeSessionTime(c *ui.Context, value int64, hover bool) string {
	if value < 1e12 {
		value *= 1000
	}
	age := time.Since(time.UnixMilli(value))
	const day = 24 * time.Hour
	var unit time.Duration
	var zh, en string
	switch {
	case age < time.Minute:
		return nativeWorkspaceText(c, "刚刚", "now")
	case age < time.Hour:
		unit, zh, en = time.Minute, "分钟", "min"
	case age < day:
		unit, zh, en = time.Hour, "小时", "h"
	case age < 30*day:
		unit, zh, en = day, "天", "d"
	case age < 365*day:
		unit, zh, en = 30*day, "个月", "mo"
	default:
		unit, zh, en = 365*day, "年", "y"
	}
	if hover {
		zh, en = zh+"前", en+" ago"
	}
	return strconv.Itoa(int(age/unit)) + nativeWorkspaceText(c, zh, en)
}
