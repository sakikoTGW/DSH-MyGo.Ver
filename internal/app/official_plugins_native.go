package app

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"dsh-mygo/internal/plugins/nativeplugin"
	"dsh-mygo/internal/plugins/shared/slots"
	"github.com/egoist/mygo/ui"
)

// Native installations share the installed list with DSH bundles, but use
// local instance identity and lifecycle. They never enter the Host inventory.
func (state *nativePluginsState) hasInstalledRows(experimental bool) bool {
	for _, r := range state.Runtimes {
		if (r.PluginName() == isolationPluginName) == experimental {
			return true
		}
	}
	for _, info := range state.Disabled {
		if (info.Name == isolationPluginName) == experimental {
			return true
		}
	}
	return !experimental && (len(state.Failures) > 0 || state.Error != "")
}

func (a *desktop) nativePluginRows(c *ui.Context, experimental bool) {
	state := &a.nativePlugins
	if !experimental && state.Error != "" {
		appText(c, state.Error).FontSize(12).TextColor(c.Theme().Danger).FillWidth().Selectable()
	}
	// Order by installation directory, independent of the running state.
	rows := make(map[string]*nativeplugin.Runtime, len(state.Runtimes)+len(state.Disabled))
	for _, runtime := range state.Runtimes {
		rows[state.Dirs[runtime]] = runtime
	}
	for dir := range state.Disabled {
		rows[dir] = nil
	}
	for _, dir := range slices.Sorted(maps.Keys(rows)) {
		runtime := rows[dir]
		info := state.Disabled[dir]
		if runtime != nil {
			info = nativePluginSummaryFor(runtime)
		}
		if (info.Name == isolationPluginName) != experimental {
			continue
		}
		pluginInstalledRow(c.Key("native/"+dir), "查看 "+info.Title, info.Title, info.description(c), func() {
			a.plugins.NativeDetail = dir
			a.plugins.NativeScroll = ui.ScrollState{}
		}, func() { info.artwork(c) }, func() {
			info.tags(c, runtime)
		}, func() { a.nativePluginSwitch(c, dir, info, runtime != nil) })
		a.nativePluginToggleError(c, dir)
		if info.Name == isolationPluginName && (runtime != nil) != a.isolateWorkspaces {
			a.workspaceIsolationRestart(c)
		}
		if info.Name == memoryPluginName && (runtime != nil) != a.memoryPlugin {
			memoryRestartHint(c)
		}
	}
	if experimental {
		return
	}
	for _, failure := range state.Failures {
		a.nativePluginFailureCard(c, failure)
	}
}

func (info nativePluginSummary) description(c *ui.Context) string {
	if info.Name == memoryPluginName {
		return localizedText(c, "降低后台启动时的内存峰值，按需生成文件搜索结果。", "Reduce peak memory at startup and prepare file search results as they come into view.")
	}
	if info.Name == isolationPluginName {
		return localizedText(c, "为每个工作区单独保存 DSH 会话、设置和登录凭据。", "Keep DSH sessions, settings and sign-in credentials separate for each workspace.")
	}
	return localizedText(c, info.Description, info.DescriptionEN)
}

func memoryRestartHint(c *ui.Context) {
	small(c, localizedText(c, "重启应用后生效", "Takes effect after restarting the app")).FontSize(13)
}

func (info nativePluginSummary) tags(c *ui.Context, runtime *nativeplugin.Runtime) {
	// Only local native packages and private extension declarations reach
	// this point. This badge makes no claims about DSH experimental status.
	if info.Name == isolationPluginName {
		pluginExperimentalTag(c)
	}
	if info.HasSettings || strings.HasPrefix(strings.TrimSpace(info.Name), "mygo.") {
		mygoTag(c, "MyGo")
	}
	if runtime == nil {
		return
	}
	if n := len(runtime.Problems()); n > 0 {
		pluginTag(c, fmt.Sprintf("错误 %d", n))
	}
	if n := len(runtime.MissingIcons()); n > 0 {
		pluginTag(c, fmt.Sprintf("缺图标 %d", n))
	}
}

