package app

import (
	"encoding/json"
	"strings"
	"time"

	"dsh-mygo/internal/plugins/shared/slots"
	"github.com/egoist/mygo/ui"
)

// settingsSectionVisible uses the same account and modal visibility as navigation.
func (a *desktop) settingsSectionVisible(section slots.SettingsSection) bool {
	return !section.DialogHidden && (!section.AccountOnly || a.accountSignedIn())
}

// firstSettingsSection follows the registered navigation order.
func (a *desktop) firstSettingsSection() string {
	for _, section := range slots.SettingsSections() {
		if a.settingsSectionVisible(section) {
			return section.ID
		}
	}
	return ""
}

// openSettings opens an explicit destination or the first visible section.
func (a *desktop) openSettings(page string) {
	if page == "" {
		page = a.firstSettingsSection()
	}
	a.settings.openedPanel = ""
	a.settings.dialogOpen = true
	a.panel = "settings"
	a.navigateSettings(page)
}

// closeSettings clears the selected page without clearing another panel destination.
func (a *desktop) closeSettings() {
	a.settings.revealCodeView = false
	a.settings.active = ""
	a.settings.dialogOpen = false
	a.settings.dialogActive = false
	a.settings.openedPanel = ""
	if a.panel == "settings" {
		a.panel = ""
	}
}

// The visible settings destinations now come from the kernel slot registry:
// MyGo-UI registers the official pages and plugins register their own sections.
func (a *desktop) navigateSettings(id string) {
	a.settings.revealCodeView = false
	a.settings.active = id
	a.settings.error, a.settings.notice = "", ""
	if id == "plugin-inventory" {
		if a.plugins.Status == "" {
			a.loadPlugins()
		}
		return
	}
	if id != "account" && id != "agent-presets" {
		a.ensureSettingsLoaded(false)
	}
}

func (a *desktop) settingsLoadState(c *ui.Context) bool {
	a.ensureSettingsLoaded(false)
	// The first describe waits for the lazy administration Host to cold-start.
	// That wait is not a failed settings read, so the UI budget starts at the
	// later of the request and the administration connection. After the Host is
	// connected, a read that never answers is reissued once; only the second
	// miss becomes the official error row.
	if !a.settings.loaded && a.settings.loading && !a.settings.loadStarted.IsZero() && a.admin.client != nil {
		started := a.settings.loadStarted
		if started.Before(a.admin.connectedAt) {
			started = a.admin.connectedAt
		}
		if time.Since(started) > 8*time.Second {
			a.settings.loading = false
			if !a.settings.loadRetried {
				a.settings.loadRetried = true
				a.ensureSettingsLoaded(true)
			} else {
				a.settings.loadError = "设置读取超时"
			}
		}
	}
	if a.settings.loadError != "" {
		appText(c, "无法读取设置："+a.settings.loadError).FontSize(13).TextColor(c.Theme().Danger).FillWidth().Selectable()
		if ui.Button(c, officialText(c, "重试")).Height(32).Clicked() {
			a.settings.loadRetried = false
			a.ensureSettingsLoaded(true)
		}
		return false
	}
	if !a.settings.loaded {
		// Preference saves reload the document in the background; keep rendering
		// the previous snapshot instead of flashing 加载中 (which tears the page
		// down for a frame on every theme or language switch).
		if len(a.settings.namespaces) > 0 {
			return true
		}
		if a.admin.client == nil {
			small(c, localizedText(c, "正在连接设置服务…", "Connecting to settings…"))
		} else {
			small(c, settingsPageText(c, "加载中…"))
		}
		return false
	}
	return true
}

func (a *desktop) settingsNamespacePage(c *ui.Context, id string) {
	if !a.settingsLoadState(c) {
		return
	}
	ns := strings.TrimPrefix(id, "namespace:")
	if entry, ok := a.settingsNamespace(ns); ok {
		appText(c, settingsNamespaceLabel(ns)).FontSize(18).FontWeight(500)
		small(c, ns).FontSize(12).Selectable()
		a.settingsNamespaceForm(c.Key("namespace/"+ns), entry)
		return
	}
	appText(c, "当前运行时没有提供此设置。 "+ns).FontSize(14).FillWidth()
	if ui.Button(c, settingsSectionName(c, "all-settings")).Height(32).Clicked() {
		a.navigateSettings("all-settings")
	}
}

func (a *desktop) settingsAllForms(c *ui.Context) {
	if !a.settingsLoadState(c) {
		return
	}
	query := strings.ToLower(strings.TrimSpace(a.settings.namespaceSearch))
	ui.TextInput(c, &a.settings.namespaceSearch).Label(officialText(c, "筛选配置项")).Placeholder(officialText(c, "按名称、配置项或字段搜索")).FillWidth().Height(36)
	count := 0
	for _, item := range a.settings.namespaces {
		entry := item
		if query != "" && !strings.Contains(strings.ToLower(settingsNamespaceLabel(entry.NS)+" "+entry.NS+" "+string(entry.Schema)), query) {
			continue
		}
		count++
		ui.Column(c.Key("all-settings/" + entry.NS)).FillWidth().Gap(8).Children(func() {
			settingsSectionTitle(c, settingsNamespaceLabel(entry.NS))
			small(c, entry.NS).FontSize(12).Selectable()
			a.settingsNamespaceForm(c, entry)
		})
	}
	if count == 0 {
		if query != "" {
			small(c, officialText(c, "没有匹配的配置项。"))
		} else {
			small(c, officialText(c, "当前运行时没有提供设置。"))
		}
	}
}

// A mutation is committed only after the official API returns the same
// namespace with an object value. Invalid responses leave the draft intact.
func settingsMutationResult(raw json.RawMessage, ns string) (settingsNamespaceView, map[string]any, error) {
	var updated settingsNamespaceView
	if err := json.Unmarshal(raw, &updated); err != nil {
		return updated, nil, err
	}
	if updated.NS != ns {
		return updated, nil, settingsResponseError("设置服务返回了不匹配的配置项。")
	}
	var value map[string]any
	if len(updated.Value) == 0 || json.Unmarshal(updated.Value, &value) != nil || value == nil {
		return updated, nil, settingsResponseError("设置服务没有返回有效配置，修改仍未确认。")
	}
	return updated, value, nil
}

type settingsResponseError string

func (e settingsResponseError) Error() string { return string(e) }
