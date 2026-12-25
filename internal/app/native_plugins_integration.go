package app

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"dsh-mygo/internal/host/dsh"
	"dsh-mygo/internal/plugins/nativeplugin"
	"dsh-mygo/internal/plugins/shared/primitives"
	"dsh-mygo/internal/plugins/shared/slots"
	"dsh-mygo/internal/ui/commandui"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// native_plugins_integration.go is the application half of the native plugin
// runtime (`internal/plugins/nativeplugin`, goja engine, IR v0). It owns exactly four
// things:
//
//  1. binding the official component tables and artwork once per process,
//  2. loading every installed plugin from `<stateDir>/native-plugins` at
//     startup, off the UI thread, never letting one plugin (or a panic in the
//     loader) take the window down,
//  3. registering the slots the kernel already has a seat for (`settings.*`),
//     and publishing the slots it does not have yet (`sidebar.*`,
//     `conversation.*`, `tool.*`, `root`) as an ordered read-only catalog,
//  4. the host services a plugin may reach: locale, links, clipboard, the
//     existing internal/dsh protocol, and the clock.
//
// The visible surface is the installed list in the plugin management page
// (official_plugins_native.go). No rendering happens here.

// nativePluginsState records the launch: what loaded, what did not, and the
// slot cleanups the host owns. Every field is written on the UI thread only.
type nativePluginsState struct {
	Events        nativeplugin.EventPublisher
	Contexts      *nativeplugin.TypertContextRegistry
	Commands      *nativeplugin.CommandRegistrations
	InputTriggers *nativeInputTriggersService
	ActionCards   *nativeActionCardsService
	Started       bool
	Loading       bool
	Loaded        bool
	Bound         bool
	Dir           string
	Error         string
	Took          time.Duration
	Runtimes      []*nativeplugin.Runtime
	Failures      []nativeplugin.LoadFailure

	Modules   *nativeModulesService
	Revisions map[*nativeplugin.Runtime]string

	// Dirs maps each loaded instance to the plugin directory it came from, so
	// the plugin page can reload it; the runtime does not expose its directory.
	Dirs           map[*nativeplugin.Runtime]string
	Disabled       map[string]nativePluginSummary
	ToggleError    string
	ToggleErrorDir string
	// SlotCleanups holds one registration cleanup per instance, so a reload can
	// replace the sections a plugin contributes instead of leaving stale ones.
	SlotCleanups map[*nativeplugin.Runtime]func()
	// ReloadErrors holds the last failed reload per instance, shown on its card.
	ReloadErrors map[*nativeplugin.Runtime]string
	// Reloading marks an instance whose card is mid-reload: the button shows
	// 重新加载中… and a second press is ignored.
	Reloading map[*nativeplugin.Runtime]bool
	// Expanded holds the plugin page's per-plugin expansion state.
	Expanded           map[string]bool
	Rightbar           *nativeSidebarRightService
	DeliverableActions map[string]*nativeDeliverableActionState
	Toast              map[string]any
	ToastSequence      uint64
}

// nativePluginSessionID adapts the shell's session id to the command surface's
// Session seat (internal/commandui Session, which is just an id to a plugin).
type nativePluginSessionID string

func (s nativePluginSessionID) SessionID() string { return string(s) }

// nativePluginStateDir is the directory a state root keeps its plugins in:
// `<stateDir>/native-plugins/<plugin>/{plugin.ir.json,logic.js}` (runtime.md §11.1).
func nativePluginStateDir(stateDir string) string {
	if strings.TrimSpace(stateDir) == "" {
		return ""
	}
	return filepath.Join(stateDir, nativeplugin.PluginsDirName)
}

// nativePluginBindOnce guards BindPrimitives. The renderer tables and the icon
// resolver are process globals, so loading plugins twice (or a reload) must not
// reinstall them under a frame that is resolving artwork.
var nativePluginBindOnce sync.Once

