package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/egoist/mygo"
)

// One UI-thread owner for channel failures, update presentation and mandatory
// decisions. No product document supplies a package URL or installation authority.
type desktopUpdateContractState struct {
	channelLoaded         bool
	configurationError    string
	phase                 string
	percent               *float64
	failure               string
	technicalDetails      string
	detailsOpen           bool
	policy                desktopMandatoryPolicyState
	policyConfig          *desktopMandatoryPolicyConfig
	policyLoaded          bool
	policyConfigError     string
	policyConfigDraft     string
	policyConfigSource    string
	policyGeneration      uint64
	policyCancel          context.CancelFunc
	policyTimer           *time.Timer
	policyFailures        int
	disposed              bool
	confirmation          *desktopUpdateConfirmation
	confirmationRevision  uint64
	preparingConfirmation bool
	authorized            *desktopUpdateConfirmation
	deferred              bool
	restart               string
	navigation            desktopUpdateNavigation
}

type desktopUpdatePresentation struct {
	Phase              string   `json:"phase"`
	Version            string   `json:"version,omitempty"`
	Percent            *float64 `json:"percent,omitempty"`
	Failure            string   `json:"failure,omitempty"`
	ConfigurationError string   `json:"configurationError,omitempty"`
}

type desktopUpdateConfirmation struct {
	Version  string `json:"version"`
	Active   bool   `json:"active"`
	Revision uint64 `json:"revision"`
}

type desktopUpdateNavigation struct {
	Page string `json:"page,omitempty"`
	Copy string `json:"copy,omitempty"`
}

type desktopMandatoryPolicyState struct {
	Blocking bool   `json:"blocking"`
	Checking bool   `json:"checking"`
	Title    string `json:"title,omitempty"`
	Detail   string `json:"detail,omitempty"`
	Page     string `json:"page,omitempty"`
	Error    string `json:"error,omitempty"`
}

type desktopMandatoryUpdateView struct {
	Policy             desktopMandatoryPolicyState `json:"policy"`
	Update             desktopUpdatePresentation   `json:"update"`
	Error              string                      `json:"error,omitempty"`
	PolicyConfigSource string                      `json:"policyConfigSource,omitempty"`
	PolicyConfigError  string                      `json:"policyConfigError,omitempty"`
	Confirmation       *desktopUpdateConfirmation  `json:"confirmation,omitempty"`
	Deferred           bool                        `json:"deferred"`
	Restart            string                      `json:"restart,omitempty"`
	Navigation         desktopUpdateNavigation     `json:"navigation,omitempty"`
}

type desktopMandatoryPolicyConfig struct {
	Origin             string   `json:"origin"`
	AllowedPageOrigins []string `json:"allowedPageOrigins"`
	IntervalMS         int64    `json:"intervalMs"`
	TimeoutMS          int64    `json:"timeoutMs"`
	MaxBackoffMS       int64    `json:"maxBackoffMs"`
	Jitter             float64  `json:"jitter"`
}

func mergeClientPreferenceFields(path string, update []byte) ([]byte, error) {
	fields := map[string]json.RawMessage{}
	existing, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if err == nil && (json.Unmarshal(existing, &fields) != nil || fields == nil) {
		return nil, errors.New("本机偏好文件格式无效，未覆盖原文件")
	}
	var changes map[string]json.RawMessage
	if err := json.Unmarshal(update, &changes); err != nil {
		return nil, err
	}
	for key, value := range changes {
		fields[key] = value
	}
	return json.MarshalIndent(fields, "", "  ")
}

