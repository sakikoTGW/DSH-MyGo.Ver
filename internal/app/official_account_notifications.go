package app

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"
)

type accountNoticeCapabilities struct {
	InstalledVersion                  string `json:"installedVersion"`
	NotificationContractSourceVersion string `json:"notificationContractSourceVersion"`
	Notifications                     bool   `json:"notifications"`
	Watch                             bool   `json:"watch"`
	WatchExpiry                       bool   `json:"watchExpiry"`
	NotificationPollIntervalMs        int64  `json:"notificationPollIntervalMs"`
}
type accountNotificationAction struct {
	Label  string `json:"label"`
	Style  string `json:"style"`
	Target struct {
		Type string `json:"type"`
		Name string `json:"name"`
	} `json:"target"`
}
type accountNotification struct {
	ID           string                      `json:"id"`
	CreatedAt    string                      `json:"createdAt"`
	DisplayUntil *string                     `json:"displayUntil"`
	Title        string                      `json:"title"`
	Body         string                      `json:"body"`
	Actions      []accountNotificationAction `json:"actions"`
	Data         json.RawMessage             `json:"data,omitempty"`
}
type accountNotificationBatch struct {
	NextPollAfterSeconds float64               `json:"nextPollAfterSeconds"`
	Notifications        []accountNotification `json:"notifications"`
}
type accountNotificationState struct {
	capabilities                           *accountNoticeCapabilities
	generation, request, contentGeneration uint64
	notices                                []accountNotification
	reported                               map[string]bool
	seen                                   string
	locale                                 string
	pollDelay                              time.Duration
	pollTimer                              *time.Timer
	error                                  string
	sessionExpired                         bool
	expiryToastPending                     bool
	streamFailure                          string
}

func (a *desktop) acceptAccountNoticeCapabilities(raw json.RawMessage) {
	var capabilities accountNoticeCapabilities
	if err := json.Unmarshal(raw, &capabilities); err != nil {
		return
	}
	if previous := a.account.notifications.capabilities; previous != nil && a.account.notifications.streamFailure == "" {
		unchanged := *previous
		unchanged.NotificationPollIntervalMs = capabilities.NotificationPollIntervalMs
		if unchanged == capabilities {
			a.account.notifications.capabilities = &capabilities
			return
		}
	}
	a.resetAccountNotifications()
	a.account.notifications.capabilities = &capabilities
	a.account.notifications.streamFailure = ""
	if capabilities.Notifications && a.account.view != nil && a.account.view.Status == "credential-stored" {
		a.refreshAccountNotifications()
	}
}

func (a *desktop) resetAccountNotifications() {
	n := &a.account.notifications
	if n.pollTimer != nil {
		n.pollTimer.Stop()
	}
	*n = accountNotificationState{capabilities: n.capabilities, generation: n.generation + 1, sessionExpired: n.sessionExpired, expiryToastPending: n.expiryToastPending, streamFailure: n.streamFailure}
}

func accountNotificationExpired(notice accountNotification, now time.Time) bool {
	if notice.DisplayUntil == nil || *notice.DisplayUntil == "" {
		return false
	}
	expires, err := time.Parse(time.RFC3339Nano, *notice.DisplayUntil)
	return err == nil && !expires.After(now)
}

func (a *desktop) applyAccountNotificationBatch(batch accountNotificationBatch, preserveCopy bool) {
	n := &a.account.notifications
	candidates := make([]accountNotification, 0, len(batch.Notifications)+1)
	for _, notice := range batch.Notifications {
		if preserveCopy {
			for _, previous := range n.notices {
				if previous.ID == notice.ID {
					notice.Title, notice.Body, notice.Actions = previous.Title, previous.Body, previous.Actions
					break
				}
			}
		}
		candidates = append(candidates, notice)
	}
	if len(n.notices) > 0 && n.reported[n.notices[0].ID] {
		retained := n.notices[0]
		rest := make([]accountNotification, 0, len(candidates))
		for _, notice := range candidates {
			if notice.ID == retained.ID {
				retained = notice
			} else {
				rest = append(rest, notice)
			}
		}
		candidates = append([]accountNotification{retained}, rest...)
	}
	live := candidates[:0]
	for _, notice := range candidates {
		if !accountNotificationExpired(notice, time.Now()) {
			live = append(live, notice)
		}
	}
	candidates = live
	retainedReports := map[string]bool{}
	for _, notice := range candidates {
		if n.reported[notice.ID] {
			retainedReports[notice.ID] = true
		}
	}
	n.notices, n.reported = candidates, retainedReports
}

func (a *desktop) refreshAccountNotifications() {
	a.pollAccountNotifications(true)
}