func (info nativePluginSummary) artwork(c *ui.Context) {
	if info.Icon != "" {
		glyph(c, info.Icon, 36)
		return
	}
	if info.HasSettings {
		if artwork := mygoFeatureArtwork(); artwork != nil {
			ui.Image(c, artwork).Size(36, 36).Fit(ui.Contain)
			return
		}
	}
	glyph(c, "plugin-pinwheel-outline-regular", 36)
}

func (a *desktop) nativePluginSwitch(c *ui.Context, dir string, info nativePluginSummary, enabled bool) {
	state := &a.nativePlugins
	toggle := ui.Switch(c, &enabled).Label("启用 " + info.Title).Disabled(state.Loading || dir == "")
	if toggle.Changed() {
		state.ToggleErrorDir, state.ToggleError = dir, ""
		if err := a.setNativePluginEnabled(dir, enabled); err != nil {
			state.ToggleError = err.Error()
		}
		c.Invalidate()
	}
}

func (a *desktop) nativePluginToggleError(c *ui.Context, dir string) {
	state := &a.nativePlugins
	if state.ToggleErrorDir == dir && state.ToggleError != "" {
		appText(c, "无法更改插件状态："+state.ToggleError).FontSize(12).TextColor(c.Theme().Danger).FillWidth().Selectable()
	}
}

// Select by install path so a reload, rename or toggle keeps the detail page.
func (a *desktop) nativePluginDetail(c *ui.Context, dir string) bool {
	state := &a.nativePlugins
	info, found := state.Disabled[dir]
	var runtime *nativeplugin.Runtime
	for _, r := range state.Runtimes {
		if state.Dirs[r] == dir {
			runtime, info, found = r, nativePluginSummaryFor(r), true
			break
		}
	}
	if !found {
		return false
	}
	ui.Column(c).FillWidth().Children(func() {
		title, back := "插件", "返回插件"
		if a.plugins.More {
			title, back = "实验性插件", "返回 实验性插件"
		}
		if pluginDetailBack(c, title, back) {
			a.plugins.NativeDetail = ""
		}
		ui.Row(c).FillWidth().Margin(32, 0, 0).Gap(16).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Size(48, 48).Shrink(0).Radius(16).Border(.5, c.Theme().Border).Center().Children(func() { info.artwork(c) })
			ui.Spacer(c)
			if runtime != nil {
				a.nativePluginReloadButton(c, runtime)
			}
			a.nativePluginSwitch(c, dir, info, runtime != nil)
		})
		ui.Column(c).FillWidth().Margin(20, 0, 0).Gap(8).Children(func() {
			ui.Row(c).FillWidth().Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
				appText(c, info.Title).FontSize(20).FontWeight(500).FixedLineHeight(28).Role(ui.RoleHeading).Level(3)
				info.tags(c, runtime)
			})
			appText(c, info.Name).FontSize(12).FixedLineHeight(18).TextColor(c.Theme().TextMuted).Font(a.chatFonts().codeFamily).FillWidth().Selectable()
			a.nativePluginToggleError(c, dir)
		})
	})
	if info.Name == isolationPluginName {
		a.workspaceIsolationDetail(c, runtime != nil)
		if runtime == nil || state.Dirs[runtime] != dir {
			return true
		}
	}
	if info.Name == memoryPluginName {
		appText(c, info.description(c)).FontSize(14).FillWidth()
		if (runtime != nil) != a.memoryPlugin {
			memoryRestartHint(c)
		}
		if runtime == nil {
			return true
		}
	}
	// A switch can dispose the runtime during this frame.
	if runtime == nil || state.Dirs[runtime] != dir {
		small(c, localizedText(c, "启用插件后可查看配置。", "Enable this plugin to view its configuration.")).FontSize(13)
		return true
	}
	a.nativePluginSettings(c, runtime)
	ui.Column(c).FillWidth().Gap(12).Children(func() {
		var slots []string
		for _, slot := range runtime.SlotNames() {
			if slot != mygoFeatureSlot {
				slots = append(slots, slot)
			}
		}
		if len(slots) > 0 {
			mygoMetadata(c, "扩展位置", strings.Join(slots, " · "))
		}
		mygoMetadata(c, "插件目录", dir)
		if reloadError := state.ReloadErrors[runtime]; reloadError != "" {
			appText(c, "重新加载失败："+reloadError).FontSize(12).FixedLineHeight(18).FillWidth().TextColor(c.Theme().Danger)
		}
		problems, missing, partials := runtime.Problems(), runtime.MissingIcons(), runtime.Partials()
		if len(problems)+len(missing)+len(partials) > 0 || !info.HasSettings {
			a.nativePluginDetails(c, problems, missing, partials)
		}
	})
	return true
}