func (a *desktop) ensureUpdateChannelState() {
	s := &a.updateContract
	if s.channelLoaded {
		return
	}
	s.channelLoaded = true
	data, err := os.ReadFile(a.preferencesPath())
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	if err != nil {
		s.configurationError = "read"
		return
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(data, &fields) != nil || fields == nil {
		s.configurationError = "format"
		return
	}
	if raw, ok := fields["updateChannel"]; ok {
		var channel string
		if json.Unmarshal(raw, &channel) != nil || (channel != updateChannelStable && channel != updateChannelNightly) {
			s.configurationError = "channel"
			return
		}
		a.settings.updateChannel = channel
	}
}

func (a *desktop) updatePresentation() desktopUpdatePresentation {
	a.loadClientPreferences()
	a.ensureUpdateChannelState()
	s := &a.updateContract
	p := desktopUpdatePresentation{Phase: s.phase, Version: a.appUpdate.version, Percent: s.percent, Failure: s.failure, ConfigurationError: s.configurationError}
	if p.Version == "" {
		p.Version = a.settings.updateLatest
	}
	if s.configurationError != "" {
		p.Phase, p.Failure = "error", "configuration"
		return p
	}
	// Legacy runtime updater still owns its state; normalize it at this boundary.
	if p.Phase == "" {
		p.Phase = a.settings.updateStatus
		switch p.Phase {
		case "", "current", "latest":
			p.Phase = "idle"
		case "failed":
			p.Phase = "error"
		}
	}
	return p
}

func (a *desktop) updatePhase(phase string) {
	s := &a.updateContract
	s.phase, s.failure, s.technicalDetails = phase, "", ""
	if phase != "downloading" && phase != "verifying" {
		s.percent = nil
	}
	a.settings.updateStatus = phase
	if phase == "idle" {
		a.settings.updateStatus = ""
	}
}

type desktopUpdatePreparationError struct {
	kind string
	err  error
}

func (e *desktopUpdatePreparationError) Error() string { return e.kind }
func (e *desktopUpdatePreparationError) Unwrap() error { return e.err }
func updatePreparationError(kind string, err error) error {
	return &desktopUpdatePreparationError{kind, err}
}

func classifyDesktopUpdateFailure(operation string, err error) string {
	var preparation *desktopUpdatePreparationError
	if errors.As(err, &preparation) {
		return preparation.kind
	}
	if operation == "configuration" {
		return "configuration"
	}
	if operation == "download" {
		if errors.Is(err, os.ErrPermission) {
			return "download-permission"
		}
		var code syscall.Errno
		if errors.As(err, &code) {
			if runtime.GOOS == "windows" {
				switch uint32(code) {
				case 39, 112:
					return "download-space"
				case 5:
					return "download-permission"
				case 32, 33:
					return "download-busy"
				}
			} else {
				switch uint32(code) {
				case 28:
					return "download-space"
				case 16:
					return "download-busy"
				}
			}
		}
	}
	var network net.Error
	var request *url.Error
	if errors.As(err, &network) || errors.As(err, &request) || errors.Is(err, errAppUpdateDownloadIdle) || errors.Is(err, io.ErrUnexpectedEOF) {
		return operation + "-network"
	}
	return operation
}

func (a *desktop) failDesktopUpdate(operation string, err error) {
	s := &a.updateContract
	s.phase, s.failure = "error", classifyDesktopUpdateFailure(operation, err)
	// Only classifications/types are diagnostic. Never expose command output,
	// deployment URLs, local paths, response bodies or credentials from err.Error().
	s.technicalDetails = fmt.Sprintf("%s (%T)", s.failure, err)
	s.percent = nil
	a.settings.updateStatus = "failed"
}

func (a *desktop) updateDownloadProgress(written, total int64, verifying bool) {
	a.appUpdate.downloaded = written
	a.updatePhase("downloading")
	if verifying {
		a.updatePhase("verifying")
	}
	if total > 0 {
		percent := min(100.0, max(0.0, float64(written)*100/float64(total)))
		a.updateContract.percent = &percent
	} else {
		a.updateContract.percent = nil
	}
}

func resolveMandatoryPolicyConfig(data []byte, allowLoopback bool) (*desktopMandatoryPolicyConfig, error) {
	if len(data) == 0 {
		return nil, nil
	}
	config := desktopMandatoryPolicyConfig{IntervalMS: 600000, TimeoutMS: 15000, MaxBackoffMS: 3600000, Jitter: .2}
	if err := json.Unmarshal(data, &config); err != nil {
		return nil, errors.New("强制更新策略配置格式无效")
	}
	origin, err := url.Parse(config.Origin)
	if err != nil || origin.Host == "" || origin.User != nil || origin.RawQuery != "" || origin.Fragment != "" || (origin.Path != "" && origin.Path != "/") || (origin.Scheme != "https" && !(allowLoopback && origin.Scheme == "http" && origin.Hostname() == "127.0.0.1")) {
		return nil, errors.New("强制更新策略 origin 必须是受信任的 HTTPS 来源")
	}
	if len(config.AllowedPageOrigins) == 0 {
		return nil, errors.New("强制更新策略缺少 allowedPageOrigins")
	}
	for _, raw := range config.AllowedPageOrigins {
		u, e := url.Parse(raw)
		if e != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
			return nil, errors.New("强制更新页面必须配置精确 HTTPS 来源")
		}
	}
	for _, value := range []int64{config.IntervalMS, config.TimeoutMS, config.MaxBackoffMS} {
		if value < 1000 || value > 86400000 {
			return nil, errors.New("强制更新策略时长必须在1000至86400000毫秒之间")
		}
	}
	if config.MaxBackoffMS < config.IntervalMS || config.Jitter < 0 || config.Jitter > 1 {
		return nil, errors.New("强制更新策略退避或抖动无效")
	}
	config.Origin = strings.TrimSuffix(config.Origin, "/")
	return &config, nil
}

