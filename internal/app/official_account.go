package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"dsh-mygo/internal/host/dsh"
	mygoui "dsh-mygo/packages/mygo-ui"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type accountView struct {
	UpdateType string `json:"updateType,omitempty"`
	Status     string `json:"status"`
	Links      struct {
		UsageURL string `json:"usageUrl"`
		TopUpURL string `json:"topUpUrl"`
	} `json:"links"`
	Attempt *struct {
		ID           string `json:"id"`
		Phase        string `json:"phase"`
		AuthorizeURL string `json:"authorizeUrl"`
		ExpiresAt    int64  `json:"expiresAt"`
		ErrorCode    string `json:"errorCode"`
	} `json:"attempt"`
}
type accountProfile struct {
	Status string
	Value  struct{ ID, Name, Contact, AvatarURL string }
}
type accountWallet struct{ Currency, Balance string }
type accountBalances struct {
	Status              string
	Value, BonusWallets []accountWallet
}
type accountState struct {
	publicUI                         *nativeAccountUIService
	streamGeneration                 uint64
	view                             *accountView
	profile                          *accountProfile
	balances                         *accountBalances
	loading, loaded, busy            bool
	menuOpen, loginOpen, signOutOpen bool
	quotaCode                        string
	signOutImpact                    string
	error, copied                    string
	browserError                     string // survives polling while authorization is pending
	openedAttempt                    string // attempt whose authorize URL was handed to the browser
	timer                            *time.Timer
	avatar                           ui.ImageSource
	avatarURL                        string
	bonuses                          accountBonusState
	notifications                    accountNotificationState
	detailsGeneration                uint64
	// Tests inject the same callback contract as desktop.adminCall, without a live host.
	call func(string, string, []any, func(json.RawMessage, error))
	// Tests inject fixed client metadata: the live locale is resolved on the
	// application's main loop, which a window-less test never runs.
	metadata func() map[string]any
}

func (a *desktop) accountCall(service, method string, args []any, done func(json.RawMessage, error)) {
	if a.account.call != nil {
		a.account.call(service, method, args, done)
		return
	}
	a.adminCall(service, method, args, done)
}

func (a *desktop) accountMetadata() map[string]any {
	if a.account.metadata != nil {
		return a.account.metadata()
	}
	return accountClientMetadata(a.nativePluginLocale(), appVersion, time.Now())
}

func accountClientMetadata(locale, version string, now time.Time) map[string]any {
	if version == "" {
		panic("account: this client build carries no appVersion")
	}
	_, offset := now.Zone()
	return map[string]any{"version": version, "locale": locale, "timezoneOffsetSeconds": offset}
}
func (a *desktop) ensureAccount() {
	if a.account.loaded || a.account.loading || a.window == nil {
		return
	}
	a.refreshAccount()
}
func (a *desktop) refreshAccount() {
	if a.account.loading {
		return
	}
	a.account.loading = true
	a.accountCall("account", "getState", nil, func(raw json.RawMessage, err error) {
		a.account.loading = false
		a.account.loaded = true
		if err != nil {
			a.account.error = err.Error()
			return
		}
		generation := a.account.detailsGeneration
		a.acceptAccount(raw)
		if generation == a.account.detailsGeneration {
			a.refreshAccountNotifications()
		}
	})
}
func (a *desktop) acceptAccount(raw json.RawMessage) {
	// rc.5 sends AccountView; current source sends AccountUpdate{type,state}.
	var update struct {
		Type  string          `json:"type"`
		State json.RawMessage `json:"state"`
	}
	if json.Unmarshal(raw, &update) == nil && len(update.State) > 0 && string(update.State) != "null" {
		raw = update.State
	}
	var view accountView
	if err := json.Unmarshal(raw, &view); err != nil {
		a.account.error = err.Error()
		return
	}
	if view.Status != "signed-out" && view.Status != "credential-stored" {
		a.account.error = "account/protocol: invalid account state"
		return
	}
	initializeModel := view.Status == "credential-stored" && view.Attempt != nil && view.Attempt.Phase == "succeeded" &&
		(a.account.view == nil || a.account.view.Attempt == nil || a.account.view.Attempt.Phase != "succeeded")
	credentialsChanged := update.Type == "credentials-changed" || view.UpdateType == "credentials-changed"
	initialSnapshot := a.account.view == nil && !credentialsChanged
	changed := a.account.view == nil || a.account.view.Status != view.Status || credentialsChanged
	reset := changed || a.account.notifications.streamFailure != "" || a.nativeAccountUI().failed() || a.account.streamGeneration != a.admin.epoch
	a.account.streamGeneration = a.admin.epoch
	a.account.notifications.streamFailure = ""
	if a.accountSignedIn() && (view.Status != "credential-stored" || credentialsChanged) {
		a.account.quotaCode = ""
	}
	a.account.view = &view
	// A sign-in attempt can be created in "initializing" and only publish its
	// authorize URL on a later state update; open the browser when it arrives.
	openAuthorize := view.Attempt != nil && view.Attempt.AuthorizeURL != "" && a.account.loginOpen && view.Attempt.ID != a.account.openedAttempt
	if changed || !accountAttemptActive(&view) {
		a.account.browserError = ""
	}
	a.account.error = a.account.browserError
	if openAuthorize {
		a.account.openedAttempt = view.Attempt.ID
		a.debugSignIn("authorize url arrived phase=" + view.Attempt.Phase)
		a.openAccountURL(view.Attempt.AuthorizeURL)
	}
	if changed {
		a.account.detailsGeneration++
		a.account.profile, a.account.balances = nil, nil
		a.account.avatar, a.account.avatarURL = nil, ""
		a.resetAccountNotifications()
		// The first snapshot describes the same credentials used by the
		// startup request. Login, logout and credential changes still refresh it.
		if !initialSnapshot || a.client == nil || a.settings.modelsClient != a.client || a.settings.modelsError != "" {
			a.invalidateModelCatalog()
		}
	}
	if view.Status == "credential-stored" {
		a.account.notifications.sessionExpired = false
		a.account.notifications.expiryToastPending = false
		a.account.loginOpen = false
		if changed || a.account.profile == nil {
			a.refreshAccountDetails()
			a.refreshAccountBonuses()
			a.refreshAccountNotifications()
		}
	} else {
		a.settings.modelsInitializePending = false
		if changed {
			a.resetAccountBonuses()
		}
		a.account.profile = nil
		a.account.balances = nil
		a.account.avatar = nil
		a.account.avatarURL = ""
	}
	a.publishAccountUI(reset)
	if initializeModel {
		a.requestAccountDefaultModel()
	}
	if accountAttemptActive(&view) {
		a.pollAccount()
	}
}
func accountAttemptActive(view *accountView) bool {
	if view == nil || view.Attempt == nil {
		return false
	}
	switch view.Attempt.Phase {
	case "initializing", "waiting-browser", "exchanging", "committing":
		return true
	}
	return false
}
func (a *desktop) pollAccount() {
	if a.account.timer != nil {
		a.account.timer.Stop()
	}
	if a.window == nil {
		return
	}
	a.account.timer = time.AfterFunc(time.Second, func() {
		if a.ctx.Err() != nil {
			return
		}
		a.window.Update(func() { a.refreshAccount() })
	})
}
func (a *desktop) refreshAccountDetails() {
	generation := a.account.detailsGeneration
	a.accountCall("account", "getProfile", []any{a.accountMetadata()}, func(raw json.RawMessage, err error) {
		if generation != a.account.detailsGeneration {
			return
		}
		if err != nil {
			a.account.error = err.Error()
			return
		}
		var profile *accountProfile
		if json.Unmarshal(raw, &profile) == nil {
			a.account.profile = profile
			if profile != nil && profile.Status == "ready" {
				a.loadAccountAvatar(profile.Value.AvatarURL)
			}
		}
	})
	a.accountCall("account", "getBalance", []any{a.accountMetadata()}, func(raw json.RawMessage, err error) {
		if generation != a.account.detailsGeneration {
			return
		}
		if err != nil {
			a.account.error = err.Error()
			return
		}
		var balances *accountBalances
		if json.Unmarshal(raw, &balances) == nil {
			if balances != nil && balances.Status == "ready" {
				positive := []accountWallet{}
				for _, wallet := range balances.BonusWallets {
					if amount, ok := new(big.Rat).SetString(wallet.Balance); ok && amount.Sign() > 0 {
						positive = append(positive, wallet)
					}
				}
				balances.BonusWallets = positive
			}
			a.account.balances = balances
		}
	})
}
func (a *desktop) beginSignIn() {
	if a.account.busy {
		return
	}
	a.account.menuOpen = false
	a.account.loginOpen = true
	// Official SignInDialog.start() cancels any active attempt before starting:
	// reopening a stale attempt would show the waiting state without ever opening
	// the browser again.
	if view := a.account.view; view != nil && view.Attempt != nil && accountAttemptActive(view) && view.Attempt.Phase != "committing" {
		a.account.busy = true
		a.accountCall("account", "cancelSignIn", []any{view.Attempt.ID}, func(_ json.RawMessage, _ error) {
			a.account.busy = false
			a.startSignInAttempt()
		})
		return
	}
	a.startSignInAttempt()
}

