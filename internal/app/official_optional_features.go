package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"dsh-mygo/internal/host/dsh"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const optionalLiveShareBundle = "@deepseek-ai/dsh-experimental-liveshare"
const optionalChatImportBundle = "@deepseek-ai/dsh-deepseek-chat-import"

type nativeOptionalFeaturesState struct {
	bundle              string
	generation          uint64
	busy, error, notice string
	loaded              bool
	ready               bool
	inSettings          bool
	owner               *dsh.Client
	call                func(*dsh.Client, string, string, []any, func(json.RawMessage, error))
	pickZip             func(func(string, error))
	openURL             func(string) error
	refreshSessions     func()
	live                optionalLiveShareState
	chatImport          optionalChatImportState
}
type optionalLiveShareState struct {
	relay, effectiveRelay, identity  string
	title, ttl, subjects, accessMode string
	write, fork                      bool
	shares                           []optionalShare
	selected                         string
	editTTL                          string
	editNever, editWrite, editFork   bool
	editExpiry                       bool
	storedPolicies                   []optionalPluginPolicy
	allPluginEndpoints               map[string]bool
	capabilities                     []optionalCapability
	selectedEndpoints                map[string]bool
	allPlugins                       bool
	audit                            []optionalAuditEvent
}
type optionalShare struct {
	ID                 string                 `json:"shareId"`
	SessionID          string                 `json:"sessionId"`
	SessionIDs         []string               `json:"sessionIds"`
	Title              string                 `json:"sessionTitle"`
	Link               string                 `json:"link"`
	CreatedAt          string                 `json:"createdAt"`
	ExpiresAt          string                 `json:"expiresAt"`
	AllowsFork         bool                   `json:"allowsFork"`
	SessionMode        string                 `json:"sessionMode"`
	ViewerPluginAccess string                 `json:"viewerPluginAccess"`
	ViewerPlugins      []optionalPluginPolicy `json:"viewerPlugins"`
	Online             bool                   `json:"online"`
}
type optionalPluginPolicy struct {
	Plugin    string   `json:"plugin"`
	Mode      string   `json:"mode"`
	Endpoints []string `json:"endpoints,omitempty"`
}
type optionalCapability struct {
	Plugin       string            `json:"plugin"`
	Package      string            `json:"package"`
	Endpoints    []string          `json:"endpoints"`
	Descriptions map[string]string `json:"descriptions"`
}
type optionalAuditEvent struct {
	ID        string          `json:"id"`
	Action    string          `json:"action"`
	CreatedAt string          `json:"createdAt"`
	Actor     string          `json:"actor"`
	Detail    json.RawMessage `json:"detail"`
}
type optionalChatImportState struct {
	filePath, id        string
	bytes, maxBytes     int64
	done, total         int
	pending, cancelling bool
	nextAt              time.Time
	outcome, progress   string
	accountSupported    bool
	confirm             *chatImportConfirmation
}
type chatImportConfirmation struct {
	project           string
	accountGeneration uint64
}

func optionalBundleName(name string) bool {
	return name == optionalLiveShareBundle || name == optionalChatImportBundle
}
func (a *desktop) optionalFeaturesEnabled(name string) bool {
	if name == optionalChatImportBundle && a.panel == "settings" {
		// In 0.3 the official Web profile mounts this row directly. A current
		// module graph takes precedence over an older plugin list snapshot.
		if a.client == nil {
			return false
		}
		if a.client.HasClientModule(name) {
			return true
		}
		if _, reported := a.client.ModuleRelease(); reported || len(a.client.ClientModules()) != 0 {
			return false
		}
		for _, entries := range [][]pluginEntry{a.plugins.Entries, a.plugins.Inventory.Entries} {
			for _, entry := range entries {
				if entry.ModuleName == name {
					return entry.Enabled && entry.FiberPhase == "active"
				}
			}
		}
		return false
	}
	b := a.plugins.bundle(name)
	return b != nil && b.Enabled
}
func (a *desktop) syncOptionalFeaturesPage() {
	s := &a.optionalFeatures
	if s.bundle != "" && !a.optionalCurrent(s.generation, s.bundle) {
		a.closeOptionalFeatures()
	}
}

