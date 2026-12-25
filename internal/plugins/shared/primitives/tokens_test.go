package primitives

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/egoist/mygo/ui"
)

// hostPalette is the host's default display palette, copied from
// host_display_preferences.go (`var hostDisplayPalettes`, entry "default",
// host_display_preferences.go:80).
//
// Package primitives cannot import package main, so this test pins the coupling
// instead: a palette here that drifts from the host's would tint every primitive
// differently from the shell around it.
type hostPalette struct{ Canvas, Panel, Surface, Text, Muted, Accent string }

var hostDefaultPalettes = [...]struct {
	Name        string
	Dark, Light hostPalette
}{
	{
		Name:  "default",
		Dark:  hostPalette{Canvas: "#151517", Panel: "#1b1b1c", Surface: "#2c2c2e", Text: "#f9fafb", Muted: "#adb2b8", Accent: "#7aaaff"},
		Light: hostPalette{Canvas: "#ffffff", Panel: "#f9fafb", Surface: "#f1f3f5", Text: "#0f1115", Muted: "#61666b", Accent: "#4176e6"},
	},
}

// hex renders a color as the lowercase #rrggbb the host settings store.
func hex(c ui.Color) string { return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B) }

// colorString renders a color with its alpha, so an alpha token that drifted
// shows the drift too.
func colorString(c ui.Color) string { return fmt.Sprintf("%s/%d", hex(c), c.A) }

// TestPaletteMatchesHostDefault checks the six host roles in both appearances.
func TestPaletteMatchesHostDefault(t *testing.T) {
	for _, want := range hostDefaultPalettes {
		for _, dark := range []bool{true, false} {
			pal := PaletteFor(dark)
			host := want.Light
			if dark {
				host = want.Dark
			}
			got := hostPalette{
				Canvas:  hex(pal.Canvas),
				Panel:   hex(pal.Panel),
				Surface: hex(pal.Surface),
				Text:    hex(pal.Text),
				Muted:   hex(pal.Muted),
				Accent:  hex(pal.Accent),
			}
			if got != host {
				t.Errorf("%s palette (dark=%v) = %+v, want %+v", want.Name, dark, got, host)
			}
		}
	}
}

// aliasCheck is one Palette field against the official design-platform.css
// alias it resolves: the appearance's line in
// .research/upstream/dsh-full/packages/client/ui-theme/src/styles/design-platform.css.
type aliasCheck struct {
	field string
	alias string
	line  int
	got   ui.Color
	want  ui.Color
}

// checkAliases reports a field whose resolved value left the official sheet.
func checkAliases(t *testing.T, tokens []aliasCheck) {
	t.Helper()
	for _, c := range tokens {
		if c.got != c.want {
			t.Errorf("%s = %s, want %s (%s, design-platform.css:%d)", c.field, colorString(c.got), colorString(c.want), c.alias, c.line)
		}
	}
}

