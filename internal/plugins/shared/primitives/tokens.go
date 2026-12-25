package primitives

import "github.com/egoist/mygo/ui"

// Radius scale, copied from ui-theme/src/styles/base.css (`--dsw-radius-*`,
// base.css:18-23).
const (
	RadiusXS    float32 = 4  // base.css:18 --dsw-radius-xs
	RadiusSM    float32 = 8  // base.css:19 --dsw-radius-sm
	RadiusMD    float32 = 12 // base.css:20 --dsw-radius-md
	RadiusLG    float32 = 16 // base.css:21 --dsw-radius-lg
	RadiusXL    float32 = 20 // base.css:22 --dsw-radius-xl
	RadiusPanel float32 = 28 // base.css:23 --dsw-radius-panel
)

// DefaultFocusRingWidth is `--dsw-focus-ring-width` as the official styles use
// it: a 2 DIP ring offset 2 DIPs outside the control (focus.css:3).
const DefaultFocusRingWidth float32 = 2

// Palette is one theme's resolved design tokens.
//
// The first six fields are the host display palette's named roles, so a
// palette built here agrees with host_display_preferences.go: Canvas, Panel,
// Surface, Text, Muted and Accent are that file's `default` palette entries for
// the same appearance. The rest are the official `--dsw-alias-*` values the
// component stylesheets read, resolved for that appearance.
//
// Components take a Palette rather than ui.Theme so that every value a
// stylesheet names stays visible and testable here in one place;
// Palette.Theme derives the ui.Theme the base widgets read.
type Palette struct {
	// Dark reports which appearance the palette resolves.
	Dark bool

	// Host display roles (host_display_preferences.go, palette "default").
	Canvas  ui.Color // window background
	Panel   ui.Color // rails, headers, control faces
	Surface ui.Color // cards and raised surfaces
	Text    ui.Color // primary text
	Muted   ui.Color // secondary text
	Accent  ui.Color // accent, focus and selection

	// Background layers (`--dsw-alias-bg-*`).
	BgBase           ui.Color
	BgLayer1         ui.Color
	BgLayer2         ui.Color
	BgLayer3         ui.Color
	BgModulePlatform ui.Color

	// Text (`--dsw-alias-label-*`).
	LabelPrimary           ui.Color
	LabelSecondary         ui.Color
	LabelTertiary          ui.Color
	LabelCaption           ui.Color
	LabelPrimaryForeground ui.Color

	// Interaction fills (`--dsw-alias-interactive-bg-*`).
	InteractiveBgHover       ui.Color
	InteractiveBgActive      ui.Color
	InteractiveBgHoverDanger ui.Color
	InteractiveBgHoverAccent ui.Color

	// Borders (`--dsw-alias-border-l*`), thinnest first.
	BorderL1 ui.Color
	BorderL2 ui.Color
	BorderL3 ui.Color
	BorderL4 ui.Color

	// Brand and button fills (`--dsw-alias-brand-*`, `--dsw-alias-button-*`).
	BrandPrimary       ui.Color
	ButtonPrimaryFill  ui.Color
	ButtonPrimaryHover ui.Color
	ButtonToolbarFill  ui.Color
	ButtonToolbarHover ui.Color

	// SwitchThumb is `--dsw-alias-switch-thumb`, the off thumb of a switch.
	SwitchThumb ui.Color

	// State colors (`--dsw-alias-state-*`).
	StateSuccessPrimary  ui.Color
	StateWarnPrimary     ui.Color
	StateWarnLabel       ui.Color
	StateErrorPrimary    ui.Color
	StateIdlePrimary     ui.Color
	StateBusinessPrimary ui.Color

	// Floating surfaces.
	TooltipBg           ui.Color // --dsw-alias-tooltip-bg
	TooltipLabel        ui.Color // --dsw-alias-tooltip-label
	TooltipKeyBg        ui.Color // --dsw-alias-tooltip-key-bg
	MenuSurfaceFill     ui.Color // --dsw-menu-surface-fill
	MenuGroupHeaderFill ui.Color
	HoverCardBg         ui.Color // --dsw-alias-hovercard-bg
	HoverCardLabel      ui.Color // --dsw-alias-hovercard-label-primary
	ToastBg             ui.Color // --dsw-alias-toast-bg
	ToastLabel          ui.Color // --dsw-alias-toast-label
	ToastAction         ui.Color // --dsw-alias-toast-action
	BgMask              ui.Color // --dsw-alias-bg-mask-1

	// FocusRing is `--dsw-focus-ring-color`, which the styles default to
	// --dsw-alias-state-business-primary.
	FocusRing          ui.Color
	FocusRingWidth     float32
	FocusRingOffset    float32
	TooltipDelayMillis int
}