// bindNativePluginPrimitives installs the official component renderers for both
// palettes and points artwork resolution at the embedded official SVG set
// (runtime.md §11.3). The embed lives in package main, so the host hands the
// filesystem in; `init()` in the runtime has already installed an icon-less
// table, which a test or a headless run keeps if this is never called.
func bindNativePluginPrimitives() {
	nativePluginBindOnce.Do(func() {
		nativeplugin.BindPrimitives(primitives.NewIconSet(officialArtwork, "official"))
	})
}

// loadNativePluginsIn reads every plugin directory and builds the instances.
// It touches no window and no UI state, so it can run on a goroutine; a panic
// in the loader becomes one load failure instead of a dead application.
func loadNativePluginsIn(stateDir string, services nativeplugin.HostServices, session ...string) (runtimes []*nativeplugin.Runtime, failures []nativeplugin.LoadFailure, index nativePluginIndex, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			failures = append(failures, nativeplugin.LoadFailure{
				Dir: nativePluginStateDir(stateDir),
				Err: fmt.Errorf("原生插件加载时崩溃：%v", recovered),
			})
		}
	}()
	sessionID := ""
	if len(session) > 0 {
		sessionID = strings.TrimSpace(session[0])
	}
	var boundSession commandui.Session
	if sessionID != "" {
		boundSession = nativePluginSessionID(sessionID)
	}
	active, disabled, err := nativePluginScan(nativePluginStateDir(stateDir))
	index = nativePluginIndex{Dirs: make(map[*nativeplugin.Runtime]string), Disabled: disabled}
	if err != nil {
		return nil, nil, index, err
	}
	if services.CommandRegistrations == nil {
		services.CommandRegistrations = &nativeplugin.CommandRegistrations{}
	}
	for _, dir := range active {
		runtime, loadErr := nativeplugin.LoadDir(dir, nativeplugin.Options{Host: services, Session: boundSession})
		if loadErr != nil {
			failures = append(failures, nativeplugin.LoadFailure{Dir: dir, Plugin: filepath.Base(dir), Err: loadErr})
			continue
		}
		runtimes = append(runtimes, runtime)
		index.Dirs[runtime] = dir
	}
	return runtimes, failures, index, nil
}

// settingsSectionRegistered reports whether a settings destination is a
// registered section (a built-in page or one a plugin contributes). The
// settings dialog uses it to keep a live destination instead of falling back
// to 通用设置; see official_settings.go.
func settingsSectionRegistered(id string) bool {
	if id == "" {
		return false
	}
	for _, section := range slots.SettingsSections() {
		if section.ID == id {
			return true
		}
	}
	return false
}

// reloadNativePlugin re-reads one plugin directory through the runtime's own
// Reload and republishes its slot registrations, so a plugin whose IR changed
// (a new name, different slots) shows the new card and nav entry. A reload
// failure leaves the running document untouched and is reported on the card;
// it never panics the frame or takes the window down.
func (a *desktop) reloadNativePlugin(runtime *nativeplugin.Runtime) {
	if !a.nativeModulesFace().observeRelease() {
		return
	}
	defer a.nativeModulesFace().publishState()
	state := &a.nativePlugins
	if state.Reloading == nil {
		state.Reloading = map[*nativeplugin.Runtime]bool{}
	}
	if state.Reloading[runtime] {
		return
	}
	// Reload is synchronous, so this guard does not paint an intermediate
	// frame by itself; it keeps a second press (or a direct call) from running
	// the same directory through the loader twice, and the button's disabled
	// 重新加载中… label is the state a caller or a test can observe.
	state.Reloading[runtime] = true
	defer delete(state.Reloading, runtime)
	if state.ReloadErrors == nil {
		state.ReloadErrors = map[*nativeplugin.Runtime]string{}
	}
	dir := state.Dirs[runtime]
	if dir == "" {
		state.ReloadErrors[runtime] = "找不到插件目录"
		return
	}
	if err := runtime.Reload(dir); err != nil {
		state.ReloadErrors[runtime] = err.Error()
		return
	}
	// Reload installed the document from disk; rebuild this instance's slot
	// registrations so a changed slot list reaches the shell. IDs stay the full
	// package name: the short navigation label comes from SettingsSection.Title.
	if cleanup, ok := state.SlotCleanups[runtime]; ok {
		cleanup()
	}
	state.SlotCleanups[runtime] = runtime.RegisterSlots()
	a.bindNativePluginStoreScopes(runtime)
	delete(state.ReloadErrors, runtime)
	if state.Revisions == nil {
		state.Revisions = map[*nativeplugin.Runtime]string{}
	}
	state.Revisions[runtime] = nativeModulesRevision(dir)
}

