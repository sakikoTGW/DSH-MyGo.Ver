package app

// Native port of the installed @deepseek-ai/dsh-client-ui-plugin-manager
// (lib/client.js: 860–899, 1368–1399, 1913, 2170–2265, 2620–2666,
// 2834–2984, 3830–4258) and dsh-client-ui-plugin-market (13–114, 117,
// 507–655, 1108–1186). Host facts are never inferred from package names.
import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

type pluginText json.RawMessage

func (t *pluginText) UnmarshalJSON(raw []byte) error {
	*t = append((*t)[:0], raw...)
	return nil
}
func (t pluginText) MarshalJSON() ([]byte, error) {
	if len(t) == 0 {
		return []byte("null"), nil
	}
	return t, nil
}

func (t pluginText) text() string {
	var s string
	if json.Unmarshal(t, &s) == nil {
		return s
	}
	var translations map[string]string
	if json.Unmarshal(t, &translations) != nil {
		return ""
	}
	for _, lang := range []string{"zh", "zh-cn", "zh-CN", "en"} {
		if s = translations[lang]; s != "" {
			return s
		}
	}
	return ""
}

type pluginMeta struct {
	Title       pluginText `json:"title"`
	Description pluginText `json:"description"`
	Icon        string     `json:"icon"`
	Error       string     `json:"error"`
}
type pluginManagementError struct {
	Code       string `json:"code"`
	Diagnostic string `json:"diagnostic"`
}
type pluginEntry struct {
	EntryID        string     `json:"entryId"`
	ModuleName     string     `json:"moduleName"`
	Meta           pluginMeta `json:"meta"`
	Enabled        bool       `json:"enabled"`
	FiberPhase     string     `json:"fiberPhase"`
	Diagnostic     string     `json:"diagnostic"`
	ReadOnlyReason string     `json:"readOnlyReason"`
}
type pluginBundleRow struct {
	RowID      string     `json:"rowId"`
	ModuleName string     `json:"moduleName"`
	Meta       pluginMeta `json:"meta"`
	EntryID    string     `json:"entryId"`
}
type pluginBundle struct {
	Name          string `json:"name"`
	Official      bool   `json:"official"`
	Availability  string `json:"availability"`
	InstallTarget *struct {
		Spec    string `json:"spec"`
		Version string `json:"version"`
	} `json:"installTarget"`
	Version         string                 `json:"version"`
	Meta            pluginMeta             `json:"meta"`
	Description     string                 `json:"description"`
	Enabled         bool                   `json:"enabled"`
	Installed       bool                   `json:"installed"`
	ListedByDefault *bool                  `json:"listedByDefault"`
	Source          string                 `json:"source"`
	Optional        bool                   `json:"optional"`
	Removable       bool                   `json:"removable"`
	ReadOnlyReason  string                 `json:"readOnlyReason"`
	Error           *pluginManagementError `json:"error"`
	Rows            []pluginBundleRow      `json:"rows"`
	Overrides       []string               `json:"overrides"`
}

func (b pluginBundle) title() string {
	if s := b.Meta.Title.text(); s != "" {
		return s
	}
	return b.Name
}
func (b pluginBundle) description() string { return b.Meta.Description.text() }
func (b pluginBundle) updateAvailable() bool {
	target := b.InstallTarget
	if !b.Installed || !b.Removable || b.Availability == "installation" || target == nil {
		return false
	}
	return b.Version != target.Version || (strings.HasPrefix(target.Spec, "link:") || strings.HasPrefix(b.Source, "link:")) && b.Source != target.Spec
}

type pluginInventoryPresetRow struct {
	EntryID    *string         `json:"entryId"`
	ModuleName string          `json:"moduleName"`
	Meta       pluginMeta      `json:"meta"`
	Enabled    json.RawMessage `json:"enabled"`
	Condition  string          `json:"condition"`
	FiberPhase string          `json:"fiberPhase"`
}
type pluginInventoryPreset struct {
	ID        string                     `json:"id"`
	Name      string                     `json:"name"`
	IsDefault bool                       `json:"isDefault"`
	Broken    string                     `json:"broken"`
	Rows      []pluginInventoryPresetRow `json:"rows"`
}
type pluginInventoryCard struct {
	Key, EntryID, ModuleName, Title, Description, MetadataError, Status string
	Facts                                                               [][2]string
}
type pluginInventory struct {
	ManagementAvailable bool            `json:"managementAvailable"`
	Entries             []pluginEntry   `json:"entries"`
	AgentPresets        json.RawMessage `json:"agentPresets"`
}
type pluginChange struct {
	Changed       bool                   `json:"changed"`
	Application   string                 `json:"application"`
	RestartReason string                 `json:"restartReason"`
	Stage         string                 `json:"stage"`
	Target        string                 `json:"target"`
	Enabled       *bool                  `json:"enabled"`
	Error         *pluginManagementError `json:"error"`
	Bundle        string                 `json:"bundle"`
	Version       string                 `json:"version"`
	PackageResult *struct {
		ExitCode  int    `json:"exitCode"`
		Output    string `json:"output"`
		LogPath   string `json:"logPath"`
		Kind      string `json:"kind"`
		Truncated bool   `json:"truncated"`
	} `json:"packageResult"`
	PendingBuilds []string `json:"pendingBuilds"`
}
type pluginInspection struct {
	Status      string  `json:"status"`
	Kind        string  `json:"kind"`
	Name        string  `json:"name"`
	Version     string  `json:"version"`
	Description string  `json:"description"`
	Registry    *string `json:"registry"`
	Problem     string  `json:"problem"`
	Reason      string  `json:"reason"`
	Bundle      *bool   `json:"bundle"`
}
type pluginIndex struct {
	URL         string     `json:"url"`
	Title       pluginText `json:"title"`
	Description pluginText `json:"description"`
	Error       string     `json:"error"`
}

func (i pluginIndex) title() string {
	if s := i.Title.text(); s != "" {
		return s
	}
	if u, e := url.Parse(i.URL); e == nil && u.Host != "" {
		return u.Host
	}
	return i.URL
}

type pluginDeclaration struct {
	Title pluginText `json:"title"`
	Order string     `json:"order"`
}
type pluginMarketVersion struct {
	Version          string `json:"version"`
	PublishTimestamp int64  `json:"publishTimestamp"`
	Source           struct {
		Type     string `json:"type"`
		Registry string `json:"registry"`
		URL      string `json:"url"`
		Commit   string `json:"commit"`
		Path     string `json:"path"`
	} `json:"source"`
	Install struct {
		Spec     string `json:"spec"`
		Registry string `json:"registry"`
	} `json:"install"`
	Compatibility struct {
		Compatible     bool              `json:"compatible"`
		RuntimeVersion string            `json:"runtimeVersion"`
		Requirements   map[string]string `json:"requirements"`
		Exempted       bool              `json:"exempted"`
	} `json:"compatibility"`
}
type pluginMarketEntry struct {
	Name        string     `json:"name"`
	Title       pluginText `json:"title"`
	Description pluginText `json:"description"`
	Icon        string     `json:"icon"`
	Author      string     `json:"author"`
	Homepage    string     `json:"homepage"`
	Repository  *struct {
		URL       string `json:"url"`
		Directory string `json:"directory"`
	} `json:"repository"`
	Versions       []pluginMarketVersion `json:"versions"`
	DefaultVersion string                `json:"defaultVersion"`
	Installation   struct {
		Status           string `json:"status"`
		InstalledVersion string `json:"installedVersion"`
	} `json:"installation"`
	Metadata struct {
		Category string   `json:"category"`
		Labels   []string `json:"labels"`
	} `json:"metadata"`
}

func (e pluginMarketEntry) title() string {
	if s := e.Title.text(); s != "" {
		return s
	}
	return e.Name
}
func (e pluginMarketEntry) presentedVersion() *pluginMarketVersion {
	for i := range e.Versions {
		if e.Versions[i].Version == e.DefaultVersion {
			return &e.Versions[i]
		}
	}
	if len(e.Versions) > 0 {
		return &e.Versions[0]
	}
	return nil
}

type pluginMarketResult struct {
	URL         string     `json:"url"`
	Title       pluginText `json:"title"`
	Description pluginText `json:"description"`
	Metadata    struct {
		Categories map[string]pluginDeclaration `json:"categories"`
		Labels     map[string]pluginDeclaration `json:"labels"`
		SortKeys   map[string]pluginDeclaration `json:"sortKeys"`
	} `json:"metadata"`
	FetchedAt  int64               `json:"fetchedAt"`
	Entries    []pluginMarketEntry `json:"entries"`
	Total      int                 `json:"total"`
	NextOffset *int                `json:"nextOffset"`
}
type pluginInstall struct {
	Open                                                          bool
	Phase, Spec, RequestID, Error, Log, LogPath, SelectedRegistry string
	Registry                                                      *string
	SaveExact, Enabled                                            bool
	Inspection                                                    *pluginInspection
	Result                                                        *pluginChange
	PendingBuilds                                                 []string
}
type pluginState struct {
	inventoryDeferred                                                                         bool
	NativeDetail                                                                              string
	NativeScroll                                                                              ui.ScrollState
	InventoryQuery, InventoryExpanded, InventoryPreset                                        string
	InventoryGlobalOpen, InventoryPresetClosed                                                bool
	Reload                                                                                    bool
	Status, Error, Notice, Tab, Detail, RowQuery                                              string
	SettingsPage                                                                              string
	Inventory                                                                                 pluginInventory
	Bundles                                                                                   []pluginBundle
	Entries                                                                                   []pluginEntry
	Loading                                                                                   bool
	LoadingSince                                                                              time.Time
	Revision                                                                                  uint64
	Busy                                                                                      map[string]bool
	More                                                                                      bool
	Indexes                                                                                   []pluginIndex
	IndexStatus, IndexURL, MarketQuery, MarketCategory, MarketError, MarketDetail, MarketSort string
	MarketLabels                                                                              []string
	MarketDirection                                                                           string
	Market                                                                                    pluginMarketResult
	MarketLoading                                                                             bool
	MarketRevision                                                                            uint64
	SourcesOpen                                                                               bool
	SourceURL, SourceError                                                                    string
	SourcesSaving                                                                             bool
	ConfirmRemove                                                                             string
	// Connector accounts (ui-connector-account): the Host stream's view keyed by
	// account, whether that stream is delivering, per-account in-flight calls,
	// the shared retryable notice, and the button awaiting its confirmation.
	ConnectorAccounts map[string]connectorAccountEntry
	ConnectorLinked   bool
	ConnectorBusy     map[string]bool
	ConnectorNotice   string
	ConnectorConfirm  *connectorConfirmationRequest
	ConnectorUI       connectorAccountUIState
	Install           pluginInstall
	Scroll            ui.ScrollState
	Artwork           map[string]ui.ImageSource
	// Tests inject the same callback contract as desktop.adminCall, without a live host.
	call func(string, string, []any, func(json.RawMessage, error))
}

func (a *desktop) pluginCall(service, method string, args []any, done func(json.RawMessage, error)) {
	if a.plugins.call != nil {
		a.plugins.call(service, method, args, done)
		return
	}
	a.adminCall(service, method, args, done)
}
func pluginDecode(raw json.RawMessage, out any) error {
	if len(raw) == 0 {
		return fmt.Errorf("Host 未返回数据")
	}
	return json.Unmarshal(raw, out)
}
func (a *desktop) loadPlugins() {
	a.loadPluginCatalog(a.admin.client.PluginManagerAvailableAtStartup())
}

