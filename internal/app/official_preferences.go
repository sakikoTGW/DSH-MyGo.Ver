package app

import (
	"encoding/json"
	"strings"

	"github.com/egoist/mygo/ui"
)

func (a *desktop) adaptiveSurface(c *ui.Context, _ string) ui.Color {
	return c.Theme().Surface
}
func (a *desktop) applyOfficialTypography(theme *ui.Theme) {
	cfg := a.settings.drafts["ui-theme"]
	if family, ok := cfg["textFontFamily"].(string); ok && strings.TrimSpace(family) != "" {
		theme.Font = chatFontFamily(family, "Segoe UI, Microsoft YaHei")
	}
}
func (a *desktop) clearSettingsFieldDrafts(ns string) {
	prefix := ns + ":"
	for key := range a.settings.fieldTexts {
		if strings.HasPrefix(key, prefix) {
			delete(a.settings.fieldTexts, key)
		}
	}
	for key := range a.settings.fieldErrors {
		if strings.HasPrefix(key, prefix) {
			delete(a.settings.fieldErrors, key)
		}
	}
}
func (a *desktop) settingsFieldsInvalid(ns string) bool {
	prefix := ns + ":"
	for key, message := range a.settings.fieldErrors {
		if message != "" && strings.HasPrefix(key, prefix) {
			return true
		}
	}
	return false
}
func (a *desktop) setSettingsFieldError(ns string, path []string, message string) {
	if a.settings.fieldErrors == nil {
		a.settings.fieldErrors = map[string]string{}
	}
	key := settingsPathKey(ns, path)
	if message == "" {
		delete(a.settings.fieldErrors, key)
	} else {
		a.settings.fieldErrors[key] = message
	}
}

// The official code view is the default gate for trajectory visibility; the
// desktop-only 始终显示轨迹 option can opt out of that gate without changing
// the cached value. Older preferences only have developerTools, which still
// controls interactive HTML separately.
func (a *desktop) codeViewEnabled() bool {
	if a.settings.codeView != nil {
		return *a.settings.codeView
	}
	return a.settings.developerTools
}

// trajectoryVisible reports whether the 轨迹 tab is reachable: either the
// official code view is on or the user opted into the desktop-only always-show
// option. Default behavior stays identical to the official gate.
func (a *desktop) trajectoryVisible() bool {
	return a.codeViewEnabled() || a.settings.trajectoryAlways
}

func (a *desktop) showTrajectoryOrSettings(focus string) {
	if !a.trajectoryVisible() {
		a.openSettings("general")
		a.settings.revealCodeView = true
		return
	}
	a.activeTab, a.trajectoryFocus = "trajectory", focus
}

func (a *desktop) syncOfficialClientPreferences() {
	a.loadClientPreferences()
	if entry, ok := a.settingsNamespace("ui-settings"); ok {
		var saved struct {
			Enabled *bool `json:"enabled"`
		}
		if json.Unmarshal(entry.Value, &saved) == nil && saved.Enabled != nil {
			a.settings.codeView = saved.Enabled
			if !*saved.Enabled && !a.settings.trajectoryAlways && a.activeTab == "trajectory" {
				a.activeTab, a.trajectoryFocus = "", ""
			}
		}
	}
	if cfg := a.settings.drafts["locale"]; cfg != nil {
		if locale, ok := cfg["preference"].(string); ok && locale != "" {
			a.settings.locale = locale
		}
	}
	if cfg := a.settings.drafts["ui-theme"]; cfg != nil {
		if theme, ok := cfg["preference"].(string); ok && (theme == "system" || theme == "light" || theme == "dark") {
			a.settings.theme = theme
		}
	}
}
func (a *desktop) resetSettingPath(entry settingsNamespaceView, path []string) {
	ns := entry.NS
	if a.settings.edits[ns] == nil {
		a.settings.edits[ns] = map[string]settingsPathOp{}
	}
	copied := append([]string{}, path...)
	a.settings.edits[ns][settingsPathKey(ns, path)] = settingsPathOp{Op: "unset", Path: copied}
	var base map[string]any
	_ = json.Unmarshal(entry.Base, &base)
	settingsSetValueAt(a.settings.drafts[ns], path, settingsValueAt(base, path))
	delete(a.settings.fieldTexts, settingsPathKey(ns, path))
	delete(a.settings.fieldErrors, settingsPathKey(ns, path))
}
