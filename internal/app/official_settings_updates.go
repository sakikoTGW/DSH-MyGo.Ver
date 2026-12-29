package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
)

// appVersion is the application version; release builds inject it with
// -ldflags "-X dsh-mygo/internal/app.appVersion=<version>".
var appVersion = "dev"

const (
	updateChannelStable  = "stable"
	updateChannelNightly = "nightly"
)

// defaultUpdateChannel is the channel a build prefers before the user picks
// one. Stable is the default; a nightly build injects "nightly" so its update
// button follows the prerelease feed without asking the user to switch first.
var defaultUpdateChannel = updateChannelStable

var runtimeVersionCache struct {
	sync.Mutex
	dir, version string
}

// runtimeVersion reports the bundled DSH runtime version from its manifest.
func (a *desktop) runtimeVersion() string {
	runtimeVersionCache.Lock()
	defer runtimeVersionCache.Unlock()
	if runtimeVersionCache.dir == a.runtimeDir {
		return runtimeVersionCache.version
	}
	version := ""
	for _, path := range []string{filepath.Join(a.runtimeDir, "node_modules", "@deepseek-ai", "dsh", "package.json"), filepath.Join(a.runtimeDir, "package.json")} {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var manifest struct {
			Version string `json:"version"`
		}
		if json.Unmarshal(data, &manifest) == nil && manifest.Version != "" {
			version = manifest.Version
			break
		}
	}
	runtimeVersionCache.dir, runtimeVersionCache.version = a.runtimeDir, version
	return version
}

func (a *desktop) updateChannel() string {
	a.loadClientPreferences()
	a.ensureUpdateChannelState()
	if a.updateContract.configurationError != "" {
		return ""
	}
	switch a.settings.updateChannel {
	case updateChannelNightly:
		return updateChannelNightly
	case updateChannelStable:
		return updateChannelStable
	}
	if defaultUpdateChannel == updateChannelNightly {
		return updateChannelNightly
	}
	return updateChannelStable
}

func (a *desktop) updateBusy() bool {
	return a.appUpdate.downloading || a.appUpdate.installing ||
		a.settings.updateStatus == "downloading" || a.settings.updateStatus == "installing"
}

func (a *desktop) setUpdateChannel(channel string) error {
	if a.updateBusy() {
		return fmt.Errorf("更新进行中，暂时无法切换渠道")
	}
	if channel != updateChannelStable && channel != updateChannelNightly {
		return fmt.Errorf("无效的更新渠道")
	}
	a.loadClientPreferences()
	a.ensureUpdateChannelState()
	if a.settings.updateChannel == channel && a.updateContract.configurationError == "" {
		return nil
	}
	if err := a.saveClientPreferencesWithUpdateChannel(channel); err != nil {
		return err
	}
	a.settings.updateChannel = channel
	a.updateContract.configurationError = ""
	a.updateContract.channelLoaded = true
	a.updatePhase("idle")
	a.updateContract.confirmation, a.updateContract.authorized = nil, nil
	if a.updateContract.policyCancel != nil {
		a.updateContract.policyCancel()
		a.updateContract.policyCancel = nil
	}
	a.updateContract.policyGeneration++
	a.updateContract.policy.Checking = false
	a.settings.updateStatus, a.settings.updateLatest, a.settings.updateError = "", "", ""
	a.appUpdate.checkGeneration++
	a.appUpdate.checking, a.appUpdate.ready, a.appUpdate.show, a.appUpdate.mandatory = false, false, false, false
	a.appUpdate.staged, a.appUpdate.error = "", ""
	a.pendingAppUpdate = nil
	if a.appUpdateURL() != "" {
		a.checkAppUpdate(false)
	}
	return nil
}