func mandatoryPolicyPage(raw string, allowed []string) string {
	if len(raw) > 2048 {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Host == "" {
		return ""
	}
	for _, origin := range allowed {
		if strings.TrimSuffix(origin, "/") == u.Scheme+"://"+u.Host {
			return u.String()
		}
	}
	return ""
}

func fetchMandatoryPolicy(ctx context.Context, config desktopMandatoryPolicyConfig, headers map[string]string, scenario string) (desktopMandatoryPolicyState, error) {
	endpoint, err := url.Parse(config.Origin + "/api/v0/check_client_update")
	if err != nil {
		return desktopMandatoryPolicyState{}, err
	}
	query := endpoint.Query()
	query.Set("scenario", scenario)
	endpoint.RawQuery = query.Encode()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return desktopMandatoryPolicyState{}, err
	}
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	// Dedicated anonymous transport: no inherited cookie jar or deployment auth,
	// no redirect to an unrelated origin, and a hard limit on policy body size.
	client := &http.Client{Timeout: time.Duration(config.TimeoutMS) * time.Millisecond, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(request)
	if err != nil {
		return desktopMandatoryPolicyState{}, err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, 1<<20+1))
	if err != nil || len(body) > 1<<20 {
		return desktopMandatoryPolicyState{}, errors.New("invalid mandatory policy response")
	}
	var envelope struct {
		Code *int `json:"code"`
		Data struct {
			ShowContent struct {
				Title  string `json:"title"`
				Detail string `json:"detail"`
			} `json:"show_content"`
			Page         string          `json:"desktop_app_link"`
			BusinessCode *int            `json:"biz_code"`
			BusinessData json.RawMessage `json:"biz_data"`
		} `json:"data"`
	}
	if json.Unmarshal(body, &envelope) != nil || envelope.Code == nil {
		return desktopMandatoryPolicyState{}, errors.New("invalid mandatory policy response")
	}
	if *envelope.Code == 40005 {
		state := desktopMandatoryPolicyState{Blocking: true, Page: mandatoryPolicyPage(envelope.Data.Page, config.AllowedPageOrigins)}
		if len(envelope.Data.ShowContent.Title) <= 256 {
			state.Title = envelope.Data.ShowContent.Title
		}
		if len(envelope.Data.ShowContent.Detail) <= 16384 {
			state.Detail = envelope.Data.ShowContent.Detail
		}
		return state, nil
	}
	if response.StatusCode >= 200 && response.StatusCode < 300 && *envelope.Code == 0 && envelope.Data.BusinessCode != nil && *envelope.Data.BusinessCode == 0 && string(envelope.Data.BusinessData) == "null" {
		return desktopMandatoryPolicyState{}, nil
	}
	return desktopMandatoryPolicyState{}, errors.New("mandatory policy response contains no valid decision")
}

func (a *desktop) loadMandatoryPolicyConfig() {
	s := &a.updateContract
	if s.policyLoaded {
		return
	}
	s.policyLoaded = true
	// The optional setting lives next to the app's other local preferences.
	// An explicit deployment override is visible in General, never silently used.
	raw := []byte(strings.TrimSpace(os.Getenv("DSH_MYGO_MANDATORY_UPDATE_POLICY")))
	if len(raw) > 0 {
		s.policyConfigSource = "environment"
	} else if data, err := os.ReadFile(a.preferencesPath()); err == nil {
		var prefs map[string]json.RawMessage
		if json.Unmarshal(data, &prefs) == nil {
			raw = prefs["mandatoryUpdatePolicy"]
			if len(raw) > 0 {
				s.policyConfigSource = "preferences"
			}
		}
	}
	s.policyConfigDraft = string(raw)
	config, err := resolveMandatoryPolicyConfig(raw, false)
	if err != nil {
		s.policyConfigError = err.Error()
		return
	}
	s.policyConfig = config
}