// debugSignIn appends a temporary trace used to diagnose a stuck account login.
// Messages must not include account payloads, authorization URLs or credentials.
func (a *desktop) debugSignIn(message string) {
	f, err := os.OpenFile(filepath.Join(a.stateDir, "signin-debug.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "%s %s\n", time.Now().Format(time.RFC3339Nano), message)
}

func (a *desktop) startSignInAttempt() {
	a.account.busy = true
	a.account.error, a.account.browserError = "", ""
	a.debugSignIn("startSignIn begin")
	a.accountCall("account", "startSignIn", []any{a.accountMetadata()}, func(raw json.RawMessage, err error) {
		a.debugSignIn("startSignIn completed")
		a.account.busy = false
		if err != nil {
			a.account.error = err.Error()
			return
		}
		a.acceptAccount(raw)
		a.scheduleAccountSignInTimeout()
	})
}

// scheduleAccountSignInTimeout turns a sign-in attempt that never publishes an
// authorize URL into a visible error instead of an endless spinner.
func (a *desktop) scheduleAccountSignInTimeout() {
	view := a.account.view
	if view == nil || view.Attempt == nil || view.Attempt.AuthorizeURL != "" || a.window == nil {
		return
	}
	attemptID := view.Attempt.ID
	time.AfterFunc(15*time.Second, func() {
		if a.ctx.Err() != nil {
			return
		}
		a.window.Update(func() {
			view := a.account.view
			if view == nil || view.Attempt == nil || view.Attempt.ID != attemptID || view.Attempt.AuthorizeURL != "" || !accountAttemptActive(view) {
				return
			}
			a.debugSignIn("signIn attempt stuck phase=" + view.Attempt.Phase)
			a.account.browserError = "登录服务没有返回授权地址，请重试"
			a.account.error = a.account.browserError
		})
	})
}

func (a *desktop) cancelSignIn(closeDialog bool) {
	view := a.account.view
	if view == nil || view.Attempt == nil || !accountAttemptActive(view) {
		a.account.loginOpen = !closeDialog
		return
	}
	if view.Attempt.Phase == "committing" || a.account.busy {
		return
	}
	a.account.busy = true
	a.accountCall("account", "cancelSignIn", []any{view.Attempt.ID}, func(raw json.RawMessage, err error) {
		a.account.busy = false
		if err != nil {
			a.account.error = err.Error()
			return
		}
		a.acceptAccount(raw)
		if closeDialog {
			a.account.loginOpen = false
		}
	})
}
func (a *desktop) accountClients() map[*dsh.Client]struct{} {
	clients := make(map[*dsh.Client]struct{}, len(a.runtimes)+2)
	if a.client != nil {
		clients[a.client] = struct{}{}
	}
	for _, runtime := range a.runtimes {
		if !a.isolateWorkspaces && runtime != nil && runtime.client != nil {
			clients[runtime.client] = struct{}{}
		}
	}
	if a.admin.client != nil {
		clients[a.admin.client] = struct{}{}
	}
	return clients
}

func (a *desktop) requestSignOut() {
	a.account.menuOpen = false
	a.account.busy = true
	clients := a.accountClients()
	if len(clients) == 0 {
		a.account.busy = false
		a.account.signOutImpact = "unknown"
		a.account.signOutOpen = true
		return
	}
	remaining, anyRunning, anyError := len(clients), false, false
	for client := range clients {
		a.runAdminRequest(client, adminRequest{"account", "hasRunningAccountTasks", nil, func(raw json.RawMessage, err error) {
			var running bool
			if err != nil || json.Unmarshal(raw, &running) != nil {
				anyError = true
			}
			anyRunning = anyRunning || running
			remaining--
			if remaining > 0 {
				return
			}
			a.account.busy = false
			a.account.signOutImpact = "none"
			if anyError {
				a.account.signOutImpact = "unknown"
			}
			if anyRunning {
				a.account.signOutImpact = "running"
			}
			a.account.signOutOpen = true
		}})
	}
}
func (a *desktop) signOut() {
	if a.account.busy {
		return
	}
	a.account.busy = true
	a.account.error = ""
	clients := a.accountClients()
	if len(clients) == 0 {
		a.issueSignOut()
		return
	}

	// The installed account sign-out cancels in-flight account work through its
	// signed-out hook. Ask each runtime to stop that work first, but keep the
	// request bounded: a slow transport must not hold the confirmation dialog
	// open. This is not a native owner-access revocation.
	generation := a.workspaceGeneration
	remaining := len(clients)
	for client := range clients {
		go func(client *dsh.Client) {
			ctx, cancel := context.WithTimeout(a.ctx, 3*time.Second)
			_ = client.QuiesceAccountTasks(ctx)
			cancel()
			if a.ctx.Err() != nil {
				return
			}
			a.updateRuntimeUI(func() {
				// Waiting for the old Host must never sign out a new workspace.
				if generation != a.workspaceGeneration {
					return
				}
				remaining--
				if remaining == 0 {
					a.issueSignOut()
				}
			})
		}(client)
	}
}

func (a *desktop) issueSignOut() {
	a.closePlatformView()
	a.accountCall("account", "signOut", []any{a.accountMetadata()}, func(raw json.RawMessage, err error) {
		if err != nil {
			a.account.busy = false
			a.account.error = err.Error()
			return
		}
		a.acceptAccount(raw)

		// The official cancellation listener belongs to each Cordis tree.
		// Remove the shared grant through the administrator first, then invoke
		// the same official operation in each project so its local hook stops
		// account work while preserving inboxes and other providers' work.
		clients := a.accountClients()
		delete(clients, a.admin.client)
		if len(clients) == 0 {
			a.account.busy = false
			a.account.error = ""
			a.account.signOutOpen = false
			return
		}
		remaining := len(clients)
		var firstErr error
		for client := range clients {
			a.runAdminRequest(client, adminRequest{"account", "signOut", []any{a.accountMetadata()}, func(_ json.RawMessage, err error) {
				if err != nil && firstErr == nil {
					firstErr = err
				}
				remaining--
				if remaining != 0 {
					return
				}
				a.account.busy = false
				if firstErr != nil {
					a.account.error = "账号已退出，但部分工作区未确认停止账号任务：" + firstErr.Error()
					return
				}
				a.account.error = ""
				a.account.signOutOpen = false
			}})
		}
	})
}
func (a *desktop) accountTopUpURL() string {
	if a.account.view == nil {
		return ""
	}
	return a.account.view.Links.TopUpURL
}

// openAccountURL opens a Host-provided account destination in the system browser.
// It passes no app credentials; the browser uses its own login session and cookies.
func (a *desktop) openAccountURL(target string) {
	a.debugSignIn("openAccountURL requested")
	parsed, err := url.Parse(target)
	if err != nil || parsed.Hostname() == "" || (parsed.Scheme != "https" && parsed.Scheme != "http") {
		a.account.browserError = "登录地址不可用"
	} else if err := openExternalURL(target); err != nil {
		a.debugSignIn("openExternalURL failed")
		a.account.browserError = "无法自动打开浏览器，请点“复制登录链接”手动打开。"
	} else {
		a.account.browserError = ""
		a.debugSignIn("openExternalURL ok")
	}
	a.account.error = a.account.browserError
	if a.account.browserError != "" {
		a.notice = a.account.browserError
	}
}
func (a *desktop) accountSignedIn() bool {
	return a.account.view != nil && a.account.view.Status == "credential-stored"
}
func (a *desktop) accountName() string {
	if p := a.account.profile; p != nil && p.Status == "ready" {
		if p.Value.Name != "" {
			return p.Value.Name
		}
		if p.Value.Contact != "" {
			return p.Value.Contact
		}
	}
	return "已登录 DeepSeek"
}
func (a *desktop) loadAccountAvatar(target string) {
	if target == a.account.avatarURL {
		return
	}
	a.account.avatarURL, a.account.avatar = target, nil
	u, err := url.Parse(target)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || a.window == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, 15*time.Second)
		defer cancel()
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
		if err != nil {
			return
		}
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			return
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK {
			return
		}
		data, err := io.ReadAll(io.LimitReader(response.Body, 2*1024*1024+1))
		if err != nil || len(data) > 2*1024*1024 {
			return
		}
		image, err := ui.DecodeImage(data)
		if err != nil || a.ctx.Err() != nil {
			return
		}
		a.window.Update(func() {
			if a.account.avatarURL == target {
				a.account.avatar = image
			}
		})
	}()
}
func (a *desktop) accountAvatar(c *ui.Context, size float32) {
	ui.Box(c).Size(size, size).Radius(size / 2).Clip().Center().Background(c.Theme().SurfaceHover).Children(func() {
		if a.account.avatar != nil {
			ui.Image(c, a.account.avatar).Size(size, size).Fit(ui.Cover)
		} else {
			glyph(c, "user-outline-medium", 16).TextColor(c.Theme().TextMuted)
		}
	})
}