// checkForUpdate resolves the runtime version published on the selected
// channel; the desktop shell installs runtime updates itself, so this only
// reports the available version.
func (a *desktop) checkForUpdate() {
	if a.updateChannel() == "" {
		a.failDesktopUpdate("configuration", fmt.Errorf("更新渠道配置无效"))
		return
	}
	if a.updateBusy() {
		return
	}
	if a.appUpdateURL() != "" {
		a.checkAppUpdate(true)
		return
	}
	if a.settings.updateStatus == "checking" {
		return
	}
	a.settings.updateStatus, a.settings.updateLatest, a.settings.updateError = "checking", "", ""
	if a.window != nil {
		a.window.Update(func() {})
	}
	channel := a.updateChannel()
	generation := a.appUpdate.checkGeneration
	go func() {
		latest, err := fetchPublishedRuntimeVersion(channel)
		if a.window == nil {
			return
		}
		a.window.Update(func() { a.completeRuntimeUpdateCheck(generation, latest, err) })
	}()
}

func (a *desktop) completeRuntimeUpdateCheck(generation uint64, latest string, err error) {
	if a.appUpdate.checkGeneration != generation {
		return
	}
	if err == nil {
		err = validatePublishedRuntimeVersion(latest)
	}
	current := a.runtimeVersion()
	if err == nil && validatePublishedRuntimeVersion(current) != nil {
		err = errors.New("无法确定当前 DSH 内核版本")
	}
	if err != nil {
		a.settings.updateStatus = "failed"
		a.settings.updateLatest = ""
		a.settings.updateError = err.Error()
		return
	}
	a.settings.updateLatest, a.settings.updateError = latest, ""
	if compareAppVersions(latest, current) > 0 {
		a.settings.updateStatus = "available"
		return
	}
	a.settings.updateStatus = "latest"
}

// fetchPublishedRuntimeVersion reads the dist-tag matching the update channel.
func fetchPublishedRuntimeVersion(channel string) (string, error) {
	tag := "latest"
	if channel == updateChannelNightly {
		tag = "next"
	}
	client := &http.Client{Timeout: 8 * time.Second}
	response, err := client.Get("https://registry.npmmirror.com/@deepseek-ai/dsh/" + tag)
	if err != nil {
		return "", fmt.Errorf("检查更新失败，请检查网络连接后重试。")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("检查更新失败，请稍后重试。")
	}
	version, err := decodePublishedRuntimeVersion(response.Body)
	if err != nil {
		return "", fmt.Errorf("检查更新失败，请稍后重试。")
	}
	return version, nil
}

func decodePublishedRuntimeVersion(body io.Reader) (string, error) {
	var published struct {
		Version string `json:"version"`
	}
	if err := json.NewDecoder(body).Decode(&published); err != nil {
		return "", fmt.Errorf("invalid runtime version response: %w", err)
	}
	if err := validatePublishedRuntimeVersion(published.Version); err != nil {
		return "", err
	}
	return published.Version, nil
}

// Only compare concrete npm versions. A dist-tag or a range cannot tell us
// whether installing it would actually upgrade this runtime.
const (
	runtimeNumber = `(?:0|[1-9][0-9]*)`
	runtimePreID  = `(?:` + runtimeNumber + `|[0-9]*[A-Za-z-][0-9A-Za-z-]*)`
)

var runtimeSemver = regexp.MustCompile(`^` + runtimeNumber + `\.` + runtimeNumber + `\.` + runtimeNumber +
	`(?:-` + runtimePreID + `(?:\.` + runtimePreID + `)*)?(?:\+[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?$`)

func validatePublishedRuntimeVersion(version string) error {
	if !runtimeSemver.MatchString(version) {
		return fmt.Errorf("invalid runtime version")
	}
	return nil
}

// settingsDesktopRows renders the desktop-owned General rows: update channel,
// current version with its update action, and the developer tools toggle.
func (a *desktop) settingsDesktopRows(c *ui.Context) {
	a.settingsChannelRow(c)
	a.settingsVersionRow(c)
	a.settingsMandatoryPolicyRow(c)
}

