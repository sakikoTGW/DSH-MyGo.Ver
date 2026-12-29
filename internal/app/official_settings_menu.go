package app

import (
	"github.com/egoist/mygo/ui"
)

// Chrome shared by the composer's permission and model menus, which are the
// official client's Menu / MenuSurface primitives:
//
//   - card: Menu.module.css:6-26 (padding 4, --dsw-elevation-prominent,
//     --dsh-menu-row-height 34), MenuSurface.module.css:1-4 (radius 16) and
//     MenuSurface.module.css:21-29 (--dsw-menu-surface-fill plus
//     --dsw-menu-backdrop-filter, gradient-shadow-text.css:20).
//   - row: Menu.module.css:205-220 (min-height 34, padding 6px 8px, gap 6,
//     radius 12, font 13/20), :284-298 (icon 14, check 14) and :331-334
//     (the trailing check is the selected marker, not a fill).
//   - group heading: MenuGroup.module.css:19-29 (11/16, weight 500,
//     padding 4px 7px 2px, label-tertiary), the heading ModelSelect uses for
//     provider groups.
//
// Dark values come from design-platform.css:341-469 (menu surface
// rgba(48,49,54,.64), menu icon = label-primary-dimmed, label-tertiary =
// neutral-bluish-400); light values from the same file's light block
// (:189-330).
const (
	settingsMenuCardPadding  = float32(4)
	settingsMenuCardRadius   = float32(16)
	settingsMenuRowRadius    = float32(12)
	settingsMenuRowMinHeight = float32(34)
	settingsMenuIconSize     = float32(14)
	settingsMenuCheckSize    = float32(14)
	settingsMenuChevronSize  = float32(12)

	// settingsMenuBackdropBlur is --dsw-menu-backdrop-filter: blur(40px)
	// (gradient-shadow-text.css:20) in DIPs; Element.BackdropBlur takes the
	// Gaussian's standard deviation, as CSS blur() does. The saturate(150%)
	// half of the filter has no native counterpart and is not applied.
	settingsMenuBackdropBlur = float32(40)
)

// settingsMenuFill is the menu card's --dsw-menu-surface-fill
// (design-platform.css:467 dark, :316 light).
func settingsMenuFill(c *ui.Context) ui.Color {
	if c.Theme().Dark {
		return ui.RGBA(48, 49, 54, 0.64)
	}
	return ui.RGBA(252, 253, 254, 0.70)
}

// settingsMenuStroke is --dsw-elevation-stroke-color: --dsw-alias-border-l1
// (Menu.module.css:16; design-platform.css:347 dark, :195 light).
func settingsMenuStroke(c *ui.Context) ui.Color {
	if c.Theme().Dark {
		return ui.RGBA(255, 255, 255, 0.06)
	}
	return ui.RGBA(0, 0, 0, 0.04)
}

// settingsMenuIconColor is --dsw-alias-menu-icon (design-platform.css:415
// dark = label-primary-dimmed neutral-bluish-100, :256 light =
// neutral-bluish-950).
func settingsMenuIconColor(c *ui.Context) ui.Color {
	if c.Theme().Dark {
		return ui.Hex("#ebeef2")
	}
	return ui.Hex("#151517")
}

// settingsMenuTertiary is --dsw-alias-label-tertiary: neutral-bluish-400
// #adb2b8 in dark (design-platform.css:414) and neutral-bluish-600 #81858c in
// light (:262).
func settingsMenuTertiary(c *ui.Context) ui.Color {
	if c.Theme().Dark {
		return ui.Hex("#adb2b8")
	}
	return ui.Hex("#81858c")
}

// settingsMenuCard applies the Menu primitive's card chrome: 4px padding,
// 16px radius, the translucent menu surface with its backdrop blur, and the
// prominent elevation (0.5px stroke + 0 3px 8px rgba(0,0,0,.04) +
// 0 0 20px rgba(0,0,0,.05), gradient-shadow-text.css:33-35).
func settingsMenuCard(c *ui.Context, panel ui.Element) ui.Element {
	card := panel.Column().Padding(settingsMenuCardPadding).Radius(settingsMenuCardRadius).
		Background(settingsMenuFill(c)).BackdropBlur(settingsMenuBackdropBlur)
	return card.Shadow(0, 0, 0, 0.5, settingsMenuStroke(c)).
		Shadow(0, 3, 8, 0, ui.RGBA(0, 0, 0, 0.04)).
		Shadow(0, 0, 20, 0, ui.RGBA(0, 0, 0, 0.05)).Clip()
}