func (a *desktop) accountFooter(c *ui.Context, wide bool) {
	a.ensureAccount()
	signedIn := a.account.view != nil && a.account.view.Status == "credential-stored"
	// AccountMenu.module.css:4-9: the wide trigger is 44px with padding 6px 9px
	// (row padding 12 - paint inset 3) and radius-md 12; signed out it is a 32px
	// More row; collapsed it is a 36x36 rail button.
	height, padX, padY := float32(44), float32(6), float32(6)
	if !signedIn && wide {
		height, padX = 32, 9
	}
	trigger := ui.ButtonBase(c).Row().Height(height).FillWidth().Padding(padY, padX).Gap(8).Radius(12).AlignItems(ui.Center).Justify(ui.Start).
		Label(officialText(c, "账号菜单")).Cursor(ui.CursorPointer)
	if signedIn && wide {
		// AccountMenu.module.css .root adds margin-inline: 2px for the signed-in wide launcher.
		trigger.MarginX(2)
	}
	if !wide {
		trigger.Width(36).Height(36).Padding(0).Justify(ui.Center)
	}
	if trigger.Hovered() {
		trigger.Background(c.Theme().SurfaceHover)
	}
	trigger.Children(func() {
		icon := "ellipsis-medium"
		if signedIn {
			icon = "user-medium"
		}
		if signedIn {
			a.accountAvatar(c, 24)
		} else {
			glyph(c, icon, 14)
		}
		if wide {
			label := officialText(c, "更多")
			if signedIn {
				label = a.accountName()
			}
			appText(c, label).FontSize(14).FixedLineHeight(20).SingleLine().Grow(1).MinWidth(0)
		}
	})
	if trigger.Clicked() {
		a.account.menuOpen = !a.account.menuOpen
		if a.account.menuOpen {
			a.refreshAccount()
		}
	}
	if !a.accountGeneralNotices(c, trigger) {
		a.accountNotices(c, trigger)
	}
	// The account card is the official Menu primitive's list: Menu.module.css:7-26
	// (4px padding, no row gap, --dsh-menu-row-height 34), MenuSurface.module.css:1-4
	// (radius 16 = --dsw-radius-lg, base.css:21) and the prominent elevation: a
	// 0.5px border-l1 stroke plus two soft lights, with the stroke rebound by
	// Menu.module.css:16 and spread out in gradient-shadow-text.css:30-31.
	ui.PopoverBase(c, trigger, &a.account.menuOpen, func(panel ui.Element) {
		// AccountMenu.tsx switches the whole list to .signedOutMenu while signed
		// out (AccountMenu.module.css:16-30), so the rows follow the variant.
		row := func(icon, label string, shortcut ...string) ui.Element {
			if !signedIn {
				return accountMenuRow(c, accountMenuSignedOutRow, icon, label, shortcut...)
			}
			return accountMenuItem(c, icon, label, shortcut...)
		}
		panel.Column().Width(accountMenuCardWidth(c)).Padding(accountMenuCardPadding).Gap(accountMenuCardGap).
			Radius(accountMenuCardRadius).Background(a.adaptiveSurface(c, "#28282b")).
			Shadow(0, 0, 0, 0.5, accountMenuStroke(c)).
			Shadow(0, 3, 8, 0, ui.RGBA(0, 0, 0, 0.04)).
			Shadow(0, 0, 20, 0, ui.RGBA(0, 0, 0, 0.05)).
			Label("账号选项").Children(func() {
			if row("settings-medium", "设置", a.shortcutKeysLabel("settings.open")).Clicked() {
				a.account.menuOpen = false
				a.HostRunCommand(mygoui.CommandOpenSettings, "")
			}
			if row("paper-plane-medium", "意见反馈").Clicked() {
				a.account.menuOpen = false
				a.openAccountURL(feedbackQuestionnaireURL(readFeedbackDeviceInfo()))
			}
			if signedIn {
				if row("logout", "退出登录").Disabled(a.account.busy).Clicked() {
					a.requestSignOut()
				}
			} else {
				if row("user-medium", "登录").Disabled(a.account.loading || a.account.busy).Clicked() {
					a.beginSignIn()
				}
			}
		})
	})
}