func (a *desktop) settingsMandatoryPolicyRow(c *ui.Context) {
	a.loadMandatoryPolicyConfig()
	source := officialText(c, "未配置")
	switch a.updateContract.policyConfigSource {
	case "preferences":
		source = officialText(c, "本机偏好")
	case "environment":
		source = officialText(c, "环境变量覆盖")
	}
	description := officialText(c, "可在 client-preferences.json 的 mandatoryUpdatePolicy 字段配置强制更新策略。来源：") + source
	if a.updateContract.policyConfigError != "" {
		description = officialText(c, "强制更新策略配置无效：") + a.updateContract.policyConfigError
	}
	settingsDesktopRow(c, "general-mandatory-update-policy", officialText(c, "强制更新策略"), description, func() {
		button := ui.Button(c, officialText(c, "打开策略配置")).Height(36).MinWidth(120)
		if button.Clicked() {
			a.openMandatoryPolicyConfiguration()
		}
	})
}

func (a *desktop) openMandatoryPolicyConfiguration() {
	path := a.preferencesPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		a.settings.error = "无法打开策略配置：" + err.Error()
		return
	}
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		if err := writeStateFile(path, []byte("{}\n"), 0o600); err != nil {
			a.settings.error = "无法保存策略配置：" + err.Error()
			return
		}
	} else if err != nil {
		a.settings.error = "无法读取策略配置：" + err.Error()
		return
	}
	if err := openExternalPath(path); err != nil {
		a.settings.error = "无法打开策略配置：" + err.Error()
	}
}

// settingsDesktopRow is the shared PreferenceRow frame: a 14/22 title, a 12/18
// description, 16px vertical padding and a trailing control. The 48px gutter on
// the text column and the 8px row gap are PreferenceRow.module.css:5-19; the
// bottom rule is 0.5px, so stacked rows retain the official vertical rhythm.
func settingsDesktopRow(c *ui.Context, key, title, description string, control func()) {
	ui.Row(c.Key(key)).FillWidth().Padding(16, 0).Gap(8).AlignItems(ui.Center).
		BorderWidth(0, 0, .5, 0).BorderColor(c.Theme().Border).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(4).Padding(0, 48, 0, 0).Children(func() {
			appText(c, title).FontSize(14).FixedLineHeight(22).FillWidth()
			if description != "" {
				small(c, description).FontSize(12).FixedLineHeight(18).FillWidth()
			}
		})
		if control != nil {
			control()
		}
	})
}

func (a *desktop) settingsChannelRow(c *ui.Context) {
	selected := officialText(c, "正式版")
	if a.updateChannel() == updateChannelNightly {
		selected = officialText(c, "开发版")
	}
	settingsDesktopRow(c, "general-update-channel", officialText(c, "更新渠道"),
		officialText(c, "正式版适合日常使用；开发版可提前体验新功能，但可能不稳定。"), func() {
			labels := []string{officialText(c, "正式版"), officialText(c, "开发版")}
			selector := ui.Select(c, &selected, labels).Label(officialText(c, "更新渠道")).MinWidth(90).Height(36).Shrink(0).
				Padding(0, 14).Radius(12).BorderWidth(0).Background(surfaceSelector(c.Theme().Dark)).
				Disabled(a.updateBusy())
			if selector.Changed() {
				channel := updateChannelStable
				if selected == labels[1] {
					channel = updateChannelNightly
				}
				if err := a.setUpdateChannel(channel); err != nil {
					a.settings.error = err.Error()
					a.settings.notice = ""
				} else {
					a.settings.notice = officialText(c, "更新渠道已切换")
				}
			}
		})
}

// settingsVersionRow mirrors ui-settings-general CurrentVersionRow (order 100):
// one plain 「当前版本：{version}」 line with 16px vertical padding and no
// separator; the update state lives in the settings header indicator instead
// (DesktopUpdateIndicator.tsx:62-87), so this row carries no action.
func (a *desktop) settingsVersionRow(c *ui.Context) {
	version := appVersion
	if version == "" {
		version = "dev"
	}
	label := "MyGo " + version
	if runtime := a.runtimeVersion(); runtime != "" {
		label += " · DSH " + runtime
	}
	label = strings.ReplaceAll(officialText(c, "当前版本：{version}"), "{version}", label)
	ui.Row(c.Key("general-current-version")).FillWidth().Padding(16, 0).AlignItems(ui.Center).Children(func() {
		appText(c, label).FontSize(14).FixedLineHeight(22).TextColor(c.Theme().Text).FillWidth()
	})
}

