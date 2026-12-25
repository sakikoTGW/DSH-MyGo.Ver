package app

import (
	"encoding/json"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
)

// settingsAppearanceRow is ui-theme's AppearanceRow (order 10): a 16/0 group
// with an 8px gap under the 14/22 title and three 84px preference cubes
// (AppearanceRow.tsx:42-60, AppearanceRow.module.css:4-46). The selected cube
// takes --dsw-alias-bg-module-platform and --dsw-alias-border-selected; the
// others keep --dsw-alias-border-l4 (rgba(255,255,255,.2) dark,
// rgba(0,0,0,.16) light).
func (a *desktop) settingsAppearanceRow(c *ui.Context, entry settingsNamespaceView) {
	preference := a.generalPreferenceValue(entry, "preference", "system")
	disabled := !a.settings.writable || a.settings.stale[entry.NS] || a.settings.saving[entry.NS] || !a.settingsNamespaceServed(entry.NS)
	border := ui.RGBA(255, 255, 255, 51.0/255.0)
	if !c.Theme().Dark {
		border = ui.RGBA(0, 0, 0, 41.0/255.0)
	}
	ui.Column(c.Key("general-"+entry.NS+"-appearance")).FillWidth().Padding(16, 0).Gap(8).
		BorderWidth(0, 0, .5, 0).BorderColor(c.Theme().Border).Children(func() {
		appText(c, settingsPageText(c, "外观")).FontSize(14).FixedLineHeight(22).FillWidth()
		ui.Row(c).FillWidth().Height(84).Gap(8).Children(func() {
			// Cube order and glyphs: Light, Dark, System (AppearanceRow.tsx:31-35).
			for _, option := range []struct{ id, label, icon string }{
				{"light", "浅色", "☼"}, {"dark", "深色", "☾"}, {"system", "跟随系统", "▣"},
			} {
				active := preference == option.id
				label := settingsPageText(c, option.label)
				cube := ui.ButtonBase(c.Key("theme-"+option.id)).Column().Width(180).Grow(1).Shrink(1).MinWidth(0).Height(84).Gap(6).
					Justify(ui.Center).AlignItems(ui.Center).Radius(12).Border(.75, border).
					Role(ui.RoleToggleButton).Checked(active).Label(label).
					Cursor(ui.CursorPointer).Disabled(disabled)
				if active {
					cube.Background(surfaceSelector(c.Theme().Dark)).BorderColor(ui.Hex("#adb2b8"))
				}
				cube.Children(func() {
					appText(c, option.icon).FontSize(17).FixedLineHeight(20)
					appText(c, label).FontSize(14).FixedLineHeight(22).FontWeight(500)
				})
				if cube.Clicked() && !disabled {
					a.settings.theme = option.id
					a.stageSetting(entry.NS, "preference", option.id)
					a.saveClientPreferences()
					a.saveSettingsNamespace(entry)
				}
			}
		})
	})
}

// Mirrors ui-theme's FontSizeRow/FontFamilyRow and FontSettingsGroup. Values
// displayed by steppers come from the persisted namespace, not a click echo.
func (a *desktop) settingsOfficialTypography(c *ui.Context, entry settingsNamespaceView) {
	var values map[string]any
	// A row whose Host namespace is absent has no document to parse; it keeps the
	// official defaults instead of surfacing a parse error (AppearanceRow and
	// FontSettingsGroup read client stores, not the settings document).
	if len(entry.Value) > 0 {
		if json.Unmarshal(entry.Value, &values) != nil {
			small(c, officialText(c, "字体设置无法解析。")).TextColor(c.Theme().Danger)
			return
		}
	}
	a.settingsFontSizeRow(c, entry, values, "fontSize", "字号大小", "仅影响会话内容的字号", 10, 22, 14, true)
	if !a.settings.fontSettingsOpen {
		return
	}
	a.settingsFontFamilyRow(c, entry, values, "textFontFamily", "正文字体", "用于界面与会话正文。多个字体用逗号分隔，留空使用默认字体")
	a.settingsFontFamilyRow(c, entry, values, "codeFontFamily", "代码字体", "用于代码块、行内代码与工具输出。多个字体用逗号分隔，留空使用默认字体")
	a.settingsFontSizeRow(c, entry, values, "codeFontSize", "代码字号", "用于代码块、行内代码与工具输出", 10, 16, 11, false)
	a.settingsFontFamilyRow(c, entry, values, "terminalFontFamily", "终端字体", "用于侧栏终端。多个字体用逗号分隔，留空使用默认字体")
	a.settingsFontSizeRow(c, entry, values, "terminalFontSize", "终端字号", "用于侧栏终端", 10, 20, 13, false)
}