func (a *desktop) accountNotificationPollInterval() time.Duration {
	n := &a.account.notifications
	if n.pollDelay > 0 {
		return n.pollDelay
	}
	if n.capabilities != nil && n.capabilities.NotificationPollIntervalMs > 0 && n.capabilities.NotificationPollIntervalMs <= 2147483647 {
		return time.Duration(n.capabilities.NotificationPollIntervalMs) * time.Millisecond
	}
	return 10 * time.Minute
}

func (a *desktop) pollAccountNotifications(restart bool) {
	n := &a.account.notifications
	if n.capabilities == nil || !n.capabilities.Notifications || n.streamFailure != "" || a.account.view == nil || a.account.view.Status != "credential-stored" {
		return
	}
	if n.pollTimer != nil {
		n.pollTimer.Stop()
		n.pollTimer = nil
	}
	if restart {
		n.pollDelay = 0
	}
	n.request++
	generation, request := n.generation, n.request
	metadata := a.accountMetadata()
	locale, _ := metadata["locale"].(string)
	if n.locale == "" {
		n.locale = locale
	}
	a.accountCall("account", "getNotifications", []any{metadata}, func(raw json.RawMessage, err error) {
		if n.generation != generation || n.request != request {
			return
		}
		var batch *accountNotificationBatch
		if err != nil {
			n.error = err.Error()
		} else if json.Unmarshal(raw, &batch) == nil && batch != nil {
			if batch.NextPollAfterSeconds > 0 && batch.NextPollAfterSeconds <= 2147483.647 {
				n.pollDelay = time.Duration(batch.NextPollAfterSeconds * float64(time.Second))
				n.error = ""
				a.applyAccountNotificationBatch(*batch, locale != n.locale)
				if locale != n.locale {
					a.refreshAccountNotificationContent(n.locale)
				}
			} else {
				n.error = "account/protocol: invalid notification polling delay"
			}
		}
		delay := a.accountNotificationPollInterval()
		if a.window != nil && a.ctx != nil {
			n.pollTimer = time.AfterFunc(delay, func() {
				if a.ctx.Err() == nil {
					a.window.Update(func() {
						if n.generation == generation && n.request == request {
							a.pollAccountNotifications(false)
						}
					})
				}
			})
		}
	})
}

func (a *desktop) refreshAccountNotificationContent(locale string) {
	n := &a.account.notifications
	if n.locale == locale && len(n.notices) == 0 {
		return
	}
	n.locale = locale
	n.contentGeneration++
	generation, contentGeneration := n.generation, n.contentGeneration
	for _, notice := range append([]accountNotification(nil), n.notices...) {
		id := notice.ID
		metadata := a.accountMetadata()
		metadata["locale"] = locale
		a.accountCall("account", "getNotificationContent", []any{id, metadata}, func(raw json.RawMessage, err error) {
			if n.generation != generation || n.contentGeneration != contentGeneration {
				return
			}
			if err != nil {
				n.error = err.Error()
				return
			}
			var content *accountNotification
			if json.Unmarshal(raw, &content) != nil || content == nil || content.ID != id {
				return
			}
			for i := range n.notices {
				if n.notices[i].ID == id {
					n.notices[i].Title, n.notices[i].Body, n.notices[i].Actions = content.Title, content.Body, content.Actions
					break
				}
			}
		})
	}
}

func (a *desktop) reportAccountNotification(id, event string) {
	n := &a.account.notifications
	if len(n.notices) == 0 || n.notices[0].ID != id || accountNotificationExpired(n.notices[0], time.Now()) {
		return
	}
	if event == "displayed" {
		if n.reported[id] {
			return
		}
		if n.reported == nil {
			n.reported = map[string]bool{}
		}
		n.reported[id] = true
	}
	generation := n.generation
	a.accountCall("account", "reportNotificationEvent", []any{id, event, a.accountMetadata()}, func(_ json.RawMessage, err error) {
		if n.generation == generation && err != nil {
			n.error = err.Error()
		}
	})
}

func (a *desktop) dismissAccountNotification(id string) {
	n := &a.account.notifications
	if len(n.notices) == 0 || n.notices[0].ID != id {
		return
	}
	a.reportAccountNotification(id, "dismissed")
	n.notices = n.notices[1:]
	delete(n.reported, id)
	n.seen = ""
}

func (a *desktop) accountSessionExpired() {
	a.resetAccountNotifications()
	a.account.notifications.sessionExpired = true
	a.account.notifications.expiryToastPending = true
	a.account.menuOpen = false
	a.refreshAccount()
}

func (a *desktop) accountStreamsFailed(raw json.RawMessage) {
	var failure struct{ Stream, Code string }
	_ = json.Unmarshal(raw, &failure)
	a.resetAccountNotifications()
	a.account.notifications.streamFailure = failure.Stream
	if a.account.notifications.streamFailure == "" {
		a.account.notifications.streamFailure = "account"
	}
	a.publishAccountUI(true)
}

