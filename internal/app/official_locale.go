package app

import (
	uilocale "dsh-mygo/internal/ui/locale"
	"encoding/json"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// officialText translates exact, static UI copy only. Do not pass user text.
func officialText(c *ui.Context, text string) string {
	return officialTextFrom(c, "", text)
}

// officialTextFrom resolves ambiguous copy with an official client package name.
func officialTextFrom(c *ui.Context, owner, text string) string {
	locale := ""
	if c != nil {
		locale = c.Locale()
	}
	return officialTextForLanguage(locale, owner, text)
}

// officialTextForLanguage resolves one static string against the official
// per-language dictionaries. Chinese is the source copy; a language without a
// translation falls back to English, then to the source text.
func officialTextForLanguage(language, owner, text string) string {
	return uilocale.Text(language, owner, text)
}

// localizedText picks the copy for shell-owned strings that are not in the
// official dictionaries: the source language first, then the official English
// fallback, then the caller's English variant.
func localizedText(c *ui.Context, chinese, english string) string {
	locale := ""
	if c != nil {
		locale = c.Locale()
	}
	return localizedTextForLanguage(locale, chinese, english)
}

func localizedTextForLanguage(locale, chinese, english string) string {
	language := officialLanguageID(locale)
	if language == "" || language == "zh" {
		return chinese
	}
	if translated := officialTextForLanguage(locale, "", chinese); translated != chinese {
		return translated
	}
	if english != "" {
		return english
	}
	return chinese
}

var officialLanguageOptions = uilocale.Options()

func officialLanguageID(language string) string { return uilocale.LanguageID(language) }

func officialEnglishText(text string) (string, bool) { return uilocale.LookupEnglish("", text) }

func (a *desktop) settingsLanguageRow(c *ui.Context, entry settingsNamespaceView) {
	const ns = "locale"
	var saved struct {
		Preference string `json:"preference"`
	}
	_ = json.Unmarshal(entry.Value, &saved)
	selected := officialLanguageID(saved.Preference)
	if selected == "" {
		selected = officialLanguageID(c.Locale())
	}
	if selected == "" {
		selected = "en" // Fallback used by the official locale service.
	}
	options := officialLanguageOptions
	label := options[0].Label
	for _, option := range options {
		if option.ID == selected {
			label = option.Label
		}
	}
	title := officialText(c, "语言")
	disabled := !a.settings.writable || a.settings.stale[ns] || a.settings.saving[ns] || !a.settingsNamespaceServed(ns)
	ui.Row(c.Key("settings-language")).FillWidth().Padding(16, 0).Gap(8).AlignItems(ui.Center).
		BorderWidth(0, 0, .5, 0).BorderColor(c.Theme().Border).Children(func() {
		appText(c, title).FontSize(14).FixedLineHeight(22).Grow(1).MinWidth(0)
		button := ui.ButtonBase(c.Key("settings-language-selector")).Row().Height(36).Padding(0, 14).
			Gap(12).Radius(12).AlignItems(ui.Center).Label(title + ": " + label).Disabled(disabled).
			Background(surfaceSelector(c.Theme().Dark)).Cursor(ui.CursorPointer)
		if !disabled && button.Hovered() {
			button.Background(c.Theme().SurfaceHover)
		}
		button.Children(func() {
			appText(c, label).FontSize(14).FixedLineHeight(22).Lang(selected)
			glyph(c, "chevron-down-outline-regular", 12)
		})
		button.Menu(func(m *ui.Menu) {
			for _, option := range options {
				if !m.Item(option.Label).ID(option.ID).Radio(option.ID == selected).Disabled(disabled).Chosen() {
					continue
				}
				current, ok := a.settingsNamespace(ns)
				if !ok || !a.settings.writable || a.settings.stale[ns] || a.settings.saving[ns] {
					return
				}
				// The native shell owns its copy table, so switch locally first:
				// an older Host that only registers zh/en cannot veto the eight
				// languages this build ships.
				a.settings.locale = option.ID
				a.saveClientPreferences()
				if a.window != nil {
					// Do not change the engine's language inside the frame that
					// is drawing the menu; rebuild after the click settles.
					a.window.Update(func() { mygo.App.SetLocale(option.ID) })
				}
				a.stageSetting(ns, "preference", option.ID)
				a.saveSettingsNamespace(current)
			}
		})
	})
}