func settingsTypographyRow(c *ui.Context, title, description string, controls func()) {
	title = officialTextFrom(c, settingsThemeLocale, title)
	description = officialTextFrom(c, settingsThemeLocale, description)
	ui.Row(c).FillWidth().Padding(16, 0).Gap(8).AlignItems(ui.Center).BorderWidth(0, 0, .5, 0).BorderColor(c.Theme().Border).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Padding(0, 12, 0, 0).Gap(4).Children(func() {
			appText(c, title).FontSize(14).FixedLineHeight(22).FillWidth()
			small(c, description).FontSize(12).FixedLineHeight(18).FillWidth()
		})
		controls()
	})
}

func (a *desktop) settingsFontSizeRow(c *ui.Context, entry settingsNamespaceView, values map[string]any, field, title, description string, minimum, maximum, fallback int, disclosure bool) {
	value := fallback
	if number, ok := values[field].(float64); ok {
		value = int(number)
	}
	disabled := !a.settings.writable || a.settings.stale[entry.NS] || a.settings.saving[entry.NS] || !a.settingsNamespaceServed(entry.NS)
	settingsTypographyRow(c.Key(field), title, description, func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			stepper := ui.Box(c).Size(72, 36).Shrink(0).Radius(12).Background(surfaceSelector(c.Theme().Dark))
			stepper.Children(func() {
				ui.Row(c).Fill().Justify(ui.Center).AlignItems(ui.Center).Children(func() {
					appText(c, strconv.Itoa(value)).FontSize(14).FixedLineHeight(22).MinWidth(18).TextAlign(ui.Center)
				})
				arrows := ui.Column(c).Absolute().Right(8).Top(5).Gap(2)
				if !stepper.Hovered() && !stepper.FocusWithin() {
					arrows.Opacity(0)
				}
				arrows.Children(func() {
					increase, decrease := "增大"+title, "减小"+title
					if field == "fontSize" {
						increase, decrease = "增大字号", "减小字号"
					}
					up := ui.ButtonBase(c.Key(field+"-increase")).Size(17, 12).Center().Radius(3).Label(officialTextFrom(c, settingsThemeLocale, increase)).Disabled(disabled || value >= maximum).Cursor(ui.CursorPointer)
					up.Children(func() { glyph(c, "chevron-down-outline-regular", 9).Rotate(180) })
					if up.Clicked() {
						a.commitOfficialTypography(entry.NS, field, value+1)
					}
					down := ui.ButtonBase(c.Key(field+"-decrease")).Size(17, 12).Center().Radius(3).Label(officialTextFrom(c, settingsThemeLocale, decrease)).Disabled(disabled || value <= minimum).Cursor(ui.CursorPointer)
					down.Children(func() { glyph(c, "chevron-down-outline-regular", 9) })
					if down.Clicked() {
						a.commitOfficialTypography(entry.NS, field, value-1)
					}
				})
			})
			small(c, "px").FontSize(14).FixedLineHeight(22)
			if disclosure {
				label := officialTextFrom(c, settingsThemeLocale, "更多字体设置")
				expander := ui.ButtonBase(c.Key("font-settings-disclosure")).Size(24, 24).Center().Radius(4).Label(label).Expanded(a.settings.fontSettingsOpen).Tooltip(label).Cursor(ui.CursorPointer)
				expander.Children(func() {
					icon := glyph(c, "chevron-down-outline-regular", 12)
					if a.settings.fontSettingsOpen {
						icon.Rotate(180)
					}
				})
				if expander.Clicked() {
					a.settings.fontSettingsOpen = !a.settings.fontSettingsOpen
				}
			}
		})
	})
}