func (a *desktop) loadPluginCatalog(managed bool) {
	p := &a.plugins
	if p.Loading {
		p.Reload = true
		return
	}
	p.Loading = true
	p.LoadingSince = time.Now()
	p.Revision++
	revision := p.Revision
	if p.Status == "" {
		p.Status = "loading"
	}
	p.Error = ""
	finish := func() {
		p.Loading = false
		if p.Reload {
			p.Reload = false
			a.loadPlugins()
		}
	}
	fail := func(err error) {
		if revision != p.Revision {
			return
		}
		p.Error = err.Error()
		p.Status = "error"
		finish()
	}
	// listPlugins already includes the active inventory rows. Fetch the full
	// inventory (including agent presets) only for the inventory page, older
	// bridges and Hosts that decline a manager read.
	var readInventory func(error)
	readManager := func() {
		var bundles []pluginBundle
		var entries []pluginEntry
		var firstErr error
		remaining := 2
		read := func(method string, dst any) {
			a.pluginCall("pluginManager", method, nil, func(raw json.RawMessage, err error) {
				if revision != p.Revision {
					return
				}
				if err == nil {
					err = pluginDecode(raw, dst)
				}
				if firstErr == nil {
					firstErr = err
				}
				remaining--
				if remaining != 0 {
					return
				}
				if firstErr != nil {
					if managed {
						readInventory(firstErr)
					} else {
						fail(firstErr)
					}
					return
				}
				// Publish the two projections together, never a mix of revisions.
				if managed {
					p.Inventory = pluginInventory{ManagementAvailable: true, Entries: entries}
					p.inventoryDeferred = true
				}
				p.Bundles, p.Entries = bundles, entries
				p.Status, p.Error = "ready", ""
				finish()
			})
		}
		read("listBundles", &bundles)
		read("listPlugins", &entries)
	}
	readInventory = func(managerError error) {
		a.pluginCall("pluginInventory", "list", nil, func(raw json.RawMessage, err error) {
			if revision != p.Revision {
				return
			}
			var inventory pluginInventory
			if err == nil {
				err = pluginDecode(raw, &inventory)
			}
			if err != nil {
				fail(err)
				return
			}
			p.Inventory, p.inventoryDeferred = inventory, false
			if !inventory.ManagementAvailable {
				p.Error, p.Status = "", "unavailable"
				p.Bundles, p.Entries = nil, inventory.Entries
				finish()
				return
			}
			if managerError != nil {
				fail(managerError)
				return
			}
			readManager()
		})
	}
	if managed {
		readManager()
	} else {
		readInventory(nil)
	}
}
func (a *desktop) pluginsChanged(name string, raw json.RawMessage) {
	p := &a.plugins
	switch name {
	case "plugin-manager/changed":
		if p.Status != "" {
			a.loadPlugins()
		}
		if p.Tab == "discover" && p.IndexURL != "" {
			a.searchPluginMarket(false, false)
		}
	case "plugin-market/changed":
		p.IndexStatus = ""
		if p.Tab == "discover" {
			a.loadPluginIndexes()
		}
	case "plugin-manager/install-state":
		var event struct{ RequestID, Phase string }
		if json.Unmarshal(raw, &event) == nil && event.RequestID == p.Install.RequestID {
			p.Install.Phase = event.Phase
		}
	case "plugin-manager/install-log":
		var event struct{ RequestID, Text string }
		if json.Unmarshal(raw, &event) == nil && event.RequestID == p.Install.RequestID {
			p.Install.Log += event.Text
		}
	}
}

// dsh-official-bundles/lib/index.js: HIDDEN_BUNDLES, EXTENSION_BUNDLES and MORE_BUNDLES.
var pluginBuiltins = map[string]bool{"@deepseek-ai/dsh-base": true, "@deepseek-ai/dsh-web-app": true, "@deepseek-ai/dsh-headless": true, "@deepseek-ai/dsh-sdk-app": true, "@deepseek-ai/dsh-acp-app": true, "@deepseek-ai/dsh-sdk-minimal": true, "@deepseek-ai/dsh-experimental-terminal-bundle": true, "@deepseek-ai/dsh-experimental-tool-worktree": true}
var pluginExtensionOrder = []string{"@deepseek-ai/dsh-experimental-voice-input-bundle", "@deepseek-ai/dsh-experimental-plugin-market-bundle", "@deepseek-ai/dsh-experimental-auto-review"}
var pluginMoreOrder = []string{"@deepseek-ai/dsh-personalized-recommendations", "@deepseek-ai/dsh-experimental-inspector-profile", "@deepseek-ai/dsh-cua-bundle", "@deepseek-ai/dsh-experimental-cot-translation-bundle", "@deepseek-ai/dsh-experimental-session-search", "@deepseek-ai/dsh-experimental-session-titles-bundle", "@deepseek-ai/dsh-experimental-badge-skill-bundle", "@deepseek-ai/dsh-experimental-ralph-bundle", "@deepseek-ai/dsh-deepseek-chat-import", "@deepseek-ai/dsh-subagent-codex", "@deepseek-ai/dsh-subagent-claude-code"}

func pluginIndexOf(xs []string, v string) int {
	for i, x := range xs {
		if x == v {
			return i
		}
	}
	return -1
}
func pluginRank(name string) int {
	if n := pluginIndexOf(pluginExtensionOrder, name); n >= 0 {
		return n
	}
	if n := pluginIndexOf(pluginMoreOrder, name); n >= 0 {
		return len(pluginExtensionOrder) + 1 + n
	}
	return len(pluginExtensionOrder)
}
func (p *pluginState) bundleRowsRunning(b pluginBundle) bool {
	for _, row := range b.Rows {
		if p.entry(row).FiberPhase == "active" {
			return true
		}
	}
	return false
}
func (p *pluginState) listedBundles(official bool) []pluginBundle {
	var result []pluginBundle
	for _, b := range p.Bundles {
		if pluginBuiltins[b.Name] || strings.HasPrefix(b.Name, "dsh-tauri") || !(b.Installed || b.Official || b.Error != nil) || b.Official != official {
			continue
		}
		if b.ListedByDefault != nil && !*b.ListedByDefault && !b.Enabled && !b.Installed && !p.bundleRowsRunning(b) {
			continue
		}
		if official && !p.More && !b.Enabled && pluginIndexOf(pluginMoreOrder, b.Name) >= 0 {
			continue
		}
		result = append(result, b)
	}
	if official {
		sort.SliceStable(result, func(i, j int) bool { return pluginRank(result[i].Name) < pluginRank(result[j].Name) })
	}
	return result
}
func (p *pluginState) bundle(name string) *pluginBundle {
	for i := range p.Bundles {
		if p.Bundles[i].Name == name {
			return &p.Bundles[i]
		}
	}
	return nil
}
func (p *pluginState) entry(row pluginBundleRow) pluginEntry {
	for _, e := range p.Entries {
		if row.EntryID != "" && e.EntryID == row.EntryID {
			return e
		}
	}
	return pluginEntry{ModuleName: row.ModuleName, Meta: row.Meta}
}
func pluginEntryState(e pluginEntry) string {
	if !e.Enabled {
		return "已关闭"
	}
	switch e.FiberPhase {
	case "pending":
		return "等待依赖"
	case "loading":
		return "加载中"
	case "active":
		return "运行中"
	case "failed":
		return "异常"
	case "unloading":
		return "卸载中"
	}
	return "未运行"
}
func pluginPartsSummary(b pluginBundle, p *pluginState) string {
	running, off, failed := 0, 0, 0
	for _, row := range b.Rows {
		e := p.entry(row)
		if !e.Enabled {
			off++
		}
		if e.Enabled && e.FiberPhase == "active" {
			running++
		}
		if e.Enabled && e.FiberPhase == "failed" {
			failed++
		}
	}
	parts := []string{fmt.Sprintf("共 %d 个", len(b.Rows))}
	for _, v := range []struct {
		n int
		s string
	}{{running, "运行中"}, {off, "已停用"}, {failed, "异常"}} {
		if v.n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", v.n, v.s))
		}
	}
	return strings.Join(parts, " · ")
}
func pluginReadOnly(reason string) string {
	switch reason {
	case "management-required":
		return "插件管理所需，不能停用或卸载"
	case "unaddressable":
		return "当前 profile 的 patch 无法唯一定位这一项"
	}
	return reason
}
func pluginChangeNotice(change pluginChange) string {
	switch change.Application {
	case "restart-required":
		reasons := map[string]string{"no-hmr": "这个 profile 只在启动时应用更改。", "package-moved": "已安装的插件包解析到了另一个目录，或者更改替换了 DSH 安装自带的包。从其他位置安装前请先卸载。", "host-module": "更改涉及 DSH 自身已加载的模块。", "unmanaged-plugin": "更改涉及一个不受插件列表管理的插件。", "module-comparison": "DSH 无法将已加载的插件与磁盘上的文件进行比较。"}
		return "请重启 DSH 使更改生效。" + reasons[change.RestartReason]
	case "overridden":
		return change.Target + " 已保存，但被更高优先级的配置覆盖，当前未生效"
	case "cancelled":
		return "已取消"
	case "failed":
		if change.Error != nil {
			return pluginManagementMessage(change.Error)
		}
		return "更改未能应用，请检查插件状态"
	case "applied":
		return ""
	default:
		return "未能确认更改结果，请刷新插件列表"
	}
}
func pluginManagementMessage(e *pluginManagementError) string {
	if e == nil {
		return ""
	}
	if r := pluginReadOnly(e.Code); r != e.Code {
		return r
	}
	messages := map[string]string{"unknown-plugin": "找不到该插件", "invalid-spec": "请输入有效的包名或地址", "already-installed": "这个包已经安装；要安装其他版本，请先卸载它", "ambiguous-install": "无法从依赖变更中确定安装了哪一个包", "not-bundle": "这个包没有声明组合包，不能作为插件管理", "not-removable": "这个包不属于当前 profile，或者是插件管理所需的组件", "bundle-in-use": "其他配置仍在使用这个组合包的组件，请先停用它们", "stop-profile": "这个 profile 没有启用 HMR，正在使用的包要停止后用 dsh plugin 卸载", "incompatible-version": "这个插件与当前 DSH 版本不兼容，运行它可能导致崩溃或数据丢失。", "stale-approval": "待允许的安装脚本列表已变化，请重新安装以刷新", "operation-error": "Host 报告了一个错误"}
	s := messages[e.Code]
	if s == "" {
		s = e.Code
	}
	if e.Diagnostic != "" {
		s += "：" + e.Diagnostic
	}
	return s
}
func (a *desktop) changePlugin(key, method string, args []any) {
	p := &a.plugins
	if p.Busy == nil {
		p.Busy = map[string]bool{}
	}
	if p.Busy[key] {
		return
	}
	p.Busy[key] = true
	p.Notice = ""
	a.pluginCall("pluginManager", method, args, func(raw json.RawMessage, err error) {
		delete(p.Busy, key)
		if err != nil {
			p.Notice = err.Error()
			return
		}
		var change pluginChange
		if err = pluginDecode(raw, &change); err != nil {
			p.Notice = err.Error()
			return
		}
		p.Notice = pluginChangeNotice(change)
		a.loadPlugins()
	})
}
func (a *desktop) setPluginBundle(b pluginBundle, enabled bool) {
	// The official page selects the pending activation before it starts either
	// enable or install; the activation view itself waits for the authoritative
	// bundle projection to become enabled and idle.
	if enabled {
		a.requestConnectorAccountActivation(b.Name)
	} else {
		a.dismissConnectorAccountActivation()
	}
	if enabled && b.Availability == "missing" && b.InstallTarget != nil {
		a.openPluginInstall(b.InstallTarget.Spec, nil, true, true)
		return
	}
	a.changePlugin(b.Name, "setBundleEnabled", []any{b.Name, enabled})
}