// nativePluginHostServices is the host surface a plugin reaches (runtime.md
// §11.4): translation through the official locale tables, the system browser,
// the system clipboard, the existing admin/dsh protocol, the real clock, and
// the application's locale.
func (a *desktop) nativePluginHostServices() nativeplugin.HostServices {
	return nativeplugin.HostServices{
		Events:                    a.nativePublicEvents(),
		Translate:                 a.nativePluginTranslate,
		OpenURL:                   a.nativePluginOpenURL,
		ReadClipboard:             nativePluginReadClipboard,
		WriteClipboard:            nativePluginWriteClipboard,
		HostCall:                  a.nativePluginHostCall,
		HostCallContext:           a.nativePluginHostCallContext,
		OpenRemoteStream:          a.nativePluginOpenRemoteStream,
		SubscribeRemoteGeneration: a.subscribeNativeRemoteGeneration,
		WakeFrame: func() {
			if a.window != nil {
				a.window.Invalidate()
			}
		},
		Now:    time.Now,
		Locale: a.nativePluginLocale(),
		Services: map[string]any{
			"accountUi":               a.nativeAccountUI(),
			"typertContexts":          a.nativeTypertContexts(),
			"modules":                 a.nativeModulesFace(),
			"theme":                   a.nativeThemeFace(),
			"resources":               a.nativeResourcesService(),
			"layout":                  a.nativeLayoutFace(),
			"workspaces":              a.nativeWorkspacesFace(),
			"uiWorkspace":             a.nativeUiWorkspaceFace(),
			"uiSession":               a.nativeUiSessionFace(),
			"uiSession.sessionStatus": a.nativeUiSessionFace().StatusFace(),
			"configForms":             a.nativeConfigFormsFace(),
			"nativeShortcuts":         a.nativeShortcutsService(),
			"sidebarRight":            a.nativeSidebarRightServiceFace(),
			"sidebarRightTabs":        a.nativeSidebarRightTabsFace(),
			"nativeDocumentFetch":     &nativeDeliverableFetch{desktop: a},
			"nativeFileActions":       a.nativeFileActionsFace(),
			"inputTriggers":           a.nativeInputTriggersFace(),
			"actionCards":             a.nativeActionCardsFace(),
		},
		Preload:              a.nativePreloadGlobals(),
		RegisterShortcut:     a.registerNativeShortcut,
		ShortcutCatalog:      a.nativeShortcutCatalog,
		DescribeShortcut:     a.describeNativeShortcut,
		CloseWindow:          a.closeNativeWindow,
		ConsumeCommandToken:  a.consumeNativeCommandToken,
		FocusCommandComposer: a.focusNativeCommandComposer,
		CommandRegistrations: a.nativeCommandRegistrations(),
		NotifyContextMenu:    a.notifyNativeContextMenu,
		Sessions:             a.nativeSessionsCatalog(),
	}
}

// nativeThemeFace returns the ctx.theme service for native plugins.
func (a *desktop) nativeThemeFace() *nativeThemeService {
	if a.nativeTheme == nil {
		preference := a.clientThemePreference()
		a.nativeTheme = newNativeThemeService(func() bool { return nativeSystemTheme() == "dark" })
		a.nativeTheme.preference = preference
		a.nativeTheme.events = a.nativePublicEvents()
		a.nativeTheme.configure(a.nativeConfigFormsFace(), func() {
			if a.window != nil {
				a.window.Update(func() {
					snapshot := a.nativeTheme.snapshot()
					preference, _ := snapshot["preference"].(string)
					if preference != "system" && preference != "light" && preference != "dark" {
						preference, _ = snapshot["active"].(map[string]any)["colorScheme"].(string)
					}
					a.settings.theme = preference
					a.window.Invalidate()
				})
			}
		})
	}
	return a.nativeTheme
}