type settingsFontFamilyInput struct {
	text, persisted, error string
	focused                bool
}

func (a *desktop) settingsFontFamilyRow(c *ui.Context, entry settingsNamespaceView, values map[string]any, field, title, description string) {
	persisted, _ := values[field].(string)
	settingsTypographyRow(c.Key(field), title, description, func() {
		fieldBox := ui.Column(c).Width(240).MinWidth(0).Shrink(1).Gap(4)
		state := ui.Local(fieldBox, "font-family-input", func() settingsFontFamilyInput {
			return settingsFontFamilyInput{text: persisted, persisted: persisted}
		})
		if state.persisted != persisted {
			state.text, state.persisted, state.error = persisted, persisted, ""
		}
		fieldBox.Children(func() {
			input := ui.TextInput(c.Key(field+"-input"), &state.text).FillWidth().Height(36).Label(officialTextFrom(c, settingsThemeLocale, title)).Placeholder(officialTextFrom(c, settingsThemeLocale, "默认")).MaxLength(200).Disabled(!a.settings.writable || a.settings.stale[entry.NS] || a.settings.saving[entry.NS] || !a.settingsNamespaceServed(entry.NS))
			input.Changed()
			focused := input.Focused()
			if input.Submitted() || state.focused && !focused {
				normalized := settingsNormalizeFontFamily(state.text)
				if utf8.RuneCountInString(normalized) > 200 {
					state.error = "字体列表不能超过 200 个字符。"
				} else {
					state.text, state.error = normalized, ""
					if normalized != persisted {
						a.commitOfficialTypography(entry.NS, field, normalized)
					}
				}
			}
			state.focused = focused
			if state.error != "" {
				small(c, state.error).FontSize(12).TextColor(c.Theme().Danger).FillWidth()
			}
		})
	})
}

func (a *desktop) commitOfficialTypography(namespace, field string, value any) {
	entry, ok := a.settingsNamespace(namespace)
	if !ok || !a.settings.writable || a.settings.stale[namespace] || a.settings.saving[namespace] {
		return
	}
	a.stageSetting(namespace, field, value)
	a.saveSettingsNamespace(entry)
}

// Same normalization as official ui-theme normalizeFontFamily; no CSS or JS is
// executed. Empty input restores the role's built-in font stack.
func settingsNormalizeFontFamily(value string) string {
	generic := map[string]bool{"serif": true, "sans-serif": true, "monospace": true, "cursive": true, "fantasy": true, "system-ui": true, "ui-serif": true, "ui-sans-serif": true, "ui-monospace": true, "ui-rounded": true, "emoji": true, "math": true, "fangsong": true, "-apple-system": true, "blinkmacsystemfont": true}
	var families []string
	for _, name := range strings.Split(value, ",") {
		name = strings.Map(func(r rune) rune {
			if r == '"' || r == '\'' || r == '\\' || r == '<' || r == '>' || r < 32 || r == 127 {
				return -1
			}
			if unicode.IsSpace(r) {
				return ' '
			}
			return r
		}, name)
		name = strings.Join(strings.Fields(name), " ")
		if name == "" {
			continue
		}
		if !generic[strings.ToLower(name)] {
			name = "\"" + name + "\""
		}
		families = append(families, name)
	}
	return strings.Join(families, ", ")
}