// settingsHeaderUpdateIndicator renders the desktop update control beside the
// settings close button, only while an update state needs attention
// (DesktopUpdateIndicator.tsx:70 hides it for idle). Geometry follows
// DesktopUpdateIndicator.module.css: 28px high, 14px icon column, 4px gap,
// 0 8 padding, small radius, brand-tinted edge and fill, 12/18 weight 500 copy.
func (a *desktop) settingsHeaderUpdateIndicator(c *ui.Context) {
	status := a.settings.updateStatus
	if status == "" {
		return
	}
	label := officialText(c, "检查更新")
	switch status {
	case "checking":
		label = officialText(c, "正在检查更新…")
	case "downloading":
		label = officialText(c, "正在下载更新…")
	case "installing":
		label = officialText(c, "正在安装更新…")
	case "available":
		label = officialText(c, "新版本") + " " + a.settings.updateLatest
	case "ready":
		label = officialText(c, "重启应用")
	case "failed":
		label = officialText(c, "重试")
	case "latest", "current":
		label = localizedText(c, "已是最新版本", "Up to date")
	}
	brand := c.Theme().Accent
	button := ui.ButtonBase(c).Row().Height(28).Padding(0, 8).Gap(4).Radius(8).AlignItems(ui.Center).
		Label(label).Tooltip(label).Cursor(ui.CursorPointer).
		Background(brand.Alpha(0.08)).Border(1, brand.Alpha(0.2))
	button.Children(func() {
		if icon := officialIcon("refresh-outline-regular"); icon != nil {
			ui.Image(c, icon).Size(14, 14).Fit(ui.Contain).TextColor(brand)
		}
		appText(c, label).FontSize(12).FontWeight(500).FixedLineHeight(18).TextColor(brand)
	})
	if button.Clicked() {
		switch status {
		case "available":
			switch {
			case a.pendingAppUpdate != nil:
				a.appUpdate.show = true
				a.startAppUpdateDownload()
			case a.appUpdateURL() != "":
				a.checkAppUpdate(true)
			default:
				a.installRuntimeUpdate()
			}
		case "ready":
			if a.appUpdate.ready {
				a.installAppUpdateAndRestart()
			} else {
				a.restartWithPendingRuntime()
			}
		default:
			a.checkForUpdate()
		}
	}
}

func (a *desktop) settingsDeveloperToolsRow(c *ui.Context) {
	on := a.settings.developerTools
	settingsDesktopRow(c, "general-developer-tools", officialText(c, "开发者工具"),
		officialText(c, "显示状态目录与日志入口，便于排查问题。"), func() {
			toggle := ui.Switch(c, &on).Label(officialText(c, "开发者工具"))
			if toggle.Changed() {
				a.settings.developerTools = on
				if !a.trajectoryVisible() && a.activeTab == "trajectory" {
					a.activeTab, a.trajectoryFocus = "", ""
				}
				a.saveClientPreferences()
			}
		})
	if !a.settings.developerTools {
		return
	}
	settingsDesktopRow(c, "general-developer-paths", officialText(c, "开发者工具"), a.stateDir, func() {
		ui.Row(c).Gap(8).Children(func() {
			if ui.Button(c, officialText(c, "打开状态目录")).Height(36).Width(120).Clicked() {
				a.openLocalDirectory(a.stateDir)
			}
			if ui.Button(c, officialText(c, "打开日志")).Height(36).Width(100).Clicked() {
				a.openLocalDirectory(appLogDir(a.stateDir))
			}
		})
	})
}

// openLocalDirectory reveals a workspace-owned directory in the file manager.
func (a *desktop) openLocalDirectory(dir string) {
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		a.settings.error = "无法打开目录：" + err.Error()
		return
	}
	if err := openExternalPath(dir); err != nil {
		a.settings.error = "无法打开目录：" + err.Error()
	}
}