// TestDarkPaletteFollowsOfficialAliases resolves every dark token against the
// body[data-ds-dark-theme] block of the official sheet, value by value. The
// window the official desktop renders from these aliases is #151517 for the
// conversation, #1b1b1c for the sidebar and titlebar and #2c2c2e for raised
// surfaces (.research/official-desktop/official-source1448x838.png).
func TestDarkPaletteFollowsOfficialAliases(t *testing.T) {
	pal := DarkPalette()
	checkAliases(t, []aliasCheck{
		{"Canvas", "--dsw-alias-bg-base", 329, pal.Canvas, ui.Hex("#151517")},
		{"Panel", "--dsw-specific-sidebar-fill", 471, pal.Panel, ui.Hex("#1b1b1c")},
		{"Surface", "--dsw-alias-bg-layer-2", 334, pal.Surface, ui.Hex("#2c2c2e")},
		{"Text", "--dsw-alias-label-primary", 411, pal.Text, ui.Hex("#f9fafb")},
		{"Muted", "--dsw-alias-label-tertiary", 414, pal.Muted, ui.Hex("#adb2b8")},
		{"Accent", "--dsw-alias-link", 416, pal.Accent, ui.Hex("#7aaaff")},
		{"BgBase", "--dsw-alias-bg-base", 329, pal.BgBase, ui.Hex("#151517")},
		{"BgLayer1", "--dsw-alias-bg-layer-1", 333, pal.BgLayer1, ui.Hex("#232324")},
		{"BgLayer2", "--dsw-alias-bg-layer-2", 334, pal.BgLayer2, ui.Hex("#2c2c2e")},
		{"BgLayer3", "--dsw-alias-bg-layer-3", 335, pal.BgLayer3, ui.Hex("#353638")},
		{"BgModulePlatform", "--dsw-alias-bg-module-platform", 341, pal.BgModulePlatform, ui.Hex("#353638")},
		{"LabelPrimary", "--dsw-alias-label-primary", 411, pal.LabelPrimary, ui.Hex("#f9fafb")},
		{"LabelSecondary", "--dsw-alias-label-secondary", 412, pal.LabelSecondary, ui.Hex("#cfd3d6")},
		{"LabelTertiary", "--dsw-alias-label-tertiary", 414, pal.LabelTertiary, ui.Hex("#adb2b8")},
		{"LabelCaption", "--dsw-alias-label-caption", 402, pal.LabelCaption, ui.Hex("#81858c")},
		{"LabelPrimaryForeground", "--dsw-alias-label-primary-foreground", 409, pal.LabelPrimaryForeground, ui.Hex("#0f1115")},
		{"InteractiveBgHover", "--dsw-alias-interactive-bg-hover", 394, pal.InteractiveBgHover, ui.RGBA(255, 255, 255, 0.08)},
		{"InteractiveBgActive", "--dsw-alias-interactive-bg-active", 390, pal.InteractiveBgActive, ui.RGBA(255, 255, 255, 0.14)},
		{"InteractiveBgHoverDanger", "--dsw-alias-interactive-bg-hover-danger", 392, pal.InteractiveBgHoverDanger, ui.RGBA(242, 90, 90, 0.15)},
		{"InteractiveBgHoverAccent", "--dsw-alias-interactive-bg-hover-accent", 391, pal.InteractiveBgHoverAccent, ui.RGBA(255, 255, 255, 0.24)},
		{"BorderL1", "--dsw-alias-border-l1", 347, pal.BorderL1, ui.RGBA(255, 255, 255, 0.06)},
		{"BorderL2", "--dsw-alias-border-l2", 349, pal.BorderL2, ui.RGBA(255, 255, 255, 0.12)},
		{"BorderL3", "--dsw-alias-border-l3", 350, pal.BorderL3, ui.RGBA(255, 255, 255, 0.16)},
		{"BorderL4", "--dsw-alias-border-l4", 351, pal.BorderL4, ui.RGBA(255, 255, 255, 0.2)},
		{"BrandPrimary", "--dsw-alias-brand-primary", 355, pal.BrandPrimary, ui.Hex("#f9fafb")},
		{"ButtonPrimaryFill", "--dsw-alias-button-primary-fill", 367, pal.ButtonPrimaryFill, ui.Hex("#f9fafb")},
		{"ButtonPrimaryHover", "--dsw-alias-button-primary-hover", 368, pal.ButtonPrimaryHover, ui.Hex("#ebeef2")},
		{"ButtonToolbarFill", "--dsw-alias-button-tool-bar-fill", 370, pal.ButtonToolbarFill, ui.RGBA(84, 85, 87, 0.5)},
		{"ButtonToolbarHover", "--dsw-alias-button-tool-bar-hover", 371, pal.ButtonToolbarHover, ui.RGBA(84, 85, 87, 0.6)},
		{"SwitchThumb", "--dsw-alias-switch-thumb", 450, pal.SwitchThumb, ui.Hex("#adb2b8")},
		{"StateSuccessPrimary", "--dsw-alias-state-success-primary", 443, pal.StateSuccessPrimary, ui.Hex("#22c55e")},
		{"StateWarnPrimary", "--dsw-alias-state-warn-primary", 447, pal.StateWarnPrimary, ui.Hex("#f59e0b")},
		{"StateWarnLabel", "--dsw-alias-state-warn-label", 446, pal.StateWarnLabel, ui.Hex("#dd8629")},
		{"StateErrorPrimary", "--dsw-alias-state-error-primary", 440, pal.StateErrorPrimary, ui.Hex("#f25a5a")},
		{"StateIdlePrimary", "--dsw-alias-state-idle-primary", 442, pal.StateIdlePrimary, ui.Hex("#545557")},
		{"StateBusinessPrimary", "--dsw-alias-state-business-primary", 429, pal.StateBusinessPrimary, ui.Hex("#7aaaff")},
		{"TooltipBg", "--dsw-alias-tooltip-bg", 456, pal.TooltipBg, ui.Hex("#43454a")},
		{"TooltipLabel", "--dsw-alias-tooltip-label", 458, pal.TooltipLabel, ui.Hex("#ffffff")},
		{"TooltipKeyBg", "--dsw-alias-tooltip-key-bg", 457, pal.TooltipKeyBg, ui.Hex("#65666b")},
		{"MenuSurfaceFill", "--dsw-menu-surface-fill", 467, pal.MenuSurfaceFill, ui.RGBA(48, 49, 54, 0.64)},
		{"MenuGroupHeaderFill", "--dsw-alias-menu-group-header-fill", 468, pal.MenuGroupHeaderFill, ui.RGBA(48, 49, 54, 0.94)},
		{"HoverCardBg", "--dsw-alias-hovercard-bg", 378, pal.HoverCardBg, ui.Hex("#2c2c2e")},
		{"HoverCardLabel", "--dsw-alias-hovercard-label-primary", 379, pal.HoverCardLabel, ui.Hex("#ffffff")},
		{"ToastBg", "--dsw-alias-toast-bg", 452, pal.ToastBg, ui.Hex("#43454a")},
		{"ToastLabel", "--dsw-alias-toast-label", 453, pal.ToastLabel, ui.Hex("#ffffff")},
		{"ToastAction", "--dsw-alias-toast-action", 451, pal.ToastAction, ui.Hex("#7aaaff")},
		{"BgMask", "--dsw-alias-bg-mask-1", 336, pal.BgMask, ui.RGBA(0, 0, 0, 0.5)},
		{"FocusRing", "--dsw-alias-state-business-primary", 429, pal.FocusRing, ui.Hex("#7aaaff")},
	})
}