// DesignTokenValue resolves one --dsw-* token for an appearance. The complete
// table is generated from ui-theme's stylesheets (tokens_generated.go).
func DesignTokenValue(name string, dark bool) (string, bool) {
	if dark {
		value, ok := DarkDesignTokens[name]
		return value, ok
	}
	value, ok := LightDesignTokens[name]
	return value, ok
}

// DarkPalette resolves the tokens for the dark appearance.
//
// Every value is the official design-platform.css alias of the workspace source
// (.research/upstream/dsh-full, 0.2.3-alpha.2); the trailing comment on each
// line cites that file's line. Canvas, Panel and Surface are also the host
// display palette's dark roles (host_display_preferences.go:52-58) and resolve
// to the three fills the official desktop window renders: --dsw-alias-bg-base
// #151517 behind the conversation, --dsw-specific-sidebar-fill #1b1b1c for the
// sidebar and titlebar, and --dsw-alias-bg-layer-2 #2c2c2e for raised surfaces.
func DarkPalette() Palette {
	return Palette{
		Dark:                     true,
		Canvas:                   ui.Hex("#151517"),            // design-platform.css:329 (--dsw-alias-bg-base, neutral-bluish-950)
		Panel:                    ui.Hex("#1b1b1c"),            // design-platform.css:471 (--dsw-specific-sidebar-fill, neutral-bluish-900)
		Surface:                  ui.Hex("#2c2c2e"),            // design-platform.css:334 (--dsw-alias-bg-layer-2, neutral-bluish-850)
		Text:                     ui.Hex("#f9fafb"),            // design-platform.css:411 (--dsw-alias-label-primary, neutral-bluish-50)
		Muted:                    ui.Hex("#adb2b8"),            // design-platform.css:414 (--dsw-alias-label-tertiary, neutral-bluish-400)
		Accent:                   ui.Hex("#7aaaff"),            // design-platform.css:416 (--dsw-alias-link, deepseek-400)
		BgBase:                   ui.Hex("#151517"),            // design-platform.css:329 (--dsw-alias-bg-base, neutral-bluish-950)
		BgLayer1:                 ui.Hex("#232324"),            // design-platform.css:333 (--dsw-alias-bg-layer-1, neutral-bluish-875)
		BgLayer2:                 ui.Hex("#2c2c2e"),            // design-platform.css:334 (--dsw-alias-bg-layer-2, neutral-bluish-850)
		BgLayer3:                 ui.Hex("#353638"),            // design-platform.css:335 (--dsw-alias-bg-layer-3, neutral-bluish-800)
		BgModulePlatform:         ui.Hex("#353638"),            // design-platform.css:341 (--dsw-alias-bg-module-platform, neutral-bluish-800)
		LabelPrimary:             ui.Hex("#f9fafb"),            // design-platform.css:411 (--dsw-alias-label-primary)
		LabelSecondary:           ui.Hex("#cfd3d6"),            // design-platform.css:412 (--dsw-alias-label-secondary, neutral-bluish-300)
		LabelTertiary:            ui.Hex("#adb2b8"),            // design-platform.css:414 (--dsw-alias-label-tertiary, neutral-bluish-400)
		LabelCaption:             ui.Hex("#81858c"),            // design-platform.css:402 (--dsw-alias-label-caption, neutral-bluish-600)
		LabelPrimaryForeground:   ui.Hex("#0f1115"),            // design-platform.css:409 (--dsw-alias-label-primary-foreground, neutral-bluish-1000)
		InteractiveBgHover:       ui.RGBA(255, 255, 255, 0.08), // design-platform.css:394 (--dsw-alias-interactive-bg-hover)
		InteractiveBgActive:      ui.RGBA(255, 255, 255, 0.14), // design-platform.css:390 (--dsw-alias-interactive-bg-active)
		InteractiveBgHoverDanger: ui.RGBA(242, 90, 90, 0.15),   // design-platform.css:392 (--dsw-alias-interactive-bg-hover-danger)
		InteractiveBgHoverAccent: ui.RGBA(255, 255, 255, 0.24), // design-platform.css:391 (--dsw-alias-interactive-bg-hover-accent)
		BorderL1:                 ui.RGBA(255, 255, 255, 0.06), // design-platform.css:347 (--dsw-alias-border-l1)
		BorderL2:                 ui.RGBA(255, 255, 255, 0.12), // design-platform.css:349 (--dsw-alias-border-l2)
		BorderL3:                 ui.RGBA(255, 255, 255, 0.16), // design-platform.css:350 (--dsw-alias-border-l3)
		BorderL4:                 ui.RGBA(255, 255, 255, 0.2),  // design-platform.css:351 (--dsw-alias-border-l4)
		BrandPrimary:             ui.Hex("#f9fafb"),            // design-platform.css:355 (--dsw-alias-brand-primary, neutral-bluish-50)
		ButtonPrimaryFill:        ui.Hex("#f9fafb"),            // design-platform.css:367 (--dsw-alias-button-primary-fill -> brand-primary)
		ButtonPrimaryHover:       ui.Hex("#ebeef2"),            // design-platform.css:368 (--dsw-alias-button-primary-hover, neutral-bluish-100)
		ButtonToolbarFill:        ui.RGBA(84, 85, 87, 0.5),     // design-platform.css:370 (--dsw-alias-button-tool-bar-fill)
		ButtonToolbarHover:       ui.RGBA(84, 85, 87, 0.6),     // design-platform.css:371 (--dsw-alias-button-tool-bar-hover)
		SwitchThumb:              ui.Hex("#adb2b8"),            // design-platform.css:450 (--dsw-alias-switch-thumb, neutral-bluish-400)
		StateSuccessPrimary:      ui.Hex("#22c55e"),            // design-platform.css:443 (--dsw-alias-state-success-primary, green-500)
		StateWarnPrimary:         ui.Hex("#f59e0b"),            // design-platform.css:447 (--dsw-alias-state-warn-primary, amber-500)
		StateWarnLabel:           ui.Hex("#dd8629"),            // design-platform.css:446 (--dsw-alias-state-warn-label, amber-600)
		StateErrorPrimary:        ui.Hex("#f25a5a"),            // design-platform.css:440 (--dsw-alias-state-error-primary, red-400)
		StateIdlePrimary:         ui.Hex("#545557"),            // design-platform.css:442 (--dsw-alias-state-idle-primary, neutral-600)
		StateBusinessPrimary:     ui.Hex("#7aaaff"),            // design-platform.css:429 (--dsw-alias-state-business-primary, deepseek-400)
		TooltipBg:                ui.Hex("#43454a"),            // design-platform.css:456 (--dsw-alias-tooltip-bg, neutral-bluish-750)
		TooltipLabel:             ui.Hex("#ffffff"),            // design-platform.css:458 (--dsw-alias-tooltip-label, neutral-bluish-00)
		TooltipKeyBg:             ui.Hex("#65666b"),            // design-platform.css:457 (--dsw-alias-tooltip-key-bg; mix of tooltip-bg with white 18%)
		MenuSurfaceFill:          ui.RGBA(48, 49, 54, 0.64),    // design-platform.css:467 (--dsw-menu-surface-fill)
		MenuGroupHeaderFill:      ui.RGBA(48, 49, 54, 0.94),    // design-platform.css:468 (--dsw-alias-menu-group-header-fill)
		HoverCardBg:              ui.Hex("#2c2c2e"),            // design-platform.css:378 (--dsw-alias-hovercard-bg, neutral-bluish-850)
		HoverCardLabel:           ui.Hex("#ffffff"),            // design-platform.css:379 (--dsw-alias-hovercard-label-primary, neutral-bluish-00)
		ToastBg:                  ui.Hex("#43454a"),            // design-platform.css:452 (--dsw-alias-toast-bg, neutral-bluish-750)
		ToastLabel:               ui.Hex("#ffffff"),            // design-platform.css:453 (--dsw-alias-toast-label, neutral-bluish-00)
		ToastAction:              ui.Hex("#7aaaff"),            // design-platform.css:451 (--dsw-alias-toast-action, deepseek-400)
		BgMask:                   ui.RGBA(0, 0, 0, 0.5),        // design-platform.css:336 (--dsw-alias-bg-mask-1)
		FocusRing:                ui.Hex("#7aaaff"),            // design-platform.css:429 (--dsw-alias-state-business-primary)
		FocusRingWidth:           DefaultFocusRingWidth,
		FocusRingOffset:          2,
		TooltipDelayMillis:       600,
	}
}