// Matches the official update action: remove the profile dependency, then install
// the catalog's exact target. A refused removal is never presented as an update.
func (a *desktop) updatePluginBundle(b pluginBundle) {
	if b.InstallTarget == nil || b.Availability == "installation" {
		return
	}
	if !b.Installed {
		a.openPluginInstall(b.InstallTarget.Spec, nil, b.Enabled, true)
		return
	}
	p := &a.plugins
	if p.Busy == nil {
		p.Busy = map[string]bool{}
	}
	if p.Busy[b.Name] {
		return
	}
	p.Busy[b.Name] = true
	a.pluginCall("pluginManager", "removeBundle", []any{b.Name}, func(raw json.RawMessage, err error) {
		delete(p.Busy, b.Name)
		if err != nil {
			p.Notice = err.Error()
			return
		}
		var change pluginChange
		if err = pluginDecode(raw, &change); err != nil {
			p.Notice = err.Error()
			return
		}
		if change.Error != nil && change.Error.Code == "stop-profile" {
			a.openPluginInstall(b.InstallTarget.Spec, nil, b.Enabled, true)
			return
		}
		p.Notice = pluginChangeNotice(change)
		if change.Application == "applied" || change.Application == "restart-required" {
			a.loadPlugins()
			a.openPluginInstall(b.InstallTarget.Spec, nil, b.Enabled, true)
		}
	})
}
func (a *desktop) openPluginInstall(spec string, registry *string, enabled, exact bool) {
	p := &a.plugins
	if pluginInstallPending(p.Install.Phase) {
		p.Install.Open = true
		return
	}
	p.Install = pluginInstall{Open: true, Spec: spec, Registry: registry, Enabled: enabled, SaveExact: exact}
	a.pluginCall("pluginManager", "registries", nil, func(raw json.RawMessage, err error) {
		if err != nil {
			return
		}
		var result struct {
			Registry *string `json:"registry"`
		}
		if pluginDecode(raw, &result) == nil && p.Install.Registry == nil {
			p.Install.Registry = result.Registry
			if result.Registry != nil {
				p.Install.SelectedRegistry = *result.Registry
			}
		}
	})
}
func pluginInstallPending(phase string) bool {
	return phase == "checking" || phase == "installing" || phase == "starting" || phase == "cancelling" || phase == "applying" || phase == "unconfirmed"
}
func pluginInspectMessage(i pluginInspection) string {
	messages := map[string]string{"invalid-spec": "无法识别这个包名或地址", "already-installed": "该插件已安装。如需升级，请卸载后重新安装", "not-found": "未找到相关插件", "not-a-package": "该路径不存在或不是有效的插件包", "not-a-bundle": "这个包没有声明组合包，无法作为插件安装", "network": "无法连接插件源，请检查网络后重试", "unknown": "无法获取插件信息"}
	s := messages[i.Problem]
	if s == "" {
		s = "无法安装此插件"
	}
	if i.Reason != "" {
		s += "：" + i.Reason
	}
	return s
}
func (a *desktop) inspectPlugin() {
	p := &a.plugins
	spec := strings.TrimSpace(p.Install.Spec)
	if spec == "" || pluginInstallPending(p.Install.Phase) {
		return
	}
	p.Install.Phase = "checking"
	p.Install.Error = ""
	p.Install.Inspection = nil
	a.pluginCall("pluginManager", "inspect", []any{spec, map[string]any{"registry": p.Install.Registry}}, func(raw json.RawMessage, err error) {
		p.Install.Phase = ""
		if err != nil {
			p.Install.Error = err.Error()
			return
		}
		var inspection pluginInspection
		if err = pluginDecode(raw, &inspection); err != nil {
			p.Install.Error = err.Error()
			return
		}
		if inspection.Status != "accepted" {
			p.Install.Error = pluginInspectMessage(inspection)
			return
		}
		p.Install.Spec = spec
		p.Install.Inspection = &inspection
		p.Install.Registry = inspection.Registry
	})
}
func (a *desktop) runPluginInstall(approved []string) {
	p := &a.plugins
	if p.Install.Inspection == nil || pluginInstallPending(p.Install.Phase) {
		return
	}
	p.Install.Phase = "starting"
	p.Install.Error = ""
	p.Install.Log = ""
	p.Install.RequestID = fmt.Sprintf("native-plugin-%d", time.Now().UnixNano())
	options := map[string]any{"requestId": p.Install.RequestID, "enabled": p.Install.Enabled, "saveExact": p.Install.SaveExact, "registry": p.Install.Registry}
	if len(approved) > 0 {
		options["approvedBuilds"] = approved
	}
	a.pluginCall("pluginManager", "installBundle", []any{p.Install.Spec, options}, func(raw json.RawMessage, err error) {
		if err != nil {
			p.Install.Phase = "unconfirmed"
			p.Install.Error = "未收到安装结果，请核对安装状态。" + err.Error()
			return
		}
		a.settlePluginInstall(raw)
	})
}
func (a *desktop) settlePluginInstall(raw json.RawMessage) {
	p := &a.plugins
	var change pluginChange
	if err := pluginDecode(raw, &change); err != nil {
		p.Install.Phase = "unconfirmed"
		p.Install.Error = err.Error()
		return
	}
	p.Install.Result = &change
	p.Install.PendingBuilds = change.PendingBuilds
	if change.PackageResult != nil {
		p.Install.Log = change.PackageResult.Output
		p.Install.LogPath = change.PackageResult.LogPath
	}
	p.Install.Phase = change.Application
	p.Install.Error = pluginChangeNotice(change)
	p.Notice = p.Install.Error
	a.loadPlugins()
	if p.Tab == "discover" && p.IndexURL != "" {
		a.searchPluginMarket(false, false)
	}
}
func (a *desktop) reconcilePluginInstall() {
	p := &a.plugins
	if p.Install.RequestID == "" {
		return
	}
	a.pluginCall("pluginManager", "waitForInstall", []any{p.Install.RequestID}, func(raw json.RawMessage, err error) {
		if err != nil {
			p.Install.Error = err.Error()
			return
		}
		if string(raw) == "null" {
			p.Install.Phase = "unconfirmed"
			p.Install.Error = "后端当前没有此安装任务。请检查插件列表后再尝试安装。"
			return
		}
		a.settlePluginInstall(raw)
	})
}
func (a *desktop) cancelPluginInstall() {
	p := &a.plugins
	if p.Install.RequestID == "" {
		return
	}
	p.Install.Phase = "cancelling"
	a.pluginCall("pluginManager", "cancelInstall", []any{p.Install.RequestID}, func(raw json.RawMessage, err error) {
		if err != nil {
			p.Install.Error = err.Error()
			return
		}
		var result struct {
			Status string `json:"status"`
		}
		if err = pluginDecode(raw, &result); err != nil {
			p.Install.Error = err.Error()
			return
		}
		if result.Status == "too-late" {
			p.Install.Phase = "applying"
			p.Install.Error = "安装已进入收尾阶段，无法取消，可查看安装进度。"
		}
		a.reconcilePluginInstall()
	})
}
func (a *desktop) loadPluginIndexes() {
	p := &a.plugins
	if p.IndexStatus == "loading" {
		return
	}
	p.IndexStatus = "loading"
	a.pluginCall("pluginMarket", "listIndexes", nil, func(raw json.RawMessage, err error) {
		if err != nil {
			p.IndexStatus = "error"
			p.MarketError = err.Error()
			return
		}
		var indexes []pluginIndex
		if err = pluginDecode(raw, &indexes); err != nil {
			p.IndexStatus = "error"
			p.MarketError = err.Error()
			return
		}
		p.Indexes = indexes
		p.IndexStatus = "ready"
		found := false
		for _, index := range indexes {
			if index.URL == p.IndexURL {
				found = true
			}
		}
		if !found {
			p.IndexURL = ""
			p.Market = pluginMarketResult{}
			if len(indexes) > 0 {
				p.IndexURL = indexes[0].URL
			}
		}
		if p.IndexURL != "" {
			a.searchPluginMarket(false, false)
		}
	})
}
func pluginValidateIndex(raw string, existing []pluginIndex) (string, error) {
	s := strings.TrimSpace(raw)
	u, err := url.Parse(s)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.Fragment != "" {
		return "", fmt.Errorf("请使用 http 或 https 地址，且不要包含用户名、密码或 # 片段")
	}
	for _, index := range existing {
		if index.URL == u.String() {
			return "", fmt.Errorf("已添加过这个索引源")
		}
	}
	return u.String(), nil
}
func (a *desktop) savePluginIndexes(urls []string) {
	p := &a.plugins
	if p.SourcesSaving {
		return
	}
	p.SourcesSaving = true
	p.SourceError = ""
	a.pluginCall("pluginMarket", "setIndexes", []any{urls}, func(_ json.RawMessage, err error) {
		p.SourcesSaving = false
		if err != nil {
			p.SourceError = "无法保存索引源：" + err.Error()
			return
		}
		p.SourceURL = ""
		a.loadPluginIndexes()
	})
}
func (p *pluginState) marketRequest(appendPage, refresh bool) map[string]any {
	sortKind := p.MarketSort
	if sortKind == "" {
		sortKind = "index"
	}
	sortSpec := map[string]any{"kind": sortKind}
	if sortKind == "published" || sortKind == "key" {
		direction := p.MarketDirection
		if direction == "" {
			direction = "desc"
		}
		sortSpec["direction"] = direction
	}
	if strings.HasPrefix(sortKind, "key:") {
		sortSpec["kind"] = "key"
		sortSpec["id"] = strings.TrimPrefix(sortKind, "key:")
		direction := p.MarketDirection
		if direction == "" {
			direction = "desc"
		}
		sortSpec["direction"] = direction
	}
	query := map[string]any{"sort": sortSpec, "offset": 0, "limit": 30}
	if p.MarketQuery != "" {
		query["text"] = p.MarketQuery
	}
	if p.MarketCategory != "" {
		query["category"] = p.MarketCategory
	}
	if len(p.MarketLabels) > 0 {
		query["labels"] = p.MarketLabels
	}
	if refresh {
		query["refresh"] = true
	}
	if appendPage && p.Market.NextOffset != nil {
		query["offset"] = *p.Market.NextOffset
		query["fetchedAt"] = p.Market.FetchedAt
	}
	return query
}
func (a *desktop) searchPluginMarket(appendPage, refresh bool) {
	p := &a.plugins
	if p.IndexURL == "" {
		return
	}
	p.MarketRevision++
	revision := p.MarketRevision
	p.MarketLoading = true
	p.MarketError = ""
	index := p.IndexURL
	query := p.marketRequest(appendPage, refresh)
	a.pluginCall("pluginMarket", "search", []any{index, query}, func(raw json.RawMessage, err error) {
		if revision != p.MarketRevision {
			return
		}
		p.MarketLoading = false
		if err != nil {
			p.MarketError = err.Error()
			return
		}
		var result pluginMarketResult
		if err = pluginDecode(raw, &result); err != nil {
			p.MarketError = err.Error()
			return
		}
		if appendPage && p.Market.FetchedAt != 0 && result.FetchedAt != p.Market.FetchedAt {
			p.MarketError = "此索引在加载过程中发生了变化"
			return
		}
		if appendPage {
			result.Entries = append(p.Market.Entries, result.Entries...)
		}
		p.Market = result
	})
}

// resetPluginsView leaves the selected tab intact when the panel is left.
func (a *desktop) resetPluginsView() {
	a.plugins.Detail = ""
	a.plugins.NativeDetail = ""
	a.plugins.MarketDetail = ""
	a.plugins.SettingsPage = ""
	a.plugins.More = false
}

// openPluginsList is the installed-list destination shared by official launchers.
func (a *desktop) openPluginsList() {
	a.closeSettings()
	a.plugins.Tab = "installed"
	a.resetPluginsView()
	a.panel = "plugins"
}