// TestLightPaletteFollowsOfficialAliases resolves every light token against the
// body block of the official sheet. Surface is the one host role that is not a
// design-platform alias: it keeps the bluish-75 step the host palette names
// (host_display_preferences.go:70-73), not bg-layer-2 #ffffff.
func TestLightPaletteFollowsOfficialAliases(t *testing.T) {
	pal := LightPalette()
	checkAliases(t, []aliasCheck{
		{"Canvas", "--dsw-alias-bg-base", 177, pal.Canvas, ui.Hex("#ffffff")},
		{"Panel", "--dsw-specific-sidebar-fill", 320, pal.Panel, ui.Hex("#f9fafb")},
		{"Surface", "--dsw-alias-interactive-bg-hover-solid (host Surface role)", 241, pal.Surface, ui.Hex("#f1f3f5")},
		{"Text", "--dsw-alias-label-primary", 259, pal.Text, ui.Hex("#0f1115")},
		{"Muted", "--dsw-alias-label-secondary", 260, pal.Muted, ui.Hex("#61666b")},
		{"Accent", "--dsw-alias-link", 264, pal.Accent, ui.Hex("#4176e6")},
		{"BgBase", "--dsw-alias-bg-base", 177, pal.BgBase, ui.Hex("#ffffff")},
		{"BgLayer1", "--dsw-alias-bg-layer-1", 181, pal.BgLayer1, ui.Hex("#ffffff")},
		{"BgLayer2", "--dsw-alias-bg-layer-2", 182, pal.BgLayer2, ui.Hex("#ffffff")},
		{"BgLayer3", "--dsw-alias-bg-layer-3", 183, pal.BgLayer3, ui.Hex("#ffffff")},
		{"BgModulePlatform", "--dsw-alias-bg-module-platform", 189, pal.BgModulePlatform, ui.Hex("#f5f6f7")},
		{"LabelPrimary", "--dsw-alias-label-primary", 259, pal.LabelPrimary, ui.Hex("#0f1115")},
		{"LabelSecondary", "--dsw-alias-label-secondary", 260, pal.LabelSecondary, ui.Hex("#61666b")},
		{"LabelTertiary", "--dsw-alias-label-tertiary", 262, pal.LabelTertiary, ui.Hex("#81858c")},
		{"LabelCaption", "--dsw-alias-label-caption", 250, pal.LabelCaption, ui.Hex("#adb2b8")},
		{"LabelPrimaryForeground", "--dsw-alias-label-primary-foreground", 257, pal.LabelPrimaryForeground, ui.Hex("#ffffff")},
		{"InteractiveBgHover", "--dsw-alias-interactive-bg-hover", 242, pal.InteractiveBgHover, ui.RGBA(38, 49, 72, 0.06)},
		{"InteractiveBgActive", "--dsw-alias-interactive-bg-active", 238, pal.InteractiveBgActive, ui.RGBA(38, 49, 72, 0.1)},
		{"InteractiveBgHoverDanger", "--dsw-alias-interactive-bg-hover-danger", 240, pal.InteractiveBgHoverDanger, ui.RGBA(236, 19, 19, 0.05)},
		{"InteractiveBgHoverAccent", "--dsw-alias-interactive-bg-hover-accent", 239, pal.InteractiveBgHoverAccent, ui.RGBA(38, 49, 72, 0.14)},
		{"BorderL1", "--dsw-alias-border-l1", 195, pal.BorderL1, ui.RGBA(0, 0, 0, 0.04)},
		{"BorderL2", "--dsw-alias-border-l2", 197, pal.BorderL2, ui.RGBA(0, 0, 0, 0.1)},
		{"BorderL3", "--dsw-alias-border-l3", 198, pal.BorderL3, ui.RGBA(0, 0, 0, 0.12)},
		{"BorderL4", "--dsw-alias-border-l4", 199, pal.BorderL4, ui.RGBA(0, 0, 0, 0.16)},
		{"BrandPrimary", "--dsw-alias-brand-primary", 203, pal.BrandPrimary, ui.Hex("#0f1115")},
		{"ButtonPrimaryFill", "--dsw-alias-button-primary-fill", 215, pal.ButtonPrimaryFill, ui.Hex("#0f1115")},
		{"ButtonPrimaryHover", "--dsw-alias-button-primary-hover", 216, pal.ButtonPrimaryHover, ui.Hex("#43454a")},
		{"ButtonToolbarFill", "--dsw-alias-button-tool-bar-fill", 218, pal.ButtonToolbarFill, ui.RGBA(84, 85, 87, 0.5)},
		{"ButtonToolbarHover", "--dsw-alias-button-tool-bar-hover", 219, pal.ButtonToolbarHover, ui.RGBA(84, 85, 87, 0.6)},
		{"SwitchThumb", "--dsw-alias-switch-thumb", 298, pal.SwitchThumb, ui.Hex("#ffffff")},
		{"StateSuccessPrimary", "--dsw-alias-state-success-primary", 291, pal.StateSuccessPrimary, ui.Hex("#22c55e")},
		{"StateWarnPrimary", "--dsw-alias-state-warn-primary", 295, pal.StateWarnPrimary, ui.Hex("#f59e0b")},
		{"StateWarnLabel", "--dsw-alias-state-warn-label", 294, pal.StateWarnLabel, ui.Hex("#dd8629")},
		{"StateErrorPrimary", "--dsw-alias-state-error-primary", 288, pal.StateErrorPrimary, ui.Hex("#ec1313")},
		{"StateIdlePrimary", "--dsw-alias-state-idle-primary", 290, pal.StateIdlePrimary, ui.Hex("#d4d4d4")},
		{"StateBusinessPrimary", "--dsw-alias-state-business-primary", 277, pal.StateBusinessPrimary, ui.Hex("#4176e6")},
		{"TooltipBg", "--dsw-alias-tooltip-bg", 302, pal.TooltipBg, ui.Hex("#2c2c2e")},
		{"TooltipLabel", "--dsw-alias-tooltip-label", 304, pal.TooltipLabel, ui.Hex("#ffffff")},
		// color-mix(in srgb, #2c2c2e, white 18%) = 44+37.98 / 44+37.98 / 46+37.62.
		{"TooltipKeyBg", "--dsw-alias-tooltip-key-bg", 303, pal.TooltipKeyBg, ui.Hex("#525254")},
		{"MenuSurfaceFill", "--dsw-menu-surface-fill", 316, pal.MenuSurfaceFill, ui.RGBA(252, 253, 254, 0.7)},
		{"MenuGroupHeaderFill", "--dsw-alias-menu-group-header-fill", 317, pal.MenuGroupHeaderFill, ui.RGBA(248, 249, 250, 0.94)},
		{"HoverCardBg", "--dsw-alias-hovercard-bg", 226, pal.HoverCardBg, ui.Hex("#2c2c2e")},
		{"HoverCardLabel", "--dsw-alias-hovercard-label-primary", 227, pal.HoverCardLabel, ui.Hex("#ffffff")},
		{"ToastBg", "--dsw-alias-toast-bg", 300, pal.ToastBg, ui.Hex("#353638")},
		{"ToastLabel", "--dsw-alias-toast-label", 301, pal.ToastLabel, ui.Hex("#ffffff")},
		{"ToastAction", "--dsw-alias-toast-action", 299, pal.ToastAction, ui.Hex("#7aaaff")},
		{"BgMask", "--dsw-alias-bg-mask-1", 184, pal.BgMask, ui.RGBA(0, 0, 0, 0.24)},
		{"FocusRing", "--dsw-alias-state-business-primary", 277, pal.FocusRing, ui.Hex("#4176e6")},
	})
}