// LightPalette resolves the tokens for the light appearance.
//
// As in DarkPalette the trailing comments cite design-platform.css. Canvas,
// Panel, Text, Muted and Accent are the host palette's light roles
// (host_display_preferences.go:60-68). Surface keeps the host's bluish-75 step
// #f1f3f5 (--dsw-alias-interactive-bg-hover-solid) instead of the sheet's
// bg-layer-2 #ffffff: that one fill also carries controls and cards which the
// official client separates with its own stroke and elevation, and pure white
// would erase them against the page (host_display_preferences.go:70-73).
// BgBase and BgLayer1..3 are the sheet's three white background layers.
func LightPalette() Palette {
	return Palette{
		Dark:                     false,
		Canvas:                   ui.Hex("#ffffff"),            // design-platform.css:177 (--dsw-alias-bg-base, neutral-bluish-00)
		Panel:                    ui.Hex("#f9fafb"),            // design-platform.css:320 (--dsw-specific-sidebar-fill, neutral-bluish-50)
		Surface:                  ui.Hex("#f1f3f5"),            // design-platform.css:241 (--dsw-alias-interactive-bg-hover-solid; host Surface role, see above)
		Text:                     ui.Hex("#0f1115"),            // design-platform.css:259 (--dsw-alias-label-primary, neutral-bluish-1000)
		Muted:                    ui.Hex("#61666b"),            // design-platform.css:260 (--dsw-alias-label-secondary, neutral-bluish-700)
		Accent:                   ui.Hex("#4176e6"),            // design-platform.css:264 (--dsw-alias-link, deepseek-500)
		BgBase:                   ui.Hex("#ffffff"),            // design-platform.css:177 (--dsw-alias-bg-base, neutral-bluish-00)
		BgLayer1:                 ui.Hex("#ffffff"),            // design-platform.css:181 (--dsw-alias-bg-layer-1, neutral-bluish-00)
		BgLayer2:                 ui.Hex("#ffffff"),            // design-platform.css:182 (--dsw-alias-bg-layer-2, neutral-bluish-00)
		BgLayer3:                 ui.Hex("#ffffff"),            // design-platform.css:183 (--dsw-alias-bg-layer-3, neutral-bluish-00)
		BgModulePlatform:         ui.Hex("#f5f6f7"),            // design-platform.css:189 (--dsw-alias-bg-module-platform, neutral-bluish-60)
		LabelPrimary:             ui.Hex("#0f1115"),            // design-platform.css:259 (--dsw-alias-label-primary)
		LabelSecondary:           ui.Hex("#61666b"),            // design-platform.css:260 (--dsw-alias-label-secondary, neutral-bluish-700)
		LabelTertiary:            ui.Hex("#81858c"),            // design-platform.css:262 (--dsw-alias-label-tertiary, neutral-bluish-600)
		LabelCaption:             ui.Hex("#adb2b8"),            // design-platform.css:250 (--dsw-alias-label-caption, neutral-bluish-400)
		LabelPrimaryForeground:   ui.Hex("#ffffff"),            // design-platform.css:257 (--dsw-alias-label-primary-foreground, neutral-bluish-00)
		InteractiveBgHover:       ui.RGBA(38, 49, 72, 0.06),    // design-platform.css:242 (--dsw-alias-interactive-bg-hover)
		InteractiveBgActive:      ui.RGBA(38, 49, 72, 0.1),     // design-platform.css:238 (--dsw-alias-interactive-bg-active)
		InteractiveBgHoverDanger: ui.RGBA(236, 19, 19, 0.05),   // design-platform.css:240 (--dsw-alias-interactive-bg-hover-danger)
		InteractiveBgHoverAccent: ui.RGBA(38, 49, 72, 0.14),    // design-platform.css:239 (--dsw-alias-interactive-bg-hover-accent)
		BorderL1:                 ui.RGBA(0, 0, 0, 0.04),       // design-platform.css:195 (--dsw-alias-border-l1)
		BorderL2:                 ui.RGBA(0, 0, 0, 0.1),        // design-platform.css:197 (--dsw-alias-border-l2)
		BorderL3:                 ui.RGBA(0, 0, 0, 0.12),       // design-platform.css:198 (--dsw-alias-border-l3)
		BorderL4:                 ui.RGBA(0, 0, 0, 0.16),       // design-platform.css:199 (--dsw-alias-border-l4)
		BrandPrimary:             ui.Hex("#0f1115"),            // design-platform.css:203 (--dsw-alias-brand-primary, neutral-bluish-1000)
		ButtonPrimaryFill:        ui.Hex("#0f1115"),            // design-platform.css:215 (--dsw-alias-button-primary-fill -> brand-primary)
		ButtonPrimaryHover:       ui.Hex("#43454a"),            // design-platform.css:216 (--dsw-alias-button-primary-hover, neutral-bluish-750)
		ButtonToolbarFill:        ui.RGBA(84, 85, 87, 0.5),     // design-platform.css:218 (--dsw-alias-button-tool-bar-fill)
		ButtonToolbarHover:       ui.RGBA(84, 85, 87, 0.6),     // design-platform.css:219 (--dsw-alias-button-tool-bar-hover)
		SwitchThumb:              ui.Hex("#ffffff"),            // design-platform.css:298 (--dsw-alias-switch-thumb, neutral-bluish-00)
		StateSuccessPrimary:      ui.Hex("#22c55e"),            // design-platform.css:291 (--dsw-alias-state-success-primary, green-500)
		StateWarnPrimary:         ui.Hex("#f59e0b"),            // design-platform.css:295 (--dsw-alias-state-warn-primary, amber-500)
		StateWarnLabel:           ui.Hex("#dd8629"),            // design-platform.css:294 (--dsw-alias-state-warn-label, amber-600)
		StateErrorPrimary:        ui.Hex("#ec1313"),            // design-platform.css:288 (--dsw-alias-state-error-primary, red-600)
		StateIdlePrimary:         ui.Hex("#d4d4d4"),            // design-platform.css:290 (--dsw-alias-state-idle-primary, neutral-300)
		StateBusinessPrimary:     ui.Hex("#4176e6"),            // design-platform.css:277 (--dsw-alias-state-business-primary, deepseek-500)
		TooltipBg:                ui.Hex("#2c2c2e"),            // design-platform.css:302 (--dsw-alias-tooltip-bg, neutral-bluish-850)
		TooltipLabel:             ui.Hex("#ffffff"),            // design-platform.css:304 (--dsw-alias-tooltip-label, neutral-bluish-00)
		TooltipKeyBg:             ui.Hex("#525254"),            // design-platform.css:303 (--dsw-alias-tooltip-key-bg; mix of tooltip-bg with white 18%)
		MenuSurfaceFill:          ui.RGBA(252, 253, 254, 0.7),  // design-platform.css:316 (--dsw-menu-surface-fill)
		MenuGroupHeaderFill:      ui.RGBA(248, 249, 250, 0.94), // design-platform.css:317 (--dsw-alias-menu-group-header-fill)
		HoverCardBg:              ui.Hex("#2c2c2e"),            // design-platform.css:226 (--dsw-alias-hovercard-bg, neutral-bluish-850)
		HoverCardLabel:           ui.Hex("#ffffff"),            // design-platform.css:227 (--dsw-alias-hovercard-label-primary, neutral-bluish-00)
		ToastBg:                  ui.Hex("#353638"),            // design-platform.css:300 (--dsw-alias-toast-bg, neutral-bluish-800)
		ToastLabel:               ui.Hex("#ffffff"),            // design-platform.css:301 (--dsw-alias-toast-label, neutral-bluish-00)
		ToastAction:              ui.Hex("#7aaaff"),            // design-platform.css:299 (--dsw-alias-toast-action, deepseek-400)
		BgMask:                   ui.RGBA(0, 0, 0, 0.24),       // design-platform.css:184 (--dsw-alias-bg-mask-1)
		FocusRing:                ui.Hex("#4176e6"),            // design-platform.css:277 (--dsw-alias-state-business-primary)
		FocusRingWidth:           DefaultFocusRingWidth,
		FocusRingOffset:          2,
		TooltipDelayMillis:       600,
	}
}