// accountSettingsShortcut shares the configured binding shown by the menus.
func accountSettingsShortcut(a *desktop) string {
	return a.shortcutKeysLabel("settings.open")
}

// Menu chrome shared by every menu that reuses accountMenuItem — the account
// card (accountFooter) and the sidebar's Session menu, including its creator
// entry. The numbers are the official primitives' own, cited per declaration:
//
//   - card: Menu.module.css:7-26 (4px padding, gap 0, box-sizing border-box,
//     --dsh-menu-row-height 34), MenuSurface.module.css:1-4 (radius 16 =
//     --dsw-radius-lg) and Menu.module.css:16-17 (the 0.5px border-l1 stroke
//     plus --dsw-elevation-prominent, gradient-shadow-text.css:30-31).
//   - row: Menu.module.css:205-220 (min-height 34, padding 6px 8px, gap 6,
//     radius 12, font 13/20), :284-298 (14px menu icon) and :314-323 (the
//     shortcut seat: 11/16 in --dsw-alias-label-caption).
//   - hover: Menu.module.css:222-226 (--dsw-alias-interactive-bg-hover, the
//     theme's SurfaceHover here); disabled: :278-282 (opacity .4, which MyGo's
//     framebuffer dimming renders at .5 — a row's Disabled state is the
//     caller's to set, after this row returns).
//   - signed-out launcher: AccountMenu.module.css:16-30 overrides the same
//     rows to 40px, padding 8px 10px, gap 8, 14/22 inside the same 4px card.
const (
	// accountMenuCardPadding is the list's 4px inset; the signed-out card keeps
	// it (Menu.module.css:11, AccountMenu.module.css:20).
	accountMenuCardPadding = float32(4)
	// accountMenuCardGap is the list's row gap of 0 (Menu.module.css:14): rows
	// sit edge to edge, so a row's pitch is its height.
	accountMenuCardGap = float32(0)
	// accountMenuCardRadius is --dsw-radius-lg 16px (base.css:21), applied to
	// both the surface and its backing (MenuSurface.module.css:1-4).
	accountMenuCardRadius = float32(16)
	// accountMenuRowRadius is --dsw-radius-md 12px (base.css:20,
	// Menu.module.css:213); the signed-out override keeps it.
	accountMenuRowRadius = float32(12)
	// accountMenuWidth is the card's outer width. The list sizes to its content
	// between min(144px, 100vw - 24px) and min(360px, 100vw - 24px)
	// (Menu.module.css:34-35); the signed-out override lowers the floor to 124px
	// and caps at 280px (AccountMenu.module.css:18-19). The three account rows'
	// widest content — 设置 plus its 11/16 Ctrl+Alt+, seat, inside the 20px of row
	// padding — stays under the 144px floor in both variants, so the floor is the
	// rendered width and the 360px cap never applies.
	accountMenuWidth = float32(144)
	// accountMenuIconSize is .itemIcon's 14px (Menu.module.css:284-298).
	accountMenuIconSize = float32(14)
	// accountMenuShortcutFontSize and accountMenuShortcutLineHeight are
	// .shortcut .shortcutKeys's 11px/16px (Menu.module.css:319-323).
	accountMenuShortcutFontSize   = float32(11)
	accountMenuShortcutLineHeight = float32(16)
)