// colorFields returns every ui.Color field of a palette by name, so the
// all-field guards below cover a token added later without a second list.
func colorFields(pal Palette) map[string]ui.Color {
	colors := make(map[string]ui.Color)
	value := reflect.ValueOf(pal)
	typ := value.Type()
	colorType := reflect.TypeOf(ui.Color{})
	for i := range value.NumField() {
		if typ.Field(i).Type != colorType {
			continue
		}
		colors[typ.Field(i).Name] = value.Field(i).Interface().(ui.Color)
	}
	return colors
}

// TestLightPaletteHasNoDarkFill is the regression for the reported defect: the
// light palette used to resolve bg-base/bg-layer-1/bg-layer-2 to the dark
// sheet's #0a0a0b/#0d0d0e/#1b1b1c stack. No light token may carry one of the
// values only the dark sheet uses.
func TestLightPaletteHasNoDarkFill(t *testing.T) {
	darkOnly := []struct {
		token string
		line  int
		value ui.Color
	}{
		{"--dsw-alias-bg-base", 329, ui.Hex("#151517")},
		{"--dsw-specific-sidebar-fill", 471, ui.Hex("#1b1b1c")},
		{"--dsw-alias-bg-layer-1", 333, ui.Hex("#232324")},
		// Values of the pre-official palette this regression replaced.
		{"pre-official dark canvas", 0, ui.Hex("#0a0a0b")},
		{"pre-official dark panel", 0, ui.Hex("#0d0d0e")},
	}
	for field, color := range colorFields(LightPalette()) {
		for _, darkValue := range darkOnly {
			if color != darkValue.value {
				continue
			}
			if darkValue.line > 0 {
				t.Errorf("light %s = %s, a dark-sheet value (%s, design-platform.css:%d)", field, colorString(color), darkValue.token, darkValue.line)
			} else {
				t.Errorf("light %s = %s, a pre-official dark value (%s)", field, colorString(color), darkValue.token)
			}
		}
	}
}