func accountNotificationCopy(c *ui.Context, zh, en string) string {
	return localizedText(c, zh, en)
}

func accountNotificationCloseLabel(locale string) string {
	labels := map[string]string{
		"zh": "关闭账户通知", "en": "Close", "ja": "閉じる", "es": "Cerrar",
		"fr": "Fermer", "de": "Schließen", "ru": "Закрыть", "pt": "Fechar",
	}
	if locale == "" {
		return labels["zh"]
	}
	if label, ok := labels[officialLanguageID(locale)]; ok {
		return label
	}
	return labels["en"]
}

func (a *desktop) accountNotificationVersionNotice(c *ui.Context) {
	if a.account.notifications.streamFailure != "" {
		appText(c, accountNotificationCopy(c, "账户状态订阅已中断，请重启应用。", "The account state subscription ended. Restart the app to reconnect.")).FontSize(12).FixedLineHeight(18).TextColor(c.Theme().Danger).FillWidth()
	}
	cap := a.account.notifications.capabilities
	if cap != nil && !cap.Notifications {
		appText(c, fmt.Sprintf(accountNotificationCopy(c, "当前 SDK %s 不支持账户通知；需要包含 %s 通知 API 的完整运行时。", "SDK %s does not support account notifications. Install a complete runtime containing the %s notification API."), cap.InstalledVersion, cap.NotificationContractSourceVersion)).FontSize(12).FixedLineHeight(18).TextColor(c.Theme().TextMuted).FillWidth()
	}
}

// Both the workbench account surface and welcome consume the same pending
// notice. A hidden surface must not take a notice the user has not seen.
func (a *desktop) showAccountExpiryNotice(c *ui.Context) {
	if c.WindowHidden() || !a.account.notifications.expiryToastPending {
		return
	}
	a.account.notifications.expiryToastPending = false
	c.Toast(officialTextFrom(c, "dsh-client-ui-settings-account", "登录信息已失效，请重新登录"))
}

func (a *desktop) accountGeneralNotices(c *ui.Context, anchor ui.Element) bool {
	n := &a.account.notifications
	a.showAccountExpiryNotice(c)
	for len(n.notices) > 0 && accountNotificationExpired(n.notices[0], time.Now()) {
		delete(n.reported, n.notices[0].ID)
		n.notices = n.notices[1:]
		n.seen = ""
	}
	if len(n.notices) == 0 || a.account.view == nil || a.account.view.Status != "credential-stored" {
		n.seen = ""
		return false
	}
	metadata := a.accountMetadata()
	locale, _ := metadata["locale"].(string)
	if locale != n.locale {
		a.refreshAccountNotificationContent(locale)
	}
	notice := n.notices[0]
	width, height := c.Size()
	bounds := anchor.Bounds()
	if bounds.W <= 0 {
		c.After(time.Nanosecond)
		return true
	}
	if c.WindowHidden() {
		n.seen = ""
		return true
	}
	if n.seen != notice.ID {
		n.seen = notice.ID
		c.After(16 * time.Millisecond)
	} else {
		a.reportAccountNotification(notice.ID, "displayed")
	}
	if notice.DisplayUntil != nil {
		if until, err := time.Parse(time.RFC3339Nano, *notice.DisplayUntil); err == nil && until.After(time.Now()) {
			c.After(time.Until(until))
		}
	}
	ui.Overlay(c, func() {
		ui.Column(c).Absolute().Left(max(float32(8), min(bounds.X, width-328))).Bottom(max(float32(8), height-bounds.Y+4)).Width(min(float32(320), width-16)).Padding(20).Gap(8).Radius(16).Background(c.Theme().Surface).Shadow(0, 6, 20, 0, ui.RGBA(0, 0, 0, .18)).Label(accountNotificationCopy(c, "账户通知", "Account notification")).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Start).Gap(8).Children(func() {
				appText(c, notice.Title).FontSize(14).FontWeight(500).FixedLineHeight(20).Grow(1).MinWidth(0)
				if iconButton(c, "close-outline-regular", accountNotificationCloseLabel(c.Locale())).Size(18, 18).Clicked() {
					a.dismissAccountNotification(notice.ID)
				}
			})
			appText(c, notice.Body).FontSize(14).FixedLineHeight(22).TextColor(c.Theme().TextMuted).FillWidth()
			for _, action := range notice.Actions {
				if accountButton(c, action.Label, action.Style == "primary").Clicked() {
					if action.Target.Type == "dismiss" {
						a.dismissAccountNotification(notice.ID)
					} else if action.Target.Type == "app_route" && action.Target.Name == "account" {
						a.reportAccountNotification(notice.ID, "cta_clicked")
						a.openSettings("account")
					}
				}
			}
		})
	})
	return true
}