// accountMenuRowMetrics are one row variant's numbers: the primitive's .item and
// the signed-out launcher's override of it.
type accountMenuRowMetrics struct {
	// height is .item's min-height: --dsh-menu-row-height 34px
	// (Menu.module.css:25,210); the signed-out row is 40px
	// (AccountMenu.module.css:24).
	height float32
	// padY and padX are .item's 6px 8px padding (Menu.module.css:211); the
	// signed-out row's 8px 10px (AccountMenu.module.css:26).
	padY, padX float32
	// gap is the icon-to-label gap of 6px (Menu.module.css:209); 8px signed out
	// (AccountMenu.module.css:25).
	gap float32
	// fontSize and lineHeight are .item's 13px/20px (Menu.module.css:216-217);
	// 14px/22px signed out (AccountMenu.module.css:28-29).
	fontSize, lineHeight float32
}

var (
	accountMenuPrimitiveRow = accountMenuRowMetrics{height: 34, padY: 6, padX: 8, gap: 6, fontSize: 13, lineHeight: 20}
	accountMenuSignedOutRow = accountMenuRowMetrics{height: 40, padY: 8, padX: 10, gap: 8, fontSize: 14, lineHeight: 22}
)

// accountMenuCardWidth is accountMenuWidth kept inside the layout window, as the
// list's min()/max() do at 100vw - 24px.
func accountMenuCardWidth(c *ui.Context) float32 {
	width := accountMenuWidth
	if root := c.Root().Bounds().W; root > 0 && root-24 < width {
		width = root - 24
	}
	return width
}

// accountMenuStroke is --dsw-elevation-stroke-color, which the menu card rebinds
// to --dsw-alias-border-l1 (Menu.module.css:16; design-platform.css:347 dark,
// :195 light).
func accountMenuStroke(c *ui.Context) ui.Color {
	if c.Theme().Dark {
		return ui.RGBA(255, 255, 255, 0.06)
	}
	return ui.RGBA(0, 0, 0, 0.04)
}

// accountMenuIconColor is --dsw-alias-menu-icon (design-platform.css:415 dark =
// label-primary-dimmed neutral-bluish-100 #ebeef2, :263 light =
// neutral-bluish-800 #353638).
func accountMenuIconColor(c *ui.Context) ui.Color {
	if c.Theme().Dark {
		return ui.Hex("#ebeef2")
	}
	return ui.Hex("#353638")
}

// accountMenuItem is one row of the official Menu primitive's list
// (Menu.module.css:205-220): a 34px row, 6px/8px padding, a 6px gap, a 12px
// radius, a 13/20 label, a 14px icon and the optional trailing shortcut at 11/16
// in --dsw-alias-label-caption, with the interactive fill under the pointer.
func accountMenuItem(c *ui.Context, icon, label string, shortcut ...string) ui.Element {
	return accountMenuRow(c, accountMenuPrimitiveRow, icon, label, shortcut...)
}

// accountMenuRow draws one menu row; metrics picks the primitive's .item or the
// signed-out launcher's override. The label and the shortcut are single-line, as
// .itemLabel and .shortcut are, so a row keeps its declared height.
func accountMenuRow(c *ui.Context, metrics accountMenuRowMetrics, icon, label string, shortcut ...string) ui.Element {
	row := ui.ButtonBase(c).Row().FillWidth().Height(metrics.height).
		Padding(metrics.padY, metrics.padX).Gap(metrics.gap).Radius(accountMenuRowRadius).
		AlignItems(ui.Center).Justify(ui.Start).Label(label).Cursor(ui.CursorPointer)
	if row.Hovered() {
		row.Background(c.Theme().SurfaceHover)
	}
	row.Children(func() {
		glyph(c, icon, accountMenuIconSize).TextColor(accountMenuIconColor(c))
		appText(c, label).FontSize(metrics.fontSize).FixedLineHeight(metrics.lineHeight).SingleLine()
		if len(shortcut) > 0 && shortcut[0] != "" {
			// .shortcut takes margin-inline-start: auto, so the seat sits at the
			// row's trailing padding edge (Menu.module.css:314-317).
			ui.Spacer(c)
			appText(c, shortcut[0]).FontSize(accountMenuShortcutFontSize).
				FixedLineHeight(accountMenuShortcutLineHeight).TextColor(labelCaption)
		}
	})
	return row
}
func accountButton(c *ui.Context, label string, primary bool) ui.Element {
	b := ui.ButtonBase(c).Row().Height(36).MinWidth(58).Padding(0, 14).Radius(12).Center().Border(.5, c.Theme().Border).Label(label).Cursor(ui.CursorPointer)
	if primary {
		// Official primary button: label-primary fill with the layer-3 surface as
		// its text in dark, and the inverted pair in light.
		if c.Theme().Dark {
			b.Background(ui.Hex("#f9fafb")).TextColor(ui.Hex("#353638"))
		} else {
			b.Background(ui.Hex("#0f1115")).TextColor(ui.Hex("#ffffff"))
		}
	} else if b.Hovered() {
		b.Background(c.Theme().SurfaceHover)
	}
	b.Children(func() { appText(c, label).FontSize(14).FixedLineHeight(22) })
	return b
}