// PaletteFor returns the dark palette or the light one.
func PaletteFor(dark bool) Palette {
	if dark {
		return DarkPalette()
	}
	return LightPalette()
}

// Theme derives the ui.Theme the base widgets read from the palette, so that a
// primitive nested in native widgets keeps the same colors and metrics.
func (p Palette) Theme() *ui.Theme {
	base := ui.LightTheme()
	if p.Dark {
		base = ui.DarkTheme()
	}
	t := *base
	t.Dark = p.Dark
	t.Background = p.Canvas
	t.Surface = p.BgLayer1
	t.SurfaceHover = p.InteractiveBgHover
	t.SurfacePressed = p.InteractiveBgActive
	t.Border = p.BorderL3
	t.Text = p.Text
	t.TextMuted = p.Muted
	t.Accent = p.Accent
	t.AccentHover = p.ButtonPrimaryHover
	t.AccentPressed = p.InteractiveBgActive
	t.AccentText = p.LabelPrimaryForeground
	t.InactiveAccent = p.StateIdlePrimary
	t.Danger = p.StateErrorPrimary
	t.Warning = p.StateWarnPrimary
	t.Success = p.StateSuccessPrimary
	t.Selection = p.InteractiveBgHoverAccent
	t.Focus = p.FocusRing
	t.FocusRingWidth = p.FocusRingWidth
	t.FocusRingOffset = p.FocusRingOffset
	t.Inverse = p.TooltipBg
	t.InverseText = p.TooltipLabel
	t.Radius = RadiusMD
	t.FontSize = 14
	return &t
}

