package slots

import (
	"github.com/egoist/mygo/ui"
)

// SettingsSectionHost is the native host adapter for a `settings.section`
// contribution: a contribution renders one page body, not the settings shell.
// The adapter provides host-owned rendering while built-in pages are migrated.
type SettingsSectionHost interface {
	// HostSettingsReady reports whether the settings describe snapshot is readable.
	HostSettingsReady(c *ui.Context) bool
	// HostRenderBuiltinSection renders a section the host still owns while it is
	// migrated out of the shell. Registered built-in sections bridge through it.
	HostRenderBuiltinSection(c *ui.Context, id string) bool
}

// SettingsSection is one registered settings page.
type SettingsSection struct {
	ID string
	// Owner identifies the contributor without granting any host authority.
	Owner string
	// Priority selects the winner when multiple registrations share an ID.
	Priority int
	// Icon is an official artwork name; empty means no icon.
	Icon string
	// Title carries the Chinese label used when the shell has no localization.
	Title string
	// Order sorts the navigation; lower first.
	Order int
	// DialogHidden keeps the section out of the settings modal navigation.
	DialogHidden bool
	// OpensPanel, when set, makes the navigation row leave settings and open that
	// shell panel instead of rendering a page (official 插件管理: ui-plugin-manager
	// index.ts registers id "plugins" order 15 and selecting it closes settings).
	OpensPanel string
	// AccountOnly hides the section until an account is signed in.
	AccountOnly bool
	// Render draws the page body. Built-in sections bridge to the host.
	Render func(c *ui.Context, host SettingsSectionHost)
}

var settingsSections registry[SettingsSection]

// RegisterSettingsSection registers a settings page and returns an idempotent
// cleanup for this registration only. Higher priority wins for the same ID; at
// equal priority the later registration wins. Cleanup restores a shadowed page.
func RegisterSettingsSection(section SettingsSection) func() {
	if section.ID == "" || section.Render == nil {
		return noopCleanup
	}
	return settingsSections.register(section, section.ID, section.Order, section.Priority)
}

// SettingsSections returns an independent snapshot, stably sorted by Order.
func SettingsSections() []SettingsSection {
	return registeredValues(settingsSections.snapshot())
}