// settingsMenuRowFrame is one menu cell before its content: the official
// .item's min-height 34, padding 6px 8px, gap 6 and radius 12, with the
// interactive-bg-hover fill while the pointer is on it (Menu.module.css:205-234).
// The returned row already carries the hover background; callers add content
// and then the click handler.
func settingsMenuRowFrame(c *ui.Context, label string) ui.Element {
	row := ui.ButtonBase(c).Row().MinHeight(settingsMenuRowMinHeight).
		Padding(6, 8).Gap(6).Radius(settingsMenuRowRadius).AlignItems(ui.Center).
		Label(label).Cursor(ui.CursorPointer)
	if row.Hovered() {
		row.Background(c.Theme().SurfaceHover)
	}
	return row
}

// settingsMenuItem is one checkable menu row: optional leading icon (14px,
// --dsw-alias-menu-icon), the label run with an optional trailing badge
// (PermissionSelect.tsx:115-120: the badge follows the label text inside the
// growing label cell, PermissionSelect.module.css:54-76), and the trailing
// check that marks the selected value (Menu.module.css:284-298, 331-334).
func settingsMenuItem(c *ui.Context, label, iconName, badge string, checked bool) ui.Element {
	return settingsMenuItemKeyed(c, nil, label, iconName, badge, checked)
}

// settingsMenuItemKeyed is settingsMenuItem with the menu item's SDK identity as
// its element key: the acceptance harness selects catalog values by that key.
func settingsMenuItemKeyed(c *ui.Context, key any, label, iconName, badge string, checked bool) ui.Element {
	row := settingsMenuRowFrame(c, label).Role(ui.RoleMenuItemRadio).Checked(checked)
	if key != nil {
		row = row.Key(key)
	}
	row.Children(func() {
		if iconName != "" {
			glyph(c, iconName, settingsMenuIconSize).TextColor(settingsMenuIconColor(c))
		}
		ui.Row(c).Gap(4).Grow(1).MinWidth(0).AlignItems(ui.Center).Children(func() {
			appText(c, label).FontSize(13).FixedLineHeight(20).Shrink(1).MinWidth(0).
				SingleLine().TextColor(c.Theme().Text)
			if badge != "" {
				appText(c, badge).FontSize(8).FixedLineHeight(10).FontWeight(500).
					LetterSpacing(0.2).Shrink(0).TextColor(settingsMenuTertiary(c))
			}
		})
		if checked {
			glyph(c, "check-outline-regular", settingsMenuCheckSize).TextColor(c.Theme().Text)
		}
	})
	return row
}

// settingsMenuGroupHeading is a non-interactive group label above a section of
// rows: MenuGroup.module.css:19-29, 11/16 weight 500 label-tertiary, padding
// 4px 7px 2px.
func settingsMenuGroupHeading(c *ui.Context, label string) ui.Element {
	return appText(c, label).FontSize(11).FontWeight(500).FixedLineHeight(16).
		FillWidth().Padding(4, 7, 2, 7).SingleLine().TextColor(settingsMenuTertiary(c))
}

// settingsMenuCell is one row of the model menu's root pane: the label on the
// left, the current value in the tertiary tone, and a right chevron
// (ModelSelect.module.css:343-394, 34px high, padding 0 8, gap 6).
func settingsMenuCell(c *ui.Context, label, value string, action func()) {
	settingsMenuCellEnabled(c, label, value, true, action)
}

func settingsMenuCellEnabled(c *ui.Context, label, value string, enabled bool, action func()) {
	row := ui.ButtonBase(c).Row().Height(settingsMenuRowMinHeight).FillWidth().
		Padding(0, 8).Gap(6).Radius(settingsMenuRowRadius).AlignItems(ui.Center).
		Label(label + " " + value).Cursor(ui.CursorPointer).Disabled(!enabled)
	if !enabled {
		row.Opacity(.6)
	} else if row.Hovered() {
		row.Background(c.Theme().SurfaceHover)
	}
	row.Children(func() {
		appText(c, label).FontSize(13).FixedLineHeight(20).Shrink(0).TextColor(c.Theme().Text)
		appText(c, value).FontSize(13).FixedLineHeight(20).Grow(1).MinWidth(0).
			SingleLine().TextAlign(ui.End).TextColor(settingsMenuTertiary(c))
		glyph(c, "chevron-right-outline-regular", settingsMenuChevronSize).TextColor(settingsMenuTertiary(c))
	})
	if enabled && row.Clicked() {
		action()
	}
}

// settingsMenuNote is the disabled status row a menu shows while its data is
// unavailable (ModelSelect.module.css:136-142: 12/18 label-tertiary, 8px
// padding).
func settingsMenuNote(c *ui.Context, text string) ui.Element {
	return appText(c, text).FontSize(12).FixedLineHeight(18).Padding(8).
		SingleLine().TextColor(settingsMenuTertiary(c))
}