// nativePluginLocale is the UI language the host is showing: the saved
// preference, else empty, which is the Chinese copy this build ships.
//
// It deliberately does not read mygo.App.Locale(): the system locale is served
// by the running main loop, so asking for it from a plugin service would wait
// on that loop instead of answering a plugin.
func (a *desktop) nativePluginLocale() string {
	return strings.TrimSpace(a.settings.locale)
}

// nativePluginTranslate maps static plugin copy through the same official
// tables officialText uses. It is given no *ui.Context: the logic API calls it
// from arbitrary points in a frame, so it reads the host's saved language
// instead of a frame.
func (a *desktop) nativePluginTranslate(text string) string {
	return officialTextForLanguage(a.nativePluginLocale(), "", text)
}

// nativePluginOpenURL hands a link to the system browser.
func (a *desktop) nativePluginOpenURL(target string) error {
	err := openExternalURL(target)
	if err != nil {
		// Anchors and third-party plugin callers may ignore the returned error.
		// Keep the failure visible in the shell as well as returning it to the API.
		a.onRuntimeUI(func() {
			a.notice = err.Error()
			if a.window != nil {
				a.window.Invalidate()
			}
		})
	}
	return err
}

// nativePluginReadClipboard reads the system clipboard. A plugin may run before
// the application is ready or in a headless test; both answer empty instead of
// panicking, because a clipboard failure must not end a frame.
func nativePluginReadClipboard() (text string) {
	if !mygo.App.IsReady() {
		return ""
	}
	defer func() {
		if recovered := recover(); recovered != nil {
			text = ""
		}
	}()
	return mygo.Clipboard.ReadText()
}

// nativePluginWriteClipboard writes the system clipboard, with the same guard.
func nativePluginWriteClipboard(text string) {
	if !mygo.App.IsReady() {
		return
	}
	defer func() {
		_ = recover()
	}()
	mygo.Clipboard.WriteText(text)
}

// nativePluginHostCallLimit bounds one plugin host call. The call blocks the
// frame that made it, so the budget is short: a plugin that needs a long
// operation reports back rather than freezing the window.
const nativePluginHostCallLimit = 10 * time.Second

// nativePluginHostCall routes `host.call('service.method', payload)` onto the
// existing internal/dsh management bridge. The payload becomes the single
// positional argument the SDK service method takes.
func (a *desktop) nativePluginHostCall(method string, payload any) (any, error) {
	ctx, cancel := context.WithTimeout(context.Background(), nativePluginHostCallLimit)
	defer cancel()
	service, _, _ := strings.Cut(strings.TrimSpace(method), ".")
	var client *dsh.Client
	a.onRuntimeUI(func() { client = a.nativePluginAdminClient(service) })
	return a.nativePluginHostCallUsing(ctx, method, payload, client)
}

func (a *desktop) nativePluginHostCallContext(caller context.Context, method string, payload any) (any, error) {
	if err := caller.Err(); err != nil {
		return nil, err
	}
	service, _, _ := strings.Cut(strings.TrimSpace(method), ".")
	var client *dsh.Client
	a.onRuntimeUI(func() { client = a.nativePluginAdminClient(service) })
	return a.nativePluginHostCallUsing(caller, method, payload, client)
}

func (a *desktop) nativePluginHostCallUsing(caller context.Context, method string, payload any, client *dsh.Client) (any, error) {
	service, name, ok := strings.Cut(strings.TrimSpace(method), ".")
	if !ok || strings.TrimSpace(service) == "" || strings.TrimSpace(name) == "" {
		return nil, fmt.Errorf("host.call 需要「服务.方法」形式的名称，收到 %q", method)
	}
	if client == nil {
		return nil, fmt.Errorf("host.call 暂时不可用：服务 %s 的连接尚未建立", service)
	}
	parent := a.ctx
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancelCause(parent)
	defer cancel(nil)
	stop := context.AfterFunc(caller, func() { cancel(context.Cause(caller)) })
	if caller.Err() != nil {
		cancel(context.Cause(caller))
	}
	defer stop()
	args := []any{}
	if payload != nil {
		args = append(args, payload)
	}
	if managementService(service) {
		return client.AdminCallValue(ctx, service, name, args...)
	}
	return client.CallValue(ctx, service, name, args...)
}