// mygoMetadata keeps package or directory identity in the expanded body rather
// than a competing column that compresses the user-facing plugin title.
func mygoMetadata(c *ui.Context, label, value string) {
	ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
		small(c, label).FontSize(11).FixedLineHeight(16).TextColor(c.Theme().TextMuted).Shrink(0)
		appText(c, value).FontSize(12).FixedLineHeight(18).FillWidth().Selectable()
	})
}

// Use the same registered settings pages as the settings dialog, plus the
// private MyGo contributions of this instance only.
func (a *desktop) nativePluginSettings(c *ui.Context, runtime *nativeplugin.Runtime) {
	for _, section := range slots.SettingsSections() {
		if strings.HasPrefix(section.ID, runtime.PluginName()+":settings.") {
			ui.Column(c.Key(section.ID)).FillWidth().Children(func() { section.Render(c, a) })
		}
	}
	var features []nativeplugin.SlotContribution
	for _, contribution := range runtime.Slots() {
		if contribution.Name == mygoFeatureSlot && runtime.PluginName() != isolationPluginName {
			features = append(features, contribution)
		}
	}
	if len(features) == 0 {
		return
	}
	ui.Column(c).FillWidth().Gap(12).Children(func() {
		for _, feature := range features {
			mygoFeatureSettings(c, feature)
		}
	})
}

// nativePluginDisplayTitle uses the contribution's human-readable title. The
// package identity remains available in the expanded metadata below the settings.
func nativePluginDisplayTitle(runtime *nativeplugin.Runtime) string {
	if runtime.PluginName() == memoryPluginName {
		return "内存优化"
	}
	if runtime.PluginName() == isolationPluginName {
		return "工作区隔离"
	}
	for _, contribution := range runtime.Slots() {
		if title := strings.TrimSpace(contribution.Title()); title != "" {
			return title
		}
	}
	return nativePluginTitle(runtime.PluginName())
}

// nativePluginReloadButton re-reads one plugin's directory through Reload from
// the detail page. While in flight it refuses a second press.
func (a *desktop) nativePluginReloadButton(c *ui.Context, runtime *nativeplugin.Runtime) {
	title := nativePluginDisplayTitle(runtime)
	reloading := a.nativePlugins.Reloading[runtime]
	label, text := nativePluginReloadLabel(title), "重新加载"
	if reloading {
		label, text = "重新加载中… "+title, "重新加载中…"
	}
	button := ui.ButtonBase(c).Height(30).Padding(0, 10).Radius(8).Shrink(0).Border(.5, c.Theme().Border).
		Label(label).Tooltip("重新读取 " + runtime.PluginName()).Cursor(ui.CursorPointer).Disabled(reloading)
	if button.Hovered() && !reloading {
		button.Background(c.Theme().Surface)
	}
	button.Children(func() { small(c, text).FontSize(11) })
	if button.Clicked() {
		a.reloadNativePlugin(runtime)
	}
}

// nativePluginReloadLabel is the reload control's accessible name: it names
// the plugin so a test (and a screen reader) know which card it reloads.
func nativePluginReloadLabel(title string) string {
	return "重新加载 " + title
}