func (a *desktop) pluginsView(c *ui.Context) {
	p := &a.plugins
	// The built-in settings come from describe, independently of the package
	// manifests. Send the cheap request before the Host starts synchronous
	// package I/O, and leave the settings usable during that scan.
	a.ensureSettingsLoaded(false)
	managed := a.admin.client.PluginManagerAvailableAtStartup()
	if p.Status == "" && !(managed && a.settings.loading) {
		a.loadPluginCatalog(managed)
	}
	if p.Tab == "" || p.Tab == "discover" && !p.marketAvailable() {
		p.Tab = "installed"
	}
	scroll := &p.Scroll
	if p.NativeDetail != "" {
		scroll = &p.NativeScroll
	}
	ui.Scroll(c).TrackScroll(scroll).Grow(1).MinHeight(0).FillWidth().Children(func() {
		pad := max(float32(24), min(float32(48), c.Root().Bounds().W*.04))
		// PluginManagerPage.module.css:38-42,64-80: every page child centers one
		// 960px column between the 24–48px inline inset, and 32px separate the
		// head from the groups. The inset sits inside this column here, so the cap
		// carries it on both sides.
		ui.Column(c).FillWidth().MaxWidth(960+2*pad).AlignSelf(ui.Center).Padding(28, pad, 48, pad).Gap(32).Children(func() {
			if p.NativeDetail != "" {
				if a.nativePluginDetail(c, p.NativeDetail) {
					return
				}
				p.NativeDetail = ""
			}
			if p.Detail != "" {
				if b := p.bundle(p.Detail); b != nil {
					a.pluginBundleDetail(c, *b)
					return
				}
				p.Detail = ""
			}
			if p.More {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					if iconButton(c, "chevron-left-outline-regular", officialText(c, "返回插件")).Clicked() {
						p.More = false
					}
					appText(c, officialText(c, "实验性插件")).FontSize(20).FontWeight(500)
				})
			} else {
				a.pluginHomeHeader(c)
			}
			if p.Notice != "" {
				appText(c, p.Notice).FillWidth().FontSize(13).FixedLineHeight(20).TextColor(c.Theme().Warning).Selectable()
			}
			if p.Tab == "discover" {
				a.pluginDiscoverView(c)
				return
			}
			if p.Status == "loading" || p.Status == "" {
				if managed && a.settings.loaded {
					a.pluginConfigurationGroup(c)
					a.pluginBundleGroup(c, "实验性插件", nil, true)
					a.pluginBundleGroup(c, "已安装插件", nil, false)
					a.pluginCommandsGroup(c)
				}
				// PluginManagerPage.tsx:1802-1804: a first read paints the list
				// skeleton under the header instead of a loading sentence.
				a.pluginListSkeleton(c)
				return
			}
			if p.Status == "unavailable" {
				ui.Column(c).FillWidth().Gap(12).Children(func() {
					appText(c, "DSH 插件清单").FontSize(14).FontWeight(500).FixedLineHeight(22)
					small(c, officialText(c, "本部署没有可管理的 profile，无法安装或启停插件。")).FillWidth()
					a.pluginsInventoryView(c)
				})
				a.pluginBundleGroup(c, "实验性插件", nil, true)
				a.pluginBundleGroup(c, "已安装插件", nil, false)
				a.pluginCommandsGroup(c)
				return
			}
			if p.Error != "" {
				ui.Row(c).Gap(10).Children(func() {
					appText(c, officialText(c, "可能由于网络问题，无法读取全部插件")).FontSize(13).TextColor(c.Theme().Danger)
					if ui.Button(c, officialText(c, "重试")).Height(28).Clicked() {
						a.loadPlugins()
					}
				})
				small(c, p.Error).FillWidth().Selectable()
			}
			if p.More {
				ui.Column(c).FillWidth().Gap(2).Children(func() {
					for _, bundle := range p.listedBundles(true) {
						a.pluginBundleCard(c, bundle)
					}
					a.nativePluginRows(c, true)
				})
				return
			}
			a.pluginConfigurationGroup(c)
			a.pluginBundleGroup(c, "实验性插件", p.listedBundles(true), true)
			a.pluginBundleGroup(c, "已安装插件", p.listedBundles(false), false)
			a.pluginCommandsGroup(c)
		})
	})
	a.pluginInstallDialog(c)
	a.pluginSourcesDialog(c)
	a.pluginRemoveDialog(c)
	// The configuration cards open the settings pages over this list; see
	// pluginSettingsOverlay for the return path.
	a.pluginSettingsOverlay(c)
	a.connectorAccountActivation(c)
}

func (a *desktop) pluginBundleGroup(c *ui.Context, title string, bundles []pluginBundle, official bool) {
	p := &a.plugins
	catalog := *p
	catalog.More = true
	offersMore := official && !p.More && len(catalog.listedBundles(true)) > 0
	includeNative := a.nativePlugins.hasInstalledRows(official)
	if len(bundles) == 0 && !offersMore && !includeNative {
		return
	}
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
			appText(c, title).FontSize(14).FontWeight(500).FixedLineHeight(22).Grow(1)
			if offersMore {
				// module.css:305-315: the 更多 action is 14/22 at the group head,
				// pulled 8px past the content edge like the cards' hover surface.
				more := ui.ButtonBase(c).Row().Height(28).Gap(4).Margin(0, -8, 0, 0).Padding(0, 8).AlignItems(ui.Center).Label(officialText(c, "更多")).Cursor(ui.CursorPointer).TextColor(labelSecondary)
				more.Children(func() {
					appText(c, officialText(c, "更多")).FontSize(14).FixedLineHeight(22)
					glyph(c, "chevron-right-outline-regular", 14)
				})
				if more.Clicked() {
					p.More = true
				}
			}
		})
		if len(bundles) == 0 && !includeNative {
			return
		}
		ui.Column(c).FillWidth().Gap(2).Children(func() {
			for _, b := range bundles {
				a.pluginBundleCard(c, b)
			}
			if includeNative {
				a.nativePluginRows(c, official)
			}
		})
	})
}
func (a *desktop) pluginArtwork(c *ui.Context, src string, size float32) {
	p := &a.plugins
	if p.Artwork == nil {
		p.Artwork = map[string]ui.ImageSource{}
	}
	if src != "" {
		if image := p.Artwork[src]; image != nil {
			ui.Image(c, image).Size(size, size).Fit(ui.Contain)
			return
		}
		if strings.HasPrefix(src, "data:") {
			if _, encoded, ok := strings.Cut(src, ","); ok {
				if data, err := base64.StdEncoding.DecodeString(encoded); err == nil {
					if strings.Contains(src[:strings.Index(src, ",")], "svg+xml") {
						if svg, err := ui.ParseSVG(data); err == nil {
							p.Artwork[src] = svg
							ui.Image(c, svg).Size(size, size).Fit(ui.Contain)
							return
						}
					} else if image, err := ui.DecodeImage(data); err == nil {
						p.Artwork[src] = image
						ui.Image(c, image).Size(size, size).Fit(ui.Contain)
						return
					}
				}
			}
		}
	}
	key := "plugin-artwork-default"
	if size == 30 {
		key = "plugin-artwork-subagent"
	}
	glyph(c, key, size)
}
func pluginInstalledRow(c *ui.Context, label, title, description string, open, artwork, tags, toggle func()) {
	// Make the switch a sibling so it is separately reachable by pointer,
	// keyboard and assistive technology.
	row := ui.Row(c).AlignSelf(ui.Stretch).Margin(0, -8).Padding(0, 8, 0, 0).Radius(20).AlignItems(ui.Center)
	if row.Hovered() {
		row.Background(c.Theme().SurfaceHover)
	}
	row.Children(func() {
		body := ui.ButtonBase(c.Key("details")).Row().Grow(1).MinWidth(0).Padding(8).Gap(14).AlignItems(ui.Center).Label(label).Cursor(ui.CursorPointer)
		body.OnClick(open)
		body.Children(func() {
			ui.Box(c).Size(48, 48).Shrink(0).Radius(16).Border(.5, c.Theme().Border).Center().Children(artwork)
			ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
				ui.Row(c).FillWidth().Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
					appText(c, title).FontSize(14).FontWeight(500).FixedLineHeight(20).SingleLine()
					tags()
				})
				if description != "" {
					appText(c, description).FontSize(13).TextColor(c.Theme().TextMuted).FixedLineHeight(18).FillWidth().SingleLine()
				}
			})
		})
		toggle()
	})
}

func (a *desktop) pluginBundleCard(c *ui.Context, b pluginBundle) {
	p := &a.plugins
	pluginInstalledRow(c, "查看 "+b.title(), b.title(), b.description(), func() {
		p.Detail, p.RowQuery = b.Name, ""
		p.Scroll.Y = 0
	}, func() { a.pluginArtwork(c, b.Meta.Icon, 36) },
		func() { a.pluginBundleStatusTags(c, b) }, func() { a.pluginBundleSwitch(c, b) })
	if b.Meta.Error != "" {
		appText(c, "包元信息错误："+b.Meta.Error).FontSize(12).FixedLineHeight(18).TextColor(c.Theme().Warning).FillWidth()
	}
}
func pluginTag(c *ui.Context, s string) {
	appText(c, officialText(c, s)).FontSize(12).FontWeight(500).FixedLineHeight(18).Padding(0, 6).Height(20).Radius(4).Border(.5, c.Theme().Border).TextColor(labelCaption).Shrink(0)
}
func (a *desktop) pluginBundleSwitch(c *ui.Context, b pluginBundle) {
	enabled := b.Enabled
	busy := a.plugins.Busy[b.Name]
	disabled := busy || b.ReadOnlyReason != "" || (!b.Enabled && b.Error != nil && !(b.Availability == "missing" && b.InstallTarget != nil))
	ui.Row(c).Gap(6).Shrink(0).AlignItems(ui.Center).Children(func() {
		ui.Box(c).Size(12, 12).Center().Children(func() {
			if busy {
				ui.Spinner(c).Size(12, 12).Label("正在更新 " + b.title())
			}
		})
		toggle := ui.Switch(c, &enabled).Label("启用 " + b.title()).Disabled(disabled)
		if b.ReadOnlyReason != "" {
			toggle.Tooltip(pluginReadOnly(b.ReadOnlyReason))
		}
		if toggle.Changed() {
			a.setPluginBundle(b, enabled)
		}
	})
}
func (a *desktop) pluginBundleStatusTags(c *ui.Context, b pluginBundle) {
	experimental := false
	// EXPERIMENTAL_BUNDLES is explicit; package prefixes are not metadata.
	for _, name := range []string{"@deepseek-ai/dsh-experimental-agent-team-profile", "@deepseek-ai/dsh-personalized-recommendations", "@deepseek-ai/dsh-cua-bundle", "@deepseek-ai/dsh-experimental-voice-input-bundle", "@deepseek-ai/dsh-experimental-auto-review", "@deepseek-ai/dsh-experimental-inspector-profile", "@deepseek-ai/dsh-experimental-forge-bundle", "@deepseek-ai/dsh-experimental-tool-worktree", "@deepseek-ai/dsh-experimental-cot-translation-bundle", "@deepseek-ai/dsh-experimental-session-search", "@deepseek-ai/dsh-experimental-session-titles-bundle", "@deepseek-ai/dsh-experimental-badge-skill-bundle", "@deepseek-ai/dsh-experimental-ralph-bundle", "@deepseek-ai/dsh-experimental-plugin-market-bundle", "@deepseek-ai/dsh-experimental-liveshare", "@deepseek-ai/dsh-deepseek-chat-import"} {
		experimental = experimental || b.Name == name
	}
	if experimental {
		pluginExperimentalTag(c)
	}
	if b.Error != nil {
		pluginTag(c, "异常")
	}
	if !b.Official && b.Removable {
		pluginTag(c, "已安装")
	}
	if b.Availability == "missing" {
		if b.Installed {
			pluginTag(c, "包不可用")
		} else {
			pluginTag(c, "未安装")
		}
	}
	if b.updateAvailable() {
		pluginTag(c, "可更新")
	}
}

func pluginExperimentalTag(c *ui.Context) {
	ink := ui.Hex("#416fe0")
	if c.Theme().Dark {
		ink = ui.Hex("#91b3ff")
	}
	appText(c, officialText(c, "实验性")).FontSize(11).FontWeight(500).FixedLineHeight(18).Padding(0, 7).Height(18).Radius(9).
		Background(ink.Alpha(.12)).TextColor(ink).Shrink(0)
}
func pluginComponentStateDot(c *ui.Context, e pluginEntry) {
	if e.Enabled && (e.FiberPhase == "pending" || e.FiberPhase == "loading" || e.FiberPhase == "unloading") {
		ui.Spinner(c).Size(14, 14)
		return
	}
	color := c.Theme().TextMuted
	if e.Enabled {
		switch e.FiberPhase {
		case "active":
			color = c.Theme().Success
		case "failed":
			color = c.Theme().Danger
		}
	}
	ui.Box(c).Size(10, 10).Center().Children(func() { ui.Box(c).Size(6, 6).Radius(3).Background(color) })
}