// nativePluginOpenRemoteStream uses the same connection and descriptor codec as
// unary Remote calls. The plugin owns the supplied cancellation lifetime.
func (a *desktop) nativePluginOpenRemoteStream(ctx context.Context, envelope map[string]any) (nativeplugin.RemoteStream, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var client *dsh.Client
	a.onRuntimeUI(func() { client = a.nativePluginAdminClient("remote") })
	if client == nil {
		return nil, fmt.Errorf("Remote stream connection is unavailable")
	}
	stream, err := client.Stream(ctx, envelope)
	if err != nil {
		select {
		case <-client.CarrierDone():
			return nil, &nativeRemoteCarrierFailure{err: err, done: client.CarrierDone()}
		default:
		}
	}
	return stream, err
}

// nativePluginAdminClient picks the connection that serves a service, matching
// adminCall's split: session-owned work stays with the open workspace runtime,
// everything else goes to the management runtime.
func (a *desktop) nativePluginAdminClient(service string) *dsh.Client {
	switch service {
	case "remote":
		if a.client != nil {
			return a.client
		}
		// Preserve the selected project owner through its shared restart future.
		// An active project must not fall back to an unrelated management client.
		if a.project.Path != "" && a.runtimes[a.project.Path] != nil {
			return nil
		}
		return a.admin.client
	case "session", "schedule", "modelSelection", "permissions", "agentPreset", "permissionPresets", "agentPresets", "subagent", "subagents", "job", "jobs", "terminal", "workspaceChanges", "fileUploads":
		return a.client
	default:
		if a.admin.client != nil {
			return a.admin.client
		}
		if a.client != nil {
			return a.client
		}
		return nil
	}
}

// startNativePlugins launches the plugin runtime. It is called once from
// App.WhenReady, after the window exists and before the first frame matters:
// the file and goja work happens on its own goroutine, and its result is
// published back on the UI thread, so a slow, huge, or broken plugin delays
// nothing the user sees and cannot abort startup.
func (a *desktop) startNativePlugins() {
	state := &a.nativePlugins
	if state.Started || a.stateDir == "" {
		return
	}
	state.Started, state.Loading = true, true
	state.Dir = nativePluginStateDir(a.stateDir)
	services := a.nativePluginHostServices()
	mygo.Theme.OnUpdated(func() {
		if a.nativeTheme != nil {
			a.nativeTheme.systemChanged()
		}
	})
	stateDir, dir := a.stateDir, state.Dir
	go func() {
		started := time.Now()
		// A panic on this goroutine would end the process, so the whole launch is
		// guarded: whatever fails, the window keeps running and the plugin page
		// reports it.
		defer func() {
			if recovered := recover(); recovered != nil {
				report := []nativeplugin.LoadFailure{{Dir: dir, Err: fmt.Errorf("原生插件初始化崩溃：%v", recovered)}}
				a.publishNativePlugins(nil, report, nativePluginIndex{}, nil, time.Since(started))
			}
		}()
		bindNativePluginPrimitives()
		runtimes, failures, index, err := loadNativePluginsIn(stateDir, services, a.sessionID)
		a.publishNativePlugins(runtimes, failures, index, err, time.Since(started))
	}()
}

// publishNativePlugins hands a launch result to the UI thread. Nothing is
// written to desktop state from the loader's goroutine.
func (a *desktop) publishNativePlugins(runtimes []*nativeplugin.Runtime, failures []nativeplugin.LoadFailure, index nativePluginIndex, err error, took time.Duration) {
	if a.window == nil {
		a.adoptNativePlugins(runtimes, failures, index, err, took)
		return
	}
	a.window.Update(func() {
		a.adoptNativePlugins(runtimes, failures, index, err, took)
		a.window.Invalidate()
	})
}