// Font roles the component stylesheets set, in DIPs.
const (
	FontSizeBody    float32 = 14 // 14/22 — Button, Input, Switch, Toast
	FontSizeSmall   float32 = 12 // 12/18 — Button small, ShortcutKeys
	FontSizeLabel   float32 = 13 // 13/20 — MenuItem, Tooltip, DisclosureRow
	FontSizeCaption float32 = 11 // 11/16 — menu label, ShortcutKeys tooltip
	FontSizeTitle   float32 = 16 // 16/24 — Modal title
	FontSizeMicro   float32 = 10 // 10/15 — compact menu label
)

// Line heights paired with the sizes above.
const (
	LineHeightBody    float32 = 22
	LineHeightSmall   float32 = 18
	LineHeightLabel   float32 = 20
	LineHeightCaption float32 = 16
	LineHeightTitle   float32 = 24
	LineHeightMicro   float32 = 15
	// LineHeightTag is Tag.module.css `.tag`'s fixed 17 DIP line box.
	LineHeightTag float32 = 17
)

// Row metrics from the component stylesheets, in DIPs.
const (
	ButtonHeightMD        float32 = 36 // Button.module.css `.md`
	ButtonHeightSM        float32 = 28 // Button.module.css `.sm`
	InputHeight           float32 = 32 // Input.module.css `.wrap`
	SwitchWidth           float32 = 36 // Switch.module.css `.switch`
	SwitchHeight          float32 = 20
	SwitchThumb           float32 = 16
	CheckboxBox           float32 = 16 // Checkbox.module.css `.checkbox input`
	CheckboxMark          float32 = 12
	MenuItemHeight        float32 = 34 // Menu.module.css `--dsh-menu-row-height`
	MenuItemHeightDense   float32 = 30
	MenuItemHeightCompact float32 = 24
	DisclosureHeight      float32 = 24 // DisclosureRow.module.css `.row`
	TabHeight             float32 = 34 // SegmentedTabs.module.css `.tab`
	TabHeightSM           float32 = 30
	MenuMinWidth          float32 = 144 // Menu.module.css `.list`
	MenuMaxWidth          float32 = 360
	MenuCompactMinWidth   float32 = 156
	DialogWidth           float32 = 380 // Modal.module.css `.dialog`
	ToastTop              float32 = 40  // Toast.module.css `.toast`
	ToastMaxWidth         float32 = 640
	TooltipMaxWidthRatio  float32 = 0.5 // `.bubble` max-width: min(50vw, …)
)