func (a *desktop) applyMandatoryPolicy(state desktopMandatoryPolicyState, err error) {
	s := &a.updateContract
	if s.disposed {
		return
	}
	if err != nil {
		s.policy.Checking = false
		s.policy.Error = "unavailable"
		return
	}
	s.policy = state
	if !state.Blocking {
		s.confirmation = nil
		s.authorized = nil
		s.deferred = false
		s.restart = ""
		s.navigation = desktopUpdateNavigation{}
	}
	if state.Blocking {
		a.appUpdate.show = true
	}
}

func (a *desktop) refreshMandatoryUpdatePolicy(scenario string) {
	a.loadMandatoryPolicyConfig()
	s := &a.updateContract
	if s.disposed || s.policyConfig == nil || s.policy.Checking || a.updateChannel() == "" {
		return
	}
	if s.policyTimer != nil {
		s.policyTimer.Stop()
	}
	config := *s.policyConfig
	s.policy.Checking = true
	s.policyGeneration++
	generation := s.policyGeneration
	ctx, cancel := context.WithTimeout(a.appContext(), time.Duration(config.TimeoutMS)*time.Millisecond)
	s.policyCancel = cancel
	platform := "desktop-win"
	if runtime.GOOS == "darwin" {
		platform = "desktop-mac"
	}
	locale := "en_US"
	if strings.HasPrefix(a.nativeLocale(), "zh") {
		locale = "zh_CN"
	}
	_, offset := time.Now().Zone()
	headers := map[string]string{"x-client-bundle-id": "", "x-client-platform": platform, "x-client-locale": locale, "x-client-version": appVersion, "x-client-timezone-offset": fmt.Sprint(offset), "x-client-arch": runtime.GOARCH, "x-client-update-channel": a.updateChannel(), "x-client-bundled-dsh-version": a.runtimeVersion()}
	if runtime.GOARCH == "amd64" {
		headers["x-client-arch"] = "x64"
	}
	go func() {
		defer cancel()
		state, err := fetchMandatoryPolicy(ctx, config, headers, scenario)
		if a.window == nil {
			return
		}
		a.window.Update(func() {
			if s.disposed || s.policyGeneration != generation || a.appContext().Err() != nil {
				return
			}
			s.policyCancel = nil
			a.applyMandatoryPolicy(state, err)
			if err != nil {
				s.policyFailures++
			} else {
				s.policyFailures = 0
			}
			delay := time.Duration(config.IntervalMS) * time.Millisecond
			for i := 0; i < min(s.policyFailures, 20); i++ {
				delay = min(delay*2, time.Duration(config.MaxBackoffMS)*time.Millisecond)
			}
			s.policyTimer = time.AfterFunc(delay, func() {
				if a.window != nil && a.appContext().Err() == nil {
					a.window.Update(func() { a.refreshMandatoryUpdatePolicy("periodic") })
				}
			})
		})
	}()
}

func (a *desktop) disposeUpdateContract() {
	s := &a.updateContract
	s.disposed = true
	s.policyGeneration++
	if s.policyTimer != nil {
		s.policyTimer.Stop()
	}
	if s.policyCancel != nil {
		s.policyCancel()
	}
	s.confirmation = nil
	s.authorized = nil
}

func (a *desktop) mandatoryUpdateView() desktopMandatoryUpdateView {
	s := &a.updateContract
	policy := s.policy
	if a.appUpdate.mandatory {
		policy.Blocking = true
		if policy.Detail == "" {
			policy.Detail = a.appUpdate.message
		}
	}
	var confirmation *desktopUpdateConfirmation
	if s.confirmation != nil {
		value := *s.confirmation
		confirmation = &value
	}
	return desktopMandatoryUpdateView{
		Policy:             policy,
		Update:             a.updatePresentation(),
		Error:              a.appUpdate.error,
		PolicyConfigSource: s.policyConfigSource,
		PolicyConfigError:  s.policyConfigError,
		Confirmation:       confirmation,
		Deferred:           s.deferred,
		Restart:            s.restart,
		Navigation:         s.navigation,
	}
}

func (a *desktop) setMandatoryUpdateConfirmation(version string, active bool) {
	s := &a.updateContract
	s.confirmationRevision++
	s.confirmation = &desktopUpdateConfirmation{version, active, s.confirmationRevision}
	s.preparingConfirmation = false
}