// adoptNativePlugins installs the loaded instances on the host: `settings.*`
// contributions go straight into internal/plugins/shared/slots, the rest land in the
// ordered catalogs the shell reads (runtime.md §11.5 step 3).
func (a *desktop) adoptNativePlugins(runtimes []*nativeplugin.Runtime, failures []nativeplugin.LoadFailure, index nativePluginIndex, err error, took time.Duration) {
	state := &a.nativePlugins
	state.Loading, state.Loaded = false, true
	state.Runtimes = runtimes
	state.Failures = failures
	state.Took = took
	state.Bound = nativeplugin.Icons() != nil
	state.Dirs, state.Disabled = index.Dirs, index.Disabled
	state.Revisions = map[*nativeplugin.Runtime]string{}
	for runtime, dir := range state.Dirs {
		state.Revisions[runtime] = nativeModulesRevision(dir)
	}
	defer a.nativeModulesFace().publishState()
	if err != nil {
		state.Error = err.Error()
	}
	if state.Expanded == nil {
		state.Expanded = map[string]bool{}
	}
	if state.SlotCleanups == nil {
		state.SlotCleanups = map[*nativeplugin.Runtime]func(){}
	}
	for _, cleanup := range state.SlotCleanups {
		cleanup()
	}
	for _, runtime := range runtimes {
		state.SlotCleanups[runtime] = runtime.RegisterSlots()
		// The bound session may have changed while the loader ran: bind each
		// instance to the host's current session so session-scoped contributions
		// mount from the first frame (internal/plugins/nativeplugin/slot_scope.go).
		runtime.SetSession(a.sessionID)
		a.bindNativePluginStoreScopes(runtime)
	}
	a.syncNativeRightbarTab()
}

func (a *desktop) captureNativePluginWindowInput(c *ui.Context, input ui.InputEvent, prevented bool) bool {
	for _, runtime := range a.nativePlugins.Runtimes {
		if runtime != nil {
			prevented = runtime.CaptureWindowInput(c, input, prevented) || prevented
		}
	}
	return prevented
}

func (a *desktop) observeNativePluginWindowInput(c *ui.Context, input ui.InputEvent, prevented bool) bool {
	for _, runtime := range a.nativePlugins.Runtimes {
		if runtime != nil {
			prevented = runtime.ObserveWindowInput(c, input, prevented) || prevented
		}
	}
	return prevented
}

// syncNativePluginSession binds every loaded runtime to the current session.
// The host calls it after the shell has drawn a session change; SetSession is a
// no-op when the identity is unchanged, and a change remounts session-scoped
// contributions (slot_scope.go).
func (a *desktop) syncNativePluginSession() {
	a.observeNativeModulesRelease()
	a.syncNativeRightbarTab()
	if service := a.nativePlugins.Rightbar; service != nil {
		mounted := a.sessionID
		if a.nativeMainPanelKey != "" {
			mounted = ""
		}
		if service.mountedSession != mounted {
			service.mountedSession = mounted
			service.changed()
		}
	}
	for _, runtime := range a.nativePlugins.Runtimes {
		runtime.SetSession(a.sessionID)
		runtime.PumpHostCalls()
	}
}

// closeNativePlugins removes the slot registrations first and closes the
// instances afterwards, the order runtime.md §11.6 asks for: an effect cleanup
// must not run against a slot the shell is still drawing.
func (a *desktop) closeNativePlugins() {
	if a.nativePlugins.Modules != nil {
		a.nativePlugins.Modules.close()
	}
	a.disposeNativeLayout()
	state := &a.nativePlugins
	for _, cleanup := range state.SlotCleanups {
		cleanup()
	}
	state.SlotCleanups = nil
	if a.nativeRightbarDispose != nil {
		a.nativeRightbarDispose()
		a.nativeRightbarDispose = nil
	}
	for _, runtime := range state.Runtimes {
		_ = runtime.Close()
	}
	a.syncNativeRightbarTab()
	state.DeliverableActions = nil
	state.Toast = nil
	state.Runtimes = nil
	state.Dirs = nil
	state.Disabled = nil
	state.ReloadErrors = nil
	state.Reloading = nil
}