// closeOptionalFeatures invalidates every callback before cancelling the owned import.
// A late importStart reply is separately cancelled by its original callback.
func (a *desktop) closeOptionalFeatures() {
	s := &a.optionalFeatures
	if s.bundle == "" && s.chatImport.id == "" && s.busy == "" {
		return
	}
	id, owner := s.chatImport.id, s.owner
	s.generation++
	s.bundle, s.busy = "", ""
	s.loaded, s.ready, s.owner = false, false, nil
	s.inSettings = false
	s.chatImport = optionalChatImportState{}
	s.live = optionalLiveShareState{ttl: "60"}
	if id != "" {
		a.optionalDispatchOwned(owner, "nativeOptional", "importCancel", []any{map[string]any{"importId": id}}, func(json.RawMessage, error) {})
	}
}
func (a *desktop) optionalDispatch(service, method string, args []any, done func(json.RawMessage, error)) {
	a.optionalDispatchOwned(a.optionalFeatures.owner, service, method, args, done)
}
func (a *desktop) optionalDispatchOwned(owner *dsh.Client, service, method string, args []any, done func(json.RawMessage, error)) {
	if call := a.optionalFeatures.call; call != nil {
		call(owner, service, method, args, done)
		return
	}
	if owner == nil {
		done(nil, errors.New("请先打开项目，等待 DSH 连接完成。"))
		return
	}
	a.runAdminRequest(owner, adminRequest{service, method, args, done})
}
func (a *desktop) optionalRefresh() {
	s := &a.optionalFeatures
	if s.busy != "" || !a.optionalFeaturesEnabled(s.bundle) {
		return
	}
	if a.client == nil {
		s.error = "请先打开项目，等待 DSH 连接完成。"
		return
	}
	s.owner = a.client
	generation, bundle := s.generation, s.bundle
	s.busy, s.error = "refresh", ""
	a.optionalDispatch("nativeOptional", "refresh", []any{}, func(raw json.RawMessage, err error) {
		if !a.optionalCurrent(generation, bundle) {
			return
		}
		s.busy = ""
		var result struct {
			Refreshed     bool              `json:"refreshed"`
			Warnings      []json.RawMessage `json:"warnings"`
			RestartReason string            `json:"restartReason"`
		}
		if err == nil {
			err = optionalDecode(raw, &result)
		}
		if err != nil {
			s.error = err.Error()
			return
		}
		if result.RestartReason != "" {
			s.error = result.RestartReason
			return
		}
		if !result.Refreshed {
			s.error = "当前项目服务尚未完成插件同步，请重试。"
			return
		}
		for _, warning := range result.Warnings {
			s.notice += optionalDetailText(warning) + "\n"
		}
		s.ready = true
		if bundle == optionalChatImportBundle {
			a.optionalImportLimits()
		}
	})
}
func optionalEnvelope(namespace, method string, args []any) []any {
	if args == nil {
		args = []any{}
	}
	return []any{map[string]any{"namespace": namespace, "method": method, "args": args}}
}
func (a *desktop) optionalCurrent(generation uint64, bundle string) bool {
	s := &a.optionalFeatures
	onPage := a.panel == "plugins" && a.plugins.Detail == bundle
	if s.inSettings {
		onPage = bundle == optionalChatImportBundle && a.panel == "settings" && a.settings.active == "general"
	}
	return s.generation == generation && s.bundle == bundle && s.owner == a.client && onPage && a.optionalFeaturesEnabled(bundle)
}
func (a *desktop) optionalInvoke(namespace, method string, args []any, done func(json.RawMessage)) {
	s := &a.optionalFeatures
	if s.busy != "" || !s.ready || !a.optionalCurrent(s.generation, s.bundle) {
		return
	}
	generation, bundle := s.generation, s.bundle
	s.busy, s.error, s.notice = method, "", ""
	a.optionalDispatch("remote", "invoke", optionalEnvelope(namespace, method, args), func(raw json.RawMessage, err error) {
		if !a.optionalCurrent(generation, bundle) {
			return
		}
		s.busy = ""
		if err != nil {
			s.error = err.Error()
			return
		}
		if err := optionalRemoteFailure(raw); err != nil {
			s.error = err.Error()
			return
		}
		if done != nil {
			done(raw)
		}
	})
}
func optionalRemoteFailure(raw json.RawMessage) error {
	var failure struct {
		Failed bool `json:"__dshRemoteFailure"`
		Error  struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(raw, &failure) == nil && failure.Failed {
		message := failure.Error.Message
		if message == "" {
			message = "Remote 调用失败"
		}
		if failure.Error.Code != "" {
			message += "（" + failure.Error.Code + "）"
		}
		return errors.New(message)
	}
	return nil
}
func optionalDecode(raw json.RawMessage, value any) error {
	if len(raw) == 0 {
		return errors.New("服务没有返回结果，请重试。")
	}
	if err := optionalRemoteFailure(raw); err != nil {
		return err
	}
	return json.Unmarshal(raw, value)
}
func (a *desktop) optionalBundleSection(c *ui.Context, b pluginBundle) {
	if !optionalBundleName(b.Name) {
		if a.optionalFeatures.bundle != "" {
			a.closeOptionalFeatures()
		}
		return
	}
	if !b.Enabled {
		if a.optionalFeatures.bundle != "" {
			a.closeOptionalFeatures()
		}
		small(c, "启用此插件后，可在这里使用原生操作。请使用上方的正常安装和启用入口。")
		return
	}
	if s := &a.optionalFeatures; s.bundle != b.Name || s.owner != a.client || s.inSettings {
		a.openOptionalFeatures(b.Name, false)
	}
	a.optionalFeatureControls(c)
}

func (a *desktop) openOptionalFeatures(name string, inSettings bool) {
	a.closeOptionalFeatures()
	s := &a.optionalFeatures
	s.bundle, s.owner, s.inSettings, s.error, s.notice = name, a.client, inSettings, "", ""
	if s.live.ttl == "" {
		s.live.ttl = "60"
	}
	a.optionalRefresh()
}

func (a *desktop) optionalFeatureControls(c *ui.Context) {
	s := &a.optionalFeatures
	ui.Column(c).FillWidth().Gap(16).Children(func() {
		if !s.ready {
			optionalHeading(c, "连接当前项目服务", "正在同步官方插件设置；完成后可使用分享与导入。")
			if ui.Button(c, "重试连接项目服务").Disabled(s.busy != "").Clicked() {
				a.optionalRefresh()
			}
		} else if s.bundle == optionalLiveShareBundle {
			a.optionalLiveShareSection(c)
		} else {
			a.optionalChatImportSection(c)
		}
		if s.busy != "" {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() { ui.Spinner(c).Size(14, 14); small(c, "正在处理…") })
		}
		if s.error != "" {
			appText(c, s.error).FontSize(13).FixedLineHeight(20).TextColor(c.Theme().Danger).FillWidth().Selectable()
		}
		if s.notice != "" {
			appText(c, s.notice).FontSize(13).FixedLineHeight(20).TextColor(c.Theme().Success).FillWidth().Selectable()
		}
	})
}
func optionalField(c *ui.Context, label string, value *string, placeholder string, disabled bool) {
	ui.Column(c).FillWidth().Gap(6).Children(func() {
		appText(c, label).FontSize(13).FixedLineHeight(20)
		ui.TextInput(c, value).Label(label).Placeholder(placeholder).Height(36).FillWidth().Disabled(disabled)
	})
}
func optionalSwitch(c *ui.Context, label string, value *bool, disabled bool) {
	ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
		appText(c, label).FontSize(13).FixedLineHeight(20).Grow(1).MinWidth(0)
		ui.Switch(c, value).Label(label).Disabled(disabled)
	})
}
func optionalHeading(c *ui.Context, title, detail string) {
	ui.Column(c).FillWidth().Gap(5).Children(func() {
		appText(c, title).FontSize(16).FontWeight(500).FixedLineHeight(24)
		if detail != "" {
			appText(c, detail).FontSize(13).FixedLineHeight(20).TextColor(c.Theme().TextMuted).FillWidth()
		}
	})
}
func (a *desktop) optionalLiveShareSection(c *ui.Context) {
	s, l := &a.optionalFeatures, &a.optionalFeatures.live
	busy := s.busy != ""
	optionalHeading(c, "LiveShare", "通过官方 LiveShare 服务发布当前会话。写入、分叉和插件权限需要明确选择。")
	optionalField(c, "LiveShare 服务地址", &l.relay, "https://…", busy)
	ui.Row(c).FillWidth().Wrap().Gap(8).Children(func() {
		if ui.Button(c, "保存服务地址").Disabled(busy || strings.TrimSpace(l.relay) == "").Clicked() {
			a.optionalSaveRelay(false)
		}
		if ui.Button(c, "清除服务地址").Disabled(busy || l.effectiveRelay == "").Clicked() {
			a.optionalSaveRelay(true)
		}
		if ui.Button(c, "读取服务地址").Disabled(busy).Clicked() {
			a.optionalReadRelay()
		}
		if ui.Button(c, "测试连接").Disabled(busy).Clicked() {
			a.optionalTestLive("testRelay")
		}
	})
	if l.effectiveRelay != "" {
		appText(c, "当前地址："+l.effectiveRelay).FontSize(12).TextColor(c.Theme().TextMuted).FillWidth().Selectable()
	}
	ui.Row(c).FillWidth().Wrap().Gap(8).Children(func() {
		if ui.Button(c, "在浏览器中登录所有者").Disabled(busy || l.effectiveRelay == "").Clicked() {
			a.optionalOwnerLogin()
		}
		if ui.Button(c, "刷新所有者身份").Disabled(busy).Clicked() {
			a.optionalReadIdentity()
		}
	})
	if l.identity != "" {
		appText(c, l.identity).FontSize(13).FixedLineHeight(20).FillWidth().Selectable()
	} else {
		small(c, "尚未读取所有者身份。登录会在系统浏览器中进行，完成后刷新身份。")
	}
	horizontalRule(c)
	optionalHeading(c, "发布当前会话", "当前会话："+a.sessionID)
	optionalField(c, "分享标题", &l.title, "留空时使用会话标识", busy)
	optionalField(c, "有效期（分钟）", &l.ttl, "例如 60；留空表示永不过期", busy)
	appText(c, "访问范围").FontSize(13)
	ui.Row(c).Wrap().Gap(8).Children(func() {
		if ui.Button(c, "持链接者").Disabled(busy).Clicked() {
			l.accessMode = "open"
		}
		if ui.Button(c, "仅指定身份").Disabled(busy).Clicked() {
			l.accessMode = "selected"
		}
	})
	if l.accessMode == "selected" {
		optionalField(c, "允许的身份 ID", &l.subjects, "多个 ID 用逗号分隔", busy)
	} else if l.accessMode == "open" {
		small(c, "已选择持链接者访问；请确认分享内容适合此范围。")
	} else {
		small(c, "请选择访问范围后再发布。")
	}
	optionalSwitch(c, "允许写入会话", &l.write, busy)
	optionalSwitch(c, "允许分叉会话", &l.fork, busy)
	ui.Row(c).Wrap().Gap(8).Children(func() {
		if ui.Button(c, "创建分享").Background(c.Theme().Accent).TextColor(c.Theme().AccentText).Disabled(busy || a.sessionID == "" || l.accessMode == "").Clicked() {
			a.optionalCreateShare()
		}
		if ui.Button(c, "测试发布权限").Disabled(busy || a.sessionID == "").Clicked() {
			a.optionalTestLive("testPublish")
		}
	})
	horizontalRule(c)
	ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
		appText(c, "已发布的分享").FontSize(16).FontWeight(500).Grow(1)
		if ui.Button(c, "刷新分享列表").Disabled(busy).Clicked() {
			a.optionalListShares()
		}
	})
	if !s.loaded {
		small(c, "点击刷新，读取这个 Host 已发布的分享。")
	} else if len(l.shares) == 0 {
		small(c, "还没有分享。选择一个会话后，可在上方创建。")
	}
	for _, share := range l.shares {
		share := share
		ui.Column(c).Key("optional-share/"+share.ID).FillWidth().Padding(12).Gap(6).Radius(10).Border(.5, c.Theme().Border).Children(func() {
			title := share.Title
			if title == "" {
				title = share.ID
			}
			appText(c, title).FontSize(14).FontWeight(500).FillWidth()
			access := "只读"
			if share.SessionMode == "write" {
				access = "可写"
			}
			expiry := "永不过期"
			if share.ExpiresAt != "" {
				expiry = share.ExpiresAt
			}
			small(c, access+" · "+expiry)
			appText(c, share.Link).FontSize(12).TextColor(c.Theme().TextMuted).FillWidth().Selectable()
			ui.Row(c).Wrap().Gap(8).Children(func() {
				if ui.Button(c, "管理 "+title).Disabled(busy).Clicked() {
					a.optionalSelectShare(share)
				}
				if ui.Button(c, "打开分享 "+title).Disabled(busy || share.Link == "").Clicked() {
					a.optionalOpenURL(share.Link)
				}
			})
		})
	}
	if l.selected != "" {
		a.optionalSelectedShare(c)
	}
}
func (a *desktop) optionalSaveRelay(clear bool) {
	var relay any = strings.TrimSpace(a.optionalFeatures.live.relay)
	if clear {
		relay = nil
	}
	a.optionalInvoke("liveshareShares", "setRelay", []any{map[string]any{"relayUrl": relay}}, a.optionalAcceptRelay)
}
func (a *desktop) optionalReadRelay() {
	a.optionalInvoke("liveshareShares", "relay", nil, a.optionalAcceptRelay)
}
func (a *desktop) optionalAcceptRelay(raw json.RawMessage) {
	var result struct {
		Effective string `json:"effective"`
		Override  string `json:"override"`
	}
	if err := optionalDecode(raw, &result); err != nil {
		a.optionalFeatures.error = err.Error()
		return
	}
	a.optionalFeatures.live.effectiveRelay = result.Effective
	a.optionalFeatures.live.relay = result.Override
	a.optionalFeatures.notice = "服务地址已读取。"
}
func (a *desktop) optionalReadIdentity() {
	a.optionalInvoke("liveshareShares", "identity", []any{map[string]any{}}, func(raw json.RawMessage) {
		var r struct {
			State       string `json:"state"`
			DisplayName string `json:"displayName"`
			SubjectID   string `json:"subjectId"`
			ExpiresAt   string `json:"expiresAt"`
		}
		if err := optionalDecode(raw, &r); err != nil {
			a.optionalFeatures.error = err.Error()
			return
		}
		states := map[string]string{"verified": "已验证", "unverified": "尚未登录", "expired": "登录已过期", "relay-unsupported": "服务不支持所有者认证"}
		text := states[r.State]
		if text == "" {
			text = r.State
		}
		if r.DisplayName != "" {
			text += " · " + r.DisplayName
		}
		if r.SubjectID != "" {
			text += "\n身份：" + r.SubjectID
		}
		if r.ExpiresAt != "" {
			text += "\n有效期：" + r.ExpiresAt
		}
		a.optionalFeatures.live.identity = text
	})
}
func (a *desktop) optionalOpenURL(target string) {
	open := a.optionalFeatures.openURL
	if open == nil {
		open = openExternalURL
	}
	if err := open(target); err != nil {
		a.optionalFeatures.error = err.Error()
	}
}
func (a *desktop) optionalOwnerLogin() {
	s := &a.optionalFeatures
	if s.busy != "" || !s.ready || s.bundle != optionalLiveShareBundle || !a.optionalFeaturesEnabled(optionalLiveShareBundle) {
		return
	}
	generation, bundle := s.generation, s.bundle
	s.busy, s.error = "ownerLoginPage", ""
	a.optionalDispatch("nativeOptional", "ownerLoginPage", []any{map[string]any{}}, func(raw json.RawMessage, err error) {
		if !a.optionalCurrent(generation, bundle) {
			return
		}
		s.busy = ""
		if err != nil {
			s.error = err.Error()
			return
		}
		var r struct {
			URL string `json:"url"`
		}
		if err = optionalDecode(raw, &r); err != nil {
			s.error = err.Error()
			return
		}
		if r.URL == "" {
			s.error = "登录服务没有返回地址。"
			return
		}
		a.optionalOpenURL(r.URL)
		s.notice = "已打开系统浏览器。完成登录后点击刷新所有者身份。"
	})
}
func (a *desktop) optionalTestLive(method string) {
	var args []any
	if method == "testPublish" {
		args = []any{map[string]any{"sessionId": a.sessionID}}
	}
	a.optionalInvoke("liveshareShares", method, args, func(raw json.RawMessage) {
		var r struct {
			OK       bool   `json:"ok"`
			Error    string `json:"error"`
			Blocking bool   `json:"blocking"`
		}
		if err := optionalDecode(raw, &r); err != nil {
			a.optionalFeatures.error = err.Error()
			return
		}
		if !r.OK {
			if r.Error == "" {
				r.Error = "检查未通过。"
			}
			a.optionalFeatures.error = r.Error
			return
		}
		a.optionalFeatures.notice = "检查通过。"
	})
}
func optionalTTL(text string) (any, error) {
	if strings.TrimSpace(text) == "" {
		return nil, nil
	}
	minutes, err := strconv.ParseFloat(strings.TrimSpace(text), 64)
	if err != nil || math.IsNaN(minutes) || math.IsInf(minutes, 0) || minutes <= 0 {
		return nil, errors.New("有效期必须是大于零的分钟数。")
	}
	return minutes, nil
}
func optionalSubjects(text string) []string {
	var out []string
	seen := map[string]bool{}
	for _, v := range strings.FieldsFunc(text, func(r rune) bool { return r == ',' || r == '\n' || r == '\r' }) {
		v = strings.TrimSpace(v)
		if v != "" && !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}
func (a *desktop) optionalCreateShare() {
	l := &a.optionalFeatures.live
	ttl, err := optionalTTL(l.ttl)
	if err != nil {
		a.optionalFeatures.error = err.Error()
		return
	}
	if l.accessMode != "open" && l.accessMode != "selected" {
		a.optionalFeatures.error = "请明确选择访问范围。"
		return
	}
	request := map[string]any{"sessionId": a.sessionID, "sessionTitle": strings.TrimSpace(l.title), "accessMode": l.accessMode, "allowsFork": l.fork, "sessionMode": "view"}
	if l.write {
		request["sessionMode"] = "write"
	}
	if ttl != nil {
		request["ttlMinutes"] = ttl
	}
	if l.accessMode == "selected" {
		subjects := optionalSubjects(l.subjects)
		if len(subjects) == 0 {
			a.optionalFeatures.error = "请填写允许访问的身份 ID。"
			return
		}
		request["allowedSubjectIds"] = subjects
	}
	a.optionalInvoke("liveshareShares", "create", []any{request}, func(raw json.RawMessage) {
		var r struct {
			Link string `json:"link"`
			ID   string `json:"shareId"`
		}
		if err := optionalDecode(raw, &r); err != nil {
			a.optionalFeatures.error = err.Error()
			return
		}
		a.optionalFeatures.notice = "分享已创建：" + r.Link
		a.optionalListShares()
	})
}
func (a *desktop) optionalListShares() {
	a.optionalInvoke("liveshareShares", "list", nil, func(raw json.RawMessage) {
		var r struct {
			Shares []optionalShare `json:"shares"`
		}
		if err := optionalDecode(raw, &r); err != nil {
			a.optionalFeatures.error = err.Error()
			return
		}
		a.optionalFeatures.live.shares = r.Shares
		a.optionalFeatures.loaded = true
	})
}
func (a *desktop) optionalSelectShare(share optionalShare) {
	l := &a.optionalFeatures.live
	l.selected = share.ID
	l.editWrite = share.SessionMode == "write"
	l.editFork = share.AllowsFork
	l.editNever = share.ExpiresAt == ""
	l.editExpiry = false
	l.editTTL = "60"
	l.audit = nil
	l.storedPolicies = nil
	l.allPlugins = share.ViewerPluginAccess == "all"
	l.selectedEndpoints = map[string]bool{}
	l.allPluginEndpoints = map[string]bool{}
	if share.ViewerPluginAccess == "custom" {
		l.storedPolicies = share.ViewerPlugins
		for _, policy := range share.ViewerPlugins {
			l.allPluginEndpoints[policy.Plugin] = policy.Mode == "all"
			for _, endpoint := range policy.Endpoints {
				if policy.Mode == "selected" {
					l.selectedEndpoints[policy.Plugin+"/"+endpoint] = true
				}
			}
		}
	}
	a.optionalReadCapabilities()
}
func (a *desktop) optionalSelectedShare(c *ui.Context) {
	s, l := &a.optionalFeatures, &a.optionalFeatures.live
	busy := s.busy != ""
	horizontalRule(c)
	optionalHeading(c, "管理选中的分享", l.selected)
	optionalSwitch(c, "允许写入", &l.editWrite, busy)
	optionalSwitch(c, "允许分叉", &l.editFork, busy)
	optionalSwitch(c, "修改有效期", &l.editExpiry, busy)
	if l.editExpiry {
		optionalSwitch(c, "永不过期", &l.editNever, busy)
		if !l.editNever {
			optionalField(c, "从现在起有效（分钟）", &l.editTTL, "60", busy)
		}
	} else {
		small(c, "保留当前到期时间。只修改读写或分叉权限不会延长分享。")
	}
	ui.Row(c).Wrap().Gap(8).Children(func() {
		if ui.Button(c, "保存分享权限").Disabled(busy).Clicked() {
			a.optionalUpdatePermissions()
		}
		if ui.Button(c, "添加当前会话").Disabled(busy || a.sessionID == "").Clicked() {
			a.optionalShareAction("addSessions", map[string]any{"shareId": l.selected, "sessionIds": []string{a.sessionID}})
		}
		if ui.Button(c, "读取审计记录").Disabled(busy).Clicked() {
			a.optionalReadAudit()
		}
		if ui.Button(c, "停止这个分享").TextColor(c.Theme().Danger).Disabled(busy).Clicked() {
			a.optionalShareAction("stop", map[string]any{"shareId": l.selected})
		}
	})
	optionalHeading(c, "查看者的插件访问", "默认不开启。只勾选确实需要开放的端点；这些操作可能访问数据或执行动作。")
	if ui.Button(c, "刷新可用能力").Disabled(busy).Clicked() {
		a.optionalReadCapabilities()
	}
	optionalSwitch(c, "开放全部当前及以后插件端点（高风险）", &l.allPlugins, busy)
	if len(l.capabilities) == 0 {
		small(c, "没有可提供的插件端点，或尚未读取。")
	}
	for _, capability := range l.capabilities {
		capability := capability
		ui.Column(c).FillWidth().Gap(5).Children(func() {
			appText(c, capability.Plugin).FontSize(13).FontWeight(500).FillWidth().Selectable()
			if capability.Package != "" {
				small(c, capability.Package)
			}
			all := l.allPluginEndpoints[capability.Plugin]
			if ui.Checkbox(c.Key("optional-plugin-all/"+capability.Plugin), &all, "开放此插件全部当前及以后端点（高风险）").Disabled(busy || l.allPlugins).Changed() {
				if l.allPluginEndpoints == nil {
					l.allPluginEndpoints = map[string]bool{}
				}
				l.allPluginEndpoints[capability.Plugin] = all
			}
			for _, endpoint := range capability.Endpoints {
				key := capability.Plugin + "/" + endpoint
				value := l.selectedEndpoints[key] || all || l.allPlugins
				if ui.Checkbox(c.Key("optional-endpoint/"+key), &value, endpoint).Disabled(busy || l.allPlugins || all).Changed() {
					if l.selectedEndpoints == nil {
						l.selectedEndpoints = map[string]bool{}
					}
					l.selectedEndpoints[key] = value
				}
				if description := capability.Descriptions[endpoint]; description != "" {
					appText(c, description).FontSize(12).FixedLineHeight(18).TextColor(c.Theme().TextMuted).FillWidth()
				}
			}
		})
	}
	for _, policy := range l.storedPolicies {
		offered := false
		for _, capability := range l.capabilities {
			if capability.Plugin == policy.Plugin {
				offered = true
				break
			}
		}
		if !offered {
			small(c, "保留暂未提供能力清单的插件权限："+policy.Plugin+" · "+policy.Mode)
		}
	}
	if ui.Button(c, "保存插件访问权限").Disabled(busy).Clicked() {
		a.optionalSaveCapabilities()
	}
	if len(l.audit) > 0 {
		optionalHeading(c, "审计记录", "来自 LiveShare 服务的只读记录")
		for _, event := range l.audit {
			appText(c, event.CreatedAt+" · "+event.Action+" · "+event.Actor).FontSize(12).FixedLineHeight(18).FillWidth().Selectable()
			if len(event.Detail) > 0 && string(event.Detail) != "null" {
				appText(c, optionalDetailText(event.Detail)).FontSize(12).FixedLineHeight(18).TextColor(c.Theme().TextMuted).FillWidth().Selectable()
			}
		}
	}
}
func optionalDetailText(raw json.RawMessage) string {
	var value any
	if json.Unmarshal(raw, &value) != nil {
		return string(raw)
	}
	if fields, ok := value.(map[string]any); ok {
		var lines []string
		for key, value := range fields {
			lines = append(lines, fmt.Sprint(key, ": ", value))
		}
		sort.Strings(lines)
		return strings.Join(lines, "\n")
	}
	return fmt.Sprint(value)
}
func (a *desktop) optionalUpdatePermissions() {
	l := &a.optionalFeatures.live
	var ttl any
	var err error
	if l.editExpiry && !l.editNever {
		ttl, err = optionalTTL(l.editTTL)
		if ttl == nil && err == nil {
			err = errors.New("请填写有效期，或选择永不过期。")
		}
	}
	if err != nil {
		a.optionalFeatures.error = err.Error()
		return
	}
	mode := "view"
	if l.editWrite {
		mode = "write"
	}
	request := map[string]any{"shareId": l.selected, "sessionMode": mode, "allowsFork": l.editFork}
	if l.editExpiry {
		request["ttlMinutes"] = ttl
	}
	a.optionalShareAction("updatePermissions", request)
}
func (a *desktop) optionalShareAction(method string, request map[string]any) {
	a.optionalInvoke("liveshareShares", method, []any{request}, func(json.RawMessage) {
		if method == "stop" {
			a.optionalFeatures.live.selected = ""
		}
		a.optionalFeatures.notice = "分享已更新。"
		a.optionalListShares()
	})
}
func (a *desktop) optionalReadCapabilities() {
	a.optionalInvoke("liveshareShares", "capabilities", nil, func(raw json.RawMessage) {
		var r struct {
			Capabilities []optionalCapability `json:"capabilities"`
		}
		if err := optionalDecode(raw, &r); err != nil {
			a.optionalFeatures.error = err.Error()
			return
		}
		a.optionalFeatures.live.capabilities = r.Capabilities
	})
}
func (a *desktop) optionalSaveCapabilities() {
	l := &a.optionalFeatures.live
	policies := []optionalPluginPolicy{}
	access := "custom"
	if l.allPlugins {
		access = "all"
	} else {
		offered := map[string]bool{}
		for _, capability := range l.capabilities {
			offered[capability.Plugin] = true
			policy := optionalPluginPolicy{Plugin: capability.Plugin, Mode: "selected"}
			if l.allPluginEndpoints[capability.Plugin] {
				policy.Mode = "all"
			} else {
				for _, endpoint := range capability.Endpoints {
					if l.selectedEndpoints[capability.Plugin+"/"+endpoint] {
						policy.Endpoints = append(policy.Endpoints, endpoint)
					}
				}
			}
			if policy.Mode == "all" || len(policy.Endpoints) > 0 {
				policies = append(policies, policy)
			}
		}
		for _, policy := range l.storedPolicies {
			if !offered[policy.Plugin] {
				policies = append(policies, policy)
			}
		}
		if len(policies) == 0 {
			access = "none"
		}
	}
	a.optionalShareAction("setCapabilities", map[string]any{"shareId": l.selected, "viewerPluginAccess": access, "viewerPlugins": policies})
}
func (a *desktop) optionalReadAudit() {
	l := &a.optionalFeatures.live
	a.optionalInvoke("liveshareShares", "audit", []any{map[string]any{"shareId": l.selected}}, func(raw json.RawMessage) {
		var r struct {
			Events []optionalAuditEvent `json:"events"`
		}
		if err := optionalDecode(raw, &r); err != nil {
			a.optionalFeatures.error = err.Error()
			return
		}
		l.audit = r.Events
		if len(r.Events) == 0 {
			a.optionalFeatures.notice = "这个分享还没有审计记录。"
		}
	})
}

// General owns the import. Signed-in users land on Account first, so expose
// the same entry there without starting a refresh until they open it.
func (a *desktop) settingsChatImportRow(c *ui.Context) {
	account := a.settings.active == "account" && a.accountSignedIn()
	if a.panel != "settings" || (!account && a.settings.active != "general") || !a.optionalFeaturesEnabled(optionalChatImportBundle) {
		return
	}
	s := &a.optionalFeatures
	label := localizedText(c, "导入", "Import")
	if !account && s.inSettings {
		label = localizedText(c, "收起", "Collapse")
	}
	settingsDesktopRow(c, "deepseek-chat-import", localizedText(c, "导入 DeepSeek 会话", "Import DeepSeek chats"),
		localizedText(c, "将 DeepSeek 聊天记录导入当前工作区。", "Import your DeepSeek chat history into this workspace."), func() {
			if ui.Button(c, label).Height(36).MinWidth(90).Disabled(s.inSettings && (s.chatImport.id != "" || s.busy == "importStart")).Clicked() {
				if account {
					a.navigateSettings("general")
				}
				if s.inSettings {
					a.closeOptionalFeatures()
				} else {
					a.openOptionalFeatures(optionalChatImportBundle, true)
				}
			}
		})
	if !account && s.inSettings {
		ui.Column(c).FillWidth().Padding(16, 0).Children(func() { a.optionalFeatureControls(c) })
	}
}

func (a *desktop) accountImportAvailable() bool {
	return a.optionalFeatures.chatImport.accountSupported && a.accountSignedIn()
}

func (a *desktop) accountImportCurrent(confirm *chatImportConfirmation) bool {
	return confirm != nil && a.accountImportAvailable() && confirm.project == a.project.Path && confirm.accountGeneration == a.account.detailsGeneration
}

func (a *desktop) optionalChatImportSection(c *ui.Context) {
	s, i := &a.optionalFeatures, &a.optionalFeatures.chatImport
	busy := s.busy != "" || i.id != ""
	if !s.inSettings {
		optionalHeading(c, "导入 DeepSeek 聊天记录", "选择从 DeepSeek 导出的 ZIP，导入到当前工作区。")
	}
	appText(c, "目标项目："+a.project.Path).FontSize(13).FixedLineHeight(20).FillWidth().Selectable()
	if !a.accountImportCurrent(i.confirm) {
		i.confirm = nil
	}
	if i.confirm != nil {
		appText(c, "确认后将向当前 DeepSeek 账号请求导出聊天记录，并将会话导入工作区 "+i.confirm.project+"。").FontSize(14).FixedLineHeight(22).FillWidth()
		ui.Row(c).Gap(8).Children(func() {
			if ui.Button(c, "取消").Clicked() {
				i.confirm = nil
			}
			if ui.Button(c, "确认导入").Background(c.Theme().Accent).TextColor(c.Theme().AccentText).Clicked() {
				a.optionalConfirmAccountImport()
			}
		})
		return
	}
	if i.maxBytes > 0 {
		small(c, fmt.Sprintf("服务允许的归档上限：%.1f MiB", float64(i.maxBytes)/(1024*1024)))
	} else {
		small(c, "尚未读取服务上传上限。")
	}
	if ui.Button(c, "读取导入上限").Disabled(busy).Clicked() {
		a.optionalImportLimits()
	}
	ui.Row(c).Wrap().Gap(8).Children(func() {
		if a.accountImportAvailable() && ui.Button(c, "从账号导入").Disabled(busy || a.project.Path == "").Clicked() {
			i.confirm = &chatImportConfirmation{project: a.project.Path, accountGeneration: a.account.detailsGeneration}
		}
		if ui.Button(c, "选择 ZIP 归档").Disabled(busy).Clicked() {
			a.optionalPickImport()
		}
		if ui.Button(c, "开始导入").Background(c.Theme().Accent).TextColor(c.Theme().AccentText).Disabled(busy || i.filePath == "" || a.project.Path == "").Clicked() {
			a.optionalStartImport()
		}
		if ui.Button(c, "取消导入").Disabled(i.id == "" || i.cancelling).Clicked() {
			a.optionalCancelImport()
		}
	})
	// A previously selected ZIP is unrelated to an account export. Keep the
	// selection for the next upload, but don't label the running job with it.
	if i.id == "" && s.busy != "importStart" {
		if i.filePath != "" {
			appText(c, i.filePath).FontSize(12).FixedLineHeight(18).FillWidth().Selectable()
		} else if i.outcome == "" {
			small(c, "尚未选择归档。")
		}
	}
	if i.id != "" {
		progress := i.progress
		if progress == "" {
			progress = fmt.Sprintf("已处理 %d / %d", i.done, i.total)
		}
		appText(c, progress).FontSize(13)
		if i.cancelling {
			small(c, "正在取消…")
		}
		a.optionalPollImport(c.Now())
		c.After(200 * time.Millisecond)
	}
	if i.outcome != "" {
		appText(c, i.outcome).FontSize(13).FixedLineHeight(20).FillWidth().Selectable()
	}
}
func (a *desktop) optionalImportLimits() {
	s := &a.optionalFeatures
	if s.bundle != optionalChatImportBundle || s.busy != "" || s.chatImport.id != "" {
		return
	}
	s.chatImport.accountSupported = false
	a.optionalInvoke("deepseekChatImport", "limits", nil, func(raw json.RawMessage) {
		var r struct {
			Max     int64 `json:"maxUploadBytes"`
			Account bool  `json:"account"`
		}
		if err := optionalDecode(raw, &r); err != nil {
			a.optionalFeatures.error = err.Error()
			return
		}
		a.optionalFeatures.chatImport.maxBytes = r.Max
		a.optionalFeatures.chatImport.accountSupported = r.Account
	})
}
func (a *desktop) optionalPickImport() {
	s := &a.optionalFeatures
	if s.busy != "" || s.chatImport.id != "" || !s.ready || s.bundle != optionalChatImportBundle || !a.optionalFeaturesEnabled(optionalChatImportBundle) {
		return
	}
	generation, bundle := s.generation, s.bundle
	s.busy, s.error = "pickZip", ""
	done := func(path string, err error) {
		if !a.optionalCurrent(generation, bundle) {
			return
		}
		s.busy = ""
		if err != nil {
			s.error = err.Error()
			return
		}
		if path == "" {
			return
		}
		if !strings.EqualFold(filepath.Ext(path), ".zip") {
			s.error = "请选择 DeepSeek 导出的 ZIP 归档。"
			return
		}
		s.chatImport.filePath = path
		s.chatImport.outcome = ""
	}
	if pick := s.pickZip; pick != nil {
		pick(done)
		return
	}
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: a.window, Title: "选择 DeepSeek 聊天 ZIP", Filters: []mygo.FileFilter{{Name: "ZIP 归档", Extensions: []string{"zip"}}}})
		path := ""
		if len(paths) > 0 {
			path = paths[0]
		}
		a.updateRuntimeUI(func() { done(path, err) })
	}()
}
func (a *desktop) optionalStartImport() {
	a.optionalBeginImport(nil)
}