// Settings form metrics, from ui-primitives/src/settings-form/: the form's
// SettingsForm.module.css and the field's fields.module.css, in DIPs.
const (
	// SettingsNoticeGap is `.readOnly`/`.unavailable`'s `margin: 0 0 12px`.
	SettingsNoticeGap float32 = 12
	// SettingsFooterGap is `.footer`'s 8 DIP gap between its children.
	SettingsFooterGap float32 = 8
	// SettingsFooterTop is `.footer`'s 16 DIP `padding-top`.
	SettingsFooterTop float32 = 16
	// SettingsFieldGap is `.field`'s 6 DIP gap between label, control and hint.
	SettingsFieldGap float32 = 6
	// SettingsFieldPadY is `.field`'s `padding: 12px 0`.
	SettingsFieldPadY float32 = 12
	// SettingsInputHeight is fields.module.css `.input`'s 34 DIP height.
	SettingsInputHeight float32 = 34
	// SettingsInputPadX is `.input`'s `padding: 0 12px`.
	SettingsInputPadX float32 = 12
	// SettingsSavePadY is `.save`'s `padding: 5px 14px`.
	SettingsSavePadY float32 = 5
	SettingsSavePadX float32 = 14
	// SettingsTagPadY and SettingsTagPadX are Tag.module.css `.tag`'s
	// `padding: 1px 8px` on the neutral badge a field shows.
	SettingsTagPadY float32 = 1
	SettingsTagPadX float32 = 8
)