// nativeSlotSource is the read-only, ordered view of the slot bodies the shell
// has no seat for yet. RegisterSlots already routes `sidebar.*`,
// `conversation.*`, `tool.*` and `root` into the runtime's ordered catalogs;
// this interface is how the shell will read them once it draws those seats.
// Nothing renders them in this release.
type nativeSlotSource interface {
	Sidebar() []nativeplugin.SlotContribution
	Conversation() []nativeplugin.SlotContribution
	Tool() []nativeplugin.SlotContribution
	Root() []nativeplugin.SlotContribution
	Domain(domain string) []nativeplugin.SlotContribution
}

// nativeSlotCatalogs implements nativeSlotSource over the runtime catalogs.
type nativeSlotCatalogs struct{}

func (nativeSlotCatalogs) Sidebar() []nativeplugin.SlotContribution {
	return nativeplugin.SidebarContributions()
}

func (nativeSlotCatalogs) Conversation() []nativeplugin.SlotContribution {
	return nativeplugin.ConversationContributions()
}

func (nativeSlotCatalogs) Tool() []nativeplugin.SlotContribution {
	return nativeplugin.ToolContributions()
}

func (nativeSlotCatalogs) Root() []nativeplugin.SlotContribution {
	return nativeplugin.RootContributions()
}

func (nativeSlotCatalogs) Domain(domain string) []nativeplugin.SlotContribution {
	return nativeplugin.Contributions(domain)
}

// nativeSlots is the catalog the desktop hands out. It reads the runtime's
// catalogs on every call, so a plugin loaded after startup shows up without
// re-registering anything.
var nativeSlots nativeSlotSource = nativeSlotCatalogs{}

// NativeSlots returns the ordered slot bodies this release does not render.
func (a *desktop) NativeSlots() nativeSlotSource { return nativeSlots }

// nativeSlotCounts summarizes the catalogs for the plugin page.
func nativeSlotCounts() (sidebar, conversation, tool, root int) {
	return len(nativeplugin.SidebarContributions()), len(nativeplugin.ConversationContributions()),
		len(nativeplugin.ToolContributions()), len(nativeplugin.RootContributions())
}

// nativePluginOverlayRuntimes lists the loaded instances that contributed a
// `shell.overlay` seat. The Web shell renders that slot above the application
// (ui-slots `shell.overlay`); the native shell adopts the same seat here.
func (a *desktop) nativePluginOverlayRuntimes() []*nativeplugin.Runtime {
	state := &a.nativePlugins
	if len(state.Runtimes) == 0 {
		return nil
	}
	seats := make([]*nativeplugin.Runtime, 0, len(state.Runtimes))
	for _, runtime := range state.Runtimes {
		for _, name := range runtime.SlotNames() {
			if name == "shell.overlay" {
				seats = append(seats, runtime)
				break
			}
		}
	}
	return seats
}

// nativePluginOverlays draws every plugin's `shell.overlay` contribution in the
// shell's overlay layer, so a toast or dialog a plugin mounts sits above the
// page instead of being catalog-only.
func (a *desktop) nativePluginOverlays(c *ui.Context) {
	a.nativeCommandPopup(c)
	seats := a.nativePluginOverlayRuntimes()
	toastVisible := a.nativePlugins.Toast != nil
	if len(seats) == 0 && !toastVisible {
		return
	}
	ui.Overlay(c, func() {
		for _, runtime := range seats {
			runtime.RenderSlot(c, "shell.overlay", nil)
		}
		if toastVisible {
			ui.Column(c).Absolute().Right(16).Top(56).Width(320).Gap(8).Children(func() { a.nativeWorkspaceToast(c) })
		}
	})
}

// nativeTypertContexts is shared by every plugin Runtime in this desktop.
func (a *desktop) nativeTypertContexts() *nativeplugin.TypertContextRegistry {
	if a.nativePlugins.Contexts == nil {
		a.nativePlugins.Contexts = &nativeplugin.TypertContextRegistry{}
	}
	return a.nativePlugins.Contexts
}