// nativePluginFailureCard is one plugin that did not load. It reports the
// failure the loader returned, and expanding it shows the whole error.
func (a *desktop) nativePluginFailureCard(c *ui.Context, failure nativeplugin.LoadFailure) {
	state := &a.nativePlugins
	if state.Expanded == nil {
		state.Expanded = map[string]bool{}
	}
	name := failure.Plugin
	if name == "" {
		name = nativePluginBaseName(failure.Dir)
	}
	if name == "" {
		name = "未命名原生插件"
	}
	key := "failure:" + failure.Dir + ":" + name
	open := state.Expanded[key]
	message := ""
	if failure.Err != nil {
		message = failure.Err.Error()
	}
	ui.Column(c).FillWidth().Radius(12).Border(.5, c.Theme().Border).Background(c.Theme().SurfaceHover).Children(func() {
		button := ui.ButtonBase(c).Column().Justify(ui.Start).AlignItems(ui.Start).FillWidth().Padding(12).Gap(6).
			Label("原生插件 " + nativePluginTitle(name) + ", 加载失败").Cursor(ui.CursorPointer)
		button.Children(func() {
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				appText(c, nativePluginTitle(name)).FontSize(13).FontWeight(500).SingleLine().Grow(1).MinWidth(0)
				pluginTag(c, "加载失败")
				glyph(c, nativePluginChevron(open), 12)
			})
			if message != "" {
				appText(c, message).FontSize(12).FixedLineHeight(18).TextColor(c.Theme().Danger).FillWidth().MaxLines(2)
			}
		})
		if button.Clicked() {
			state.Expanded[key] = !open
		}
		if open {
			ui.Column(c).FillWidth().Padding(0, 12, 12, 12).Gap(8).Children(func() {
				if failure.Dir != "" {
					ui.Column(c).FillWidth().Gap(2).Children(func() {
						small(c, officialText(c, "目录")).FontSize(11)
						appText(c, failure.Dir).FontSize(12).FixedLineHeight(18).FillWidth().Selectable()
					})
				}
				ui.Column(c).FillWidth().Gap(2).Children(func() {
					small(c, officialText(c, "错误")).FontSize(11)
					appText(c, message).FontSize(12).FixedLineHeight(18).FillWidth().Selectable().TextColor(c.Theme().Danger)
				})
			})
		}
	})
}

// nativePluginDetails is the expanded body: every runtime problem, then the
// artwork the resolver could not serve, then the partially implemented
// components the plugin used.
func (a *desktop) nativePluginDetails(c *ui.Context, problems []nativeplugin.Problem, missing, partials []string) {
	ui.Column(c).FillWidth().Padding(0, 12, 12, 12).Gap(8).Children(func() {
		if len(problems) == 0 && len(missing) == 0 && len(partials) == 0 {
			small(c, officialText(c, "没有报告问题。")).FontSize(12)
			return
		}
		for _, problem := range problems {
			ui.Column(c).FillWidth().Gap(2).Children(func() {
				small(c, strings.TrimSpace(problem.Code+" "+problem.Where)).FontSize(11)
				appText(c, problem.Message).FontSize(12).FixedLineHeight(18).FillWidth().Selectable().TextColor(c.Theme().Danger)
			})
		}
		if len(missing) > 0 {
			ui.Column(c).FillWidth().Gap(2).Children(func() {
				small(c, fmt.Sprintf("缺失图标 %d", len(missing))).FontSize(11)
				appText(c, strings.Join(missing, " · ")).FontSize(12).FixedLineHeight(18).FillWidth().Selectable().TextColor(c.Theme().Warning)
			})
		}
		if len(partials) > 0 {
			ui.Column(c).FillWidth().Gap(2).Children(func() {
				small(c, officialText(c, "部分实现的组件")).FontSize(11)
				appText(c, strings.Join(partials, " · ")).FontSize(12).FixedLineHeight(18).FillWidth().Selectable()
			})
		}
	})
}

// nativePluginChevron is the expander glyph for a card's current state.
func nativePluginChevron(open bool) string {
	if open {
		return "chevron-up"
	}
	return "chevron-down"
}

// nativePluginTitle is the plugin's short display name from the runtime's own
// naming rule (package tail without the official `dsh-client-ui-` prefix), used
// where only a package name is at hand: a load failure or a plugin with no slots.
func nativePluginTitle(name string) string {
	if strings.TrimSpace(name) == "" {
		return name
	}
	return nativeplugin.SlotTitle(name, "")
}

// nativePluginBaseName is the last path element of a plugin directory.
func nativePluginBaseName(dir string) string {
	dir = strings.TrimRight(strings.ReplaceAll(dir, "\\", "/"), "/")
	if index := strings.LastIndexByte(dir, '/'); index >= 0 {
		return dir[index+1:]
	}
	return dir
}