// AccountSection mirrors the official settings card and signed-out centering.
func (a *desktop) accountSettings(c *ui.Context) {
	a.ensureAccount()
	view := a.account.view
	if a.account.loading && view == nil {
		small(c, officialText(c, "加载中…")).Padding(24)
		return
	}
	signedIn := view != nil && view.Status == "credential-stored"
	active := accountAttemptActive(view)
	if !signedIn && !active {
		ui.Column(c).FillWidth().MinHeight(360).Center().Gap(20).Label(officialText(c, "账号与余额")).Children(func() {
			ui.Column(c).AlignItems(ui.Center).Gap(4).Children(func() {
				appText(c, officialText(c, "当前未登录 DeepSeek Harness 账号")).FontSize(14).FixedLineHeight(22)
				small(c, officialText(c, "登录 DeepSeek Harness 账号获取专属 API Key")).FontSize(12).FixedLineHeight(18)
			})
			if a.account.notifications.sessionExpired {
				appText(c, officialTextFrom(c, "dsh-client-ui-settings-account", "登录信息已失效，请重新登录")).FontSize(13).TextColor(c.Theme().Danger).MaxWidth(440)
			}
			a.accountNotificationVersionNotice(c)
			if a.account.error != "" {
				appText(c, a.account.error).FontSize(13).TextColor(c.Theme().Danger).MaxWidth(440).MaxLines(4)
			}
			if accountButton(c, "登录", true).Disabled(a.account.busy || view == nil).Clicked() {
				a.beginSignIn()
			}
			if a.account.error != "" && accountButton(c, "重试", false).Clicked() {
				a.account.loaded = false
				a.refreshAccount()
			}
		})
		return
	}
	ui.Column(c).FillWidth().Padding(8, 0).Gap(16).Label(officialText(c, "账号与余额")).Children(func() {
		a.accountNotificationVersionNotice(c)
		ui.Row(c).FillWidth().Padding(12, 16).Gap(10).Radius(20).Border(.5, c.Theme().Border).Background(c.Theme().Surface).AlignItems(ui.Center).Children(func() {
			a.accountAvatar(c, 32)
			ui.Column(c).Grow(1).MinWidth(0).Children(func() {
				name := "尚未登录"
				status := "登录 DeepSeek 账号以开始使用"
				if signedIn {
					// Official AccountSection labels the row with the profile name,
					// falls back to 已登录 DeepSeek, and keeps the contact underneath.
					name = "已登录 DeepSeek"
					status = "账号资料暂不可用"
					if a.account.profile != nil && a.account.profile.Status == "ready" {
						if a.account.profile.Value.Name != "" {
							name = a.account.profile.Value.Name
						}
						if a.account.profile.Value.Contact != "" {
							status = a.account.profile.Value.Contact
						}
					}
				}
				if active {
					status = "请在浏览器中继续"
				}
				appText(c, name).FontSize(14).FontWeight(500)
				small(c, status).FontSize(13)
			})
			if signedIn {
				link := ui.ButtonBase(c).Row().Height(28).Padding(0, 4).Gap(4).AlignItems(ui.Center).
					Label("更多账号信息").Cursor(ui.CursorPointer)
				if link.Hovered() {
					link.Background(c.Theme().SurfaceHover)
				}
				link.Children(func() {
					appText(c, officialText(c, "更多账号信息")).FontSize(13).FixedLineHeight(22).TextColor(c.Theme().TextMuted)
					glyph(c, "right-up-outline-regular", 12).TextColor(c.Theme().TextMuted)
				})
				if link.Clicked() {
					u, _ := url.Parse(view.Links.UsageURL)
					if u != nil {
						u.Path = "/"
						u.RawQuery = ""
						a.openAccountURL(u.String())
					}
				}
			}
		})
		if active {
			ui.Row(c).FillWidth().Justify(ui.End).Gap(10).Children(func() {
				if view.Attempt.AuthorizeURL != "" && accountButton(c, "打开浏览器", false).Clicked() {
					a.openAccountURL(view.Attempt.AuthorizeURL)
				}
				if accountButton(c, "取消", false).Disabled(a.account.busy || view.Attempt.Phase == "committing").Clicked() {
					a.cancelSignIn(false)
				}
			})
		}
		ui.Column(c).FillWidth().Padding(12, 16).Gap(8).Radius(20).Border(.5, c.Theme().Border).Background(c.Theme().Surface).Children(func() {
			a.balanceRow(c, "充值余额", false)
			if a.account.balances == nil || len(a.account.balances.BonusWallets) > 0 {
				horizontalRule(c)
				a.balanceRow(c, "赠金余额", true)
			}
			// The official sheet ends with a secondary "更多" row holding the two
			// Platform destinations, inside the same balance card.
			horizontalRule(c)
			ui.Row(c).FillWidth().MinHeight(40).Padding(6, 0).Gap(10).AlignItems(ui.Center).Children(func() {
				small(c, officialText(c, "更多"))
				ui.Spacer(c)
				if accountButton(c, "查询用量", false).Clicked() {
					a.openPlatformPage("usage")
				}
				// The official sheet makes 充值 the primary action in this card.
				if accountButton(c, "充值", true).Clicked() {
					a.openPlatformPage("top-up")
				}
			})
		})
		if a.account.error != "" {
			appText(c, a.account.error).FontSize(13).TextColor(c.Theme().Danger)
		}
	})
}
func (a *desktop) balanceRow(c *ui.Context, label string, bonus bool) {
	ui.Row(c).FillWidth().MinHeight(40).Padding(6, 0).Gap(16).AlignItems(ui.Center).Children(func() {
		// Official account sheet: 14/22 label on the left, 16/24 600 amount right.
		appText(c, officialText(c, label)).FontSize(14).FixedLineHeight(22).Grow(1)
		b := a.account.balances
		if b == nil {
			small(c, officialText(c, "加载中…")).FontSize(13)
			return
		}
		wallets := b.Value
		if bonus {
			wallets = b.BonusWallets
		}
		if b.Status != "ready" || len(wallets) == 0 {
			if accountButton(c, "前往开放平台查看", false).Clicked() {
				a.openAccountURL(a.account.view.Links.UsageURL)
			}
			return
		}
		for _, w := range wallets {
			symbol := "$"
			if w.Currency == "CNY" {
				symbol = "¥"
			}
			appText(c, formatAccountBalance(w.Balance, symbol)).FontSize(16).FontWeight(600).FixedLineHeight(24)
		}
	})
}

