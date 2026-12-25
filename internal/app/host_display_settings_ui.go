package app

import (
	"fmt"
	"math"
	"runtime"

	"github.com/egoist/mygo/ui"
)

func hostDisplayUIText(c *ui.Context, zh, en string) string {
	return localizedText(c, zh, en)
}

func hostDisplayScaledSize(c *ui.Context, size float32) float32 {
	if c == nil {
		return size
	}
	scale := c.Preferences().TextScale
	if scale <= 0 {
		scale = 1
	}
	return size * scale
}

func (a *desktop) hostDisplaySettingsView(c *ui.Context) {
	a.ensureHostDisplayLoaded()
	form := ui.Column(c.Key("host-display-settings")).FillWidth().Gap(12)
	status := ui.Local(form, "save-status", func() string { return "" })
	text := func(zh, en string) string { return hostDisplayUIText(c, zh, en) }
	persist := func(patch hostDisplayPreferencesPatch) {
		*status = ""
		p, err := a.saveHostDisplayPatch(patch)
		if err != nil {
			a.hostDisplayError = err.Error()
			return
		}
		if err := applyHostDisplayZoom(c, p.Zoom); err != nil {
			a.hostDisplayError = err.Error()
			return
		}
		*status = text("已保存", "Saved")
	}
	if a.hostDisplayError == "" {
		if err := applyHostDisplayZoom(c, a.hostDisplay.Zoom); err != nil {
			a.hostDisplayError = err.Error()
		}
	}
	p := a.hostDisplay
	unavailable := a.hostDisplayError != ""
	nativeMaterialPlatform := runtime.GOOS == "windows" || runtime.GOOS == "darwin"
	form.Children(func() {
		palette := p.Palette
		options := make([]string, 0, len(hostDisplayPalettes))
		for _, entry := range hostDisplayPalettes {
			options = append(options, entry.Name)
		}
		ui.Row(c.Key("palette-row")).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
			appText(c, text("配色", "Palette")).FontSize(hostDisplayScaledSize(c, 14)).Grow(1)
			if ui.Select(c.Key("palette"), &palette, options).Label(text("配色", "Palette")).Width(hostDisplayScaledSize(c, 220)).Height(hostDisplayScaledSize(c, 34)).Disabled(unavailable).Changed() {
				persist(hostDisplayPreferencesPatch{Palette: &palette})
			}
		})
		hostDisplaySwitchRow(c.Key("terminal"), text("终端模式", "Terminal mode"), p.Terminal, unavailable, func(value bool) {
			persist(hostDisplayPreferencesPatch{Terminal: &value})
		})
		small(c, text("隐藏侧栏，保留原有字体。点击左上角侧栏按钮可重新展开。", "Hide the sidebar while keeping the original fonts. Use the top-left sidebar button to reveal it.")).FontSize(hostDisplayScaledSize(c, 12)).FillWidth()
		hostDisplaySwitchRow(c.Key("transparency"), text("透明效果", "Transparency"), p.Transparency, unavailable || !nativeMaterialPlatform, func(value bool) {
			persist(hostDisplayPreferencesPatch{Transparency: &value})
		})
		if nativeMaterialPlatform {
			small(c, text("原生透明效果需要完全退出并重新启动后生效；模糊效果取决于系统支持，当前窗口不会实时更新。", "Native transparency requires a full quit and restart. Blur depends on system support; the current window is not updated live.")).FontSize(hostDisplayScaledSize(c, 12)).FillWidth()
		} else {
			small(c, text("当前平台不支持原生窗口透明效果。", "Native window transparency is not supported on this platform.")).FontSize(hostDisplayScaledSize(c, 12)).FillWidth()
		}
		materialUnavailable := unavailable || !nativeMaterialPlatform || !p.Transparency
		opacity := float64(p.Opacity)
		ui.Row(c.Key("opacity-row")).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
			appText(c, text("不透明度", "Opacity")).FontSize(hostDisplayScaledSize(c, 14)).Grow(1)
			if ui.Slider(c.Key("opacity"), &opacity, 20, 100).Step(1).Label(text("不透明度", "Opacity")).Width(200).Height(32).Disabled(materialUnavailable).Changed() {
				value := int(math.Round(opacity))
				persist(hostDisplayPreferencesPatch{Opacity: &value})
			}
			appText(c, fmt.Sprintf("%d%%", p.Opacity)).FontSize(hostDisplayScaledSize(c, 12)).Width(hostDisplayScaledSize(c, 42)).TextAlign(ui.End)
		})
		hostDisplaySwitchRow(c.Key("blur"), text("模糊效果", "Blur"), p.Blur, materialUnavailable, func(value bool) {
			persist(hostDisplayPreferencesPatch{Blur: &value})
		})
		hostDisplaySwitchRow(c.Key("sidebar-only"), text("仅侧边栏透明", "Sidebar only"), p.SidebarOnly, materialUnavailable, func(value bool) {
			persist(hostDisplayPreferencesPatch{SidebarOnly: &value})
		})
		zoom := p.Zoom
		ui.Row(c.Key("zoom-row")).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
			appText(c, text("界面缩放", "Zoom")).FontSize(hostDisplayScaledSize(c, 14)).Grow(1)
			if ui.Slider(c.Key("zoom"), &zoom, 0.5, 2).Step(0.1).Label(text("界面缩放", "Zoom")).Width(200).Height(32).Disabled(unavailable).Changed() {
				zoom = math.Round(zoom*10) / 10
				persist(hostDisplayPreferencesPatch{Zoom: &zoom})
			}
			appText(c, fmt.Sprintf("%.0f%%", p.Zoom*100)).FontSize(hostDisplayScaledSize(c, 12)).Width(hostDisplayScaledSize(c, 42)).TextAlign(ui.End)
		})
		if a.hostDisplayError != "" {
			appText(c, a.hostDisplayError).FontSize(hostDisplayScaledSize(c, 12)).TextColor(c.Theme().Danger).FillWidth().Selectable()
		}
		if *status != "" && a.hostDisplayError == "" {
			small(c, *status).FontSize(hostDisplayScaledSize(c, 12))
		}
		if ui.Button(c.Key("reload"), text("重新加载显示配置", "Reload display preferences")).Height(hostDisplayScaledSize(c, 32)).Clicked() {
			p, err := loadHostDisplayPreferences(a.stateDir)
			*status = ""
			if err != nil {
				a.hostDisplayError = err.Error()
			} else {
				a.hostDisplay, a.hostDisplayLoaded, a.hostDisplayError = p, true, ""
				a.sidebarCollapsed = p.Terminal
				if err := applyHostDisplayZoom(c, p.Zoom); err != nil {
					a.hostDisplayError = err.Error()
				}
			}
		}
	})
}

func hostDisplaySwitchRow(c *ui.Context, label string, value, disabled bool, changed func(bool)) {
	ui.Row(c).FillWidth().MinHeight(hostDisplayScaledSize(c, 32)).Gap(12).AlignItems(ui.Center).Children(func() {
		appText(c, label).FontSize(hostDisplayScaledSize(c, 14)).Grow(1)
		if ui.Switch(c, &value).Label(label).Disabled(disabled).Changed() {
			changed(value)
		}
	})
}