func pluginDetailBack(c *ui.Context, crumbText, crumbLabel string) bool {
	crumbColor := c.Theme().TextMuted
	crumb := ui.ButtonBase(c).Row().Height(20).Gap(6).AlignItems(ui.Center).Justify(ui.Start).AlignSelf(ui.Start).Label(officialText(c, crumbLabel)).Cursor(ui.CursorPointer)
	if crumb.Hovered() {
		crumbColor = c.Theme().Text
	}
	crumb.Children(func() {
		glyph(c, "chevron-down-outline-regular", 14).Rotate(90).TextColor(crumbColor)
		appText(c, officialText(c, crumbText)).FontSize(12.5).FixedLineHeight(20).TextColor(crumbColor)
	})
	return crumb.Clicked()
}

// PackageDetail/DetailTop in the installed PluginManagerPage.tsx:718-840.
func (a *desktop) pluginBundleDetail(c *ui.Context, b pluginBundle) {
	p := &a.plugins
	ui.Column(c).FillWidth().Children(func() {
		crumbText, crumbLabel := "插件", "返回插件"
		if p.More && b.Official {
			crumbText, crumbLabel = "实验性插件", "返回 实验性插件"
		}
		if pluginDetailBack(c, crumbText, crumbLabel) {
			p.Detail, p.RowQuery = "", ""
			p.Scroll.Y = 0
		}
		ui.Row(c).FillWidth().Margin(32, 0, 0).Gap(12).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Size(48, 48).Shrink(0).Radius(16).Border(.5, c.Theme().Border).Center().Children(func() { a.pluginArtwork(c, b.Meta.Icon, 36) })
			ui.Spacer(c)
			ui.Row(c).Gap(16).AlignItems(ui.Center).Children(func() {
				if b.updateAvailable() {
					update := ui.Button(c, "").Row().Gap(4).Height(28).Label(officialText(c, "更新")).Disabled(p.Busy[b.Name])
					update.Children(func() {
						glyph(c, "refresh-outline-regular", 13)
						appText(c, officialText(c, "更新")).FontSize(13).FixedLineHeight(20)
					})
					if update.Clicked() {
						a.updatePluginBundle(b)
					}
				}
				if b.Installed || b.Removable {
					remove := ui.Button(c, "").Row().Gap(4).Height(28).TextColor(c.Theme().Danger).Border(.5, c.Theme().Danger.Alpha(.3)).Label(officialText(c, "卸载")).Disabled(p.Busy[b.Name] || !b.Removable || b.ReadOnlyReason != "")
					remove.Children(func() {
						glyph(c, "trash-outline-regular", 13).TextColor(c.Theme().Danger)
						appText(c, officialText(c, "卸载")).FontSize(13).FixedLineHeight(20).TextColor(c.Theme().Danger)
					})
					if remove.Clicked() {
						p.ConfirmRemove = b.Name
					}
				}
				a.pluginBundleSwitch(c, b)
			})
		})
		ui.Column(c).FillWidth().Margin(20, 0, 0).Gap(8).Children(func() {
			ui.Row(c).FillWidth().Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
				appText(c, b.title()).FontSize(20).FontWeight(500).FixedLineHeight(28).Role(ui.RoleHeading).Level(3)
				if b.Version != "" {
					pluginTag(c, "v"+b.Version)
				}
				a.pluginBundleStatusTags(c, b)
				a.connectorAccountBadge(c, b.Name, b.Enabled)
			})
			appText(c, b.Name).FontSize(12).FixedLineHeight(18).TextColor(c.Theme().TextMuted).Font(a.chatFonts().codeFamily).FillWidth().Selectable()
			if s := b.description(); s != "" {
				appText(c, s).FontSize(14).FixedLineHeight(22).TextColor(labelSecondary).FillWidth()
			}
		})
		if b.Meta.Error != "" {
			appText(c, "包元信息错误："+b.Meta.Error).Margin(12, 0, 0).FontSize(12).FixedLineHeight(18).TextColor(c.Theme().Warning).FillWidth()
		}
		if b.Error != nil {
			appText(c, "原因: "+pluginManagementMessage(b.Error)).Margin(12, 0, 0).FontSize(12).FixedLineHeight(18).TextColor(c.Theme().Danger).FillWidth()
		}
		if b.ReadOnlyReason != "" {
			appText(c, pluginReadOnly(b.ReadOnlyReason)).Margin(12, 0, 0).FontSize(12).FixedLineHeight(18).TextColor(c.Theme().Warning).FillWidth()
		}
		ui.Column(c).FillWidth().Margin(32, 0, 0).Gap(32).Children(func() {
			a.connectorAccountSection(c, b.Name)
			a.optionalBundleSection(c, b)
			if b.Availability != "missing" && !(b.Error != nil && len(b.Rows) == 0) {
				ui.Column(c).FillWidth().Gap(12).Children(func() {
					ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
						appText(c, officialText(c, "包含的组件")).FontSize(14).FontWeight(500).FixedLineHeight(20)
						if len(b.Rows) > 0 {
							appText(c, pluginPartsSummary(b, p)).FontSize(12).FixedLineHeight(18).TextColor(labelSecondary)
						}
					})
					if len(b.Rows) > 10 {
						ui.TextInput(c, &p.RowQuery).Label(officialText(c, "筛选组件")).Placeholder(officialText(c, "筛选组件")).Height(36).FillWidth()
					}
					if len(b.Rows) == 0 {
						small(c, officialText(c, "这个插件包不包含任何组件。"))
					} else {
						ui.Column(c).FillWidth().Children(func() {
							shown := 0
							for _, row := range b.Rows {
								title := row.Meta.Title.text()
								if title == "" {
									title = row.ModuleName
								}
								query := strings.ToLower(strings.TrimSpace(p.RowQuery))
								if query != "" && !strings.Contains(strings.ToLower(title+row.ModuleName+row.RowID+row.Meta.Description.text()), query) {
									continue
								}
								if shown > 0 {
									ui.Box(c).FillWidth().Height(.5).Background(c.Theme().Border.Alpha(.5))
								}
								shown++
								a.pluginComponentRow(c, b, row, p.entry(row), title)
							}
							if shown == 0 {
								small(c, officialText(c, "没有匹配的组件。"))
							}
						})
					}
				})
			}
			if b.Source != "" || b.Installed || b.Availability != "installation" || b.Optional {
				ui.Column(c).FillWidth().Gap(12).Children(func() {
					appText(c, officialText(c, "来源信息")).FontSize(14).FontWeight(500).FixedLineHeight(20)
					ui.Column(c).FillWidth().Children(func() {
						source := b.Source
						if source == "" {
							source = "内置"
							if b.Availability == "missing" {
								source = "未安装"
								if b.Installed {
									source = "包不可用"
								}
							}
						}
						pluginFact(c, "代码来源", source)
						if b.Version != "" {
							pluginFact(c, "当前版本", b.Version)
						}
						if b.InstallTarget != nil {
							pluginFact(c, "当前 DSH 对应来源", b.InstallTarget.Spec)
							pluginFact(c, "当前 DSH 对应版本", b.InstallTarget.Version)
						}
					})
				})
			}
		})
	})
}
func (a *desktop) pluginComponentRow(c *ui.Context, b pluginBundle, row pluginBundleRow, e pluginEntry, title string) {
	ui.Column(c).FillWidth().Padding(12, 2).Children(func() {
		ui.Row(c).FillWidth().Gap(16).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Size(40, 40).Shrink(0).Radius(12).Border(.5, c.Theme().Border).Center().Children(func() { a.pluginArtwork(c, row.Meta.Icon, 30) })
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				color := c.Theme().Text
				if !e.Enabled {
					color = labelSecondary
				}
				appText(c, title).FontSize(13.5).FontWeight(500).FixedLineHeight(20).TextColor(color).FillWidth()
				if s := row.Meta.Description.text(); s != "" {
					appText(c, s).FontSize(11.5).FixedLineHeight(16).TextColor(c.Theme().TextMuted).FillWidth()
				}
				for _, id := range []string{row.RowID, row.ModuleName} {
					if id != title && id != "" {
						appText(c, id).FontSize(11.5).FixedLineHeight(16).Font(a.chatFonts().codeFamily).TextColor(c.Theme().TextMuted).FillWidth().Selectable()
					}
				}
			})
			ui.Row(c).Gap(6).Shrink(0).AlignItems(ui.Center).Children(func() {
				pluginComponentStateDot(c, e)
				color := labelSecondary
				if e.Enabled && e.FiberPhase == "failed" {
					color = c.Theme().Danger
				}
				appText(c, pluginEntryState(e)).FontSize(12.5).FixedLineHeight(18).TextColor(color)
			})
			if b.Enabled {
				enabled := e.Enabled
				toggle := ui.Switch(c, &enabled).Label("启用组件 " + title).Disabled(a.plugins.Busy[b.Name] || a.plugins.Busy["row:"+row.EntryID] || row.EntryID == "" || e.ReadOnlyReason != "")
				if e.ReadOnlyReason != "" {
					toggle.Tooltip(pluginReadOnly(e.ReadOnlyReason))
				}
				if toggle.Changed() {
					a.changePlugin("row:"+row.EntryID, "setPluginEnabled", []any{row.EntryID, enabled})
				}
			}
		})
		for _, diagnostic := range []string{row.Meta.Error, e.Diagnostic} {
			if diagnostic != "" {
				appText(c, diagnostic).Margin(4, 56, 0, 0).FontSize(12).FixedLineHeight(18).TextColor(c.Theme().Danger).FillWidth().Selectable()
			}
		}
	})
}
func pluginFact(c *ui.Context, label, value string) {
	ui.Row(c).FillWidth().MinHeight(44).Padding(8, 2).Gap(16).BorderWidth(0, 0, .5, 0).BorderColor(c.Theme().Border).AlignItems(ui.Center).Children(func() {
		appText(c, officialText(c, label)).FontSize(13).FixedLineHeight(20).TextColor(labelSecondary).Shrink(0)
		appText(c, value).FontSize(13).FixedLineHeight(20).FillWidth().MinWidth(0).TextAlign(ui.End).Selectable()
	})
}
func pluginShortName(name string) string {
	if strings.HasPrefix(name, "@") {
		if _, rest, ok := strings.Cut(name, "/"); ok {
			name = rest
		}
	}
	name = strings.TrimPrefix(name, "cordis:")
	name = strings.TrimPrefix(name, "cordis-plugin-")
	if strings.HasPrefix(name, "dsh-") {
		name = strings.TrimPrefix(name, "dsh-")
		name = strings.TrimPrefix(name, "host-")
		name = strings.TrimPrefix(name, "client-")
	}
	return name
}
func pluginInventoryTitle(module string, meta pluginMeta) string {
	title := meta.Title.text()
	if title == "" {
		return pluginShortName(module)
	}
	var literal string
	if json.Unmarshal(meta.Title, &literal) == nil {
		return pluginShortName(literal)
	}
	return title
}
func pluginInventoryMatches(card pluginInventoryCard, query string) bool {
	return query == "" || strings.Contains(strings.ToLower(card.Title+" "+card.Description+" "+card.ModuleName+" "+card.EntryID), query)
}
func pluginInventoryPhase(phase string) string {
	if phase == "" {
		return "未运行"
	}
	if phase == "failed" {
		return "启动失败"
	}
	return pluginEntryState(pluginEntry{Enabled: true, FiberPhase: phase})
}
func pluginPresetName(preset pluginInventoryPreset) string {
	if preset.Name != "" {
		return preset.Name
	}
	return preset.ID
}