// accountLoginDialog is one render's SignInDialog state. Official
// SignInDialog.tsx derives its title, description and two actions from the
// attempt phase, the platform failure flag and the in-flight request; keeping
// that derivation in one value keeps 等待登录 and 登录失败 mutually exclusive.
type accountLoginDialog struct {
	title, description                  string
	waiting, failed, expired, addAPIKey bool
	primary, secondary                  string
	primaryDisabled, secondaryDisabled  bool
}

func (a *desktop) accountLoginDialog() accountLoginDialog {
	view := a.account.view
	phase, errorCode := "", ""
	if view != nil && view.Attempt != nil {
		phase, errorCode = view.Attempt.Phase, view.Attempt.ErrorCode
	}
	busy, committing := a.account.busy, phase == "committing"
	dialog := accountLoginDialog{secondaryDisabled: busy || committing}
	switch {
	case a.account.error != "" || phase == "failed":
		// A failed startSignIn used to keep a stale active attempt on screen, so
		// the dialog stayed on 等待登录 with no retry; the failure branch owns the
		// title and both actions instead. platformFailed/platformRetry are the
		// platform-level failure copy (ui-settings-account/locales.ts).
		dialog.failed = true
		dialog.title = "登录失败"
		dialog.description = "操作未完成，请重试"
		if a.account.error == "" && errorCode == "no-response" {
			dialog.description = "操作未完成，可能是网络异常，请检查你的网络状况后重试"
		}
		dialog.primary, dialog.primaryDisabled = "重试", busy || committing
		dialog.secondary = "取消"
	case accountAttemptActive(view):
		dialog.waiting = true
		dialog.title = "等待登录"
		dialog.primary, dialog.primaryDisabled = "请在浏览器中继续", true
		dialog.secondary = "取消"
	case phase == "expired":
		dialog.expired = true
		dialog.title = "登录已超时"
		dialog.description = "请重新登录后继续操作。"
		dialog.primary, dialog.primaryDisabled = "重新登录", busy
		dialog.secondary = "添加 API Key"
	default:
		dialog.title = "开始使用"
		dialog.description = "登录 DeepSeek 账号，或添加 API Key，即可开始使用。你的项目和文件保存在本地。"
		dialog.primary, dialog.primaryDisabled = "登录", busy || view == nil
		dialog.secondary, dialog.addAPIKey = "添加 API Key", true
	}
	return dialog
}

// accountSignInPrompt is SignInDialog.tsx's browserPrompt row: "没有自动打开
// 新页面？" + the inline 复制登录链接 link + browserDescription. The waiting
// state shows it; a failure that still owns a live attempt (the browser did not
// open) keeps it, so the link stays available while 重试 runs again.
func (a *desktop) accountSignInPrompt(c *ui.Context, authorizeURL string) {
	ui.Column(c).FillWidth().Padding(0, 24).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Children(func() {
			appText(c, officialText(c, "没有自动打开新页面？")).FontSize(14).FixedLineHeight(22).TextColor(c.Theme().Text)
			linkLabel := officialText(c, "复制登录链接")
			if a.account.copied != "" {
				linkLabel = officialText(c, a.account.copied)
			}
			link := ui.ButtonBase(c).Column().Padding(0).Gap(0).Label(linkLabel).
				Cursor(ui.CursorPointer).Disabled(authorizeURL == "")
			link.Children(func() {
				appText(c, linkLabel).FontSize(14).FixedLineHeight(22).TextColor(c.Theme().Text)
				ui.Box(c).Height(1).FillWidth().Background(c.Theme().Text)
			})
			if authorizeURL != "" && link.Clicked() {
				mygo.Clipboard.WriteText(authorizeURL)
				a.account.copied = "链接已复制"
			}
		})
		appText(c, officialText(c, "，手动打开登录页完成登录。")).FontSize(14).FixedLineHeight(22).TextColor(c.Theme().Text)
	})
}