func (a *desktop) optionalConfirmAccountImport() {
	i := &a.optionalFeatures.chatImport
	confirm := i.confirm
	i.confirm = nil
	if a.accountImportCurrent(confirm) {
		a.optionalBeginImport(confirm)
	}
}

func (a *desktop) optionalBeginImport(confirm *chatImportConfirmation) {
	s, i := &a.optionalFeatures, &a.optionalFeatures.chatImport
	if i.id != "" || i.confirm != nil || s.busy != "" || !s.ready || s.bundle != optionalChatImportBundle || !a.optionalCurrent(s.generation, s.bundle) {
		return
	}
	if (confirm == nil && i.filePath == "") || a.project.Path == "" {
		s.error = "请先打开项目并选择 ZIP 归档。"
		return
	}
	generation, bundle, owner, file, path := s.generation, s.bundle, s.owner, i.filePath, a.project.Path
	s.busy, s.error, s.notice = "importStart", "", ""
	i.outcome, i.progress = "", ""
	i.done, i.total = 0, 0
	a.optionalDispatch("remote", "invoke", optionalEnvelope("workspace", "create", []any{map[string]any{"path": path}}), func(raw json.RawMessage, err error) {
		if !a.optionalCurrent(generation, bundle) {
			return
		}
		if err != nil {
			s.busy = ""
			s.error = err.Error()
			return
		}
		var workspace struct {
			Workspace struct {
				ID string `json:"workspaceId"`
			} `json:"workspace"`
		}
		if err = optionalDecode(raw, &workspace); err != nil {
			s.busy, s.error = "", err.Error()
			return
		}
		if workspace.Workspace.ID == "" {
			s.busy, s.error = "", "无法确定导入目标工作区。"
			return
		}
		// Account and project can both change while workspace.create is pending.
		// The export request must belong to the identity and destination confirmed.
		current := func() bool {
			return a.project.Path == path && (confirm == nil || a.accountImportCurrent(confirm))
		}
		if !current() {
			s.busy, s.error = "", "账号或工作区已变更，请重新确认导入。"
			return
		}
		request := map[string]any{"workspaceId": workspace.Workspace.ID}
		if confirm != nil {
			request["account"], request["client"] = true, a.accountMetadata()
		} else {
			request["filePath"] = file
		}
		a.optionalDispatch("nativeOptional", "importStart", []any{request}, func(raw json.RawMessage, err error) {
			var r struct {
				ID    string `json:"importId"`
				Bytes int64  `json:"bytes"`
				Max   int64  `json:"maxUploadBytes"`
			}
			decodeErr := optionalDecode(raw, &r)
			active := a.optionalCurrent(generation, bundle)
			if !active || !current() {
				if active {
					s.busy, s.error = "", "账号或工作区已变更，请重新确认导入。"
				}
				if r.ID != "" {
					a.optionalDispatchOwned(owner, "nativeOptional", "importCancel", []any{map[string]any{"importId": r.ID}}, func(json.RawMessage, error) {})
				}
				return
			}
			s.busy = ""
			if err != nil {
				s.error = err.Error()
				return
			}
			if decodeErr != nil {
				s.error = decodeErr.Error()
				return
			}
			if r.ID == "" {
				s.error = "导入服务没有返回有效任务。"
				return
			}
			i.id, i.bytes = r.ID, r.Bytes
			if r.Max > 0 {
				i.maxBytes = r.Max
			}
			if confirm != nil {
				i.progress = "正在请求导出聊天记录…"
			}
			i.pending, i.cancelling = false, false
			i.nextAt = time.Time{}
		})
	})
}
func (a *desktop) optionalPollImport(now time.Time) {
	s, i := &a.optionalFeatures, &a.optionalFeatures.chatImport
	if i.id == "" || i.pending || i.cancelling || now.Before(i.nextAt) || !a.optionalCurrent(s.generation, s.bundle) {
		return
	}
	generation, bundle, id := s.generation, s.bundle, i.id
	i.pending = true
	a.optionalDispatch("nativeOptional", "importNext", []any{map[string]any{"importId": id}}, func(raw json.RawMessage, err error) {
		if !a.optionalCurrent(generation, bundle) || i.id != id {
			return
		}
		i.pending = false
		i.nextAt = now.Add(200 * time.Millisecond)
		if i.cancelling {
			return
		}
		if err != nil {
			s.error = err.Error()
			a.optionalCancelImport()
			return
		}
		var response struct {
			Frames []struct {
				Type     string `json:"type"`
				State    string `json:"state"`
				Received int64  `json:"received"`
				Done     int    `json:"done"`
				Total    int    `json:"total"`
				Outcome  struct {
					OK             bool            `json:"ok"`
					Value          json.RawMessage `json:"value"`
					Error          json.RawMessage `json:"error"`
					ReusedExportAt int64           `json:"reusedExportAt"`
				} `json:"outcome"`
				Error struct {
					Code    string `json:"code"`
					Message string `json:"message"`
				} `json:"error"`
			} `json:"frames"`
			Closed    bool `json:"closed"`
			Cancelled bool `json:"cancelled"`
		}
		if err := optionalDecode(raw, &response); err != nil {
			s.error = err.Error()
			a.optionalCancelImport()
			return
		}
		for _, frame := range response.Frames {
			switch frame.Type {
			case "export":
				i.progress = "正在请求导出聊天记录…"
				if frame.State == "waiting" {
					i.progress = "正在等待 DeepSeek 完成导出…"
				}
			case "download":
				i.progress = "正在下载聊天记录，已下载 " + importSizeLabel(frame.Received)
				if frame.Total > 0 {
					i.progress += " / " + importSizeLabel(int64(frame.Total))
				}
			case "progress":
				i.progress = ""
				i.done, i.total = frame.Done, frame.Total
			case "failure":
				s.error = frame.Error.Message
				if s.error == "" {
					s.error = frame.Error.Code
				}
			case "outcome":
				if frame.Outcome.OK {
					i.outcome = "导入完成。"
					var result struct {
						SessionIDs []string          `json:"sessionIds"`
						Skipped    []json.RawMessage `json:"skipped"`
						Omitted    int               `json:"omittedByLimit"`
					}
					if json.Unmarshal(frame.Outcome.Value, &result) == nil && result.SessionIDs != nil {
						i.outcome += fmt.Sprintf("已导入 %d 个会话。", len(result.SessionIDs))
						if skipped := len(result.Skipped) + result.Omitted; skipped > 0 {
							i.outcome += fmt.Sprintf("另有 %d 个会话未导入。", skipped)
						}
					} else if len(frame.Outcome.Value) > 0 {
						i.outcome += "\n" + optionalDetailText(frame.Outcome.Value)
					}
					if frame.Outcome.ReusedExportAt > 0 {
						i.outcome += "使用了 " + time.UnixMilli(frame.Outcome.ReusedExportAt).Format("2006-01-02 15:04") + " 的已有导出，此后更新的聊天记录未包含在内。"
					}
					if refresh := s.refreshSessions; refresh != nil {
						refresh()
					} else {
						a.refreshSessionList()
					}
				} else {
					s.error = "导入失败：" + optionalDetailText(frame.Outcome.Error)
				}
			}
		}
		if response.Closed {
			i.id = ""
			i.cancelling = false
			if response.Cancelled {
				i.outcome = "导入已取消。"
			}
		}
	})
}
func (a *desktop) optionalCancelImport() {
	s, i := &a.optionalFeatures, &a.optionalFeatures.chatImport
	if i.id == "" || i.cancelling {
		return
	}
	generation, bundle, id, owner := s.generation, s.bundle, i.id, s.owner
	i.cancelling = true
	a.optionalDispatchOwned(owner, "nativeOptional", "importCancel", []any{map[string]any{"importId": id}}, func(raw json.RawMessage, err error) {
		if !a.optionalCurrent(generation, bundle) || i.id != id {
			return
		}
		i.cancelling = false
		if err == nil {
			err = optionalRemoteFailure(raw)
		}
		if err != nil {
			s.error = err.Error()
			return
		}
		i.id = ""
		i.pending = false
		i.outcome = "导入已取消。"
	})
}