// The inventory is the official read-only diagnostic catalog, not the bundle
// enable switches. Configuration, effective enablement and root-fiber phase
// remain separate facts (PluginInventorySettingsTab.js: 283–416).
//
// A first read paints its own loading grid instead of a sentence
// (PluginInventorySettingsTab.tsx:443-453): four placeholder cards in the tab's
// `.cards` grid, two columns at a 10px gap (module.css:89-96), each a
// `.skeletonCard` with 15/14 padding, an 8px gap, `--dsw-radius-xl` 20px and the
// settings-card hairline (module.css:402-410), holding a 40%/14px bar over an
// 80%/12px one on `--dsw-radius-xs` 4px (module.css:412-422). The fills are
// `--dsw-alias-settings-card-fill`/`-stroke` (base.css:32-33) and
// `--dsw-alias-bg-skeleton` (design-platform.css:192 light, :344 dark).
func (a *desktop) pluginInventorySkeleton(c *ui.Context) {
	fill := skeletonFill(c)
	card, stroke := settingsCardColors(c)
	ui.Column(c).FillWidth().Gap(10).Children(func() {
		for row := 0; row < 2; row++ {
			ui.Row(c).FillWidth().Gap(10).Children(func() {
				for column := 0; column < 2; column++ {
					ui.Column(c).Grow(1).MinWidth(0).Padding(15, 14).Radius(20).Border(.5, stroke).Background(card).Gap(8).Children(func() {
						ui.Box(c).Height(14).WidthPercent(40).Radius(4).Background(fill)
						ui.Box(c).Height(12).WidthPercent(80).Radius(4).Background(fill)
					})
				}
			})
		}
	})
}

// settingsCardColors are --dsw-alias-settings-card-fill and -stroke
// (ui-theme/src/styles/base.css:32-33): bg-layer-2 and border-l4, the card
// surface the inventory grid and its placeholders share.
func settingsCardColors(c *ui.Context) (fill, stroke ui.Color) {
	stroke = ui.RGBA(255, 255, 255, 0.2)
	if !c.Theme().Dark {
		stroke = ui.RGBA(0, 0, 0, 0.16)
	}
	return c.Theme().Surface, stroke
}

// skeletonFill is --dsw-alias-bg-skeleton: 8% white in dark and 4% black in
// light (ui-theme/src/styles/design-platform.css:192,344).
func skeletonFill(c *ui.Context) ui.Color {
	if c.Theme().Dark {
		return ui.RGBA(255, 255, 255, 0.08)
	}
	return ui.RGBA(0, 0, 0, 0.04)
}

// pluginListSkeleton is the plugin manager's first-read placeholder
// (PluginManagerPage.tsx:489-519, PluginManagerPage.module.css:514-542): a 48px
// group-title bar over four card rows at the real cards' geometry — 48px icon,
// one 20px title line, one 18px description line, and the 58px action area.
func (a *desktop) pluginListSkeleton(c *ui.Context) {
	fill := skeletonFill(c)
	ui.Column(c).FillWidth().Gap(8).Label(officialText(c, "正在读取插件…")).Children(func() {
		ui.Row(c).FillWidth().Height(22).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Width(48).Height(12).Shrink(0).Radius(4).Background(fill)
		})
		ui.Column(c).FillWidth().Gap(2).Children(func() {
			for i := 0; i < 4; i++ {
				ui.Row(c).FillWidth().Margin(0, -8).Padding(8).Gap(14).AlignItems(ui.Center).Children(func() {
					ui.Box(c).Size(48, 48).Shrink(0).Radius(16).Background(fill)
					ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
						// Each bar keeps its real text line's height and centers the
						// shorter painted bar in it (module.css:520-535).
						ui.Row(c).Height(20).AlignItems(ui.Center).Children(func() {
							ui.Box(c).Width(144).MaxWidthPercent(60).Height(12).Radius(4).Background(fill)
						})
						ui.Row(c).Height(18).AlignItems(ui.Center).Children(func() {
							ui.Box(c).Width(280).MaxWidthPercent(85).Height(12).Radius(4).Background(fill)
						})
					})
					ui.Box(c).Size(58, 20).Shrink(0)
				})
			}
		})
	})
}

func (a *desktop) checkPluginInventoryTimeout(now time.Time) {
	p := &a.plugins
	if !p.Loading || p.LoadingSince.IsZero() || a.admin.client == nil {
		return
	}
	started := p.LoadingSince
	if started.Before(a.admin.connectedAt) {
		started = a.admin.connectedAt
	}
	if now.Sub(started) > 8*time.Second {
		p.Loading, p.Status, p.Error = false, "error", "插件清单读取超时"
	}
}