func (a *desktop) accountDialogs(c *ui.Context) {
	a.quotaNotice(c, a.openPlatformPage)
	viewportWidth, _ := c.Size()
	if a.account.loginOpen && !a.welcomeActive() {
		open := true
		pageDialogBase(c, &open, func(backdrop, panel ui.Element) {
			backdrop.Background(ui.RGBA(0, 0, 0, .50))
			// Modal.module.css: width min(380,100%), radius --dsw-radius-panel
			// (28), layer-2 surface, border .5 --dsw-alias-border-inverted, 20px
			// gap between the content column and the actions, 24px bottom padding.
			// SignInDialog.module.css adds no padding of its own.
			dialogSurface := ui.Hex("#2c2c2e")
			dialogBorder := ui.RGBA(255, 255, 255, 15.0/255.0)
			if !c.Theme().Dark {
				dialogSurface = ui.Hex("#ffffff")
				dialogBorder = ui.RGBA(0, 0, 0, 0)
			}
			panel.Column().Width(min(float32(380), viewportWidth-48)).Gap(20).Padding(0, 0, 24).
				Radius(28).Border(.5, dialogBorder).Background(dialogSurface).Label(officialText(c, "登录 DeepSeek")).Children(func() {
				dialog := a.accountLoginDialog()
				authorizeURL := ""
				if a.account.view != nil && a.account.view.Attempt != nil {
					authorizeURL = a.account.view.Attempt.AuthorizeURL
				}
				ui.Column(c).FillWidth().Children(func() {
					ui.Row(c).FillWidth().Padding(22, 24, 12).AlignItems(ui.Center).Children(func() {
						appText(c, officialText(c, dialog.title)).FontSize(16).FontWeight(500).FixedLineHeight(24).Grow(1)
						// SignInDialog.tsx's close is a 28x28 6px-padded button with a
						// 14px glyph and only an aria-label: no tooltip, which would
						// otherwise draw outside the dialog's top edge.
						closeButton := ui.ButtonBase(c).Size(28, 28).Center().Shrink(0).Padding(6).Radius(8).
							Label("关闭登录").TextColor(c.Theme().Text).Cursor(ui.CursorPointer)
						if closeButton.Hovered() {
							closeButton.Background(c.Theme().SurfaceHover)
						}
						closeButton.Children(func() { glyph(c, "close-outline-regular", 14) })
						if closeButton.Clicked() && !a.account.busy {
							a.cancelSignIn(true)
						}
					})
					// SignInDialog.tsx (zh copy from locales.ts): the waiting state is
					// browserPrompt + inline copyLink + browserDescription, with 取消
					// and a disabled spinner primary.
					if dialog.waiting {
						a.accountSignInPrompt(c, authorizeURL)
					} else {
						appText(c, officialText(c, dialog.description)).FontSize(14).FixedLineHeight(22).TextColor(c.Theme().Text).FillWidth().Padding(0, 24)
						if authorizeURL != "" && accountAttemptActive(a.account.view) {
							a.accountSignInPrompt(c, authorizeURL)
						}
					}
				})
				ui.Row(c).FillWidth().Padding(0, 24).Gap(8).Justify(ui.End).Children(func() {
					if accountButton(c, officialText(c, dialog.secondary), false).Disabled(dialog.secondaryDisabled).Clicked() {
						if dialog.addAPIKey {
							a.account.loginOpen = false
							a.openSettings("models")
						} else {
							a.cancelSignIn(true)
						}
					}
					if dialog.waiting {
						ui.ButtonBase(c).Row().Height(36).MinWidth(72).Padding(0, 16).Radius(12).Center().
							Border(.5, c.Theme().Border).Background(ui.Hex("#f2f3f5")).TextColor(ui.Hex("#19191b")).
							Label(officialText(c, dialog.primary)).Disabled(true).Children(func() {
							glyph(c, "refresh-outline-regular", 14).TextColor(ui.Hex("#19191b"))
						})
						return
					}
					if accountButton(c, officialText(c, dialog.primary), true).Disabled(dialog.primaryDisabled).Clicked() {
						a.beginSignIn()
					}
				})
			})
		})
		if !open {
			a.cancelSignIn(true)
		}
	}
	if a.account.signOutOpen {
		pageDialogBase(c, &a.account.signOutOpen, func(backdrop, panel ui.Element) {
			backdrop.Background(ui.RGBA(0, 0, 0, .5))
			panel.Column().Width(min(float32(440), viewportWidth-48)).Padding(24).Gap(16).Radius(16).Background(a.adaptiveSurface(c, "#252527")).Label(officialText(c, "退出登录")).Children(func() {
				appText(c, officialText(c, "退出登录")).FontSize(16).FontWeight(500)
				description := "退出登录不会丢失任何数据，你仍可以登录此账号。"
				if a.account.signOutImpact == "running" {
					description = "当前有进程正在执行中，点击“退出登录”，将会打断进程，是否即刻退出登录？"
				} else if a.account.signOutImpact == "unknown" {
					description = "暂时无法确认任务状态。退出登录可能会中断使用此账号的任务，是否继续？"
				}
				appText(c, description).FontSize(13).FixedLineHeight(22).TextColor(c.Theme().TextMuted)
				if a.account.error != "" {
					appText(c, a.account.error).FontSize(13).TextColor(c.Theme().Danger)
				}
				ui.Row(c).FillWidth().Justify(ui.End).Gap(12).Children(func() {
					if accountButton(c, "取消", false).Disabled(a.account.busy).Clicked() {
						a.account.signOutOpen = false
					}
					if accountButton(c, "退出登录", true).Disabled(a.account.busy).Clicked() {
						a.signOut()
					}
				})
			})
		})
	}
}

// The Platform UI uses decimal strings. Keep their precision and its special
// sub-cent display without converting an account balance through float64.
func formatAccountBalance(amount, symbol string) string {
	v, ok := new(big.Rat).SetString(amount)
	if !ok {
		return symbol + amount
	}
	if v.Sign() == 0 {
		return symbol + "0.00"
	}
	negative := v.Sign() < 0
	if negative {
		v.Neg(v)
	}
	cent := big.NewRat(1, 100)
	if v.Cmp(cent) < 0 {
		if negative {
			return "-" + symbol + "0.01"
		}
		return "<" + symbol + "0.01"
	}
	scaled := new(big.Rat).Mul(v, big.NewRat(100, 1))
	cents, rem := new(big.Int), new(big.Int)
	cents.QuoRem(scaled.Num(), scaled.Denom(), rem)
	if negative && new(big.Int).Lsh(rem, 1).Cmp(scaled.Denom()) >= 0 {
		cents.Add(cents, big.NewInt(1))
	}
	digits := cents.String()
	for len(digits) < 3 {
		digits = "0" + digits
	}
	integer, fraction := digits[:len(digits)-2], digits[len(digits)-2:]
	for i := len(integer) - 3; i > 0; i -= 3 {
		integer = integer[:i] + "," + integer[i:]
	}
	sign := ""
	if negative {
		sign = "-"
	}
	return fmt.Sprintf("%s%s%s.%s", sign, symbol, strings.TrimSpace(integer), fraction)
}