func (a *desktop) beginMandatoryUpdateConfirmation() error {
	s := &a.updateContract
	if s.preparingConfirmation || a.appUpdate.installing {
		return errors.New("正在检查更新任务")
	}
	if !a.appUpdate.ready || a.pendingAppUpdate == nil || a.appUpdate.version != a.pendingAppUpdate.Version {
		return errors.New("更新尚未准备就绪")
	}
	if a.window == nil {
		return errors.New("更新窗口不可用")
	}
	s.preparingConfirmation = true
	version := a.pendingAppUpdate.Version
	hosts, local := a.quitHosts(), a.activeTasksNow()
	go func() {
		state, err := inspectQuitHosts(hosts, quitInspectionDeadline)
		a.window.Update(func() {
			s.preparingConfirmation = false
			if s.disposed || !a.mandatoryUpdateView().Policy.Blocking || a.pendingAppUpdate == nil || a.pendingAppUpdate.Version != version {
				return
			}
			if err != nil {
				a.failDesktopUpdate("install", updatePreparationError("tasks-unavailable", err))
				a.appUpdate.error = nativeDesktopText(a.nativeLocale(), "updateTasksUnavailable")
				return
			}
			a.setMandatoryUpdateConfirmation(version, state.ActiveTasks || local)
		})
	}()
	return nil
}

func performMandatoryNavigation(action, raw string, allowed []string, open, copyText func(string) error) (desktopUpdateNavigation, error) {
	target := mandatoryPolicyPage(raw, allowed)
	if target == "" {
		return desktopUpdateNavigation{}, errors.New("强制更新页面未配置或来源不受信任")
	}
	navigation := desktopUpdateNavigation{Page: "requested"}
	if action == "page" {
		if err := open(target); err != nil {
			navigation.Page = "failed"
			return navigation, errors.New("无法打开更新页面，可尝试复制链接")
		}
		return navigation, nil
	}
	if action != "copy" {
		return desktopUpdateNavigation{}, errors.New("无效的更新导航动作")
	}
	if err := copyText(target); err != nil {
		navigation.Copy = "failed"
		return navigation, errors.New("无法复制更新页面链接")
	}
	navigation.Copy = "copied"
	return navigation, nil
}

func writeMandatoryUpdateClipboard(value string) error {
	if !mygo.App.IsReady() {
		return errors.New("系统剪贴板不可用")
	}
	mygo.Clipboard.WriteText(value)
	return nil
}
func (a *desktop) mandatoryUpdateAction(action, version string, revision uint64) error {
	s := &a.updateContract
	if !a.mandatoryUpdateView().Policy.Blocking {
		return errors.New("当前没有强制更新决定")
	}
	switch action {
	case "refresh":
		a.refreshMandatoryUpdatePolicy("manual")
		a.checkAppUpdate(true)
		return nil
	case "page", "copy":
		if s.policyConfig == nil {
			return errors.New("强制更新页面来源未配置")
		}
		navigation, err := performMandatoryNavigation(action, s.policy.Page, s.policyConfig.AllowedPageOrigins, openExternalURL, writeMandatoryUpdateClipboard)
		s.navigation = navigation
		return err
	case "download":
		if a.pendingAppUpdate == nil || version == "" || version != a.pendingAppUpdate.Version {
			return errors.New("更新版本已变化，请重新检查")
		}
		if a.updateBusy() {
			return errors.New("更新正忙")
		}
		s.confirmation = nil
		s.authorized = nil
		s.deferred = false
		a.startAppUpdateDownload()
		return nil
	case "install", "later":
		if version == "" || a.pendingAppUpdate == nil || version != a.pendingAppUpdate.Version {
			return errors.New("更新版本已变化，请重新确认")
		}
		if s.confirmation == nil {
			if action == "later" {
				return errors.New("当前没有可延期的任务确认")
			}
			return a.beginMandatoryUpdateConfirmation()
		}
		confirmation := s.confirmation
		if confirmation.Version != version || confirmation.Revision != revision {
			return errors.New("更新确认已过期")
		}
		if action == "later" {
			if !confirmation.Active {
				return errors.New("当前没有可延期的活动任务")
			}
			s.confirmation = nil
			s.deferred = true
			return nil
		}
		if !a.appUpdate.ready || a.appUpdate.staged == "" {
			return errors.New("更新尚未准备就绪")
		}
		approved := *confirmation
		s.confirmation = nil
		s.authorized = &approved
		s.deferred = false
		a.installAppUpdateAndRestart()
		return nil
	default:
		return errors.New("无效的强制更新动作")
	}
}