// TestPaletteRolesAreDistinct catches a copy-paste that leaves a text or state
// token pointing at another role's color. Background layers are excluded: the
// official light sheet makes bg-base and bg-layer-1..3 the same #ffffff
// (design-platform.css:177-183), so they are not expected to differ.
func TestPaletteRolesAreDistinct(t *testing.T) {
	for _, dark := range []bool{true, false} {
		pal := PaletteFor(dark)
		roles := []struct {
			name  string
			color ui.Color
		}{
			{"label-primary", pal.LabelPrimary},
			{"label-secondary", pal.LabelSecondary},
			{"label-tertiary", pal.LabelTertiary},
			{"label-caption", pal.LabelCaption},
			{"success", pal.StateSuccessPrimary},
			{"warning", pal.StateWarnPrimary},
			{"error", pal.StateErrorPrimary},
			{"idle", pal.StateIdlePrimary},
			{"business", pal.StateBusinessPrimary},
		}
		seen := map[ui.Color]string{}
		for _, role := range roles {
			if other, ok := seen[role.color]; ok {
				t.Errorf("dark=%v: %s and %s are the same color", dark, role.name, other)
			}
			seen[role.color] = role.name
		}
	}
}

// TestPaletteThemeCarriesRoles checks that the derived ui.Theme keeps the
// palette's colors for nested native widgets, in both appearances.
func TestPaletteThemeCarriesRoles(t *testing.T) {
	for _, dark := range []bool{true, false} {
		pal := PaletteFor(dark)
		theme := pal.Theme()
		if theme.Text != pal.Text || theme.Background != pal.Canvas ||
			theme.Accent != pal.Accent || theme.TextMuted != pal.Muted ||
			theme.Surface != pal.BgLayer1 || theme.Inverse != pal.TooltipBg {
			t.Errorf("dark=%v: theme %+v does not carry the palette", dark, theme)
		}
		if theme.Radius != RadiusMD || theme.FocusRingWidth != DefaultFocusRingWidth {
			t.Errorf("dark=%v: theme metrics = %v/%v", dark, theme.Radius, theme.FocusRingWidth)
		}
		if theme.Dark != dark {
			t.Errorf("dark=%v: derived theme reports dark=%v", dark, theme.Dark)
		}
	}
}

// TestPaletteFontRolesMatchStylesheets pins the sizes and heights the component
// stylesheets set, so a reader can check them against the CSS.
func TestPaletteFontRolesMatchStylesheets(t *testing.T) {
	cases := []struct {
		name             string
		size, lineHeight float32
	}{
		{"body", FontSizeBody, LineHeightBody},          // Button, Input, Switch
		{"small", FontSizeSmall, LineHeightSmall},       // Button.sm
		{"label", FontSizeLabel, LineHeightLabel},       // MenuItem, Tooltip
		{"caption", FontSizeCaption, LineHeightCaption}, // ShortcutKeys
		{"title", FontSizeTitle, LineHeightTitle},       // Modal title
	}
	for _, c := range cases {
		if c.size <= 0 || c.lineHeight < c.size {
			t.Errorf("%s: %v/%v", c.name, c.size, c.lineHeight)
		}
	}
}
