package app

import (
	"fmt"
	"math"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func hostDisplayWindowMaterial(preferences hostDisplayPreferences, goos string) (bool, mygo.Vibrancy) {
	if !preferences.Transparency || (goos != "windows" && goos != "darwin") {
		return false, mygo.VibrancyNone
	}
	if !preferences.Blur {
		return true, mygo.VibrancyNone
	}
	if goos == "windows" {
		return true, mygo.VibrancyAcrylic
	}
	return true, mygo.VibrancyUnderWindow
}

func (a *desktop) prepareHostDisplayWindow(goos string) (bool, mygo.Vibrancy) {
	a.ensureHostDisplayLoaded()
	transparent, material := hostDisplayWindowMaterial(a.hostDisplay, goos)
	a.nativeTransparencyAtLaunch = transparent
	a.nativeOpacityAtLaunch = a.hostDisplay.Opacity
	a.nativeSidebarOnlyAtLaunch = a.hostDisplay.SidebarOnly
	return transparent, material
}

func hostDisplayContrastingText(hex string) ui.Color {
	color := ui.Hex(hex)
	linear := func(value uint8) float64 {
		channel := float64(value) / 255
		if channel <= 0.04045 {
			return channel / 12.92
		}
		return math.Pow((channel+0.055)/1.055, 2.4)
	}
	luminance := 0.2126*linear(color.R) + 0.7152*linear(color.G) + 0.0722*linear(color.B)
	whiteContrast := 1.05 / (luminance + 0.05)
	blackContrast := (luminance + 0.05) / 0.05
	if whiteContrast >= blackContrast {
		return ui.Hex("#ffffff")
	}
	return ui.Hex("#000000")
}

func (a *desktop) ensureHostDisplayLoaded() {
	if a.hostDisplayLoaded {
		return
	}
	if a.stateDir == "" {
		a.hostDisplay, a.hostDisplayLoaded = defaultHostDisplayPreferences(), true
		return
	}
	preferences, err := loadHostDisplayPreferences(a.stateDir)
	if err != nil {
		a.hostDisplayError = err.Error()
		a.hostDisplay = defaultHostDisplayPreferences()
		a.hostDisplayLoaded = true
		return
	}
	a.hostDisplay, a.hostDisplayError, a.hostDisplayLoaded = preferences, "", true
	a.sidebarCollapsed = preferences.Terminal
}

func (a *desktop) saveHostDisplayPatch(patch hostDisplayPreferencesPatch) (hostDisplayPreferences, error) {
	a.ensureHostDisplayLoaded()
	if a.hostDisplayError != "" {
		return a.hostDisplay, fmt.Errorf("host display settings cannot be updated: %s", a.hostDisplayError)
	}
	current, err := loadHostDisplayPreferences(a.stateDir)
	if err != nil {
		a.hostDisplayError = err.Error()
		return a.hostDisplay, err
	}
	updated, err := mergeHostDisplayPreferences(current, patch)
	if err != nil {
		return current, err
	}
	if err := saveHostDisplayPreferences(a.stateDir, updated); err != nil {
		a.hostDisplayError = err.Error()
		return current, err
	}
	readback, err := loadHostDisplayPreferences(a.stateDir)
	if err != nil {
		a.hostDisplayError = err.Error()
		return current, err
	}
	a.hostDisplay, a.hostDisplayLoaded, a.hostDisplayError = readback, true, ""
	if patch.Terminal != nil {
		a.sidebarCollapsed = readback.Terminal
	}
	return readback, nil
}

func (a *desktop) applyHostDisplayPreferences(c *ui.Context) {
	a.ensureHostDisplayLoaded()
	if err := applyHostDisplayZoom(c, a.hostDisplay.Zoom); err != nil {
		a.hostDisplayError = err.Error()
		return
	}
	a.applyHostDisplayPalette(c)
}

// Fixed-size tool windows share the palette without zooming past their native bounds.
func (a *desktop) applyHostDisplayPalette(c *ui.Context) {
	preferences := a.hostDisplay
	dark := a.clientTheme() != "light"
	colors, err := hostDisplayColors(preferences.Palette, dark)
	if err != nil {
		a.hostDisplayError = err.Error()
		return
	}
	aliases := hostDisplayAliases(dark)
	theme := *c.Theme()
	alpha := float32(1)
	if a.nativeTransparencyAtLaunch && a.nativeOpacityAtLaunch < 100 {
		alpha = float32(a.nativeOpacityAtLaunch) / 100
	}
	canvasAlpha := alpha
	if a.nativeSidebarOnlyAtLaunch {
		canvasAlpha = 1
	}
	canvas := ui.Hex(colors.Canvas).Alpha(canvasAlpha)
	chromePanel := ui.Hex(colors.Panel).Alpha(alpha)
	contentPanel := ui.Hex(colors.Panel)
	if a.nativeTransparencyAtLaunch && !a.nativeSidebarOnlyAtLaunch {
		contentPanel = contentPanel.Alpha(alpha)
	}
	theme.Background = canvas
	theme.Surface = ui.Hex(colors.Surface)
	if preferences.Palette == "default" {
		// design-platform.css:238,242,390,394: these are translucent
		// pointer-state overlays, not an opaque Surface/Text interpolation.
		if dark {
			theme.SurfaceHover = ui.RGBA(255, 255, 255, 0.08)
			theme.SurfacePressed = ui.RGBA(255, 255, 255, 0.14)
			theme.Border = ui.RGBA(255, 255, 255, 0.12)
		} else {
			theme.SurfaceHover = ui.RGBA(38, 49, 72, 0.06)
			theme.SurfacePressed = ui.RGBA(38, 49, 72, 0.1)
			theme.Border = ui.RGBA(0, 0, 0, 0.1)
		}
	} else {
		theme.SurfaceHover = theme.Surface.Mix(ui.Hex(colors.Text), 0.06)
		theme.SurfacePressed = theme.Surface.Mix(ui.Hex(colors.Text), 0.12)
	}
	theme.Text = ui.Hex(colors.Text)
	theme.TextMuted = ui.Hex(colors.Muted)
	theme.Accent = ui.Hex(colors.Accent)
	theme.AccentHover = theme.Accent.Mix(theme.Text, 0.12)
	theme.AccentPressed = theme.Accent.Mix(theme.Text, 0.2)
	theme.AccentText = hostDisplayContrastingText(colors.Accent)
	theme.Selection = theme.Accent.Alpha(0.25)
	theme.InactiveAccent = theme.Accent
	theme.Focus = theme.Accent
	// The semantic roles are the official sheet's, not the vendored base
	// theme's: --dsw-alias-state-{error,warn,success}-primary and the tooltip
	// pair --dsw-alias-tooltip-bg / --dsw-alias-tooltip-label. They do not vary
	// with the fill palette, so they come from hostDisplayAliases; the base
	// theme only contributes them when this function never runs.
	theme.Danger = aliases.Danger
	theme.Warning = aliases.Warning
	theme.Success = aliases.Success
	theme.Inverse = aliases.Tooltip
	theme.InverseText = aliases.TooltipText
	if colors.Border != "" {
		theme.Border = ui.Hex(colors.Border)
	}
	// SetTheme replaces the default theme, including its desktop accessibility
	// adjustments. Follow them after palette overrides, keeping the chosen
	// palette's accent. Explicit per-element font sizes remain component-owned.
	systemPreferences := c.Preferences()
	systemPreferences.Accent = ui.Color{}
	c.SetTheme(theme.WithPreferences(systemPreferences))
	railBackground = contentPanel
	railChromeBackground = chromePanel
	// Session rows, the command palette and the settings navigation all read
	// --dsw-specific-sidebar-nav-item-active; the palette's Surface is not that
	// role (theme tokens are per-sheet, not per-palette).
	activeRow = aliases.NavItemActive
	// --dsw-alias-label-secondary (#cfd3d6 dark / #61666b light) and
	// --dsw-alias-label-caption (#81858c / #adb2b8) are independent sheet roles.
	// A palette that carries no Secondary/Caption of its own falls back to
	// those official roles, never to the primary text colour — the caption
	// menubar draws its idle 「应用 / 编辑」 labels from labelSecondary.
	labelSecondary = aliases.LabelSecondary
	if colors.Secondary != "" {
		labelSecondary = ui.Hex(colors.Secondary)
	}
	labelCaption = aliases.LabelCaption
	if colors.Caption != "" {
		labelCaption = ui.Hex(colors.Caption)
	}
	// --dsw-alias-label-document-preview resolves to the same values as
	// --dsw-alias-label-secondary in both appearances.
	documentMark = labelSecondary
}