func (a *desktop) pluginsInventoryView(c *ui.Context) {
	p := &a.plugins
	if p.Status == "" {
		a.loadPlugins()
	}
	if p.inventoryDeferred && !p.Loading && p.Status == "ready" {
		p.inventoryDeferred = false
		revision := p.Revision
		p.Loading, p.LoadingSince = true, time.Now()
		a.pluginCall("pluginInventory", "list", nil, func(raw json.RawMessage, err error) {
			if p.Revision != revision {
				return
			}
			var inv pluginInventory
			if err == nil {
				err = pluginDecode(raw, &inv)
			}
			p.Loading = false
			if err != nil {
				p.Status, p.Error = "error", err.Error()
			} else {
				p.Inventory, p.Status, p.Error = inv, "ready", ""
				if !inv.ManagementAvailable {
					p.Status, p.Bundles, p.Entries = "unavailable", nil, inv.Entries
				}
			}
			if p.Reload {
				p.Reload = false
				a.loadPlugins()
			}
		})
	}
	var presets []pluginInventoryPreset
	_ = json.Unmarshal(p.Inventory.AgentPresets, &presets)
	// An inventory read that never answers would leave the placeholder cards up
	// forever; report it as a failure once the wait exceeds the budget.
	a.checkPluginInventoryTimeout(time.Now())
	if p.Loading || p.Status == "" {
		// The installed inventory tab paints placeholder cards while the Host
		// answers; it does not show a bare loading sentence.
		a.pluginInventorySkeleton(c)
		return
	}
	if p.Status == "error" && ui.Button(c, officialText(c, "重试")).Height(28).Clicked() {
		a.loadPlugins()
	}
	var selected *pluginInventoryPreset
	for i := range presets {
		if presets[i].ID == p.InventoryPreset {
			selected = &presets[i]
			break
		}
	}
	if selected == nil {
		for i := range presets {
			if presets[i].IsDefault {
				selected = &presets[i]
				break
			}
		}
	}
	if selected == nil && len(presets) > 0 {
		selected = &presets[0]
	}
	query := strings.ToLower(strings.TrimSpace(p.InventoryQuery))
	searching := query != ""
	providers := map[string][]string{}
	for _, preset := range presets {
		for _, row := range preset.Rows {
			if string(row.Enabled) == "true" {
				providers[row.ModuleName] = append(providers[row.ModuleName], pluginPresetName(preset))
			}
		}
	}
	var global []pluginInventoryCard
	entries := append([]pluginEntry(nil), p.Inventory.Entries...)
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].FiberPhase == "failed" && entries[j].FiberPhase != "failed" })
	for _, entry := range entries {
		status := "已停用"
		if entry.Enabled {
			status = "已启用"
		}
		facts := [][2]string{{"完整名称", entry.ModuleName}, {"配置状态", status}}
		if !entry.Enabled && len(providers[entry.ModuleName]) > 0 {
			status = "预设中启用"
			facts = [][2]string{{"完整名称", entry.ModuleName}, {"配置状态", "全局已停用，由 Agent 预设按会话提供"}, {"启用于", strings.Join(providers[entry.ModuleName], " · ")}}
		} else if entry.Enabled {
			facts = append(facts, [2]string{"运行状态", pluginInventoryPhase(entry.FiberPhase)})
		}
		if entry.FiberPhase == "failed" {
			status = "启动失败"
		}
		card := pluginInventoryCard{Key: "global:" + entry.EntryID, EntryID: entry.EntryID, ModuleName: entry.ModuleName, Title: pluginInventoryTitle(entry.ModuleName, entry.Meta), Description: entry.Meta.Description.text(), MetadataError: entry.Meta.Error, Status: status, Facts: facts}
		if pluginInventoryMatches(card, query) {
			global = append(global, card)
		}
	}
	presetCards := func(preset pluginInventoryPreset) []pluginInventoryCard {
		var cards []pluginInventoryCard
		for i, row := range preset.Rows {
			status := "条件启用"
			if string(row.Enabled) == "true" {
				status = "已启用"
			} else if string(row.Enabled) == "false" {
				status = "已停用"
			}
			if row.FiberPhase == "failed" {
				status = "启动失败"
			}
			id := ""
			if row.EntryID != nil {
				id = *row.EntryID
			}
			facts := [][2]string{{"完整名称", row.ModuleName}, {"来自", pluginPresetName(preset)}, {"配置状态", status}}
			if row.FiberPhase != "" {
				facts = append(facts, [2]string{"运行状态", pluginInventoryPhase(row.FiberPhase)})
			}
			if row.Condition != "" {
				facts = append(facts, [2]string{"禁用条件", row.Condition})
			}
			card := pluginInventoryCard{Key: fmt.Sprintf("preset:%s:%d", preset.ID, i), EntryID: id, ModuleName: row.ModuleName, Title: pluginInventoryTitle(row.ModuleName, row.Meta), Description: row.Meta.Description.text(), MetadataError: row.Meta.Error, Status: status, Facts: facts}
			if pluginInventoryMatches(card, query) {
				cards = append(cards, card)
			}
		}
		return cards
	}
	// The installed inventory tab lays its cards out in a narrow two-column grid
	// (two ~220px cards), not across the whole settings body.
	outer := ui.Column(c).FillWidth().MaxWidth(480).Gap(14)
	outer.Children(func() {
		if p.Loading {
			small(c, officialText(c, "正在读取插件…"))
		}
		if p.Status == "error" {
			ui.Row(c).FillWidth().Gap(10).Children(func() {
				appText(c, officialText(c, "暂时无法读取插件。")).FontSize(13).TextColor(c.Theme().Danger)
				if ui.Button(c, officialText(c, "重试")).Height(28).Clicked() {
					a.loadPlugins()
				}
			})
		}
		ui.TextInput(c, &p.InventoryQuery).Label(officialText(c, "搜索插件")).Placeholder(officialText(c, "搜索插件")).FillWidth().Height(36)
		if len(entries) == 0 && len(presets) == 0 && !p.Loading {
			small(c, officialText(c, "暂无插件。"))
		}
		selectedCount := 0
		if selected != nil {
			cards := presetCards(*selected)
			selectedCount = len(cards)
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				if ui.Button(c, officialText(c, "会话插件")).Height(28).Clicked() {
					p.InventoryPresetClosed = !p.InventoryPresetClosed
				}
				ui.Spacer(c).Grow(1)
				label := pluginPresetName(*selected)
				if selected.IsDefault {
					label += "（默认）"
				}
				if selected.Broken != "" {
					label += "（加载失败）"
				}
				ui.MenuButton(c, label, func(m *ui.Menu) {
					for _, preset := range presets {
						if m.Item(pluginPresetName(preset)).Chosen() {
							p.InventoryPreset = preset.ID
						}
					}
				}).Height(28).Label(officialText(c, "选择要查看的 Agent 预设"))
			})
			small(c, officialText(c, "由 Agent 预设按会话组成")).FontSize(12)
			if !p.InventoryPresetClosed || searching {
				if selected.Broken != "" {
					appText(c, selected.Broken).FontSize(13).TextColor(c.Theme().Danger).FillWidth()
				}
				a.pluginInventoryCards(c, cards, outer.Bounds().W)
			}
		}
		if searching {
			var others []pluginInventoryPreset
			count := 0
			for _, preset := range presets {
				if selected != nil && preset.ID == selected.ID {
					continue
				}
				n := len(presetCards(preset))
				if n > 0 {
					count += n
					others = append(others, preset)
				}
			}
			if count > 0 {
				small(c, fmt.Sprintf("其他预设中还有 %d 个匹配：", count))
				ui.Row(c).FillWidth().Gap(8).Children(func() {
					for _, preset := range others {
						if ui.Button(c, pluginPresetName(preset)).Height(28).Clicked() {
							p.InventoryPreset = preset.ID
						}
					}
				})
			}
			if count+selectedCount+len(global) == 0 {
				small(c, officialText(c, "没有匹配的插件。"))
			}
		}
		if ui.Button(c, fmt.Sprintf("全局插件 · %d", len(global))).Height(28).Clicked() {
			p.InventoryGlobalOpen = !p.InventoryGlobalOpen
		}
		small(c, officialText(c, "系统与所有会话共用")).FontSize(12)
		if p.InventoryGlobalOpen || searching {
			a.pluginInventoryCards(c, global, outer.Bounds().W)
		}
	})
}
func (a *desktop) pluginInventoryCards(c *ui.Context, cards []pluginInventoryCard, available float32) {
	if available <= 0 {
		available = min(float32(760), c.Root().Bounds().W)
	}
	columns := 2
	if available < 560 {
		columns = 1
	}
	ui.Column(c).FillWidth().Gap(10).Children(func() {
		for index := 0; index < len(cards); {
			start := index
			count := min(columns, len(cards)-start)
			index += count
			ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Start).Children(func() {
				for j := 0; j < count; j++ {
					a.pluginInventoryCardView(c, cards[start+j])
				}
				if count < columns {
					ui.Box(c).Grow(1).MinWidth(0)
				}
			})
		}
	})
}
func (a *desktop) pluginInventoryCardView(c *ui.Context, card pluginInventoryCard) {
	p := &a.plugins
	open := p.InventoryExpanded == card.Key
	ui.Column(c).Grow(1).MinWidth(0).Radius(12).Border(.5, c.Theme().Border).Background(c.Theme().SurfaceHover).Children(func() {
		button := ui.ButtonBase(c).Column().Justify(ui.Start).FillWidth().Padding(12).Gap(6).Label(card.Title + ", " + card.EntryID + ", " + card.Status).Cursor(ui.CursorPointer)
		button.Children(func() {
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				appText(c, card.Title).FontSize(13).FontWeight(500).SingleLine().Grow(1).MinWidth(0)
				pluginTag(c, card.Status)
				key := "chevron-down"
				if open {
					key = "chevron-up"
				}
				glyph(c, key, 12)
			})
			if card.Description != "" {
				appText(c, card.Description).FontSize(12).FixedLineHeight(18).TextColor(labelSecondary).FillWidth().MaxLines(2)
			}
			if card.EntryID != "" && strings.TrimPrefix(card.EntryID, "include:") != card.Title {
				small(c, strings.TrimPrefix(card.EntryID, "include:")).FontSize(11).SingleLine()
			}
		})
		if button.Clicked() {
			if open {
				p.InventoryExpanded = ""
			} else {
				p.InventoryExpanded = card.Key
			}
		}
		if open {
			ui.Column(c).FillWidth().Padding(0, 12, 12, 12).Gap(8).Children(func() {
				for _, fact := range card.Facts {
					ui.Column(c).FillWidth().Gap(2).Children(func() {
						small(c, fact[0]).FontSize(11)
						appText(c, fact[1]).FontSize(12).FixedLineHeight(18).FillWidth().Selectable()
					})
				}
				if card.MetadataError != "" {
					appText(c, "包元信息错误："+card.MetadataError).FontSize(12).TextColor(c.Theme().Warning).FillWidth()
				}
			})
		}
	})
}
func (a *desktop) pluginDiscoverView(c *ui.Context) {
	p := &a.plugins
	if p.IndexStatus == "" {
		a.loadPluginIndexes()
	}
	if p.MarketDetail != "" {
		for _, entry := range p.Market.Entries {
			if entry.Name == p.MarketDetail {
				a.pluginMarketDetail(c, entry)
				return
			}
		}
		p.MarketDetail = ""
	}
	ui.Column(c).FillWidth().Gap(16).Children(func() {
		if p.IndexStatus == "loading" {
			small(c, officialText(c, "正在读取索引"))
		}
		if p.IndexStatus == "error" {
			small(c, "无法读取索引源："+p.MarketError)
			if ui.Button(c, officialText(c, "重试")).Clicked() {
				a.loadPluginIndexes()
			}
		}
		if len(p.Indexes) == 0 && p.IndexStatus == "ready" {
			appText(c, officialText(c, "还没有插件市场")).FontSize(14).FontWeight(500)
			small(c, officialText(c, "添加一个插件市场索引，即可在这里浏览和安装其中的插件")).FillWidth()
			if ui.Button(c, officialText(c, "添加索引源")).Clicked() {
				p.SourcesOpen = true
			}
			return
		}
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			title := "插件市场"
			for _, index := range p.Indexes {
				if index.URL == p.IndexURL {
					title = index.title()
				}
			}
			ui.MenuButton(c, title, func(m *ui.Menu) {
				for _, index := range p.Indexes {
					if m.Item(index.title()).Chosen() {
						p.IndexURL = index.URL
						p.MarketCategory = ""
						p.MarketLabels = nil
						p.MarketDetail = ""
						a.searchPluginMarket(false, false)
					}
				}
				if m.Item(officialText(c, "管理索引源…")).Chosen() {
					p.SourcesOpen = true
				}
			}).MaxWidth(240).Height(32)
			before := p.MarketQuery
			search := ui.TextInput(c, &p.MarketQuery).Label(officialText(c, "搜索插件")).Placeholder(officialText(c, "搜索插件")).Grow(1).MinWidth(120).Height(36)
			if search.Changed() {
				if strings.TrimSpace(before) == "" && strings.TrimSpace(p.MarketQuery) != "" && (p.MarketSort == "" || p.MarketSort == "index") {
					p.MarketSort = "relevance"
				}
				if strings.TrimSpace(p.MarketQuery) == "" && p.MarketSort == "relevance" {
					p.MarketSort = "index"
				}
				a.searchPluginMarket(false, false)
			}
			ui.MenuButton(c, officialText(c, "标签"), func(m *ui.Menu) {
				for _, id := range pluginDeclarationIDs(p.Market.Metadata.Labels) {
					d := p.Market.Metadata.Labels[id]
					active := pluginIndexOf(p.MarketLabels, id) >= 0
					if m.Item(d.Title.text()).Chosen() {
						if active {
							var kept []string
							for _, s := range p.MarketLabels {
								if s != id {
									kept = append(kept, s)
								}
							}
							p.MarketLabels = kept
						} else {
							p.MarketLabels = append(p.MarketLabels, id)
						}
						a.searchPluginMarket(false, false)
					}
				}
			}).Height(32)
			ui.MenuButton(c, "排序", func(m *ui.Menu) {
				for _, v := range []struct{ id, title string }{{"index", "默认顺序"}, {"relevance", "最佳匹配"}, {"published", "发布时间"}} {
					if m.Item(v.title).Chosen() {
						p.MarketSort = v.id
						a.searchPluginMarket(false, false)
					}
				}
				for _, id := range pluginDeclarationIDs(p.Market.Metadata.SortKeys) {
					if m.Item(p.Market.Metadata.SortKeys[id].Title.text()).Chosen() {
						p.MarketSort = "key:" + id
						p.MarketDirection = p.Market.Metadata.SortKeys[id].Order
						a.searchPluginMarket(false, false)
					}
				}
			}).Height(32)
			if ui.Button(c, officialText(c, "刷新")).Height(32).Disabled(p.MarketLoading).Clicked() {
				a.searchPluginMarket(false, true)
			}
		})
		if len(p.Market.Metadata.Categories) > 0 {
			ui.Row(c).FillWidth().Gap(6).Children(func() {
				if ui.Button(c, officialText(c, "全部")).Height(28).Clicked() {
					p.MarketCategory = ""
					a.searchPluginMarket(false, false)
				}
				for _, id := range pluginDeclarationIDs(p.Market.Metadata.Categories) {
					b := ui.Button(c, p.Market.Metadata.Categories[id].Title.text()).Height(28)
					if id == p.MarketCategory {
						b.Background(c.Theme().SurfacePressed)
					}
					if b.Clicked() {
						p.MarketCategory = id
						a.searchPluginMarket(false, false)
					}
				}
			})
		}
		if p.MarketError != "" {
			appText(c, "无法读取此索引："+p.MarketError).FontSize(13).TextColor(c.Theme().Danger).FillWidth()
			if ui.Button(c, officialText(c, "重试")).Clicked() {
				a.searchPluginMarket(false, true)
			}
		}
		if p.MarketLoading {
			small(c, officialText(c, "正在读取索引"))
		}
		if len(p.Market.Entries) == 0 && !p.MarketLoading && p.MarketError == "" {
			if p.MarketQuery == "" && p.MarketCategory == "" && len(p.MarketLabels) == 0 {
				small(c, officialText(c, "此索引没有插件"))
			} else {
				small(c, officialText(c, "没有符合条件的插件"))
			}
		}
		ui.Column(c).FillWidth().Gap(2).Children(func() {
			for _, entry := range p.Market.Entries {
				a.pluginMarketCard(c, entry)
			}
		})
		if p.Market.NextOffset != nil {
			if ui.Button(c, officialText(c, "显示更多")).Disabled(p.MarketLoading).Clicked() {
				a.searchPluginMarket(true, false)
			}
		}
	})
}
func pluginDeclarationIDs(declarations map[string]pluginDeclaration) []string {
	ids := make([]string, 0, len(declarations))
	for id := range declarations {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		a, b := declarations[ids[i]].Title.text(), declarations[ids[j]].Title.text()
		if a == b {
			return ids[i] < ids[j]
		}
		return a < b
	})
	return ids
}
func (a *desktop) pluginMarketCard(c *ui.Context, e pluginMarketEntry) {
	row := ui.Row(c).AlignSelf(ui.Stretch).Margin(0, -8).Padding(8).Gap(14).Radius(12).AlignItems(ui.Center)
	if row.Hovered() {
		row.Background(c.Theme().SurfaceHover)
	}
	row.Children(func() {
		ui.Box(c).Size(48, 48).Radius(8).Border(.5, c.Theme().Border).Center().Children(func() { a.pluginArtwork(c, e.Icon, 36) })
		open := ui.ButtonBase(c).Column().Justify(ui.Start).Grow(1).MinWidth(0).Gap(2).Label("查看 " + e.title()).Cursor(ui.CursorPointer)
		open.Children(func() {
			appText(c, e.title()).FontSize(14).FontWeight(500).FixedLineHeight(20).SingleLine()
			appText(c, e.Description.text()).FontSize(13).TextColor(labelSecondary).FixedLineHeight(20).FillWidth()
			if v := e.presentedVersion(); v != nil {
				meta := v.Version
				if e.Author != "" {
					meta += " · " + e.Author
				}
				if v.PublishTimestamp != 0 {
					meta += " · " + time.Unix(v.PublishTimestamp, 0).Format("2006/01/02")
				}
				small(c, meta).FontSize(12)
			}
		})
		if open.Clicked() {
			a.plugins.MarketDetail = e.Name
		}
		status := pluginMarketStatus(e.Installation.Status)
		if status != "" {
			pluginTag(c, status)
		} else if v := e.presentedVersion(); v != nil {
			if ui.Button(c, officialText(c, "安装")).Height(28).Disabled(!v.Compatibility.Compatible && !v.Compatibility.Exempted).Clicked() {
				a.installMarketVersion(e, *v)
			}
		}
	})
}
func pluginMarketStatus(status string) string {
	switch status {
	case "installed", "different-version":
		return "已安装"
	case "update-available":
		return "有新版本"
	case "provided":
		return "随 DSH 提供"
	}
	return ""
}
func (a *desktop) installMarketVersion(e pluginMarketEntry, v pluginMarketVersion) {
	var registry *string
	if v.Install.Registry != "" {
		s := v.Install.Registry
		registry = &s
	}
	a.openPluginInstall(v.Install.Spec, registry, true, true)
	a.plugins.Install.Inspection = &pluginInspection{Status: "accepted", Name: e.Name, Version: v.Version, Description: e.Description.text(), Registry: registry}
	a.plugins.Install.Spec = v.Install.Spec
}
func (a *desktop) pluginMarketDetail(c *ui.Context, e pluginMarketEntry) {
	p := &a.plugins
	ui.Column(c).FillWidth().Gap(16).Children(func() {
		if ui.Button(c, officialText(c, "发现")).Height(28).Clicked() {
			p.MarketDetail = ""
		}
		ui.Row(c).FillWidth().Gap(14).Children(func() {
			ui.Box(c).Size(64, 64).Radius(12).Border(.5, c.Theme().Border).Center().Children(func() { a.pluginArtwork(c, e.Icon, 48) })
			ui.Column(c).Grow(1).MinWidth(0).Gap(8).Children(func() {
				appText(c, e.title()).FontSize(20).FontWeight(500)
				small(c, e.Name).FontSize(12).Selectable()
			})
			if pluginMarketStatus(e.Installation.Status) != "" {
				if ui.Button(c, pluginMarketStatus(e.Installation.Status)).Clicked() {
					p.Tab = "installed"
					p.Detail = e.Name
				}
			} else if v := e.presentedVersion(); v != nil {
				if ui.Button(c, officialText(c, "安装")).Disabled(!v.Compatibility.Compatible && !v.Compatibility.Exempted).Clicked() {
					a.installMarketVersion(e, *v)
				}
			}
		})
		appText(c, e.Description.text()).FontSize(14).FixedLineHeight(22).FillWidth()
		appText(c, officialText(c, "来源")).FontSize(14).FontWeight(500)
		if e.Author != "" {
			pluginFact(c, "作者", e.Author)
		}
		if e.Homepage != "" {
			pluginFact(c, "主页", e.Homepage)
		}
		if e.Repository != nil {
			pluginFact(c, "源代码", e.Repository.URL)
		}
		if v := e.presentedVersion(); v != nil {
			a.pluginMarketSourceFacts(c, e.Name, *v)
		}
		pluginFact(c, "插件市场", p.Market.Title.text())
		appText(c, officialText(c, "版本")).FontSize(14).FontWeight(500)
		for _, v := range e.Versions {
			ui.Row(c).FillWidth().Padding(8, 0).Gap(12).AlignItems(ui.Center).BorderWidth(0, 0, .5, 0).BorderColor(c.Theme().Border).Children(func() {
				appText(c, v.Version).FontSize(13).Grow(1)
				if v.Version == e.DefaultVersion {
					pluginTag(c, "推荐")
				}
				if v.Version == e.Installation.InstalledVersion {
					pluginTag(c, "当前已安装")
				}
				if !v.Compatibility.Compatible {
					if v.Compatibility.Exempted {
						pluginTag(c, "已豁免")
					} else {
						pluginTag(c, "不兼容")
					}
				}
				if ui.Button(c, officialText(c, "安装")).Height(28).Disabled(!v.Compatibility.Compatible && !v.Compatibility.Exempted).Clicked() {
					a.installMarketVersion(e, v)
				}
			})
		}
	})
}
func (a *desktop) pluginMarketSourceFacts(c *ui.Context, name string, v pluginMarketVersion) {
	if v.Source.Type == "npm" {
		pluginFact(c, "软件包", name+"@"+v.Version)
		if v.Source.Registry != "" {
			pluginFact(c, "注册表", v.Source.Registry)
		}
	} else {
		pluginFact(c, "仓库", v.Source.URL)
		pluginFact(c, "提交", v.Source.Commit)
		if v.Source.Path != "" {
			pluginFact(c, "目录", v.Source.Path)
		}
	}
	if v.PublishTimestamp != 0 {
		pluginFact(c, "发布时间", time.Unix(v.PublishTimestamp, 0).Format("2006/01/02"))
	}
}
func (a *desktop) pluginSourcesDialog(c *ui.Context) {
	p := &a.plugins
	viewportWidth, viewportHeight := c.Size()
	pageDialogBase(c, &p.SourcesOpen, func(backdrop, panel ui.Element) {
		backdrop.Background(ui.RGBA(0, 0, 0, .43))
		panel.Column().Width(min(float32(480), viewportWidth-32)).MaxHeight(viewportHeight - 48).Padding(24).Gap(16).Radius(16).Background(railBackground).Label(officialText(c, "索引源"))
		panel.Children(func() {
			appText(c, officialText(c, "索引源")).FontSize(18).FontWeight(500)
			small(c, officialText(c, "插件市场以一个索引文件的 URL 提供，「发现」从这里列出的索引浏览插件")).FillWidth()
			for _, index := range p.Indexes {
				ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
						appText(c, index.title()).FontSize(14).FontWeight(500).FillWidth()
						small(c, index.URL).FontSize(12).FillWidth().Selectable()
						if index.Error != "" {
							small(c, index.Error).FillWidth()
						}
					})
					if ui.Button(c, officialText(c, "移除")).Label("移除 " + index.URL).Disabled(p.SourcesSaving).Clicked() {
						urls := []string{}
						for _, other := range p.Indexes {
							if other.URL != index.URL {
								urls = append(urls, other.URL)
							}
						}
						a.savePluginIndexes(urls)
					}
				})
			}
			ui.TextInput(c, &p.SourceURL).Height(36).Label(officialText(c, "索引 URL")).Placeholder("https://example.com/index.json").FillWidth()
			if p.SourceError != "" {
				appText(c, p.SourceError).FontSize(13).TextColor(c.Theme().Danger).FillWidth()
			}
			small(c, officialText(c, "索引由第三方提供。只添加你信任的来源：其中的插件安装后以你的权限运行")).FillWidth()
			ui.Row(c).FillWidth().Justify(ui.End).Gap(8).Children(func() {
				if ui.Button(c, officialText(c, "关闭")).Clicked() {
					p.SourcesOpen = false
				}
				if ui.Button(c, officialText(c, "添加")).Disabled(p.SourcesSaving || strings.TrimSpace(p.SourceURL) == "").Clicked() {
					source, err := pluginValidateIndex(p.SourceURL, p.Indexes)
					if err != nil {
						p.SourceError = err.Error()
						return
					}
					urls := []string{}
					for _, index := range p.Indexes {
						urls = append(urls, index.URL)
					}
					a.savePluginIndexes(append(urls, source))
				}
			})
		})
	})
}
func (a *desktop) pluginRemoveDialog(c *ui.Context) {
	p := &a.plugins
	open := p.ConfirmRemove != ""
	pageDialogBase(c, &open, func(backdrop, panel ui.Element) {
		backdrop.Background(ui.RGBA(0, 0, 0, .43))
		panel.Column().Width(480).Padding(24).Gap(16).Radius(16).Background(railBackground).Label(officialText(c, "卸载插件"))
		panel.Children(func() {
			appText(c, officialText(c, "卸载插件")).FontSize(18).FontWeight(500)
			appText(c, "确定卸载 "+p.ConfirmRemove+"？").FontSize(14).FillWidth()
			small(c, officialText(c, "卸载会移除这个插件包及它提供的组件。")).FillWidth()
			ui.Row(c).FillWidth().Justify(ui.End).Gap(8).Children(func() {
				if ui.Button(c, officialText(c, "取消")).Clicked() {
					p.ConfirmRemove = ""
				}
				if ui.Button(c, officialText(c, "卸载")).TextColor(c.Theme().Danger).Clicked() {
					name := p.ConfirmRemove
					p.ConfirmRemove = ""
					a.changePlugin(name, "removeBundle", []any{name})
				}
			})
		})
	})
	if !open {
		p.ConfirmRemove = ""
	}
}
func (a *desktop) pluginInstallDialog(c *ui.Context) {
	p := &a.plugins
	i := &p.Install
	viewportWidth, viewportHeight := c.Size()
	pageDialogBase(c, &i.Open, func(backdrop, panel ui.Element) {
		backdrop.Background(ui.RGBA(0, 0, 0, .43))
		panel.Column().Width(min(float32(560), viewportWidth-32)).MaxHeight(viewportHeight - 48).Padding(24).Gap(16).Radius(16).Background(railBackground).Label(officialText(c, "添加插件"))
		panel.Children(func() {
			title := "添加插件"
			if pluginInstallPending(i.Phase) {
				title = "插件安装中…"
			}
			if i.Result != nil {
				if i.Phase == "applied" || i.Phase == "restart-required" {
					title = "已安装"
				} else {
					title = "插件安装失败"
				}
			}
			appText(c, title).FontSize(18).FontWeight(500)
			if i.Inspection == nil && !pluginInstallPending(i.Phase) {
				small(c, officialText(c, "输入插件的包名、GitHub 仓库地址或本地目录路径。")).FillWidth()
				ui.TextInput(c, &i.Spec).Label(officialText(c, "包名或地址")).Placeholder(officialText(c, "例如 dsh-plugin-whale-pet")).Height(36).FillWidth()
				ui.TextInput(c, &i.SelectedRegistry).Label(officialText(c, "安装源")).Placeholder(officialText(c, "默认安装源")).Height(36).FillWidth()
				small(c, officialText(c, "请确认插件来源可信。插件在本机以你的权限运行，来源不明的插件可能损坏 DeepSeek Harness，或读取和泄露你的数据。")).FillWidth()
			} else if i.Inspection != nil {
				subject := i.Inspection.Name
				if subject == "" {
					subject = i.Spec
				}
				appText(c, subject).FontSize(14).FontWeight(500).FillWidth()
				if i.Inspection.Version != "" {
					small(c, i.Inspection.Version)
				}
				if i.Inspection.Description != "" {
					small(c, i.Inspection.Description).FillWidth()
				}
				pluginFact(c, "代码来源", i.Spec)
				if i.Registry != nil {
					pluginFact(c, "安装源", *i.Registry)
				}
				if i.Result == nil && !pluginInstallPending(i.Phase) {
					small(c, officialText(c, "插件在本机以你的权限运行。请确认你信任它的来源")).FillWidth()
				}
			}
			if i.Error != "" {
				appText(c, i.Error).FontSize(13).FixedLineHeight(20).TextColor(c.Theme().Warning).FillWidth().Selectable()
			}
			if pluginInstallPending(i.Phase) {
				phases := map[string]string{"checking": "正在检查…", "starting": "正在准备安装…", "installing": "插件安装中…", "cancelling": "正在停止安装…", "applying": "正在应用配置，请稍候…", "unconfirmed": "安装状态尚未确认"}
				small(c, phases[i.Phase]).FillWidth()
			}
			if i.Log != "" {
				ui.Scroll(c).FillWidth().MaxHeight(220).Children(func() { appText(c, i.Log).FontSize(12).Font("Consolas").FillWidth().Selectable() })
			}
			if i.LogPath != "" {
				small(c, i.LogPath).FontSize(12).FillWidth().Selectable()
			}
			ui.Row(c).FillWidth().Justify(ui.End).Gap(8).Children(func() {
				if ui.Button(c, officialText(c, "关闭")).Clicked() {
					i.Open = false
				}
				if i.Phase == "unconfirmed" {
					if ui.Button(c, officialText(c, "核对安装状态")).Clicked() {
						a.reconcilePluginInstall()
					}
				} else if pluginInstallPending(i.Phase) {
					if ui.Button(c, officialText(c, "取消安装")).Disabled(i.RequestID == "" || i.Phase == "applying" || i.Phase == "cancelling").Clicked() {
						a.cancelPluginInstall()
					}
				} else if i.Result != nil {
					if len(i.PendingBuilds) > 0 {
						if ui.Button(c, officialText(c, "允许安装脚本并重试")).Clicked() {
							a.runPluginInstall(i.PendingBuilds)
						}
					}
				} else if i.Inspection != nil {
					if ui.Button(c, officialText(c, "编辑")).Clicked() {
						i.Inspection = nil
					}
					if ui.PrimaryButton(c, officialText(c, "安装")).Clicked() {
						a.runPluginInstall(nil)
					}
				} else {
					if ui.PrimaryButton(c, officialText(c, "安装")).Disabled(strings.TrimSpace(i.Spec) == "").Clicked() {
						if strings.TrimSpace(i.SelectedRegistry) != "" {
							registry := strings.TrimSpace(i.SelectedRegistry)
							u, err := url.Parse(registry)
							if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
								i.Error = "请输入以 http:// 或 https:// 开头的地址"
								return
							}
							i.Registry = &registry
						}
						a.inspectPlugin()
					}
				}
			})
		})
	})
}
